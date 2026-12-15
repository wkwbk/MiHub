import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { createI18n, setLocale } from '@/i18n/index.js';
import RouteTesterPanel from '@/components/agents/RouteTesterPanel.vue';
import RoutingProfileEditorModal from '@/components/agents/modals/RoutingProfileEditorModal.vue';
import RoutingProfilesTab from '@/components/agents/RoutingProfilesTab.vue';
import BalancersPanel from '@/components/agents/BalancersPanel.vue';
import GlobalOutboundsTab from '@/components/agents/GlobalOutboundsTab.vue';
import VisualTransformCard from '@/components/settings/sections/ServiceSettings/VisualTransformCard.vue';
import RuleTemplateManager from '@/components/settings/sections/ServiceSettings/RuleTemplateManager.vue';
import { Select } from '@/components/ui/select/index.js';

const { requestMock, confirmActionMock } = vi.hoisted(() => ({
  requestMock: vi.fn(),
  confirmActionMock: vi.fn(),
}));

vi.mock('@/lib/http.js', () => ({
  request: (...args) => requestMock(...args),
}));

vi.mock('@/composables/useConfirm.js', () => ({
  confirmAction: (...args) => confirmActionMock(...args),
}));

const PassThroughStub = {
  template: '<div><slot /></div>',
};

const ButtonStub = {
  props: ['disabled', 'type', 'variant', 'size'],
  emits: ['click'],
  template:
    '<button :type="type || \'button\'" :disabled="disabled" @click="$emit(\'click\', $event)"><slot /></button>',
};

const SwitchStub = {
  props: ['modelValue', 'disabled'],
  emits: ['update:modelValue'],
  template:
    '<input type="checkbox" :checked="Boolean(modelValue)" :disabled="disabled" @change="$emit(\'update:modelValue\', $event.target.checked)" />',
};

const SelectStub = {
  props: ['modelValue'],
  emits: ['update:modelValue'],
  template:
    '<select :value="modelValue" @change="$emit(\'update:modelValue\', $event.target.value)"><slot /></select>',
};

const SelectTriggerStub = {
  template: '<span v-bind="$attrs" style="display:none"><slot /></span>',
};

const SelectItemStub = {
  props: ['value'],
  template: '<option :value="value"><slot /></option>',
};

const TabsStub = {
  props: ['modelValue'],
  emits: ['update:modelValue'],
  template: '<div><slot /></div>',
};

const TabsTriggerStub = {
  props: ['value'],
  template:
    '<button type="button" @click="$parent.$parent?.$emit?.(\'update:modelValue\', value)"><slot /></button>',
};

describe('Stage 2 routing, route tester, visual rules, and rule templates', () => {
  beforeEach(() => {
    setLocale('zh-CN');
    requestMock.mockReset();
    confirmActionMock.mockReset();
    confirmActionMock.mockResolvedValue(true);
    document.body.innerHTML = '';
  });

  afterEach(() => {
    vi.clearAllMocks();
  });

  it('RouteTesterPanel submits selected core and renders evaluated core badge', async () => {
    requestMock.mockResolvedValue({
      success: true,
      result: {
        workerId: 'wk-1',
        core: 'sing-box',
        matched: true,
        matchedRuleRemark: 'AI Rule',
        actionType: 'outbound',
        finalOutboundTag: 'direct',
        defaultOutboundTag: 'direct',
        evaluatedCount: 1,
        trace: [],
      },
    });

    const wrapper = mount(RouteTesterPanel, {
      props: {
        workers: [{ id: 'wk-1', name: 'HK-01', online: true }],
        inbounds: [{ id: 'ib-1', workerId: 'wk-1', core: 'sing-box', tag: 'hy2-in', remark: 'HY2' }],
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          Select: SelectStub,
          SelectTrigger: SelectTriggerStub,
          SelectValue: PassThroughStub,
          SelectContent: PassThroughStub,
          SelectItem: SelectItemStub,
        },
      },
    });
    await flushPromises();

    // Select sing-box core in the core select (first select or by option)
    const coreSelect = wrapper.findAll('select').find((s) => s.html().includes('value="sing-box"'));
    expect(coreSelect).toBeTruthy();
    await coreSelect.setValue('sing-box');

    const runBtn = wrapper.findAll('button').find((b) => b.text().includes('模拟路由测试'));
    await runBtn.trigger('click');
    await flushPromises();

    const [, opts] = requestMock.mock.calls[0];
    expect(JSON.parse(opts.body).core).toBe('sing-box');
    expect(wrapper.get('[data-testid="route-tester-result-core"]').text()).toContain('sing-box');
    wrapper.unmount();
  });

  it('RoutingProfileEditorModal supports in-place rule editing, host-local outbounds, and inboundTag autocomplete', async () => {
    requestMock.mockResolvedValue({ success: true });

    const wrapper = mount(RoutingProfileEditorModal, {
      props: {
        show: true,
        editingProfile: {
          id: 'rp-1',
          name: 'Split',
          enabled: true,
          priority: 50,
          applyAllWorkers: true,
          rules: [
            {
              id: 'rule-1',
              remark: 'OpenAI Rule',
              enabled: true,
              type: 'field',
              inboundTag: ['vless-in'],
              domain: ['geosite:openai'],
              outboundTag: 'direct',
            },
          ],
        },
        workers: [{ id: 'wk-1', name: 'JP-Edge', publicHost: '1.2.3.4' }],
        globalOutbounds: [{ id: 'gob-1', tag: 'warp-out', protocol: 'wireguard', enabled: true, applyAllWorkers: true }],
        inbounds: [{ id: 'ib-1', workerId: 'wk-1', tag: 'hy2-in', remark: 'HY2' }],
        outboundsByWorker: {
          'wk-1': [{ tag: 'relay-to-us', protocol: 'vless' }],
        },
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          Dialog: PassThroughStub,
          DialogContent: PassThroughStub,
          DialogHeader: PassThroughStub,
          DialogTitle: PassThroughStub,
          DialogFooter: PassThroughStub,
          Tabs: TabsStub,
          TabsList: PassThroughStub,
          TabsTrigger: TabsTriggerStub,
          Select: SelectStub,
          SelectTrigger: SelectTriggerStub,
          SelectValue: PassThroughStub,
          SelectContent: PassThroughStub,
          SelectItem: SelectItemStub,
          Switch: SwitchStub,
          Checkbox: SwitchStub,
          Button: ButtonStub,
        },
      },
    });
    await flushPromises();

    const rulesTab = wrapper.findAll('button').find((b) => b.text().includes('规则明细'));
    await rulesTab.trigger('click');
    await flushPromises();

    // Host-local outbound (relay-to-us) and inbound tag quick chip (hy2-in) are available
    expect(wrapper.html()).toContain('relay-to-us');
    expect(wrapper.get('[data-testid="routing-quick-inbound-tag"]').text()).toBe('hy2-in');

    // Click edit on rule-1
    await wrapper.get('[data-testid="routing-rule-edit-btn"]').trigger('click');
    await flushPromises();

    const targetSelect = wrapper.findAll('select').find((s) => s.html().includes('relay-to-us'));
    await targetSelect.setValue('relay-to-us');
    await wrapper.get('[data-testid="routing-quick-inbound-tag"]').trigger('click');
    await wrapper.get('[data-testid="routing-rule-submit-btn"]').trigger('click');
    await flushPromises();

    const saveBtn = wrapper.findAll('button').find((b) => b.text().includes('保存并同步服务器'));
    await saveBtn.trigger('click');
    await flushPromises();

    expect(requestMock).toHaveBeenCalledTimes(1);
    const body = JSON.parse(requestMock.mock.calls[0][1].body);
    expect(body.rules).toHaveLength(1);
    expect(body.rules[0].id).toBe('rule-1');
    expect(body.rules[0].outboundTag).toBe('relay-to-us');
    expect(body.rules[0].inboundTag).toEqual(['vless-in', 'hy2-in']);
    wrapper.unmount();
  });

  it('RoutingProfilesTab, BalancersPanel, and GlobalOutboundsTab require confirmation before deleting', async () => {
    confirmActionMock.mockResolvedValue(false);

    const rpWrapper = mount(RoutingProfilesTab, {
      props: {
        profiles: [{ id: 'rp-1', name: 'Guard', enabled: true, priority: 10, applyAllWorkers: true, rules: [] }],
        workers: [],
        inbounds: [],
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        stubs: { MoreActionsMenu: { template: '<div><slot name="menu" :close="() => {}" /></div>' } },
      },
    });
    const rpDelBtn = rpWrapper.findAll('button').find((b) => b.text().includes('删除策略集'));
    await rpDelBtn.trigger('click');
    await flushPromises();
    expect(confirmActionMock).toHaveBeenCalledTimes(1);
    expect(requestMock).not.toHaveBeenCalled();
    rpWrapper.unmount();

    const balWrapper = mount(BalancersPanel, {
      props: {
        balancers: [{ id: 'bal-1', tag: 'hk-pool', strategy: 'leastPing', selector: ['hk-'], enabled: true, applyAllWorkers: true }],
        workers: [],
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        stubs: { Dialog: PassThroughStub, DialogContent: PassThroughStub, DialogHeader: PassThroughStub, DialogTitle: PassThroughStub, DialogFooter: PassThroughStub, Switch: SwitchStub, Button: ButtonStub },
      },
    });
    const balDelBtn = balWrapper.findAll('button').find((b) => b.text().trim() === '删除');
    await balDelBtn.trigger('click');
    await flushPromises();
    expect(confirmActionMock).toHaveBeenCalledTimes(2);
    expect(requestMock).not.toHaveBeenCalled();
    balWrapper.unmount();

    const obWrapper = mount(GlobalOutboundsTab, {
      props: {
        outbounds: [{ id: 'ob-1', tag: 'warp', protocol: 'wireguard', enabled: true, applyAllWorkers: true }],
        workers: [],
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        stubs: { Switch: SwitchStub },
      },
    });
    const obDelBtn = obWrapper.findAll('button').find((b) => b.text().trim() === '删除');
    await obDelBtn.trigger('click');
    await flushPromises();
    expect(confirmActionMock).toHaveBeenCalledTimes(3);
    expect(requestMock).not.toHaveBeenCalled();
    obWrapper.unmount();
  });

  it('VisualTransformCard exposes ruleSet input and rule reordering controls', async () => {
    const wrapper = mount(VisualTransformCard, {
      props: {
        smartPreset: 'balanced',
        customVisualRules: {
          customRules: [
            { name: 'Rule A', action: 'proxy', domainSuffix: ['a.com'], ruleSet: ['openai'] },
            { name: 'Rule B', action: 'direct', domainSuffix: ['b.com'], ruleSet: [] },
          ],
        },
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          Select: SelectStub,
          SelectTrigger: SelectTriggerStub,
          SelectValue: PassThroughStub,
          SelectContent: PassThroughStub,
          SelectItem: SelectItemStub,
          Checkbox: SwitchStub,
          Button: ButtonStub,
        },
      },
    });
    await flushPromises();

    const rsInputs = wrapper.findAll('[data-testid="custom-rule-ruleset-input"]');
    expect(rsInputs).toHaveLength(2);
    expect(rsInputs[0].element.value).toBe('openai');

    await rsInputs[1].setValue('netflix, google');
    const emitted1 = wrapper.emitted('update:customVisualRules')?.slice(-1)[0][0];
    expect(emitted1.customRules[1].ruleSet).toEqual(['netflix', 'google']);

    // Move Rule B up via move-up button
    const moveUpBtns = wrapper.findAll('[data-testid="move-custom-rule-up"]');
    await moveUpBtns[1].trigger('click');
    const emitted2 = wrapper.emitted('update:customVisualRules')?.slice(-1)[0][0];
    expect(emitted2.customRules[0].name).toBe('Rule B');
    expect(emitted2.customRules[1].name).toBe('Rule A');
    wrapper.unmount();
  });

  it('RuleTemplateManager allows creating and switching to Clash YAML template type', async () => {
    const pinia = createPinia();
    setActivePinia(pinia);
    const wrapper = mount(RuleTemplateManager, {
      global: {
        plugins: [pinia, createI18n({ initialLocale: 'zh-CN' })],
        stubs: { Teleport: true, Checkbox: SwitchStub },
      },
    });
    await flushPromises();

    await wrapper.get('[data-testid="empty-create-rule-template"]').trigger('click');
    await flushPromises();

    const typeSelect = wrapper
      .findAllComponents(Select)
      .find((s) => s.find('[data-testid="rule-template-type-select"]').exists());
    await typeSelect.vm.$emit('update:modelValue', 'yaml');
    await flushPromises();

    expect(wrapper.find('textarea').element.value).toContain('proxy-groups:');
    expect(wrapper.find('textarea').element.value).toContain('<%proxies%>');
    wrapper.unmount();
  });
});

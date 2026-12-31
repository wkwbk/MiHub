import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises } from '@vue/test-utils';
import { setLocale } from '@/i18n/index.js';
import GlobalOutboundModal from '@/components/agents/modals/GlobalOutboundModal.vue';
import RouteTesterPanel from '@/components/agents/RouteTesterPanel.vue';
import RoutingProfileEditorModal from '@/components/agents/modals/RoutingProfileEditorModal.vue';
import RoutingProfilesTab from '@/components/agents/RoutingProfilesTab.vue';
import BalancersPanel from '@/components/agents/BalancersPanel.vue';
import GlobalOutboundsTab from '@/components/agents/GlobalOutboundsTab.vue';
import { mountWithPlugins } from '../helpers/mount.js';
import {
  ButtonStub,
  CheckboxStub,
  DIALOG_STUBS,
  NATIVE_SELECT_STUBS,
  PASSIVE_SELECT_STUBS,
  PassThroughStub,
  MORE_ACTIONS_MENU_STUBS,
  SwitchStub,
  TABS_STUBS,
} from '../helpers/stubs.js';

const { requestMock, confirmActionMock, saveAgentOutboundMock } = vi.hoisted(() => ({
  requestMock: vi.fn(),
  confirmActionMock: vi.fn(),
  saveAgentOutboundMock: vi.fn(),
}));

vi.mock('@/lib/http.js', () => ({
  request: (...args) => requestMock(...args),
}));

vi.mock('@/lib/agent-api.js', async (importOriginal) => {
  const actual = await importOriginal();
  return {
    ...actual,
    saveAgentOutbound: (...args) => saveAgentOutboundMock(...args),
  };
});

vi.mock('@/composables/useConfirm.js', () => ({
  confirmAction: (...args) => confirmActionMock(...args),
}));

describe('Agent routing, route tester, balancers, and global outbounds', () => {
  beforeEach(() => {
    setLocale('zh-CN');
    requestMock.mockReset();
    confirmActionMock.mockReset();
    confirmActionMock.mockResolvedValue(true);
    saveAgentOutboundMock.mockReset();
    saveAgentOutboundMock.mockResolvedValue({ success: true });
    document.body.innerHTML = '';
  });

  afterEach(() => {
    vi.clearAllMocks();
  });

  it('preserves dual-stack WireGuard addresses when editing and saving GlobalOutboundModal', async () => {
    const { wrapper } = mountWithPlugins(GlobalOutboundModal, {
      pinia: false,
      props: {
        show: true,
        workers: [{ id: 'wk-1', name: 'Edge-1', publicHost: '1.2.3.4', online: true }],
        editingOutbound: {
          id: 'gob-wg',
          tag: 'warp',
          remark: 'WARP Dual Stack',
          protocol: 'wireguard',
          applyAllWorkers: true,
          workerIds: [],
          enabled: true,
          settings: {
            secretKey: 'wg-priv-key',
            address: ['172.16.0.2/32', '2606:4700:110:8a36::2/128'],
            peers: [
              {
                publicKey: 'bmXOC+F1FxEMF9dyiK2H5/1SUtzH0JuVo51h2wPfgyo=',
                endpoint: 'engage.cloudflareclient.com:2408',
              },
            ],
            reserved: [1, 2, 3],
          },
        },
      },
      stubs: {
        ...DIALOG_STUBS,
        ...TABS_STUBS,
        ...PASSIVE_SELECT_STUBS,
        Switch: true,
        Checkbox: CheckboxStub,
        Button: ButtonStub,
      },
    });

    await flushPromises();
    const saveBtn = wrapper.findAll('button').find((b) => b.text().includes('保存并同步服务器'));
    expect(saveBtn).toBeTruthy();
    await saveBtn.trigger('click');
    await flushPromises();

    expect(saveAgentOutboundMock).toHaveBeenCalledTimes(1);
    const [, submittedBody] = saveAgentOutboundMock.mock.calls[0];
    expect(submittedBody.localAddress).toBe('172.16.0.2/32, 2606:4700:110:8a36::2/128');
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

    const { wrapper } = mountWithPlugins(RouteTesterPanel, {
      pinia: false,
      props: {
        workers: [{ id: 'wk-1', name: 'HK-01', online: true }],
        inbounds: [{ id: 'ib-1', workerId: 'wk-1', core: 'sing-box', tag: 'hy2-in', remark: 'HY2' }],
      },
      stubs: NATIVE_SELECT_STUBS,
    });
    await flushPromises();

    const coreSelect = wrapper.findAll('select').find((s) => s.html().includes('value="sing-box"'));
    expect(coreSelect).toBeTruthy();
    await coreSelect.setValue('sing-box');

    await wrapper
      .findAll('button')
      .find((b) => b.text().includes('模拟路由测试'))
      .trigger('click');
    await flushPromises();

    const [, opts] = requestMock.mock.calls[0];
    expect(JSON.parse(opts.body).core).toBe('sing-box');
    expect(wrapper.get('[data-testid="route-tester-result-core"]').text()).toContain('sing-box');
  });

  it('RoutingProfileEditorModal supports in-place rule editing, host-local outbounds, and inboundTag autocomplete', async () => {
    requestMock.mockResolvedValue({ success: true });

    const { wrapper } = mountWithPlugins(RoutingProfileEditorModal, {
      pinia: false,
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
        globalOutbounds: [
          { id: 'gob-1', tag: 'warp-out', protocol: 'wireguard', enabled: true, applyAllWorkers: true },
        ],
        inbounds: [{ id: 'ib-1', workerId: 'wk-1', tag: 'hy2-in', remark: 'HY2' }],
        outboundsByWorker: { 'wk-1': [{ tag: 'relay-to-us', protocol: 'vless' }] },
      },
      stubs: {
        ...DIALOG_STUBS,
        ...TABS_STUBS,
        ...NATIVE_SELECT_STUBS,
        Switch: CheckboxStub,
        Checkbox: CheckboxStub,
        Button: ButtonStub,
      },
    });
    await flushPromises();

    await wrapper
      .findAll('button')
      .find((b) => b.text().includes('规则明细'))
      .trigger('click');
    await flushPromises();

    expect(wrapper.html()).toContain('relay-to-us');
    expect(wrapper.get('[data-testid="routing-quick-inbound-tag"]').text()).toBe('hy2-in');
    const domainChips = wrapper.findAll('[data-testid="routing-quick-domain-tag"]');
    expect(domainChips[0].text()).toBe('openai');
    expect(domainChips[0].attributes('title')).toBe('geosite:openai');
    const ipChips = wrapper.findAll('[data-testid="routing-quick-ip-tag"]');
    expect(ipChips[0].text()).toBe('cn');
    expect(ipChips[0].attributes('title')).toBe('geoip:cn');

    await wrapper.get('[data-testid="routing-rule-edit-btn"]').trigger('click');
    await flushPromises();

    const targetSelect = wrapper.findAll('select').find((s) => s.html().includes('relay-to-us'));
    expect(targetSelect.text()).not.toContain('→');
    expect(targetSelect.text()).not.toContain('⚖');
    await targetSelect.setValue('relay-to-us');
    await wrapper.get('[data-testid="routing-quick-inbound-tag"]').trigger('click');
    await ipChips[0].trigger('click');
    await wrapper.get('[data-testid="routing-rule-submit-btn"]').trigger('click');
    await flushPromises();

    await wrapper
      .findAll('button')
      .find((b) => b.text().includes('保存并同步服务器'))
      .trigger('click');
    await flushPromises();

    expect(requestMock).toHaveBeenCalledTimes(1);
    const body = JSON.parse(requestMock.mock.calls[0][1].body);
    expect(body.rules).toHaveLength(1);
    expect(body.rules[0].id).toBe('rule-1');
    expect(body.rules[0].outboundTag).toBe('relay-to-us');
    expect(body.rules[0].inboundTag).toEqual(['vless-in', 'hy2-in']);
    expect(body.rules[0].ip).toEqual(['geoip:cn']);
  });

  it('RoutingProfilesTab, BalancersPanel, and GlobalOutboundsTab require confirmation before deleting', async () => {
    confirmActionMock.mockResolvedValue(false);

    const { wrapper: rpWrapper } = mountWithPlugins(RoutingProfilesTab, {
      pinia: false,
      props: {
        profiles: [{ id: 'rp-1', name: 'Guard', enabled: true, priority: 10, applyAllWorkers: true, rules: [] }],
        workers: [],
        inbounds: [],
      },
      stubs: { ...MORE_ACTIONS_MENU_STUBS },
    });
    await rpWrapper
      .findAll('button')
      .find((b) => b.text().includes('删除策略集'))
      .trigger('click');
    await flushPromises();
    expect(confirmActionMock).toHaveBeenCalledTimes(1);
    expect(requestMock).not.toHaveBeenCalled();

    const { wrapper: balWrapper } = mountWithPlugins(BalancersPanel, {
      pinia: false,
      props: {
        balancers: [
          {
            id: 'bal-1',
            tag: 'hk-pool',
            strategy: 'leastPing',
            selector: ['hk-'],
            enabled: true,
            applyAllWorkers: true,
          },
        ],
        workers: [],
      },
      stubs: { ...DIALOG_STUBS, Switch: SwitchStub, Button: ButtonStub },
    });
    await balWrapper
      .findAll('button')
      .find((b) => b.text().trim() === '删除')
      .trigger('click');
    await flushPromises();
    expect(confirmActionMock).toHaveBeenCalledTimes(2);
    expect(requestMock).not.toHaveBeenCalled();

    const { wrapper: obWrapper } = mountWithPlugins(GlobalOutboundsTab, {
      pinia: false,
      props: {
        outbounds: [{ id: 'ob-1', tag: 'warp', protocol: 'wireguard', enabled: true, applyAllWorkers: true }],
        workers: [],
      },
      stubs: { Switch: SwitchStub, PassThroughStub },
    });
    await obWrapper
      .findAll('button')
      .find((b) => b.text().trim() === '删除')
      .trigger('click');
    await flushPromises();
    expect(confirmActionMock).toHaveBeenCalledTimes(3);
    expect(requestMock).not.toHaveBeenCalled();
  });

  it('RoutingProfilesTab renders pure PanelHeaderCard and single-layer Route Tester modal, while BalancersPanel has its own header', async () => {
    const { wrapper } = mountWithPlugins(RoutingProfilesTab, {
      pinia: false,
      props: {
        profiles: [{ id: 'rp-1', name: 'Guard', enabled: true, priority: 10, applyAllWorkers: true, rules: [] }],
        workers: [{ id: 'wk-1', name: 'HK-01', online: true }],
        inbounds: [],
      },
      stubs: { ...DIALOG_STUBS, ...MORE_ACTIONS_MENU_STUBS },
    });

    expect(wrapper.find('[data-testid="routing-subtabs"]').exists()).toBe(false);
    expect(wrapper.text()).toContain('路由策略');

    // Open Route Tester modal via top-right action button (no nested bezel-card inside DialogBody)
    await wrapper.get('[data-testid="open-route-tester-btn"]').trigger('click');
    await flushPromises();
    const dialog = wrapper.get('[data-testid="route-tester-dialog"]');
    expect(dialog.text()).toContain('在线路由模拟器');
    expect(dialog.find('.bezel-card').exists()).toBe(false);

    // BalancersPanel renders its own PanelHeaderCard with Observatory config action
    const { wrapper: balWrapper } = mountWithPlugins(BalancersPanel, {
      pinia: false,
      props: {
        balancers: [
          {
            id: 'bal-1',
            tag: 'hk-pool',
            strategy: 'leastPing',
            selector: ['hk-'],
            enabled: true,
            applyAllWorkers: true,
          },
        ],
        workers: [{ id: 'wk-1', name: 'HK-01', online: true }],
      },
      stubs: { ...DIALOG_STUBS, Switch: SwitchStub, Button: ButtonStub },
    });
    expect(balWrapper.text()).toContain('负载均衡');
    expect(balWrapper.find('[data-testid="open-observatory-modal-btn"]').exists()).toBe(true);
  });
});

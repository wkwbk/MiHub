import { beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import TransformSelector from '@/components/forms/TransformSelector.vue';
import RuleTemplateManager from '@/components/settings/sections/ServiceSettings/RuleTemplateManager.vue';
import VisualTransformCard from '@/components/settings/sections/ServiceSettings/VisualTransformCard.vue';
import { Select } from '@/components/ui/select/index.js';
import { useDataStore } from '@/stores/useDataStore.js';
import { createI18n, setLocale } from '@/i18n/index.js';
import { ButtonStub, CheckboxStub, NATIVE_SELECT_STUBS } from '../helpers/stubs.js';

// happy-dom 的 navigator.language 是 en-US，i18n 单例会据此选英文；
// 下面断言的是中文文案，所以先把语言钉死，否则断言随运行环境漂移。
beforeEach(() => {
  setLocale('zh-CN');
});

vi.mock('@/stores/useSettingsStore.js', () => ({
  useSettingsStore: () => ({
    config: {},
    setConfig: vi.fn(),
  }),
}));

function mountWithStore(component, options = {}) {
  const pinia = createPinia();
  setActivePinia(pinia);
  const dataStore = useDataStore();
  dataStore.ruleTemplates = options.ruleTemplates || [];
  return mount(component, {
    ...options,
    global: {
      plugins: [pinia],
      stubs: {
        teleport: true,
        ...options.global?.stubs,
      },
      ...options.global,
    },
  });
}

describe('Custom rule template UX regressions', () => {
  it('hides local custom templates when third-party backend only accepts remote config URLs', () => {
    const wrapper = mountWithStore(TransformSelector, {
      props: {
        modelValue: '',
        type: 'config',
        excludeBuiltinAssets: true,
      },
      ruleTemplates: [{ id: 'local-a', name: '本地模板 A', enabled: true, content: '[custom]\n' }],
    });

    const optionValues = wrapper.findAll('option').map((option) => option.attributes('value'));
    expect(optionValues).not.toContain('custom:local-a');
    expect(wrapper.text()).toContain('第三方订阅转换仅支持远程模板 URL');
    expect(wrapper.find('[data-testid="open-template-variables"]').exists()).toBe(false);
  });

  it('keeps template variable helper collapsed by default and expands on demand', async () => {
    const wrapper = mountWithStore(TransformSelector, {
      props: {
        modelValue: '',
        type: 'config',
      },
    });

    expect(wrapper.text()).toContain('模板变量说明');
    expect(wrapper.text()).toContain('适用于统一模板渲染。');
    expect(wrapper.text()).not.toContain('<%file_name%>');
    expect(wrapper.find('button[aria-expanded="false"]:not([role="combobox"])').exists()).toBe(true);

    await wrapper.find('button[aria-expanded="false"]:not([role="combobox"])').trigger('click');

    const helper = wrapper.text();
    expect(wrapper.find('button[aria-expanded="true"]:not([role="combobox"])').exists()).toBe(true);
    expect(helper).toContain('<%file_name%>');
    expect(helper).toContain('<%fileName%>');
    expect(helper).toContain('<%target_format%>');
    expect(helper).toContain('<%targetFormat%>');
    expect(helper).toContain('<%node_count%>');
    expect(helper).toContain('<%primary_strategy_chain%>');
    expect(helper).toContain('<%primaryStrategyChain%>');
    expect(helper).toContain('<%region_strategy_chain%>');
    expect(helper).toContain('<%regionStrategyChain%>');
    expect(helper).toContain('<%protocol_strategy_chain%>');
    expect(helper).toContain('<%protocolStrategyChain%>');
    expect(helper).toContain('<%all_strategy_groups%>');
    expect(helper).toContain('<%allStrategyGroups%>');
    expect(helper).toContain('<%region_group_names%>');
    expect(helper).toContain('<%regionGroupNames%>');
    expect(helper).toContain('<%region_group_counts%>');
    expect(helper).toContain('<%regionGroupCounts%>');
    expect(helper).toContain('<%region_group_list%>');
    expect(helper).toContain('<%regionGroupList%>');
    expect(helper).toContain('<%protocol_group_names%>');
    expect(helper).toContain('<%protocolGroupNames%>');
    expect(helper).toContain('<%protocol_group_counts%>');
    expect(helper).toContain('<%protocolGroupCounts%>');
    expect(helper).toContain('<%protocol_group_list%>');
    expect(helper).toContain('<%protocolGroupList%>');
  });

  it('模板变量说明会随语言切换即时更新（锁定 computed 的响应式依赖）', async () => {
    const wrapper = mountWithStore(TransformSelector, {
      props: {
        modelValue: '',
        type: 'config',
      },
    });

    await wrapper.find('button[aria-expanded="false"]:not([role="combobox"])').trigger('click');
    expect(wrapper.text()).toContain('代理节点片段');

    setLocale('en-US');
    await wrapper.vm.$nextTick();

    expect(wrapper.text()).toContain('Proxy node snippet');
    expect(wrapper.text()).not.toContain('代理节点片段');
    // 变量名本身是技术标记，任何语言下都不能被翻译掉
    expect(wrapper.text()).toContain('<%proxies%>');
  });

  it('warns when a selected custom: template no longer exists or is disabled', () => {
    const wrapper = mountWithStore(TransformSelector, {
      props: {
        modelValue: 'custom:missing-template',
        type: 'config',
        allowEmpty: false,
      },
      ruleTemplates: [{ id: 'other-template', name: '其他模板', enabled: true, content: '[custom]\n' }],
    });

    expect(wrapper.text()).toContain('当前引用的自定义规则模板不存在或已停用');
    expect(wrapper.text()).toContain('custom:missing-template');
  });

  it('prefills new custom rule templates with a complete editable standard template', async () => {
    const wrapper = mountWithStore(RuleTemplateManager, {
      ruleTemplates: [],
    });

    await wrapper
      .findAll('button')
      .find((button) => ['New template', '新建模板'].includes(button.text()))
      .trigger('click');
    const textareaValue = wrapper.find('textarea').element.value;

    expect(textareaValue).toContain('[custom]');
    expect(textareaValue).toContain('ruleset=🎯 全球直连,[]GEOIP,CN');
    expect(textareaValue).toContain('custom_proxy_group=🚀 节点选择`select`');
    expect(textareaValue).toContain('enable_rule_generator=true');
    expect(textareaValue).toContain('overwrite_original_rules=true');
  });

  it('VisualTransformCard exposes ruleSet input and rule reordering controls', async () => {
    const wrapper = mountWithStore(VisualTransformCard, {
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
        stubs: { ...NATIVE_SELECT_STUBS, Checkbox: CheckboxStub, Button: ButtonStub },
      },
    });
    await flushPromises();

    const rsInputs = wrapper.findAll('[data-testid="custom-rule-ruleset-input"]');
    expect(rsInputs).toHaveLength(2);
    expect(rsInputs[0].element.value).toBe('openai');

    await rsInputs[1].setValue('netflix, google');
    const emitted1 = wrapper.emitted('update:customVisualRules')?.slice(-1)[0][0];
    expect(emitted1.customRules[1].ruleSet).toEqual(['netflix', 'google']);

    const moveUpBtns = wrapper.findAll('[data-testid="move-custom-rule-up"]');
    await moveUpBtns[1].trigger('click');
    const emitted2 = wrapper.emitted('update:customVisualRules')?.slice(-1)[0][0];
    expect(emitted2.customRules[0].name).toBe('Rule B');
    expect(emitted2.customRules[1].name).toBe('Rule A');
  });

  it('RuleTemplateManager allows creating and switching to Clash YAML template type', async () => {
    const wrapper = mountWithStore(RuleTemplateManager, {
      global: {
        plugins: [createPinia(), createI18n({ initialLocale: 'zh-CN' })],
        stubs: { Teleport: true, Checkbox: CheckboxStub },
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
  });
});

import { describe, expect, it } from 'vitest';
import { mount } from '@vue/test-utils';
import AdvancedOptions from '@/components/modals/SubscriptionEditModal/AdvancedOptions.vue';
import { createI18n } from '@/i18n/index.js';

describe('AdvancedOptions', () => {
  it('renders subscription toggles with concise labels and Switch controls', () => {
    const wrapper = mount(AdvancedOptions, {
      props: {
        editingSubscription: {
          customUserAgent: '',
          notes: '',
          enableNodeCache: false,
          plusAsSpace: false,
          excludeTraffic: false,
        },
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
      },
    });

    expect(wrapper.text()).toContain('保护性缓存节点');
    expect(wrapper.text()).toContain('保存时不立即拉取');
    expect(wrapper.text()).toContain('+ 号转空格');
    expect(wrapper.text()).toContain('合并时不计算此机场流量');
    expect(wrapper.text()).toContain('自动刷新订阅');
    expect(wrapper.text()).toContain('拉取失败或空节点时使用上次缓存，避免节点清零');
    expect(wrapper.text()).toContain('仅保存配置，跳过新建或修改链接后的自动拉取');
    expect(wrapper.text()).toContain('将节点名中的 + 号显示为空格');
    expect(wrapper.text()).toContain('在多个机场订阅合并展示流量时，忽略此机场的流量信息');
    expect(wrapper.text()).toContain('Clash Proxy-Provider 直通挂载');
    expect(wrapper.find('[data-testid="subscription-clash-provider-switch"]').exists()).toBe(true);
    expect(wrapper.findAll('button[role="switch"]').length).toBe(6);
  });
});

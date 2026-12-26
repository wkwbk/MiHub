import { afterEach, describe, expect, it } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { nextTick } from 'vue';
import AdvancedOptions from '@/components/modals/SubscriptionEditModal/AdvancedOptions.vue';
import { createI18n } from '@/i18n/index.js';

describe('AdvancedOptions', () => {
  let wrapper = null;

  afterEach(() => {
    if (wrapper) {
      wrapper.unmount();
      wrapper = null;
    }
    document.body.innerHTML = '';
  });

  it('renders subscription toggles in a 2-column grid with SettingHelpTip popovers instead of inline prose', async () => {
    wrapper = mount(AdvancedOptions, {
      attachTo: document.body,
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
    expect(wrapper.text()).toContain('Clash Proxy-Provider 直通挂载');
    expect(wrapper.get('[data-testid="subscription-advanced-switches"]').classes()).toContain('sm:grid-cols-2');
    expect(wrapper.find('[data-testid="subscription-clash-provider-switch"]').exists()).toBe(true);
    expect(wrapper.findAll('button[role="switch"]').length).toBe(6);

    // Explanatory descriptions should be hidden by default inside SettingHelpTip popovers.
    expect(wrapper.text()).not.toContain('拉取失败或空节点时使用上次缓存，避免节点清零');
    expect(wrapper.text()).not.toContain('仅保存配置，跳过新建或修改链接后的自动拉取');
    expect(wrapper.text()).not.toContain('将节点名中的 + 号显示为空格');
    expect(wrapper.text()).not.toContain('在多个机场订阅合并展示流量时，忽略此机场的流量信息');
    expect(wrapper.text()).not.toContain('可配置 x-hwid、x-device-model、x-ver-os 等客户端参数；系统保护头将被忽略。');
    expect(wrapper.text()).not.toContain('填写机场官网或用户中心地址；未写协议时会自动按 https:// 打开。');

    await wrapper.get('[data-testid="sub-node-cache-tip"]').trigger('click');
    await flushPromises();
    await nextTick();
    expect(document.body.textContent).toContain('拉取失败或空节点时使用上次缓存，避免节点清零');

    await wrapper.get('[data-testid="sub-custom-headers-tip"]').trigger('click');
    await flushPromises();
    await nextTick();
    expect(document.body.textContent).toContain(
      '可配置 x-hwid、x-device-model、x-ver-os 等客户端参数；系统保护头将被忽略。',
    );

    await wrapper.get('[data-testid="sub-website-tip"]').trigger('click');
    await flushPromises();
    await nextTick();
    expect(document.body.textContent).toContain('填写机场官网或用户中心地址；未写协议时会自动按 https:// 打开。');
  });
});

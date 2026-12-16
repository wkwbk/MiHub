import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { nextTick, reactive } from 'vue';
import { flushPromises, mount } from '@vue/test-utils';
import BasicSettings from '@/components/settings/sections/BasicSettings.vue';
import GlobalSettings from '@/components/settings/sections/GlobalSettings.vue';
import { DEFAULT_SETTINGS } from '@/constants/default-settings.js';
import { createI18n } from '@/i18n/index.js';
import { PASSIVE_SELECT_STUBS } from '../helpers/stubs.js';

const showToast = vi.fn();

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({ showToast }),
}));


const mountBasicSettings = (settings, mountOptions = {}) => {
  const wrapper = mount(BasicSettings, {
    ...mountOptions,
    props: {
      settings,
      disguiseConfig: {
        enabled: false,
        pageType: 'default',
        redirectUrl: '',
      },
      'onUpdate:settings': (next) => {
        Object.assign(settings, next);
        wrapper.setProps({ settings: { ...settings } });
      },
    },
    global: {
      plugins: [createI18n({ initialLocale: 'zh-CN' })],
      stubs: {
        Switch: {
          template: '<div />',
        },
      },
    },
  });
  return wrapper;
};

describe('BasicSettings validation feedback', () => {
  beforeEach(() => {
    showToast.mockReset();
  });

  it('keeps reserved paths in the field and shows inline error state while allowing /sub and /panel', async () => {
    const wrapper = mountBasicSettings(
      {
        fileName: '',
        myToken: 'settings',
        profileToken: 'api',
        panelBasePath: '/panel/sub',
        enablePublicPage: true,
      },
      { attachTo: document.body },
    );

    await wrapper.vm.$nextTick();

    expect(wrapper.props().settings.myToken).toBe('settings');
    expect(wrapper.text()).toContain('系统保留路径不可用作订阅 URL 路径');
    expect(wrapper.text()).toContain('/panel 是系统保留路径，不可用作后台路径');
    expect(wrapper.props().settings.panelBasePath).toBe('/panel/sub');

    await wrapper.get('[data-testid="subscription-token-hint-trigger"]').trigger('click');
    await flushPromises();
    await nextTick();
    expect(document.body.textContent).toContain('/{URL路径}/{标识}');
    expect(document.body.textContent).toContain('旧链接将立即失效');

    const subWrapper = mountBasicSettings({
      fileName: 'MiHub',
      myToken: '',
      profileToken: 'sub',
      panelBasePath: '/panel',
      enablePublicPage: true,
    });
    await subWrapper.vm.$nextTick();
    expect(subWrapper.text()).not.toContain('系统保留路径不可用作订阅 URL 路径');
    expect(subWrapper.text()).not.toContain('不可用作后台路径');
    expect(subWrapper.text()).toContain('入口 /panel · 仪表盘 /panel/dashboard');
  });

  it('flags collision between panelBasePath and profileToken root segments', async () => {
    const wrapper = mountBasicSettings({
      fileName: 'MiHub',
      myToken: '',
      profileToken: 'feed',
      panelBasePath: '/feed',
      enablePublicPage: true,
    });
    await wrapper.vm.$nextTick();

    expect(wrapper.text()).toContain('后台路径与订阅路径前缀不能相同');
  });

  it('allows URL path-safe symbol characters in subscription tokens for stronger secrets', async () => {
    const wrapper = mountBasicSettings({
      fileName: '',
      myToken: '!luckyss',
      profileToken: 'profile:token!$&()*+,;=@',
      panelBasePath: '',
      enablePublicPage: true,
    });

    await wrapper.vm.$nextTick();

    expect(wrapper.props().settings.myToken).toBe('!luckyss');
    expect(wrapper.props().settings.profileToken).toBe('profile:token!$&()*+,;=@');
    expect(wrapper.text()).not.toContain('Token 仅允许');
  });

  it('still rejects token characters that break a single URL path segment', async () => {
    const wrapper = mountBasicSettings({
      fileName: '',
      myToken: 'bad/token',
      profileToken: 'bad?token',
      panelBasePath: '',
      enablePublicPage: true,
    });

    await wrapper.vm.$nextTick();

    expect(wrapper.text()).toContain('不能包含斜杠、问号、井号或空白字符');
  });

  it('handles live editing and clearing of mytoken and profileToken without throwing', async () => {
    const settings = reactive({
      fileName: 'MiHub',
      myToken: '',
      profileToken: 'profiles',
      panelBasePath: '',
      enablePublicPage: true,
    });
    const wrapper = mountBasicSettings(settings);
    const mytokenInput = wrapper.find('input#setting-mytoken');
    const profileTokenInput = wrapper.find('input#setting-profileToken');

    await mytokenInput.setValue('my-token-1');
    await mytokenInput.setValue('');
    await mytokenInput.setValue('login');
    await profileTokenInput.setValue('share-token-1');
    await profileTokenInput.setValue('');
    await profileTokenInput.setValue('api');

    expect(showToast).toHaveBeenCalledWith(expect.stringContaining('系统保留路径'), 'error');
  });

  it('generates a valid UUID token for mytoken only and keeps profileToken as a plain URL path input', async () => {
    const settings = reactive({
      fileName: 'MiHub',
      myToken: '',
      profileToken: 'profiles',
      panelBasePath: '',
      enablePublicPage: true,
    });
    const wrapper = mountBasicSettings(settings);
    const uuidPattern = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

    await wrapper.find('[data-testid="generate-mytoken-btn"]').trigger('click');
    expect(settings.myToken).toMatch(uuidPattern);
    expect(wrapper.find('[data-testid="generate-profileToken-btn"]').exists()).toBe(false);
  });

  it('renders panelBasePath input directly without a fixed leading slash overlay and shows live preview', async () => {
    const wrapper = mountBasicSettings({
      fileName: 'MiHub',
      myToken: '',
      profileToken: 'sub',
      panelBasePath: '/LISIR',
      enablePublicPage: true,
    });
    await wrapper.vm.$nextTick();

    const input = wrapper.get('input#setting-panelBasePath');
    const panelLabelRow = wrapper.get('label[for="setting-panelBasePath"]').element.parentElement;
    expect(panelLabelRow?.querySelectorAll('button')).toHaveLength(1);
    expect(input.classes()).not.toContain('pl-9');
    expect(input.attributes('placeholder')).toBe('默认: /panel');
    expect(input.element.parentElement?.querySelector('span')?.textContent?.trim()).not.toBe('/');
    expect(wrapper.text()).toContain('入口 /LISIR · 仪表盘 /LISIR/dashboard');
  });

  it('GlobalSettings renders and updates defaultPrefixSettings.prependTagName', async () => {
    let model = {
      ...structuredClone(DEFAULT_SETTINGS),
      defaultPrefixSettings: {
        ...DEFAULT_SETTINGS.defaultPrefixSettings,
        prependTagName: false,
      },
    };
    const wrapper = mount(GlobalSettings, {
      props: {
        settings: model,
        'onUpdate:settings': (next) => {
          model = next;
          wrapper.setProps({ settings: next });
        },
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          ...PASSIVE_SELECT_STUBS,
          OperatorChain: true,
        },
      },
    });

    expect(wrapper.text()).toContain('订阅标签名附加前缀开关');
    const selects = wrapper.findAllComponents(PASSIVE_SELECT_STUBS.Select);
    expect(selects.length).toBeGreaterThanOrEqual(4);
    await selects[2].vm.$emit('update:modelValue', 'true');
    await nextTick();
    expect(model.defaultPrefixSettings.prependTagName).toBe(true);
  });
});

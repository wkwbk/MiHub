import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { nextTick, reactive } from 'vue';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import MySubscriptionsView from '@/views/MySubscriptionsView.vue';
import { createI18n } from '@/i18n/index.js';
import { useDataStore } from '@/stores/useDataStore.js';
import { mountWithPlugins } from '../helpers/mount.js';

vi.mock('@/components/modals/LogModal.vue', () => ({ default: { template: '<div />' } }));
vi.mock('@/components/modals/ProfileModal.vue', () => ({
  default: { template: '<div />' },
}));
vi.mock('@/components/modals/NodePreview/NodePreviewModal.vue', () => ({
  default: { template: '<div />' },
}));
vi.mock('@/utils/network-error.js', () => ({
  showNetworkError: vi.fn(),
  isNetworkError: vi.fn(() => false),
}));
vi.mock('@/components/modals/QRCodeModal.vue', () => ({
  default: { template: '<div />' },
}));
vi.mock('@/components/modals/CopyLinkModal.vue', () => ({
  default: { template: '<div />' },
}));

const route = reactive({ query: {}, path: '/panel/settings' });

vi.mock('vue-router', async () => {
  const actual = await vi.importActual('vue-router');
  return {
    ...actual,
    useRoute: () => route,
    useRouter: () => ({ push: vi.fn(), replace: vi.fn() }),
  };
});

// VTU 为了匹配 stub 名称会触发 defineAsyncComponent 的 loader，stub 并不能阻止真实模块被动态加载；
// 直接 mock 模块本身，避免测试结束后仍有真实 import 在途。
vi.mock('@/components/modals/TagManagementModal.vue', () => ({
  default: { name: 'TagManagementModal', template: '<div />' },
}));

const scrollSpy = vi.fn();

function mountView() {
  const wrapper = mount(MySubscriptionsView, {
    global: {
      plugins: [createPinia(), createI18n({ initialLocale: 'zh-CN' })],
      stubs: {
        ProfilePanel: true,
        Modal: true,
        LogModal: true,
        ProfileModal: true,
        NodePreviewModal: true,
        QRCodeModal: true,
        CopyLinkModal: true,
      },
    },
  });
  return wrapper;
}

describe('MySubscriptionsView 深链 focus (?focus=profiles)', () => {
  beforeEach(() => {
    scrollSpy.mockClear();
    route.query = {};
    route.path = '/panel/profiles';
    setActivePinia(createPinia());
    useDataStore().profiles = [];
    Element.prototype.scrollIntoView = scrollSpy;
  });

  it('exposes a stable anchor for the profiles section', () => {
    const wrapper = mountView();
    expect(wrapper.find('[data-testid="profiles-section"]').exists()).toBe(true);
  });

  it('scrolls to the profiles section when ?focus=profiles', async () => {
    route.query = { focus: 'profiles' };
    const wrapper = mountView();
    await wrapper.vm.$nextTick();

    expect(scrollSpy).toHaveBeenCalled();
  });

  it('does not scroll when no focus is requested', async () => {
    const wrapper = mountView();
    await wrapper.vm.$nextTick();

    expect(scrollSpy).not.toHaveBeenCalled();
  });

  it('ignores an unrecognised focus value', async () => {
    route.query = { focus: 'mytoken' };
    const wrapper = mountView();
    await wrapper.vm.$nextTick();

    // mytoken belongs to the settings page, not the subscriptions page.
    expect(scrollSpy).not.toHaveBeenCalled();
  });

  it('clears filters, switches page, highlights ProfileCard, and scrolls for ?focus=<profileId>', async () => {
    localStorage.setItem('profilesPPS', '6');
    const pinia = createPinia();
    setActivePinia(pinia);
    const dataStore = useDataStore();
    dataStore.profiles = Array.from({ length: 10 }, (_, idx) => ({
      id: `prof-${idx + 1}`,
      name: `Profile ${idx + 1}`,
      enabled: true,
      isPublic: true,
      downloadCount: 0,
      subscriptions: [],
      manualNodes: [],
      subProfiles: [],
      tags: idx === 8 ? ['VIP'] : ['General'],
    }));

    route.query = { focus: 'prof-9' };
    const { wrapper } = mountWithPlugins(MySubscriptionsView, {
      pinia,
      stubs: {
        Modal: true,
        LogModal: true,
        ProfileModal: true,
        NodePreviewModal: true,
        QRCodeModal: true,
        CopyLinkModal: true,
      },
    });

    await flushPromises();
    await nextTick();
    await flushPromises();

    const targetCard = wrapper.find('[data-profile-id="prof-9"]');
    expect(targetCard.exists()).toBe(true);
    expect(targetCard.classes()).toContain('ring-2');
    expect(scrollSpy).toHaveBeenCalled();

    await wrapper.get('[data-testid="profile-search"]').setValue('Profile 9');
    await nextTick();
    expect(wrapper.find('[data-profile-id="prof-2"]').exists()).toBe(false);

    route.query = { focus: 'prof-2' };
    await flushPromises();
    await nextTick();
    await flushPromises();

    expect(wrapper.find('[data-profile-id="prof-2"]').exists()).toBe(true);
    expect(wrapper.find('[data-profile-id="prof-2"]').classes()).toContain('ring-2');
    localStorage.removeItem('profilesPPS');
  });
});

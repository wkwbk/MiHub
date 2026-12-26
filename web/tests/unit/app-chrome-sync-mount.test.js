import { beforeEach, describe, expect, it, vi } from 'vitest';
import { mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { createMemoryHistory, createRouter } from 'vue-router';
import App from '@/App.vue';
import { createI18n } from '@/i18n/index.js';
import { useDataStore } from '@/stores/useDataStore.js';
import { useSessionStore } from '@/stores/useSessionStore.js';
import { useVersionStore } from '@/stores/useVersionStore.js';

vi.mock('@/components/ui/ConfirmDialog.vue', () => ({
  default: { name: 'ConfirmDialog', render: () => null },
}));

vi.mock('@/components/ui/Toast.vue', () => ({
  default: { name: 'Toast', render: () => null },
}));

vi.mock('@/components/ui/DesktopContextMenu.vue', () => ({
  default: { name: 'DesktopContextMenu', render: () => null },
}));

vi.mock('@/components/modals/VersionChangelogModal.vue', () => ({
  default: { name: 'VersionChangelogModal', render: () => null },
}));

vi.mock('@/components/layout/DesktopTitleBar.vue', () => ({
  default: { name: 'DesktopTitleBar', render: () => null },
}));

vi.mock('@/components/layout/DesktopSidebar.vue', () => ({
  default: { name: 'DesktopSidebar', render: () => null },
}));

vi.mock('@/views/SubscriptionPortalView.vue', () => ({
  default: { name: 'SubscriptionPortalView', render: () => null },
}));

vi.mock('@/i18n/locales/zh-CN-admin.js', () => ({ default: {} }));

vi.mock('@/router/index.js', () => ({
  configureAuthGuard: vi.fn(),
  translateRouteTitle: () => '外部节点',
  prefetchRoute: vi.fn(),
}));

vi.mock('@/lib/api/auth.js', () => ({
  login: vi.fn().mockResolvedValue({ success: false }),
  logoutSession: vi.fn().mockResolvedValue({ success: true }),
}));

vi.mock('@/lib/api/resources.js', () => ({
  fetchInitialData: vi.fn().mockResolvedValue({ success: false }),
}));

vi.mock('@/lib/api/settings.js', () => ({
  fetchPublicConfig: vi.fn().mockResolvedValue({ success: false }),
}));

describe('App.vue synchronous chrome mounting', () => {
  beforeEach(() => {
    setActivePinia(createPinia());
  });

  it('mounts NavBar and its h-14 flow spacer synchronously on initial logged-in render', async () => {
    const pinia = createPinia();
    setActivePinia(pinia);

    const sessionStore = useSessionStore();
    vi.spyOn(sessionStore, 'checkSession').mockResolvedValue(undefined);
    sessionStore.sessionState = 'loggedIn';

    const dataStore = useDataStore();
    vi.spyOn(dataStore, 'fetchData').mockResolvedValue(true);

    const versionStore = useVersionStore();
    vi.spyOn(versionStore, 'checkVersion').mockResolvedValue(undefined);

    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        {
          path: '/panel/sources',
          name: 'NodeSources',
          component: { template: '<div data-testid="sources-stub" />' },
          meta: { requiresAuth: true, hasWorkspaceSubnav: true },
        },
      ],
    });
    await router.push('/panel/sources');
    await router.isReady();

    const wrapper = mount(App, {
      global: {
        plugins: [pinia, router, createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          RouteErrorBoundary: { template: '<div><slot /></div>' },
          RouteProgressBar: true,
          Footer: true,
          NavActionGroup: true,
          RouterView: false,
        },
      },
    });

    // Assert synchronously before flushPromises() so an async NavBar would fail
    expect(wrapper.find('header.app-nav-bar').exists()).toBe(true);
    const spacer = wrapper.find('[aria-hidden="true"].h-14.shrink-0');
    expect(spacer.exists()).toBe(true);
    expect(wrapper.find('main').exists()).toBe(true);

    wrapper.unmount();
  });
});

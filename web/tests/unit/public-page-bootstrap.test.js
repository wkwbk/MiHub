import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { createMemoryHistory, createRouter } from 'vue-router';
import { VueQueryPlugin } from '@tanstack/vue-query';
import {
  consumeBootstrappedPublicPageData,
  PUBLIC_BOOTSTRAP_SCRIPT_ID,
  readBootstrappedPublicData,
} from '@/utils/public-bootstrap.js';
import { createAppQueryClient } from '@/lib/query-client.js';

function createDeferred() {
  let resolve;
  let reject;
  const promise = new Promise((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

function injectPublicBootstrap(payload) {
  const existing = document.getElementById(PUBLIC_BOOTSTRAP_SCRIPT_ID);
  if (existing) existing.remove();
  const script = document.createElement('script');
  script.id = PUBLIC_BOOTSTRAP_SCRIPT_ID;
  script.type = 'application/json';
  script.textContent = JSON.stringify(payload);
  document.body.appendChild(script);
  return script;
}

function makeSampleBootstrapPayload(overrides = {}) {
  return {
    pathname: '/',
    authenticated: false,
    publicConfig: {
      enablePublicPage: true,
      isLoginPath: false,
      hasCustomPanelPath: false,
      turnstile: { siteKey: '', enableForGuestbook: false, enableForLogin: false },
      customPage: {
        enabled: false,
        useDefaultLayout: true,
        hideBranding: false,
        hideHeader: false,
        hideFooter: false,
      },
    },
    publicProfiles: {
      success: true,
      data: [
        {
          id: 'p1',
          linkId: 'p1',
          name: '直出公开订阅',
          description: '零闪烁首屏卡片',
          tags: ['高速'],
          shortLink: '',
          subscriptionCount: 2,
          manualNodeCount: 3,
        },
      ],
      config: {
        profileToken: 'sub',
        hero: {
          title1: '首屏直出',
          title2: '无需等待',
          description: '服务端注入完整公开页载荷',
        },
        defaultLocale: 'zh-CN',
        customPage: { enabled: false },
      },
    },
    clients: {
      success: true,
      data: {
        enabled: true,
        items: [
          {
            id: 'c1',
            name: 'BootClient',
            icon: '🚀',
            description: 'Client from bootstrap',
            platforms: ['windows'],
            url: 'https://example.com/client',
            enabled: true,
          },
        ],
      },
    },
    cores: {
      success: true,
      data: {
        enabled: true,
        items: [
          {
            id: 'core1',
            name: 'BootCore',
            category: 'multipurpose',
            tags: ['VLESS'],
            description: 'Core from bootstrap',
            url: 'https://example.com/core',
            icon: '⚡',
            enabled: true,
          },
        ],
      },
    },
    links: {
      success: true,
      data: {
        enabled: true,
        items: [
          {
            id: 'l1',
            name: 'BootLink',
            category: 'speedtest',
            description: 'Link from bootstrap',
            url: 'https://example.com/link',
            icon: '🌐',
            enabled: true,
          },
        ],
      },
    },
    ...overrides,
  };
}

function mockAppAsyncDependencies() {
  vi.doMock('@/components/layout/NavBar.vue', () => ({
    __esModule: true,
    default: { name: 'NavBar', template: '<div data-testid="navbar-stub" />' },
  }));
  vi.doMock('@/components/ui/Toast.vue', () => ({
    __esModule: true,
    default: { name: 'Toast', template: '<div />' },
  }));
  vi.doMock('@/components/ui/ConfirmDialog.vue', () => ({
    __esModule: true,
    default: { name: 'ConfirmDialog', template: '<div />' },
  }));
  vi.doMock('@/components/ui/DesktopContextMenu.vue', () => ({
    __esModule: true,
    default: { name: 'DesktopContextMenu', template: '<div />' },
  }));
  vi.doMock('@/components/modals/VersionChangelogModal.vue', () => ({
    __esModule: true,
    default: { name: 'VersionChangelogModal', template: '<div />' },
  }));
  vi.doMock('@/i18n/locales/zh-CN-admin.js', () => ({
    __esModule: true,
    default: {},
  }));
}

describe('public page bootstrap & single-stage loading', () => {
  beforeEach(() => {
    window.history.replaceState({}, '', '/');
    document.body.innerHTML = '';
    setActivePinia(createPinia());
  });

  afterEach(() => {
    document.body.innerHTML = '';
    window.history.replaceState({}, '', '/');
    vi.restoreAllMocks();
    vi.resetModules();
  });

  it('validates path, JSON integrity, and single-consume semantics in public-bootstrap helpers', () => {
    expect(readBootstrappedPublicData()).toBeNull();

    injectPublicBootstrap(makeSampleBootstrapPayload());
    expect(readBootstrappedPublicData()?.authenticated).toBe(false);

    window.history.replaceState({}, '', '/panel/dashboard');
    expect(readBootstrappedPublicData()).toBeNull();
    expect(consumeBootstrappedPublicPageData()).toBeNull();

    window.history.replaceState({}, '', '/');
    const firstConsume = consumeBootstrappedPublicPageData();
    expect(firstConsume?.publicProfiles?.data?.[0]?.name).toBe('直出公开订阅');
    expect(consumeBootstrappedPublicPageData()).toBeNull();

    const script = document.getElementById(PUBLIC_BOOTSTRAP_SCRIPT_ID);
    script.textContent = '{invalid-json';
    delete script.dataset.publicPageConsumed;
    expect(readBootstrappedPublicData()).toBeNull();

    // Login path bootstrap matching (/panel & /m-gate)
    window.history.replaceState({}, '', '/m-gate/');
    injectPublicBootstrap({
      pathname: '/m-gate',
      authenticated: false,
      publicConfig: {
        enablePublicPage: true,
        isLoginPath: true,
        hasCustomPanelPath: true,
        panelBasePath: '/m-gate',
      },
    });
    const loginBoot = readBootstrappedPublicData();
    expect(loginBoot?.pathname).toBe('/m-gate');
    expect(loginBoot?.publicConfig?.isLoginPath).toBe(true);
    expect(consumeBootstrappedPublicPageData()).toBeNull();

    window.history.replaceState({}, '', '/panel');
    expect(readBootstrappedPublicData()).toBeNull();
  });

  it('Entrance.vue renders LoginView synchronously from /m-gate bootstrap without async card or fullscreen loading', async () => {
    window.history.replaceState({}, '', '/m-gate');
    injectPublicBootstrap({
      pathname: '/m-gate',
      authenticated: false,
      publicConfig: {
        enablePublicPage: true,
        isLoginPath: true,
        hasCustomPanelPath: true,
        panelBasePath: '/m-gate',
        turnstile: { siteKey: '', enableForGuestbook: false, enableForLogin: false },
        customPage: {
          enabled: false,
          useDefaultLayout: true,
          hideBranding: false,
          hideHeader: false,
          hideFooter: false,
        },
      },
    });

    const { useSessionStore } = await import('@/stores/useSessionStore.js');
    const Entrance = (await import('@/views/Entrance.vue')).default;
    const pinia = createPinia();
    setActivePinia(pinia);
    const session = useSessionStore();
    expect(session.sessionState).toBe('loggedOut');
    expect(session.hasBootstrappedSession).toBe(true);
    expect(session.verifiedPanelBasePath).toBe('/m-gate');

    const router = createRouter({
      history: createMemoryHistory(),
      routes: [{ path: '/:pathMatch(.*)*', name: 'Entrance', component: Entrance, meta: { isPublic: true } }],
    });
    await router.push('/m-gate');
    await router.isReady();

    const wrapper = mount(Entrance, {
      global: {
        plugins: [pinia, router],
        stubs: {
          TurnstileWidget: true,
        },
      },
    });

    expect(wrapper.find('[data-testid="async-panel-loading"]').exists()).toBe(false);
    expect(wrapper.find('input[type="password"]').exists()).toBe(true);
    wrapper.unmount();
  });

  it('LogsCenterView switches across workers, audit, and errors subtabs synchronously without async loading cards', async () => {
    vi.doMock('@/components/log-center/SystemLogsPanel.vue', () => ({
      default: { name: 'SystemLogsPanel', template: '<div data-testid="panel-system" />' },
    }));
    vi.doMock('@/components/log-center/WorkerLogsPanel.vue', () => ({
      default: { name: 'WorkerLogsPanel', template: '<div data-testid="panel-workers" />' },
    }));
    vi.doMock('@/components/log-center/AuditLogsPanel.vue', () => ({
      default: { name: 'AuditLogsPanel', template: '<div data-testid="panel-audit" />' },
    }));
    vi.doMock('@/components/log-center/ErrorReportsPanel.vue', () => ({
      default: { name: 'ErrorReportsPanel', template: '<div data-testid="panel-errors" />' },
    }));
    vi.doMock('@/stores/useToastStore.js', () => ({
      useToastStore: () => ({ showToast: vi.fn() }),
    }));

    const LogsCenterView = (await import('@/views/LogsCenterView.vue')).default;
    const pinia = createPinia();
    setActivePinia(pinia);
    const wrapper = mount(LogsCenterView, {
      global: {
        plugins: [pinia],
      },
    });

    expect(wrapper.find('[data-testid="panel-system"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="async-panel-loading"]').exists()).toBe(false);

    await wrapper.get('[data-testid="logs-tab-workers"]').trigger('click');
    expect(wrapper.find('[data-testid="panel-workers"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="async-panel-loading"]').exists()).toBe(false);

    await wrapper.get('[data-testid="logs-tab-audit"]').trigger('click');
    expect(wrapper.find('[data-testid="panel-audit"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="async-panel-loading"]').exists()).toBe(false);

    await wrapper.get('[data-testid="logs-tab-errors"]').trigger('click');
    expect(wrapper.find('[data-testid="panel-errors"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="async-panel-loading"]').exists()).toBe(false);

    wrapper.unmount();
  });

  it('hydrates useSessionStore immediately from __MIHUB_PUBLIC_BOOTSTRAP__ for both guest and authenticated sessions', async () => {
    injectPublicBootstrap(makeSampleBootstrapPayload({ authenticated: false }));
    let { useSessionStore } = await import('@/stores/useSessionStore.js');
    setActivePinia(createPinia());
    let store = useSessionStore();
    expect(store.sessionState).toBe('loggedOut');
    expect(store.hasBootstrappedSession).toBe(true);
    expect(store.publicConfig.enablePublicPage).toBe(true);

    vi.resetModules();
    injectPublicBootstrap(
      makeSampleBootstrapPayload({
        authenticated: true,
        publicConfig: {
          enablePublicPage: true,
          isLoginPath: false,
          hasCustomPanelPath: true,
          panelBasePath: '/m-gate',
        },
      }),
    );
    ({ useSessionStore } = await import('@/stores/useSessionStore.js'));
    setActivePinia(createPinia());
    store = useSessionStore();
    expect(store.sessionState).toBe('loggedIn');
    expect(store.hasBootstrappedSession).toBe(true);
    expect(store.panelBasePath).toBe('/m-gate');
    expect(store.verifiedPanelBasePath).toBe('/m-gate');
  });

  it('PublicProfilesView renders bootstrapped data synchronously with zero GET requests and preserves data without skeleton fallback on revisit', async () => {
    const apiGetMock = vi.fn().mockResolvedValue({ success: true, data: [] });
    const apiPostMock = vi.fn().mockResolvedValue({ github: {}, appstore: {} });

    vi.doMock('@/lib/http.js', () => ({
      api: {
        get: apiGetMock,
        post: apiPostMock,
      },
    }));
    vi.doMock('@/stores/useToastStore.js', () => ({
      useToastStore: () => ({ showToast: vi.fn() }),
    }));

    injectPublicBootstrap(makeSampleBootstrapPayload());
    const PublicProfilesView = (await import('@/views/PublicProfilesView.vue')).default;
    const pinia = createPinia();
    setActivePinia(pinia);
    const queryClient = createAppQueryClient();

    const wrapper = mount(PublicProfilesView, {
      global: {
        plugins: [pinia, [VueQueryPlugin, { queryClient }]],
        stubs: {
          ProfileGrid: {
            props: ['profiles'],
            template: '<div data-testid="profile-grid">{{ profiles[0]?.name }}</div>',
          },
          AnnouncementCard: true,
          GuestbookModal: true,
          QuickImportModal: true,
          NodePreviewModal: true,
        },
      },
    });

    await flushPromises();
    expect(wrapper.find('[data-testid="public-profiles-skeleton"]').exists()).toBe(false);
    expect(wrapper.text()).toContain('首屏直出');
    expect(wrapper.text()).toContain('直出公开订阅');
    expect(wrapper.text()).toContain('BootClient');
    expect(wrapper.text()).toContain('BootCore');
    expect(wrapper.text()).toContain('BootLink');
    expect(apiGetMock).not.toHaveBeenCalled();

    wrapper.unmount();

    // Simulate navigating back to `/` later when bootstrap was already consumed and cache is stale/refetched
    const profilesDeferred = createDeferred();
    apiGetMock.mockImplementation((url) => {
      if (url === '/api/public/profiles') return profilesDeferred.promise;
      return Promise.resolve({ success: true, data: { enabled: false, items: [] } });
    });
    await queryClient.invalidateQueries({ queryKey: ['public', 'profiles'] });

    const revisitWrapper = mount(PublicProfilesView, {
      global: {
        plugins: [pinia, [VueQueryPlugin, { queryClient }]],
        stubs: {
          ProfileGrid: {
            props: ['profiles'],
            template: '<div data-testid="profile-grid">{{ profiles[0]?.name }}</div>',
          },
          AnnouncementCard: true,
          GuestbookModal: true,
          QuickImportModal: true,
          NodePreviewModal: true,
        },
      },
    });

    await revisitWrapper.vm.$nextTick();
    expect(revisitWrapper.find('[data-testid="public-profiles-skeleton"]').exists()).toBe(false);
    expect(revisitWrapper.text()).toContain('直出公开订阅');

    profilesDeferred.resolve({
      success: true,
      data: [{ id: 'p2', linkId: 'p2', name: '后台刷新后的订阅', tags: [], subscriptionCount: 1, manualNodeCount: 0 }],
      config: { hero: { title1: '首屏直出', title2: '无需等待', description: '已刷新' } },
    });
    await flushPromises();
    expect(revisitWrapper.text()).toContain('后台刷新后的订阅');
    revisitWrapper.unmount();
  });

  it('HomeView renders PublicProfilesView directly without async card fallback, and falls back to skeleton only when session is loading without bootstrap', async () => {
    const HomeView = (await import('@/views/HomeView.vue')).default;
    const { useSessionStore } = await import('@/stores/useSessionStore.js');

    const pinia = createPinia();
    setActivePinia(pinia);
    const session = useSessionStore();
    session.sessionState = 'loading';

    const router = createRouter({
      history: createMemoryHistory(),
      routes: [{ path: '/', name: 'Home', component: HomeView, meta: { isPublic: true } }],
    });
    await router.push('/');
    await router.isReady();

    const loadingWrapper = mount(HomeView, {
      global: {
        plugins: [pinia, router, [VueQueryPlugin, { queryClient: createAppQueryClient() }]],
        stubs: {
          PublicProfilesView: { template: '<div data-testid="direct-public-view" />' },
        },
      },
    });
    expect(loadingWrapper.find('[data-testid="public-profiles-skeleton"]').exists()).toBe(true);
    expect(loadingWrapper.find('[data-testid="async-panel-loading"]').exists()).toBe(false);
    loadingWrapper.unmount();

    session.sessionState = 'loggedOut';
    const readyWrapper = mount(HomeView, {
      global: {
        plugins: [pinia, router, [VueQueryPlugin, { queryClient: createAppQueryClient() }]],
        stubs: {
          PublicProfilesView: { template: '<div data-testid="direct-public-view" />' },
        },
      },
    });
    expect(readyWrapper.find('[data-testid="direct-public-view"]').exists()).toBe(true);
    expect(readyWrapper.find('[data-testid="async-panel-loading"]').exists()).toBe(false);
    readyWrapper.unmount();
  });

  it('App.vue skips checkSession and defers dataStore.fetchData when visiting "/" with bootstrap, and never shows fullscreen Globe on "/"', async () => {
    const fetchInitialDataMock = vi.fn().mockResolvedValue({ success: false, errorType: 'auth' });
    const fetchPublicConfigMock = vi.fn().mockResolvedValue({ success: true, data: { enablePublicPage: true } });

    vi.doMock('@/lib/api/resources.js', () => ({
      fetchInitialData: fetchInitialDataMock,
    }));
    vi.doMock('@/lib/api/settings.js', () => ({
      fetchPublicConfig: fetchPublicConfigMock,
    }));
    vi.doMock('@/lib/api/auth.js', () => ({
      login: vi.fn(),
      logoutSession: vi.fn().mockResolvedValue({ success: true }),
    }));
    mockAppAsyncDependencies();

    // 1. Authenticated bootstrap on `/`: skips checkSession, skips fullscreen spinner, defers dataStore.fetchData until admin route
    injectPublicBootstrap(makeSampleBootstrapPayload({ authenticated: true }));
    const App = (await import('@/App.vue')).default;
    const { useSessionStore } = await import('@/stores/useSessionStore.js');
    const { useDataStore } = await import('@/stores/useDataStore.js');
    const { useVersionStore } = await import('@/stores/useVersionStore.js');

    const pinia = createPinia();
    setActivePinia(pinia);
    const sessionStore = useSessionStore();
    const checkSessionSpy = vi.spyOn(sessionStore, 'checkSession');
    const dataStore = useDataStore();
    const fetchDataSpy = vi.spyOn(dataStore, 'fetchData').mockResolvedValue(true);
    vi.spyOn(useVersionStore(), 'checkVersion').mockResolvedValue(undefined);

    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        {
          path: '/',
          name: 'Home',
          component: { template: '<div data-testid="home-stub" />' },
          meta: { isPublic: true },
        },
        {
          path: '/panel/dashboard',
          name: 'Dashboard',
          component: { template: '<div data-testid="dash-stub" />' },
          meta: { requiresAuth: true },
        },
      ],
    });
    await router.push('/');
    await router.isReady();

    const wrapper = mount(App, {
      global: {
        plugins: [pinia, router],
        stubs: {
          RouteErrorBoundary: { template: '<div><slot /></div>' },
          Header: { template: '<div data-testid="header-stub" />' },
          Footer: { template: '<div data-testid="footer-stub" />' },
          RouteProgressBar: true,
        },
      },
    });
    await flushPromises();

    expect(checkSessionSpy).not.toHaveBeenCalled();
    expect(fetchDataSpy).not.toHaveBeenCalled();
    expect(wrapper.find('[role="status"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="home-stub"]').exists()).toBe(true);

    await router.push('/panel/dashboard');
    await flushPromises();
    expect(fetchDataSpy).toHaveBeenCalledTimes(1);
    wrapper.unmount();

    // 2. Fallback mode (no bootstrap) with sessionState === 'loading' on `/`: still must NOT show fullscreen Globe spinner
    vi.resetModules();
    document.body.innerHTML = '';
    vi.doMock('@/lib/api/resources.js', () => ({
      fetchInitialData: () => new Promise(() => {}),
    }));
    vi.doMock('@/lib/api/settings.js', () => ({
      fetchPublicConfig: () => new Promise(() => {}),
    }));
    mockAppAsyncDependencies();
    const AppFallback = (await import('@/App.vue')).default;
    const { useSessionStore: useSessionFallback } = await import('@/stores/useSessionStore.js');
    const pinia2 = createPinia();
    setActivePinia(pinia2);
    const session2 = useSessionFallback();
    expect(session2.sessionState).toBe('loading');

    const router2 = createRouter({
      history: createMemoryHistory(),
      routes: [
        {
          path: '/',
          name: 'Home',
          component: { template: '<div data-testid="home-loading-stub" />' },
          meta: { isPublic: true },
        },
      ],
    });
    await router2.push('/');
    await router2.isReady();

    const fallbackWrapper = mount(AppFallback, {
      global: {
        plugins: [pinia2, router2],
        stubs: {
          RouteErrorBoundary: { template: '<div><slot /></div>' },
          Header: { template: '<div data-testid="header-stub" />' },
          Footer: { template: '<div data-testid="footer-stub" />' },
          RouteProgressBar: true,
        },
      },
    });
    await fallbackWrapper.vm.$nextTick();

    expect(fallbackWrapper.find('[role="status"]').exists()).toBe(false);
    expect(fallbackWrapper.find('[data-testid="home-loading-stub"]').exists()).toBe(true);
    expect(fallbackWrapper.find('[data-testid="header-stub"]').exists()).toBe(false);
    expect(fallbackWrapper.find('[data-testid="footer-stub"]').exists()).toBe(false);
    await flushPromises();
    fallbackWrapper.unmount();
  });
});

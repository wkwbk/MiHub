import { beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { createMemoryHistory, createRouter } from 'vue-router';
import App from '@/App.vue';
import { useSessionStore } from '@/stores/useSessionStore.js';
import { useDataStore } from '@/stores/useDataStore.js';
import { useVersionStore } from '@/stores/useVersionStore.js';

vi.mock('vue', async (importOriginal) => {
  const actual = await importOriginal();
  return {
    ...actual,
    defineAsyncComponent: () => ({ name: 'AsyncComponentStub', render: () => null }),
  };
});

vi.mock('@/i18n/locales/zh-CN-admin.js', () => ({ default: {} }));

vi.mock('@/router/index.js', () => ({
  configureAuthGuard: vi.fn(),
  translateRouteTitle: () => 'MiHub',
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

function makeRouter() {
  return createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/', name: 'Home', component: { render: () => null }, meta: { isPublic: true } },
      { path: '/panel/dashboard', name: 'Dashboard', component: { render: () => null }, meta: { requiresAuth: true } },
    ],
  });
}

async function mountApp({ path, sessionState }) {
  const pinia = createPinia();
  setActivePinia(pinia);

  const sessionStore = useSessionStore();
  vi.spyOn(sessionStore, 'checkSession').mockResolvedValue(undefined);
  sessionStore.sessionState = sessionState;
  sessionStore.publicConfig = {
    enablePublicPage: true,
    isLoginPath: false,
    hasCustomPanelPath: false,
    turnstile: { siteKey: '', enableForGuestbook: false, enableForLogin: false },
    customPage: {
      enabled: true,
      useDefaultLayout: false,
      hideBranding: true,
      hideHeader: true,
      hideFooter: true,
    },
  };

  const dataStore = useDataStore();
  vi.spyOn(dataStore, 'fetchData').mockResolvedValue(undefined);

  const versionStore = useVersionStore();
  vi.spyOn(versionStore, 'checkVersion').mockResolvedValue(undefined);

  const router = makeRouter();
  await router.push(path);
  await router.isReady();

  const wrapper = mount(App, {
    shallow: true,
    global: {
      plugins: [pinia, router],
      stubs: {
        RouteErrorBoundary: { template: '<div><slot /></div>' },
        RouterView: false,
      },
    },
  });
  await flushPromises();
  return wrapper;
}

describe('App.vue custom page full-width container guard', () => {
  beforeEach(() => {
    setActivePinia(createPinia());
  });

  it('keeps centered app-page-container when logged in on admin dashboard even when customPage disables default layout', async () => {
    const wrapper = await mountApp({ path: '/panel/dashboard', sessionState: 'loggedIn' });
    const main = wrapper.find('main');
    expect(main.classes()).not.toContain('min-h-dvh');
    expect(main.find('.app-page-container').exists()).toBe(true);
    wrapper.unmount();
  });

  it('allows full-width container for logged-in layout previewing "/"', async () => {
    const wrapper = await mountApp({ path: '/', sessionState: 'loggedIn' });
    const main = wrapper.find('main');
    expect(main.classes()).toContain('min-h-dvh');
    expect(main.find('.app-page-container').exists()).toBe(false);
    wrapper.unmount();
  });

  it('allows full-width container for logged-out public visitors on "/"', async () => {
    const wrapper = await mountApp({ path: '/', sessionState: 'loggedOut' });
    const main = wrapper.find('main');
    expect(main.classes()).toContain('min-h-dvh');
    expect(main.classes()).not.toContain('app-page-container');
    wrapper.unmount();
  });
});

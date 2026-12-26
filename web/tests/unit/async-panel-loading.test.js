import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { defineComponent, h } from 'vue';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query';
import { createMemoryHistory, createRouter } from 'vue-router';
import { createI18n } from '@/i18n/index.js';
import { buildPanelRoutes } from '@/router/index.js';
import { defineAsyncPanel } from '@/utils/async-panel.js';
import {
  NODE_SOURCES_ACTIVE_TAB_STORAGE_KEY,
  SUBSCRIPTION_HUB_ACTIVE_TAB_STORAGE_KEY,
} from '@/utils/workspace-tab-memory.js';

const { createDeferred, profilesDeferred, analyticsDeferred, subGroupsDeferred } = vi.hoisted(() => {
  const makeDeferred = () => {
    let resolve;
    let reject;
    const promise = new Promise((res, rej) => {
      resolve = res;
      reject = rej;
    });
    return { promise, resolve, reject };
  };
  return {
    createDeferred: makeDeferred,
    profilesDeferred: makeDeferred(),
    analyticsDeferred: makeDeferred(),
    subGroupsDeferred: makeDeferred(),
  };
});

vi.mock('@/views/MembersView.vue', () => ({
  __esModule: true,
  __isTeleport: false,
  default: { name: 'MembersView', template: '<div data-testid="sync-members">Users</div>' },
}));

vi.mock('@/views/ManualNodesView.vue', () => ({
  __esModule: true,
  __isTeleport: false,
  default: { name: 'ManualNodesView', template: '<div data-testid="sync-manual-nodes">Manual Nodes</div>' },
}));

vi.mock('@/views/SubscriptionGroupsView.vue', async () => {
  await subGroupsDeferred.promise;
  return {
    __esModule: true,
    __isTeleport: false,
    default: { name: 'SubscriptionGroupsView', template: '<div data-testid="async-sub-groups">Sub Groups</div>' },
  };
});

vi.mock('@/views/MySubscriptionsView.vue', async () => {
  await profilesDeferred.promise;
  return {
    __esModule: true,
    __isTeleport: false,
    default: { name: 'MySubscriptionsView', template: '<div data-testid="async-my-subs">My Subs</div>' },
  };
});

vi.mock('@/components/analytics/DashboardAnalyticsPanel.vue', async () => {
  await analyticsDeferred.promise;
  return {
    __esModule: true,
    __isTeleport: false,
    default: { name: 'DashboardAnalyticsPanel', template: '<div data-testid="async-analytics">Analytics</div>' },
  };
});

vi.mock('@/lib/agent-api.js', async (importOriginal) => {
  const actual = await importOriginal();
  return {
    ...actual,
    fetchAgentWorkers: vi.fn().mockResolvedValue({ success: true, workers: [] }),
    fetchAgentCerts: vi.fn().mockResolvedValue({ success: true, certs: [] }),
  };
});

import SubscriptionHubView from '@/views/SubscriptionHubView.vue';
import NodeSourcesView from '@/views/NodeSourcesView.vue';
import DashboardView from '@/views/DashboardView.vue';

describe('defineAsyncPanel & async workspace tab loading states', () => {
  let pinia;

  beforeEach(() => {
    sessionStorage.clear();
    localStorage.clear();
    pinia = createPinia();
    setActivePinia(pinia);
  });

  afterEach(() => {
    sessionStorage.clear();
    localStorage.clear();
  });

  function mountWithPlugins(Component, { router, stubs = {} } = {}) {
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    const plugins = [pinia, createI18n({ initialLocale: 'zh-CN' }), [VueQueryPlugin, { queryClient }]];
    if (router) {
      plugins.splice(1, 0, router);
    }
    const wrapper = mount(Component, {
      global: {
        plugins,
        stubs,
      },
    });
    return wrapper;
  }

  async function createTestRouter(initialPath) {
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [{ path: '/', component: { render: () => h('div') } }, ...buildPanelRoutes('/panel')],
    });
    await router.push(initialPath);
    await router.isReady();
    return router;
  }

  it('renders loading fallback immediately (delay: 0) while async panel chunk is pending and swaps on resolve', async () => {
    const deferred = createDeferred();
    const AsyncComp = defineAsyncPanel(() => deferred.promise);
    const Host = defineComponent({
      render: () => h(AsyncComp),
    });

    const wrapper = mountWithPlugins(Host);
    await wrapper.vm.$nextTick();

    expect(wrapper.find('[data-testid="async-panel-loading"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="resolved-panel"]').exists()).toBe(false);

    deferred.resolve(
      defineComponent({
        render: () => h('div', { 'data-testid': 'resolved-panel' }, 'Ready'),
      }),
    );
    await flushPromises();

    expect(wrapper.find('[data-testid="async-panel-loading"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="resolved-panel"]').exists()).toBe(true);
  });

  it('renders error fallback when a non-chunk error occurs', async () => {
    const AsyncComp = defineAsyncPanel(() => Promise.reject(new Error('network failure')));
    const Host = defineComponent({
      render: () => h(AsyncComp),
    });

    const wrapper = mountWithPlugins(Host);
    await flushPromises();

    expect(wrapper.find('[data-testid="async-panel-loading"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="async-panel-error"]').exists()).toBe(true);
  });

  it('SubscriptionHubView renders default users tab synchronously and shows loading fallback for pending profiles tab', async () => {
    const router = await createTestRouter('/panel/subscriptions');
    const wrapper = mountWithPlugins(SubscriptionHubView, { router });
    await flushPromises();

    // Default users tab renders synchronously without loading card
    expect(wrapper.find('[data-testid="sync-members"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="async-panel-loading"]').exists()).toBe(false);

    // Switch to profiles while MySubscriptionsView chunk is still pending
    await wrapper.get('[data-testid="subscription-hub-tab-profiles"]').trigger('mousedown', { button: 0 });
    await wrapper.vm.$nextTick();

    expect(wrapper.find('[data-testid="async-panel-loading"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="async-my-subs"]').exists()).toBe(false);

    profilesDeferred.resolve();
    await flushPromises();

    expect(wrapper.find('[data-testid="async-panel-loading"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="async-my-subs"]').exists()).toBe(true);
  });

  it('DashboardView shows loading fallback while DashboardAnalyticsPanel chunk is pending and swaps on resolve', async () => {
    const router = await createTestRouter('/panel/dashboard');
    const wrapper = mountWithPlugins(DashboardView, {
      router,
      stubs: {
        StatCards: true,
        RightPanel: true,
      },
    });
    await flushPromises();

    await wrapper.get('[data-testid="dashboard-tab-analytics"]').trigger('mousedown', { button: 0 });
    await wrapper.vm.$nextTick();

    expect(wrapper.find('[data-testid="async-panel-loading"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="async-analytics"]').exists()).toBe(false);

    analyticsDeferred.resolve();
    await flushPromises();

    expect(wrapper.find('[data-testid="async-panel-loading"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="async-analytics"]').exists()).toBe(true);
  });

  it('prefetchRoute prefetches the remembered subscription tab chunk from sessionStorage', async () => {
    vi.resetModules();
    const profilesLoaderSpy = vi.fn(() => ({
      __esModule: true,
      default: { name: 'MySubscriptionsView', template: '<div />' },
    }));
    const hubLoaderSpy = vi.fn(() => ({
      __esModule: true,
      default: { name: 'SubscriptionHubView', template: '<div />' },
    }));

    vi.doMock('@/views/SubscriptionHubView.vue', hubLoaderSpy);
    vi.doMock('@/views/MySubscriptionsView.vue', profilesLoaderSpy);

    sessionStorage.setItem(SUBSCRIPTION_HUB_ACTIVE_TAB_STORAGE_KEY, 'profiles');
    const { prefetchRoute } = await import('@/router/index.js');
    prefetchRoute('/panel/subscriptions');
    await flushPromises();

    expect(hubLoaderSpy).toHaveBeenCalledTimes(1);
    expect(profilesLoaderSpy).toHaveBeenCalledTimes(1);

    vi.doUnmock('@/views/SubscriptionHubView.vue');
    vi.doUnmock('@/views/MySubscriptionsView.vue');
    vi.resetModules();
  });

  it('NodeSourcesView reuses module-level SubscriptionGroupsView singleton across first-level remounts without re-showing skeleton', async () => {
    sessionStorage.setItem(NODE_SOURCES_ACTIVE_TAB_STORAGE_KEY, 'airports');
    const router1 = await createTestRouter('/panel/sources');
    const firstMount = mountWithPlugins(NodeSourcesView, { router: router1 });
    await firstMount.vm.$nextTick();

    expect(firstMount.find('[data-testid="async-panel-loading"]').exists()).toBe(true);
    subGroupsDeferred.resolve();
    await flushPromises();

    expect(firstMount.find('[data-testid="async-panel-loading"]').exists()).toBe(false);
    expect(firstMount.find('[data-testid="async-sub-groups"]').exists()).toBe(true);
    firstMount.unmount();

    // Simulate switching away to another 1st-level route and coming back to /panel/sources (airports tab)
    const router2 = await createTestRouter('/panel/sources');
    const secondMount = mountWithPlugins(NodeSourcesView, { router: router2 });
    await secondMount.vm.$nextTick();

    expect(secondMount.find('[data-testid="async-panel-loading"]').exists()).toBe(false);
    expect(secondMount.find('[data-testid="async-sub-groups"]').exists()).toBe(true);
    secondMount.unmount();
  });
});

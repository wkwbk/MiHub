import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { createMemoryHistory, createRouter } from 'vue-router';
import { createI18n } from '@/i18n/index.js';
import { MAIN_NAV_DEFINITIONS } from '@/constants/navigation.js';
import { SUBSCRIPTION_HUB_ACTIVE_TAB_STORAGE_KEY } from '@/utils/workspace-tab-memory.js';
import { buildPanelRoutes } from '@/router/index.js';
import SubscriptionHubView from '@/views/SubscriptionHubView.vue';
import NavBar from '@/components/layout/NavBar.vue';
import DesktopSidebar from '@/components/layout/DesktopSidebar.vue';
import NavActionGroup from '@/components/layout/NavActionGroup.vue';

vi.mock('@/views/ManualNodesView.vue', () => ({
  __esModule: true,
  __isTeleport: false,
  default: { name: 'ManualNodesView', template: '<div data-testid="stub-manual-nodes" />' },
}));
vi.mock('@/views/SubscriptionGroupsView.vue', () => ({
  __esModule: true,
  __isTeleport: false,
  default: { name: 'SubscriptionGroupsView', template: '<div data-testid="stub-subscription-groups" />' },
}));
vi.mock('@/views/MySubscriptionsView.vue', () => ({
  __esModule: true,
  __isTeleport: false,
  default: { name: 'MySubscriptionsView', template: '<div data-testid="stub-my-subscriptions" />' },
}));

describe('SubscriptionHubView and reorganized main navigation', () => {
  let pinia;
  const mountedWrappers = [];

  beforeEach(() => {
    sessionStorage.clear();
    localStorage.clear();
    pinia = createPinia();
    setActivePinia(pinia);
  });

  afterEach(() => {
    while (mountedWrappers.length > 0) {
      mountedWrappers.pop()?.unmount();
    }
    sessionStorage.clear();
    localStorage.clear();
  });

  async function createTestRouter(initialPath = '/panel/subscriptions') {
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [{ path: '/', name: 'Home', component: { template: '<div />' } }, ...buildPanelRoutes('/panel')],
    });
    await router.push(initialPath);
    await router.isReady();
    return router;
  }

  it('defines 5 canonical main nav items in order with Logs Center promoted to main navigation', () => {
    expect(MAIN_NAV_DEFINITIONS.map((item) => item.name)).toEqual([
      '仪表盘',
      '订阅管理',
      '主机管理',
      '日志中心',
      '设置',
    ]);
    expect(MAIN_NAV_DEFINITIONS.map((item) => item.subPath)).toEqual([
      '/dashboard',
      '/subscriptions',
      '/hosts',
      '/logs',
      '/settings',
    ]);
  });

  it('renders 订阅组 / 订阅源 / 节点库 / 分发成员 tabs in order, syncs active state from ?tab=, and updates query via router.replace', async () => {
    const router = await createTestRouter('/panel/subscriptions');
    const wrapper = mount(SubscriptionHubView, {
      global: {
        plugins: [pinia, router, createI18n({ initialLocale: 'zh-CN' })],
      },
    });
    mountedWrappers.push(wrapper);
    await flushPromises();

    const tabs = wrapper.findAll('[data-testid^="subscription-hub-tab-"]');
    expect(tabs.map((tab) => tab.text().trim())).toEqual(['订阅组', '订阅源', '节点库', '分发成员']);
    expect(wrapper.get('[data-testid="subscription-hub-tab-profiles"]').attributes('data-state')).toBe('active');
    expect(wrapper.find('[data-testid="stub-my-subscriptions"]').exists()).toBe(true);

    await wrapper.get('[data-testid="subscription-hub-tab-sources"]').trigger('mousedown', { button: 0 });
    await flushPromises();
    expect(router.currentRoute.value.path).toBe('/panel/subscriptions');
    expect(router.currentRoute.value.query.tab).toBe('sources');
    expect(sessionStorage.getItem(SUBSCRIPTION_HUB_ACTIVE_TAB_STORAGE_KEY)).toBe('sources');
    expect(wrapper.get('[data-testid="subscription-hub-tab-sources"]').attributes('data-state')).toBe('active');
    expect(wrapper.find('[data-testid="stub-subscription-groups"]').exists()).toBe(true);

    await wrapper.get('[data-testid="subscription-hub-tab-nodes"]').trigger('mousedown', { button: 0 });
    await flushPromises();
    expect(router.currentRoute.value.path).toBe('/panel/subscriptions');
    expect(router.currentRoute.value.query.tab).toBe('nodes');
    expect(sessionStorage.getItem(SUBSCRIPTION_HUB_ACTIVE_TAB_STORAGE_KEY)).toBe('nodes');
    expect(wrapper.get('[data-testid="subscription-hub-tab-nodes"]').attributes('data-state')).toBe('active');
    expect(wrapper.find('[data-testid="stub-manual-nodes"]').exists()).toBe(true);

    await wrapper.get('[data-testid="subscription-hub-tab-profiles"]').trigger('mousedown', { button: 0 });
    await flushPromises();
    expect(router.currentRoute.value.query.tab).toBeUndefined();
    expect(sessionStorage.getItem(SUBSCRIPTION_HUB_ACTIVE_TAB_STORAGE_KEY)).toBe('profiles');
  });

  it('keeps 订阅管理 nav item active on /panel/subscriptions across all ?tab= states', async () => {
    const router = await createTestRouter('/panel/subscriptions?tab=profiles');
    const navBar = mount(NavBar, {
      props: { isLoggedIn: true },
      global: {
        plugins: [pinia, router, createI18n({ initialLocale: 'zh-CN' })],
      },
    });
    mountedWrappers.push(navBar);

    const desktopSidebar = mount(DesktopSidebar, {
      global: {
        plugins: [pinia, router, createI18n({ initialLocale: 'zh-CN' })],
      },
    });
    mountedWrappers.push(desktopSidebar);

    const isSubscriptionItemActive = (wrapper) =>
      wrapper
        .findAll('a')
        .filter((a) => a.text().includes('订阅管理'))
        .every((a) => a.classes().includes('bg-active') || a.classes().includes('nav-mobile-item-active'));

    expect(isSubscriptionItemActive(navBar)).toBe(true);
    expect(isSubscriptionItemActive(desktopSidebar)).toBe(true);

    await router.push('/panel/subscriptions?tab=sources');
    await flushPromises();
    expect(isSubscriptionItemActive(navBar)).toBe(true);
    expect(isSubscriptionItemActive(desktopSidebar)).toBe(true);
  });

  it('configures hasWorkspaceSubnav on SubscriptionHub route', () => {
    const routes = buildPanelRoutes('/panel');
    const hubRoute = routes.find((item) => item.name === 'SubscriptionHub');
    expect(hubRoute?.path).toBe('/panel/subscriptions');
    expect(hubRoute?.meta?.hasWorkspaceSubnav).toBe(true);
  });

  it('removes standalone analytics and logs buttons from NavActionGroup when logged in', async () => {
    const router = await createTestRouter('/panel/logs');
    const wrapper = mount(NavActionGroup, {
      props: { isLoggedIn: true },
      global: {
        plugins: [pinia, router, createI18n({ initialLocale: 'zh-CN' })],
      },
    });
    mountedWrappers.push(wrapper);

    expect(wrapper.find('[data-testid="nav-analytics-btn"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="nav-logs-btn"]').exists()).toBe(false);
  });
});

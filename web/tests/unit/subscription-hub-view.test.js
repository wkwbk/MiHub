import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { createMemoryHistory, createRouter } from 'vue-router';
import { createI18n } from '@/i18n/index.js';
import { MAIN_NAV_DEFINITIONS } from '@/constants/navigation.js';
import {
  NODE_SOURCES_ACTIVE_TAB_STORAGE_KEY,
  SUBSCRIPTION_HUB_ACTIVE_TAB_STORAGE_KEY,
} from '@/utils/workspace-tab-memory.js';
import { buildPanelRoutes } from '@/router/index.js';
import SubscriptionHubView from '@/views/SubscriptionHubView.vue';
import NodeSourcesView from '@/views/NodeSourcesView.vue';
import NavBar from '@/components/layout/NavBar.vue';
import DesktopSidebar from '@/components/layout/DesktopSidebar.vue';
import NavActionGroup from '@/components/layout/NavActionGroup.vue';

vi.mock('@/lib/agent-api.js', async (importOriginal) => {
  const actual = await importOriginal();
  return {
    ...actual,
    fetchAgentWorkers: vi.fn().mockResolvedValue({ success: true, workers: [] }),
    fetchAgentInbounds: vi.fn().mockResolvedValue({ success: true, inbounds: [] }),
  };
});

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
vi.mock('@/views/MembersView.vue', () => ({
  __esModule: true,
  __isTeleport: false,
  default: { name: 'MembersView', template: '<div data-testid="stub-members" />' },
}));

describe('SubscriptionHubView and reorganized main navigation', () => {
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

  async function createTestRouter(initialPath = '/panel/subscriptions') {
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [{ path: '/', name: 'Home', component: { template: '<div />' } }, ...buildPanelRoutes('/panel')],
    });
    await router.push(initialPath);
    await router.isReady();
    return router;
  }

  it('defines 5 canonical main nav items in order with Self-Hosted before External Nodes and Logs Center tucked under Dashboard', () => {
    expect(MAIN_NAV_DEFINITIONS.map((item) => item.name)).toEqual([
      '仪表盘',
      '订阅管理',
      '自建节点',
      '外部节点',
      '设置',
    ]);
    expect(MAIN_NAV_DEFINITIONS.map((item) => item.subPath)).toEqual([
      '/dashboard',
      '/subscriptions',
      '/hosts',
      '/sources',
      '/settings',
    ]);
  });

  it('renders 订阅链接 / 方案 tabs in order and defaults to users', async () => {
    const router = await createTestRouter('/panel/subscriptions');
    const wrapper = mount(SubscriptionHubView, {
      global: {
        plugins: [pinia, router, createI18n({ initialLocale: 'zh-CN' })],
      },
    });
    await flushPromises();

    const tabs = wrapper.findAll('[data-testid^="subscription-hub-tab-"]');
    expect(tabs.map((tab) => tab.text().trim())).toEqual(['订阅链接', '方案']);
    expect(wrapper.get('[data-testid="subscription-hub-tab-users"]').attributes('data-state')).toBe('active');
    expect(wrapper.find('[data-testid="stub-members"]').exists()).toBe(true);

    await wrapper.get('[data-testid="subscription-hub-tab-profiles"]').trigger('mousedown', { button: 0 });
    await flushPromises();
    expect(router.currentRoute.value.path).toBe('/panel/subscriptions');
    expect(router.currentRoute.value.query.tab).toBe('profiles');
    expect(sessionStorage.getItem(SUBSCRIPTION_HUB_ACTIVE_TAB_STORAGE_KEY)).toBe('profiles');
    expect(wrapper.get('[data-testid="subscription-hub-tab-profiles"]').attributes('data-state')).toBe('active');
    expect(wrapper.find('[data-testid="stub-my-subscriptions"]').exists()).toBe(true);

    await wrapper.get('[data-testid="subscription-hub-tab-users"]').trigger('mousedown', { button: 0 });
    await flushPromises();
    expect(router.currentRoute.value.query.tab).toBeUndefined();
    expect(sessionStorage.getItem(SUBSCRIPTION_HUB_ACTIVE_TAB_STORAGE_KEY)).toBe('users');
  });

  it('renders 独立节点 / 机场订阅 tabs in NodeSourcesView and keeps nav highlight on 外部节点', async () => {
    const router = await createTestRouter('/panel/sources');
    const wrapper = mount(NodeSourcesView, {
      global: {
        plugins: [pinia, router, createI18n({ initialLocale: 'zh-CN' })],
      },
    });
    await flushPromises();

    const tabs = wrapper.findAll('[data-testid^="node-sources-tab-"]');
    expect(tabs.map((tab) => tab.text().trim())).toEqual(['独立节点', '机场订阅']);
    expect(wrapper.get('[data-testid="node-sources-tab-nodes"]').attributes('data-state')).toBe('active');
    expect(wrapper.find('[data-testid="stub-manual-nodes"]').exists()).toBe(true);

    await wrapper.get('[data-testid="node-sources-tab-airports"]').trigger('mousedown', { button: 0 });
    await flushPromises();
    expect(router.currentRoute.value.path).toBe('/panel/sources');
    expect(router.currentRoute.value.query.tab).toBe('airports');
    expect(sessionStorage.getItem(NODE_SOURCES_ACTIVE_TAB_STORAGE_KEY)).toBe('airports');
    expect(wrapper.get('[data-testid="node-sources-tab-airports"]').attributes('data-state')).toBe('active');
    expect(wrapper.find('[data-testid="stub-subscription-groups"]').exists()).toBe(true);

    await wrapper.get('[data-testid="node-sources-tab-nodes"]').trigger('mousedown', { button: 0 });
    await flushPromises();
    expect(router.currentRoute.value.query.tab).toBeUndefined();
    expect(sessionStorage.getItem(NODE_SOURCES_ACTIVE_TAB_STORAGE_KEY)).toBe('nodes');
  });

  it('keeps 用户管理 / 外部节点 nav items active on their workspace sub-tabs', async () => {
    const router = await createTestRouter('/panel/subscriptions?tab=profiles');
    const navBar = mount(NavBar, {
      props: { isLoggedIn: true },
      global: {
        plugins: [pinia, router, createI18n({ initialLocale: 'zh-CN' })],
      },
    });

    const desktopSidebar = mount(DesktopSidebar, {
      global: {
        plugins: [pinia, router, createI18n({ initialLocale: 'zh-CN' })],
      },
    });

    const isNavItemActive = (wrapper, label) =>
      wrapper
        .findAll('a')
        .filter((a) => a.text().includes(label))
        .every(
          (a) =>
            a.classes().includes('bg-active') ||
            a.classes().includes('bezel-pill-active') ||
            a.classes().includes('nav-mobile-item-active'),
        );

    expect(isNavItemActive(navBar, '用户管理')).toBe(true);
    expect(isNavItemActive(desktopSidebar, '用户管理')).toBe(true);

    await router.push('/panel/subscriptions?tab=users');
    await flushPromises();
    expect(isNavItemActive(navBar, '用户管理')).toBe(true);
    expect(isNavItemActive(desktopSidebar, '用户管理')).toBe(true);

    await router.push('/panel/sources?tab=nodes');
    await flushPromises();
    expect(isNavItemActive(navBar, '外部节点')).toBe(true);
    expect(isNavItemActive(desktopSidebar, '外部节点')).toBe(true);
  });

  it('configures hasWorkspaceSubnav on SubscriptionHub and NodeSources routes', () => {
    const routes = buildPanelRoutes('/panel');
    const hubRoute = routes.find((item) => item.name === 'SubscriptionHub');
    const sourcesRoute = routes.find((item) => item.name === 'NodeSources');
    expect(hubRoute?.path).toBe('/panel/subscriptions');
    expect(hubRoute?.meta?.hasWorkspaceSubnav).toBe(true);
    expect(sourcesRoute?.path).toBe('/panel/sources');
    expect(sourcesRoute?.meta?.hasWorkspaceSubnav).toBe(true);
  });

  it('removes standalone analytics and logs buttons from NavActionGroup when logged in', async () => {
    const router = await createTestRouter('/panel/dashboard?tab=logs');
    const wrapper = mount(NavActionGroup, {
      props: { isLoggedIn: true },
      global: {
        plugins: [pinia, router, createI18n({ initialLocale: 'zh-CN' })],
      },
    });

    expect(wrapper.find('[data-testid="nav-analytics-btn"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="nav-logs-btn"]').exists()).toBe(false);
  });
});

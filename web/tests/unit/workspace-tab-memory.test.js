import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query';
import { createMemoryHistory, createRouter } from 'vue-router';
import { createI18n } from '@/i18n/index.js';
import { buildPanelRoutes } from '@/router/index.js';
import {
  AGENT_HUB_ACTIVE_TAB_STORAGE_KEY,
  DASHBOARD_ACTIVE_TAB_STORAGE_KEY,
  LOGS_CENTER_ACTIVE_TAB_STORAGE_KEY,
  NODE_SOURCES_ACTIVE_TAB_STORAGE_KEY,
  SUBSCRIPTION_HUB_ACTIVE_TAB_STORAGE_KEY,
} from '@/utils/workspace-tab-memory.js';
import DashboardView from '@/views/DashboardView.vue';
import SubscriptionHubView from '@/views/SubscriptionHubView.vue';
import NodeSourcesView from '@/views/NodeSourcesView.vue';
import LogsCenterView from '@/views/LogsCenterView.vue';
import AgentHubView from '@/views/AgentHubView.vue';

const { httpGetMock, agentRequestMock, fetchSystemLogsMock, fetchAuditLogsMock, fetchErrorReportsMock } = vi.hoisted(
  () => ({
    httpGetMock: vi.fn(),
    agentRequestMock: vi.fn(),
    fetchSystemLogsMock: vi.fn(),
    fetchAuditLogsMock: vi.fn(),
    fetchErrorReportsMock: vi.fn(),
  }),
);

vi.mock('@/lib/http.js', () => ({
  api: {
    get: (...args) => httpGetMock(...args),
    post: vi.fn(),
    patch: vi.fn(),
    put: vi.fn(),
    del: vi.fn(),
    delete: vi.fn(),
  },
  request: (...args) => agentRequestMock(...args),
  APIError: class APIError extends Error {},
}));

vi.mock('@/lib/agent-api.js', async (importOriginal) => {
  const actual = await importOriginal();
  return {
    ...actual,
    fetchAgentConfig: vi.fn().mockResolvedValue({ success: true, config: { enabled: false, endpoint: '' } }),
    fetchProbeCores: vi.fn().mockResolvedValue([]),
    fetchAgentWorkers: vi.fn().mockResolvedValue({ success: true, workers: [] }),
    fetchAgentCerts: vi.fn().mockResolvedValue({ success: true, certs: [] }),
    fetchAgentWorkerLogs: vi.fn().mockResolvedValue({ entries: [] }),
    fetchAgentCoreCapabilities: vi.fn().mockResolvedValue({ success: false }),
    reconnectAgentWorker: vi.fn(),
    sendAgentWorkerCommand: vi.fn(),
  };
});

vi.mock('@/lib/system-logs-api.js', () => ({
  fetchSystemLogs: (...args) => fetchSystemLogsMock(...args),
  clearSystemLogs: vi.fn().mockResolvedValue({ success: true }),
  updateSystemLogSettings: vi.fn().mockResolvedValue({}),
  downloadSystemLogFile: vi.fn(),
  fetchErrorReports: (...args) => fetchErrorReportsMock(...args),
  clearErrorReports: vi.fn().mockResolvedValue({ success: true }),
  fetchAuditLogs: (...args) => fetchAuditLogsMock(...args),
  clearAuditLogs: vi.fn().mockResolvedValue({ success: true }),
  downloadDiagnosticsBundle: vi.fn(),
}));

vi.mock('@/components/analytics/DashboardAnalyticsPanel.vue', () => ({
  __esModule: true,
  __isTeleport: false,
  default: { name: 'DashboardAnalyticsPanel', template: '<div data-testid="stub-analytics-panel" />' },
}));
vi.mock('@/components/modals/ImportModal.vue', () => ({
  __esModule: true,
  __isTeleport: false,
  default: { name: 'ImportModal', template: '<div />' },
}));
vi.mock('@/components/modals/ProfileModal.vue', () => ({
  __esModule: true,
  __isTeleport: false,
  default: { name: 'ProfileModal', template: '<div />' },
}));
vi.mock('@/components/modals/LogModal.vue', () => ({
  __esModule: true,
  __isTeleport: false,
  default: { name: 'LogModal', template: '<div />' },
}));
vi.mock('@/components/modals/QRCodeModal.vue', () => ({
  __esModule: true,
  __isTeleport: false,
  default: { name: 'QRCodeModal', template: '<div />' },
}));

vi.mock('@/components/log-center/WorkerLogsPanel.vue', () => ({
  __esModule: true,
  __isTeleport: false,
  default: { name: 'WorkerLogsPanel', template: '<div data-testid="stub-worker-logs" />' },
}));
vi.mock('@/components/log-center/AccessLogsPanel.vue', () => ({
  __esModule: true,
  __isTeleport: false,
  default: { name: 'AccessLogsPanel', template: '<div data-testid="stub-access-logs" />' },
}));
vi.mock('@/components/log-center/AuditLogsPanel.vue', () => ({
  __esModule: true,
  __isTeleport: false,
  default: { name: 'AuditLogsPanel', template: '<div data-testid="stub-audit-logs" />' },
}));
vi.mock('@/components/log-center/ErrorReportsPanel.vue', () => ({
  __esModule: true,
  __isTeleport: false,
  default: { name: 'ErrorReportsPanel', template: '<div data-testid="stub-error-reports" />' },
}));

vi.mock('@/components/agents/DomainsCertsTab.vue', () => ({
  __esModule: true,
  __isTeleport: false,
  default: { name: 'DomainsCertsTab', template: '<div data-testid="stub-domains-certs" />' },
}));
vi.mock('@/components/agents/InboundListTab.vue', () => ({
  __esModule: true,
  __isTeleport: false,
  default: { name: 'InboundListTab', template: '<div />' },
}));
vi.mock('@/components/agents/HostOverridesTab.vue', () => ({
  __esModule: true,
  __isTeleport: false,
  default: { name: 'HostOverridesTab', template: '<div />' },
}));
vi.mock('@/components/agents/GlobalOutboundsTab.vue', () => ({
  __esModule: true,
  __isTeleport: false,
  default: { name: 'GlobalOutboundsTab', template: '<div />' },
}));
vi.mock('@/components/agents/RoutingProfilesTab.vue', () => ({
  __esModule: true,
  __isTeleport: false,
  default: { name: 'RoutingProfilesTab', template: '<div />' },
}));
vi.mock('@/components/agents/modals/InboundEditorModal.vue', () => ({
  __esModule: true,
  __isTeleport: false,
  default: { name: 'InboundEditorModal', template: '<div />' },
}));
vi.mock('@/components/agents/modals/InboundTemplateModal.vue', () => ({
  __esModule: true,
  __isTeleport: false,
  default: { name: 'InboundTemplateModal', template: '<div />' },
}));
vi.mock('@/components/agents/modals/HostOverrideModal.vue', () => ({
  __esModule: true,
  __isTeleport: false,
  default: { name: 'HostOverrideModal', template: '<div />' },
}));
vi.mock('@/components/agents/modals/GlobalOutboundModal.vue', () => ({
  __esModule: true,
  __isTeleport: false,
  default: { name: 'GlobalOutboundModal', template: '<div />' },
}));
vi.mock('@/components/agents/modals/RoutingProfileEditorModal.vue', () => ({
  __esModule: true,
  __isTeleport: false,
  default: { name: 'RoutingProfileEditorModal', template: '<div />' },
}));
vi.mock('@/components/agents/modals/BalancerEditorModal.vue', () => ({
  __esModule: true,
  __isTeleport: false,
  default: { name: 'BalancerEditorModal', template: '<div />' },
}));
vi.mock('@/components/agents/modals/CoreManagerModal.vue', () => ({
  __esModule: true,
  __isTeleport: false,
  default: { name: 'CoreManagerModal', template: '<div />' },
}));
vi.mock('@/components/agents/modals/DiagnosticsModal.vue', () => ({
  __esModule: true,
  __isTeleport: false,
  default: { name: 'DiagnosticsModal', template: '<div />' },
}));
vi.mock('@/components/agents/modals/OnboardHostModal.vue', () => ({
  __esModule: true,
  __isTeleport: false,
  default: { name: 'OnboardHostModal', template: '<div />' },
}));
vi.mock('@/components/agents/modals/HostGroupsModal.vue', () => ({
  __esModule: true,
  __isTeleport: false,
  default: { name: 'HostGroupsModal', template: '<div />' },
}));
vi.mock('@/components/agents/modals/WorkerLogsModal.vue', () => ({
  __esModule: true,
  __isTeleport: false,
  default: { name: 'WorkerLogsModal', template: '<div />' },
}));
vi.mock('@/components/agents/modals/MasterOpsModals.vue', () => ({
  __esModule: true,
  __isTeleport: false,
  default: { name: 'MasterOpsModals', template: '<div />' },
}));
vi.mock('@/components/agents/modals/NetDiagModal.vue', () => ({
  __esModule: true,
  __isTeleport: false,
  default: { name: 'NetDiagModal', template: '<div />' },
}));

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

describe('Unified Strategy A workspace tab memory (URL sync + sessionStorage)', () => {
  let pinia;
  const mountedWrappers = [];

  beforeEach(() => {
    sessionStorage.clear();
    localStorage.clear();
    pinia = createPinia();
    setActivePinia(pinia);
    httpGetMock.mockReset().mockResolvedValue({ success: true, data: {} });
    agentRequestMock.mockReset().mockResolvedValue({ success: true });
    fetchSystemLogsMock.mockReset().mockResolvedValue({ entries: [], total: 0, hasMore: false });
    fetchAuditLogsMock.mockReset().mockResolvedValue({ entries: [], total: 0, hasMore: false });
    fetchErrorReportsMock.mockReset().mockResolvedValue([]);
  });

  afterEach(() => {
    while (mountedWrappers.length > 0) {
      mountedWrappers.pop()?.unmount();
    }
    sessionStorage.clear();
    localStorage.clear();
  });

  async function createTestRouter(initialPath) {
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [{ path: '/', component: { template: '<div />' } }, ...buildPanelRoutes('/panel')],
    });
    await router.push(initialPath);
    await router.isReady();
    return router;
  }

  function mountView(component, router, extraStubs = {}) {
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    const wrapper = mount(component, {
      global: {
        plugins: [pinia, router, createI18n({ initialLocale: 'zh-CN' }), [VueQueryPlugin, { queryClient }]],
        stubs: {
          ...extraStubs,
        },
      },
    });
    mountedWrappers.push(wrapper);
    return wrapper;
  }

  it('DashboardView remembers analytics tab in sessionStorage, restores it with router.replace, and respects explicit ?tab=overview', async () => {
    const router1 = await createTestRouter('/panel/dashboard');
    const wrapper1 = mountView(DashboardView, router1, {
      DashboardSkeleton: true,
      StatCards: true,
      RightPanel: true,
    });
    await flushPromises();

    expect(wrapper1.get('[data-testid="dashboard-tab-overview"]').attributes('data-state')).toBe('active');
    expect(wrapper1.find('[data-testid="stub-analytics-panel"]').exists()).toBe(false);

    await wrapper1.get('[data-testid="dashboard-tab-analytics"]').trigger('mousedown', { button: 0 });
    await flushPromises();
    expect(sessionStorage.getItem(DASHBOARD_ACTIVE_TAB_STORAGE_KEY)).toBe('analytics');
    expect(router1.currentRoute.value.query.tab).toBe('analytics');
    expect(wrapper1.find('[data-testid="stub-analytics-panel"]').exists()).toBe(true);
    wrapper1.unmount();

    // Re-enter /panel/dashboard without query -> restores remembered analytics tab
    const router2 = await createTestRouter('/panel/dashboard');
    const replaceSpy = vi.spyOn(router2, 'replace');
    const wrapper2 = mountView(DashboardView, router2, {
      DashboardSkeleton: true,
      StatCards: true,
      RightPanel: true,
    });
    await flushPromises();

    expect(wrapper2.get('[data-testid="dashboard-tab-analytics"]').attributes('data-state')).toBe('active');
    expect(wrapper2.find('[data-testid="stub-analytics-panel"]').exists()).toBe(true);
    expect(replaceSpy).toHaveBeenCalledWith({ query: { tab: 'analytics' } });
    expect(router2.currentRoute.value.query.tab).toBe('analytics');
    wrapper2.unmount();

    // Explicit ?tab=overview overrides remembered session tab
    const router3 = await createTestRouter('/panel/dashboard?tab=overview');
    const wrapper3 = mountView(DashboardView, router3, {
      DashboardSkeleton: true,
      StatCards: true,
      RightPanel: true,
    });
    await flushPromises();

    expect(wrapper3.get('[data-testid="dashboard-tab-overview"]').attributes('data-state')).toBe('active');
    expect(sessionStorage.getItem(DASHBOARD_ACTIVE_TAB_STORAGE_KEY)).toBe('overview');
  });

  it('LogsCenterView remembers audit tab in sessionStorage, restores it with router.replace, and respects explicit ?tab=errors', async () => {
    const router1 = await createTestRouter('/panel/logs');
    const wrapper1 = mountView(LogsCenterView, router1, {
      SystemLogsPanel: true,
    });
    await flushPromises();

    await wrapper1.get('[data-testid="logs-tab-audit"]').trigger('mousedown', { button: 0 });
    await flushPromises();
    expect(sessionStorage.getItem(LOGS_CENTER_ACTIVE_TAB_STORAGE_KEY)).toBe('audit');
    expect(router1.currentRoute.value.query.tab).toBe('audit');
    expect(wrapper1.find('[data-testid="stub-audit-logs"]').exists()).toBe(true);
    wrapper1.unmount();

    // Re-enter /panel/logs without query -> restores audit
    const router2 = await createTestRouter('/panel/logs');
    const replaceSpy = vi.spyOn(router2, 'replace');
    const wrapper2 = mountView(LogsCenterView, router2, {
      SystemLogsPanel: true,
    });
    await flushPromises();

    expect(wrapper2.get('[data-testid="logs-tab-audit"]').attributes('data-state')).toBe('active');
    expect(wrapper2.find('[data-testid="stub-audit-logs"]').exists()).toBe(true);
    expect(replaceSpy).toHaveBeenCalledWith({ query: { tab: 'audit' } });
    expect(router2.currentRoute.value.query.tab).toBe('audit');
    wrapper2.unmount();

    // Explicit ?tab=errors overrides remembered audit tab
    const router3 = await createTestRouter('/panel/logs?tab=errors');
    const wrapper3 = mountView(LogsCenterView, router3, {
      SystemLogsPanel: true,
    });
    await flushPromises();

    expect(wrapper3.get('[data-testid="logs-tab-errors"]').attributes('data-state')).toBe('active');
    expect(wrapper3.find('[data-testid="stub-error-reports"]').exists()).toBe(true);
    expect(sessionStorage.getItem(LOGS_CENTER_ACTIVE_TAB_STORAGE_KEY)).toBe('errors');
  });

  it('AgentHubView syncs tab to ?tab= and sessionStorage, restores domains tab (mounted) on refresh/re-enter, and respects explicit ?tab=inbounds', async () => {
    const router1 = await createTestRouter('/panel/hosts');
    const wrapper1 = mountView(AgentHubView, router1, {
      HostSidebar: true,
      HostTelemetryBar: true,
      HostOverviewCard: true,
      InboundListTab: true,
      HostOverridesTab: true,
      GlobalOutboundsTab: true,
      RoutingProfilesTab: true,
    });
    await flushPromises();

    const domainsBtn = wrapper1.findAll('[role="tab"]').find((b) => b.text().includes('域名与证书'));
    expect(domainsBtn).toBeDefined();
    await domainsBtn.trigger('mousedown', { button: 0 });
    await flushPromises();

    expect(sessionStorage.getItem(AGENT_HUB_ACTIVE_TAB_STORAGE_KEY)).toBe('domains');
    expect(router1.currentRoute.value.query.tab).toBe('domains');
    expect(wrapper1.find('[data-testid="stub-domains-certs"]').exists()).toBe(true);
    wrapper1.unmount();

    // Re-enter /panel/hosts without query (new pinia simulates browser refresh) -> restores domains
    pinia = createPinia();
    setActivePinia(pinia);
    const router2 = await createTestRouter('/panel/hosts');
    const replaceSpy = vi.spyOn(router2, 'replace');
    const wrapper2 = mountView(AgentHubView, router2, {
      HostSidebar: true,
      HostTelemetryBar: true,
      HostOverviewCard: true,
      InboundListTab: true,
      HostOverridesTab: true,
      GlobalOutboundsTab: true,
      RoutingProfilesTab: true,
    });
    await flushPromises();

    expect(replaceSpy).toHaveBeenCalledWith({ query: { tab: 'domains' } });
    expect(router2.currentRoute.value.query.tab).toBe('domains');
    expect(wrapper2.find('[data-testid="stub-domains-certs"]').exists()).toBe(true);
    wrapper2.unmount();

    // Explicit ?tab=inbounds overrides remembered domains tab
    pinia = createPinia();
    setActivePinia(pinia);
    const router3 = await createTestRouter('/panel/hosts?tab=inbounds');
    const wrapper3 = mountView(AgentHubView, router3, {
      HostSidebar: true,
      HostTelemetryBar: true,
      HostOverviewCard: true,
      InboundListTab: true,
      HostOverridesTab: true,
      GlobalOutboundsTab: true,
      RoutingProfilesTab: true,
    });
    await flushPromises();

    const inboundsBtn = wrapper3.findAll('[role="tab"]').find((b) => b.text().includes('入站'));
    expect(inboundsBtn?.attributes('data-state')).toBe('active');
    expect(sessionStorage.getItem(AGENT_HUB_ACTIVE_TAB_STORAGE_KEY)).toBe('inbounds');
  });

  it('SubscriptionHubView remembers users/profiles tab in sessionStorage, restores via router.replace, and respects explicit ?tab=users and legacy ?tab=members', async () => {
    const router1 = await createTestRouter('/panel/subscriptions');
    const wrapper1 = mountView(SubscriptionHubView, router1);
    await flushPromises();

    expect(wrapper1.get('[data-testid="subscription-hub-tab-users"]').attributes('data-state')).toBe('active');
    expect(wrapper1.find('[data-testid="stub-members"]').exists()).toBe(true);

    await wrapper1.get('[data-testid="subscription-hub-tab-profiles"]').trigger('mousedown', { button: 0 });
    await flushPromises();
    expect(sessionStorage.getItem(SUBSCRIPTION_HUB_ACTIVE_TAB_STORAGE_KEY)).toBe('profiles');
    expect(router1.currentRoute.value.query.tab).toBe('profiles');
    expect(wrapper1.find('[data-testid="stub-my-subscriptions"]').exists()).toBe(true);
    wrapper1.unmount();

    // Re-enter /panel/subscriptions without query -> restores profiles tab via router.replace
    const router2 = await createTestRouter('/panel/subscriptions');
    const replaceSpy = vi.spyOn(router2, 'replace');
    const wrapper2 = mountView(SubscriptionHubView, router2);
    await flushPromises();

    expect(wrapper2.get('[data-testid="subscription-hub-tab-profiles"]').attributes('data-state')).toBe('active');
    expect(wrapper2.find('[data-testid="stub-my-subscriptions"]').exists()).toBe(true);
    expect(replaceSpy).toHaveBeenCalledWith({ query: { tab: 'profiles' } });
    expect(router2.currentRoute.value.query.tab).toBe('profiles');
    wrapper2.unmount();

    // Explicit ?tab=users overrides remembered profiles tab
    const router3 = await createTestRouter('/panel/subscriptions?tab=users');
    const wrapper3 = mountView(SubscriptionHubView, router3);
    await flushPromises();

    expect(wrapper3.get('[data-testid="subscription-hub-tab-users"]').attributes('data-state')).toBe('active');
    expect(wrapper3.find('[data-testid="stub-members"]').exists()).toBe(true);
    expect(sessionStorage.getItem(SUBSCRIPTION_HUB_ACTIVE_TAB_STORAGE_KEY)).toBe('users');
    wrapper3.unmount();

    // Legacy ?tab=members normalizes to ?tab=users
    const router4 = await createTestRouter('/panel/subscriptions?tab=members');
    const wrapper4 = mountView(SubscriptionHubView, router4);
    await flushPromises();

    expect(wrapper4.get('[data-testid="subscription-hub-tab-users"]').attributes('data-state')).toBe('active');
    expect(router4.currentRoute.value.query.tab).toBe('users');
    expect(sessionStorage.getItem(SUBSCRIPTION_HUB_ACTIVE_TAB_STORAGE_KEY)).toBe('users');
  });

  it('NodeSourcesView remembers airports/nodes tab in sessionStorage, restores via router.replace, and normalizes legacy ?tab=sources', async () => {
    const router1 = await createTestRouter('/panel/sources');
    const wrapper1 = mountView(NodeSourcesView, router1);
    await flushPromises();

    expect(wrapper1.get('[data-testid="node-sources-tab-airports"]').attributes('data-state')).toBe('active');
    expect(wrapper1.find('[data-testid="stub-subscription-groups"]').exists()).toBe(true);

    await wrapper1.get('[data-testid="node-sources-tab-nodes"]').trigger('mousedown', { button: 0 });
    await flushPromises();
    expect(sessionStorage.getItem(NODE_SOURCES_ACTIVE_TAB_STORAGE_KEY)).toBe('nodes');
    expect(router1.currentRoute.value.query.tab).toBe('nodes');
    expect(wrapper1.find('[data-testid="stub-manual-nodes"]').exists()).toBe(true);
    wrapper1.unmount();

    // Re-enter /panel/sources without query -> restores nodes tab via router.replace
    const router2 = await createTestRouter('/panel/sources');
    const replaceSpy = vi.spyOn(router2, 'replace');
    const wrapper2 = mountView(NodeSourcesView, router2);
    await flushPromises();

    expect(wrapper2.get('[data-testid="node-sources-tab-nodes"]').attributes('data-state')).toBe('active');
    expect(wrapper2.find('[data-testid="stub-manual-nodes"]').exists()).toBe(true);
    expect(replaceSpy).toHaveBeenCalledWith({ query: { tab: 'nodes' } });
    expect(router2.currentRoute.value.query.tab).toBe('nodes');
    wrapper2.unmount();

    // Legacy ?tab=sources normalizes to canonical airports tab
    const router3 = await createTestRouter('/panel/sources?tab=sources');
    const wrapper3 = mountView(NodeSourcesView, router3);
    await flushPromises();

    expect(wrapper3.get('[data-testid="node-sources-tab-airports"]').attributes('data-state')).toBe('active');
    expect(wrapper3.find('[data-testid="stub-subscription-groups"]').exists()).toBe(true);
    expect(sessionStorage.getItem(NODE_SOURCES_ACTIVE_TAB_STORAGE_KEY)).toBe('airports');
    expect(router3.currentRoute.value.query.tab).toBeUndefined();
  });
});

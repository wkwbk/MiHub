// @vitest-environment happy-dom
import { computed, nextTick } from 'vue';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query';
import { createMemoryHistory, createRouter } from 'vue-router';
import { createI18n } from '@/i18n/index.js';
import { buildPanelRoutes } from '@/router/index.js';
import { useDataStore } from '@/stores/useDataStore.js';
import ProfileModal from '@/components/modals/ProfileModal.vue';
import EmptyState from '@/components/ui/EmptyState.vue';
import MembersView from '@/views/MembersView.vue';
import NodeSourcesView from '@/views/NodeSourcesView.vue';
import DashboardView from '@/views/DashboardView.vue';

const { apiGetMock, fetchAgentWorkersMock, fetchAgentInboundsMock } = vi.hoisted(() => ({
  apiGetMock: vi.fn(),
  fetchAgentWorkersMock: vi.fn(),
  fetchAgentInboundsMock: vi.fn(),
}));

vi.mock('@/composables/useManualNodes.js', () => ({
  useManualNodes: () => ({
    manualNodes: computed(() => []),
    enabledManualNodes: computed(() => []),
    manualNodeTags: computed(() => []),
    manualNodeGroups: computed(() => []),
    addNodesFromBulk: vi.fn(),
  }),
}));

vi.mock('@/lib/http.js', () => ({
  api: {
    get: apiGetMock,
    post: vi.fn().mockResolvedValue({ success: true }),
    patch: vi.fn().mockResolvedValue({ success: true }),
    put: vi.fn().mockResolvedValue({ success: true }),
    del: vi.fn().mockResolvedValue({ success: true }),
    delete: vi.fn().mockResolvedValue({ success: true }),
  },
  request: vi.fn().mockResolvedValue({ success: true }),
  APIError: class APIError extends Error {},
}));

vi.mock('@/lib/agent-api.js', async (importOriginal) => {
  const actual = await importOriginal();
  return {
    ...actual,
    fetchAgentWorkers: (...args) => fetchAgentWorkersMock(...args),
    fetchAgentInbounds: (...args) => fetchAgentInboundsMock(...args),
    fetchAgentConfig: vi.fn().mockResolvedValue({ success: true, config: { enabled: false, endpoint: '' } }),
    fetchAgentCerts: vi.fn().mockResolvedValue({ success: true, certs: [] }),
    fetchProbeCores: vi.fn().mockResolvedValue([]),
  };
});

vi.mock('@/lib/system-logs-api.js', () => ({
  fetchSystemLogs: vi.fn().mockResolvedValue({ entries: [], total: 0, hasMore: false }),
  clearSystemLogs: vi.fn().mockResolvedValue({ success: true }),
  updateSystemLogSettings: vi.fn().mockResolvedValue({}),
  downloadSystemLogFile: vi.fn(),
  fetchErrorReports: vi.fn().mockResolvedValue([]),
  clearErrorReports: vi.fn().mockResolvedValue({ success: true }),
  fetchAuditLogs: vi.fn().mockResolvedValue({ entries: [], total: 0, hasMore: false }),
  clearAuditLogs: vi.fn().mockResolvedValue({ success: true }),
  downloadDiagnosticsBundle: vi.fn(),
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
  default: { name: 'ErrorReportsPanel', template: '<div data-testid="stub-error-logs" />' },
}));
vi.mock('@/views/SubscriptionGroupsView.vue', () => ({
  __esModule: true,
  __isTeleport: false,
  default: { name: 'SubscriptionGroupsView', template: '<div data-testid="stub-airports" />' },
}));
vi.mock('@/views/ManualNodesView.vue', () => ({
  __esModule: true,
  __isTeleport: false,
  default: { name: 'ManualNodesView', template: '<div data-testid="stub-manual-nodes" />' },
}));

describe('UX Overhaul components & IA verification', () => {
  let pinia;
  const mountedWrappers = [];

  beforeEach(() => {
    vi.clearAllMocks();
    sessionStorage.clear();
    localStorage.clear();
    pinia = createPinia();
    setActivePinia(pinia);
    apiGetMock.mockResolvedValue({ success: true, data: [] });
    fetchAgentWorkersMock.mockResolvedValue({ success: true, workers: [] });
    fetchAgentInboundsMock.mockResolvedValue({ success: true, inbounds: [] });
  });

  afterEach(() => {
    while (mountedWrappers.length > 0) {
      mountedWrappers.pop()?.unmount();
    }
    sessionStorage.clear();
    localStorage.clear();
    document.body.innerHTML = '';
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

  function mountWithRouter(Component, router, { props = {}, stubs = {} } = {}) {
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    const plugins = [pinia, createI18n({ initialLocale: 'zh-CN' }), [VueQueryPlugin, { queryClient }]];
    if (router) plugins.splice(1, 0, router);
    const wrapper = mount(Component, {
      props,
      global: {
        plugins,
        stubs,
      },
    });
    mountedWrappers.push(wrapper);
    return wrapper;
  }

  it('ProfileModal flattens resource selection into single-layer accordion cards without 2nd-level tabs and shows empty quick-jumps', async () => {
    const router = await createTestRouter('/panel/subscriptions');
    const wrapper = mountWithRouter(ProfileModal, router, {
      props: {
        show: true,
        isNew: true,
        profile: null,
        allManualNodes: [],
        allSubscriptions: [],
        allProfiles: [],
      },
      stubs: {
        Teleport: true,
        TransformSchemeEditor: true,
        OperatorChain: true,
        DatePicker: true,
        TagInput: true,
        Draggable: true,
        ConfirmPopover: {
          template: '<div><slot name="trigger" :toggle="() => {}" /></div>',
        },
      },
    });
    await flushPromises();

    // Activate top-level resources tab
    await wrapper.get('[data-testid="profile-tab-resources"]').trigger('mousedown', { button: 0 });
    await wrapper.get('[data-testid="profile-tab-resources"]').trigger('click');
    await flushPromises();

    // 2nd-level resource tab navigation must be absent
    expect(wrapper.find('[aria-label="资源标签页"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid^="profile-resource-tab-"]').exists()).toBe(false);

    // 1-line summary + single-layer accordion cards render
    expect(wrapper.find('[data-testid="profile-resources-summary"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="profile-source-card-self-hosted"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="profile-source-card-subscriptions"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="profile-source-card-nodes"]').exists()).toBe(true);

    // Empty quick-jump CTAs render for airports & manual nodes
    expect(wrapper.find('[data-testid="profile-source-goto-airports"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="profile-source-goto-nodes"]').exists()).toBe(true);

    // Enable switch on self-hosted card expands selector cleanly
    expect(wrapper.find('[data-testid="self-hosted-zero-workers-callout"]').exists()).toBe(false);
    await wrapper.get('[data-testid="self-hosted-source-enable-switch"]').trigger('click');
    await flushPromises();
    expect(wrapper.find('[data-testid="self-hosted-source-enable-switch"]').attributes('aria-checked')).toBe('true');
  });

  it('NodeSourcesView renders airports/nodes tabs, top self-hosted status bar, and normalizes legacy ?tab=sources', async () => {
    fetchAgentWorkersMock.mockResolvedValue({
      success: true,
      workers: [{ id: 'w1', name: 'SG-1', online: true }],
    });
    fetchAgentInboundsMock.mockResolvedValue({
      success: true,
      inbounds: [{ id: 'ib1', workerId: 'w1', enabled: true }],
    });

    const router = await createTestRouter('/panel/sources?tab=sources');
    const replaceSpy = vi.spyOn(router, 'replace');
    const wrapper = mountWithRouter(NodeSourcesView, router);
    await flushPromises();

    expect(wrapper.get('[data-testid="node-sources-tab-airports"]').attributes('data-state')).toBe('active');
    expect(wrapper.find('[data-testid="stub-airports"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="node-sources-self-hosted-bar"]').exists()).toBe(true);
    expect(wrapper.get('[data-testid="node-sources-self-hosted-bar"]').text()).toContain('1/1 台主机在线');
    expect(wrapper.get('[data-testid="node-sources-self-hosted-bar"]').text()).toContain('1 个启用入站');
    expect(replaceSpy).toHaveBeenCalled();

    const pushSpy = vi.spyOn(router, 'push');
    await wrapper.get('[data-testid="node-sources-go-hosts"]').trigger('click');
    await flushPromises();
    expect(pushSpy).toHaveBeenCalledWith('/panel/hosts');
  });

  it('EmptyState renders high-contrast primary action CTA when primaryActionLabel is provided and falls back otherwise', async () => {
    const ctaWrapper = mount(EmptyState, {
      props: {
        title: '暂无订阅组',
        description: '创建一个订阅组来整合节点。',
        primaryActionLabel: '创建订阅组',
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
      },
    });
    mountedWrappers.push(ctaWrapper);

    const primaryBtn = ctaWrapper.get('[data-testid="empty-state-primary-action"]');
    expect(primaryBtn.text()).toContain('创建订阅组');
    await primaryBtn.trigger('click');
    expect(ctaWrapper.emitted('primary-action')).toHaveLength(1);
    expect(ctaWrapper.find('button').text()).not.toContain('刷新列表');

    const fallbackWrapper = mount(EmptyState, {
      props: {
        title: '暂无数据',
        description: '尝试刷新。',
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
      },
    });
    mountedWrappers.push(fallbackWrapper);

    expect(fallbackWrapper.find('[data-testid="empty-state-primary-action"]').exists()).toBe(false);
    const refreshBtn = fallbackWrapper.get('button');
    expect(refreshBtn.text()).toContain('刷新列表');
    await refreshBtn.trigger('click');
    expect(fallbackWrapper.emitted('refresh')).toHaveLength(1);
  });

  it('MembersView hides unassigned filter pill when count=0 and tailors empty CTA to profile existence', async () => {
    const router = await createTestRouter('/panel/subscriptions?tab=members');
    const dataStore = useDataStore(pinia);
    dataStore.overwriteProfiles([]);

    // 1. No profiles yet -> empty CTA navigates/prompts creating a profile, unassigned pill hidden
    const emptyProfilesWrapper = mountWithRouter(MembersView, router);
    await flushPromises();

    expect(emptyProfilesWrapper.text()).not.toContain('未关联');
    expect(emptyProfilesWrapper.text()).toContain('去创建订阅组');
    emptyProfilesWrapper.unmount();

    // 2. Profiles exist -> empty CTA offers creating a distribution member; unassigned pill still hidden when count=0
    dataStore.overwriteProfiles([{ id: 'prof-1', name: '主力订阅', linkId: 'main', enabled: true }]);
    const withProfilesWrapper = mountWithRouter(MembersView, router);
    await flushPromises();

    expect(withProfilesWrapper.text()).not.toContain('未关联');
    expect(withProfilesWrapper.text()).toContain('新建分发成员');
  });

  it('DashboardView embeds LogsCenterView inside logs tab using logTab query without clobbering tab=logs', async () => {
    const router = await createTestRouter('/panel/dashboard');
    const wrapper = mountWithRouter(DashboardView, router, {
      stubs: {
        DashboardSkeleton: true,
        StatCards: true,
        RightPanel: true,
        DashboardAnalyticsPanel: true,
        ImportModal: true,
        ProfileModal: true,
        QRCodeModal: true,
        LogModal: true,
        SystemLogsPanel: { template: '<div data-testid="stub-system-logs" />' },
      },
    });
    await flushPromises();

    await wrapper.get('[data-testid="dashboard-tab-logs"]').trigger('mousedown', { button: 0 });
    await flushPromises();
    await nextTick();

    expect(wrapper.get('[data-testid="dashboard-tab-logs"]').attributes('data-state')).toBe('active');
    expect(router.currentRoute.value.query.tab).toBe('logs');
    expect(wrapper.find('[data-testid="stub-system-logs"]').exists()).toBe(true);

    // Switching embedded logs sub-tab uses ?logTab= and preserves ?tab=logs
    await wrapper.get('[data-testid="logs-tab-audit"]').trigger('mousedown', { button: 0 });
    await wrapper.get('[data-testid="logs-tab-audit"]').trigger('click');
    await flushPromises();
    expect(router.currentRoute.value.query.tab).toBe('logs');
    expect(router.currentRoute.value.query.logTab).toBe('audit');
    expect(wrapper.find('[data-testid="stub-audit-logs"]').exists()).toBe(true);
  });
});

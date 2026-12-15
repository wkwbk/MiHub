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
import SelfHostedSourceSelector from '@/components/modals/ProfileModal/SelfHostedSourceSelector.vue';
import EmptyState from '@/components/ui/EmptyState.vue';
import MembersView from '@/views/MembersView.vue';
import NodeSourcesView from '@/views/NodeSourcesView.vue';
import DashboardView from '@/views/DashboardView.vue';

const { apiGetMock, apiPostMock, fetchAgentWorkersMock, fetchAgentInboundsMock } = vi.hoisted(() => ({
  apiGetMock: vi.fn(),
  apiPostMock: vi.fn(),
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
    post: apiPostMock,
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
    apiPostMock.mockResolvedValue({ success: true, data: {} });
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

    // Self-hosted card uses unified accordion without outer toggle switch
    expect(wrapper.find('[data-testid="self-hosted-zero-workers-callout"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="self-hosted-source-enable-switch"]').exists()).toBe(false);
    expect(wrapper.get('[data-testid="profile-source-self-hosted-badge"]').text()).toBe('暂无服务器');
    await wrapper.get('[data-testid="profile-source-toggle-self-hosted"]').trigger('click');
    await flushPromises();
    expect(wrapper.find('[data-testid="self-hosted-no-workers-hint"]').isVisible()).toBe(true);
  });

  it('NodeSourcesView renders airports/nodes tabs cleanly without top self-hosted banner and normalizes legacy ?tab=sources', async () => {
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
    expect(wrapper.find('[data-testid="node-sources-self-hosted-bar"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="node-sources-go-hosts"]').exists()).toBe(false);
    expect(replaceSpy).toHaveBeenCalled();

    await wrapper.get('[data-testid="node-sources-tab-nodes"]').trigger('mousedown', { button: 0 });
    await wrapper.get('[data-testid="node-sources-tab-nodes"]').trigger('click');
    await vi.dynamicImportSettled();
    await flushPromises();
    expect(wrapper.find('[data-testid="stub-manual-nodes"]').exists()).toBe(true);
  });

  it('NodeSourcesView omits self-hosted banner even when 0 servers connected', async () => {
    fetchAgentWorkersMock.mockResolvedValue({ success: true, workers: [] });
    fetchAgentInboundsMock.mockResolvedValue({ success: true, inbounds: [] });

    const router = await createTestRouter('/panel/sources');
    const wrapper = mountWithRouter(NodeSourcesView, router);
    await flushPromises();

    expect(wrapper.find('[data-testid="node-sources-self-hosted-bar"]').exists()).toBe(false);
    expect(wrapper.text()).not.toContain('尚未接入服务器');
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

  it('MembersView allows creating users with 0 profiles, avoids dual-mode copy, and provides direct copy/QR actions', async () => {
    const router = await createTestRouter('/panel/subscriptions?tab=users');
    const dataStore = useDataStore(pinia);
    dataStore.overwriteProfiles([]);
    apiPostMock.mockResolvedValue({
      success: true,
      data: {
        member: {
          id: 'usr-alice',
          email: 'alice@example.com',
          enable: true,
          up: 0,
          down: 0,
          totalGB: 0,
          expiryTime: 0,
        },
        profiles: [],
      },
    });

    // 1. No profiles yet -> + 新建用户 works cleanly even when 0 profiles exist
    const emptyProfilesWrapper = mountWithRouter(MembersView, router);
    await flushPromises();

    const emptyHeader = emptyProfilesWrapper.get('[data-testid="members-header-card"]');
    expect(emptyHeader.text()).toContain('用户管理');
    expect(emptyHeader.find('input[placeholder*="搜索用户标识"]').exists()).toBe(true);
    expect(emptyHeader.find('[data-testid="members-view-create-btn"]').exists()).toBe(true);
    expect(emptyProfilesWrapper.find('[data-testid="members-view-empty"]').exists()).toBe(true);
    expect(emptyProfilesWrapper.find('[data-testid="members-empty-create-member-btn"]').exists()).toBe(true);
    expect(emptyProfilesWrapper.text()).not.toContain('未关联');
    expect(emptyProfilesWrapper.text()).not.toContain('双模');
    expect(emptyProfilesWrapper.text()).not.toContain('个人自用');
    expect(emptyProfilesWrapper.text()).not.toContain('默认身份');
    expect(emptyProfilesWrapper.text()).toContain('去创建订阅组');

    await emptyProfilesWrapper.get('[data-testid="members-view-create-btn"]').trigger('click');
    await flushPromises();
    const emailInput = document.body.querySelector('[data-testid="member-dialog-email-input"]');
    expect(emailInput).not.toBeNull();
    emailInput.value = 'alice@example.com';
    emailInput.dispatchEvent(new Event('input', { bubbles: true }));
    await flushPromises();
    document.body.querySelector('[data-testid="member-dialog-submit-btn"]')?.dispatchEvent(new MouseEvent('click', { bubbles: true }));
    await flushPromises();
    expect(apiPostMock).toHaveBeenCalledWith(
      '/api/members',
      expect.objectContaining({
        email: 'alice@example.com',
        profileIds: [],
      }),
    );
    emptyProfilesWrapper.unmount();
    document.body.innerHTML = '';

    // 2. Existing user bound to a profile renders one-click copy link and QR actions directly on the card
    apiGetMock.mockResolvedValueOnce({
      success: true,
      data: [
        {
          member: {
            id: 'usr-alice',
            email: 'alice@example.com',
            enable: true,
            up: 0,
            down: 0,
            totalGB: 0,
            expiryTime: 0,
          },
          profiles: [
            {
              profileId: 'prof-1',
              profileName: '主力订阅',
              shareToken: 'sh_alice_1',
              shareEnabled: true,
            },
          ],
        },
      ],
    });
    dataStore.overwriteProfiles([{ id: 'prof-1', name: '主力订阅', linkId: 'main', enabled: true }]);
    const withMembersWrapper = mountWithRouter(MembersView, router);
    await flushPromises();

    expect(withMembersWrapper.find('[data-testid="member-copy-primary-link"]').exists()).toBe(true);
    expect(withMembersWrapper.find('[data-testid="member-qr-primary-link"]').exists()).toBe(true);
    withMembersWrapper.unmount();
  });

  it('SelfHostedSourceSelector toggles between mode="all" and flat server checkboxes emitting mode="selector" + workerIds', async () => {
    const wrapper = mount(SelfHostedSourceSelector, {
      props: {
        headless: true,
        modelValue: { enabled: true, mode: 'all' },
        workers: [
          { id: 'wk-kr', name: '韩国 OCI', region: 'KR', group: 'Prod', online: true },
          { id: 'wk-jp', name: '东京 Vultr', region: 'JP', group: 'Edge', online: false },
        ],
        inbounds: [
          { id: 'ib-1', workerId: 'wk-kr', remark: 'KR-VLESS', protocol: 'vless', core: 'xray', port: 443, enabled: true },
          { id: 'ib-2', workerId: 'wk-kr', remark: 'KR-HY2', protocol: 'hysteria2', core: 'sing-box', port: 8443, enabled: true },
          { id: 'ib-3', workerId: 'wk-jp', remark: 'JP-Trojan', protocol: 'trojan', core: 'xray', port: 443, enabled: true },
        ],
      },
      global: { plugins: [createPinia(), createI18n({ initialLocale: 'zh-CN' })] },
    });
    mountedWrappers.push(wrapper);

    // Starts in mode="all": flat worker list hidden, advanced collapsed
    expect(wrapper.find('[data-testid="self-hosted-worker-list"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="self-hosted-advanced-panel"]').exists()).toBe(false);

    // Uncheck "全部服务器" -> emits mode: 'selector'
    await wrapper.get('[data-testid="self-hosted-all-servers-toggle"]').trigger('click');
    await flushPromises();
    const emitted1 = wrapper.emitted('update:modelValue')?.slice(-1)[0][0];
    expect(emitted1.mode).toBe('selector');
    expect(emitted1).not.toHaveProperty('workerRegions');

    await wrapper.setProps({ modelValue: emitted1 });
    await flushPromises();

    // Flat server checklist renders with region and inbound counts
    const workerList = wrapper.get('[data-testid="self-hosted-worker-list"]');
    expect(workerList.text()).toContain('韩国 OCI');
    expect(workerList.text()).toContain('2 个入站');
    expect(workerList.text()).toContain('东京 Vultr');
    expect(workerList.text()).toContain('1 个入站');

    // Select specific server wk-kr -> emits mode: 'selector' & workerIds: ['wk-kr']
    await wrapper.get('[data-testid="self-hosted-worker-checkbox-wk-kr"]').trigger('click');
    await flushPromises();
    const emitted2 = wrapper.emitted('update:modelValue')?.slice(-1)[0][0];
    expect(emitted2.mode).toBe('selector');
    expect(emitted2.workerIds).toEqual(['wk-kr']);

    await wrapper.setProps({ modelValue: emitted2 });
    await flushPromises();

    // Re-check "全部服务器" -> emits mode: 'all'
    await wrapper.get('[data-testid="self-hosted-all-servers-toggle"]').trigger('click');
    await flushPromises();
    const emitted3 = wrapper.emitted('update:modelValue')?.slice(-1)[0][0];
    expect(emitted3.mode).toBe('all');
    expect(emitted3.workerIds).toEqual([]);

    // Search box only renders when workers.length > 6
    const makeWorkers = (n) =>
      Array.from({ length: n }, (_, idx) => ({
        id: `wk-${idx + 1}`,
        name: `Server-${idx + 1}`,
        region: 'JP',
        online: true,
      }));
    const sixWrapper = mount(SelfHostedSourceSelector, {
      props: { headless: true, modelValue: { enabled: true, mode: 'selector' }, workers: makeWorkers(6), inbounds: [] },
      global: { plugins: [createPinia(), createI18n({ initialLocale: 'zh-CN' })] },
    });
    mountedWrappers.push(sixWrapper);
    expect(sixWrapper.find('[data-testid="self-hosted-worker-search"]').exists()).toBe(false);

    const sevenWrapper = mount(SelfHostedSourceSelector, {
      props: { headless: true, modelValue: { enabled: true, mode: 'selector' }, workers: makeWorkers(7), inbounds: [] },
      global: { plugins: [createPinia(), createI18n({ initialLocale: 'zh-CN' })] },
    });
    mountedWrappers.push(sevenWrapper);
    expect(sevenWrapper.find('[data-testid="self-hosted-worker-search"]').exists()).toBe(true);
  });

  it('SelfHostedSourceSelector auto-expands advanced panel when existing filter rules or manual mode are present', async () => {
    const withFilters = mount(SelfHostedSourceSelector, {
      props: {
        headless: true,
        modelValue: {
          enabled: true,
          mode: 'selector',
          workerTags: ['Prod'],
          regions: ['JP'],
        },
        workers: [{ id: 'wk-1', name: 'JP-1', region: 'JP', tags: ['Prod'], online: true }],
        inbounds: [{ id: 'ib-1', workerId: 'wk-1', remark: 'JP-VLESS', protocol: 'vless', core: 'xray', port: 443, enabled: true }],
      },
      global: { plugins: [createPinia(), createI18n({ initialLocale: 'zh-CN' })] },
    });
    mountedWrappers.push(withFilters);

    expect(withFilters.find('[data-testid="self-hosted-advanced-panel"]').exists()).toBe(true);
    expect(withFilters.get('[data-testid="self-hosted-advanced-badge"]').text()).toContain('已配置 2 项');
    withFilters.unmount();

    const withManual = mount(SelfHostedSourceSelector, {
      props: {
        headless: true,
        modelValue: {
          enabled: true,
          mode: 'manual',
          inboundIds: ['ib-1'],
        },
        workers: [{ id: 'wk-1', name: 'JP-1', region: 'JP', online: true }],
        inbounds: [{ id: 'ib-1', workerId: 'wk-1', remark: 'JP-VLESS', protocol: 'vless', core: 'xray', port: 443, enabled: true }],
      },
      global: { plugins: [createPinia(), createI18n({ initialLocale: 'zh-CN' })] },
    });
    mountedWrappers.push(withManual);

    expect(withManual.find('[data-testid="self-hosted-advanced-panel"]').exists()).toBe(true);
    expect(withManual.find('[data-testid="self-hosted-manual-panel"]').exists()).toBe(true);
    expect(withManual.find('[data-testid="self-hosted-manual-mode-banner"]').exists()).toBe(true);
  });

  it('ProfileModal preserves selfHostedSource mode="selector", workerIds, and regions on save', async () => {
    const router = await createTestRouter('/panel/subscriptions');
    const wrapper = mountWithRouter(ProfileModal, router, {
      props: {
        show: true,
        isNew: false,
        profile: {
          id: 'prof-sel',
          name: 'Selector Profile',
          linkId: 'sel-prof',
          enabled: true,
          subscriptions: [],
          manualNodes: [],
          subProfiles: [],
          selfHostedSource: {
            enabled: true,
            mode: 'selector',
            workerIds: ['wk-1'],
            regions: ['KR'],
          },
        },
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

    await wrapper.get('[data-testid="profile-modal-confirm"]').trigger('click');
    await flushPromises();

    const saved = wrapper.emitted('save')?.[0]?.[0];
    expect(saved?.selfHostedSource).toMatchObject({
      enabled: true,
      mode: 'selector',
      workerIds: ['wk-1'],
      regions: ['KR'],
    });
    expect(saved?.selfHostedSource).not.toHaveProperty('workerRegions');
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
    await wrapper.get('[data-testid="dashboard-tab-logs"]').trigger('click');
    await vi.dynamicImportSettled();
    await flushPromises();
    await nextTick();

    expect(wrapper.get('[data-testid="dashboard-tab-logs"]').attributes('data-state')).toBe('active');
    expect(router.currentRoute.value.query.tab).toBe('logs');
    expect(wrapper.find('[data-testid="stub-system-logs"]').exists()).toBe(true);

    // Embedded sub-tab bar stays single-row horizontally scrollable with diagnostics button pinned on the right
    const embeddedSubbar = wrapper.get('[data-testid="logs-embedded-subbar"]');
    expect(embeddedSubbar.classes()).toContain('flex-nowrap');
    const embeddedTablist = wrapper.get('[data-testid="logs-embedded-tablist"]');
    expect(embeddedTablist.attributes('data-slot')).toBe('tabs-list');
    expect(embeddedTablist.classes()).toContain('flex-nowrap');
    expect(embeddedTablist.classes()).toContain('overflow-x-auto');
    expect(embeddedSubbar.find('[data-testid="export-diagnostics-bundle-btn"]').exists()).toBe(true);

    // Switching embedded logs sub-tab uses ?logTab= and preserves ?tab=logs
    await wrapper.get('[data-testid="logs-tab-audit"]').trigger('mousedown', { button: 0 });
    await wrapper.get('[data-testid="logs-tab-audit"]').trigger('click');
    await vi.dynamicImportSettled();
    await flushPromises();
    await nextTick();
    expect(router.currentRoute.value.query.tab).toBe('logs');
    expect(router.currentRoute.value.query.logTab).toBe('audit');
    expect(wrapper.find('[data-testid="stub-audit-logs"]').exists()).toBe(true);
  });
});

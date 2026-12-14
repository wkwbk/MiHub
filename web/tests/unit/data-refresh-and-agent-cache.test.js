// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { nextTick } from 'vue';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { createI18n } from '@/i18n/index.js';
import { TIMING } from '@/constants/timing.js';
import { saveAgentInbound, deleteAgentWorker } from '@/lib/agent-api.js';
import { useAgentStore } from '@/stores/useAgentStore.js';
import { useDataStore } from '@/stores/useDataStore.js';
import { useManualNodes } from '@/composables/useManualNodes.js';
import AgentHubView from '@/views/AgentHubView.vue';
import DashboardView from '@/views/DashboardView.vue';
import NodeActions from '@/components/nodes/ManualNodePanel/NodeActions.vue';
import ProfilePanel from '@/components/profiles/ProfilePanel.vue';
import SubscriptionPanel from '@/components/subscriptions/SubscriptionPanel.vue';

const requestMock = vi.hoisted(() => vi.fn());
const apiGetMock = vi.hoisted(() => vi.fn());
const apiPostMock = vi.hoisted(() => vi.fn());
const apiPatchMock = vi.hoisted(() => vi.fn());
const apiPutMock = vi.hoisted(() => vi.fn());
const apiDelMock = vi.hoisted(() => vi.fn());
const showToastMock = vi.hoisted(() => vi.fn());
const routerPushMock = vi.hoisted(() => vi.fn());

vi.mock('@/lib/http.js', () => ({
  APIError: class APIError extends Error {
    constructor(message, status = 500, data = null) {
      super(message);
      this.status = status;
      this.data = data;
    }
  },
  request: (...args) => requestMock(...args),
  api: {
    get: (...args) => apiGetMock(...args),
    post: (...args) => apiPostMock(...args),
    patch: (...args) => apiPatchMock(...args),
    put: (...args) => apiPutMock(...args),
    del: (...args) => apiDelMock(...args),
  },
}));

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({ showToast: showToastMock }),
}));

vi.mock('vue-router', async () => {
  const actual = await vi.importActual('vue-router');
  return {
    ...actual,
    useRouter: () => ({ push: routerPushMock }),
  };
});

vi.mock('@/components/modals/ImportModal.vue', () => ({
  default: { name: 'ImportModal', template: '<div />' },
}));
vi.mock('@/components/modals/ProfileModal.vue', () => ({
  default: { name: 'ProfileModal', template: '<div />' },
}));
vi.mock('@/components/modals/LogModal.vue', () => ({
  default: { name: 'LogModal', template: '<div />' },
}));
vi.mock('@/components/modals/QRCodeModal.vue', () => ({
  default: { name: 'QRCodeModal', template: '<div />' },
}));
vi.mock('@/components/agents/InboundListTab.vue', () => ({
  default: { name: 'InboundListTab', template: '<div />' },
}));
vi.mock('@/components/agents/UserListTab.vue', () => ({
  default: { name: 'UserListTab', template: '<div />' },
}));
vi.mock('@/components/agents/HostOverridesTab.vue', () => ({
  default: { name: 'HostOverridesTab', template: '<div />' },
}));
vi.mock('@/components/agents/GlobalOutboundsTab.vue', () => ({
  default: { name: 'GlobalOutboundsTab', template: '<div />' },
}));
vi.mock('@/components/agents/RoutingProfilesTab.vue', () => ({
  default: { name: 'RoutingProfilesTab', template: '<div />' },
}));
vi.mock('@/components/agents/DomainsCertsTab.vue', () => ({
  default: { name: 'DomainsCertsTab', template: '<div />' },
}));

class FakeEventSource {
  static instances = [];

  constructor(url, init) {
    this.url = url;
    this.init = init;
    this.closed = false;
    this.listeners = new Map();
    this.onerror = null;
    FakeEventSource.instances.push(this);
  }

  addEventListener(type, fn) {
    if (!this.listeners.has(type)) {
      this.listeners.set(type, new Set());
    }
    this.listeners.get(type).add(fn);
  }

  removeEventListener(type, fn) {
    this.listeners.get(type)?.delete(fn);
  }

  emit(type, payload) {
    const evt = { data: typeof payload === 'string' ? payload : JSON.stringify(payload) };
    for (const fn of this.listeners.get(type) ?? []) {
      fn(evt);
    }
  }

  close() {
    this.closed = true;
  }
}

const PassThroughStub = {
  template: '<div><slot /></div>',
};

const TabsStub = {
  props: ['modelValue'],
  emits: ['update:modelValue'],
  template: '<div class="tabs-stub"><slot /></div>',
};

const TabsTriggerStub = {
  props: ['value'],
  template: '<button type="button" :data-tab="value"><slot /></button>',
};

const InboundListTabStub = {
  props: ['inbounds', 'workers', 'filterWorkerId'],
  emits: ['refresh', 'flash', 'create', 'edit', 'clone', 'deploy-template', 'view-users', 'update:filterWorkerId'],
  template: '<div data-testid="inbound-list-tab-stub" />',
};

function createDeferred() {
  let resolve;
  let reject;
  const promise = new Promise((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

function defaultAgentRouter(url) {
  if (url === '/api/agent/config') {
    return Promise.resolve({
      success: true,
      config: { enabled: true, endpoint: 'http://127.0.0.1:18080', hasToken: true, workerToken: 'tok-1' },
    });
  }
  if (url === '/api/agent/workers') {
    return Promise.resolve({
      success: true,
      workers: [{ id: 'w-1', name: 'Node-1', publicHost: '1.1.1.1', online: true }],
    });
  }
  if (url === '/api/agent/inbounds') {
    return Promise.resolve({ success: true, inbounds: [{ id: 'ib-1', workerId: 'w-1', remark: 'Test', port: 443 }] });
  }
  if (url === '/api/agent/users') {
    return Promise.resolve({ success: true, users: [{ id: 'u-1', email: 'u1@example.com' }] });
  }
  if (url === '/api/agent/hosts') {
    return Promise.resolve({ success: true, hosts: [] });
  }
  if (url === '/api/agent/outbounds') {
    return Promise.resolve({ success: true, outbounds: [] });
  }
  if (url === '/api/agent/routing-profiles') {
    return Promise.resolve({ success: true, profiles: [] });
  }
  if (url === '/api/agent/balancers') {
    return Promise.resolve({ success: true, balancers: [] });
  }
  if (url === '/api/agent/observatory') {
    return Promise.resolve({ success: true, observatory: { enabled: false } });
  }
  if (url === '/api/agent/health') {
    return Promise.resolve({ success: true, version: '1.3.0', workersOnline: 1, workersTotal: 1 });
  }
  if (url.endsWith('/outbounds')) {
    return Promise.resolve({ success: true, outbounds: [{ id: 'ob-1', tag: 'direct', protocol: 'freedom' }] });
  }
  if (url === '/api/agent/probe/cores') {
    return Promise.resolve({
      success: true,
      engines: {
        'sing-box': { engine: 'sing-box', detected: { Engine: 'sing-box', Path: '/usr/bin/sing-box', Source: 'path' } },
        xray: { engine: 'xray', detected: { Engine: '', Path: '', Source: '' } },
      },
    });
  }
  return Promise.resolve({ success: true });
}

function mountAgentHub() {
  return mount(AgentHubView, {
    global: {
      plugins: [createI18n({ initialLocale: 'zh-CN' })],
      stubs: {
        TooltipProvider: PassThroughStub,
        Tooltip: PassThroughStub,
        TooltipTrigger: PassThroughStub,
        TooltipContent: PassThroughStub,
        DropdownMenu: PassThroughStub,
        DropdownMenuTrigger: PassThroughStub,
        DropdownMenuContent: PassThroughStub,
        DropdownMenuItem: PassThroughStub,
        Popover: PassThroughStub,
        PopoverTrigger: PassThroughStub,
        PopoverContent: PassThroughStub,
        Tabs: TabsStub,
        TabsList: PassThroughStub,
        TabsTrigger: TabsTriggerStub,
        Dialog: PassThroughStub,
        DialogContent: PassThroughStub,
        DialogHeader: PassThroughStub,
        DialogTitle: PassThroughStub,
        DialogFooter: PassThroughStub,
        Button: true,
        QRCodeModal: true,
        HostSidebar: true,
        HostTelemetryBar: true,
        HostOverviewCard: true,
        InboundListTab: InboundListTabStub,
        UserListTab: true,
        HostOverridesTab: true,
        GlobalOutboundsTab: true,
        RoutingProfilesTab: true,
        InboundEditorModal: true,
        InboundTemplateModal: true,
        UserEditorModal: true,
        HostOverrideModal: true,
        GlobalOutboundModal: true,
        RoutingProfileEditorModal: true,
        BalancerEditorModal: true,
        CoreManagerModal: true,
        DiagnosticsModal: true,
        OnboardHostModal: true,
        WorkerLogsModal: true,
        MasterOpsModals: true,
        DomainsCertsTab: true,
        NetDiagModal: true,
      },
    },
  });
}

describe('P0/P1/P2 缓存、SWR 静默刷新与手动同步契约', () => {
  const originalEventSource = globalThis.EventSource;

  beforeEach(() => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date('2026-12-08T10:00:00Z'));
    setActivePinia(createPinia());
    localStorage.clear();
    sessionStorage.clear();
    FakeEventSource.instances = [];
    globalThis.EventSource = FakeEventSource;
    requestMock.mockReset();
    requestMock.mockImplementation(defaultAgentRouter);
    apiGetMock.mockReset();
    apiPostMock.mockReset();
    apiPatchMock.mockReset();
    apiPutMock.mockReset();
    apiDelMock.mockReset();
    showToastMock.mockReset();
    routerPushMock.mockReset();
  });

  afterEach(() => {
    globalThis.EventSource = originalEventSource;
    vi.useRealTimers();
    vi.clearAllMocks();
  });

  it('AgentHubView 二次进入使用 SWR 缓存零闪烁渲染，不阻塞拉取 config/workerOutbounds，并局部刷新当前 Tab', async () => {
    // 1. 冷启动挂载：应先加载 config 与关键数据，不主动请求 workerOutbounds（hostDetailOpen=false）
    const wrapper1 = mountAgentHub();
    await flushPromises();

    const firstCalls = requestMock.mock.calls.map(([url]) => url);
    expect(firstCalls).toContain('/api/agent/config');
    expect(firstCalls).toContain('/api/agent/workers');
    expect(firstCalls).not.toContain('/api/agent/workers/w-1/outbounds');

    // 切换到 users Tab 后卸载
    const tabs1 = wrapper1.findComponent(TabsStub);
    await tabs1.vm.$emit('update:modelValue', 'users');
    await flushPromises();
    expect(useAgentStore().activeMainTab).toBe('users');
    wrapper1.unmount();

    // 2. 再次进入 AgentHubView：延迟返回接口以验证首帧零 loading 闪烁
    const usersDeferred = createDeferred();
    requestMock.mockReset();
    requestMock.mockImplementation((url) => {
      if (url === '/api/agent/users') return usersDeferred.promise;
      return defaultAgentRouter(url);
    });

    const wrapper2 = mountAgentHub();
    await nextTick();

    // 立即可见缓存数据与 SSE 连接，无全局 loading 骨架屏，保留上次 Tab
    expect(wrapper2.find('[data-testid="agent-hub-header-loading"]').exists()).toBe(false);
    expect(wrapper2.find('[data-testid="agent-hub-loading"]').exists()).toBe(false);
    expect(useAgentStore().activeMainTab).toBe('users');
    expect(FakeEventSource.instances.length).toBe(2);

    usersDeferred.resolve({ success: true, users: [{ id: 'u-1', email: 'u1@example.com' }] });
    await flushPromises();

    const revisitCalls = requestMock.mock.calls.map(([url]) => url);
    expect(revisitCalls).not.toContain('/api/agent/config');
    expect(revisitCalls).not.toContain('/api/agent/workers/w-1/outbounds');
    expect(revisitCalls).toEqual(
      expect.arrayContaining(['/api/agent/inbounds', '/api/agent/users', '/api/agent/health']),
    );
    expect(revisitCalls).not.toContain('/api/agent/hosts');
    expect(revisitCalls).not.toContain('/api/agent/routing-profiles');

    wrapper2.unmount();
  });

  it('AgentHubView 子组件变更仅局部刷新对应域资源，不再触发 10 接口全量重拉', async () => {
    const wrapper = mountAgentHub();
    await flushPromises();

    const tabs = wrapper.findComponent(TabsStub);
    await tabs.vm.$emit('update:modelValue', 'inbounds');
    await flushPromises();

    requestMock.mockClear();
    const inboundTab = wrapper.findComponent(InboundListTabStub);
    await inboundTab.vm.$emit('refresh');
    await flushPromises();

    const calls = requestMock.mock.calls.map(([url]) => url);
    expect(calls.sort()).toEqual(['/api/agent/inbounds', '/api/agent/users', '/api/agent/workers'].sort());

    wrapper.unmount();
  });

  it('主机管理节点同步写操作自动标脏 useDataStore，并支持静默后台 SWR 刷新', async () => {
    const dataStore = useDataStore();
    apiGetMock.mockResolvedValue({
      resources: [{ id: 'n-1', name: 'Node 1', url: 'vless://a@1.1.1.1:443#N1', enabled: true, tags: [] }],
      profiles: [],
      ruleTemplates: [],
      config: {},
    });
    expect(await dataStore.fetchData()).toBe(true);
    expect(dataStore.isStale).toBe(false);

    requestMock.mockResolvedValueOnce({ success: true, syncedCount: 1 });
    await saveAgentInbound(null, { workerId: 'w-1', protocol: 'vless', port: 443 });
    expect(dataStore.isStale).toBe(true);

    const apiDeferred = createDeferred();
    apiGetMock.mockReturnValueOnce(apiDeferred.promise);
    const refreshPromise = dataStore.refreshIfStale();
    expect(dataStore.isRefreshing).toBe(true);
    expect(dataStore.isLoading).toBe(false);

    apiDeferred.resolve({
      resources: [
        { id: 'n-1', name: 'Node 1', url: 'vless://a@1.1.1.1:443#N1', enabled: true, tags: [] },
        { id: 'agent:ib-1:c-1', name: 'Synced Node', url: 'vless://b@2.2.2.2:443#Synced', enabled: true, tags: [] },
      ],
      profiles: [],
      ruleTemplates: [],
      config: {},
    });
    expect(await refreshPromise).toBe(true);
    expect(dataStore.isRefreshing).toBe(false);
    expect(dataStore.isStale).toBe(false);
    expect(dataStore.subscriptions).toHaveLength(2);

    requestMock.mockResolvedValueOnce({ success: true, removedNodesCount: 2 });
    await deleteAgentWorker('w-1', { revoke: false });
    expect(dataStore.isStale).toBe(true);
  });

  it('useDataStore.refreshIfStale 遵守未加载/TTL/并发变更/登录失效守卫', async () => {
    const dataStore = useDataStore();

    // 1. 未初始化时直接返回 false，不请求后端
    expect(await dataStore.refreshIfStale()).toBe(false);
    expect(apiGetMock).not.toHaveBeenCalled();

    // 2. 加载后在 TTL 内不刷新
    apiGetMock.mockResolvedValue({ resources: [], profiles: [], ruleTemplates: [], config: {} });
    expect(await dataStore.fetchData()).toBe(true);
    apiGetMock.mockClear();

    vi.advanceTimersByTime(TIMING.APP_DATA_SWR_MS - 1000);
    expect(await dataStore.refreshIfStale()).toBe(false);
    expect(apiGetMock).not.toHaveBeenCalled();

    // 3. 超过 TTL 后若有写操作在途（isMutating）应跳过
    vi.advanceTimersByTime(2000);
    const patchDeferred = createDeferred();
    apiPatchMock.mockReturnValueOnce(patchDeferred.promise);
    dataStore.hydrateFromData({
      resources: [{ id: 'sub-1', name: 'Sub', url: 'https://example.com/sub', enabled: true, tags: [] }],
      profiles: [],
      ruleTemplates: [],
      config: {},
    });
    const patchPromise = dataStore.patchSubscription('sub-1', { name: 'Sub Edited' });
    await Promise.resolve();
    expect(dataStore.isMutating).toBe(true);
    expect(await dataStore.refreshIfStale()).toBe(false);
    expect(apiGetMock).not.toHaveBeenCalled();

    patchDeferred.resolve({
      success: true,
      data: { id: 'sub-1', name: 'Sub Edited', url: 'https://example.com/sub', enabled: true, tags: [] },
    });
    await patchPromise;

    // 4. 空闲且过期时静默后台刷新
    apiGetMock.mockResolvedValueOnce({
      resources: [{ id: 'sub-1', name: 'Sub Edited', url: 'https://example.com/sub', enabled: true, tags: [] }],
      profiles: [],
      ruleTemplates: [],
      config: {},
    });
    vi.advanceTimersByTime(TIMING.APP_DATA_SWR_MS + 1000);
    expect(await dataStore.refreshIfStale()).toBe(true);
    expect(apiGetMock).toHaveBeenCalledTimes(1);
    expect(dataStore.subscriptions).toHaveLength(1);

    // 5. 返回 authenticated: false 时派发 mihub:unauthorized 且不清空本地已加载列表也不弹 error toast
    const unauthSpy = vi.fn();
    window.addEventListener('mihub:unauthorized', unauthSpy);
    try {
      vi.advanceTimersByTime(TIMING.APP_DATA_SWR_MS + 1000);
      apiGetMock.mockResolvedValueOnce({ authenticated: false, message: 'Not logged in' });
      expect(await dataStore.refreshIfStale()).toBe(false);
      expect(unauthSpy).toHaveBeenCalledTimes(1);
      expect(dataStore.subscriptions).toHaveLength(1);
      expect(showToastMock).not.toHaveBeenCalled();
    } finally {
      window.removeEventListener('mihub:unauthorized', unauthSpy);
    }
  });

  it('useManualNodes.ensureProbeCoresLoaded 缓存探测内核结果，force/invalidate 后才重拉', async () => {
    const agentStore = useAgentStore();
    const { ensureProbeCoresLoaded, refreshProbeCores, availableProbeCores } = useManualNodes();

    const first = await ensureProbeCoresLoaded();
    expect(first).toEqual(['sing-box']);
    expect(availableProbeCores.value).toEqual(['sing-box']);
    expect(requestMock).toHaveBeenCalledTimes(1);

    await ensureProbeCoresLoaded();
    expect(requestMock).toHaveBeenCalledTimes(1);

    await refreshProbeCores(true);
    expect(requestMock).toHaveBeenCalledTimes(2);

    agentStore.invalidateProbeCores();
    await ensureProbeCoresLoaded();
    expect(requestMock).toHaveBeenCalledTimes(3);
  });

  it('仪表盘、节点管理、订阅组、订阅管理均提供明确的手动同步数据入口', async () => {
    const dataStore = useDataStore();
    dataStore.hydrateFromData({
      resources: [
        { id: 's1', name: 'Sub 1', url: 'https://sub.example.com/feed', enabled: true, tags: [] },
        { id: 'n1', name: 'Node 1', url: 'vless://a@1.1.1.1:443#N1', enabled: true, tags: [] },
      ],
      profiles: [{ id: 'p1', name: 'Daily', enabled: true, tags: [], linkId: 'daily' }],
      ruleTemplates: [],
      config: { myToken: 'tok', profileToken: 'sub' },
    });
    apiGetMock.mockResolvedValue({
      resources: [
        { id: 's1', name: 'Sub 1', url: 'https://sub.example.com/feed', enabled: true, tags: [] },
        { id: 'n1', name: 'Node 1', url: 'vless://a@1.1.1.1:443#N1', enabled: true, tags: [] },
      ],
      profiles: [{ id: 'p1', name: 'Daily', enabled: true, tags: [], linkId: 'daily' }],
      ruleTemplates: [],
      config: { myToken: 'tok', profileToken: 'sub' },
    });

    const i18n = createI18n({ initialLocale: 'zh-CN' });

    // 1. DashboardView 刷新按钮
    const dashWrapper = mount(DashboardView, {
      global: {
        plugins: [i18n],
        stubs: {
          DashboardSkeleton: true,
          StatCards: true,
          RightPanel: true,
          ImportModal: true,
          ProfileModal: true,
          LogModal: true,
          QRCodeModal: true,
        },
      },
    });
    await dashWrapper.get('[data-testid="dashboard-refresh-btn"]').trigger('click');
    await flushPromises();
    expect(apiGetMock).toHaveBeenCalledTimes(1);
    expect(showToastMock).toHaveBeenLastCalledWith('数据已同步最新状态', 'success');
    dashWrapper.unmount();

    // 2. NodeActions 同步数据菜单项
    const nodeActionsWrapper = mount(NodeActions, {
      props: {
        manualNodesCount: 1,
        filteredNodesCount: 1,
      },
      global: {
        plugins: [i18n],
        stubs: {
          TooltipProvider: PassThroughStub,
          Tooltip: PassThroughStub,
          TooltipTrigger: PassThroughStub,
          TooltipContent: PassThroughStub,
          DropdownMenu: PassThroughStub,
          DropdownMenuTrigger: PassThroughStub,
          DropdownMenuContent: PassThroughStub,
          DropdownMenuSeparator: true,
          DropdownMenuItem: {
            props: ['disabled'],
            emits: ['select'],
            template: '<button type="button" :disabled="disabled" @click="$emit(\'select\')"><slot /></button>',
          },
        },
      },
    });
    await nodeActionsWrapper.get('[data-testid="sync-manual-nodes-btn"]').trigger('click');
    expect(nodeActionsWrapper.emitted('refresh')).toHaveLength(1);
    nodeActionsWrapper.unmount();

    // 3. ProfilePanel 同步数据菜单项
    apiGetMock.mockClear();
    const profileWrapper = mount(ProfilePanel, {
      props: {
        profiles: dataStore.profiles,
      },
      global: {
        plugins: [i18n],
        stubs: {
          ProfileCard: true,
          BulkOperations: true,
          ResourceBatchRenameModal: true,
          ResourceExportModal: true,
          PanelPagination: true,
          SortingBanner: true,
          TagFilterBar: true,
          EmptyState: true,
          MoreActionsMenu: { template: '<div><slot name="menu" :close="() => {}" /></div>' },
        },
      },
    });
    await profileWrapper.get('[data-testid="sync-profiles-btn"]').trigger('click');
    await flushPromises();
    expect(apiGetMock).toHaveBeenCalledTimes(1);
    expect(showToastMock).toHaveBeenLastCalledWith('数据已同步最新状态', 'success');
    profileWrapper.unmount();

    // 4. SubscriptionPanel 同步数据菜单项
    apiGetMock.mockClear();
    const subWrapper = mount(SubscriptionPanel, {
      props: {
        subscriptions: [dataStore.subscriptions[0]],
      },
      global: {
        plugins: [i18n],
        stubs: {
          Card: true,
          BulkOperations: true,
          ResourceBatchRenameModal: true,
          ResourceExportModal: true,
          PanelPagination: true,
          SortingBanner: true,
          TagFilterBar: true,
          EmptyState: true,
          draggable: true,
          MoreActionsMenu: { template: '<div><slot name="menu" :close="() => {}" /></div>' },
        },
      },
    });
    await subWrapper.get('[data-testid="sync-subscriptions-btn"]').trigger('click');
    await flushPromises();
    expect(apiGetMock).toHaveBeenCalledTimes(1);
    expect(showToastMock).toHaveBeenLastCalledWith('数据已同步最新状态', 'success');
    subWrapper.unmount();
  });
});

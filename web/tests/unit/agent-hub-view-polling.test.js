// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { nextTick } from 'vue';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { createI18n } from '@/i18n/index.js';
import { useAgentStore } from '@/stores/useAgentStore.js';
import { notifySessionCleared } from '@/utils/data-stale-bus.js';
import AgentHubView from '@/views/AgentHubView.vue';

const requestMock = vi.hoisted(() => vi.fn());
const showToastMock = vi.hoisted(() => vi.fn());

vi.mock('@/lib/http.js', () => ({
  request: (...args) => requestMock(...args),
}));

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({ showToast: showToastMock }),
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

class FakeWebSocket {
  static instances = [];

  constructor(url) {
    this.url = url;
    this.closed = false;
    this.onmessage = null;
    this.onerror = null;
    this.onclose = null;
    FakeWebSocket.instances.push(this);
  }

  emit(event, data) {
    if (typeof this.onmessage === 'function') {
      this.onmessage({ data: JSON.stringify({ event, data }) });
    }
  }

  triggerError() {
    if (typeof this.onerror === 'function') {
      this.onerror(new Event('error'));
    }
    if (typeof this.onclose === 'function') {
      this.onclose(new Event('close'));
    }
  }

  triggerClose() {
    this.closed = true;
    if (typeof this.onclose === 'function') {
      this.onclose(new Event('close'));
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

const HostSidebarStub = {
  props: ['workers', 'selectedWorkerId', 'hideIp', 'loading', 'commandBusyWorker'],
  emits: ['select', 'onboard', 'toggle-hide-ip', 'update:ordered-ids', 'restart', 'reconnect'],
  template: '<div data-testid="host-sidebar-stub" />',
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

function defaultRequestRouter(url) {
  if (url === '/api/agent/config') {
    return Promise.resolve({
      success: true,
      config: { enabled: true, endpoint: 'http://127.0.0.1:18080', hasToken: true },
    });
  }
  if (url === '/api/agent/workers') {
    return Promise.resolve({
      success: true,
      workers: [{ id: 'w-1', name: 'Node-1', publicHost: '1.1.1.1', online: true }],
    });
  }
  if (url === '/api/agent/inbounds') {
    return Promise.resolve({ success: true, inbounds: [] });
  }
  if (url === '/api/agent/users') {
    return Promise.resolve({ success: true, users: [] });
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
    return Promise.resolve({ success: true, version: '1.3.0-rc.1', workersOnline: 1, workersTotal: 1 });
  }
  if (url.endsWith('/outbounds')) {
    return Promise.resolve({ success: true, outbounds: [] });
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
        HostSidebar: HostSidebarStub,
        HostTelemetryBar: true,
        HostOverviewCard: true,
        InboundListTab: true,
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

describe('AgentHubView WS 实时推送与按需刷新逻辑', () => {
  const originalWebSocket = globalThis.WebSocket;

  beforeEach(() => {
    vi.useFakeTimers();
    setActivePinia(createPinia());
    localStorage.clear();
    sessionStorage.clear();
    FakeWebSocket.instances = [];
    globalThis.WebSocket = FakeWebSocket;
    requestMock.mockReset();
    requestMock.mockImplementation(defaultRequestRouter);
    showToastMock.mockReset();
  });

  afterEach(() => {
    useAgentStore().stopEventStream();
    globalThis.WebSocket = originalWebSocket;
    vi.useRealTimers();
    vi.clearAllMocks();
  });

  it('挂载后建立 WebSocket 连接并实时更新主机状态，不再执行 5s 定时轮询', async () => {
    const wrapper = mountAgentHub();
    await nextTick();
    expect(wrapper.find('[data-testid="agent-hub-live-toggle"]').text()).toBe('实时');
    expect(wrapper.find('[data-testid="agent-hub-stream-dot"]').classes()).toContain('bg-emerald-500');

    await flushPromises();

    expect(FakeWebSocket.instances).toHaveLength(1);
    const es = FakeWebSocket.instances[0];
    expect(es.url).toMatch(/\/api\/agent\/events\/ws$/);
    expect(wrapper.find('[data-testid="agent-hub-live-toggle"]').text()).toBe('实时');
    expect(wrapper.find('[data-testid="agent-hub-stream-dot"]').classes()).toContain('bg-emerald-500');

    requestMock.mockClear();

    // 收到 ready 事件后显示「实时推送」，且不再触发任何 5s HTTP 轮询
    es.emit('ready', {
      seq: 1,
      workersOnline: 1,
      workersTotal: 1,
      workers: [{ id: 'w-1', name: 'Node-1', publicHost: '1.1.1.1', online: true, wsConnected: true }],
    });
    await nextTick();
    expect(wrapper.find('[data-testid="agent-hub-live-toggle"]').text()).toBe('实时');

    // 等待 15s 确认完全没有 5s 轮询请求
    await vi.advanceTimersByTimeAsync(15000);
    await flushPromises();
    expect(requestMock).not.toHaveBeenCalled();

    // 收到仅主机遥测更新（resourcesChanged=false）：直接更新 workers，零 HTTP 请求
    es.emit('update', {
      seq: 2,
      workersOnline: 2,
      workersTotal: 2,
      resourcesChanged: false,
      workers: [
        { id: 'w-1', name: 'Node-1', publicHost: '1.1.1.1', online: true, wsConnected: true },
        { id: 'w-2', name: 'Node-2', publicHost: '2.2.2.2', online: true, wsConnected: true },
      ],
    });
    await flushPromises();
    expect(requestMock).not.toHaveBeenCalled();
    expect(wrapper.text()).toContain('2/2 在线');

    // 收到 resourcesChanged=true：仅刷新当前 hosts Tab 所需非 worker 资源（inbounds），不重复请求 workers
    es.emit('update', {
      seq: 3,
      workersOnline: 2,
      workersTotal: 2,
      resourcesChanged: true,
      workers: [
        { id: 'w-1', name: 'Node-1', publicHost: '1.1.1.1', online: true, wsConnected: true },
        { id: 'w-2', name: 'Node-2', publicHost: '2.2.2.2', online: true, wsConnected: true },
      ],
    });
    await flushPromises();
    expect(requestMock.mock.calls.map(([url]) => url)).toEqual(['/api/agent/inbounds']);

    wrapper.unmount();
    expect(es.closed).toBe(false);

    notifySessionCleared();
    expect(es.closed).toBe(true);
  });

  it('切换 Tab 时仅按需刷新当前 Tab 资源并中止过期请求，卸载时保留全局 WS 仅清理在途请求', async () => {
    const wrapper = mountAgentHub();
    await flushPromises();

    const es = FakeWebSocket.instances[0];
    es.emit('ready', {
      seq: 1,
      workersOnline: 1,
      workersTotal: 1,
      workers: [{ id: 'w-1', name: 'Node-1', publicHost: '1.1.1.1', online: true }],
    });
    await nextTick();

    const firstUsersDeferred = createDeferred();
    let capturedSignals = [];
    requestMock.mockImplementation((url, options) => {
      if (options?.signal) {
        capturedSignals.push({ url, signal: options.signal });
      }
      if (url === '/api/agent/users' && capturedSignals.some((c) => c.url === '/api/agent/users')) {
        return firstUsersDeferred.promise;
      }
      return defaultRequestRouter(url);
    });

    // 切换到 users Tab -> 仅请求 inbounds + users（不重复请求 workers）
    requestMock.mockClear();
    const tabs = wrapper.findComponent(TabsStub);
    await tabs.vm.$emit('update:modelValue', 'users');
    await nextTick();
    expect(requestMock.mock.calls.map(([url]) => url)).toEqual(['/api/agent/inbounds', '/api/agent/users']);
    const staleSignal = capturedSignals[0].signal;
    expect(staleSignal.aborted).toBe(false);

    // 尚未返回时切换到 routing Tab -> 立即 abort 上一轮信号，并仅请求 routing-profiles + balancers
    requestMock.mockClear();
    await tabs.vm.$emit('update:modelValue', 'routing');
    await nextTick();
    expect(staleSignal.aborted).toBe(true);
    expect(requestMock.mock.calls.map(([url]) => url)).toEqual(['/api/agent/routing-profiles', '/api/agent/balancers']);

    firstUsersDeferred.resolve({ success: true, users: [{ id: 'stale-u', email: 'stale@example.com' }] });
    await flushPromises();

    // 卸载时应保留全局 WebSocket 并中止任何在途资源请求
    const unmountDeferred = createDeferred();
    capturedSignals = [];
    requestMock.mockImplementation((url, options) => {
      if (options?.signal) {
        capturedSignals.push({ url, signal: options.signal });
      }
      if (url === '/api/agent/routing-profiles') {
        return unmountDeferred.promise;
      }
      return defaultRequestRouter(url);
    });
    es.emit('update', { seq: 2, workersOnline: 1, workersTotal: 1, resourcesChanged: true, workers: [] });
    await nextTick();
    const activeBeforeUnmount = capturedSignals[0].signal;
    expect(activeBeforeUnmount.aborted).toBe(false);

    wrapper.unmount();
    expect(activeBeforeUnmount.aborted).toBe(true);
    expect(es.closed).toBe(false);

    notifySessionCleared();
    expect(es.closed).toBe(true);
  });

  it('支持手动暂停/恢复 WS 推送，以及断线后自动退避重连', async () => {
    const wrapper = mountAgentHub();
    await flushPromises();

    const es1 = FakeWebSocket.instances[0];
    es1.emit('ready', { seq: 1, workersOnline: 1, workersTotal: 1, workers: [] });
    await nextTick();

    // 1. 断线（onerror + onclose 双触发）-> 文字保持「实时推送」不变，圆点切为琥珀色告警，2 秒后仅自动重建 1 个 WebSocket
    es1.triggerError();
    await nextTick();
    expect(es1.closed).toBe(true);
    expect(wrapper.find('[data-testid="agent-hub-live-toggle"]').text()).toBe('实时');
    expect(wrapper.find('[data-testid="agent-hub-stream-dot"]').classes()).toContain('bg-amber-500');

    await vi.advanceTimersByTimeAsync(2000);
    await nextTick();
    expect(FakeWebSocket.instances).toHaveLength(2);
    const es2 = FakeWebSocket.instances[1];
    es2.emit('ready', { seq: 2, workersOnline: 1, workersTotal: 1, workers: [] });
    await nextTick();
    expect(wrapper.find('[data-testid="agent-hub-live-toggle"]').text()).toBe('实时');
    expect(wrapper.find('[data-testid="agent-hub-stream-dot"]').classes()).toContain('bg-emerald-500');

    // 2. 点击暂停 -> 关闭 WS，文字切为「已暂停」+ 灰点，且不再自动重连
    await wrapper.find('[data-testid="agent-hub-live-toggle"]').trigger('click');
    await nextTick();
    expect(es2.closed).toBe(true);
    expect(wrapper.find('[data-testid="agent-hub-live-toggle"]').text()).toContain('已暂停');
    expect(wrapper.find('[data-testid="agent-hub-stream-dot"]').classes()).toContain('bg-fg-subtle');

    await vi.advanceTimersByTimeAsync(15000);
    expect(FakeWebSocket.instances).toHaveLength(2);

    // 3. 再次点击恢复 -> 立即显示「实时推送」且 500ms 宽限期内为绿点，超时未 ready 变琥珀点，收到 ready 后恢复绿点
    await wrapper.find('[data-testid="agent-hub-live-toggle"]').trigger('click');
    await nextTick();
    expect(FakeWebSocket.instances).toHaveLength(3);
    expect(wrapper.find('[data-testid="agent-hub-live-toggle"]').text()).toBe('实时');
    expect(wrapper.find('[data-testid="agent-hub-stream-dot"]').classes()).toContain('bg-emerald-500');

    await vi.advanceTimersByTimeAsync(500);
    await nextTick();
    expect(wrapper.find('[data-testid="agent-hub-stream-dot"]').classes()).toContain('bg-amber-500');

    FakeWebSocket.instances[2].emit('ready', { seq: 3, workersOnline: 1, workersTotal: 1, workers: [] });
    await nextTick();
    expect(wrapper.find('[data-testid="agent-hub-live-toggle"]').text()).toBe('实时');
    expect(wrapper.find('[data-testid="agent-hub-stream-dot"]').classes()).toContain('bg-emerald-500');

    wrapper.unmount();
  });

  it('主机列表视图不挂载 HostTelemetryBar，进入详情才挂载、返回列表后卸载', async () => {
    const wrapper = mountAgentHub();
    await flushPromises();

    const es = FakeWebSocket.instances[0];
    es.emit('ready', {
      seq: 1,
      workersOnline: 1,
      workersTotal: 1,
      workers: [{ id: 'w-1', name: 'Node-1', publicHost: '1.1.1.1', online: true }],
    });
    await nextTick();

    // 默认在列表视图（hostDetailOpen=false）：HostSidebar 可见，详情栏（HostTelemetryBar）未挂载
    const sidebar = wrapper.find('[data-testid="host-sidebar-stub"]');
    expect(sidebar.exists()).toBe(true);
    expect(sidebar.attributes('style') ?? '').not.toContain('display: none');
    expect(wrapper.find('host-telemetry-bar-stub').exists()).toBe(false);

    // 即使收到 WebSocket 推送，列表页也不会挂载 HostTelemetryBar
    es.emit('update', {
      seq: 2,
      workersOnline: 1,
      workersTotal: 1,
      resourcesChanged: false,
      workers: [{ id: 'w-1', name: 'Node-1', publicHost: '1.1.1.1', online: true }],
    });
    await nextTick();
    expect(wrapper.find('host-telemetry-bar-stub').exists()).toBe(false);

    // 点击主机进入详情：HostSidebar 使用 v-show 隐藏，HostTelemetryBar 正式挂载
    await wrapper.findComponent(HostSidebarStub).vm.$emit('select', 'w-1');
    await flushPromises();

    expect(sidebar.attributes('style') ?? '').toContain('display: none');
    expect(wrapper.find('host-telemetry-bar-stub').exists()).toBe(true);

    // 点击返回主机列表：HostTelemetryBar 卸载（触发 onUnmounted 中止请求），HostSidebar 恢复可见
    await wrapper.find('[data-testid="agent-hub-detail-back-btn"]').trigger('click');
    await nextTick();

    expect(wrapper.find('host-telemetry-bar-stub').exists()).toBe(false);
    expect(sidebar.attributes('style') ?? '').not.toContain('display: none');

    wrapper.unmount();
  });

  it('切出主机页后保持全局 WS 连接不断开并持续更新状态，切回时不重连且按需刷新脏资源', async () => {
    const wrapper1 = mountAgentHub();
    await flushPromises();

    expect(FakeWebSocket.instances).toHaveLength(1);
    const es = FakeWebSocket.instances[0];
    es.emit('ready', {
      seq: 1,
      workersOnline: 1,
      workersTotal: 1,
      workers: [{ id: 'w-1', name: 'Node-1', publicHost: '1.1.1.1', online: true, wsConnected: true }],
    });
    await flushPromises();

    // 1. 离开 AgentHubView（模拟路由切页）：不关闭全局 WS
    requestMock.mockClear();
    wrapper1.unmount();
    expect(es.closed).toBe(false);
    expect(FakeWebSocket.instances).toHaveLength(1);

    // 2. 离开期间后台继续收到主机遥测推送（resourcesChanged=false）：store 实时更新，零 HTTP 请求
    es.emit('update', {
      seq: 2,
      workersOnline: 1,
      workersTotal: 1,
      resourcesChanged: false,
      workers: [{ id: 'w-1', name: 'Node-1-Live', publicHost: '1.1.1.1', online: true, wsConnected: true }],
    });
    await flushPromises();
    expect(useAgentStore().workers[0]?.name).toBe('Node-1-Live');
    expect(useAgentStore().resourcesDirty).toBe(false);
    expect(requestMock).not.toHaveBeenCalled();

    // 3. 切回 AgentHubView：复用原 WS（无重连）、首帧即显示「实时推送」，且无多余 HTTP 刷新
    const wrapper2 = mountAgentHub();
    await nextTick();
    expect(FakeWebSocket.instances).toHaveLength(1);
    expect(es.closed).toBe(false);
    expect(wrapper2.find('[data-testid="agent-hub-live-toggle"]').text()).toBe('实时');
    await flushPromises();
    expect(requestMock).not.toHaveBeenCalled();

    // 4. 再次离开期间收到 resourcesChanged=true：标记脏状态，切回时触发一次静默补齐刷新
    wrapper2.unmount();
    es.emit('update', {
      seq: 3,
      workersOnline: 1,
      workersTotal: 1,
      resourcesChanged: true,
      workers: [{ id: 'w-1', name: 'Node-1-Live', publicHost: '1.1.1.1', online: true, wsConnected: true }],
    });
    await flushPromises();
    expect(useAgentStore().resourcesDirty).toBe(true);
    expect(requestMock).not.toHaveBeenCalled();

    const wrapper3 = mountAgentHub();
    await flushPromises();
    expect(FakeWebSocket.instances).toHaveLength(1);
    expect(requestMock.mock.calls.map(([url]) => url)).toEqual(
      expect.arrayContaining(['/api/agent/inbounds', '/api/agent/health']),
    );
    expect(useAgentStore().resourcesDirty).toBe(false);

    wrapper3.unmount();
  });

  it('WS 已连接时下发命令/重连不触发延迟轮询，收到失败命令回执即时告警；WS 暂停时保留延迟兜底刷新', async () => {
    requestMock.mockImplementation((url, options) => {
      if (url === '/api/agent/workers/w-1/command') {
        return Promise.resolve({
          success: true,
          command: { id: 'cmd-restart-1', action: 'restart_xray' },
        });
      }
      if (url === '/api/agent/workers/w-1/reconnect') {
        return Promise.resolve({ success: true });
      }
      return defaultRequestRouter(url, options);
    });

    const wrapper = mountAgentHub();
    await flushPromises();

    const ws = FakeWebSocket.instances[0];
    ws.emit('ready', {
      seq: 1,
      workersOnline: 1,
      workersTotal: 1,
      workers: [{ id: 'w-1', name: 'Node-1', publicHost: '1.1.1.1', online: true, wsConnected: true }],
    });
    await flushPromises();

    // 1. WS 在线时下发 restart 命令与重连：不触发 1.2s / 2.5s 盲等 /api/agent/workers 轮询
    requestMock.mockClear();
    showToastMock.mockClear();

    await wrapper
      .findComponent(HostSidebarStub)
      .vm.$emit('restart', { id: 'w-1', name: 'Node-1', publicHost: '1.1.1.1', online: true }, 'restart_xray');
    await flushPromises();
    await wrapper
      .findComponent(HostSidebarStub)
      .vm.$emit('reconnect', { id: 'w-1', name: 'Node-1', publicHost: '1.1.1.1', online: true });
    await flushPromises();

    await vi.advanceTimersByTimeAsync(3000);
    await flushPromises();
    expect(requestMock.mock.calls.map(([url]) => url)).not.toContain('/api/agent/workers');
    expect(requestMock.mock.calls.map(([url]) => url)).not.toContain('/api/agent/health');

    // 2. WS 推送匹配 command.id 的失败回执：立即弹出错误提示并刷新 health
    ws.emit('update', {
      seq: 2,
      workersOnline: 1,
      workersTotal: 1,
      resourcesChanged: false,
      workers: [
        {
          id: 'w-1',
          name: 'Node-1',
          publicHost: '1.1.1.1',
          online: true,
          wsConnected: true,
          lastCommandResult: {
            id: 'cmd-restart-1',
            action: 'restart_xray',
            ok: false,
            message: 'xray config invalid',
            finishedAt: '2026-12-14T10:00:00Z',
          },
        },
      ],
    });
    await flushPromises();
    expect(showToastMock).toHaveBeenCalledWith('xray config invalid', 'error');
    expect(requestMock.mock.calls.map(([url]) => url)).toContain('/api/agent/health');

    // 3. 暂停 WS 后下发命令：应保留 2.5s 延迟兜底刷新
    await wrapper.find('[data-testid="agent-hub-live-toggle"]').trigger('click');
    await nextTick();
    requestMock.mockClear();

    await wrapper
      .findComponent(HostSidebarStub)
      .vm.$emit('restart', { id: 'w-1', name: 'Node-1', publicHost: '1.1.1.1', online: true }, 'restart_xray');
    await flushPromises();
    expect(requestMock.mock.calls.map(([url]) => url)).not.toContain('/api/agent/workers');

    await vi.advanceTimersByTimeAsync(2500);
    await flushPromises();
    expect(requestMock.mock.calls.map(([url]) => url)).toEqual(
      expect.arrayContaining(['/api/agent/workers', '/api/agent/health']),
    );

    wrapper.unmount();
  });

  it('WS 推送常规流量计数时仅在内存中增量更新 inbounds/users，不触发任何 HTTP 全量刷新', async () => {
    requestMock.mockImplementation((url, options) => {
      if (url === '/api/agent/inbounds') {
        return Promise.resolve({
          success: true,
          inbounds: [{ id: 'ib-1', workerId: 'w-1', tag: 'vless-1', protocol: 'vless', port: 443, up: 10, down: 20, enable: true }],
        });
      }
      if (url === '/api/agent/users') {
        return Promise.resolve({
          success: true,
          users: [{ id: 'u-1', email: 'alice@example.com', up: 30, down: 40, enable: true }],
        });
      }
      return defaultRequestRouter(url, options);
    });

    const wrapper = mountAgentHub();
    await flushPromises();

    const store = useAgentStore();
    await wrapper.find('[data-tab="users"]').trigger('click');
    await flushPromises();

    expect(store.inbounds).toHaveLength(1);
    expect(store.users).toHaveLength(1);

    const ws = FakeWebSocket.instances[0];
    ws.emit('ready', {
      seq: 1,
      workersOnline: 1,
      workersTotal: 1,
      workers: [{ id: 'w-1', name: 'Node-1', publicHost: '1.1.1.1', online: true, wsConnected: true }],
    });
    await flushPromises();

    requestMock.mockClear();

    ws.emit('update', {
      seq: 2,
      workersOnline: 1,
      workersTotal: 1,
      resourcesChanged: false,
      workers: [{ id: 'w-1', name: 'Node-1', publicHost: '1.1.1.1', online: true, wsConnected: true }],
      inboundTraffic: { 'ib-1': { up: 1024, down: 2048 } },
      userTraffic: { 'u-1': { up: 512, down: 4096 } },
    });
    await flushPromises();

    expect(requestMock).not.toHaveBeenCalled();
    expect(store.inbounds[0].up).toBe(1024);
    expect(store.inbounds[0].down).toBe(2048);
    expect(store.users[0].up).toBe(512);
    expect(store.users[0].down).toBe(4096);
    expect(store.resourcesDirty).toBe(false);

    wrapper.unmount();
  });
});

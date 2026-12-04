// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { nextTick } from 'vue';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { createI18n } from '@/i18n/index.js';
import AgentHubView from '@/views/AgentHubView.vue';

const requestMock = vi.hoisted(() => vi.fn());
const showToastMock = vi.hoisted(() => vi.fn());

vi.mock('@/lib/http.js', () => ({
  request: (...args) => requestMock(...args),
}));

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({ showToast: showToastMock }),
}));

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
    return Promise.resolve({ success: true, config: { enabled: true, endpoint: 'http://127.0.0.1:18080', hasToken: true } });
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
    return Promise.resolve({ success: true, version: '1.0.0', workersOnline: 1, workersTotal: 1 });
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
        CloudflareDnsModal: true,
        NetDiagModal: true,
      },
    },
  });
}

describe('AgentHubView 按激活 Tab 轮询与中止逻辑', () => {
  beforeEach(() => {
    vi.useFakeTimers();
    setActivePinia(createPinia());
    localStorage.clear();
    requestMock.mockReset();
    requestMock.mockImplementation(defaultRequestRouter);
    showToastMock.mockReset();
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.clearAllMocks();
  });

  it('在 hosts / users / routing Tab 下仅轮询各自所需接口', async () => {
    const wrapper = mountAgentHub();
    await flushPromises();

    // hosts Tab 下触发一次 5s 轮询：仅请求 workers 与 inbounds
    requestMock.mockClear();
    await vi.advanceTimersByTimeAsync(5000);
    await flushPromises();

    let polledUrls = requestMock.mock.calls.map(([url]) => url);
    expect(polledUrls).toEqual(['/api/agent/workers', '/api/agent/inbounds']);

    // 切换到 users Tab：立即触发按 Tab 静默刷新（workers + inbounds + users）
    requestMock.mockClear();
    const tabs = wrapper.findComponent(TabsStub);
    await tabs.vm.$emit('update:modelValue', 'users');
    await flushPromises();

    polledUrls = requestMock.mock.calls.map(([url]) => url);
    expect(polledUrls).toEqual(['/api/agent/workers', '/api/agent/inbounds', '/api/agent/users']);
    expect(polledUrls).not.toContain('/api/agent/routing-profiles');

    // 切换到 routing Tab：仅请求 workers + routing-profiles + balancers
    requestMock.mockClear();
    await tabs.vm.$emit('update:modelValue', 'routing');
    await flushPromises();

    polledUrls = requestMock.mock.calls.map(([url]) => url);
    expect(polledUrls).toEqual(['/api/agent/workers', '/api/agent/routing-profiles', '/api/agent/balancers']);
    expect(polledUrls).not.toContain('/api/agent/inbounds');
    expect(polledUrls).not.toContain('/api/agent/users');

    wrapper.unmount();
  });

  it('切换 Tab 时中止在途轮询请求并丢弃过期响应，组件卸载时同样中止', async () => {
    const wrapper = mountAgentHub();
    await flushPromises();

    const firstWorkersDeferred = createDeferred();
    let capturedSignals = [];
    requestMock.mockImplementation((url, options) => {
      if (options?.signal) {
        capturedSignals.push({ url, signal: options.signal });
      }
      if (url === '/api/agent/workers' && capturedSignals.length === 1) {
        return firstWorkersDeferred.promise;
      }
      return defaultRequestRouter(url);
    });

    // 在 hosts Tab 触发在途轮询
    await vi.advanceTimersByTimeAsync(5000);
    await nextTick();
    expect(capturedSignals.length).toBeGreaterThan(0);
    const staleSignal = capturedSignals[0].signal;
    expect(staleSignal.aborted).toBe(false);

    // 在首个请求尚未完成时切换 Tab 到 users -> 应立即 abort 上一轮信号
    const tabs = wrapper.findComponent(TabsStub);
    await tabs.vm.$emit('update:modelValue', 'users');
    await nextTick();
    expect(staleSignal.aborted).toBe(true);

    // 即使旧响应迟到返回过期数据，也不应覆盖当前列表
    firstWorkersDeferred.resolve({
      success: true,
      workers: [{ id: 'stale-w', name: 'Stale-Worker', publicHost: '9.9.9.9', online: false }],
    });
    await flushPromises();

    const hostSidebar = wrapper.findComponent({ name: 'HostSidebar' });
    if (hostSidebar.exists()) {
      expect(hostSidebar.props('workers').some((w) => w.id === 'stale-w')).toBe(false);
    }

    // 再次发起在途轮询并在完成前卸载组件，应中止该请求并停止定时器
    const unmountDeferred = createDeferred();
    capturedSignals = [];
    requestMock.mockImplementation((url, options) => {
      if (options?.signal) {
        capturedSignals.push({ url, signal: options.signal });
      }
      if (url === '/api/agent/workers') {
        return unmountDeferred.promise;
      }
      return defaultRequestRouter(url);
    });

    await vi.advanceTimersByTimeAsync(5000);
    await nextTick();
    expect(capturedSignals.length).toBeGreaterThan(0);
    const activeBeforeUnmount = capturedSignals[0].signal;
    expect(activeBeforeUnmount.aborted).toBe(false);

    wrapper.unmount();
    expect(activeBeforeUnmount.aborted).toBe(true);

    requestMock.mockClear();
    await vi.advanceTimersByTimeAsync(10000);
    expect(requestMock).not.toHaveBeenCalled();
  });

  it('点击暂停轮询按钮后不再按间隔请求后台接口', async () => {
    const wrapper = mountAgentHub();
    await flushPromises();

    const pauseBtn = wrapper.findAll('button').find((b) => b.text().includes('5s 刷新'));
    expect(pauseBtn).toBeTruthy();
    await pauseBtn.trigger('click');
    await nextTick();
    expect(wrapper.text()).toContain('已暂停');

    requestMock.mockClear();
    await vi.advanceTimersByTimeAsync(15000);
    await flushPromises();
    expect(requestMock).not.toHaveBeenCalled();

    wrapper.unmount();
  });
});

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { effectScope, nextTick } from 'vue';
import { createMemoryHistory, createRouter } from 'vue-router';
import DashboardAnalyticsPanel from '@/components/analytics/DashboardAnalyticsPanel.vue';
import AuditLogsPanel from '@/components/log-center/AuditLogsPanel.vue';
import ErrorReportsPanel from '@/components/log-center/ErrorReportsPanel.vue';
import SystemLogsPanel from '@/components/log-center/SystemLogsPanel.vue';
import { useManualNodes } from '@/composables/useManualNodes.js';
import { buildPanelRoutes } from '@/router/index.js';
import { mountWithPlugins } from '../helpers/mount.js';
import { PASSIVE_SELECT_STUBS, SwitchStub } from '../helpers/stubs.js';

const {
  apiGetMock,
  apiDelMock,
  fetchSystemLogsMock,
  fetchAuditLogsMock,
  fetchErrorReportsMock,
  confirmActionMock,
  showToastMock,
} = vi.hoisted(() => ({
  apiGetMock: vi.fn(),
  apiDelMock: vi.fn(),
  fetchSystemLogsMock: vi.fn(),
  fetchAuditLogsMock: vi.fn(),
  fetchErrorReportsMock: vi.fn(),
  confirmActionMock: vi.fn(),
  showToastMock: vi.fn(),
}));

vi.mock('@/lib/http.js', () => ({
  api: {
    get: (...args) => apiGetMock(...args),
    post: vi.fn(),
    patch: vi.fn(),
    del: (...args) => apiDelMock(...args),
  },
  request: vi.fn(),
  APIError: class APIError extends Error {},
}));

vi.mock('@/lib/system-logs-api.js', () => ({
  fetchSystemLogs: (...args) => fetchSystemLogsMock(...args),
  clearSystemLogs: vi.fn(),
  updateSystemLogSettings: vi.fn(),
  downloadSystemLogFile: vi.fn(),
  fetchErrorReports: (...args) => fetchErrorReportsMock(...args),
  clearErrorReports: vi.fn(),
  fetchAuditLogs: (...args) => fetchAuditLogsMock(...args),
  clearAuditLogs: vi.fn(),
  downloadDiagnosticsBundle: vi.fn(),
}));

vi.mock('@/composables/useConfirm.js', () => ({
  confirmAction: (...args) => confirmActionMock(...args),
}));

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({ showToast: showToastMock }),
}));

vi.mock('@/components/analytics/AnalyticsTrendChart.vue', () => ({
  __esModule: true,
  [Symbol.toStringTag]: 'Module',
  default: { name: 'AnalyticsTrendChart', template: '<div data-testid="stub-trend-chart" />' },
}));

vi.mock('@/components/analytics/AnalyticsWorldMap.vue', () => ({
  __esModule: true,
  [Symbol.toStringTag]: 'Module',
  default: { name: 'AnalyticsWorldMap', template: '<div data-testid="stub-world-map" />' },
}));

vi.mock('echarts/core', () => ({
  use: vi.fn(),
  getMap: vi.fn(() => true),
  registerMap: vi.fn(),
  init: vi.fn(() => ({
    setOption: vi.fn(),
    resize: vi.fn(),
    dispose: vi.fn(),
  })),
}));

class MockWebSocket {
  static instances = [];

  constructor(url) {
    this.url = url;
    this.closed = false;
    this.onmessage = null;
    this.onerror = null;
    this.onclose = null;
    MockWebSocket.instances.push(this);
  }

  emit(event, data) {
    if (typeof this.onmessage === 'function') {
      this.onmessage({ data: JSON.stringify({ event, data }) });
    }
  }

  triggerDisconnect() {
    if (typeof this.onerror === 'function') {
      this.onerror(new Event('error'));
    }
    if (typeof this.onclose === 'function') {
      this.onclose(new Event('close'));
    }
  }

  close() {
    this.closed = true;
  }
}

function setDocumentVisibility(state) {
  Object.defineProperty(document, 'visibilityState', {
    configurable: true,
    value: state,
  });
  document.dispatchEvent(new Event('visibilitychange'));
}

function createDeferred() {
  let resolve;
  let reject;
  const promise = new Promise((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

describe('Wave 3 reactive queries & visibility-aware lifecycles', () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    localStorage.clear();
    sessionStorage.clear();
    MockWebSocket.instances = [];
    apiGetMock.mockReset();
    apiDelMock.mockReset();
    fetchSystemLogsMock.mockReset();
    fetchAuditLogsMock.mockReset();
    fetchErrorReportsMock.mockReset();
    confirmActionMock.mockReset();
    showToastMock.mockReset();
    setDocumentVisibility('visible');
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
    setDocumentVisibility('visible');
    localStorage.clear();
    sessionStorage.clear();
  });

  it('pauses DashboardAnalyticsPanel refetchInterval when page is hidden and resumes when visible', async () => {
    vi.useFakeTimers();

    apiGetMock.mockImplementation(async (url) => {
      const target = String(url);
      if (target.includes('/api/analytics/summary')) {
        return {
          success: true,
          data: {
            range: '24h',
            fromMs: 0,
            toMs: 1000,
            overview: {
              totalVisits: 5,
              uniqueVisitors: 2,
              realtimeVisits5m: 1,
              realtimeVisits1h: 5,
              allowedVisits: 5,
              blockedVisits: 0,
              errorVisits: 0,
              blockRate: 0,
              avgDurationMs: 12,
              topCountryCode: 'US',
              topCountry: 'United States',
              topCountryVisits: 5,
            },
            timeseries: [],
            breakdowns: {
              countries: [],
              cities: [],
              clients: [],
              browsers: [],
              browserTypes: [],
              oses: [],
              devices: [],
              deviceTypes: [],
              referers: [],
              languages: [],
              timezones: [],
              rejectReasons: [],
              profiles: [],
            },
          },
        };
      }
      if (target.includes('/api/analytics/geo')) {
        return { success: true, data: { countries: [], cities: [] } };
      }
      if (target.includes('/api/analytics/events')) {
        return { success: true, data: { items: [], total: 0, page: 1, pageSize: 50, totalPages: 1 } };
      }
      return { success: true, data: {} };
    });

    const router = createRouter({
      history: createMemoryHistory(),
      routes: buildPanelRoutes('/panel'),
    });
    await router.push('/panel/dashboard');
    await router.isReady();

    const { wrapper } = mountWithPlugins(DashboardAnalyticsPanel, {
      router,
      queryClient: true,
      stubs: { ...PASSIVE_SELECT_STUBS },
    });
    await flushPromises();

    // Initial summary + geo + events
    const initialCalls = apiGetMock.mock.calls.length;
    expect(initialCalls).toBe(3);

    // Hide tab and advance 25s -> 0 background polls should fire
    setDocumentVisibility('hidden');
    await nextTick();
    await vi.advanceTimersByTimeAsync(25_000);
    await flushPromises();
    expect(apiGetMock.mock.calls.length).toBe(initialCalls);

    // Return visible and advance 10.5s -> polling resumes cleanly
    setDocumentVisibility('visible');
    await nextTick();
    await vi.advanceTimersByTimeAsync(10_500);
    await flushPromises();
    expect(apiGetMock.mock.calls.length).toBeGreaterThan(initialCalls);

    wrapper.unmount();
  });

  it('closes SystemLogsPanel WebSocket on hidden, reconnects on visible, and applies exponential backoff reset on ready', async () => {
    vi.useFakeTimers();
    vi.stubGlobal('WebSocket', MockWebSocket);

    fetchSystemLogsMock.mockResolvedValue({
      entries: [
        {
          seq: 1,
          time: '2026-12-27T01:00:00Z',
          level: 'INFO',
          module: 'api',
          message: 'boot ready',
          attrs: {},
        },
      ],
      total: 1,
      hasMore: false,
      level: 'info',
      format: 'text',
      logHttpAll: false,
      bufferSize: 1,
      bufferCap: 2000,
      files: [{ name: 'master.log', size: 100, modTime: '2026-12-27T01:00:00Z', current: true }],
    });

    const { wrapper } = mountWithPlugins(SystemLogsPanel, {
      queryClient: true,
      stubs: { ...PASSIVE_SELECT_STUBS, Switch: SwitchStub },
    });
    await flushPromises();

    expect(MockWebSocket.instances.length).toBe(1);
    expect(MockWebSocket.instances[0].closed).toBe(false);

    // Hidden closes WS and prevents reconnect timers
    setDocumentVisibility('hidden');
    expect(MockWebSocket.instances[0].closed).toBe(true);
    await vi.advanceTimersByTimeAsync(10_000);
    expect(MockWebSocket.instances.length).toBe(1);

    // Returning visible reopens WS immediately
    setDocumentVisibility('visible');
    expect(MockWebSocket.instances.length).toBe(2);

    // Disconnect #1 -> 2000ms backoff
    MockWebSocket.instances[1].triggerDisconnect();
    await vi.advanceTimersByTimeAsync(1_900);
    expect(MockWebSocket.instances.length).toBe(2);
    await vi.advanceTimersByTimeAsync(200);
    expect(MockWebSocket.instances.length).toBe(3);

    // Disconnect #2 without ready -> 4000ms backoff
    MockWebSocket.instances[2].triggerDisconnect();
    await vi.advanceTimersByTimeAsync(3_900);
    expect(MockWebSocket.instances.length).toBe(3);
    await vi.advanceTimersByTimeAsync(200);
    expect(MockWebSocket.instances.length).toBe(4);

    // Emit ready -> resets backoff back to 2000ms
    MockWebSocket.instances[3].emit('ready', { level: 'info' });
    MockWebSocket.instances[3].triggerDisconnect();
    await vi.advanceTimersByTimeAsync(1_900);
    expect(MockWebSocket.instances.length).toBe(4);
    await vi.advanceTimersByTimeAsync(200);
    expect(MockWebSocket.instances.length).toBe(5);

    wrapper.unmount();
  });

  it('hydrates AuditLogsPanel and ErrorReportsPanel synchronously from Vue Query cache on warm remount', async () => {
    fetchAuditLogsMock.mockResolvedValue({
      entries: [
        {
          id: 'aud-1',
          ts: 1700000000000,
          category: 'settings',
          action: 'settings.update',
          actor: 'admin',
          ip: '127.0.0.1',
          status: 'success',
          target: 'main',
        },
      ],
      total: 1,
    });
    fetchErrorReportsMock.mockResolvedValue([
      {
        id: 'err-1',
        receivedAt: '2026-12-27T01:00:00Z',
        message: 'Sample frontend error',
        context: 'TestContext',
        url: 'https://panel.example.com/panel/dashboard',
        ip: '127.0.0.1',
      },
    ]);

    // AuditLogsPanel cold + warm remount
    const auditFirst = mountWithPlugins(AuditLogsPanel, {
      queryClient: true,
      stubs: { ...PASSIVE_SELECT_STUBS },
    });
    await flushPromises();
    expect(auditFirst.wrapper.text()).toContain('settings.update');
    expect(fetchAuditLogsMock).toHaveBeenCalledTimes(1);
    const auditClient = auditFirst.queryClient;
    auditFirst.wrapper.unmount();

    const auditWarm = mountWithPlugins(AuditLogsPanel, {
      queryClient: auditClient,
      stubs: { ...PASSIVE_SELECT_STUBS },
    });
    expect(auditWarm.wrapper.find('[data-testid="audit-logs-loading"]').exists()).toBe(false);
    expect(auditWarm.wrapper.text()).toContain('settings.update');
    await flushPromises();
    expect(fetchAuditLogsMock).toHaveBeenCalledTimes(1);
    auditWarm.wrapper.unmount();

    // ErrorReportsPanel cold + warm remount
    const errFirst = mountWithPlugins(ErrorReportsPanel, {
      queryClient: true,
      stubs: { ...PASSIVE_SELECT_STUBS },
    });
    await flushPromises();
    expect(errFirst.wrapper.text()).toContain('Sample frontend error');
    expect(fetchErrorReportsMock).toHaveBeenCalledTimes(1);
    const errClient = errFirst.queryClient;
    errFirst.wrapper.unmount();

    const errWarm = mountWithPlugins(ErrorReportsPanel, {
      queryClient: errClient,
      stubs: { ...PASSIVE_SELECT_STUBS },
    });
    expect(errWarm.wrapper.find('[data-testid="error-reports-loading"]').exists()).toBe(false);
    expect(errWarm.wrapper.text()).toContain('Sample frontend error');
    await flushPromises();
    expect(fetchErrorReportsMock).toHaveBeenCalledTimes(1);
    errWarm.wrapper.unmount();
  });

  it('retains previous page items via keepPreviousData while fetching the next manual nodes page', async () => {
    const page2Deferred = createDeferred();
    let callCount = 0;
    apiGetMock.mockImplementation(() => {
      callCount += 1;
      if (callCount === 1) {
        return Promise.resolve({
          success: true,
          data: {
            items: [{ id: 'n-p1', name: 'Page 1 Node', url: 'vless://u@1.1.1.1:443', enabled: true, tags: [] }],
            total: 40,
            filteredTotal: 40,
            page: 1,
            pageSize: 24,
            totalPages: 2,
            tags: [],
            facets: { protocols: [], networks: [], countries: [] },
          },
        });
      }
      return page2Deferred.promise;
    });

    const scope = effectScope();
    const manual = scope.run(() => useManualNodes({ serverPagination: true }));
    await manual.refreshNodesPage();
    expect(manual.paginatedManualNodes.value[0].id).toBe('n-p1');
    expect(manual.isPageFetching.value).toBe(false);

    // Move to page 2 -> keeps page 1 rows visible while fetching page 2
    manual.changeManualNodesPage(2);
    await nextTick();
    expect(manual.isPageFetching.value).toBe(true);
    expect(manual.paginatedManualNodes.value[0].id).toBe('n-p1');

    page2Deferred.resolve({
      success: true,
      data: {
        items: [{ id: 'n-p2', name: 'Page 2 Node', url: 'vless://u@2.2.2.2:443', enabled: true, tags: [] }],
        total: 40,
        filteredTotal: 40,
        page: 2,
        pageSize: 24,
        totalPages: 2,
        tags: [],
        facets: { protocols: [], networks: [], countries: [] },
      },
    });
    await flushPromises();

    expect(manual.isPageFetching.value).toBe(false);
    expect(manual.paginatedManualNodes.value[0].id).toBe('n-p2');
    scope.stop();
  });
});

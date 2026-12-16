import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { buildPanelRoutes } from '@/router/index.js';
import { nextTick } from 'vue';
import { flushPromises } from '@vue/test-utils';
import { getClientInfo } from '@/lib/utils.js';
import LogsCenterView from '@/views/LogsCenterView.vue';
import SystemLogsPanel from '@/components/log-center/SystemLogsPanel.vue';
import AuditLogsPanel from '@/components/log-center/AuditLogsPanel.vue';
import { mountWithPlugins } from '../helpers/mount.js';
import { PASSIVE_SELECT_STUBS, SwitchStub } from '../helpers/stubs.js';

const fetchSystemLogsMock = vi.hoisted(() => vi.fn());
const clearSystemLogsMock = vi.hoisted(() => vi.fn());
const updateSystemLogSettingsMock = vi.hoisted(() => vi.fn());
const downloadSystemLogFileMock = vi.hoisted(() => vi.fn());
const fetchErrorReportsMock = vi.hoisted(() => vi.fn());
const clearErrorReportsMock = vi.hoisted(() => vi.fn());
const fetchAuditLogsMock = vi.hoisted(() => vi.fn());
const clearAuditLogsMock = vi.hoisted(() => vi.fn());
const fetchAgentWorkersMock = vi.hoisted(() => vi.fn());
const fetchAgentWorkerLogsMock = vi.hoisted(() => vi.fn());
const httpGetMock = vi.hoisted(() => vi.fn());
const httpDelMock = vi.hoisted(() => vi.fn());
const downloadDiagnosticsBundleMock = vi.hoisted(() => vi.fn());
const downloadBlobFileMock = vi.hoisted(() => vi.fn());
const confirmActionMock = vi.hoisted(() => vi.fn());
const showToastMock = vi.hoisted(() => vi.fn());

vi.mock('@/lib/system-logs-api.js', () => ({
  fetchSystemLogs: (...args) => fetchSystemLogsMock(...args),
  clearSystemLogs: (...args) => clearSystemLogsMock(...args),
  updateSystemLogSettings: (...args) => updateSystemLogSettingsMock(...args),
  downloadSystemLogFile: (...args) => downloadSystemLogFileMock(...args),
  fetchErrorReports: (...args) => fetchErrorReportsMock(...args),
  clearErrorReports: (...args) => clearErrorReportsMock(...args),
  fetchAuditLogs: (...args) => fetchAuditLogsMock(...args),
  clearAuditLogs: (...args) => clearAuditLogsMock(...args),
  downloadDiagnosticsBundle: (...args) => downloadDiagnosticsBundleMock(...args),
}));

vi.mock('@/lib/agent-api.js', () => ({
  fetchAgentWorkers: (...args) => fetchAgentWorkersMock(...args),
  fetchAgentWorkerLogs: (...args) => fetchAgentWorkerLogsMock(...args),
}));

vi.mock('@/lib/http.js', () => ({
  api: {
    get: (...args) => httpGetMock(...args),
    del: (...args) => httpDelMock(...args),
  },
}));

vi.mock('@/utils/import-file.js', () => ({
  downloadBlobFile: (...args) => downloadBlobFileMock(...args),
}));

vi.mock('@/composables/useConfirm.js', () => ({
  confirmAction: (...args) => confirmActionMock(...args),
}));

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({ showToast: showToastMock }),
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

  triggerError() {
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

const SAMPLE_ENTRIES = [
  {
    seq: 2,
    time: '2026-12-04T08:00:01Z',
    level: 'WARN',
    module: 'csrf',
    message: 'csrf check rejected',
    reqId: 'req-403-abc',
    attrs: {
      reason: 'origin_not_allowed',
      ua: 'v2rayNG/2.4.5',
      path: '/api/releases/batch',
    },
  },
  {
    seq: 1,
    time: '2026-12-04T08:00:00Z',
    level: 'INFO',
    module: 'master',
    message: 'listening on 127.0.0.1:18080',
    reqId: 'req-boot-1',
    attrs: {},
  },
];

async function mountLogsView({ skipFlush = false } = {}) {
  const { wrapper } = mountWithPlugins(LogsCenterView, {
    queryClient: true,
    stubs: { ...PASSIVE_SELECT_STUBS, Switch: SwitchStub },
  });
  if (!skipFlush) {
    await flushPromises();
  }
  return { wrapper };
}

beforeEach(() => {
  sessionStorage.clear();
  MockWebSocket.instances = [];
  vi.stubGlobal('WebSocket', MockWebSocket);
  fetchSystemLogsMock.mockResolvedValue({
    entries: SAMPLE_ENTRIES,
    total: 2,
    hasMore: false,
    level: 'info',
    format: 'text',
    logHttpAll: false,
    bufferSize: 2,
    bufferCap: 2000,
    files: [{ name: 'master.log', size: 120, modTime: '2026-12-04T08:00:01Z', current: true }],
  });
  updateSystemLogSettingsMock.mockResolvedValue({
    level: 'debug',
    logHttpAll: true,
    format: 'text',
  });
  clearSystemLogsMock.mockResolvedValue({ success: true });
  fetchErrorReportsMock.mockResolvedValue([
    {
      id: 'err-1',
      receivedAt: '2026-12-04T08:01:00Z',
      message: 'Uncaught ReferenceError: x is not defined',
      context: 'DashboardView',
      url: 'https://panel.example.com/panel',
      stack: 'at DashboardView.vue:42',
    },
  ]);
  clearErrorReportsMock.mockResolvedValue({ success: true });
  fetchAuditLogsMock.mockResolvedValue({
    entries: [
      {
        id: 'audit-1',
        timestamp: 1733300000000,
        action: 'auth.login_failed',
        category: 'auth',
        actor: 'anonymous',
        ip: '198.51.100.2',
        reqId: 'req-403-abc',
        target: 'admin',
        status: 'failure',
        detail: { reason: 'invalid_password' },
      },
    ],
    total: 1,
  });
  clearAuditLogsMock.mockResolvedValue({ success: true });
  downloadDiagnosticsBundleMock.mockResolvedValue({
    blob: new Blob(['zip'], { type: 'application/zip' }),
    filename: 'mihub-diagnostics-test.zip',
  });
  fetchAgentWorkersMock.mockResolvedValue({
    success: true,
    workers: [{ id: 'wk-1', name: 'Tokyo-1', online: true }],
  });
  fetchAgentWorkerLogsMock.mockResolvedValue({
    success: true,
    lines: ['2026-12-04T08:00:00Z worker started'],
    logsUpdatedAt: '2026-12-04T08:00:00Z',
  });
  httpGetMock.mockResolvedValue({
    data: [
      {
        id: 'acc-1',
        profileName: 'Main',
        status: 'success',
        clientIp: '203.0.113.10',
        userAgent: 'Exclave/0.17.80',
        timestamp: '2026-12-04T08:00:00Z',
      },
    ],
  });
  httpDelMock.mockResolvedValue({ success: true });
  confirmActionMock.mockResolvedValue(true);
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.clearAllMocks();
});

describe('LogsCenterView', () => {
  it('loads system logs, filters by reqId & search, receives WS frames, and closes WebSocket on unmount', async () => {
    const { wrapper } = await mountLogsView();

    expect(fetchSystemLogsMock).toHaveBeenCalledTimes(1);
    expect(wrapper.findAll('[data-testid="system-log-row"]').length).toBe(2);

    // Live WebSocket connected and appends incoming frame.
    expect(MockWebSocket.instances.length).toBe(1);
    const es = MockWebSocket.instances[0];
    expect(es.url).toMatch(/\/api\/system\/logs\/ws$/);
    es.emit('ready', { level: 'info' });
    await flushPromises();
    expect(wrapper.get('[data-testid="system-logs-stream-status"]').text()).toBe('实时');

    es.emit('log', {
      seq: 3,
      time: '2026-12-04T08:00:05Z',
      level: 'ERROR',
      module: 'api',
      message: 'database is closed',
      reqId: 'req-500-xyz',
      attrs: { op: 'data.load' },
    });
    await flushPromises();
    expect(wrapper.findAll('[data-testid="system-log-row"]').length).toBe(3);

    // Clicking reqId pill filters rows down to matching reqId.
    const reqButtons = wrapper.findAll('[data-testid="log-reqid-btn"]');
    await reqButtons[1].trigger('click');
    await flushPromises();
    expect(wrapper.find('[data-testid="active-reqid-chip"]').exists()).toBe(true);
    expect(wrapper.findAll('[data-testid="system-log-row"]').length).toBe(1);
    expect(wrapper.text()).toContain('origin_not_allowed');

    // Clear reqId trace chip.
    await wrapper.get('[data-testid="active-reqid-chip"]').trigger('click');
    await flushPromises();
    expect(wrapper.findAll('[data-testid="system-log-row"]').length).toBe(3);

    // Search filters by message/attr.
    await wrapper.get('[data-testid="system-logs-search-input"]').setValue('database is closed');
    await flushPromises();
    expect(wrapper.findAll('[data-testid="system-log-row"]').length).toBe(1);

    // Toggle logHttpAll switch triggers PUT /api/system/logs/level.
    await wrapper.get('[data-testid="log-http-all-switch"]').trigger('click');
    await flushPromises();
    expect(updateSystemLogSettingsMock).toHaveBeenCalledWith({ logHttpAll: true });

    // Unmount closes WebSocket.
    wrapper.unmount();
    expect(es.closed).toBe(true);
  });

  it('switches to Error Reports tab, renders reports, and clears them', async () => {
    const { wrapper } = await mountLogsView();

    await wrapper.get('[data-testid="logs-tab-errors"]').trigger('click');
    await vi.waitFor(() => {
      expect(fetchErrorReportsMock).toHaveBeenCalledTimes(1);
    });
    await flushPromises();
    expect(wrapper.findAll('[data-testid="error-report-row"]').length).toBe(1);
    expect(wrapper.text()).toContain('Uncaught ReferenceError');

    await wrapper.get('[data-testid="error-reports-clear-btn"]').trigger('click');
    await flushPromises();
    expect(confirmActionMock).toHaveBeenCalledTimes(1);
    expect(clearErrorReportsMock).toHaveBeenCalledTimes(1);
    expect(wrapper.findAll('[data-testid="error-report-row"]').length).toBe(0);

    wrapper.unmount();
  });

  it('exports redacted diagnostic bundle, renders Audit Logs tab, and traces reqId back to System Logs', async () => {
    const { wrapper } = await mountLogsView();

    await wrapper.get('[data-testid="export-diagnostics-bundle-btn"]').trigger('click');
    await flushPromises();
    expect(downloadDiagnosticsBundleMock).toHaveBeenCalledTimes(1);
    expect(downloadBlobFileMock).toHaveBeenCalledTimes(1);

    await wrapper.get('[data-testid="logs-tab-audit"]').trigger('click');
    await vi.waitFor(() => {
      expect(fetchAuditLogsMock).toHaveBeenCalledTimes(1);
    });
    await flushPromises();
    expect(wrapper.findAll('[data-testid="audit-log-row"]').length).toBe(1);
    expect(wrapper.text()).toContain('auth.login_failed');

    // Clicking reqId pill switches back to System Logs tab tracing that reqId.
    await wrapper.get('[data-testid="audit-reqid-btn"]').trigger('click');
    await flushPromises();
    expect(wrapper.find('[data-testid="active-reqid-chip"]').exists()).toBe(true);
    expect(wrapper.get('[data-testid="active-reqid-chip"]').text()).toContain('req-403-abc');
    expect(wrapper.findAll('[data-testid="system-log-row"]').length).toBe(1);

    // Switch back and clear audit logs.
    await wrapper.get('[data-testid="logs-tab-audit"]').trigger('click');
    await flushPromises();
    await wrapper.get('[data-testid="audit-logs-clear-btn"]').trigger('click');
    await flushPromises();
    expect(clearAuditLogsMock).toHaveBeenCalledTimes(1);

    wrapper.unmount();
  });

  it('renders single embedded subbar and mobile filter grid without standalone /logs route', async () => {
    const logsRoute = buildPanelRoutes('/panel').find((r) => r.name === 'LogsCenter');
    expect(logsRoute).toBeUndefined();

    const { wrapper } = await mountLogsView();

    const subbar = wrapper.get('[data-testid="logs-embedded-subbar"]');
    const tablist = wrapper.get('[data-testid="logs-embedded-tablist"]');
    const exportBtn = wrapper.get('[data-testid="export-diagnostics-bundle-btn"]');
    expect(wrapper.find('[data-testid="logs-topbar"]').exists()).toBe(false);
    expect(subbar.element.contains(tablist.element)).toBe(true);
    expect(subbar.element.contains(exportBtn.element)).toBe(true);

    const filterBar = wrapper.get('[data-testid="system-logs-filter-bar"]');
    const selectGrid = filterBar.find('.grid.grid-cols-2');
    expect(selectGrid.exists()).toBe(true);
    expect(selectGrid.find('[data-testid="system-logs-level-filter"]').exists()).toBe(true);
    expect(selectGrid.find('[data-testid="system-logs-module-filter"]').exists()).toBe(true);

    const es = MockWebSocket.instances[0];
    es.emit('ready', { level: 'info' });
    await flushPromises();
    expect(wrapper.get('[data-testid="system-logs-stream-status"]').text()).toBe('实时');

    await wrapper.get('[data-testid="system-logs-live-toggle"]').trigger('click');
    await flushPromises();
    expect(wrapper.get('[data-testid="system-logs-stream-status"]').text()).toContain('已暂停');

    await wrapper.get('[data-testid="system-logs-refresh-btn"]').trigger('click');
    await flushPromises();
    expect(fetchSystemLogsMock).toHaveBeenCalledTimes(2);

    // Scroll container prevents horizontal overflow drift on mobile and attr chips wrap cleanly.
    const scrollBox = wrapper.find('.overflow-y-auto');
    expect(scrollBox.exists()).toBe(true);
    expect(scrollBox.classes()).toContain('overflow-x-hidden');
    expect(scrollBox.classes()).not.toContain('overscroll-contain');
    expect(wrapper.text()).toContain('ua=');
    expect(wrapper.text()).toContain('v2rayNG/2.4.5');
    expect(wrapper.findAll('.break-all').length).toBeGreaterThan(0);

    wrapper.unmount();
  });

  it('allows vertical scroll chaining on all five log center list containers while keeping horizontal clipping', async () => {
    const { wrapper } = await mountLogsView();

    const tabs = ['system', 'workers', 'access', 'audit', 'errors'];
    for (const tab of tabs) {
      await wrapper.get(`[data-testid="logs-tab-${tab}"]`).trigger('click');
      await vi.waitFor(() => {
        const box = wrapper.find('.overflow-y-auto');
        expect(box.exists()).toBe(true);
      });
      await flushPromises();

      const scrollBox = wrapper.find('.overflow-y-auto');
      expect(scrollBox.exists()).toBe(true);
      expect(scrollBox.classes()).toContain('overflow-x-hidden');
      expect(scrollBox.classes()).not.toContain('overscroll-contain');
    }

    wrapper.unmount();
  });

  it('keeps stable 2-state live toggle label with 500ms grace dot and manual-only refresh spinner', async () => {
    vi.useFakeTimers();
    try {
      let resolveInitialFetch;
      fetchSystemLogsMock.mockImplementationOnce(
        () =>
          new Promise((resolve) => {
            resolveInitialFetch = resolve;
          }),
      );

      const { wrapper } = await mountLogsView({ skipFlush: true });
      await nextTick();

      const statusEl = () => wrapper.get('[data-testid="system-logs-stream-status"]');
      const dotEl = () => wrapper.get('[data-testid="system-logs-stream-dot"]');
      const refreshIcon = () => wrapper.get('[data-testid="system-logs-refresh-btn"] svg');

      // Initial load: label stays "实时", dot is green within 500ms grace, refresh icon does NOT spin
      expect(statusEl().text()).toBe('实时');
      expect(dotEl().classes()).toContain('bg-emerald-500');
      expect(refreshIcon().classes()).not.toContain('animate-spin');
      expect(MockWebSocket.instances).toHaveLength(0);

      resolveInitialFetch({
        entries: SAMPLE_ENTRIES,
        total: 2,
        hasMore: false,
        level: 'info',
        format: 'text',
        logHttpAll: false,
        bufferSize: 2,
        bufferCap: 2000,
        files: [{ name: 'master.log', size: 120, modTime: '2026-12-04T08:00:01Z', current: true }],
      });
      await flushPromises();

      // Within 500ms before WS ready: label stays "实时", dot still optimistically green
      expect(MockWebSocket.instances).toHaveLength(1);
      expect(statusEl().text()).toBe('实时');
      expect(dotEl().classes()).toContain('bg-emerald-500');

      // Exceeding 500ms without ready turns dot amber while keeping label stable
      await vi.advanceTimersByTimeAsync(500);
      await nextTick();
      expect(statusEl().text()).toBe('实时');
      expect(dotEl().classes()).toContain('bg-amber-500');

      const es1 = MockWebSocket.instances[0];
      es1.emit('ready', { level: 'info' });
      await flushPromises();
      expect(statusEl().text()).toBe('实时');
      expect(dotEl().classes()).toContain('bg-emerald-500');

      // Unexpected disconnect keeps label "实时" and immediately turns dot amber + reconnecting tooltip
      es1.triggerError();
      await nextTick();
      expect(statusEl().text()).toBe('实时');
      expect(dotEl().classes()).toContain('bg-amber-500');
      expect(wrapper.get('[data-testid="system-logs-live-toggle"]').attributes('title')).toContain('自动重连');

      // Manual pause -> "已暂停" + gray dot; manual resume -> "实时" + green dot during grace window
      await wrapper.get('[data-testid="system-logs-live-toggle"]').trigger('click');
      await nextTick();
      expect(statusEl().text()).toBe('已暂停');
      expect(dotEl().classes()).toContain('bg-fg-subtle');

      await wrapper.get('[data-testid="system-logs-live-toggle"]').trigger('click');
      await nextTick();
      expect(MockWebSocket.instances).toHaveLength(2);
      expect(statusEl().text()).toBe('实时');
      expect(dotEl().classes()).toContain('bg-emerald-500');

      MockWebSocket.instances[1].emit('ready', { level: 'info' });
      await flushPromises();
      expect(dotEl().classes()).toContain('bg-emerald-500');

      // Manual refresh spins icon only while in-flight
      let resolveManualRefresh;
      fetchSystemLogsMock.mockImplementationOnce(
        () =>
          new Promise((resolve) => {
            resolveManualRefresh = resolve;
          }),
      );
      await wrapper.get('[data-testid="system-logs-refresh-btn"]').trigger('click');
      await nextTick();
      expect(refreshIcon().classes()).toContain('animate-spin');

      resolveManualRefresh({
        entries: SAMPLE_ENTRIES,
        total: 2,
        hasMore: false,
        level: 'info',
        format: 'text',
        logHttpAll: false,
        bufferSize: 2,
        bufferCap: 2000,
        files: [{ name: 'master.log', size: 120, modTime: '2026-12-04T08:00:01Z', current: true }],
      });
      await flushPromises();
      expect(refreshIcon().classes()).not.toContain('animate-spin');

      wrapper.unmount();
    } finally {
      vi.useRealTimers();
    }
  });

  it('detects Exclave and prioritizes v2rayNG over v2rayN in getClientInfo', () => {
    expect(getClientInfo('Exclave/0.17.80').name).toBe('Exclave');
    expect(getClientInfo('v2rayNG/2.4.5').name).toBe('v2rayNG');
    expect(getClientInfo('v2rayN/7.23').name).toBe('v2rayN');
  });

  it('toggles chronological sort order and prioritizes op/err chips over ua with localized module labels', async () => {
    fetchSystemLogsMock.mockResolvedValueOnce({
      entries: [
        {
          seq: 11,
          time: '2026-12-14T13:06:03Z',
          level: 'ERROR',
          module: 'cert',
          message: 'cert dns issue failed',
          reqId: 'e16ade5eac85',
          attrs: {
            ua: 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36',
            err: 'ACME HTTP 400 (malformed): Domain name "no.cusa.ijg.cc" is redundant with a wildcard domain',
            op: 'cert.issue_dns',
            domains: 'no.cusa.ijg.cc,*.cusa.ijg.cc',
          },
        },
        {
          seq: 10,
          time: '2026-12-14T13:06:02Z',
          level: 'INFO',
          module: 'cert',
          message: 'issuing cert via acme dns-01',
          reqId: 'e16ade5eac85',
          attrs: { op: 'cert.issue_dns' },
        },
      ],
      total: 2,
      hasMore: false,
      level: 'info',
      format: 'text',
      logHttpAll: false,
      bufferSize: 2,
      bufferCap: 2000,
      files: [{ name: 'master.log', size: 120, modTime: '2026-12-14T13:06:03Z', current: true }],
    });

    const { wrapper } = await mountLogsView();
    const rowsDesc = wrapper.findAll('[data-testid="system-log-row"]');
    expect(rowsDesc).toHaveLength(2);
    expect(rowsDesc[0].text()).toContain('cert dns issue failed');
    expect(rowsDesc[0].get('[data-testid="system-log-module"]').text()).toBe('证书与 TLS');

    // op and err appear before ua, and err retains full diagnostic text (>72 chars)
    const rowText = rowsDesc[0].text();
    expect(rowText.indexOf('op=')).toBeLessThan(rowText.indexOf('err='));
    expect(rowText.indexOf('err=')).toBeLessThan(rowText.indexOf('ua='));
    expect(rowText).toContain('redundant with a wildcard domain');

    // Toggle to chronological ascending order
    const sortBtn = wrapper.get('[data-testid="system-logs-sort-toggle"]');
    expect(sortBtn.text()).toContain('最新在前');
    await sortBtn.trigger('click');
    await nextTick();
    expect(sortBtn.text()).toContain('时间正序');
    const rowsAsc = wrapper.findAll('[data-testid="system-log-row"]');
    expect(rowsAsc[0].text()).toContain('issuing cert via acme dns-01');
    expect(rowsAsc[1].text()).toContain('cert dns issue failed');

    // Expand row to verify structured attributes grid & copy chain button
    await rowsAsc[1].trigger('click');
    await nextTick();
    expect(wrapper.find('[data-testid="copy-reqid-chain-btn"]').exists()).toBe(true);

    wrapper.unmount();
  });

  it('slices SystemLogsPanel rows to 150 initially, coalesces WS bursts in RAF, and cancels RAF on unmount', async () => {
    const initialEntries = Array.from({ length: 220 }, (_, idx) => {
      const seq = 220 - idx;
      return {
        seq,
        time: '2026-12-13T10:00:00Z',
        level: 'INFO',
        module: 'api',
        message: `msg-${seq}`,
        attrs: {},
      };
    });

    fetchSystemLogsMock.mockResolvedValue({
      entries: initialEntries,
      total: 220,
      hasMore: false,
      level: 'info',
      format: 'text',
      logHttpAll: false,
      bufferSize: 220,
      bufferCap: 2000,
      files: [{ name: 'master.log', size: 100, modTime: '2026-12-13T10:00:00Z', current: true }],
    });

    const rafQueue = [];
    let nextRafId = 1;
    const rafMock = vi.fn((cb) => {
      const id = nextRafId++;
      rafQueue.push({ id, cb });
      return id;
    });
    const cancelRafMock = vi.fn((id) => {
      const idx = rafQueue.findIndex((item) => item.id === id);
      if (idx !== -1) rafQueue.splice(idx, 1);
    });

    vi.stubGlobal('WebSocket', MockWebSocket);
    vi.stubGlobal('requestAnimationFrame', rafMock);
    vi.stubGlobal('cancelAnimationFrame', cancelRafMock);

    const { wrapper } = mountWithPlugins(SystemLogsPanel, {
      stubs: { ...PASSIVE_SELECT_STUBS, Switch: SwitchStub },
    });
    await flushPromises();

    expect(wrapper.findAll('[data-testid="system-log-row"]').length).toBe(150);
    const showMoreBtn = wrapper.find('[data-testid="system-logs-show-more"]');
    expect(showMoreBtn.exists()).toBe(true);

    await showMoreBtn.trigger('click');
    await flushPromises();
    expect(wrapper.findAll('[data-testid="system-log-row"]').length).toBe(220);
    expect(wrapper.find('[data-testid="system-logs-show-more"]').exists()).toBe(false);

    expect(MockWebSocket.instances.length).toBe(1);
    const es = MockWebSocket.instances[0];
    es.emit('ready', { level: 'info' });
    for (const seq of [221, 222, 222, 223]) {
      es.emit('log', {
        seq,
        time: '2026-12-13T10:01:00Z',
        level: 'INFO',
        module: 'api',
        message: `msg-${seq}`,
        attrs: {},
      });
    }
    await flushPromises();

    expect(rafMock).toHaveBeenCalledTimes(1);
    expect(wrapper.findAll('[data-testid="system-log-row"]').length).toBe(221);

    rafQueue.shift().cb();
    await flushPromises();
    const rowsAfterFlush = wrapper.findAll('[data-testid="system-log-row"]');
    expect(rowsAfterFlush.length).toBe(223);
    expect(rowsAfterFlush[0].text()).toContain('msg-223');
    expect(rowsAfterFlush[1].text()).toContain('msg-222');
    expect(rowsAfterFlush[2].text()).toContain('msg-221');

    es.emit('log', {
      seq: 224,
      time: '2026-12-13T10:02:00Z',
      level: 'INFO',
      module: 'api',
      message: 'msg-224',
      attrs: {},
    });
    const pendingId = rafQueue[0].id;
    wrapper.unmount();
    expect(cancelRafMock).toHaveBeenCalledWith(pendingId);
    expect(es.closed).toBe(true);
    vi.unstubAllGlobals();
  });

  it('AuditLogsPanel exposes profile_shares, profile_members, and members filter categories', async () => {
    fetchAuditLogsMock.mockResolvedValue({
      success: true,
      total: 3,
      entries: [
        {
          id: '1',
          category: 'profile_shares',
          action: 'share.create',
          actor: 'admin',
          status: 'success',
          timestamp: 1700000001000,
        },
        {
          id: '2',
          category: 'profile_members',
          action: 'profile_member.add',
          actor: 'admin',
          status: 'success',
          timestamp: 1700000002000,
        },
        {
          id: '3',
          category: 'members',
          action: 'member.kick',
          actor: 'admin',
          status: 'success',
          timestamp: 1700000003000,
        },
      ],
    });

    const { wrapper } = mountWithPlugins(AuditLogsPanel, {
      pinia: false,
      stubs: PASSIVE_SELECT_STUBS,
    });
    await flushPromises();

    const categoryValues = wrapper.findAll('[data-value]').map((el) => el.attributes('data-value'));
    expect(categoryValues).toEqual(expect.arrayContaining(['profile_shares', 'profile_members', 'members']));

    await wrapper.findComponent(PASSIVE_SELECT_STUBS.Select).vm.$emit('update:modelValue', 'profile_members');
    await nextTick();

    const rows = wrapper.findAll('[data-testid="audit-log-row"]');
    expect(rows).toHaveLength(1);
    expect(rows[0].text()).toContain('profile_member.add');
    wrapper.unmount();
  });
});

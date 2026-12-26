import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { nextTick } from 'vue';
import { createI18n } from '@/i18n/index.js';
import HostTelemetryBar from '@/components/agents/HostTelemetryBar.vue';

const { requestMock, confirmActionMock } = vi.hoisted(() => ({
  requestMock: vi.fn(),
  confirmActionMock: vi.fn(),
}));

vi.mock('@/lib/http.js', () => ({
  request: (...args) => requestMock(...args),
}));

vi.mock('@/composables/useConfirm.js', () => ({
  confirmAction: (...args) => confirmActionMock(...args),
}));

function createDeferred() {
  let resolve;
  let reject;
  const promise = new Promise((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

const SparkChartStub = {
  props: ['series', 'timestamps', 'avgValue'],
  template:
    '<div class="spark-chart-stub" :data-count="timestamps.length" :data-cpu="series[0]?.values?.join(\',\')" />',
};

function makeWorker(overrides = {}) {
  return {
    id: 'w-1',
    name: 'Node-1',
    region: 'HK',
    publicHost: '1.1.1.1',
    os: 'linux',
    arch: 'amd64',
    online: true,
    appliedHash: 'a3f9c21deadbeef',
    configHash: 'a3f9c21deadbeef',
    cores: {
      xray: { installed: true, running: true },
      'sing-box': { installed: false, running: false },
    },
    lastSeen: '2026-12-08T10:00:00.000Z',
    metrics: {
      cpuPercent: 18.5,
      memUsedBytes: 512 * 1024 * 1024,
      memTotalBytes: 2048 * 1024 * 1024,
      swapUsedBytes: 0,
      swapTotalBytes: 0,
      diskUsedBytes: 10 * 1024 * 1024 * 1024,
      diskTotalBytes: 40 * 1024 * 1024 * 1024,
      rxBytesPerSec: 1200,
      txBytesPerSec: 2400,
      tcpConnections: 12,
      udpConnections: 4,
      uptimeSec: 3600,
    },
    ...overrides,
  };
}

function makeSample(ts, cpu = 10) {
  return { ts, cpu, mem: 25, swap: 0, disk: 25, rx: 1000, tx: 2000, tcp: 10, udp: 2 };
}

function mountTelemetryBar(worker = makeWorker()) {
  return mount(HostTelemetryBar, {
    props: {
      worker,
      commandBusy: false,
      hideIp: false,
    },
    global: {
      plugins: [createI18n({ initialLocale: 'zh-CN' })],
      stubs: {
        MoreActionsMenu: true,
        MetricsSparkChart: SparkChartStub,
      },
    },
  });
}

describe('HostTelemetryBar metrics-history watcher & abort behavior', () => {
  let wrapper = null;

  beforeEach(() => {
    requestMock.mockReset();
  });

  afterEach(() => {
    if (wrapper) {
      wrapper.unmount();
      wrapper = null;
    }
    vi.clearAllMocks();
  });

  it('does not refetch or abort metrics-history when worker object reference changes with same id and lastSeen', async () => {
    const deferred = createDeferred();
    requestMock.mockReturnValueOnce(deferred.promise);

    const w1 = makeWorker();
    wrapper = mountTelemetryBar(w1);
    await nextTick();

    expect(requestMock).toHaveBeenCalledTimes(1);
    expect(requestMock.mock.calls[0][0]).toBe('/api/agent/workers/w-1/metrics-history?window=2m');
    const firstSignal = requestMock.mock.calls[0][1]?.signal;
    expect(firstSignal).toBeDefined();
    expect(firstSignal.aborted).toBe(false);

    // Simulate WebSocket push from another worker replacing workers.value with cloned worker objects
    await wrapper.setProps({ worker: makeWorker() });
    await nextTick();

    expect(requestMock).toHaveBeenCalledTimes(1);
    expect(firstSignal.aborted).toBe(false);

    const baseTs = Date.parse('2026-12-08T10:00:00.000Z');
    deferred.resolve({
      success: true,
      samples: [makeSample(baseTs - 2000, 12), makeSample(baseTs, 18.5)],
    });
    await flushPromises();

    expect(wrapper.find('.spark-chart-stub').attributes('data-count')).toBe('2');

    // Another WebSocket clone with identical id & lastSeen still triggers zero HTTP requests
    await wrapper.setProps({ worker: makeWorker() });
    await nextTick();
    expect(requestMock).toHaveBeenCalledTimes(1);
  });

  it('appends live WebSocket samples incrementally without re-fetching metrics-history', async () => {
    const baseTs = Date.parse('2026-12-08T10:00:00.000Z');
    requestMock.mockResolvedValueOnce({
      success: true,
      samples: [makeSample(baseTs, 18.5)],
    });

    wrapper = mountTelemetryBar(makeWorker());
    await flushPromises();

    expect(requestMock).toHaveBeenCalledTimes(1);
    expect(wrapper.find('.spark-chart-stub').attributes('data-count')).toBe('1');
    expect(wrapper.find('.spark-chart-stub').attributes('data-cpu')).toBe('18.5');

    await wrapper.setProps({
      worker: makeWorker({
        lastSeen: '2026-12-08T10:00:02.000Z',
        metrics: { ...makeWorker().metrics, cpuPercent: 34.2 },
      }),
    });
    await nextTick();

    expect(requestMock).toHaveBeenCalledTimes(1);
    expect(wrapper.find('.spark-chart-stub').attributes('data-count')).toBe('2');
    expect(wrapper.find('.spark-chart-stub').attributes('data-cpu')).toBe('18.5,34.2');
  });

  it('aborts in-flight request when switching time window and fetches the new window once', async () => {
    const firstDeferred = createDeferred();
    const secondDeferred = createDeferred();
    requestMock.mockReturnValueOnce(firstDeferred.promise).mockReturnValueOnce(secondDeferred.promise);

    wrapper = mountTelemetryBar(makeWorker());
    await nextTick();

    const signal1 = requestMock.mock.calls[0][1]?.signal;
    expect(signal1.aborted).toBe(false);

    const btn15m = wrapper.findAll('button').find((b) => b.text().trim() === '15m');
    expect(btn15m).toBeDefined();
    await btn15m.trigger('click');

    expect(signal1.aborted).toBe(true);
    expect(requestMock).toHaveBeenCalledTimes(2);
    expect(requestMock.mock.calls[1][0]).toBe('/api/agent/workers/w-1/metrics-history?window=15m');

    secondDeferred.resolve({
      success: true,
      samples: [makeSample(Date.parse('2026-12-08T10:00:00.000Z'), 22)],
    });
    await flushPromises();
    expect(wrapper.find('.spark-chart-stub').attributes('data-cpu')).toBe('22');
  });

  it('clears stale chart samples, aborts in-flight request, and fetches when switching worker id', async () => {
    const baseTs = Date.parse('2026-12-08T10:00:00.000Z');
    const secondDeferred = createDeferred();
    requestMock
      .mockResolvedValueOnce({
        success: true,
        samples: [makeSample(baseTs - 3000, 11), makeSample(baseTs, 18.5)],
      })
      .mockReturnValueOnce(secondDeferred.promise);

    wrapper = mountTelemetryBar(makeWorker({ id: 'w-1', name: 'Node-1' }));
    await flushPromises();

    expect(wrapper.find('.spark-chart-stub').attributes('data-count')).toBe('2');

    await wrapper.setProps({
      worker: makeWorker({
        id: 'w-2',
        name: 'Node-2',
        metrics: { ...makeWorker().metrics, cpuPercent: 55.1 },
      }),
    });
    await nextTick();

    // Previous worker's 2-point history is cleared while w-2 loads (falls back to single live point)
    expect(wrapper.find('.spark-chart-stub').attributes('data-count')).toBe('1');
    expect(wrapper.find('.spark-chart-stub').attributes('data-cpu')).toBe('55.1');
    expect(requestMock).toHaveBeenCalledTimes(2);
    expect(requestMock.mock.calls[1][0]).toBe('/api/agent/workers/w-2/metrics-history?window=2m');

    const signal2 = requestMock.mock.calls[1][1]?.signal;
    expect(signal2.aborted).toBe(false);

    // Switching to w-3 while w-2 is in flight aborts w-2
    requestMock.mockReturnValueOnce(createDeferred().promise);
    await wrapper.setProps({
      worker: makeWorker({ id: 'w-3', name: 'Node-3' }),
    });
    await nextTick();
    expect(signal2.aborted).toBe(true);
    expect(requestMock.mock.calls[2][0]).toBe('/api/agent/workers/w-3/metrics-history?window=2m');
  });

  it('aborts in-flight metrics-history request when unmounted', async () => {
    requestMock.mockReturnValueOnce(createDeferred().promise);

    wrapper = mountTelemetryBar(makeWorker());
    await nextTick();

    const signal = requestMock.mock.calls[0][1]?.signal;
    expect(signal.aborted).toBe(false);

    wrapper.unmount();
    wrapper = null;
    expect(signal.aborted).toBe(true);
  });

  it('preserves 2 decimal places in live CPU samples, avg/peak labels, and worker agentCpuPercent', async () => {
    const baseTs = Date.parse('2026-12-08T10:00:00.000Z');
    requestMock.mockResolvedValueOnce({
      success: true,
      samples: [makeSample(baseTs, 18.51)],
    });

    wrapper = mountTelemetryBar(
      makeWorker({
        metrics: {
          ...makeWorker().metrics,
          cpuPercent: 18.51,
          agentCpuPercent: 1.26,
        },
      }),
    );
    await flushPromises();

    await wrapper.setProps({
      worker: makeWorker({
        lastSeen: '2026-12-08T10:00:02.000Z',
        metrics: {
          ...makeWorker().metrics,
          cpuPercent: 34.26,
          agentCpuPercent: 1.26,
        },
      }),
    });
    await nextTick();

    expect(wrapper.find('.spark-chart-stub').attributes('data-cpu')).toBe('18.51,34.26');
    const text = wrapper.text();
    expect(text).toContain('34.26');
    expect(text).toContain('26.39%');
    expect(text).toContain('1.26%');
  });

  it('triggers manual DDNS sync and disables IPv6 DDNS via PUT /ddns', async () => {
    confirmActionMock.mockResolvedValue(true);
    requestMock.mockImplementation(async (url) => {
      if (url.includes('/metrics-history')) return { success: true, samples: [] };
      if (url.includes('/ddns/sync'))
        return { success: true, ddns: { enabled: true, recordName: 'home.example.com', lastSyncedIp: '203.0.113.77' } };
      return { success: true, ddns: { enabled: false } };
    });

    wrapper = mountTelemetryBar(
      makeWorker({
        ddns: {
          enabled: true,
          providerId: 'dp-1',
          zoneId: 'example.com',
          recordName: 'v6.example.com',
          ttl: 600,
          lastSyncedIpv6: '2001:db8::1',
        },
      }),
    );
    await flushPromises();

    const badge = wrapper.get('[data-testid="worker-ddns-badge"]');
    expect(badge.text()).toContain('2001:db8::1');

    await wrapper.get('[data-testid="worker-ddns-sync-btn"]').trigger('click');
    await flushPromises();
    expect(requestMock).toHaveBeenCalledWith(
      '/api/agent/workers/w-1/ddns/sync',
      expect.objectContaining({ method: 'POST' }),
    );
    expect(wrapper.emitted('ddns-synced')).toHaveLength(1);

    await wrapper.get('[data-testid="worker-ddns-disable-btn"]').trigger('click');
    await flushPromises();
    expect(confirmActionMock).toHaveBeenCalledTimes(1);
    expect(requestMock).toHaveBeenCalledWith('/api/agent/workers/w-1/ddns', {
      method: 'PUT',
      body: JSON.stringify({
        enabled: false,
        providerId: 'dp-1',
        zoneId: 'example.com',
        recordName: 'v6.example.com',
        ttl: 600,
        lastSyncedIpv6: '2001:db8::1',
      }),
    });
    expect(wrapper.emitted('ddns-synced')).toHaveLength(2);
  });

  it('renders explicit configSync failed, retrying, syncing, and synced states with 7-char config hash fingerprint and emits retry-sync on click', async () => {
    requestMock.mockResolvedValue({ samples: [] });

    wrapper = mountTelemetryBar(
      makeWorker({
        appliedHash: '',
        configHash: 'a3f9c21deadbeef',
        configSync: {
          state: 'failed',
          targetHash: 'a3f9c21deadbeef',
          error: 'invalid inbound port',
          attempt: 1,
        },
      }),
    );
    await flushPromises();

    const failedBadge = wrapper.get('[data-testid="worker-sync-badge"]');
    expect(failedBadge.text()).toContain('配置同步失败');
    expect(wrapper.get('[data-testid="worker-config-fingerprint"]').text()).toContain('配置 a3f9c21');
    const failedCallout = wrapper.get('[data-testid="worker-sync-callout"]');
    expect(failedCallout.text()).toContain('invalid inbound port');

    await wrapper.get('[data-testid="worker-retry-sync-btn"]').trigger('click');
    expect(wrapper.emitted('retry-sync')).toHaveLength(1);

    await wrapper.setProps({
      worker: makeWorker({
        appliedHash: '',
        configHash: 'b4e8d10deadbeef',
        configSync: {
          state: 'retrying',
          targetHash: 'b4e8d10deadbeef',
          error: 'xray config validation timed out after 30s',
          attempt: 2,
        },
      }),
    });
    await flushPromises();

    const retryBadge = wrapper.get('[data-testid="worker-sync-badge"]');
    expect(retryBadge.text()).toContain('同步重试中');
    expect(wrapper.get('[data-testid="worker-config-fingerprint"]').text()).toContain('配置 b4e8d10');
    const retryCallout = wrapper.get('[data-testid="worker-sync-callout"]');
    expect(retryCallout.text()).toContain('第 2 次');
    expect(retryCallout.text()).toContain('xray config validation timed out after 30s');

    await wrapper.setProps({
      worker: makeWorker({
        appliedHash: '1111111aaaa',
        configHash: 'c5f7e20deadbeef',
        configSync: {
          state: 'syncing',
          targetHash: 'c5f7e20deadbeef',
        },
      }),
    });
    await flushPromises();

    expect(wrapper.get('[data-testid="worker-sync-badge"]').text()).toContain('配置同步中');
    expect(wrapper.get('[data-testid="worker-config-fingerprint"]').text()).toContain('配置 1111111');
    expect(wrapper.find('[data-testid="worker-sync-callout"]').exists()).toBe(false);

    await wrapper.setProps({
      worker: makeWorker({
        appliedHash: 'a3f9c21deadbeef',
        configHash: 'a3f9c21deadbeef',
        configSync: {
          state: 'synced',
          targetHash: 'a3f9c21deadbeef',
        },
      }),
    });
    await flushPromises();

    expect(wrapper.find('[data-testid="worker-sync-badge"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="worker-sync-callout"]').exists()).toBe(false);
    expect(wrapper.get('[data-testid="worker-config-fingerprint"]').text()).toContain('配置 a3f9c21');

    // Pure Master configSync state source of truth: no fallback badge when configSync is omitted.
    await wrapper.setProps({
      worker: makeWorker({
        appliedHash: '1111111deadbeef',
        configHash: '2222222deadbeef',
        configSync: undefined,
      }),
    });
    await flushPromises();
    expect(wrapper.find('[data-testid="worker-sync-badge"]').exists()).toBe(false);
  });

  it('switches between live speed and 24h traffic distribution from metrics-history', async () => {
    const baseTs = Date.parse('2026-12-25T10:00:00.000Z');
    requestMock.mockResolvedValueOnce({
      success: true,
      samples: [makeSample(baseTs, 18.5)],
      trafficHistory: [
        { hour: '2026-12-25 09:00', up: 1024, down: 4096 },
        { hour: '2026-12-25 10:00', up: 2048, down: 8192 },
      ],
    });

    wrapper = mountTelemetryBar(makeWorker());
    await flushPromises();

    const modeSwitch = wrapper.get('[data-testid="telemetry-net-mode-switch"]');
    const trafficTabBtn = modeSwitch.findAll('button').find((b) => b.text().trim() === '24h 流量');
    expect(trafficTabBtn).toBeDefined();
    await trafficTabBtn.trigger('click');

    expect(wrapper.find('[data-testid="telemetry-traffic-chart"]').exists()).toBe(true);
    expect(wrapper.text()).toContain('近 24 小时节点流量分布');
    expect(wrapper.text()).toContain('15.00 KB');

    // Switching to another worker with empty trafficHistory shows empty placeholder
    requestMock.mockResolvedValueOnce({
      success: true,
      samples: [makeSample(baseTs, 10)],
      trafficHistory: [],
    });
    await wrapper.setProps({ worker: makeWorker({ id: 'w-2', name: 'Node-2' }) });
    await flushPromises();

    expect(wrapper.find('[data-testid="telemetry-traffic-empty"]').exists()).toBe(true);
  });
});

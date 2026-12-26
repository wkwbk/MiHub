import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { nextTick } from 'vue';
import { createI18n } from '@/i18n/index.js';
import HostNetDiagCard from '@/components/agents/HostNetDiagCard.vue';
import MetricsSparkChart from '@/components/agents/MetricsSparkChart.vue';
import { TeleportStub } from '../helpers/stubs.js';

const { requestMock } = vi.hoisted(() => ({
  requestMock: vi.fn(),
}));

vi.mock('@/lib/http.js', () => ({
  request: (...args) => requestMock(...args),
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

function makeWorker(overrides = {}) {
  return {
    id: 'wa',
    name: 'Worker-A',
    online: true,
    configHash: 'a3f9c21deadbeef',
    appliedHash: 'a3f9c21deadbeef',
    publicHost: '1.1.1.1',
    os: 'linux',
    arch: 'amd64',
    ...overrides,
  };
}

function mountCard(props, locale = 'zh-CN') {
  return mount(HostNetDiagCard, {
    props,
    global: {
      plugins: [createI18n({ initialLocale: locale })],
      stubs: { Teleport: TeleportStub },
    },
  });
}

describe('HostNetDiagCard inline chart, window switching, WS append & target config', () => {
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

  it('clears stale worker data, aborts previous request on switch, and shows loading', async () => {
    const deferredB = createDeferred();
    requestMock.mockImplementation((url) => {
      if (url === '/api/agent/workers/wa/netdiag?hours=1') {
        return Promise.resolve({
          success: true,
          latest: {
            testedAt: '2026-12-25T10:00:00Z',
            results: [
              { carrier: 'CT', name: 'A-Node', target: '1.1.1.1:80', avgMs: 22, lossPct: 0, route: '电信 163' },
            ],
          },
          history: [
            { testedAt: '2026-12-25T09:59:00Z', latencies: { CT: 20 } },
            { testedAt: '2026-12-25T10:00:00Z', latencies: { CT: 22 } },
          ],
          targets: [{ carrier: 'CT', name: 'A-Node', addr: '1.1.1.1:80' }],
        });
      }
      if (url === '/api/agent/workers/wb/netdiag?hours=1') return deferredB.promise;
      return Promise.resolve({ success: true });
    });

    wrapper = mountCard({ worker: makeWorker() });
    await flushPromises();
    expect(wrapper.text()).toContain('A-Node');
    expect(wrapper.text()).toContain('电信 163');
    expect(wrapper.find('[data-testid="netdiag-latency-axis"]').exists()).toBe(true);

    await wrapper.setProps({ worker: makeWorker({ id: 'wb', name: 'Worker-B' }) });
    await nextTick();
    expect(wrapper.find('[data-testid="netdiag-routes-loading"]').exists()).toBe(true);
    expect(wrapper.text()).not.toContain('A-Node');
  });

  it('switches 1h / 6h / 12h / 24h windows and aborts in-flight fetch', async () => {
    const first = createDeferred();
    const second = createDeferred();
    requestMock.mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise);

    wrapper = mountCard({ worker: makeWorker() });
    await nextTick();

    const sig1 = requestMock.mock.calls[0][1]?.signal;
    expect(requestMock.mock.calls[0][0]).toBe('/api/agent/workers/wa/netdiag?hours=1');
    expect(sig1.aborted).toBe(false);

    const btn24h = wrapper.findAll('button').find((b) => b.text().trim() === '24h');
    expect(btn24h).toBeDefined();
    await btn24h.trigger('click');

    expect(sig1.aborted).toBe(true);
    expect(requestMock.mock.calls[1][0]).toBe('/api/agent/workers/wa/netdiag?hours=24');

    second.resolve({
      success: true,
      latest: null,
      history: [{ testedAt: '2026-12-25T10:00:00Z', latencies: { CT: 33 } }],
    });
    await flushPromises();
    expect(wrapper.text()).toContain('近 24h');
  });

  it('appends live WS netDiag updates without extra HTTP fetches and handles failed command push', async () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date('2026-12-25T10:05:00Z'));
    try {
      const initialTestedAt = '2026-12-25T10:00:00Z';
      const updatedTestedAt = '2026-12-25T10:05:00Z';
      const currentLatest = {
        testedAt: initialTestedAt,
        routeTestedAt: initialTestedAt,
        results: [{ carrier: 'CT', name: 'Old-Node', target: '1.1.1.1:80', avgMs: 30, lossPct: 0, route: '电信 163' }],
      };

      requestMock.mockImplementation((url) => {
        if (url.startsWith('/api/agent/workers/wa/netdiag')) {
          return Promise.resolve({
            success: true,
            latest: currentLatest,
            history: [{ testedAt: initialTestedAt, latencies: { CT: 30 } }],
          });
        }
        if (url === '/api/agent/workers/wa/command') {
          return Promise.resolve({
            success: true,
            command: { id: 'cmd-nd-1', action: 'run_netdiag' },
          });
        }
        return Promise.resolve({ success: true });
      });

      const workerBase = makeWorker({ netDiag: currentLatest });
      wrapper = mountCard({ worker: workerBase });
      await flushPromises();
      expect(wrapper.text()).toContain('Old-Node');

      requestMock.mockClear();
      await wrapper.get('[data-testid="netdiag-trigger-btn"]').trigger('click');
      await flushPromises();
      await vi.advanceTimersByTimeAsync(7000);
      await flushPromises();
      expect(requestMock.mock.calls.map(([u]) => u)).toEqual(['/api/agent/workers/wa/command']);

      const pushedLatest = {
        testedAt: updatedTestedAt,
        mode: 'latency',
        routeTestedAt: initialTestedAt,
        results: [
          { carrier: 'CT', name: 'Live-WS-Node', target: '2.2.2.2:80', avgMs: 12, lossPct: 0, route: '电信 CN2 GIA' },
        ],
      };
      await wrapper.setProps({
        worker: {
          ...workerBase,
          netDiag: pushedLatest,
        },
      });
      await flushPromises();

      // Updates directly from WS payload with zero extra HTTP fetches
      expect(wrapper.text()).toContain('Live-WS-Node');
      expect(wrapper.text()).toContain('2 个采样');
      expect(requestMock.mock.calls.map(([u]) => u)).toEqual(['/api/agent/workers/wa/command']);

      // Failed run_netdiag command emits error flash
      requestMock.mockResolvedValueOnce({
        success: true,
        command: { id: 'cmd-nd-2', action: 'run_netdiag' },
      });
      await wrapper.get('[data-testid="netdiag-trigger-btn"]').trigger('click');
      await flushPromises();
      await wrapper.setProps({
        worker: {
          ...workerBase,
          netDiag: pushedLatest,
          lastCommandResult: {
            id: 'cmd-nd-2',
            action: 'run_netdiag',
            ok: false,
            message: 'probe failed',
            finishedAt: '2026-12-25T10:06:00Z',
          },
        },
      });
      await flushPromises();
      expect(wrapper.emitted('flash')).toEqual(expect.arrayContaining([['probe failed', true]]));
    } finally {
      vi.useRealTimers();
    }
  });

  it('edits, saves, and resets custom probe targets inline', async () => {
    requestMock.mockImplementation((url, opts) => {
      if (url.startsWith('/api/agent/workers/wa/netdiag')) {
        return Promise.resolve({
          success: true,
          latest: null,
          history: [],
          targets: [{ carrier: 'CT', name: '广东电信', addr: 'gd-ct-v4.ip.zstaticcdn.com:80' }],
          defaultTargets: [{ carrier: 'CT', name: '广东电信', addr: 'gd-ct-v4.ip.zstaticcdn.com:80' }],
        });
      }
      if (url === '/api/agent/netdiag/config' && opts?.method === 'PUT') {
        const parsed = JSON.parse(opts.body);
        return Promise.resolve({
          success: true,
          targets: parsed.targets,
          defaultTargets: [{ carrier: 'CT', name: '广东电信', addr: 'gd-ct-v4.ip.zstaticcdn.com:80' }],
        });
      }
      return Promise.resolve({ success: true });
    });

    wrapper = mountCard({ worker: makeWorker() });
    await flushPromises();

    await wrapper.get('[data-testid="netdiag-config-toggle"]').trigger('click');
    await wrapper.get('[data-testid="netdiag-add-target-btn"]').trigger('click');

    const inputs = wrapper.findAll('[data-testid="netdiag-config-drawer"] input');
    expect(inputs.length).toBe(6);
    await inputs[3].setValue('cu');
    await inputs[4].setValue('上海联通');
    await inputs[5].setValue('sh-cu-v4.ip.zstaticcdn.com:80');

    await wrapper.get('[data-testid="netdiag-save-targets-btn"]').trigger('click');
    await flushPromises();

    const putCall = requestMock.mock.calls.find(([u, o]) => u === '/api/agent/netdiag/config' && o?.method === 'PUT');
    expect(putCall).toBeDefined();
    expect(JSON.parse(putCall[1].body)).toEqual({
      targets: [
        { carrier: 'CT', name: '广东电信', addr: 'gd-ct-v4.ip.zstaticcdn.com:80' },
        { carrier: 'CU', name: '上海联通', addr: 'sh-cu-v4.ip.zstaticcdn.com:80' },
      ],
    });

    await wrapper.get('[data-testid="netdiag-config-toggle"]').trigger('click');
    await wrapper.get('[data-testid="netdiag-reset-targets-btn"]').trigger('click');
    await flushPromises();

    const resetCall = requestMock.mock.calls.filter(
      ([u, o]) => u === '/api/agent/netdiag/config' && o?.method === 'PUT',
    )[1];
    expect(JSON.parse(resetCall[1].body)).toEqual({ targets: [] });
  });

  it('renders empty chart placeholder and localized traceroute hops (zh-CN and en-US)', async () => {
    const mockResp = {
      success: true,
      latest: {
        testedAt: '2026-12-25T10:00:00Z',
        results: [
          {
            carrier: 'CT',
            name: 'Guangdong CT',
            target: 'gd-ct-v4.ip.zstaticcdn.com:80',
            avgMs: 42,
            lossPct: 0,
            route: '电信 CN2 GT',
            hops: ['103.197.191.252', '59.43.130.1', '202.97.87.165'],
          },
        ],
      },
      history: [],
    };
    requestMock.mockResolvedValueOnce(mockResp).mockResolvedValueOnce(mockResp);

    wrapper = mountCard({ worker: makeWorker() }, 'zh-CN');
    await flushPromises();

    expect(wrapper.find('[data-testid="netdiag-chart-empty"]').exists()).toBe(true);

    const carrierBtn = wrapper.findAll('button').find((b) => b.text().includes('Guangdong CT'));
    expect(carrierBtn).toBeDefined();
    await carrierBtn.trigger('click');

    const hopsZh = wrapper.get('[data-testid="netdiag-hops-panel"]');
    expect(hopsZh.text()).toContain('Traceroute');
    expect(hopsZh.text()).toContain('#1');
    expect(hopsZh.text()).toContain('59.43.130.1');
    expect(hopsZh.text()).toContain('CN2');
    expect(hopsZh.text()).toContain('电信 163');
    wrapper.unmount();

    wrapper = mountCard({ worker: makeWorker() }, 'en-US');
    await flushPromises();
    const carrierBtnEn = wrapper.findAll('button').find((b) => b.text().includes('Guangdong CT'));
    await carrierBtnEn.trigger('click');
    const hopsEn = wrapper.get('[data-testid="netdiag-hops-panel"]');
    expect(hopsEn.text()).toContain('CT 163');
    expect(hopsEn.text()).not.toContain('电信 163');
  });

  it('MetricsSparkChart renders broken segments safely across null gaps', () => {
    const chartWrapper = mount(MetricsSparkChart, {
      props: {
        timestamps: [1000, 2000, 3000, 4000, 5000],
        series: [
          {
            id: 'CT',
            label: 'CT',
            color: '#10b981',
            fill: false,
            values: [20, 25, null, 30, 35],
          },
        ],
      },
    });
    const path = chartWrapper.find('path');
    expect(path.exists()).toBe(true);
    const d = path.attributes('d') || '';
    expect((d.match(/M /g) || []).length).toBe(2);
    chartWrapper.unmount();
  });

  it('MetricsSparkChart positions inline hover tooltip inside tall charts without vertical clipping', async () => {
    const chartWrapper = mount(MetricsSparkChart, {
      props: {
        height: 148,
        timestamps: [Date.UTC(2026, 11, 25, 10, 27), Date.UTC(2026, 11, 25, 10, 28), Date.UTC(2026, 11, 25, 10, 29)],
        formatTime: (ts) => `T-${ts}`,
        formatValue: (val) => `${val} ms`,
        series: [
          { id: 'CT', label: 'CT', color: '#10b981', fill: false, values: [300, 325, 310] },
          { id: 'CU', label: 'CU', color: '#3b82f6', fill: false, values: [540, 558, 560] },
        ],
      },
    });

    const svgEl = chartWrapper.get('svg').element;
    svgEl.getBoundingClientRect = () => ({
      left: 0,
      top: 0,
      right: 300,
      bottom: 148,
      width: 300,
      height: 148,
      x: 0,
      y: 0,
      toJSON: () => ({}),
    });

    const hostDiv = chartWrapper.get('div');
    await hostDiv.trigger('pointermove', { clientX: 150 });

    const tooltip = chartWrapper.get('[data-testid="spark-chart-tooltip"]');
    expect(tooltip.classes()).not.toContain('-translate-y-full');
    expect(tooltip.attributes('style')).toContain('top: 6px');
    expect(tooltip.text()).toContain('CT');
    expect(tooltip.text()).toContain('325 ms');
    expect(tooltip.text()).toContain('CU');
    expect(tooltip.text()).toContain('558 ms');

    await hostDiv.trigger('pointermove', { clientX: 290 });
    expect(tooltip.attributes('style')).toContain('translateX(-100%)');

    chartWrapper.unmount();
  });
});

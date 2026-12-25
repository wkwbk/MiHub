import { computed, onUnmounted, ref, watch } from 'vue';
import { confirmAction } from '@/composables/useConfirm.js';
import { useI18n } from '@/i18n/index.js';
import { fetchAgentWorkerMetricsHistory, syncAgentWorkerDdns, updateAgentWorkerDdns } from '@/lib/agent-api.js';
import { formatBytes } from '@/core/utils/format-utils.js';
import { formatCoreVersion, getDiskPercent } from '../constants.js';
import type { MetricsSample, MetricsTimeWindow, TrafficBucket, WorkerInfo, WorkerMetrics } from '../types.js';

export interface SparkChartSeries {
  id: string;
  label: string;
  color: string;
  values: Array<number | null>;
  fill?: boolean;
  strokeWidth?: number;
}

export const WINDOW_OPTIONS: Array<{ value: MetricsTimeWindow; label: string; ms: number }> = [
  { value: '2m', label: '2m', ms: 2 * 60 * 1000 },
  { value: '15m', label: '15m', ms: 15 * 60 * 1000 },
  { value: '1h', label: '1h', ms: 60 * 60 * 1000 },
];

export interface HostTelemetryBarProps {
  worker: WorkerInfo;
  commandBusy: boolean;
  hideIp: boolean;
}

export interface HostTelemetryBarEmit {
  (event: 'restart', action: 'restart_xray' | 'restart_singbox'): void;
  (event: 'retry-sync'): void;
  (event: 'upgrade'): void;
  (event: 'logs'): void;
  (event: 'preview'): void;
  (event: 'delete'): void;
  (event: 'edit-dial'): void;
  (event: 'reconnect'): void;
  (event: 'quick-bind-dns'): void;
  (event: 'ddns-synced'): void;
  (event: 'flash', message: string, isError?: boolean): void;
}

function calcPct(used: number | undefined, total: number | undefined): number {
  if (!total || total <= 0 || !used || used <= 0) return 0;
  return Math.min(100, Math.round((used / total) * 10000) / 100);
}

function sampleFromMetrics(m: WorkerMetrics, ts: number): MetricsSample {
  return {
    ts,
    cpu: Math.round((m.cpuPercent || 0) * 100) / 100,
    mem: calcPct(m.memUsedBytes, m.memTotalBytes),
    swap: calcPct(m.swapUsedBytes, m.swapTotalBytes),
    disk: calcPct(m.diskUsedBytes, m.diskTotalBytes),
    rx: m.rxBytesPerSec || 0,
    tx: m.txBytesPerSec || 0,
    tcp: m.tcpConnections || 0,
    udp: m.udpConnections || 0,
  };
}

function windowDurationMs(win: MetricsTimeWindow): number {
  return WINDOW_OPTIONS.find((o) => o.value === win)?.ms ?? 2 * 60 * 1000;
}

function avgOf(values: number[]): number {
  if (values.length === 0) return 0;
  let sum = 0;
  for (const v of values) sum += v;
  return sum / values.length;
}

function maxOf(values: number[]): number {
  if (values.length === 0) return 0;
  let peak = 0;
  for (const v of values) {
    if (v > peak) peak = v;
  }
  return peak;
}

function parseTrafficHourTs(hour: string): number {
  if (!hour) return 0;
  const trimmed = hour.trim();
  const iso = trimmed.includes('T') ? trimmed : trimmed.replace(' ', 'T');
  const ms = Date.parse(iso);
  return Number.isNaN(ms) ? 0 : ms;
}

function formatShortHour(isoOrHour: string): string {
  if (!isoOrHour) return '--';
  const m = isoOrHour.match(/T(\d{2})/) || isoOrHour.match(/(\d{2}):/);
  if (m) return `${m[1]}h`;
  return isoOrHour.slice(-5);
}

function pickAxisLabels(labels: string[]): string[] {
  if (labels.length === 0) return [];
  if (labels.length === 1) return [labels[0]];
  if (labels.length === 2) return [labels[0], labels[1]];
  const mid = Math.floor((labels.length - 1) / 2);
  return [labels[0], labels[mid], labels[labels.length - 1]];
}

export function useHostTelemetry(props: HostTelemetryBarProps, emit: HostTelemetryBarEmit) {
  const { t } = useI18n();
  const ddnsSyncing = ref(false);
  const ddnsDisabling = ref(false);

  const ddnsSyncedIpText = computed(() =>
    [props.worker.ddns?.lastSyncedIp, props.worker.ddns?.lastSyncedIpv6].filter(Boolean).join(' / '),
  );

  async function triggerDdnsSync() {
    if (!props.worker?.id || ddnsSyncing.value || ddnsDisabling.value) return;
    ddnsSyncing.value = true;
    try {
      const res = await syncAgentWorkerDdns<{
        success?: boolean;
        ddns?: { recordName?: string; lastSyncedIp?: string; lastSyncedIpv6?: string };
        error?: string;
      }>(props.worker.id);
      if (!res.success) {
        emit('flash', res.error || t('agents.modals.cloudflare.ddnsSyncFailed'), true);
        return;
      }
      const ipText = [res.ddns?.lastSyncedIp, res.ddns?.lastSyncedIpv6].filter(Boolean).join(' / ') || '-';
      emit(
        'flash',
        t('agents.modals.cloudflare.ddnsSyncSuccess', {
          record: res.ddns?.recordName || props.worker.ddns?.recordName || '',
          ip: ipText,
        }),
      );
      emit('ddns-synced');
    } catch (err) {
      emit('flash', err instanceof Error ? err.message : t('agents.modals.cloudflare.ddnsSyncFailed'), true);
    } finally {
      ddnsSyncing.value = false;
    }
  }

  async function disableDdns() {
    if (!props.worker?.id || !props.worker.ddns || ddnsSyncing.value || ddnsDisabling.value) return;
    const confirmed = await confirmAction({
      title: t('agents.modals.cloudflare.ddnsDisableAction'),
      message: t('agents.modals.cloudflare.ddnsDisableConfirm', { record: props.worker.ddns.recordName || '' }),
      variant: 'danger',
    });
    if (!confirmed) return;

    ddnsDisabling.value = true;
    try {
      const res = await updateAgentWorkerDdns(props.worker.id, {
        ...props.worker.ddns,
        enabled: false,
      });
      if (!res.success) {
        emit('flash', res.error || t('agents.modals.cloudflare.ddnsDisableFailed'), true);
        return;
      }
      emit('flash', t('agents.modals.cloudflare.ddnsDisabled', { record: props.worker.ddns.recordName || '' }));
      emit('ddns-synced');
    } catch (err) {
      emit('flash', err instanceof Error ? err.message : t('agents.modals.cloudflare.ddnsDisableFailed'), true);
    } finally {
      ddnsDisabling.value = false;
    }
  }

  const selectedWindow = ref<MetricsTimeWindow>('2m');
  const netChartMode = ref<'speed' | 'traffic24h'>('speed');
  const historySamples = ref<MetricsSample[]>([]);
  const trafficHistory = ref<TrafficBucket[]>([]);
  const trafficLoaded = ref(false);
  let historyAbort: AbortController | null = null;
  let fetchSeq = 0;

  const netChartModeOptions = computed(() => [
    { value: 'speed', label: t('agents.telemetry.realtimeSpeedTab') },
    { value: 'traffic24h', label: t('agents.telemetry.traffic24hTab') },
  ]);

  async function loadMetricsHistory() {
    const wid = props.worker?.id;
    if (!wid) {
      historySamples.value = [];
      trafficHistory.value = [];
      trafficLoaded.value = false;
      return;
    }
    historyAbort?.abort();
    const ac = new AbortController();
    historyAbort = ac;
    const seq = ++fetchSeq;

    try {
      const res = await fetchAgentWorkerMetricsHistory<{
        success: boolean;
        samples?: MetricsSample[];
        trafficHistory?: TrafficBucket[];
      }>(wid, selectedWindow.value, ac.signal);
      if (seq !== fetchSeq || ac.signal.aborted) return;
      if (res.success) {
        historySamples.value = Array.isArray(res.samples) ? res.samples : [];
        trafficHistory.value = Array.isArray(res.trafficHistory) ? res.trafficHistory : [];
      }
    } catch {
      // Ignore transient aborts / offline errors; live WebSocket samples will still render.
    } finally {
      if (seq === fetchSeq && !ac.signal.aborted) {
        trafficLoaded.value = true;
      }
    }
  }

  watch(
    [() => props.worker.id, selectedWindow],
    ([wid], prev) => {
      if (prev?.[0] && prev[0] !== wid) {
        historySamples.value = [];
        trafficHistory.value = [];
        trafficLoaded.value = false;
      }
      void loadMetricsHistory();
    },
    { immediate: true },
  );

  watch(
    [() => props.worker.id, () => props.worker.lastSeen, () => Boolean(props.worker.metrics)],
    ([wid, lastSeen], prev) => {
      const metrics = props.worker.metrics;
      if (!wid || !metrics) return;
      if (prev && prev[0] !== wid) return;
      const ts = lastSeen ? Date.parse(lastSeen) || Date.now() : Date.now();
      const list = historySamples.value;
      const last = list[list.length - 1];
      if (last && ts - last.ts < 1000) return;

      const cutoff = ts - windowDurationMs(selectedWindow.value);
      const next = [...list, sampleFromMetrics(metrics, ts)].filter((pt) => pt.ts >= cutoff);
      historySamples.value = next.length > 180 ? next.slice(next.length - 180) : next;
    },
  );

  onUnmounted(() => {
    historyAbort?.abort();
  });

  const effectiveSamples = computed<MetricsSample[]>(() => {
    if (historySamples.value.length > 0) return historySamples.value;
    if (props.worker.metrics) {
      const ts = props.worker.lastSeen ? Date.parse(props.worker.lastSeen) || Date.now() : Date.now();
      return [sampleFromMetrics(props.worker.metrics, ts)];
    }
    return [];
  });

  const timestamps = computed(() => effectiveSamples.value.map((s) => s.ts));

  const cpuValues = computed(() => effectiveSamples.value.map((s) => s.cpu));
  const memValues = computed(() => effectiveSamples.value.map((s) => s.mem));
  const swapValues = computed(() => effectiveSamples.value.map((s) => s.swap));
  const diskValues = computed(() => effectiveSamples.value.map((s) => s.disk));
  const rxValues = computed(() => effectiveSamples.value.map((s) => s.rx));
  const txValues = computed(() => effectiveSamples.value.map((s) => s.tx));
  const tcpValues = computed(() => effectiveSamples.value.map((s) => s.tcp));
  const udpValues = computed(() => effectiveSamples.value.map((s) => s.udp));

  const cpuAvg = computed(() => Math.round(avgOf(cpuValues.value) * 100) / 100);
  const cpuPeak = computed(() => Math.round(maxOf(cpuValues.value) * 100) / 100);
  const memAvg = computed(() => Math.round(avgOf(memValues.value) * 100) / 100);
  const memPeak = computed(() => Math.round(maxOf(memValues.value) * 100) / 100);
  const swapAvg = computed(() => Math.round(avgOf(swapValues.value) * 100) / 100);
  const swapPeak = computed(() => Math.round(maxOf(swapValues.value) * 100) / 100);
  const diskAvg = computed(() => Math.round(avgOf(diskValues.value) * 100) / 100);

  const rxAvg = computed(() => Math.round(avgOf(rxValues.value)));
  const txAvg = computed(() => Math.round(avgOf(txValues.value)));
  const netPeak = computed(() => Math.max(maxOf(rxValues.value), maxOf(txValues.value)));

  const trafficStats = computed(() => {
    const buckets = trafficHistory.value.slice(-24);
    let totalUp = 0;
    let totalDown = 0;
    for (const b of buckets) {
      totalUp += b.up || 0;
      totalDown += b.down || 0;
    }
    return { buckets, totalUp, totalDown };
  });

  const trafficTimestamps = computed(() => trafficStats.value.buckets.map((b) => parseTrafficHourTs(b.hour)));

  const trafficSeries = computed<SparkChartSeries[]>(() => {
    const buckets = trafficStats.value.buckets;
    if (buckets.length === 0) return [];
    return [
      {
        id: 'down',
        label: t('agents.telemetry.download'),
        color: '#10b981',
        fill: true,
        values: buckets.map((b) => b.down || 0),
      },
      {
        id: 'up',
        label: t('agents.telemetry.upload'),
        color: '#0ea5e9',
        fill: false,
        values: buckets.map((b) => b.up || 0),
      },
    ];
  });

  const trafficAxisLabels = computed(() =>
    pickAxisLabels(trafficStats.value.buckets.map((b) => formatShortHour(b.hour))),
  );

  function formatTrafficBytes(val: number): string {
    return formatBytes(val, 1);
  }

  function formatTrafficTime(ts: number): string {
    const d = new Date(ts);
    const mon = String(d.getMonth() + 1).padStart(2, '0');
    const day = String(d.getDate()).padStart(2, '0');
    const hh = String(d.getHours()).padStart(2, '0');
    const mm = String(d.getMinutes()).padStart(2, '0');
    return `${mon}-${day} ${hh}:${mm}`;
  }

  const currentCpuColor = computed(() => ((props.worker.metrics?.cpuPercent ?? 0) >= 85 ? '#f43f5e' : '#10b981'));

  const currentDiskPct = computed(() => (props.worker.metrics ? getDiskPercent(props.worker.metrics) : 0));
  const currentDiskColor = computed(() => {
    if (currentDiskPct.value >= 85) return '#f43f5e';
    if (currentDiskPct.value >= 70) return '#f59e0b';
    return '#10b981';
  });

  const cpuSeries = computed<SparkChartSeries[]>(() => [
    { id: 'cpu', label: t('agents.telemetry.cpuLoad'), color: currentCpuColor.value, values: cpuValues.value },
  ]);
  const memSeries = computed<SparkChartSeries[]>(() => [
    { id: 'mem', label: t('agents.telemetry.memUsage'), color: '#0ea5e9', values: memValues.value },
  ]);
  const swapSeries = computed<SparkChartSeries[]>(() => [
    { id: 'swap', label: t('agents.telemetry.swapUsage'), color: '#8b5cf6', values: swapValues.value },
  ]);
  const diskSeries = computed<SparkChartSeries[]>(() => [
    { id: 'disk', label: t('agents.telemetry.diskUsage'), color: currentDiskColor.value, values: diskValues.value },
  ]);
  const netSeries = computed<SparkChartSeries[]>(() => [
    { id: 'rx', label: t('agents.telemetry.download'), color: '#0ea5e9', values: rxValues.value, fill: true },
    { id: 'tx', label: t('agents.telemetry.upload'), color: '#7170ff', values: txValues.value, fill: false },
  ]);
  const socketSeries = computed<SparkChartSeries[]>(() => [
    { id: 'tcp', label: 'TCP', color: '#0ea5e9', values: tcpValues.value, fill: true },
    { id: 'udp', label: 'UDP', color: '#f59e0b', values: udpValues.value, fill: false },
  ]);

  const totalSockets = computed(
    () => (props.worker.metrics?.tcpConnections ?? 0) + (props.worker.metrics?.udpConnections ?? 0),
  );

  const cpuSpecText = computed(() => {
    const m = props.worker.metrics;
    if (!m) return '';
    const parts: string[] = [];
    if (m.cpuCores && m.cpuCores > 0) {
      parts.push(t('agents.telemetry.cpuCoresSpec', { cores: m.cpuCores }));
    }
    if (m.cpuFreqMHz && m.cpuFreqMHz > 0) {
      parts.push(m.cpuFreqMHz >= 1000 ? `${(m.cpuFreqMHz / 1000).toFixed(2)} GHz` : `${Math.round(m.cpuFreqMHz)} MHz`);
    }
    if (parts.length === 0 && typeof m.load1 === 'number' && m.load1 > 0) {
      parts.push(t('agents.telemetry.cpuLoad1', { load: m.load1.toFixed(2) }));
    }
    if (parts.length === 0) {
      return m.cpuPercent >= 85 ? t('agents.telemetry.highLoadWarning') : t('agents.telemetry.realtimeLoad');
    }
    return parts.join(' · ');
  });

  const diskFreeBytes = computed(() => {
    const m = props.worker.metrics;
    if (!m?.diskTotalBytes || m.diskTotalBytes <= 0) return 0;
    return Math.max(0, m.diskTotalBytes - (m.diskUsedBytes || 0));
  });

  function formatPercent(val: number): string {
    return `${val.toFixed(2)}%`;
  }

  function formatCount(val: number): string {
    return String(Math.round(val));
  }

  function coreStatus(worker: WorkerInfo, coreId: 'xray' | 'sing-box') {
    return worker.cores?.[coreId];
  }

  function xrayStatusText(worker: WorkerInfo): string {
    if (worker.dryRun) return 'Dry-Run';
    const st = coreStatus(worker, 'xray');
    const ver = formatCoreVersion(st?.version);
    if (st?.running) return ver || t('agents.telemetry.running');
    if (st?.installed) {
      return ver ? t('agents.telemetry.notRunningWithVer', { ver }) : t('agents.telemetry.notRunning');
    }
    return t('agents.telemetry.notInstalled');
  }

  function singboxStatusText(worker: WorkerInfo): string {
    if (worker.dryRun) return 'Dry-Run';
    const st = coreStatus(worker, 'sing-box');
    const ver = formatCoreVersion(st?.version);
    if (st?.running) return ver || t('agents.telemetry.running');
    if (st?.installed) {
      return ver ? t('agents.telemetry.standbyWithVer', { ver }) : t('agents.telemetry.standby');
    }
    return t('agents.telemetry.notInstalled');
  }

  const syncBadgeState = computed<'synced' | 'syncing' | 'retrying' | 'failed'>(() => {
    const sync = props.worker.configSync;
    if (sync?.state === 'failed') return 'failed';
    if (sync?.state === 'retrying') return 'retrying';
    if (sync?.state === 'syncing') return 'syncing';
    if (props.worker.appliedVersion !== props.worker.configVersion) return 'syncing';
    return 'synced';
  });

  const syncTargetVersion = computed(() => {
    const target = props.worker.configSync?.targetVersion;
    return typeof target === 'number' && target > 0 ? target : props.worker.configVersion;
  });

  const hasStatusCallouts = computed(
    () =>
      Boolean(!props.worker.online && props.worker.connectionMode === 'dial' && props.worker.dialLastError) ||
      Boolean(
        props.worker.configSync &&
          (props.worker.configSync.state === 'failed' || props.worker.configSync.state === 'retrying'),
      ) ||
      Boolean(props.worker.lastError) ||
      Boolean(props.worker.lastCommandResult && !props.worker.lastCommandResult.ok),
  );

  return {
    t,
    ddnsSyncing,
    ddnsDisabling,
    ddnsSyncedIpText,
    triggerDdnsSync,
    disableDdns,
    selectedWindow,
    netChartMode,
    netChartModeOptions,
    trafficLoaded,
    trafficStats,
    trafficTimestamps,
    trafficSeries,
    trafficAxisLabels,
    formatTrafficBytes,
    formatTrafficTime,
    timestamps,
    cpuAvg,
    cpuPeak,
    memAvg,
    memPeak,
    swapAvg,
    swapPeak,
    diskAvg,
    rxAvg,
    txAvg,
    netPeak,
    currentCpuColor,
    currentDiskPct,
    currentDiskColor,
    cpuSeries,
    memSeries,
    swapSeries,
    diskSeries,
    netSeries,
    socketSeries,
    totalSockets,
    cpuSpecText,
    diskFreeBytes,
    formatPercent,
    formatCount,
    coreStatus,
    xrayStatusText,
    singboxStatusText,
    syncBadgeState,
    syncTargetVersion,
    hasStatusCallouts,
  };
}

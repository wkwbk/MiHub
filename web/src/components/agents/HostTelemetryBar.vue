<script lang="ts" setup>
import { computed, onUnmounted, ref, watch } from 'vue';
import {
  Activity,
  ArrowDownUp,
  ChevronRight,
  Clock,
  Code2,
  Cpu,
  Download,
  Globe,
  HardDrive,
  MemoryStick,
  Network,
  Pencil,
  RefreshCw,
  RotateCcw,
  Server,
  Terminal,
  Trash2,
  Wifi,
  WifiOff,
  X,
} from '@lucide/vue';
import { formatBytes, formatDuration } from '@/core/utils/format-utils.js';
import { confirmAction } from '@/composables/useConfirm.js';
import { useI18n } from '@/i18n/index.js';
import { fetchAgentWorkerMetricsHistory, syncAgentWorkerDdns, updateAgentWorkerDdns } from '@/lib/agent-api.js';
import MoreActionsMenu from '@/components/shared/MoreActionsMenu.vue';
import { DropdownMenuItem, DropdownMenuSeparator } from '@/components/ui/dropdown-menu/index.js';
import { SegmentedControl } from '@/components/ui/segmented-control/index.js';
import { Badge } from '@/components/ui/badge/index.js';
import MetricsSparkChart, { type SparkChartSeries } from './MetricsSparkChart.vue';
import {
  BLURRED_IP_CLASS,
  formatCoreVersion,
  formatFixedBytes,
  formatRate,
  getDiskPercent,
  getMemPercent,
  getPublicHostText,
  getSwapPercent,
} from './constants.js';
import CountryFlag from '@/components/shared/CountryFlag.vue';
import type { MetricsSample, MetricsTimeWindow, WorkerInfo, WorkerMetrics } from './types.js';

const props = defineProps<{
  worker: WorkerInfo;
  commandBusy: boolean;
  hideIp: boolean;
}>();

const emit = defineEmits<{
  restart: [action: 'restart_xray' | 'restart_singbox'];
  'retry-sync': [];
  upgrade: [];
  logs: [];
  preview: [];
  netdiag: [];
  delete: [];
  'edit-dial': [];
  reconnect: [];
  'quick-bind-dns': [];
  'ddns-synced': [];
  flash: [message: string, isError?: boolean];
}>();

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

const WINDOW_OPTIONS: Array<{ value: MetricsTimeWindow; label: string; ms: number }> = [
  { value: '2m', label: '2m', ms: 2 * 60 * 1000 },
  { value: '15m', label: '15m', ms: 15 * 60 * 1000 },
  { value: '1h', label: '1h', ms: 60 * 60 * 1000 },
];

const selectedWindow = ref<MetricsTimeWindow>('2m');
const historySamples = ref<MetricsSample[]>([]);
let historyAbort: AbortController | null = null;
let fetchSeq = 0;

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

async function loadMetricsHistory() {
  const wid = props.worker?.id;
  if (!wid) {
    historySamples.value = [];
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
    }>(wid, selectedWindow.value, ac.signal);
    if (seq !== fetchSeq || ac.signal.aborted) return;
    if (res.success) {
      historySamples.value = Array.isArray(res.samples) ? res.samples : [];
    }
  } catch {
    // Ignore transient aborts / offline errors; live WebSocket samples will still render.
  }
}

watch(
  [() => props.worker.id, selectedWindow],
  ([wid], prev) => {
    if (prev?.[0] && prev[0] !== wid) {
      historySamples.value = [];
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
</script>

<template>
  <section class="bezel-card">
    <div class="bezel-card-inner bezel-sections overflow-hidden">
      <!-- Header: Row 1 Identity + Controls, Row 2 Metadata Strip + Time Window Selector -->
      <div class="space-y-2">
        <div class="flex flex-wrap items-center justify-between gap-3">
          <!-- Host identity & key badges -->
          <div class="flex flex-wrap items-center gap-2 min-w-0">
            <Wifi
              v-if="worker.online"
              :title="t('agents.telemetry.online')"
              aria-hidden="true"
              class="h-3.5 w-3.5 text-emerald-500 shrink-0"
            />
            <WifiOff
              v-else
              :title="t('agents.telemetry.offline')"
              aria-hidden="true"
              class="h-3.5 w-3.5 text-fg-muted shrink-0"
            />
            <CountryFlag :code="worker.region" />
            <h2 :class="worker.online ? 'text-fg' : 'text-fg-muted'" class="text-base font-semibold leading-tight">
              {{ worker.name }}
            </h2>
            <Badge v-if="worker.connectionMode === 'dial'" :title="worker.dialEndpoint || ''" size="xs" variant="muted">
              {{ t('agents.telemetry.modeDial') }}
            </Badge>
            <span
              v-if="worker.wsConnected"
              :title="t('agents.telemetry.wsConnectedTip')"
              class="px-1.5 py-0.5 rounded-sm border border-status-success-border bg-status-success-bg text-[10px] font-mono text-status-success"
            >
              WSS
            </span>
            <Badge
              v-if="syncBadgeState !== 'synced'"
              :title="worker.configSync?.error || ''"
              :variant="syncBadgeState === 'failed' ? 'danger' : 'warning'"
              data-testid="worker-sync-badge"
              size="xs"
            >
              <template v-if="syncBadgeState === 'failed'">
                {{
                  t('agents.telemetry.configSyncFailed', { applied: worker.appliedVersion, target: syncTargetVersion })
                }}
              </template>
              <template v-else-if="syncBadgeState === 'retrying'">
                {{
                  t('agents.telemetry.configSyncRetrying', {
                    applied: worker.appliedVersion,
                    target: syncTargetVersion,
                  })
                }}
              </template>
              <template v-else>
                {{ t('agents.telemetry.configSyncing', { applied: worker.appliedVersion, target: syncTargetVersion }) }}
              </template>
            </Badge>
            <Badge v-if="worker.online && (worker.onlineUsersCount || 0) > 0" size="xs" variant="success">
              <span class="h-1.5 w-1.5 rounded-full bg-emerald-500 animate-pulse" />
              {{ t('agents.telemetry.onlineUsers', { count: worker.onlineUsersCount }) }}
            </Badge>
            <span
              v-if="worker.certs && worker.certs.length > 0"
              :title="worker.certs.map((c) => `${c.domain} (${c.daysLeft}d)`).join(', ')"
              class="px-1.5 py-0.5 rounded-sm border border-status-success-border bg-status-success-bg text-[10px] font-mono text-status-success"
            >
              TLS {{ worker.certs.length }}
            </span>
            <span
              v-if="worker.ddns?.enabled && worker.ddns.recordName"
              :class="
                worker.ddns.lastError
                  ? 'border-status-danger-border bg-status-danger-bg text-status-danger'
                  : 'border-sky-500/30 bg-sky-500/10 text-sky-400'
              "
              :title="worker.ddns.lastError || worker.ddns.lastSyncedAt || ''"
              class="inline-flex items-center gap-1 px-1.5 py-0.5 rounded-sm border text-[10px] font-mono"
              data-testid="worker-ddns-badge"
            >
              <span>DDNS: {{ worker.ddns.recordName }}</span>
              <span v-if="ddnsSyncedIpText" :class="hideIp ? BLURRED_IP_CLASS : ''"> ({{ ddnsSyncedIpText }}) </span>
              <button
                :disabled="ddnsSyncing || ddnsDisabling"
                :title="t('agents.modals.cloudflare.ddnsSyncNow')"
                class="ml-0.5 inline-flex items-center hover:text-fg disabled:opacity-50 cursor-pointer"
                data-testid="worker-ddns-sync-btn"
                type="button"
                @click.stop="triggerDdnsSync"
              >
                <RefreshCw :class="ddnsSyncing ? 'animate-spin' : ''" class="h-2.5 w-2.5" />
              </button>
              <button
                :disabled="ddnsSyncing || ddnsDisabling"
                :title="t('agents.modals.cloudflare.ddnsDisableAction')"
                class="ml-0.5 inline-flex items-center hover:text-status-danger disabled:opacity-50 cursor-pointer"
                data-testid="worker-ddns-disable-btn"
                type="button"
                @click.stop="disableDdns"
              >
                <X class="h-2.5 w-2.5" />
              </button>
            </span>
          </div>

          <!-- Compact Action Bar -->
          <div class="flex w-full sm:w-auto items-center justify-between sm:justify-end gap-1.5 shrink-0">
            <!-- Time Window Segmented Control -->
            <SegmentedControl
              v-if="worker.metrics"
              :model-value="selectedWindow"
              :options="WINDOW_OPTIONS"
              class="font-mono"
              item-class="px-2 text-[11px]"
              size="sm"
              @update:model-value="(val) => (selectedWindow = val as typeof selectedWindow)"
            />

            <div class="flex items-center gap-1.5 ml-auto sm:ml-0">
              <button
                class="inline-flex h-8 px-2.5 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors cursor-pointer"
                data-testid="host-quick-bind-dns-btn"
                type="button"
                @click="emit('quick-bind-dns')"
              >
                <Globe class="h-3.5 w-3.5" />
                <span class="hidden md:inline">{{ t('agents.telemetry.quickBindDns') }}</span>
              </button>
              <button
                class="inline-flex h-8 px-2.5 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
                type="button"
                @click="emit('logs')"
              >
                <Terminal class="h-3.5 w-3.5" />
                {{ t('agents.telemetry.viewLogs') }}
              </button>
              <MoreActionsMenu
                :aria-label="t('agents.telemetry.moreActionsAria')"
                menu-width-class="w-44"
                trigger-class="h-8 w-8 border-line"
              >
                <template #menu>
                  <DropdownMenuItem :disabled="!worker.online || commandBusy" @select="emit('restart', 'restart_xray')">
                    <RotateCcw />
                    {{ t('agents.telemetry.restartXray') }}
                  </DropdownMenuItem>
                  <DropdownMenuItem
                    v-if="worker.cores?.['sing-box']?.running || worker.cores?.['sing-box']?.installed"
                    :disabled="!worker.online || commandBusy"
                    @select="emit('restart', 'restart_singbox')"
                  >
                    <RotateCcw />
                    {{ t('agents.telemetry.restartSingbox') }}
                  </DropdownMenuItem>
                  <DropdownMenuItem
                    v-if="syncBadgeState !== 'synced'"
                    :disabled="!worker.online || commandBusy"
                    @select="emit('retry-sync')"
                  >
                    <RefreshCw />
                    {{ t('agents.telemetry.retryConfigSync') }}
                  </DropdownMenuItem>
                  <DropdownMenuItem :disabled="!worker.online || commandBusy" @select="emit('upgrade')">
                    <Download />
                    {{ t('agents.telemetry.upgradeMaintenance') }}
                  </DropdownMenuItem>
                  <DropdownMenuItem @select="emit('preview')">
                    <Code2 />
                    {{ t('agents.telemetry.previewConfig') }}
                  </DropdownMenuItem>
                  <template v-if="worker.connectionMode === 'dial'">
                    <DropdownMenuSeparator />
                    <DropdownMenuItem :disabled="commandBusy" @select="emit('reconnect')">
                      <RefreshCw />
                      {{ t('agents.telemetry.reconnectNow') }}
                    </DropdownMenuItem>
                    <DropdownMenuItem :disabled="commandBusy" @select="emit('edit-dial')">
                      <Pencil />
                      {{ t('agents.telemetry.editConnection') }}
                    </DropdownMenuItem>
                  </template>
                  <template v-else>
                    <DropdownMenuSeparator />
                    <DropdownMenuItem
                      :disabled="commandBusy"
                      data-testid="telemetry-edit-host-btn"
                      @select="emit('edit-dial')"
                    >
                      <Pencil />
                      {{ t('agents.telemetry.editHost') }}
                    </DropdownMenuItem>
                  </template>
                  <DropdownMenuSeparator />
                  <DropdownMenuItem :disabled="commandBusy" variant="destructive" @select="emit('delete')">
                    <Trash2 />
                    {{ t('agents.telemetry.removeHost') }}
                  </DropdownMenuItem>
                </template>
              </MoreActionsMenu>
            </div>
          </div>
        </div>

        <!-- Row 2: Structured mobile chips / calm desktop dot-separated metadata & core status -->
        <div
          class="flex flex-col sm:flex-row sm:flex-wrap sm:items-center gap-1.5 sm:gap-x-2 sm:gap-y-1 text-[11px] sm:text-xs text-fg-muted font-mono"
        >
          <div class="flex flex-wrap items-center gap-1.5 sm:gap-x-2 sm:gap-y-1">
            <span
              :class="hideIp && worker.publicHost?.trim() ? BLURRED_IP_CLASS : ''"
              class="rounded-sm bg-inset/70 border border-line/70 px-1.5 py-0.5 sm:bg-transparent sm:border-0 sm:p-0"
            >
              {{ getPublicHostText(worker.publicHost) }}
            </span>
            <span class="hidden sm:inline text-fg-subtle">·</span>
            <span
              class="rounded-sm bg-inset/70 border border-line/70 px-1.5 py-0.5 sm:bg-transparent sm:border-0 sm:p-0"
            >
              {{ worker.osDistro || worker.os }}/{{ worker.arch }}
            </span>
            <template v-if="worker.version">
              <span class="hidden sm:inline text-fg-subtle">·</span>
              <span
                class="rounded-sm bg-inset/70 border border-line/70 px-1.5 py-0.5 sm:bg-transparent sm:border-0 sm:p-0"
              >
                Agent v{{ worker.version.replace(/^v/i, '') }}
              </span>
            </template>
            <span class="hidden sm:inline text-fg-subtle">·</span>
            <span
              :title="
                t('agents.telemetry.versionTitle', { applied: worker.appliedVersion, target: worker.configVersion })
              "
              class="rounded-sm bg-inset/70 border border-line/70 px-1.5 py-0.5 sm:bg-transparent sm:border-0 sm:p-0"
            >
              {{ t('agents.telemetry.configVersion', { applied: worker.appliedVersion }) }}
            </span>
          </div>
          <span class="hidden sm:inline text-fg-subtle">·</span>
          <div class="flex flex-wrap items-center gap-1.5 sm:gap-x-2 sm:gap-y-1">
            <span
              :title="worker.cores?.xray?.version || ''"
              class="inline-flex items-center gap-1 rounded-sm bg-inset/70 border border-line/70 px-1.5 py-0.5 sm:bg-transparent sm:border-0 sm:p-0"
            >
              <span
                :class="worker.cores?.xray?.running && !worker.dryRun ? 'bg-emerald-500' : 'bg-fg-subtle'"
                class="h-1.5 w-1.5 rounded-full shrink-0"
              />
              <span>Xray {{ xrayStatusText(worker) }}</span>
            </span>
            <span class="hidden sm:inline text-fg-subtle">·</span>
            <span
              :title="worker.cores?.['sing-box']?.version || ''"
              class="inline-flex items-center gap-1 rounded-sm bg-inset/70 border border-line/70 px-1.5 py-0.5 sm:bg-transparent sm:border-0 sm:p-0"
            >
              <span
                :class="worker.cores?.['sing-box']?.running && !worker.dryRun ? 'bg-emerald-500' : 'bg-fg-subtle'"
                class="h-1.5 w-1.5 rounded-full shrink-0"
              />
              <span>sing-box {{ singboxStatusText(worker) }}</span>
            </span>
          </div>
        </div>
      </div>

      <!-- Row 1: 4-Column Resource Sparklines -->
      <div v-if="worker.metrics" class="bezel-section-raw grid grid-cols-1 sm:grid-cols-2 xl:grid-cols-4 text-xs">
        <!-- CPU Card -->
        <div class="px-3.5 sm:px-4 pt-3 pb-2.5 flex flex-col justify-between gap-2 min-w-0">
              <div class="space-y-1">
                <div class="flex items-center justify-between gap-2">
                  <span class="inline-flex items-center gap-1.5 text-fg-muted font-medium">
                    <Cpu class="h-3.5 w-3.5 text-fg-subtle" />
                    {{ t('agents.telemetry.cpuLoad') }}
                  </span>
                  <span class="text-[10px] font-mono text-fg-subtle">{{ selectedWindow }}</span>
                </div>
                <div class="flex items-baseline gap-1 font-mono tabular-nums">
                  <span class="text-xl font-semibold text-fg leading-none">
                    {{ worker.metrics.cpuPercent.toFixed(2) }}
                  </span>
                  <span class="text-xs text-fg-muted">%</span>
                </div>
                <div :title="cpuSpecText" class="text-[11px] font-mono text-fg-muted truncate">
                  {{ cpuSpecText }}
                </div>
              </div>

              <div class="space-y-1">
                <div class="flex items-center justify-between text-[10px] font-mono text-fg-subtle tabular-nums">
                  <span>{{ t('agents.telemetry.avgLabel', { val: `${cpuAvg.toFixed(2)}%` }) }}</span>
                  <span>{{ t('agents.telemetry.peakLabel', { val: `${cpuPeak.toFixed(2)}%` }) }}</span>
                </div>
                <MetricsSparkChart
                  :avg-value="cpuAvg"
                  :fixed-max="100"
                  :format-value="formatPercent"
                  :height="52"
                  :series="cpuSeries"
                  :timestamps="timestamps"
                />
              </div>
            </div>

            <!-- Memory Card -->
            <div class="px-3.5 sm:px-4 pt-3 pb-2.5 flex flex-col justify-between gap-2 min-w-0 border-t border-line-subtle sm:border-t-0 sm:border-l">
              <div class="space-y-1">
                <div class="flex items-center justify-between gap-2">
                  <span class="inline-flex items-center gap-1.5 text-fg-muted font-medium">
                    <MemoryStick class="h-3.5 w-3.5 text-fg-subtle" />
                    {{ t('agents.telemetry.memUsage') }}
                  </span>
                  <span class="text-[10px] font-mono text-fg-subtle">{{ selectedWindow }}</span>
                </div>
                <div class="flex items-baseline gap-1 font-mono tabular-nums">
                  <span class="text-xl font-semibold text-fg leading-none">
                    {{ getMemPercent(worker.metrics).toFixed(2) }}
                  </span>
                  <span class="text-xs text-fg-muted">%</span>
                </div>
                <div class="text-[11px] font-mono text-fg-muted tabular-nums truncate">
                  {{ formatBytes(worker.metrics.memUsedBytes, 1) }} / {{ formatBytes(worker.metrics.memTotalBytes, 1) }}
                </div>
              </div>

              <div class="space-y-1">
                <div class="flex items-center justify-between text-[10px] font-mono text-fg-subtle tabular-nums">
                  <span>{{ t('agents.telemetry.avgLabel', { val: `${memAvg.toFixed(2)}%` }) }}</span>
                  <span>{{ t('agents.telemetry.peakLabel', { val: `${memPeak.toFixed(2)}%` }) }}</span>
                </div>
                <MetricsSparkChart
                  :avg-value="memAvg"
                  :fixed-max="100"
                  :format-value="formatPercent"
                  :height="52"
                  :series="memSeries"
                  :timestamps="timestamps"
                />
              </div>
            </div>

            <!-- Swap Card -->
            <div class="px-3.5 sm:px-4 pt-3 pb-2.5 flex flex-col justify-between gap-2 min-w-0 border-t border-line-subtle xl:border-t-0 xl:border-l">
              <div class="space-y-1">
                <div class="flex items-center justify-between gap-2">
                  <span class="inline-flex items-center gap-1.5 text-fg-muted font-medium">
                    <ArrowDownUp class="h-3.5 w-3.5 text-fg-subtle" />
                    {{ t('agents.telemetry.swapUsage') }}
                  </span>
                  <span class="text-[10px] font-mono text-fg-subtle">{{ selectedWindow }}</span>
                </div>
                <div class="flex items-baseline gap-1 font-mono tabular-nums">
                  <span class="text-xl font-semibold text-fg leading-none">
                    {{
                      worker.metrics.swapTotalBytes && worker.metrics.swapTotalBytes > 0
                        ? getSwapPercent(worker.metrics).toFixed(2)
                        : '0.00'
                    }}
                  </span>
                  <span class="text-xs text-fg-muted">%</span>
                </div>
                <div class="text-[11px] font-mono text-fg-muted tabular-nums truncate">
                  <template v-if="worker.metrics.swapTotalBytes && worker.metrics.swapTotalBytes > 0">
                    {{ formatBytes(worker.metrics.swapUsedBytes || 0, 1) }} /
                    {{ formatBytes(worker.metrics.swapTotalBytes, 1) }}
                  </template>
                  <template v-else>{{ t('agents.telemetry.swapDisabled') }}</template>
                </div>
              </div>

              <div class="space-y-1">
                <div class="flex items-center justify-between text-[10px] font-mono text-fg-subtle tabular-nums">
                  <span>{{ t('agents.telemetry.avgLabel', { val: `${swapAvg.toFixed(2)}%` }) }}</span>
                  <span>{{ t('agents.telemetry.peakLabel', { val: `${swapPeak.toFixed(2)}%` }) }}</span>
                </div>
                <MetricsSparkChart
                  :avg-value="swapAvg"
                  :fixed-max="100"
                  :format-value="formatPercent"
                  :height="52"
                  :series="swapSeries"
                  :timestamps="timestamps"
                />
              </div>
            </div>

            <!-- Storage Card -->
            <div class="px-3.5 sm:px-4 pt-3 pb-2.5 flex flex-col justify-between gap-2 min-w-0 border-t border-line-subtle sm:border-l xl:border-t-0">
              <div class="space-y-1">
                <div class="flex items-center justify-between gap-2">
                  <span class="inline-flex items-center gap-1.5 text-fg-muted font-medium">
                    <HardDrive class="h-3.5 w-3.5 text-fg-subtle" />
                    {{ t('agents.telemetry.diskUsage') }}
                  </span>
                  <span class="text-[10px] font-mono text-fg-subtle">{{ selectedWindow }}</span>
                </div>
                <div class="flex items-baseline gap-1 font-mono tabular-nums">
                  <span class="text-xl font-semibold text-fg leading-none">
                    {{
                      worker.metrics.diskTotalBytes && worker.metrics.diskTotalBytes > 0
                        ? currentDiskPct.toFixed(2)
                        : '-'
                    }}
                  </span>
                  <span
                    v-if="worker.metrics.diskTotalBytes && worker.metrics.diskTotalBytes > 0"
                    class="text-xs text-fg-muted"
                    >%</span
                  >
                </div>
                <div class="text-[11px] font-mono text-fg-muted tabular-nums truncate">
                  <template v-if="worker.metrics.diskTotalBytes && worker.metrics.diskTotalBytes > 0">
                    {{ formatBytes(worker.metrics.diskUsedBytes || 0, 1) }} /
                    {{ formatBytes(worker.metrics.diskTotalBytes, 1) }}
                  </template>
                  <template v-else>{{ t('agents.telemetry.notCollected') }}</template>
                </div>
              </div>

              <div class="space-y-1">
                <div class="flex items-center justify-between text-[10px] font-mono text-fg-subtle tabular-nums">
                  <span v-if="diskFreeBytes > 0">{{
                    t('agents.telemetry.diskFree', { free: formatBytes(diskFreeBytes, 1) })
                  }}</span>
                  <span v-else>-</span>
                  <span>{{ t('agents.telemetry.avgLabel', { val: `${diskAvg.toFixed(2)}%` }) }}</span>
                </div>
                <MetricsSparkChart
                  :avg-value="diskAvg"
                  :fixed-max="100"
                  :format-value="formatPercent"
                  :height="52"
                  :series="diskSeries"
                  :timestamps="timestamps"
                />
              </div>
            </div>
          </div>

          <!-- Row 2: Network Throughput & Active Sockets -->
          <div v-if="worker.metrics" class="bezel-section-raw grid grid-cols-1 lg:grid-cols-12 text-xs">
            <!-- Network Throughput (Left 7 cols) -->
            <div class="lg:col-span-7 p-3.5 sm:p-4 flex flex-col justify-between gap-3 min-w-0">
              <div class="flex flex-wrap items-start justify-between gap-2">
                <div>
                  <div class="inline-flex items-center gap-1.5 font-medium text-fg">
                    <Activity class="h-3.5 w-3.5 text-fg-subtle" />
                    {{ t('agents.telemetry.realtimeSpeed') }}
                  </div>
                  <div class="text-[11px] font-mono text-fg-subtle mt-0.5 tabular-nums">
                    {{ t('agents.telemetry.speedPeak', { peak: formatRate(netPeak) }) }}
                  </div>
                </div>
                <div class="flex flex-wrap items-center gap-3 text-[11px] font-mono tabular-nums">
                  <span class="inline-flex items-center gap-1.5 text-fg">
                    <span class="h-2 w-2 rounded-full bg-primary-500" />
                    <span class="text-fg-muted">↑ {{ t('agents.telemetry.upload') }}</span>
                    <span class="font-semibold">{{ formatRate(worker.metrics.txBytesPerSec) }}</span>
                  </span>
                  <span class="inline-flex items-center gap-1.5 text-fg">
                    <span class="h-2 w-2 rounded-full bg-sky-500" />
                    <span class="text-fg-muted">↓ {{ t('agents.telemetry.download') }}</span>
                    <span class="font-semibold">{{ formatRate(worker.metrics.rxBytesPerSec) }}</span>
                  </span>
                </div>
              </div>

              <MetricsSparkChart
                :format-value="formatRate"
                :height="118"
                :min-ceiling="1024"
                :series="netSeries"
                :show-grid="true"
                :timestamps="timestamps"
              />

              <div class="grid grid-cols-3 gap-2 pt-2.5 border-t border-line-subtle font-mono tabular-nums">
                <div class="min-w-0">
                  <div class="text-[10px] font-sans text-fg-subtle">{{ t('agents.telemetry.totalSent') }}</div>
                  <div class="text-xs font-semibold text-fg truncate mt-0.5">
                    {{ worker.metrics.txTotalBytes ? formatFixedBytes(worker.metrics.txTotalBytes, 2) : '-' }}
                  </div>
                </div>
                <div class="min-w-0 border-l border-line-subtle pl-2.5">
                  <div class="text-[10px] font-sans text-fg-subtle">{{ t('agents.telemetry.totalReceived') }}</div>
                  <div class="text-xs font-semibold text-fg truncate mt-0.5">
                    {{ worker.metrics.rxTotalBytes ? formatFixedBytes(worker.metrics.rxTotalBytes, 2) : '-' }}
                  </div>
                </div>
                <div class="min-w-0 border-l border-line-subtle pl-2.5">
                  <div class="text-[10px] font-sans text-fg-subtle">{{ t('agents.telemetry.windowAvg') }}</div>
                  <div class="text-[11px] font-medium text-fg truncate mt-0.5">
                    ↑ {{ formatRate(txAvg) }} · ↓ {{ formatRate(rxAvg) }}
                  </div>
                </div>
              </div>
            </div>

            <!-- Connections / Open Sockets (Right 5 cols) -->
            <div class="lg:col-span-5 p-3.5 sm:p-4 flex flex-col justify-between gap-3 min-w-0 border-t border-line-subtle lg:border-t-0 lg:border-l">
              <div class="space-y-2">
                <div class="flex items-center justify-between gap-2">
                  <span class="inline-flex items-center gap-1.5 font-medium text-fg">
                    <Network class="h-3.5 w-3.5 text-fg-subtle" />
                    {{ t('agents.telemetry.activeConns') }}
                  </span>
                  <span class="text-[10px] font-mono text-fg-subtle">{{ selectedWindow }}</span>
                </div>
                <div class="flex items-baseline gap-1.5 font-mono tabular-nums">
                  <span class="text-2xl font-semibold text-fg leading-none">{{ totalSockets }}</span>
                  <span class="text-[11px] font-sans text-fg-muted">{{ t('agents.telemetry.openSockets') }}</span>
                </div>
                <div class="flex items-center gap-4 text-[11px] font-mono tabular-nums">
                  <span class="inline-flex items-center gap-1.5">
                    <span class="h-1.5 w-3 rounded-full bg-sky-500" />
                    <span class="text-fg-muted">TCP</span>
                    <span class="font-semibold text-fg">{{ worker.metrics.tcpConnections ?? 0 }}</span>
                  </span>
                  <span class="inline-flex items-center gap-1.5">
                    <span class="h-1.5 w-3 rounded-full bg-amber-500" />
                    <span class="text-fg-muted">UDP</span>
                    <span class="font-semibold text-fg">{{ worker.metrics.udpConnections ?? 0 }}</span>
                  </span>
                </div>
              </div>

              <MetricsSparkChart
                :format-value="formatCount"
                :height="118"
                :min-ceiling="10"
                :series="socketSeries"
                :show-grid="true"
                :timestamps="timestamps"
              />
            </div>
          </div>

          <!-- Row 3: Compact Runtime Footer Strip (Uptime / Master Panel / Host IP) -->
          <div v-if="worker.metrics" class="bezel-section-raw grid grid-cols-1 sm:grid-cols-3 text-xs">
            <div class="px-3.5 sm:px-4 py-3 space-y-1.5 min-w-0">
              <div class="inline-flex items-center gap-1.5 text-[11px] text-fg-muted">
                <Clock class="h-3 w-3 text-fg-subtle" />
                {{ t('agents.telemetry.uptime') }}
              </div>
              <div class="flex flex-wrap items-center gap-x-4 gap-y-1 font-mono tabular-nums">
                <div v-if="worker.metrics.xrayUptimeSec">
                  <span class="text-[10px] text-fg-subtle block">XRAY</span>
                  <span class="font-semibold text-fg">{{ formatDuration(worker.metrics.xrayUptimeSec) }}</span>
                </div>
                <div v-if="worker.metrics.singboxUptimeSec">
                  <span class="text-[10px] text-fg-subtle block">SING-BOX</span>
                  <span class="font-semibold text-fg">{{ formatDuration(worker.metrics.singboxUptimeSec) }}</span>
                </div>
                <div>
                  <span class="text-[10px] text-fg-subtle block">OS</span>
                  <span class="font-semibold text-fg">
                    {{ worker.metrics.uptimeSec ? formatDuration(worker.metrics.uptimeSec) : '-' }}
                  </span>
                </div>
              </div>
            </div>

            <div class="px-3.5 sm:px-4 py-3 space-y-1.5 min-w-0 border-t border-line-subtle sm:border-t-0 sm:border-l">
              <div class="inline-flex items-center gap-1.5 text-[11px] text-fg-muted">
                <Server class="h-3 w-3 text-fg-subtle" />
                {{ t('agents.telemetry.workerProcess') }}
              </div>
              <div class="flex flex-wrap items-center gap-x-4 gap-y-1 font-mono tabular-nums">
                <div>
                  <span class="text-[10px] text-fg-subtle block">CPU</span>
                  <span class="font-semibold text-fg">
                    {{
                      typeof worker.metrics.agentCpuPercent === 'number'
                        ? `${worker.metrics.agentCpuPercent.toFixed(2)}%`
                        : '-'
                    }}
                  </span>
                </div>
                <div>
                  <span class="text-[10px] text-fg-subtle block">{{ t('agents.telemetry.panelMem') }}</span>
                  <span class="font-semibold text-fg">
                    {{ worker.metrics.agentMemBytes ? formatBytes(worker.metrics.agentMemBytes, 1) : '-' }}
                  </span>
                </div>
                <div>
                  <span class="text-[10px] text-fg-subtle block">{{ t('agents.telemetry.panelGoroutines') }}</span>
                  <span class="font-semibold text-fg">
                    {{ worker.metrics.agentGoroutines ?? '-' }}
                  </span>
                </div>
                <div v-if="worker.metrics.agentUptimeSec">
                  <span class="text-[10px] text-fg-subtle block">AGENT</span>
                  <span class="font-semibold text-fg">
                    {{ formatDuration(worker.metrics.agentUptimeSec) }}
                  </span>
                </div>
                <div v-else-if="worker.version">
                  <span class="text-[10px] text-fg-subtle block">{{ t('agents.telemetry.workerVersion') }}</span>
                  <span class="font-semibold text-fg"> v{{ worker.version.replace(/^v/i, '') }} </span>
                </div>
              </div>
            </div>

            <div class="px-3.5 sm:px-4 py-3 space-y-1.5 min-w-0 border-t border-line-subtle sm:border-t-0 sm:border-l">
              <div class="inline-flex items-center gap-1.5 text-[11px] text-fg-muted">
                <Globe class="h-3 w-3 text-fg-subtle" />
                {{ t('agents.telemetry.hostAddress') }}
              </div>
              <div
                :class="hideIp && worker.publicHost?.trim() ? BLURRED_IP_CLASS : ''"
                :title="hideIp ? '' : worker.publicHost"
                class="font-mono font-medium text-fg truncate"
              >
                {{ getPublicHostText(worker.publicHost) }}
              </div>
            </div>
          </div>
        <!-- Unified Clickable 3-Carrier Route & 24h Traffic Bar -->
        <div class="bezel-section-raw">
          <button
            class="block w-full rounded-none bg-inset/30 hover:bg-hover/50 px-3.5 sm:px-4 py-2.5 text-xs transition-colors text-left"
            type="button"
            @click="emit('netdiag')"
          >
          <template v-if="worker.netDiag?.results && worker.netDiag.results.length > 0">
            <!-- Mobile: Card-style header + aligned carrier rows -->
            <div class="sm:hidden space-y-2">
              <div class="flex items-center justify-between gap-2 text-[11px] text-fg-muted">
                <span class="font-medium">{{ t('agents.telemetry.threeNetRoute') }}</span>
                <span class="inline-flex items-center gap-0.5 shrink-0">
                  {{ t('agents.telemetry.routeAndTrafficAction') }}
                  <ChevronRight class="h-3.5 w-3.5" />
                </span>
              </div>
              <div class="divide-y divide-line/60 font-mono text-[11px]">
                <div
                  v-for="item in worker.netDiag.results"
                  :key="`m-${item.carrier}-${item.name}`"
                  :title="`${t('agents.telemetry.lossTitle', { name: item.name, target: item.target, loss: item.lossPct })}${item.error ? ` · ${item.error}` : ''}`"
                  class="flex items-center justify-between gap-2 py-1 first:pt-0 last:pb-0"
                >
                  <div class="flex items-center gap-2 min-w-0">
                    <span class="w-6 shrink-0 font-semibold text-fg uppercase">{{ item.carrier }}</span>
                    <span v-if="!item.error && item.avgMs > 0 && item.route" class="truncate text-fg-muted font-sans">
                      {{ item.route }}
                    </span>
                    <span v-else-if="item.error || !(item.avgMs > 0)" class="truncate text-fg-subtle font-sans">
                      —
                    </span>
                  </div>
                  <span v-if="!item.error && item.avgMs > 0" class="shrink-0 font-medium text-fg tabular-nums">
                    {{ Math.round(item.avgMs) }}ms
                  </span>
                  <span v-else class="shrink-0 text-status-danger font-sans">
                    {{ t('agents.telemetry.timeout') }}
                  </span>
                </div>
              </div>
            </div>

            <!-- Desktop (sm+): Compact single-row horizontal strip -->
            <div class="hidden sm:flex flex-wrap items-center justify-between gap-2">
              <div class="flex flex-wrap items-center gap-x-3 gap-y-1 font-mono text-[11px] min-w-0">
                <span class="font-sans text-fg-muted shrink-0">{{ t('agents.telemetry.threeNetRoute') }}</span>
                <span
                  v-for="item in worker.netDiag.results"
                  :key="item.carrier + item.name"
                  :title="`${t('agents.telemetry.lossTitle', { name: item.name, target: item.target, loss: item.lossPct })}${item.error ? ` · ${item.error}` : ''}`"
                  class="inline-flex items-center gap-1"
                >
                  <span class="font-semibold text-fg uppercase">{{ item.carrier }}</span>
                  <template v-if="!item.error && item.avgMs > 0">
                    <span class="text-fg">{{ Math.round(item.avgMs) }}ms</span>
                    <span v-if="item.route" class="text-fg-muted">({{ item.route }})</span>
                  </template>
                  <span v-else class="text-status-danger">{{ t('agents.telemetry.timeout') }}</span>
                </span>
              </div>
              <span class="inline-flex items-center gap-0.5 text-[11px] text-fg-muted shrink-0">
                {{ t('agents.telemetry.routeAndTrafficAction') }}
                <ChevronRight class="h-3.5 w-3.5" />
              </span>
            </div>
          </template>

          <div v-else class="flex items-center justify-between gap-2">
            <div class="flex items-center gap-2 text-[11px] text-fg-muted min-w-0">
              <span class="truncate">{{ t('agents.telemetry.routeAndTrafficTitle') }}</span>
              <span class="text-fg-subtle shrink-0">·</span>
              <span class="text-fg-subtle shrink-0">{{ t('agents.telemetry.notTested') }}</span>
            </div>
            <span class="inline-flex items-center gap-0.5 text-[11px] text-fg-muted shrink-0">
              {{ t('agents.telemetry.testNow') }}
              <ChevronRight class="h-3.5 w-3.5" />
            </span>
          </div>
          </button>
        </div>

      <!-- Error / Failed Command Callouts Only -->
      <div v-if="hasStatusCallouts" class="space-y-2.5">
      <div
        v-if="!worker.online && worker.connectionMode === 'dial' && worker.dialLastError"
        class="callout-danger flex items-center justify-between gap-2"
      >
        <span :title="worker.dialLastError" class="truncate font-mono">{{
          t('agents.telemetry.dialError', { err: worker.dialLastError })
        }}</span>
        <button
          class="inline-flex h-7 px-2.5 shrink-0 items-center justify-center rounded-md border border-status-danger-border bg-transparent text-xs font-medium text-status-danger hover:bg-status-danger-bg transition-colors"
          type="button"
          @click="emit('reconnect')"
        >
          {{ t('agents.telemetry.reconnectNow') }}
        </button>
      </div>

      <div
        v-if="worker.configSync && (worker.configSync.state === 'failed' || worker.configSync.state === 'retrying')"
        :class="worker.configSync.state === 'failed' ? 'callout-danger' : 'callout-warning'"
        class="flex items-center justify-between gap-2"
        data-testid="worker-sync-callout"
      >
        <span :title="worker.configSync.error || ''" class="truncate font-mono">
          {{
            worker.configSync.state === 'failed'
              ? t('agents.telemetry.configSyncError', {
                  err: worker.configSync.error || t('agents.telemetry.execError'),
                })
              : t('agents.telemetry.configSyncRetryingDetail', {
                  attempt: worker.configSync.attempt || 1,
                  err: worker.configSync.error || t('agents.telemetry.execError'),
                })
          }}
        </span>
        <div class="flex items-center gap-1.5 shrink-0">
          <button
            :disabled="!worker.online || commandBusy"
            :class="
              worker.configSync.state === 'failed'
                ? 'border-status-danger-border text-status-danger hover:bg-status-danger-bg'
                : 'border-status-warning-border text-status-warning hover:bg-status-warning-bg'
            "
            class="inline-flex h-7 px-2.5 items-center justify-center rounded-md border bg-transparent text-xs font-medium transition-colors disabled:opacity-50"
            data-testid="worker-retry-sync-btn"
            type="button"
            @click="emit('retry-sync')"
          >
            {{ t('agents.telemetry.retrySyncNow') }}
          </button>
          <button
            :class="
              worker.configSync.state === 'failed'
                ? 'border-status-danger-border text-status-danger hover:bg-status-danger-bg'
                : 'border-status-warning-border text-status-warning hover:bg-status-warning-bg'
            "
            class="inline-flex h-7 px-2.5 items-center justify-center rounded-md border bg-transparent text-xs font-medium transition-colors"
            type="button"
            @click="emit('logs')"
          >
            {{ t('agents.telemetry.viewLogs') }}
          </button>
        </div>
      </div>

      <div v-if="worker.lastError" class="callout-danger flex items-center justify-between gap-2">
        <span :title="worker.lastError" class="truncate font-mono">{{
          t('agents.telemetry.lastError', { err: worker.lastError })
        }}</span>
        <button
          class="inline-flex h-7 px-2.5 shrink-0 items-center justify-center rounded-md border border-status-danger-border bg-transparent text-xs font-medium text-status-danger hover:bg-status-danger-bg transition-colors"
          type="button"
          @click="emit('logs')"
        >
          {{ t('agents.telemetry.viewLogs') }}
        </button>
      </div>

      <div
        v-if="worker.lastCommandResult && !worker.lastCommandResult.ok"
        class="callout-danger flex items-center justify-between gap-2"
      >
        <span :title="worker.lastCommandResult.message || ''" class="truncate font-mono">
          {{
            t('agents.telemetry.commandFailed', {
              action: worker.lastCommandResult.action,
              msg: worker.lastCommandResult.message || t('agents.telemetry.execError'),
            })
          }}
        </span>
        <button
          class="inline-flex h-7 px-2.5 shrink-0 items-center justify-center rounded-md border border-status-danger-border bg-transparent text-xs font-medium text-status-danger hover:bg-status-danger-bg transition-colors"
          type="button"
          @click="emit('logs')"
        >
          {{ t('agents.telemetry.viewLogs') }}
        </button>
      </div>
      </div>
    </div>
  </section>
</template>

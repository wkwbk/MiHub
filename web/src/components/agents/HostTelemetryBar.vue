<script lang="ts" setup>
import {
  Activity,
  ArrowDown,
  ArrowDownUp,
  ArrowUp,
  Clock,
  Code2,
  Cpu,
  Download,
  Globe,
  HardDrive,
  Loader2,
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
import MoreActionsMenu from '@/components/shared/MoreActionsMenu.vue';
import { DropdownMenuItem, DropdownMenuSeparator } from '@/components/ui/dropdown-menu/index.js';
import { SegmentedControl } from '@/components/ui/segmented-control/index.js';
import { Badge } from '@/components/ui/badge/index.js';
import MetricsSparkChart from './MetricsSparkChart.vue';
import {
  BLURRED_IP_CLASS,
  formatFixedBytes,
  formatRate,
  getMemPercent,
  getPublicHostText,
  getSwapPercent,
} from './constants.js';
import CountryFlag from '@/components/shared/CountryFlag.vue';
import TrafficPair from '@/components/shared/TrafficPair.vue';
import { useHostTelemetry, WINDOW_OPTIONS } from './composables/useHostTelemetry.js';
import type { WorkerInfo } from './types.js';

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
  delete: [];
  'edit-dial': [];
  reconnect: [];
  'quick-bind-dns': [];
  'ddns-synced': [];
  flash: [message: string, isError?: boolean];
}>();

const {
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
  currentDiskPct,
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
  xrayStatusText,
  singboxStatusText,
  syncBadgeState,
  appliedConfigHashShort,
  targetConfigHashShort,
  hasStatusCallouts,
} = useHostTelemetry(props, emit);
</script>

<template>
  <section class="bezel-card">
    <!-- Header (Outer Top Tray): Row 1 Identity + Controls, Row 2 Metadata Strip -->
    <div class="bezel-card-tray-top flex-col items-stretch gap-2">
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
            <Badge
              v-if="worker.wsConnected"
              :title="t('agents.telemetry.wsConnectedTip')"
              class="font-mono"
              size="2xs"
              variant="success"
            >
              WSS
            </Badge>
            <Badge
              v-if="syncBadgeState !== 'synced'"
              :title="
                worker.configSync?.error ||
                t('agents.telemetry.configHashTitle', {
                  applied: appliedConfigHashShort || '-',
                  target: targetConfigHashShort || '-',
                })
              "
              :variant="syncBadgeState === 'failed' ? 'danger' : 'warning'"
              data-testid="worker-sync-badge"
              size="xs"
            >
              <template v-if="syncBadgeState === 'failed'">
                {{ t('agents.telemetry.configSyncFailed') }}
              </template>
              <template v-else-if="syncBadgeState === 'retrying'">
                {{ t('agents.telemetry.configSyncRetrying') }}
              </template>
              <template v-else>
                {{ t('agents.telemetry.configSyncing') }}
              </template>
            </Badge>
            <Badge v-if="worker.online && (worker.onlineUsersCount || 0) > 0" size="xs" variant="success">
              <span class="h-1.5 w-1.5 rounded-full bg-emerald-500 animate-pulse" />
              {{ t('agents.telemetry.onlineUsers', { count: worker.onlineUsersCount }) }}
            </Badge>
            <Badge
              v-if="worker.certs && worker.certs.length > 0"
              :title="worker.certs.map((c) => `${c.domain} (${c.daysLeft}d)`).join(', ')"
              class="font-mono"
              size="2xs"
              variant="success"
            >
              TLS {{ worker.certs.length }}
            </Badge>
            <Badge
              v-if="worker.ddns?.enabled && worker.ddns.recordName"
              :title="worker.ddns.lastError || worker.ddns.lastSyncedAt || ''"
              :variant="worker.ddns.lastError ? 'danger' : 'info'"
              class="font-mono"
              data-testid="worker-ddns-badge"
              size="2xs"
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
            </Badge>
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
                class="inline-flex h-8 px-2.5 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-card-inner text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors cursor-pointer"
                data-testid="host-quick-bind-dns-btn"
                type="button"
                @click="emit('quick-bind-dns')"
              >
                <Globe class="h-3.5 w-3.5" />
                <span class="hidden md:inline">{{ t('agents.telemetry.quickBindDns') }}</span>
              </button>
              <button
                class="inline-flex h-8 px-2.5 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-card-inner text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
                type="button"
                @click="emit('logs')"
              >
                <Terminal class="h-3.5 w-3.5" />
                {{ t('agents.telemetry.viewLogs') }}
              </button>
              <MoreActionsMenu
                :aria-label="t('agents.telemetry.moreActionsAria')"
                menu-width-class="w-44"
                trigger-class="h-8 w-8 border-line bg-card-inner"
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
            <template v-if="appliedConfigHashShort || targetConfigHashShort">
              <span class="hidden sm:inline text-fg-subtle">·</span>
              <span
                :title="
                  t('agents.telemetry.configHashTitle', {
                    applied: appliedConfigHashShort || '-',
                    target: targetConfigHashShort || '-',
                  })
                "
                class="rounded-sm bg-inset/70 border border-line/70 px-1.5 py-0.5 sm:bg-transparent sm:border-0 sm:p-0"
                data-testid="worker-config-fingerprint"
              >
                {{
                  t('agents.telemetry.configFingerprint', {
                    hash: appliedConfigHashShort || targetConfigHashShort,
                  })
                }}
              </span>
            </template>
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

    <div v-if="worker.metrics || hasStatusCallouts" class="bezel-card-inner bezel-sections overflow-hidden">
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
            <!-- Network Throughput / 24h Traffic (Left 7 cols) -->
            <div class="lg:col-span-7 p-3.5 sm:p-4 flex flex-col justify-between gap-3 min-w-0">
              <div class="flex flex-wrap items-start justify-between gap-2">
                <div>
                  <div class="inline-flex items-center gap-1.5 font-medium text-fg">
                    <ArrowDownUp v-if="netChartMode === 'traffic24h'" class="h-3.5 w-3.5 text-fg-subtle" />
                    <Activity v-else class="h-3.5 w-3.5 text-fg-subtle" />
                    {{
                      netChartMode === 'traffic24h'
                        ? t('agents.telemetry.trafficTitle')
                        : t('agents.telemetry.realtimeSpeed')
                    }}
                  </div>
                  <div class="text-[11px] font-mono text-fg-subtle mt-0.5 tabular-nums">
                    <template v-if="netChartMode === 'traffic24h'">
                      {{
                        t('agents.telemetry.trafficTotal', {
                          total: formatBytes(trafficStats.totalUp + trafficStats.totalDown),
                        })
                      }}
                    </template>
                    <template v-else>
                      {{ t('agents.telemetry.speedPeak', { peak: formatRate(netPeak) }) }}
                    </template>
                  </div>
                </div>

                <div class="flex flex-wrap items-center gap-2.5 text-[11px] font-mono tabular-nums">
                  <template v-if="netChartMode === 'traffic24h'">
                    <span class="inline-flex items-center gap-1.5 text-fg-muted">
                      <span class="h-2 w-2 rounded-full bg-emerald-500" />
                      {{ t('agents.telemetry.download') }}
                    </span>
                    <span class="inline-flex items-center gap-1.5 text-fg-muted">
                      <span class="h-2 w-2 rounded-full bg-sky-500" />
                      {{ t('agents.telemetry.upload') }}
                    </span>
                  </template>
                  <template v-else>
                    <span class="inline-flex items-center gap-1.5 text-fg">
                      <span class="h-2 w-2 rounded-full bg-primary-500" />
                      <span class="inline-flex items-center gap-1 leading-none text-fg-muted">
                        <ArrowUp aria-hidden="true" class="h-3 w-3 shrink-0" />
                        <span>{{ t('agents.telemetry.upload') }}</span>
                      </span>
                      <span class="font-semibold">{{ formatRate(worker.metrics.txBytesPerSec) }}</span>
                    </span>
                    <span class="inline-flex items-center gap-1.5 text-fg">
                      <span class="h-2 w-2 rounded-full bg-sky-500" />
                      <span class="inline-flex items-center gap-1 leading-none text-fg-muted">
                        <ArrowDown aria-hidden="true" class="h-3 w-3 shrink-0" />
                        <span>{{ t('agents.telemetry.download') }}</span>
                      </span>
                      <span class="font-semibold">{{ formatRate(worker.metrics.rxBytesPerSec) }}</span>
                    </span>
                  </template>

                  <SegmentedControl
                    :model-value="netChartMode"
                    :options="netChartModeOptions"
                    class="font-sans"
                    data-testid="telemetry-net-mode-switch"
                    item-class="px-2 text-[11px]"
                    size="sm"
                    @update:model-value="
                      (val) => {
                        if (val === 'speed' || val === 'traffic24h') netChartMode = val;
                      }
                    "
                  />
                </div>
              </div>

              <template v-if="netChartMode === 'traffic24h'">
                <div
                  v-if="!trafficLoaded && trafficStats.buckets.length === 0"
                  class="flex min-h-[118px] items-center justify-center gap-2 text-fg-muted"
                  data-testid="telemetry-traffic-loading"
                >
                  <Loader2 class="h-3.5 w-3.5 animate-spin shrink-0" />
                  <span>{{ t('agents.telemetry.loadingTraffic') }}</span>
                </div>

                <div
                  v-else-if="trafficStats.buckets.length === 0"
                  class="flex min-h-[118px] items-center justify-center text-center text-fg-muted"
                  data-testid="telemetry-traffic-empty"
                >
                  {{ t('agents.telemetry.emptyTraffic') }}
                </div>

                <div v-else class="space-y-1.5" data-testid="telemetry-traffic-chart">
                  <MetricsSparkChart
                    :format-time="formatTrafficTime"
                    :format-value="formatTrafficBytes"
                    :height="118"
                    :min-ceiling="1024"
                    :series="trafficSeries"
                    :show-grid="true"
                    :timestamps="trafficTimestamps"
                  />
                  <div class="flex items-center justify-between text-[10px] font-mono text-fg-subtle">
                    <span v-for="(lbl, idx) in trafficAxisLabels" :key="idx">{{ lbl }}</span>
                  </div>
                </div>

                <div class="grid grid-cols-3 gap-2 pt-2.5 border-t border-line-subtle font-mono tabular-nums">
                  <div class="min-w-0">
                    <div class="text-[10px] font-sans text-fg-subtle">{{ t('agents.telemetry.traffic24hTotal') }}</div>
                    <div class="text-xs font-semibold text-fg truncate mt-0.5">
                      {{ formatFixedBytes(trafficStats.totalUp + trafficStats.totalDown, 2) }}
                    </div>
                  </div>
                  <div class="min-w-0 border-l border-line-subtle pl-2.5">
                    <div class="text-[10px] font-sans text-fg-subtle">{{ t('agents.telemetry.traffic24hDown') }}</div>
                    <div class="text-xs font-semibold text-fg truncate mt-0.5">
                      {{ formatFixedBytes(trafficStats.totalDown, 2) }}
                    </div>
                  </div>
                  <div class="min-w-0 border-l border-line-subtle pl-2.5">
                    <div class="text-[10px] font-sans text-fg-subtle">{{ t('agents.telemetry.traffic24hUp') }}</div>
                    <div class="text-xs font-semibold text-fg truncate mt-0.5">
                      {{ formatFixedBytes(trafficStats.totalUp, 2) }}
                    </div>
                  </div>
                </div>
              </template>

              <template v-else>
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
                    <TrafficPair
                      :down="formatRate(rxAvg)"
                      :up="formatRate(txAvg)"
                      class="mt-0.5 text-[11px] font-medium text-fg"
                      density="compact"
                    />
                  </div>
                </div>
              </template>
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

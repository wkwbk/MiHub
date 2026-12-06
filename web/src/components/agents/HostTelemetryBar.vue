<script setup lang="ts">
import {
  ChevronRight,
  Code2,
  Download,
  Pencil,
  RefreshCw,
  RotateCcw,
  Terminal,
  Trash2,
} from '@lucide/vue';
import { formatBytes, formatDuration } from '@/core/utils/format-utils.js';
import { useI18n } from '@/i18n/index.js';
import MoreActionsMenu from '@/components/shared/MoreActionsMenu.vue';
import {
  formatCoreVersion,
  formatPublicHost,
  formatRate,
  getDiskPercent,
  getMemPercent,
  getSwapPercent,
} from './constants.js';
import type { WorkerInfo } from './types.js';

defineProps<{
  worker: WorkerInfo;
  commandBusy: boolean;
  hideIp: boolean;
}>();

const emit = defineEmits<{
  restart: [action: 'restart_xray' | 'restart_singbox'];
  upgrade: [];
  logs: [];
  preview: [];
  netdiag: [];
  delete: [];
  'edit-dial': [];
  reconnect: [];
}>();

const { t } = useI18n();

function xrayStatusText(worker: WorkerInfo): string {
  if (worker.dryRun) return 'Dry-Run';
  const ver = formatCoreVersion(worker.xrayVersion);
  if (worker.xrayRunning) return ver || t('agents.telemetry.running');
  if (worker.xrayInstalled) return ver ? t('agents.telemetry.notRunningWithVer', { ver }) : t('agents.telemetry.notRunning');
  return t('agents.telemetry.notInstalled');
}

function singboxStatusText(worker: WorkerInfo): string {
  if (worker.dryRun) return 'Dry-Run';
  const ver = formatCoreVersion(worker.singboxVersion);
  if (worker.singboxRunning) return ver || t('agents.telemetry.running');
  if (worker.singboxInstalled) return ver ? t('agents.telemetry.standbyWithVer', { ver }) : t('agents.telemetry.standby');
  return t('agents.telemetry.notInstalled');
}
</script>

<template>
  <section class="rounded-md border border-line bg-surface card-shadow p-4 space-y-4">
    <!-- Clean Header: Row 1 Identity + Controls, Row 2 Metadata Strip -->
    <div class="space-y-1.5">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <!-- Host identity & key badges -->
        <div class="flex flex-wrap items-center gap-2 min-w-0">
          <span
            class="h-2 w-2 rounded-full shrink-0"
            :class="worker.online ? 'bg-emerald-500' : 'bg-fg-subtle'"
            :title="worker.online ? t('agents.telemetry.online') : t('agents.telemetry.offline')"
          />
          <h2 class="text-base font-semibold text-fg leading-tight">
            {{ worker.name }}
          </h2>
          <span class="px-1.5 py-0.5 rounded bg-inset border border-line text-[10px] font-mono text-fg-muted">
            {{ worker.region || 'AUTO' }}
          </span>
          <span
            v-if="worker.connectionMode === 'dial'"
            class="px-1.5 py-0.5 rounded bg-inset border border-line text-[10px] font-mono text-fg-muted"
            :title="worker.dialEndpoint || ''"
          >
            {{ t('agents.telemetry.modeDial') }}
          </span>
          <span
            v-if="worker.wsConnected"
            class="px-1.5 py-0.5 rounded border border-status-success-border bg-status-success-bg text-[10px] font-mono text-status-success"
            :title="t('agents.telemetry.wsConnectedTip')"
          >
            WSS
          </span>
          <span
            v-if="worker.appliedVersion !== worker.configVersion"
            class="px-1.5 py-0.5 rounded border border-status-warning-border bg-status-warning-bg text-[10px] font-mono text-status-warning"
          >
            {{ t('agents.telemetry.configSyncing', { applied: worker.appliedVersion, target: worker.configVersion }) }}
          </span>
          <span
            v-if="worker.online && (worker.onlineUsersCount || 0) > 0"
            class="inline-flex items-center gap-1 px-1.5 py-0.5 rounded border border-status-success-border bg-status-success-bg text-[10px] font-mono text-status-success"
          >
            <span class="h-1.5 w-1.5 rounded-full bg-emerald-500 animate-pulse" />
            {{ t('agents.telemetry.onlineUsers', { count: worker.onlineUsersCount }) }}
          </span>
          <span
            v-if="worker.certs && worker.certs.length > 0"
            class="px-1.5 py-0.5 rounded border border-status-success-border bg-status-success-bg text-[10px] font-mono text-status-success"
            :title="worker.certs.map((c) => `${c.domain} (${c.daysLeft}d)`).join(', ')"
          >
            TLS {{ worker.certs.length }}
          </span>
        </div>

        <!-- Compact Action Bar -->
        <div class="flex items-center gap-1.5 shrink-0">
          <button
            type="button"
            class="inline-flex h-8 px-2.5 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
            @click="emit('logs')"
          >
            <Terminal class="h-3.5 w-3.5" />
            {{ t('agents.telemetry.viewLogs') }}
          </button>
          <MoreActionsMenu
            trigger-class="h-8 w-8 border-line"
            menu-width-class="w-44"
            :aria-label="t('agents.telemetry.moreActionsAria')"
          >
            <template #menu="{ close }">
              <button
                type="button"
                class="more-menu-item"
                :disabled="!worker.online || commandBusy"
                @click="
                  close();
                  emit('restart', 'restart_xray');
                "
              >
                <RotateCcw />
                {{ t('agents.telemetry.restartXray') }}
              </button>
              <button
                v-if="worker.singboxRunning || worker.singboxInstalled"
                type="button"
                class="more-menu-item"
                :disabled="!worker.online || commandBusy"
                @click="
                  close();
                  emit('restart', 'restart_singbox');
                "
              >
                <RotateCcw />
                {{ t('agents.telemetry.restartSingbox') }}
              </button>
              <button
                type="button"
                class="more-menu-item"
                :disabled="!worker.online || commandBusy"
                @click="
                  close();
                  emit('upgrade');
                "
              >
                <Download />
                {{ t('agents.telemetry.upgradeMaintenance') }}
              </button>
              <button
                type="button"
                class="more-menu-item"
                @click="
                  close();
                  emit('preview');
                "
              >
                <Code2 />
                {{ t('agents.telemetry.previewConfig') }}
              </button>
              <template v-if="worker.connectionMode === 'dial'">
                <div class="more-menu-separator" />
                <button
                  type="button"
                  class="more-menu-item"
                  :disabled="commandBusy"
                  @click="
                    close();
                    emit('reconnect');
                  "
                >
                  <RefreshCw />
                  {{ t('agents.telemetry.reconnectNow') }}
                </button>
                <button
                  type="button"
                  class="more-menu-item"
                  :disabled="commandBusy"
                  @click="
                    close();
                    emit('edit-dial');
                  "
                >
                  <Pencil />
                  {{ t('agents.telemetry.editConnection') }}
                </button>
              </template>
              <template v-if="!worker.online">
                <div class="more-menu-separator" />
                <button
                  type="button"
                  class="more-menu-item more-menu-item-destructive"
                  :disabled="commandBusy"
                  @click="
                    close();
                    emit('delete');
                  "
                >
                  <Trash2 />
                  {{ t('agents.telemetry.removeHost') }}
                </button>
              </template>
            </template>
          </MoreActionsMenu>
        </div>
      </div>

      <!-- Row 2: Calm dot-separated metadata & core status -->
      <div class="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-fg-muted font-mono">
        <span>{{ formatPublicHost(worker.publicHost, hideIp) }}</span>
        <span class="text-fg-subtle">·</span>
        <span>{{ worker.os }}/{{ worker.arch }}</span>
        <template v-if="worker.version">
          <span class="text-fg-subtle">·</span>
          <span>Agent v{{ worker.version.replace(/^v/i, '') }}</span>
        </template>
        <span class="text-fg-subtle">·</span>
        <span :title="t('agents.telemetry.versionTitle', { applied: worker.appliedVersion, target: worker.configVersion })">
          {{ t('agents.telemetry.configVersion', { applied: worker.appliedVersion }) }}
        </span>
        <span class="text-fg-subtle">·</span>
        <span class="inline-flex items-center gap-1" :title="worker.xrayVersion || ''">
          <span
            class="h-1.5 w-1.5 rounded-full"
            :class="worker.xrayRunning && !worker.dryRun ? 'bg-emerald-500' : 'bg-fg-subtle'"
          />
          <span>Xray {{ xrayStatusText(worker) }}</span>
        </span>
        <span class="text-fg-subtle">·</span>
        <span class="inline-flex items-center gap-1" :title="worker.singboxVersion || ''">
          <span
            class="h-1.5 w-1.5 rounded-full"
            :class="worker.singboxRunning && !worker.dryRun ? 'bg-emerald-500' : 'bg-fg-subtle'"
          />
          <span>sing-box {{ singboxStatusText(worker) }}</span>
        </span>
      </div>
    </div>

    <!-- 6-Card Telemetry Grid -->
    <div
      v-if="worker.metrics"
      class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-3 pt-3.5 border-t border-line/70 text-xs"
    >
      <div class="rounded-md border border-line bg-inset/50 px-3.5 py-3 flex flex-col justify-between gap-2 min-w-0">
        <div class="flex items-center justify-between gap-2 whitespace-nowrap">
          <span class="text-fg-muted shrink-0">{{ t('agents.telemetry.cpuLoad') }}</span>
          <span class="font-mono font-semibold text-fg tabular-nums">{{ worker.metrics.cpuPercent.toFixed(1) }}%</span>
        </div>
        <div class="h-1.5 w-full rounded-full bg-line overflow-hidden">
          <div
            class="h-full rounded-full transition-all"
            :class="worker.metrics.cpuPercent >= 85 ? 'bg-rose-500' : 'bg-emerald-500'"
            :style="{ width: `${Math.min(100, worker.metrics.cpuPercent)}%` }"
          />
        </div>
        <div class="text-[11px] font-mono text-fg-muted">
          {{ worker.metrics.cpuPercent >= 85 ? t('agents.telemetry.highLoadWarning') : t('agents.telemetry.realtimeLoad') }}
        </div>
      </div>

      <div
        class="rounded-md border border-line bg-inset/50 px-3.5 py-3 flex flex-col justify-between gap-2 min-w-0"
        :title="
          worker.metrics.swapTotalBytes && worker.metrics.swapTotalBytes > 0
            ? `Swap: ${formatBytes(worker.metrics.swapUsedBytes || 0, 1)} / ${formatBytes(worker.metrics.swapTotalBytes, 1)}`
            : ''
        "
      >
        <div class="flex items-center justify-between gap-2 whitespace-nowrap">
          <span class="text-fg-muted shrink-0">{{ t('agents.telemetry.memUsage') }}</span>
          <span class="font-mono font-semibold text-fg tabular-nums">{{ getMemPercent(worker.metrics) }}%</span>
        </div>
        <div class="h-1.5 w-full rounded-full bg-line overflow-hidden">
          <div
            class="h-full rounded-full bg-sky-500 transition-all"
            :style="{ width: `${getMemPercent(worker.metrics)}%` }"
          />
        </div>
        <div class="text-[11px] font-mono text-fg-muted tabular-nums">
          {{ formatBytes(worker.metrics.memUsedBytes, 1) }} / {{ formatBytes(worker.metrics.memTotalBytes, 1) }}
          <template v-if="worker.metrics.swapTotalBytes && worker.metrics.swapTotalBytes > 0">
            · Swap {{ getSwapPercent(worker.metrics) }}%
          </template>
        </div>
      </div>

      <div class="rounded-md border border-line bg-inset/50 px-3.5 py-3 flex flex-col justify-between gap-2 min-w-0">
        <div class="flex items-center justify-between gap-2 whitespace-nowrap">
          <span class="text-fg-muted shrink-0">{{ t('agents.telemetry.diskUsage') }}</span>
          <span class="font-mono font-semibold text-fg tabular-nums">
            {{ worker.metrics.diskTotalBytes && worker.metrics.diskTotalBytes > 0 ? `${getDiskPercent(worker.metrics)}%` : '-' }}
          </span>
        </div>
        <div class="h-1.5 w-full rounded-full bg-line overflow-hidden">
          <div
            v-if="worker.metrics.diskTotalBytes && worker.metrics.diskTotalBytes > 0"
            class="h-full rounded-full transition-all"
            :class="
              getDiskPercent(worker.metrics) >= 85
                ? 'bg-rose-500'
                : getDiskPercent(worker.metrics) >= 70
                  ? 'bg-amber-500'
                  : 'bg-emerald-500'
            "
            :style="{ width: `${getDiskPercent(worker.metrics)}%` }"
          />
        </div>
        <div class="text-[11px] font-mono text-fg-muted tabular-nums">
          {{
            worker.metrics.diskTotalBytes && worker.metrics.diskTotalBytes > 0
              ? `${formatBytes(worker.metrics.diskUsedBytes || 0, 1)} / ${formatBytes(worker.metrics.diskTotalBytes, 1)}`
              : t('agents.telemetry.notCollected')
          }}
        </div>
      </div>

      <div class="rounded-md border border-line bg-inset/50 px-3.5 py-3 flex flex-col justify-between gap-1.5 min-w-0">
        <span class="text-fg-muted whitespace-nowrap">{{ t('agents.telemetry.realtimeSpeed') }}</span>
        <div class="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs font-mono font-medium text-fg tabular-nums">
          <span>↓ {{ formatRate(worker.metrics.rxBytesPerSec) }}</span>
          <span class="text-fg-muted">↑ {{ formatRate(worker.metrics.txBytesPerSec) }}</span>
        </div>
      </div>

      <div class="rounded-md border border-line bg-inset/50 px-3.5 py-3 flex flex-col justify-between gap-1.5 min-w-0">
        <span class="text-fg-muted whitespace-nowrap">{{ t('agents.telemetry.activeConns') }}</span>
        <div class="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs font-mono font-medium text-fg tabular-nums">
          <span>TCP {{ worker.metrics.tcpConnections ?? 0 }}</span>
          <span class="text-fg-muted">UDP {{ worker.metrics.udpConnections ?? 0 }}</span>
        </div>
      </div>

      <div class="rounded-md border border-line bg-inset/50 px-3.5 py-3 flex flex-col justify-between gap-1.5 min-w-0">
        <span class="text-fg-muted whitespace-nowrap">{{ t('agents.telemetry.uptime') }}</span>
        <span class="font-mono font-medium text-fg tabular-nums">
          {{ worker.metrics.uptimeSec ? formatDuration(worker.metrics.uptimeSec) : '-' }}
        </span>
      </div>
    </div>

    <!-- Unified Clickable 3-Carrier Route & 24h Traffic Bar -->
    <button
      type="button"
      class="w-full rounded-md border border-line bg-inset/40 hover:bg-hover/50 px-3.5 py-2 flex flex-wrap items-center justify-between gap-2 text-xs transition-colors text-left"
      @click="emit('netdiag')"
    >
      <div
        v-if="worker.netDiag?.results && worker.netDiag.results.length > 0"
        class="flex flex-wrap items-center gap-x-3 gap-y-1 font-mono text-[11px] min-w-0"
      >
        <span class="font-sans text-fg-muted shrink-0">{{ t('agents.telemetry.threeNetRoute') }}</span>
        <span
          v-for="item in worker.netDiag.results"
          :key="item.carrier + item.name"
          class="inline-flex items-center gap-1"
          :title="`${t('agents.telemetry.lossTitle', { name: item.name, target: item.target, loss: item.lossPct })}${item.error ? ` · ${item.error}` : ''}`"
        >
          <span class="font-semibold text-fg uppercase">{{ item.carrier }}</span>
          <template v-if="!item.error && item.avgMs > 0">
            <span class="text-fg">{{ Math.round(item.avgMs) }}ms</span>
            <span v-if="item.route" class="text-fg-muted">({{ item.route }})</span>
          </template>
          <span v-else class="text-status-danger">{{ t('agents.telemetry.timeout') }}</span>
        </span>
      </div>
      <div v-else class="flex items-center gap-2 text-[11px] text-fg-muted min-w-0">
        <span>{{ t('agents.telemetry.routeAndTrafficTitle') }}</span>
        <span class="text-fg-subtle">·</span>
        <span class="text-fg-subtle">{{ t('agents.telemetry.notTested') }}</span>
      </div>
      <span class="inline-flex items-center gap-0.5 text-[11px] text-fg-muted shrink-0">
        {{ worker.netDiag?.results && worker.netDiag.results.length > 0 ? t('agents.telemetry.routeAndTrafficAction') : t('agents.telemetry.testNow') }}
        <ChevronRight class="h-3.5 w-3.5" />
      </span>
    </button>

    <!-- Error / Failed Command Callouts Only -->
    <div
      v-if="!worker.online && worker.connectionMode === 'dial' && worker.dialLastError"
      class="callout-danger flex items-center justify-between gap-2"
    >
      <span class="truncate font-mono" :title="worker.dialLastError">{{ t('agents.telemetry.dialError', { err: worker.dialLastError }) }}</span>
      <button
        type="button"
        class="inline-flex h-7 px-2.5 shrink-0 items-center justify-center rounded-md border border-status-danger-border bg-transparent text-xs font-medium text-status-danger hover:bg-status-danger-bg transition-colors"
        @click="emit('reconnect')"
      >
        {{ t('agents.telemetry.reconnectNow') }}
      </button>
    </div>

    <div
      v-if="worker.lastError"
      class="callout-danger flex items-center justify-between gap-2"
    >
      <span class="truncate font-mono" :title="worker.lastError">{{ t('agents.telemetry.lastError', { err: worker.lastError }) }}</span>
      <button
        type="button"
        class="inline-flex h-7 px-2.5 shrink-0 items-center justify-center rounded-md border border-status-danger-border bg-transparent text-xs font-medium text-status-danger hover:bg-status-danger-bg transition-colors"
        @click="emit('logs')"
      >
        {{ t('agents.telemetry.viewLogs') }}
      </button>
    </div>

    <div
      v-if="worker.lastCommandResult && !worker.lastCommandResult.ok"
      class="callout-danger flex items-center justify-between gap-2"
    >
      <span class="truncate font-mono" :title="worker.lastCommandResult.message || ''">
        {{
          t('agents.telemetry.commandFailed', {
            action: worker.lastCommandResult.action,
            msg: worker.lastCommandResult.message || t('agents.telemetry.execError'),
          })
        }}
      </span>
      <button
        type="button"
        class="inline-flex h-7 px-2.5 shrink-0 items-center justify-center rounded-md border border-status-danger-border bg-transparent text-xs font-medium text-status-danger hover:bg-status-danger-bg transition-colors"
        @click="emit('logs')"
      >
        {{ t('agents.telemetry.viewLogs') }}
      </button>
    </div>
  </section>
</template>

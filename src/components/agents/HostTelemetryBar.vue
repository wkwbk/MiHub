<script setup lang="ts">
import {
  ChevronRight,
  Code2,
  Download,
  RotateCcw,
  Terminal,
  Trash2,
} from '@lucide/vue';
import { formatBytes, formatDuration } from '@/core/utils/format-utils.js';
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
}>();

function xrayStatusText(worker: WorkerInfo): string {
  if (worker.dryRun) return 'Dry-Run';
  const ver = formatCoreVersion(worker.xrayVersion);
  if (worker.xrayRunning) return ver || '运行中';
  if (worker.xrayInstalled) return ver ? `${ver} (未运行)` : '未运行';
  return '未安装';
}

function singboxStatusText(worker: WorkerInfo): string {
  if (worker.dryRun) return 'Dry-Run';
  const ver = formatCoreVersion(worker.singboxVersion);
  if (worker.singboxRunning) return ver || '运行中';
  if (worker.singboxInstalled) return ver ? `${ver} (待命)` : '待命';
  return '未安装';
}
</script>

<template>
  <section class="rounded-md border border-line bg-surface p-4 space-y-4 shadow-none">
    <!-- Clean Header: Row 1 Identity + Controls, Row 2 Metadata Strip -->
    <div class="space-y-1.5">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <!-- Host identity & key badges -->
        <div class="flex flex-wrap items-center gap-2 min-w-0">
          <span
            class="h-2 w-2 rounded-full shrink-0"
            :class="worker.online ? 'bg-emerald-500' : 'bg-fg-subtle'"
            :title="worker.online ? '在线' : '离线'"
          />
          <h2 class="text-base font-semibold text-fg leading-tight">
            {{ worker.name }}
          </h2>
          <span class="px-1.5 py-0.5 rounded bg-inset border border-line text-[10px] font-mono text-fg-muted">
            {{ worker.region || 'AUTO' }}
          </span>
          <span
            v-if="worker.appliedVersion !== worker.configVersion"
            class="px-1.5 py-0.5 rounded border border-status-warning-border bg-status-warning-bg text-[10px] font-mono text-status-warning"
          >
            配置同步中 v{{ worker.appliedVersion }}/v{{ worker.configVersion }}
          </span>
          <span
            v-if="worker.online && (worker.onlineUsersCount || 0) > 0"
            class="inline-flex items-center gap-1 px-1.5 py-0.5 rounded border border-status-success-border bg-status-success-bg text-[10px] font-mono text-status-success"
          >
            <span class="h-1.5 w-1.5 rounded-full bg-emerald-500 animate-pulse" />
            在线 {{ worker.onlineUsersCount }}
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
            查看日志
          </button>
          <MoreActionsMenu
            trigger-class="h-8 w-8 border-line"
            menu-width-class="w-40"
            aria-label="主机更多操作"
          >
            <template #menu="{ close }">
              <button
                type="button"
                class="w-full px-3 py-2 rounded text-left text-xs flex items-center gap-2 text-fg-muted hover:bg-hover hover:text-fg transition-colors disabled:opacity-40"
                :disabled="!worker.online || commandBusy"
                @click="
                  close();
                  emit('restart', 'restart_xray');
                "
              >
                <RotateCcw class="h-3.5 w-3.5 shrink-0" />
                重启 Xray
              </button>
              <button
                v-if="worker.singboxRunning || worker.singboxInstalled"
                type="button"
                class="w-full px-3 py-2 rounded text-left text-xs flex items-center gap-2 text-fg-muted hover:bg-hover hover:text-fg transition-colors disabled:opacity-40"
                :disabled="!worker.online || commandBusy"
                @click="
                  close();
                  emit('restart', 'restart_singbox');
                "
              >
                <RotateCcw class="h-3.5 w-3.5 shrink-0" />
                重启 sing-box
              </button>
              <button
                type="button"
                class="w-full px-3 py-2 rounded text-left text-xs flex items-center gap-2 text-fg-muted hover:bg-hover hover:text-fg transition-colors disabled:opacity-40"
                :disabled="!worker.online || commandBusy"
                @click="
                  close();
                  emit('upgrade');
                "
              >
                <Download class="h-3.5 w-3.5 shrink-0" />
                升级维护
              </button>
              <button
                type="button"
                class="w-full px-3 py-2 rounded text-left text-xs flex items-center gap-2 text-fg-muted hover:bg-hover hover:text-fg transition-colors"
                @click="
                  close();
                  emit('preview');
                "
              >
                <Code2 class="h-3.5 w-3.5 shrink-0" />
                预览配置
              </button>
              <template v-if="!worker.online">
                <div class="my-1 border-t border-line" />
                <button
                  type="button"
                  class="w-full px-3 py-2 rounded text-left text-xs flex items-center gap-2 text-status-danger hover:bg-status-danger-bg transition-colors disabled:opacity-40"
                  :disabled="commandBusy"
                  @click="
                    close();
                    emit('delete');
                  "
                >
                  <Trash2 class="h-3.5 w-3.5 shrink-0" />
                  移除主机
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
        <span :title="`已应用 v${worker.appliedVersion} / 目标 v${worker.configVersion}`">
          配置 v{{ worker.appliedVersion }}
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
          <span class="text-fg-muted shrink-0">CPU 负载</span>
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
          {{ worker.metrics.cpuPercent >= 85 ? '高负载预警' : '实时系统负载' }}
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
          <span class="text-fg-muted shrink-0">内存占用</span>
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
          <span class="text-fg-muted shrink-0">磁盘占用</span>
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
              : '未采集'
          }}
        </div>
      </div>

      <div class="rounded-md border border-line bg-inset/50 px-3.5 py-3 flex flex-col justify-between gap-1.5 min-w-0">
        <span class="text-fg-muted whitespace-nowrap">实时网速</span>
        <div class="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs font-mono font-medium text-fg tabular-nums">
          <span>↓ {{ formatRate(worker.metrics.rxBytesPerSec) }}</span>
          <span class="text-fg-muted">↑ {{ formatRate(worker.metrics.txBytesPerSec) }}</span>
        </div>
      </div>

      <div class="rounded-md border border-line bg-inset/50 px-3.5 py-3 flex flex-col justify-between gap-1.5 min-w-0">
        <span class="text-fg-muted whitespace-nowrap">活跃连接 (TCP / UDP)</span>
        <div class="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs font-mono font-medium text-fg tabular-nums">
          <span>TCP {{ worker.metrics.tcpConnections ?? 0 }}</span>
          <span class="text-fg-muted">UDP {{ worker.metrics.udpConnections ?? 0 }}</span>
        </div>
      </div>

      <div class="rounded-md border border-line bg-inset/50 px-3.5 py-3 flex flex-col justify-between gap-1.5 min-w-0">
        <span class="text-fg-muted whitespace-nowrap">主机运行时长</span>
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
        <span class="font-sans text-fg-muted shrink-0">三网回程</span>
        <span
          v-for="item in worker.netDiag.results"
          :key="item.carrier + item.name"
          class="inline-flex items-center gap-1"
          :title="`${item.name} (${item.target}) · 丢包 ${item.lossPct}%${item.error ? ` · ${item.error}` : ''}`"
        >
          <span class="font-semibold text-fg uppercase">{{ item.carrier }}</span>
          <template v-if="!item.error && item.avgMs > 0">
            <span class="text-fg">{{ Math.round(item.avgMs) }}ms</span>
            <span v-if="item.route" class="text-fg-muted">({{ item.route }})</span>
          </template>
          <span v-else class="text-status-danger">超时</span>
        </span>
      </div>
      <div v-else class="flex items-center gap-2 text-[11px] text-fg-muted min-w-0">
        <span>线路回程与 24h 流量</span>
        <span class="text-fg-subtle">·</span>
        <span class="text-fg-subtle">暂未检测</span>
      </div>
      <span class="inline-flex items-center gap-0.5 text-[11px] text-fg-muted shrink-0">
        {{ worker.netDiag?.results && worker.netDiag.results.length > 0 ? '线路 / 流量' : '立即检测' }}
        <ChevronRight class="h-3.5 w-3.5" />
      </span>
    </button>

    <!-- Error / Failed Command Callouts Only -->
    <div
      v-if="worker.lastError"
      class="callout-danger flex items-center justify-between gap-2"
    >
      <span class="truncate font-mono" :title="worker.lastError">最近异常: {{ worker.lastError }}</span>
      <button
        type="button"
        class="inline-flex h-7 px-2.5 shrink-0 items-center justify-center rounded-md border border-status-danger-border bg-transparent text-xs font-medium text-status-danger hover:bg-status-danger-bg transition-colors"
        @click="emit('logs')"
      >
        查看日志
      </button>
    </div>

    <div
      v-if="worker.lastCommandResult && !worker.lastCommandResult.ok"
      class="callout-danger flex items-center justify-between gap-2"
    >
      <span class="truncate font-mono" :title="worker.lastCommandResult.message || ''">
        指令失败 [{{ worker.lastCommandResult.action }}]: {{ worker.lastCommandResult.message || '执行异常' }}
      </span>
      <button
        type="button"
        class="inline-flex h-7 px-2.5 shrink-0 items-center justify-center rounded-md border border-status-danger-border bg-transparent text-xs font-medium text-status-danger hover:bg-status-danger-bg transition-colors"
        @click="emit('logs')"
      >
        查看日志
      </button>
    </div>
  </section>
</template>

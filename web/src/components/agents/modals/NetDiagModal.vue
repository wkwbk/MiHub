<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { ChevronDown, ChevronRight, Loader2, RefreshCw } from '@lucide/vue';
import { request } from '@/lib/http.js';
import { formatBytes } from '@/core/utils/format-utils.js';
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import type {
  NetDiagHistoryPoint,
  NetDiagReport,
  TrafficBucket,
  WorkerInfo,
} from '../types.js';

const props = defineProps<{
  show: boolean;
  worker: WorkerInfo | null;
}>();

const emit = defineEmits<{
  'update:show': [value: boolean];
  flash: [message: string, isError?: boolean];
}>();

const loading = ref(false);
const hasLoaded = ref(false);
const runningTest = ref(false);
const latest = ref<NetDiagReport | null>(null);
const history = ref<NetDiagHistoryPoint[]>([]);
const trafficHistory = ref<TrafficBucket[]>([]);
const expandedCarrier = ref<Record<string, boolean>>({});
let fetchSeq = 0;

async function fetchNetDiag(seq?: number) {
  if (!props.worker) return;
  const activeSeq = typeof seq === 'number' ? seq : ++fetchSeq;
  loading.value = true;
  try {
    const res = await request<{
      success: boolean;
      latest?: NetDiagReport | null;
      history?: NetDiagHistoryPoint[];
      trafficHistory?: TrafficBucket[];
      error?: string;
    }>(`/api/agent/workers/${encodeURIComponent(props.worker.id)}/netdiag`);
    if (activeSeq !== fetchSeq) return;
    if (res.success) {
      latest.value = res.latest || null;
      history.value = Array.isArray(res.history) ? res.history : [];
      trafficHistory.value = Array.isArray(res.trafficHistory) ? res.trafficHistory : [];
    } else {
      emit('flash', res.error || '加载线路诊断与流量统计失败', true);
    }
  } catch (err) {
    if (activeSeq === fetchSeq) {
      emit('flash', err instanceof Error ? err.message : String(err), true);
    }
  } finally {
    if (activeSeq === fetchSeq) {
      hasLoaded.value = true;
      loading.value = false;
    }
  }
}

async function triggerNetDiag() {
  if (!props.worker || runningTest.value) return;
  runningTest.value = true;
  try {
    const res = await request<{ success: boolean; error?: string }>(
      `/api/agent/workers/${encodeURIComponent(props.worker.id)}/command`,
      { method: 'POST', body: JSON.stringify({ action: 'run_netdiag' }) },
    );
    if (!res.success) {
      emit('flash', res.error || '下发三网检测指令失败', true);
      return;
    }
    emit('flash', `已向 ${props.worker.name} 下发「三网延迟与回程检测」，约 5~10 秒后刷新结果`);
    setTimeout(() => {
      if (props.show) void fetchNetDiag();
    }, 6500);
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    runningTest.value = false;
  }
}

watch(
  () => [props.show, props.worker?.id] as const,
  ([open, workerId]) => {
    if (open && workerId) {
      expandedCarrier.value = {};
      latest.value = null;
      history.value = [];
      trafficHistory.value = [];
      hasLoaded.value = false;
      loading.value = true;
      void fetchNetDiag(++fetchSeq);
    } else {
      fetchSeq += 1;
      loading.value = false;
      hasLoaded.value = Boolean(open && !workerId);
      latest.value = null;
      history.value = [];
      trafficHistory.value = [];
      expandedCarrier.value = {};
    }
  },
  { immediate: true },
);

const carrierSeries = computed(() => {
  const keys = ['CT', 'CU', 'CM'];
  const colors: Record<string, string> = {
    CT: '#10b981',
    CU: '#3b82f6',
    CM: '#f59e0b',
  };
  const points = history.value.slice(-24);
  if (points.length < 2) return null;

  let maxMs = 50;
  for (const p of points) {
    for (const k of keys) {
      const v = Number(p.latencies?.[k] || 0);
      if (v > maxMs) maxMs = v;
    }
  }
  maxMs = Math.ceil(maxMs / 25) * 25;

  const width = 460;
  const height = 110;
  const padX = 12;
  const padY = 12;
  const usableW = width - padX * 2;
  const usableH = height - padY * 2;

  const lines = keys
    .map((k) => {
      const coords: string[] = [];
      points.forEach((p, idx) => {
        const val = Number(p.latencies?.[k] || 0);
        if (val <= 0) return;
        const x = padX + (idx / Math.max(points.length - 1, 1)) * usableW;
        const y = padY + usableH - Math.min(val / maxMs, 1) * usableH;
        coords.push(`${x.toFixed(1)},${y.toFixed(1)}`);
      });
      return {
        carrier: k,
        color: colors[k],
        pointsAttr: coords.join(' '),
      };
    })
    .filter((l) => l.pointsAttr.includes(' '));

  if (lines.length === 0) return null;
  return { width, height, maxMs, lines };
});

const trafficStats = computed(() => {
  const buckets = trafficHistory.value.slice(-24);
  let maxTotal = 1;
  let totalUp = 0;
  let totalDown = 0;
  for (const b of buckets) {
    const t = (b.up || 0) + (b.down || 0);
    if (t > maxTotal) maxTotal = t;
    totalUp += b.up || 0;
    totalDown += b.down || 0;
  }
  return { buckets, maxTotal, totalUp, totalDown };
});

function formatShortHour(isoOrHour: string): string {
  if (!isoOrHour) return '--';
  const m = isoOrHour.match(/T(\d{2})/) || isoOrHour.match(/(\d{2}):/);
  if (m) return `${m[1]}h`;
  return isoOrHour.slice(-5);
}

function toggleHops(key: string) {
  expandedCarrier.value[key] = !expandedCarrier.value[key];
}
</script>

<template>
  <Dialog :open="show" @update:open="(val) => emit('update:show', val)">
    <DialogContent :aria-describedby="undefined" size="4xl">
      <DialogHeader>
        <div class="flex flex-wrap items-center justify-between gap-3">
          <div>
            <DialogTitle>
              线路回程与 24h 流量 · {{ worker?.name }}
            </DialogTitle>
            <p class="text-xs text-fg-muted mt-0.5">
              三网 TCP 延迟 / 回程识别与节点近 24 小时分时流量统计
            </p>
          </div>
          <div class="flex flex-wrap items-center gap-2">
            <button
              type="button"
              class="inline-flex h-8 px-3 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50"
              :disabled="loading"
              @click="fetchNetDiag()"
            >
              <RefreshCw class="h-3.5 w-3.5" :class="loading ? 'animate-spin' : ''" />
              刷新数据
            </button>
            <button
              type="button"
              class="inline-flex h-8 px-3 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors disabled:opacity-50"
              :disabled="!worker?.online || runningTest"
              @click="triggerNetDiag"
            >
              立即检测三网回程
            </button>
          </div>
        </div>
      </DialogHeader>

      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
        <div class="space-y-4 text-xs">
        <!-- Three-carrier route & latency diagnostics -->
        <div class="modal-section-card rounded-md p-3.5 space-y-3">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <span class="font-semibold text-fg">三网延迟与回程识别（电信 CT / 联通 CU / 移动 CM）</span>
            <span v-if="latest?.testedAt" class="text-[11px] font-mono text-fg-muted">
              检测于 {{ new Date(latest.testedAt).toLocaleString() }}
            </span>
          </div>

          <div
            v-if="(loading || !hasLoaded) && (!latest || !latest.results || latest.results.length === 0)"
            data-testid="netdiag-routes-loading"
            class="rounded-md modal-inset-surface p-4 flex items-center justify-center gap-2 text-fg-muted"
          >
            <Loader2 class="h-3.5 w-3.5 animate-spin shrink-0" />
            <span>正在加载三网延迟与回程数据...</span>
          </div>

          <div v-else-if="!latest || !latest.results || latest.results.length === 0" class="rounded-md modal-inset-surface p-4 text-center text-fg-muted">
            暂无三网检测记录。请确保主机在线后点击右上角「立即检测三网回程」（Worker 每 30 分钟也会自动探测一次）。
          </div>

          <div v-else class="space-y-2">
            <div
              v-for="item in latest.results"
              :key="item.carrier + item.name"
              class="rounded-md border border-line modal-inset-surface overflow-hidden"
            >
              <button
                type="button"
                class="w-full px-3 py-2 flex flex-wrap items-center justify-between gap-2 text-left hover:bg-hover/40 transition-colors"
                @click="toggleHops(item.carrier + item.name)"
              >
                <div class="flex items-center gap-2 min-w-0">
                  <ChevronDown v-if="expandedCarrier[item.carrier + item.name]" class="h-3.5 w-3.5 text-fg-muted shrink-0" />
                  <ChevronRight v-else class="h-3.5 w-3.5 text-fg-muted shrink-0" />
                  <span class="px-1.5 py-0.5 rounded bg-hover font-mono font-semibold text-fg uppercase text-[10px]">
                    {{ item.carrier }}
                  </span>
                  <span class="font-medium text-fg">{{ item.name }}</span>
                  <span class="font-mono text-[11px] text-fg-muted truncate">{{ item.target }}</span>
                </div>

                <div class="flex items-center gap-2 font-mono text-[11px] shrink-0">
                  <span
                    v-if="item.route"
                    class="px-2 py-0.5 rounded border border-emerald-500/30 bg-emerald-500/10 text-emerald-600 dark:text-emerald-400"
                  >
                    {{ item.route }}
                  </span>
                  <span v-if="item.error" class="text-status-danger">{{ item.error }}</span>
                  <template v-else>
                    <span class="text-fg">{{ Math.round(item.avgMs) }} ms</span>
                    <span class="text-fg-muted">丢包 {{ item.lossPct }}%</span>
                  </template>
                </div>
              </button>

              <div
                v-if="expandedCarrier[item.carrier + item.name]"
                class="border-t border-line/70 px-3 py-2.5 bg-inset/70 font-mono text-[11px] text-fg-muted space-y-1"
              >
                <template v-if="item.hops && item.hops.length > 0">
                  <div v-for="(hop, idx) in item.hops" :key="idx" class="truncate">
                    {{ hop }}
                  </div>
                </template>
                <div v-else class="text-fg-subtle">
                  未捕获到详细 Traceroute 跳点（目标主机可能未安装 traceroute 或屏蔽 ICMP）。
                </div>
              </div>
            </div>
          </div>

          <!-- Historical latency sparkline -->
          <div v-if="carrierSeries" class="pt-2 space-y-1.5 border-t border-line/60">
            <div class="flex flex-wrap items-center justify-between gap-2 text-[11px] text-fg-muted">
              <span>近期三网 TCP 延迟趋势（最近 {{ history.slice(-24).length }} 次 · 上限 {{ carrierSeries.maxMs }}ms）</span>
              <div class="flex items-center gap-3 font-mono">
                <span class="inline-flex items-center gap-1"><span class="h-2 w-2 rounded-full bg-emerald-500" /> CT</span>
                <span class="inline-flex items-center gap-1"><span class="h-2 w-2 rounded-full bg-blue-500" /> CU</span>
                <span class="inline-flex items-center gap-1"><span class="h-2 w-2 rounded-full bg-amber-500" /> CM</span>
              </div>
            </div>
            <svg
              :viewBox="`0 0 ${carrierSeries.width} ${carrierSeries.height}`"
              class="w-full h-28 rounded-md modal-inset-surface border border-line/60"
              preserveAspectRatio="none"
            >
              <polyline
                v-for="line in carrierSeries.lines"
                :key="line.carrier"
                fill="none"
                :stroke="line.color"
                stroke-width="2"
                stroke-linecap="round"
                stroke-linejoin="round"
                :points="line.pointsAttr"
              />
            </svg>
          </div>
        </div>

        <!-- 24-hour aggregated traffic bar chart -->
        <div class="modal-section-card rounded-md p-3.5 space-y-3">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <span class="font-semibold text-fg">近 24 小时节点流量分布</span>
            <div v-if="hasLoaded" class="flex flex-wrap items-center gap-x-3 gap-y-1 font-mono text-[11px] text-fg-muted">
              <span>↑ {{ formatBytes(trafficStats.totalUp) }}</span>
              <span>↓ {{ formatBytes(trafficStats.totalDown) }}</span>
              <span class="text-fg font-semibold">合计 {{ formatBytes(trafficStats.totalUp + trafficStats.totalDown) }}</span>
            </div>
          </div>

          <div
            v-if="(loading || !hasLoaded) && trafficStats.buckets.length === 0"
            data-testid="netdiag-traffic-loading"
            class="rounded-md modal-inset-surface p-4 flex items-center justify-center gap-2 text-fg-muted"
          >
            <Loader2 class="h-3.5 w-3.5 animate-spin shrink-0" />
            <span>正在加载近 24 小时流量统计...</span>
          </div>

          <div v-else-if="trafficStats.buckets.length === 0" class="rounded-md modal-inset-surface p-4 text-center text-fg-muted">
            暂无分时流量样本（Worker 上报入站流量变化后自动按小时聚合记录）。
          </div>

          <div v-else class="space-y-2">
            <div class="flex items-end gap-1.5 h-28 pt-2 px-1 rounded-md modal-inset-surface border border-line/60">
              <div
                v-for="b in trafficStats.buckets"
                :key="b.hour"
                class="flex-1 min-w-0 h-full flex flex-col justify-end items-center gap-1 pb-1"
                :title="`${b.hour}\n上行: ${formatBytes(b.up || 0)}\n下行: ${formatBytes(b.down || 0)}`"
              >
                <div class="w-full max-w-[18px] flex flex-col justify-end rounded-sm overflow-hidden bg-hover/60" :style="{ height: `${Math.max(4, Math.round((((b.up || 0) + (b.down || 0)) / trafficStats.maxTotal) * 84))}px` }">
                  <div
                    class="w-full bg-emerald-500/80"
                    :style="{ height: `${(b.up || 0) + (b.down || 0) > 0 ? Math.round(((b.down || 0) / ((b.up || 0) + (b.down || 0))) * 100) : 50}%` }"
                  />
                  <div
                    class="w-full bg-sky-500/80"
                    :style="{ height: `${(b.up || 0) + (b.down || 0) > 0 ? Math.round(((b.up || 0) / ((b.up || 0) + (b.down || 0))) * 100) : 50}%` }"
                  />
                </div>
                <span class="text-[9px] font-mono text-fg-subtle truncate w-full text-center">
                  {{ formatShortHour(b.hour) }}
                </span>
              </div>
            </div>
            <div class="flex items-center justify-end gap-4 text-[11px] text-fg-muted">
              <span class="inline-flex items-center gap-1"><span class="h-2 w-2 rounded-sm bg-sky-500/80" /> 上行</span>
              <span class="inline-flex items-center gap-1"><span class="h-2 w-2 rounded-sm bg-emerald-500/80" /> 下行</span>
            </div>
          </div>
        </div>
        </div>
      </div>

      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)">关闭</Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>

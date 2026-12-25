<script lang="ts" setup>
import { computed, onScopeDispose, ref, watch } from 'vue';
import { ChevronDown, ChevronRight, Loader2, RefreshCw } from '@lucide/vue';
import TrafficPair from '@/components/shared/TrafficPair.vue';
import { useI18n } from '@/i18n/index.js';
import { fetchAgentWorkerNetdiag, sendAgentWorkerCommand } from '@/lib/agent-api.js';
import { formatBytes } from '@/core/utils/format-utils.js';
import { Dialog, DialogBody, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import type { NetDiagHistoryPoint, NetDiagReport, TrafficBucket, WorkerInfo } from '../types.js';

const props = withDefaults(
  defineProps<{
    show: boolean;
    worker: WorkerInfo | null;
    liveConnected?: boolean;
  }>(),
  {
    liveConnected: false,
  },
);

const emit = defineEmits<{
  'update:show': [value: boolean];
  flash: [message: string, isError?: boolean];
}>();

const { t } = useI18n();
const loading = ref(false);
const hasLoaded = ref(false);
const runningTest = ref(false);
const latest = ref<NetDiagReport | null>(null);
const history = ref<NetDiagHistoryPoint[]>([]);
const trafficHistory = ref<TrafficBucket[]>([]);
const expandedCarrier = ref<Record<string, boolean>>({});
const pendingCommandId = ref('');
const baselineTestedAt = ref('');
let fetchSeq = 0;
let refreshTimer: ReturnType<typeof setTimeout> | null = null;

function clearRefreshTimer() {
  if (refreshTimer !== null) {
    clearTimeout(refreshTimer);
    refreshTimer = null;
  }
}

onScopeDispose(clearRefreshTimer);

async function fetchNetDiag(seq?: number, options: { silent?: boolean } = {}) {
  if (!props.worker) return;
  const activeSeq = typeof seq === 'number' ? seq : ++fetchSeq;
  if (!options.silent) {
    loading.value = true;
  }
  try {
    const res = await fetchAgentWorkerNetdiag<{
      success: boolean;
      latest?: NetDiagReport | null;
      history?: NetDiagHistoryPoint[];
      trafficHistory?: TrafficBucket[];
      error?: string;
    }>(props.worker.id);
    if (activeSeq !== fetchSeq) return;
    if (res.success) {
      latest.value = res.latest || null;
      if (res.latest?.testedAt) {
        baselineTestedAt.value = res.latest.testedAt;
      }
      history.value = Array.isArray(res.history) ? res.history : [];
      trafficHistory.value = Array.isArray(res.trafficHistory) ? res.trafficHistory : [];
    } else {
      emit('flash', res.error || t('agents.modals.netdiag.loadFailed'), true);
    }
  } catch (err) {
    if (activeSeq === fetchSeq) {
      emit('flash', err instanceof Error ? err.message : String(err), true);
    }
  } finally {
    if (activeSeq === fetchSeq) {
      hasLoaded.value = true;
      if (!options.silent) {
        loading.value = false;
      }
    }
  }
}

async function triggerNetDiag() {
  if (!props.worker || runningTest.value) return;
  runningTest.value = true;
  try {
    const res = await sendAgentWorkerCommand<{ success: boolean; error?: string; command?: { id?: string } }>(
      props.worker.id,
      {
        action: 'run_netdiag',
      },
    );
    if (!res.success) {
      emit('flash', res.error || t('agents.modals.netdiag.triggerFailed'), true);
      return;
    }
    baselineTestedAt.value = latest.value?.testedAt || props.worker?.netDiag?.testedAt || '';
    pendingCommandId.value = res.command?.id || '';
    emit('flash', t('agents.modals.netdiag.triggerSent', { name: props.worker.name }));
    clearRefreshTimer();
    if (!props.liveConnected) {
      refreshTimer = setTimeout(() => {
        refreshTimer = null;
        if (props.show) void fetchNetDiag();
      }, 6500);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    runningTest.value = false;
  }
}

watch(
  () =>
    [
      props.worker?.id,
      props.worker?.netDiag?.testedAt,
      props.worker?.lastCommandResult?.id,
      props.worker?.lastCommandResult?.finishedAt,
    ] as const,
  ([workerId, testedAt, cmdId]) => {
    if (!props.show || !workerId) return;
    if (testedAt && props.worker?.netDiag && testedAt !== latest.value?.testedAt) {
      const isNewerThanBaseline = !baselineTestedAt.value || testedAt !== baselineTestedAt.value;
      if (isNewerThanBaseline) {
        latest.value = props.worker.netDiag;
        baselineTestedAt.value = testedAt;
        pendingCommandId.value = '';
        clearRefreshTimer();
        void fetchNetDiag(undefined, { silent: true });
        return;
      }
    }
    if (pendingCommandId.value && cmdId === pendingCommandId.value && props.worker?.lastCommandResult) {
      const cmdRes = props.worker.lastCommandResult;
      pendingCommandId.value = '';
      clearRefreshTimer();
      if (!cmdRes.ok) {
        emit('flash', cmdRes.message || t('agents.modals.netdiag.triggerFailed'), true);
      }
    }
  },
);

watch(
  () => [props.show, props.worker?.id] as const,
  ([open, workerId]) => {
    pendingCommandId.value = '';
    baselineTestedAt.value = open && workerId ? props.worker?.netDiag?.testedAt || '' : '';
    if (open && workerId) {
      expandedCarrier.value = {};
      latest.value = null;
      history.value = [];
      trafficHistory.value = [];
      hasLoaded.value = false;
      loading.value = true;
      void fetchNetDiag(++fetchSeq);
    } else {
      clearRefreshTimer();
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
              {{ t('agents.modals.netdiag.title', { name: worker?.name || '' }) }}
            </DialogTitle>
            <p class="text-xs text-fg-muted mt-0.5">
              {{ t('agents.modals.netdiag.subtitle') }}
            </p>
          </div>
          <div class="flex flex-wrap items-center gap-2">
            <button
              :disabled="loading"
              class="inline-flex h-8 px-3 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50"
              type="button"
              @click="fetchNetDiag()"
            >
              <RefreshCw :class="loading ? 'animate-spin' : ''" class="h-3.5 w-3.5" />
              {{ t('agents.modals.netdiag.refresh') }}
            </button>
            <button
              :disabled="!worker?.online || runningTest"
              class="inline-flex h-8 px-3 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors disabled:opacity-50"
              type="button"
              @click="triggerNetDiag"
            >
              {{ t('agents.modals.netdiag.triggerNow') }}
            </button>
          </div>
        </div>
      </DialogHeader>

      <DialogBody class="p-0 sm:p-0">
        <div class="bezel-sections text-xs">
          <!-- Three-carrier route & latency diagnostics -->
          <div class="bezel-section-raw">
            <div class="flex flex-wrap items-center justify-between gap-2 border-b border-line-subtle bg-inset/25 px-3.5 py-2.5 sm:px-4">
              <span class="font-semibold text-fg">{{ t('agents.modals.netdiag.carrierSectionTitle') }}</span>
              <span v-if="latest?.testedAt" class="text-[11px] font-mono text-fg-muted">
                {{ t('agents.modals.netdiag.testedAt', { time: new Date(latest.testedAt).toLocaleString() }) }}
              </span>
            </div>

            <div
              v-if="!hasLoaded && (!latest || !latest.results || latest.results.length === 0)"
              class="flex items-center justify-center gap-2 px-3.5 py-6 text-fg-muted sm:px-4"
              data-testid="netdiag-routes-loading"
            >
              <Loader2 class="h-3.5 w-3.5 animate-spin shrink-0" />
              <span>{{ t('agents.modals.netdiag.loadingRoutes') }}</span>
            </div>

            <div
              v-else-if="!latest || !latest.results || latest.results.length === 0"
              class="px-3.5 py-6 text-center text-fg-muted sm:px-4"
            >
              {{ t('agents.modals.netdiag.emptyRoutes') }}
            </div>

            <div v-else class="divide-y divide-line-subtle">
              <div
                v-for="item in latest.results"
                :key="item.carrier + item.name"
              >
                <button
                  class="flex w-full flex-wrap items-center justify-between gap-2 px-3.5 py-2.5 text-left transition-colors hover:bg-hover/40 sm:px-4"
                  type="button"
                  @click="toggleHops(item.carrier + item.name)"
                >
                  <div class="flex items-center gap-2 min-w-0">
                    <ChevronDown
                      v-if="expandedCarrier[item.carrier + item.name]"
                      class="h-3.5 w-3.5 text-fg-muted shrink-0"
                    />
                    <ChevronRight v-else class="h-3.5 w-3.5 text-fg-muted shrink-0" />
                    <span class="px-1.5 py-0.5 rounded-sm bg-hover font-mono font-semibold text-fg uppercase text-[10px]">
                      {{ item.carrier }}
                    </span>
                    <span class="font-medium text-fg">{{ item.name }}</span>
                    <span class="font-mono text-[11px] text-fg-muted truncate">{{ item.target }}</span>
                  </div>

                  <div class="flex items-center gap-2 font-mono text-[11px] shrink-0">
                    <span
                      v-if="item.route"
                      class="px-2 py-0.5 rounded-sm border border-emerald-500/30 bg-emerald-500/10 text-emerald-600 dark:text-emerald-400"
                    >
                      {{ item.route }}
                    </span>
                    <span v-if="item.error" class="text-status-danger">{{ item.error }}</span>
                    <template v-else>
                      <span class="text-fg">{{ Math.round(item.avgMs) }} ms</span>
                      <span class="text-fg-muted">{{ t('agents.modals.netdiag.lossPct', { pct: item.lossPct }) }}</span>
                    </template>
                  </div>
                </button>

                <div
                  v-if="expandedCarrier[item.carrier + item.name]"
                  class="space-y-1 border-t border-line-subtle bg-inset/40 px-3.5 py-2.5 font-mono text-[11px] text-fg-muted sm:px-4"
                >
                  <template v-if="item.hops && item.hops.length > 0">
                    <div v-for="(hop, idx) in item.hops" :key="idx" class="truncate">
                      {{ hop }}
                    </div>
                  </template>
                  <div v-else class="text-fg-subtle">
                    {{ t('agents.modals.netdiag.noHops') }}
                  </div>
                </div>
              </div>
            </div>

            <!-- Historical latency sparkline -->
            <div v-if="carrierSeries" class="space-y-2 border-t border-line-subtle px-3.5 py-3 sm:px-4">
              <div class="flex flex-wrap items-center justify-between gap-2 text-[11px] text-fg-muted">
                <span>{{
                  t('agents.modals.netdiag.trendTitle', {
                    count: history.slice(-24).length,
                    max: carrierSeries.maxMs,
                  })
                }}</span>
                <div class="flex items-center gap-3 font-mono">
                  <span class="inline-flex items-center gap-1"
                    ><span class="h-2 w-2 rounded-full bg-emerald-500" /> CT</span
                  >
                  <span class="inline-flex items-center gap-1"
                    ><span class="h-2 w-2 rounded-full bg-blue-500" /> CU</span
                  >
                  <span class="inline-flex items-center gap-1"
                    ><span class="h-2 w-2 rounded-full bg-amber-500" /> CM</span
                  >
                </div>
              </div>
              <svg
                :viewBox="`0 0 ${carrierSeries.width} ${carrierSeries.height}`"
                class="h-28 w-full rounded-md border border-line-subtle bg-inset/30"
                preserveAspectRatio="none"
              >
                <polyline
                  v-for="line in carrierSeries.lines"
                  :key="line.carrier"
                  :points="line.pointsAttr"
                  :stroke="line.color"
                  fill="none"
                  stroke-linecap="round"
                  stroke-linejoin="round"
                  stroke-width="2"
                />
              </svg>
            </div>
          </div>

          <!-- 24-hour aggregated traffic bar chart -->
          <div class="bezel-section-raw">
            <div class="flex flex-wrap items-center justify-between gap-2 border-b border-line-subtle bg-inset/25 px-3.5 py-2.5 sm:px-4">
              <span class="font-semibold text-fg">{{ t('agents.modals.netdiag.trafficTitle') }}</span>
              <div
                v-if="hasLoaded"
                class="flex flex-wrap items-center gap-x-3 gap-y-1 font-mono text-[11px] text-fg-muted"
              >
                <TrafficPair
                  :down="formatBytes(trafficStats.totalDown)"
                  :up="formatBytes(trafficStats.totalUp)"
                  class="text-[11px] text-fg-muted"
                />
                <span class="text-fg font-semibold">{{
                  t('agents.modals.netdiag.trafficTotal', {
                    total: formatBytes(trafficStats.totalUp + trafficStats.totalDown),
                  })
                }}</span>
              </div>
            </div>

            <div
              v-if="!hasLoaded && trafficStats.buckets.length === 0"
              class="flex items-center justify-center gap-2 px-3.5 py-6 text-fg-muted sm:px-4"
              data-testid="netdiag-traffic-loading"
            >
              <Loader2 class="h-3.5 w-3.5 animate-spin shrink-0" />
              <span>{{ t('agents.modals.netdiag.loadingTraffic') }}</span>
            </div>

            <div
              v-else-if="trafficStats.buckets.length === 0"
              class="px-3.5 py-6 text-center text-fg-muted sm:px-4"
            >
              {{ t('agents.modals.netdiag.emptyTraffic') }}
            </div>

            <div v-else class="space-y-2 px-3.5 py-3.5 sm:px-4">
              <div class="flex h-28 items-end gap-1.5 rounded-md border border-line-subtle bg-inset/30 px-1.5 pt-2">
                <div
                  v-for="b in trafficStats.buckets"
                  :key="b.hour"
                  :title="
                    t('agents.modals.netdiag.bucketTitle', {
                      hour: b.hour,
                      up: formatBytes(b.up || 0),
                      down: formatBytes(b.down || 0),
                    })
                  "
                  class="flex-1 min-w-0 h-full flex flex-col justify-end items-center gap-1 pb-1"
                >
                  <div
                    :style="{
                      height: `${Math.max(4, Math.round((((b.up || 0) + (b.down || 0)) / trafficStats.maxTotal) * 84))}px`,
                    }"
                    class="w-full max-w-4.5 flex flex-col justify-end rounded-sm overflow-hidden bg-hover/60"
                  >
                    <div
                      :style="{
                        height: `${(b.up || 0) + (b.down || 0) > 0 ? Math.round(((b.down || 0) / ((b.up || 0) + (b.down || 0))) * 100) : 50}%`,
                      }"
                      class="w-full bg-emerald-500/80"
                    />
                    <div
                      :style="{
                        height: `${(b.up || 0) + (b.down || 0) > 0 ? Math.round(((b.up || 0) / ((b.up || 0) + (b.down || 0))) * 100) : 50}%`,
                      }"
                      class="w-full bg-sky-500/80"
                    />
                  </div>
                  <span class="text-[10px] font-mono text-fg-subtle truncate w-full text-center">
                    {{ formatShortHour(b.hour) }}
                  </span>
                </div>
              </div>
              <div class="flex items-center justify-end gap-4 text-[11px] text-fg-muted">
                <span class="inline-flex items-center gap-1"
                  ><span class="h-2 w-2 rounded-sm bg-sky-500/80" /> {{ t('agents.modals.netdiag.uplink') }}</span
                >
                <span class="inline-flex items-center gap-1"
                  ><span class="h-2 w-2 rounded-sm bg-emerald-500/80" /> {{ t('agents.modals.netdiag.downlink') }}</span
                >
              </div>
            </div>
          </div>
        </div>
      </DialogBody>

      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)">
          {{ t('agents.modals.netdiag.close') }}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>

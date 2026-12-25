import { computed, onUnmounted, ref, watch } from 'vue';
import { useI18n } from '@/i18n/index.js';
import { formatBytes } from '@/core/utils/format-utils.js';
import { fetchAgentWorkerNetdiag, saveAgentNetdiagConfig, sendAgentWorkerCommand } from '@/lib/agent-api.js';
import type { SparkChartSeries } from './useHostTelemetry.js';
import type {
  NetDiagHistoryPoint,
  NetDiagReport,
  NetDiagTarget,
  NetDiagWindowHours,
  TrafficBucket,
  WorkerInfo,
} from '../types.js';

export const HOUR_WINDOW_OPTIONS: Array<{ value: string; label: string }> = [
  { value: '1', label: '1h' },
  { value: '6', label: '6h' },
  { value: '12', label: '12h' },
  { value: '24', label: '24h' },
];

export const MAX_CUSTOM_TARGETS = 6;
const MAX_RENDERED_POINTS = 240;
const MAX_HISTORY_POINTS = 1500;

const CARRIER_COLORS: Record<string, string> = {
  CT: '#10b981',
  CU: '#3b82f6',
  CM: '#f59e0b',
};
const FALLBACK_COLORS = ['#8b5cf6', '#ec4899', '#06b6d4'];

export interface HostNetDiagProps {
  worker: WorkerInfo;
}

export interface HostNetDiagEmit {
  (event: 'flash', message: string, isError?: boolean): void;
}

function colorForCarrier(carrier: string, index: number): string {
  const upper = carrier.toUpperCase();
  return CARRIER_COLORS[upper] || FALLBACK_COLORS[index % FALLBACK_COLORS.length];
}

function pruneHistoryToWindow(points: NetDiagHistoryPoint[], hours: NetDiagWindowHours): NetDiagHistoryPoint[] {
  const cutoffMs = Date.now() - hours * 60 * 60 * 1000;
  const filtered = points.filter((pt) => {
    const ts = Date.parse(pt.testedAt);
    return Number.isNaN(ts) || ts >= cutoffMs;
  });
  return filtered.length > MAX_HISTORY_POINTS ? filtered.slice(filtered.length - MAX_HISTORY_POINTS) : filtered;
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

export function useHostNetDiag(props: HostNetDiagProps, emit: HostNetDiagEmit) {
  const { t } = useI18n();

  const selectedHours = ref<NetDiagWindowHours>(1);
  const hasLoaded = ref(false);
  const runningTest = ref(false);
  const latest = ref<NetDiagReport | null>(null);
  const history = ref<NetDiagHistoryPoint[]>([]);
  const trafficHistory = ref<TrafficBucket[]>([]);
  const configuredTargets = ref<NetDiagTarget[]>([]);
  const defaultTargets = ref<NetDiagTarget[]>([]);
  const expandedCarrier = ref<Record<string, boolean>>({});
  const pendingCommandId = ref('');
  const baselineTestedAt = ref('');

  const configOpen = ref(false);
  const savingConfig = ref(false);
  const draftTargets = ref<NetDiagTarget[]>([]);

  let fetchAbort: AbortController | null = null;
  let fetchSeq = 0;

  onUnmounted(() => {
    fetchAbort?.abort();
  });

  async function fetchNetDiag(hours: NetDiagWindowHours = selectedHours.value) {
    const wid = props.worker?.id;
    if (!wid) return;

    fetchAbort?.abort();
    const ac = new AbortController();
    fetchAbort = ac;
    const activeSeq = ++fetchSeq;

    try {
      const res = await fetchAgentWorkerNetdiag<{
        success: boolean;
        latest?: NetDiagReport | null;
        history?: NetDiagHistoryPoint[];
        trafficHistory?: TrafficBucket[];
        targets?: NetDiagTarget[];
        defaultTargets?: NetDiagTarget[];
        error?: string;
      }>(wid, hours, ac.signal);
      if (activeSeq !== fetchSeq || ac.signal.aborted) return;
      if (res.success) {
        latest.value = res.latest || null;
        if (res.latest?.testedAt) {
          baselineTestedAt.value = res.latest.testedAt;
        }
        history.value = Array.isArray(res.history) ? res.history : [];
        trafficHistory.value = Array.isArray(res.trafficHistory) ? res.trafficHistory : [];
        if (Array.isArray(res.targets)) {
          configuredTargets.value = res.targets;
        }
        if (Array.isArray(res.defaultTargets)) {
          defaultTargets.value = res.defaultTargets;
        }
      } else {
        emit('flash', res.error || t('agents.netdiag.loadFailed'), true);
      }
    } catch (err) {
      if (ac.signal.aborted || (err instanceof Error && err.name === 'AbortError')) {
        return;
      }
      if (activeSeq === fetchSeq) {
        emit('flash', err instanceof Error ? err.message : String(err), true);
      }
    } finally {
      if (activeSeq === fetchSeq && !ac.signal.aborted) {
        hasLoaded.value = true;
      }
    }
  }

  async function triggerNetDiag() {
    if (!props.worker?.online || runningTest.value) return;
    runningTest.value = true;
    try {
      const res = await sendAgentWorkerCommand<{ success: boolean; error?: string; command?: { id?: string } }>(
        props.worker.id,
        { action: 'run_netdiag' },
      );
      if (!res.success) {
        emit('flash', res.error || t('agents.netdiag.triggerFailed'), true);
        return;
      }
      baselineTestedAt.value = latest.value?.testedAt || props.worker?.netDiag?.testedAt || '';
      pendingCommandId.value = res.command?.id || '';
      emit('flash', t('agents.netdiag.triggerSent', { name: props.worker.name }));
    } catch (err) {
      emit('flash', err instanceof Error ? err.message : String(err), true);
    } finally {
      runningTest.value = false;
    }
  }

  function openConfigModal() {
    const source =
      configuredTargets.value.length > 0
        ? configuredTargets.value
        : defaultTargets.value.length > 0
          ? defaultTargets.value
          : (latest.value?.results || []).map((r) => ({ name: r.name, carrier: r.carrier, addr: r.target }));
    draftTargets.value =
      source.length > 0
        ? source.map((item) => ({ name: item.name, carrier: item.carrier, addr: item.addr }))
        : [{ name: '', carrier: '', addr: '' }];
    configOpen.value = true;
  }

  function addDraftTarget() {
    if (draftTargets.value.length >= MAX_CUSTOM_TARGETS || savingConfig.value) return;
    draftTargets.value.push({ carrier: '', name: '', addr: '' });
  }

  function removeDraftTarget(index: number) {
    if (draftTargets.value.length <= 1 || savingConfig.value) return;
    draftTargets.value.splice(index, 1);
  }

  async function submitTargetConfig(targets: NetDiagTarget[], successKey: string) {
    if (savingConfig.value) return;
    savingConfig.value = true;
    try {
      const res = await saveAgentNetdiagConfig(targets);
      if (!res.success) {
        emit('flash', res.error || t('agents.netdiag.configSaveFailed'), true);
        return;
      }
      if (Array.isArray(res.targets)) {
        configuredTargets.value = res.targets;
      }
      if (Array.isArray(res.defaultTargets)) {
        defaultTargets.value = res.defaultTargets;
      }
      configOpen.value = false;
      emit('flash', t(successKey));
    } catch (err) {
      emit('flash', err instanceof Error ? err.message : t('agents.netdiag.configSaveFailed'), true);
    } finally {
      savingConfig.value = false;
    }
  }

  async function saveCustomTargets() {
    if (savingConfig.value) return;
    const cleaned = draftTargets.value.map((item) => ({
      carrier: item.carrier.trim().toUpperCase(),
      name: item.name.trim(),
      addr: item.addr.trim(),
    }));
    const invalid = cleaned.some((item) => !item.carrier || !item.addr);
    if (cleaned.length === 0 || invalid) {
      emit('flash', t('agents.netdiag.configInvalidRow'), true);
      return;
    }
    await submitTargetConfig(cleaned, 'agents.netdiag.configSaved');
  }

  async function resetDefaultTargets() {
    await submitTargetConfig([], 'agents.netdiag.configReset');
  }

  watch(
    [() => props.worker.id, selectedHours],
    ([wid], prev) => {
      const workerChanged = !prev || prev[0] !== wid;
      pendingCommandId.value = '';
      if (workerChanged) {
        expandedCarrier.value = {};
        latest.value = null;
        history.value = [];
        trafficHistory.value = [];
        hasLoaded.value = false;
        baselineTestedAt.value = props.worker?.netDiag?.testedAt || '';
      }
      void fetchNetDiag(selectedHours.value);
    },
    { immediate: true },
  );

  watch(
    () =>
      [
        props.worker?.id,
        props.worker?.netDiag?.testedAt,
        props.worker?.lastCommandResult?.id,
        props.worker?.lastCommandResult?.finishedAt,
      ] as const,
    ([workerId, testedAt, cmdId]) => {
      if (!workerId) return;
      if (testedAt && props.worker?.netDiag && testedAt !== latest.value?.testedAt) {
        const isNewerThanBaseline = !baselineTestedAt.value || testedAt !== baselineTestedAt.value;
        if (isNewerThanBaseline) {
          latest.value = props.worker.netDiag;
          baselineTestedAt.value = testedAt;
          pendingCommandId.value = '';

          const latMap: Record<string, number> = {};
          const lossMap: Record<string, number> = {};
          for (const item of props.worker.netDiag.results || []) {
            if (!item.carrier) continue;
            lossMap[item.carrier] = item.lossPct;
            if (!item.error && item.avgMs > 0) {
              latMap[item.carrier] = item.avgMs;
            }
          }
          const nextList = history.value.filter((pt) => pt.testedAt !== testedAt);
          nextList.push({ testedAt, latencies: latMap, losses: lossMap });
          history.value = pruneHistoryToWindow(nextList, selectedHours.value);
          hasLoaded.value = true;
          return;
        }
      }
      if (pendingCommandId.value && cmdId === pendingCommandId.value && props.worker?.lastCommandResult) {
        const cmdRes = props.worker.lastCommandResult;
        pendingCommandId.value = '';
        if (!cmdRes.ok) {
          emit('flash', cmdRes.message || t('agents.netdiag.triggerFailed'), true);
        }
      }
    },
  );

  const activeTargetsMeta = computed(() => {
    const metas: Array<{ carrier: string; label: string; color: string }> = [];
    const seen = new Set<string>();
    const addMeta = (carrier: string, label?: string) => {
      const key = carrier.trim().toUpperCase();
      if (!key || seen.has(key)) return;
      seen.add(key);
      metas.push({
        carrier: key,
        label: label?.trim() || key,
        color: colorForCarrier(key, metas.length),
      });
    };
    for (const tgt of configuredTargets.value) {
      addMeta(tgt.carrier, tgt.name);
    }
    for (const item of latest.value?.results || []) {
      addMeta(item.carrier, item.name);
    }
    for (const pt of history.value) {
      for (const k of Object.keys(pt.latencies || {})) {
        addMeta(k);
      }
    }
    return metas;
  });

  const chartPoints = computed(() => {
    const points = history.value;
    if (points.length <= MAX_RENDERED_POINTS) {
      return points;
    }
    const bucketSize = points.length / MAX_RENDERED_POINTS;
    const sampled: NetDiagHistoryPoint[] = [];
    for (let i = 0; i < MAX_RENDERED_POINTS; i++) {
      const start = Math.floor(i * bucketSize);
      const end = Math.min(points.length, Math.floor((i + 1) * bucketSize));
      if (start >= end) continue;
      const sumLat: Record<string, number> = {};
      const cntLat: Record<string, number> = {};
      const sumLoss: Record<string, number> = {};
      const cntLoss: Record<string, number> = {};
      for (let j = start; j < end; j++) {
        const pt = points[j];
        for (const [k, v] of Object.entries(pt.latencies || {})) {
          if (typeof v === 'number' && v > 0) {
            sumLat[k] = (sumLat[k] || 0) + v;
            cntLat[k] = (cntLat[k] || 0) + 1;
          }
        }
        for (const [k, v] of Object.entries(pt.losses || {})) {
          if (typeof v === 'number' && Number.isFinite(v)) {
            sumLoss[k] = (sumLoss[k] || 0) + v;
            cntLoss[k] = (cntLoss[k] || 0) + 1;
          }
        }
      }
      const latOut: Record<string, number> = {};
      for (const k of Object.keys(cntLat)) {
        latOut[k] = Math.round(sumLat[k] / cntLat[k]);
      }
      const lossOut: Record<string, number> = {};
      for (const k of Object.keys(cntLoss)) {
        lossOut[k] = Math.round((sumLoss[k] / cntLoss[k]) * 10) / 10;
      }
      sampled.push({
        testedAt: points[end - 1].testedAt,
        latencies: latOut,
        losses: lossOut,
      });
    }
    return sampled;
  });

  const chartTimestamps = computed(() =>
    chartPoints.value.map((pt) => {
      const ms = Date.parse(pt.testedAt);
      return Number.isNaN(ms) ? 0 : ms;
    }),
  );

  const carrierSeries = computed<SparkChartSeries[]>(() => {
    const pts = chartPoints.value;
    if (pts.length === 0) return [];
    return activeTargetsMeta.value
      .map((meta) => ({
        id: meta.carrier,
        label: meta.carrier,
        color: meta.color,
        fill: false,
        values: pts.map((pt) => {
          const raw = pt.latencies?.[meta.carrier];
          return typeof raw === 'number' && raw > 0 ? raw : null;
        }),
      }))
      .filter((s) => s.values.some((v) => v !== null));
  });

  const carrierSummaries = computed(() => {
    const latestMap = new Map<string, { avgMs: number; lossPct: number; error?: string }>();
    for (const item of latest.value?.results || []) {
      latestMap.set(item.carrier.toUpperCase(), {
        avgMs: item.avgMs,
        lossPct: item.lossPct,
        error: item.error,
      });
    }
    return activeTargetsMeta.value.map((meta) => {
      let sum = 0;
      let cnt = 0;
      for (const pt of history.value) {
        const val = pt.latencies?.[meta.carrier];
        if (typeof val === 'number' && val > 0) {
          sum += val;
          cnt++;
        }
      }
      const cur = latestMap.get(meta.carrier);
      return {
        ...meta,
        avgMs: cnt > 0 ? Math.round(sum / cnt) : null,
        latestMs: cur && !cur.error && cur.avgMs > 0 ? Math.round(cur.avgMs) : null,
      };
    });
  });

  const latencyAxisLabels = computed(() => {
    const labels = chartTimestamps.value.filter((ts) => ts > 0).map((ts) => formatChartTime(ts));
    return pickAxisLabels(labels);
  });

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
        label: t('agents.netdiag.downlink'),
        color: '#10b981',
        fill: true,
        values: buckets.map((b) => b.down || 0),
      },
      {
        id: 'up',
        label: t('agents.netdiag.uplink'),
        color: '#0ea5e9',
        fill: false,
        values: buckets.map((b) => b.up || 0),
      },
    ];
  });

  const trafficAxisLabels = computed(() =>
    pickAxisLabels(trafficStats.value.buckets.map((b) => formatShortHour(b.hour))),
  );

  function getHopBackboneLabel(ip: string): string | null {
    if (ip.startsWith('59.43.')) return t('agents.netdiag.backbones.cn2');
    if (ip.startsWith('202.97.')) return t('agents.netdiag.backbones.ct163');
    if (ip.startsWith('218.105.') || ip.startsWith('210.51.')) return t('agents.netdiag.backbones.cu9929');
    if (ip.startsWith('219.158.')) return t('agents.netdiag.backbones.cu4837');
    if (ip.startsWith('223.120.') || ip.startsWith('223.118.')) return t('agents.netdiag.backbones.cmin2');
    if (ip.startsWith('223.119.') || ip.startsWith('223.121.')) return t('agents.netdiag.backbones.cmi');
    return null;
  }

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

  function formatMs(val: number): string {
    return `${Math.round(val)} ms`;
  }

  function formatChartTime(ts: number): string {
    const d = new Date(ts);
    const hh = String(d.getHours()).padStart(2, '0');
    const mm = String(d.getMinutes()).padStart(2, '0');
    if (selectedHours.value >= 12) {
      const mon = String(d.getMonth() + 1).padStart(2, '0');
      const day = String(d.getDate()).padStart(2, '0');
      return `${mon}-${day} ${hh}:${mm}`;
    }
    return `${hh}:${mm}`;
  }

  function formatTimeShort(iso?: string): string {
    if (!iso) return '';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return iso;
    return d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' });
  }

  function toggleHops(key: string) {
    expandedCarrier.value[key] = !expandedCarrier.value[key];
  }

  return {
    t,
    selectedHours,
    hasLoaded,
    runningTest,
    latest,
    history,
    expandedCarrier,
    configOpen,
    savingConfig,
    draftTargets,
    chartTimestamps,
    carrierSeries,
    carrierSummaries,
    latencyAxisLabels,
    trafficStats,
    trafficTimestamps,
    trafficSeries,
    trafficAxisLabels,
    triggerNetDiag,
    openConfigModal,
    addDraftTarget,
    removeDraftTarget,
    saveCustomTargets,
    resetDefaultTargets,
    getHopBackboneLabel,
    formatTrafficBytes,
    formatTrafficTime,
    formatMs,
    formatChartTime,
    formatTimeShort,
    toggleHops,
  };
}

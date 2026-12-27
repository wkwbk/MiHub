<script lang="ts" setup>
import { computed, onMounted, onUnmounted, ref, shallowRef, watch } from 'vue';
import { ArrowDownUp, Check, ChevronDown, Copy, Download, Loader2, RefreshCw, Trash2, X } from '@lucide/vue';
import { API_ENDPOINTS } from '@/constants/api-endpoints.js';
import { confirmAction } from '@/composables/useConfirm.js';
import { useLiveStreamIndicator } from '@/composables/useLiveStreamIndicator.js';
import { useSwrCache } from '@/composables/useSwrCache.js';
import TabSkeleton from '@/components/ui/TabSkeleton.vue';
import { useI18n } from '@/i18n/index.js';
import { QUERY_KEYS } from '@/lib/query-client.js';
import {
  clearSystemLogs,
  downloadSystemLogFile,
  fetchSystemLogs,
  type SystemLogEntry,
  type SystemLogFileInfo,
  type SystemLogLevel,
  updateSystemLogSettings,
} from '@/lib/system-logs-api.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import { extractErrorMessage } from '@/utils/error-handler.js';
import { downloadBlobFile } from '@/utils/import-file.js';
import { Button } from '@/components/ui/button/index.js';
import { Badge } from '@/components/ui/badge/index.js';
import { SearchInput } from '@/components/ui/search-input/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';

const MAX_DISPLAY_ENTRIES = 2000;
const INITIAL_VISIBLE_LIMIT = 150;
const COMMON_MODULES = ['http', 'auth', 'api', 'audit', 'cert', 'dns', 'worker', 'cron', 'backup', 'system'];
const LEVEL_RANK: Record<string, number> = {
  DEBUG: 0,
  INFO: 1,
  WARN: 2,
  ERROR: 3,
};

const props = withDefaults(
  defineProps<{
    initialReqId?: string;
  }>(),
  {
    initialReqId: '',
  },
);

const { t, locale } = useI18n();
const { showToast } = useToastStore();

interface SystemLogsCacheSnapshot {
  entries: SystemLogEntry[];
  files: SystemLogFileInfo[];
  selectedFile: string;
  bufferSize: number;
  bufferCap: number;
  logFormat: string;
  serverLevel: SystemLogLevel;
  logHttpAll: boolean;
}

const logsSwr = useSwrCache<SystemLogsCacheSnapshot>(QUERY_KEYS.logsSystem);
const initialLogsCache = logsSwr.read();

const entries = shallowRef<SystemLogEntry[]>(initialLogsCache?.entries ?? []);
const visibleLimit = ref(INITIAL_VISIBLE_LIMIT);
const files = ref<SystemLogFileInfo[]>(initialLogsCache?.files ?? []);
const selectedFile = ref<string>(initialLogsCache?.selectedFile ?? '');
const bufferSize = ref(initialLogsCache?.bufferSize ?? 0);
const bufferCap = ref(initialLogsCache?.bufferCap ?? 2000);
const logFormat = ref(initialLogsCache?.logFormat ?? 'text');

const serverLevel = ref<SystemLogLevel>(initialLogsCache?.serverLevel ?? 'info');
const logHttpAll = ref(Boolean(initialLogsCache?.logHttpAll));

const filterLevel = ref<string>('all');
const filterModule = ref<string>('all');
const searchQuery = ref('');
const activeReqId = ref(props.initialReqId || '');
const sortOrder = ref<'desc' | 'asc'>('desc');

watch(
  () => props.initialReqId,
  (next) => {
    if (typeof next === 'string' && next.trim()) {
      activeReqId.value = next.trim();
    }
  },
);

const loading = ref(!initialLogsCache);
const hasLoaded = ref(Boolean(initialLogsCache));
const updatingSettings = ref(false);
const clearing = ref(false);
const downloading = ref(false);
const expandedSeq = ref<number | null>(null);
const copiedSeq = ref<number | null>(null);

const BASE_RECONNECT_DELAY_MS = 2000;
const MAX_RECONNECT_DELAY_MS = 15000;

const liveEnabled = ref(true);
const isPageVisible = ref(typeof document === 'undefined' ? true : document.visibilityState !== 'hidden');
const streamStatus = ref<'connecting' | 'connected' | 'reconnecting' | 'paused'>('connecting');
const { indicator: streamIndicator } = useLiveStreamIndicator(liveEnabled, streamStatus);
const manualRefreshing = ref(false);
let socket: WebSocket | null = null;
let reconnectTimer: ReturnType<typeof setTimeout> | null = null;
let reconnectDelayMs = BASE_RECONNECT_DELAY_MS;
let visibilityListening = false;
let flushFrameId: number | null = null;
let pendingFrames: SystemLogEntry[] = [];
const seenSeqs = new Set<number>();
if (initialLogsCache?.entries) {
  for (const item of initialLogsCache.entries) {
    seenSeqs.add(item.seq);
  }
}
let unmounted = false;

function persistSystemLogsCache(): void {
  if (!hasLoaded.value) return;
  logsSwr.write({
    entries: entries.value,
    files: files.value,
    selectedFile: selectedFile.value,
    bufferSize: bufferSize.value,
    bufferCap: bufferCap.value,
    logFormat: logFormat.value,
    serverLevel: serverLevel.value,
    logHttpAll: logHttpAll.value,
  });
}

function scheduleFrame(cb: () => void): number {
  if (typeof requestAnimationFrame === 'function') {
    return requestAnimationFrame(cb);
  }
  return Number(globalThis.setTimeout(cb, 16));
}

function cancelFrame(id: number): void {
  if (typeof cancelAnimationFrame === 'function') {
    cancelAnimationFrame(id);
    return;
  }
  globalThis.clearTimeout(id);
}

function cancelScheduledFlush(): void {
  if (flushFrameId !== null) {
    cancelFrame(flushFrameId);
    flushFrameId = null;
  }
  pendingFrames = [];
}

function prependEntries(incoming: SystemLogEntry[]): void {
  if (incoming.length === 0) return;
  const combined = [...incoming, ...entries.value];
  if (combined.length > MAX_DISPLAY_ENTRIES) {
    const evicted = combined.slice(MAX_DISPLAY_ENTRIES);
    for (const item of evicted) {
      seenSeqs.delete(item.seq);
    }
    entries.value = combined.slice(0, MAX_DISPLAY_ENTRIES);
  } else {
    entries.value = combined;
  }
  bufferSize.value = Math.min(bufferCap.value, bufferSize.value + incoming.length);
}

function flushPendingFrames(): void {
  flushFrameId = null;
  if (pendingFrames.length === 0) return;
  const batch = pendingFrames;
  pendingFrames = [];
  batch.reverse();
  prependEntries(batch);
}

const moduleOptions = computed(() => {
  const seen = new Set<string>(COMMON_MODULES);
  for (const item of entries.value) {
    const mod = item.module?.trim();
    if (mod) seen.add(mod);
  }
  return Array.from(seen);
});

const selectableFiles = computed(() => files.value.filter((f) => Boolean(f.name?.trim())));

function formatModuleLabel(mod?: string): string {
  const value = (mod || '').trim();
  return value || '-';
}

const filteredEntries = computed(() => {
  const minRank = filterLevel.value !== 'all' ? (LEVEL_RANK[filterLevel.value.toUpperCase()] ?? 0) : -1;
  const mod = filterModule.value.toLowerCase();
  const rid = activeReqId.value.trim().toLowerCase();
  const q = searchQuery.value.trim().toLowerCase();

  const matched = entries.value.filter((item) => {
    if (minRank >= 0) {
      const rank = LEVEL_RANK[(item.level || '').toUpperCase()] ?? 1;
      if (rank < minRank) return false;
    }
    if (mod !== 'all' && (item.module || '').toLowerCase() !== mod) {
      return false;
    }
    if (rid && (item.reqId || '').toLowerCase() !== rid) {
      return false;
    }
    if (q) {
      const haystack = [
        item.message,
        item.module,
        item.reqId || '',
        item.level,
        item.attrs ? JSON.stringify(item.attrs) : '',
      ]
        .join(' ')
        .toLowerCase();
      if (!haystack.includes(q)) return false;
    }
    return true;
  });

  if (sortOrder.value === 'asc') {
    return [...matched].sort((a, b) => a.seq - b.seq);
  }
  return [...matched].sort((a, b) => b.seq - a.seq);
});

const visibleEntries = computed(() => filteredEntries.value.slice(0, visibleLimit.value));
const remainingCount = computed(() => Math.max(0, filteredEntries.value.length - visibleEntries.value.length));

watch([filterLevel, filterModule, searchQuery, activeReqId], () => {
  visibleLimit.value = INITIAL_VISIBLE_LIMIT;
});

function levelBadgeClass(level: string): string {
  switch ((level || '').toUpperCase()) {
    case 'ERROR':
      return 'bg-status-danger-bg text-status-danger border-status-danger-border';
    case 'WARN':
      return 'bg-status-warning-bg text-status-warning border-status-warning-border';
    case 'DEBUG':
      return 'bg-inset text-fg-subtle border-line';
    default:
      return 'bg-status-success-bg text-status-success border-status-success-border';
  }
}

function formatTime(iso?: string): string {
  if (!iso) return '-';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleTimeString(locale.value, {
    hour12: false,
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  });
}

function summarizeAttrs(attrs?: Record<string, unknown>): Array<[string, string]> {
  if (!attrs) return [];
  const preferred = [
    'op',
    'err',
    'reason',
    'status',
    'method',
    'path',
    'domains',
    'domain',
    'provider',
    'worker_id',
    'inbound_id',
    'user_id',
    'target',
    'duration_ms',
    'ip',
    'origin',
    'host',
    'ua',
  ];
  const keys = Object.keys(attrs);
  keys.sort((a, b) => {
    const ia = preferred.indexOf(a);
    const ib = preferred.indexOf(b);
    if (ia !== -1 && ib !== -1) return ia - ib;
    if (ia !== -1) return -1;
    if (ib !== -1) return 1;
    return a.localeCompare(b);
  });
  return keys.slice(0, 8).map((k) => {
    const raw = attrs[k];
    const str = typeof raw === 'string' ? raw : JSON.stringify(raw);
    const maxLen = k === 'err' || k === 'reason' ? 120 : k === 'ua' ? 36 : 72;
    return [k, str.length > maxLen ? `${str.slice(0, maxLen)}...` : str];
  });
}

function fullAttrsList(attrs?: Record<string, unknown>): Array<[string, string]> {
  if (!attrs) return [];
  return Object.keys(attrs)
    .sort((a, b) => a.localeCompare(b))
    .map((k) => {
      const raw = attrs[k];
      return [k, typeof raw === 'string' ? raw : JSON.stringify(raw)];
    });
}

function attrChipClass(key: string, val: string): string {
  if (key === 'status') {
    const code = Number(val);
    if (Number.isFinite(code)) {
      if (code >= 500) {
        return 'border-status-danger-border bg-status-danger-bg text-status-danger';
      }
      if (code >= 400) {
        return 'border-status-warning-border bg-status-warning-bg text-status-warning';
      }
      if (code >= 200 && code < 300) {
        return 'border-status-success-border bg-status-success-bg text-status-success';
      }
    }
  }
  if (key === 'err') {
    return 'border-status-danger-border bg-status-danger-bg/60 text-status-danger';
  }
  if (key === 'reason') {
    return 'border-status-warning-border bg-status-warning-bg/60 text-status-warning';
  }
  if (key === 'op') {
    return 'border-line-strong bg-inset text-status-info';
  }
  return 'border-line-subtle bg-inset/70 text-fg';
}

async function loadLogs(opts: { silent?: boolean } = {}): Promise<void> {
  if (!opts.silent) {
    loading.value = true;
  }
  try {
    const data = await fetchSystemLogs({ limit: 500 });
    cancelScheduledFlush();
    const loaded = Array.isArray(data.entries) ? data.entries : [];
    seenSeqs.clear();
    for (const item of loaded) {
      seenSeqs.add(item.seq);
    }
    entries.value = loaded;
    visibleLimit.value = INITIAL_VISIBLE_LIMIT;
    files.value = Array.isArray(data.files) ? data.files : [];
    if (!selectedFile.value && files.value.length > 0) {
      selectedFile.value = files.value[0]?.name || '';
    }
    bufferSize.value = Number(data.bufferSize || entries.value.length);
    bufferCap.value = Number(data.bufferCap || 2000);
    logFormat.value = data.format || 'text';
    if (data.level === 'debug' || data.level === 'info' || data.level === 'warn' || data.level === 'error') {
      serverLevel.value = data.level;
    }
    logHttpAll.value = Boolean(data.logHttpAll);
    hasLoaded.value = true;
    persistSystemLogsCache();
  } catch (err) {
    if (!opts.silent) {
      showToast(t('logsCenter.system.loadFailed', { message: extractErrorMessage(err, 'error') }), 'error');
    }
  } finally {
    loading.value = false;
    hasLoaded.value = true;
  }
}

async function handleManualRefresh(): Promise<void> {
  if (manualRefreshing.value) return;
  manualRefreshing.value = true;
  try {
    await loadLogs();
  } finally {
    manualRefreshing.value = false;
  }
}

function resolveSystemLogsWSUrl(): string {
  if (typeof window !== 'undefined' && window.location?.host) {
    const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    return `${protocol}//${window.location.host}${API_ENDPOINTS.SYSTEM_LOGS_WS}`;
  }
  return API_ENDPOINTS.SYSTEM_LOGS_WS;
}

function canStreamLogs(): boolean {
  return liveEnabled.value && isPageVisible.value && hasLoaded.value && !unmounted;
}

function closeStream(): void {
  cancelScheduledFlush();
  if (reconnectTimer !== null) {
    clearTimeout(reconnectTimer);
    reconnectTimer = null;
  }
  const prev = socket;
  socket = null;
  if (prev) {
    try {
      prev.close();
    } catch {
      // ignore close errors
    }
  }
  if (!liveEnabled.value || !isPageVisible.value || unmounted) {
    streamStatus.value = 'paused';
  }
}

function handleSocketDisconnect(ws: WebSocket): void {
  if (socket !== ws) return;
  socket = null;
  try {
    ws.close();
  } catch {
    // ignore close errors on already-closed socket
  }
  if (!canStreamLogs()) {
    streamStatus.value = 'paused';
    return;
  }
  streamStatus.value = 'reconnecting';
  const delay = reconnectDelayMs;
  reconnectDelayMs = Math.min(reconnectDelayMs * 2, MAX_RECONNECT_DELAY_MS);
  reconnectTimer = setTimeout(() => {
    reconnectTimer = null;
    if (canStreamLogs()) {
      connectStream(true);
    }
  }, delay);
}

function connectStream(isRetry = false): void {
  closeStream();
  if (!canStreamLogs() || typeof WebSocket === 'undefined') {
    streamStatus.value = 'paused';
    return;
  }

  streamStatus.value = isRetry ? 'reconnecting' : 'connecting';
  const ws = new WebSocket(resolveSystemLogsWSUrl());
  socket = ws;

  ws.onmessage = (evt: MessageEvent) => {
    if (socket !== ws || unmounted) return;
    try {
      const envelope = JSON.parse(String(evt.data)) as { event?: string; data?: unknown };
      if (!envelope || typeof envelope !== 'object') return;
      if (envelope.event === 'ready') {
        reconnectDelayMs = BASE_RECONNECT_DELAY_MS;
        streamStatus.value = 'connected';
        return;
      }
      if (envelope.event === 'log') {
        streamStatus.value = 'connected';
        const parsed = envelope.data as SystemLogEntry | undefined;
        if (!parsed || typeof parsed.seq !== 'number') return;
        if (seenSeqs.has(parsed.seq)) return;
        seenSeqs.add(parsed.seq);
        if (flushFrameId === null) {
          prependEntries([parsed]);
          flushFrameId = scheduleFrame(flushPendingFrames);
        } else {
          pendingFrames.push(parsed);
        }
      }
    } catch {
      // ignore malformed frame
    }
  };

  ws.onerror = () => handleSocketDisconnect(ws);
  ws.onclose = () => handleSocketDisconnect(ws);
}

function toggleLive(): void {
  liveEnabled.value = !liveEnabled.value;
  if (liveEnabled.value) {
    reconnectDelayMs = BASE_RECONNECT_DELAY_MS;
    if (canStreamLogs()) {
      connectStream();
    }
  } else {
    closeStream();
  }
}

function handleVisibilityChange(): void {
  if (typeof document === 'undefined' || unmounted) return;
  const visible = document.visibilityState !== 'hidden';
  const wasHidden = !isPageVisible.value;
  isPageVisible.value = visible;
  if (!visible) {
    closeStream();
    return;
  }
  if (wasHidden && canStreamLogs()) {
    reconnectDelayMs = BASE_RECONNECT_DELAY_MS;
    connectStream();
  }
}

function attachVisibilityListener(): void {
  if (visibilityListening || typeof document === 'undefined') return;
  document.addEventListener('visibilitychange', handleVisibilityChange);
  visibilityListening = true;
}

function detachVisibilityListener(): void {
  if (!visibilityListening || typeof document === 'undefined') return;
  document.removeEventListener('visibilitychange', handleVisibilityChange);
  visibilityListening = false;
}

async function handleServerLevelChange(nextLevel: string): Promise<void> {
  if (updatingSettings.value) return;
  const typed = nextLevel as SystemLogLevel;
  updatingSettings.value = true;
  try {
    const res = await updateSystemLogSettings({ level: typed });
    serverLevel.value = (res.level as SystemLogLevel) || typed;
    showToast(t('logsCenter.system.settingsUpdated', { level: serverLevel.value.toUpperCase() }), 'success');
  } catch (err) {
    showToast(t('logsCenter.system.updateFailed', { message: extractErrorMessage(err, 'error') }), 'error');
  } finally {
    updatingSettings.value = false;
  }
}

async function handleToggleHttpAll(nextValue: boolean): Promise<void> {
  if (updatingSettings.value) return;
  updatingSettings.value = true;
  try {
    const res = await updateSystemLogSettings({ logHttpAll: nextValue });
    logHttpAll.value = Boolean(res.logHttpAll);
    showToast(t('logsCenter.system.settingsUpdated', { level: serverLevel.value.toUpperCase() }), 'success');
  } catch (err) {
    showToast(t('logsCenter.system.updateFailed', { message: extractErrorMessage(err, 'error') }), 'error');
  } finally {
    updatingSettings.value = false;
  }
}

async function handleClearBuffer(): Promise<void> {
  if (clearing.value) return;
  const confirmed = await confirmAction({
    title: t('logsCenter.system.clearConfirmTitle'),
    message: t('logsCenter.system.clearConfirmBody'),
    variant: 'danger',
  });
  if (!confirmed) return;

  clearing.value = true;
  try {
    await clearSystemLogs();
    showToast(t('logsCenter.system.cleared'), 'success');
    await loadLogs();
  } catch (err) {
    showToast(t('logsCenter.system.loadFailed', { message: extractErrorMessage(err, 'error') }), 'error');
  } finally {
    clearing.value = false;
  }
}

async function handleDownload(): Promise<void> {
  if (downloading.value) return;
  downloading.value = true;
  try {
    const { blob, filename } = await downloadSystemLogFile(selectedFile.value || undefined);
    downloadBlobFile(blob, filename);
    showToast(t('logsCenter.system.downloadSuccess'), 'success');
  } catch (err) {
    showToast(t('logsCenter.system.downloadFailed', { message: extractErrorMessage(err, 'error') }), 'error');
  } finally {
    downloading.value = false;
  }
}

async function copyEntry(entry: SystemLogEntry): Promise<void> {
  const ok = await copyTextToClipboard(JSON.stringify(entry, null, 2));
  if (ok) {
    copiedSeq.value = entry.seq;
    showToast(t('logsCenter.system.copiedEntry'), 'success');
    setTimeout(() => {
      if (copiedSeq.value === entry.seq) copiedSeq.value = null;
    }, 1500);
  }
}

function reqIdChainEntries(reqId?: string): SystemLogEntry[] {
  const rid = (reqId || '').trim().toLowerCase();
  if (!rid) return [];
  return entries.value.filter((item) => (item.reqId || '').toLowerCase() === rid).sort((a, b) => a.seq - b.seq);
}

async function copyReqIdChain(reqId?: string): Promise<void> {
  const chain = reqIdChainEntries(reqId);
  if (chain.length === 0) return;
  const text = chain
    .map((item) => {
      const attrs = item.attrs ? ` ${JSON.stringify(item.attrs)}` : '';
      return `${item.time} [${item.level}] [${item.module}] ${item.message}${item.reqId ? ` req_id=${item.reqId}` : ''}${attrs}`;
    })
    .join('\n');
  if (await copyTextToClipboard(text)) {
    showToast(t('logsCenter.system.copiedChain', { count: chain.length }), 'success');
  }
}

watch(liveEnabled, (enabled) => {
  if (!enabled) {
    closeStream();
  }
});

onMounted(async () => {
  unmounted = false;
  isPageVisible.value = typeof document === 'undefined' ? true : document.visibilityState !== 'hidden';
  attachVisibilityListener();
  if (hasLoaded.value) {
    if (canStreamLogs()) {
      connectStream();
    }
    if (!logsSwr.isFresh()) {
      void loadLogs({ silent: true });
    }
    return;
  }
  await loadLogs();
  if (canStreamLogs()) {
    connectStream();
  }
});

onUnmounted(() => {
  unmounted = true;
  detachVisibilityListener();
  persistSystemLogsCache();
  closeStream();
});
</script>

<template>
  <div class="space-y-4">
    <TabSkeleton
      v-if="!hasLoaded"
      :label="t('logsCenter.system.loading')"
      :show-subbar="false"
      data-testid="system-logs-loading"
      variant="logs"
    />

    <template v-else>
      <!-- Top controls bar -->
      <div class="bezel-card">
        <div class="bezel-card-inner p-3.5 sm:p-4 space-y-2.5">
          <!-- Row 1: Live Stream + Refresh Pill, Buffer Status, Quick Actions -->
          <div class="flex items-center justify-between gap-2">
            <div class="flex items-center gap-2.5 min-w-0">
              <div class="inline-flex h-8 items-center rounded-md border border-line bg-inset p-1 gap-1 shrink-0">
                <button
                  :class="liveEnabled ? 'text-fg' : 'text-fg-muted'"
                  :title="
                    !liveEnabled
                      ? t('logsCenter.system.livePausedTip')
                      : streamStatus === 'reconnecting'
                        ? t('logsCenter.system.liveReconnectingTip')
                        : streamIndicator === 'degraded'
                          ? t('logsCenter.system.liveConnectingTip')
                          : t('logsCenter.system.liveConnectedTip')
                  "
                  class="inline-flex h-full items-center gap-1.5 rounded-sm px-2 text-xs font-medium transition-colors hover:bg-hover cursor-pointer"
                  data-testid="system-logs-live-toggle"
                  type="button"
                  @click="toggleLive"
                >
                  <span
                    :class="
                      streamIndicator === 'healthy'
                        ? 'bg-emerald-500 animate-pulse'
                        : streamIndicator === 'degraded'
                          ? 'bg-amber-500 animate-pulse'
                          : 'bg-fg-subtle'
                    "
                    class="h-1.5 w-1.5 rounded-full shrink-0"
                    data-testid="system-logs-stream-dot"
                  />
                  <span data-testid="system-logs-stream-status">
                    {{ liveEnabled ? t('logsCenter.system.liveConnected') : t('logsCenter.system.livePaused') }}
                  </span>
                </button>
                <span aria-hidden="true" class="h-3.5 w-px bg-line" />
                <button
                  :aria-label="t('logsCenter.system.refresh')"
                  :disabled="loading || manualRefreshing"
                  :title="t('logsCenter.system.refresh')"
                  class="inline-flex h-full items-center justify-center rounded-sm px-1.5 text-fg-muted hover:bg-hover hover:text-fg transition-colors disabled:opacity-50 cursor-pointer"
                  data-testid="system-logs-refresh-btn"
                  type="button"
                  @click="handleManualRefresh"
                >
                  <RefreshCw :class="{ 'animate-spin': manualRefreshing }" class="h-3.5 w-3.5" />
                </button>
              </div>

              <span class="hidden md:inline text-[11px] font-mono tabular-nums text-fg-subtle truncate">
                {{ t('logsCenter.system.bufferStatus', { size: bufferSize, cap: bufferCap, format: logFormat }) }}
              </span>
            </div>

            <div class="flex items-center gap-1.5 shrink-0">
              <div v-if="selectableFiles.length > 1" class="hidden sm:block w-40">
                <Select v-model="selectedFile">
                  <SelectTrigger class="font-mono" size="sm">
                    <SelectValue :placeholder="t('logsCenter.system.fileLabel')" />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem v-for="f in selectableFiles" :key="f.name" :value="f.name">
                      {{ f.name }}
                    </SelectItem>
                  </SelectContent>
                </Select>
              </div>

              <Button
                :aria-label="t('logsCenter.system.downloadBtn')"
                :disabled="downloading"
                :title="t('logsCenter.system.downloadBtn')"
                class="w-8 px-0 sm:w-auto sm:px-2.5"
                data-testid="system-logs-download-btn"
                size="sm"
                type="button"
                variant="secondary"
                @click="handleDownload"
              >
                <Loader2 v-if="downloading" class="h-3.5 w-3.5 animate-spin shrink-0" />
                <Download v-else class="h-3.5 w-3.5 shrink-0" />
                <span class="hidden sm:inline">{{
                  downloading ? t('logsCenter.system.downloading') : t('logsCenter.system.downloadBtn')
                }}</span>
              </Button>

              <Button
                :aria-label="t('logsCenter.system.clearBuffer')"
                :disabled="clearing"
                :title="t('logsCenter.system.clearBuffer')"
                class="w-8 px-0 sm:w-auto sm:px-2.5"
                data-testid="system-logs-clear-btn"
                size="sm"
                type="button"
                variant="destructive"
                @click="handleClearBuffer"
              >
                <Trash2 class="h-3.5 w-3.5 shrink-0" />
                <span class="hidden sm:inline">{{ t('logsCenter.system.clearBuffer') }}</span>
              </Button>
            </div>
          </div>

          <!-- Row 2: Search + Filter Selects -->
          <div class="flex flex-col lg:flex-row lg:items-center gap-2" data-testid="system-logs-filter-bar">
            <SearchInput
              v-model="searchQuery"
              :clear-label="t('logsCenter.system.clearSearch')"
              :placeholder="t('logsCenter.system.searchPlaceholder')"
              class="w-full lg:flex-1 lg:min-w-48"
              input-test-id="system-logs-search-input"
              size="sm"
            />

            <div class="grid grid-cols-2 sm:flex sm:items-center gap-2">
              <div class="min-w-0 sm:w-32 sm:shrink-0">
                <Select v-model="filterLevel">
                  <SelectTrigger data-testid="system-logs-level-filter" size="sm">
                    <SelectValue :placeholder="t('logsCenter.system.levelFilter')" />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="all">{{ t('logsCenter.system.levelAll') }}</SelectItem>
                    <SelectItem value="debug">DEBUG+</SelectItem>
                    <SelectItem value="info">INFO+</SelectItem>
                    <SelectItem value="warn">WARN+</SelectItem>
                    <SelectItem value="error">ERROR</SelectItem>
                  </SelectContent>
                </Select>
              </div>

              <div class="min-w-0 sm:w-36 sm:shrink-0">
                <Select v-model="filterModule">
                  <SelectTrigger data-testid="system-logs-module-filter" size="sm">
                    <SelectValue :placeholder="t('logsCenter.system.moduleFilter')" />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="all">{{ t('logsCenter.system.moduleAll') }}</SelectItem>
                    <SelectItem v-for="mod in moduleOptions" :key="mod" :value="mod">
                      {{ mod }}
                    </SelectItem>
                  </SelectContent>
                </Select>
              </div>
            </div>

            <div v-if="selectableFiles.length > 1" class="sm:hidden">
              <Select v-model="selectedFile">
                <SelectTrigger class="font-mono" size="sm">
                  <SelectValue :placeholder="t('logsCenter.system.fileLabel')" />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem v-for="f in selectableFiles" :key="f.name" :value="f.name">
                    {{ f.name }}
                  </SelectItem>
                </SelectContent>
              </Select>
            </div>
          </div>

          <!-- Row 3: Server Runtime Settings + Trace Chip + Compact Mobile Buffer -->
          <div class="flex flex-wrap items-center justify-between gap-x-3 gap-y-2 pt-2 border-t border-line-subtle">
            <div class="flex flex-wrap items-center gap-x-3 gap-y-1.5">
              <div class="flex items-center gap-1.5 text-xs text-fg-muted">
                <span class="sm:hidden whitespace-nowrap">{{ t('logsCenter.system.serverLevelShort') }}:</span>
                <span class="hidden sm:inline whitespace-nowrap">{{ t('logsCenter.system.serverLevel') }}:</span>
                <Select
                  :disabled="updatingSettings"
                  :model-value="serverLevel"
                  @update:model-value="handleServerLevelChange(String($event))"
                >
                  <SelectTrigger class="w-22 font-mono" data-testid="server-log-level-select" size="xs">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="debug">DEBUG</SelectItem>
                    <SelectItem value="info">INFO</SelectItem>
                    <SelectItem value="warn">WARN</SelectItem>
                    <SelectItem value="error">ERROR</SelectItem>
                  </SelectContent>
                </Select>
              </div>

              <label
                :title="t('logsCenter.system.logHttpAllHint')"
                class="inline-flex items-center gap-2 text-xs text-fg-muted cursor-pointer select-none"
              >
                <Switch
                  :disabled="updatingSettings"
                  :model-value="logHttpAll"
                  data-testid="log-http-all-switch"
                  @update:model-value="handleToggleHttpAll(Boolean($event))"
                />
                <span class="sm:hidden">{{ t('logsCenter.system.logHttpAllShort') }}</span>
                <span class="hidden sm:inline">{{ t('logsCenter.system.logHttpAll') }}</span>
              </label>

              <button
                :title="t('logsCenter.system.sortToggleTip')"
                class="h-6 inline-flex items-center gap-1 rounded-md border border-line bg-inset px-2 text-xs text-fg-muted hover:text-fg hover:bg-hover cursor-pointer"
                data-testid="system-logs-sort-toggle"
                type="button"
                @click="sortOrder = sortOrder === 'desc' ? 'asc' : 'desc'"
              >
                <ArrowDownUp class="h-3 w-3 shrink-0" />
                <span>{{
                  sortOrder === 'asc' ? t('logsCenter.system.sortAsc') : t('logsCenter.system.sortDesc')
                }}</span>
              </button>

              <button
                v-if="activeReqId"
                :aria-label="t('logsCenter.system.clearReqId')"
                :title="t('logsCenter.system.clearReqId')"
                class="h-6 inline-flex items-center gap-1 rounded-md border border-line-strong bg-active px-2 text-xs leading-none tabular-nums text-fg hover:bg-hover cursor-pointer"
                data-testid="active-reqid-chip"
                type="button"
                @click="activeReqId = ''"
              >
                <span>{{ t('logsCenter.system.reqIdBadge', { id: activeReqId }) }}</span>
                <X class="h-3 w-3" />
              </button>
            </div>

            <span class="md:hidden text-[11px] font-mono tabular-nums text-fg-subtle ml-auto">
              {{ bufferSize }}/{{ bufferCap }} · {{ logFormat }}
            </span>
          </div>
        </div>
      </div>

      <!-- Entries list -->
      <TabSkeleton
        v-if="loading && entries.length === 0"
        :label="t('logsCenter.system.loading')"
        :show-subbar="false"
        :show-toolbar="false"
        data-testid="system-logs-loading"
        variant="logs"
      />
      <div v-else class="bezel-card overflow-hidden">
        <div class="bezel-card-inner overflow-hidden">
          <div v-if="filteredEntries.length === 0" class="p-10 text-center text-xs text-fg-subtle">
            {{ t('logsCenter.system.empty') }}
          </div>

          <div v-else class="divide-y divide-line-subtle max-h-[65vh] overflow-y-auto overflow-x-hidden">
            <div
              v-for="item in visibleEntries"
              :key="item.seq"
              class="px-3 sm:px-4 py-2.5 hover:bg-hover/60 transition-colors cursor-pointer min-w-0"
              data-testid="system-log-row"
              @click="expandedSeq = expandedSeq === item.seq ? null : item.seq"
            >
              <div class="flex items-center justify-between gap-2 min-w-0">
                <div class="flex flex-wrap items-center gap-1.5 min-w-0 flex-1 font-mono text-xs">
                  <Badge
                    :class="levelBadgeClass(item.level)"
                    class="font-semibold uppercase"
                    size="2xs"
                    variant="default"
                  >
                    {{ item.level }}
                  </Badge>
                  <Badge
                    :title="item.module"
                    class="font-normal text-[11px]"
                    data-testid="system-log-module"
                    size="2xs"
                    variant="muted"
                  >
                    {{ formatModuleLabel(item.module) }}
                  </Badge>
                  <button
                    v-if="item.reqId"
                    :title="t('logsCenter.system.reqIdBadge', { id: item.reqId })"
                    class="h-5 leading-5 rounded-sm border border-line bg-inset px-1.5 text-[11px] text-status-info hover:border-line-strong max-w-full truncate cursor-pointer"
                    data-testid="log-reqid-btn"
                    type="button"
                    @click.stop="activeReqId = activeReqId === item.reqId ? '' : item.reqId || ''"
                  >
                    {{ item.reqId }}
                  </button>
                </div>
                <div class="flex items-center gap-1.5 shrink-0 text-[11px] font-mono tabular-nums text-fg-subtle">
                  <span>{{ formatTime(item.time) }}</span>
                  <ChevronDown
                    :class="{ 'rotate-180': expandedSeq === item.seq }"
                    class="h-3.5 w-3.5 transition-transform"
                  />
                </div>
              </div>

              <p class="mt-1 text-xs font-medium text-fg leading-snug wrap-break-word min-w-0">{{ item.message }}</p>

              <div
                v-if="item.attrs && Object.keys(item.attrs).length > 0"
                class="mt-1.5 flex flex-wrap items-center gap-1.5 min-w-0 font-mono text-[11px]"
              >
                <span
                  v-for="[k, v] in summarizeAttrs(item.attrs)"
                  :key="k"
                  :class="attrChipClass(k, v)"
                  class="inline-flex items-baseline gap-1 rounded-sm border px-1.5 py-0.5 max-w-full min-w-0 break-all leading-tight"
                >
                  <span class="opacity-75 shrink-0">{{ k }}=</span><span class="font-medium break-all">{{ v }}</span>
                </span>
              </div>

              <div
                v-if="expandedSeq === item.seq"
                class="mt-2 rounded-md border border-line bg-inset p-2.5 font-mono text-[11px] text-fg space-y-2 min-w-0"
                @click.stop
              >
                <div class="flex flex-wrap items-center justify-between gap-2">
                  <span class="text-fg-subtle break-all">#{{ item.seq }} · {{ item.time }}</span>
                  <div class="flex flex-wrap items-center gap-1.5">
                    <Button
                      v-if="item.reqId && reqIdChainEntries(item.reqId).length > 1"
                      data-testid="copy-reqid-chain-btn"
                      size="sm"
                      type="button"
                      variant="secondary"
                      @click="copyReqIdChain(item.reqId)"
                    >
                      <Copy class="h-3 w-3" />
                      <span>{{ t('logsCenter.system.copyChain') }}</span>
                    </Button>
                    <Button size="sm" type="button" variant="secondary" @click="copyEntry(item)">
                      <Check v-if="copiedSeq === item.seq" class="h-3 w-3" />
                      <Copy v-else class="h-3 w-3" />
                      <span>{{ t('logsCenter.system.copyEntry') }}</span>
                    </Button>
                  </div>
                </div>
                <div v-if="item.attrs && Object.keys(item.attrs).length > 0" class="space-y-1">
                  <div class="text-[10px] uppercase tracking-wide text-fg-subtle">
                    {{ t('logsCenter.system.attrsLabel') }}
                  </div>
                  <div class="grid grid-cols-1 sm:grid-cols-2 gap-1.5">
                    <div
                      v-for="[k, v] in fullAttrsList(item.attrs)"
                      :key="k"
                      class="rounded-md border border-line-subtle bg-surface px-2 py-1 break-all"
                    >
                      <span class="text-fg-subtle">{{ k }}: </span>
                      <span class="text-fg">{{ v }}</span>
                    </div>
                  </div>
                </div>
                <div class="space-y-1">
                  <div class="text-[10px] uppercase tracking-wide text-fg-subtle">
                    {{ t('logsCenter.system.rawJsonLabel') }}
                  </div>
                  <pre class="overflow-x-auto whitespace-pre-wrap break-all text-fg-muted">{{
                    JSON.stringify(item, null, 2)
                  }}</pre>
                </div>
              </div>
            </div>
            <div v-if="remainingCount > 0" class="px-3 sm:px-4 py-2.5 text-center bg-surface">
              <Button
                data-testid="system-logs-show-more"
                size="sm"
                type="button"
                variant="secondary"
                @click="visibleLimit += INITIAL_VISIBLE_LIMIT"
              >
                {{ t('logsCenter.system.showMore', { count: Math.min(remainingCount, INITIAL_VISIBLE_LIMIT) }) }}
              </Button>
            </div>
          </div>
        </div>
      </div>
    </template>
  </div>
</template>

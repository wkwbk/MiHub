<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import {
  Check,
  Copy,
  Download,
  Loader2,
  Pause,
  Play,
  RefreshCw,
  Search,
  Trash2,
  X,
} from '@lucide/vue';
import { API_ENDPOINTS } from '@/constants/api-endpoints.js';
import { confirmAction } from '@/composables/useConfirm.js';
import { useI18n } from '@/i18n/index.js';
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
import { Input } from '@/components/ui/input/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';

const MAX_DISPLAY_ENTRIES = 2000;
const COMMON_MODULES = ['http', 'csrf', 'cors', 'auth', 'api', 'audit', 'master', 'cron', 'agent', 'telegram', 'tls', 'backup', 'logging'];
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

const entries = ref<SystemLogEntry[]>([]);
const files = ref<SystemLogFileInfo[]>([]);
const selectedFile = ref<string>('');
const bufferSize = ref(0);
const bufferCap = ref(2000);
const logFormat = ref('text');

const serverLevel = ref<SystemLogLevel>('info');
const logHttpAll = ref(false);

const filterLevel = ref<string>('all');
const filterModule = ref<string>('all');
const searchQuery = ref('');
const activeReqId = ref(props.initialReqId || '');

watch(
  () => props.initialReqId,
  (next) => {
    if (typeof next === 'string' && next.trim()) {
      activeReqId.value = next.trim();
    }
  },
);

const loading = ref(false);
const updatingSettings = ref(false);
const clearing = ref(false);
const downloading = ref(false);
const expandedSeq = ref<number | null>(null);
const copiedSeq = ref<number | null>(null);

const liveEnabled = ref(true);
const sseStatus = ref<'connected' | 'reconnecting' | 'paused'>('paused');
let eventSource: EventSource | null = null;
let reconnectTimer: ReturnType<typeof setTimeout> | null = null;
let unmounted = false;

const moduleOptions = computed(() => {
  const seen = new Set<string>(COMMON_MODULES);
  for (const item of entries.value) {
    const mod = item.module?.trim();
    if (mod) seen.add(mod);
  }
  return Array.from(seen);
});

const selectableFiles = computed(() => files.value.filter((f) => Boolean(f.name?.trim())));

const filteredEntries = computed(() => {
  const minRank = filterLevel.value !== 'all' ? (LEVEL_RANK[filterLevel.value.toUpperCase()] ?? 0) : -1;
  const mod = filterModule.value.toLowerCase();
  const rid = activeReqId.value.trim().toLowerCase();
  const q = searchQuery.value.trim().toLowerCase();

  return entries.value.filter((item) => {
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
  const preferred = ['method', 'path', 'status', 'reason', 'duration_ms', 'ip', 'op', 'err', 'origin', 'host'];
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
    return [k, str.length > 72 ? `${str.slice(0, 72)}...` : str];
  });
}

async function loadLogs(): Promise<void> {
  loading.value = true;
  try {
    const data = await fetchSystemLogs({ limit: 500 });
    entries.value = Array.isArray(data.entries) ? data.entries : [];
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
  } catch (err) {
    showToast(
      t('logsCenter.system.loadFailed', { message: extractErrorMessage(err, 'error') }),
      'error',
    );
  } finally {
    loading.value = false;
  }
}

function closeStream(): void {
  if (reconnectTimer !== null) {
    clearTimeout(reconnectTimer);
    reconnectTimer = null;
  }
  if (eventSource) {
    eventSource.close();
    eventSource = null;
  }
  if (!liveEnabled.value) {
    sseStatus.value = 'paused';
  }
}

function connectStream(): void {
  closeStream();
  if (!liveEnabled.value || unmounted || typeof EventSource === 'undefined') {
    sseStatus.value = 'paused';
    return;
  }

  sseStatus.value = 'reconnecting';
  const es = new EventSource(API_ENDPOINTS.SYSTEM_LOGS_STREAM, { withCredentials: true });
  eventSource = es;

  es.addEventListener('ready', () => {
    sseStatus.value = 'connected';
  });

  es.addEventListener('log', (evt: MessageEvent<string>) => {
    try {
      const parsed = JSON.parse(evt.data) as SystemLogEntry;
      if (!parsed || typeof parsed.seq !== 'number') return;
      if (entries.value.some((existing) => existing.seq === parsed.seq)) return;
      entries.value = [parsed, ...entries.value].slice(0, MAX_DISPLAY_ENTRIES);
      bufferSize.value = Math.min(bufferCap.value, bufferSize.value + 1);
    } catch {
      // ignore malformed frame
    }
  });

  es.onerror = () => {
    es.close();
    if (eventSource === es) {
      eventSource = null;
    }
    if (!liveEnabled.value || unmounted) {
      sseStatus.value = 'paused';
      return;
    }
    sseStatus.value = 'reconnecting';
    reconnectTimer = setTimeout(() => {
      if (liveEnabled.value && !unmounted) {
        connectStream();
      }
    }, 3000);
  };
}

function toggleLive(): void {
  liveEnabled.value = !liveEnabled.value;
  if (liveEnabled.value) {
    connectStream();
  } else {
    closeStream();
  }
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
    showToast(
      t('logsCenter.system.updateFailed', { message: extractErrorMessage(err, 'error') }),
      'error',
    );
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
    showToast(
      t('logsCenter.system.updateFailed', { message: extractErrorMessage(err, 'error') }),
      'error',
    );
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
    showToast(
      t('logsCenter.system.loadFailed', { message: extractErrorMessage(err, 'error') }),
      'error',
    );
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
    showToast(
      t('logsCenter.system.downloadFailed', { message: extractErrorMessage(err, 'error') }),
      'error',
    );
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

watch(liveEnabled, (enabled) => {
  if (!enabled) {
    closeStream();
  }
});

onMounted(async () => {
  unmounted = false;
  await loadLogs();
  if (liveEnabled.value) {
    connectStream();
  }
});

onUnmounted(() => {
  unmounted = true;
  closeStream();
});
</script>

<template>
  <div class="space-y-4">
    <!-- Top controls bar -->
    <div class="rounded-md border border-line bg-surface card-shadow p-4 space-y-3">
      <div class="flex flex-wrap items-center justify-between gap-2.5">
        <div class="flex flex-wrap items-center gap-2">
          <Button
            :variant="liveEnabled ? 'primary' : 'secondary'"
            data-testid="system-logs-live-toggle"
            size="sm"
            type="button"
            @click="toggleLive"
          >
            <Pause v-if="liveEnabled" class="h-3.5 w-3.5" />
            <Play v-else class="h-3.5 w-3.5" />
            <span>{{ t('logsCenter.system.liveStream') }}</span>
          </Button>

          <span
            :class="
              sseStatus === 'connected'
                ? 'bg-status-success-bg text-status-success border-status-success-border'
                : sseStatus === 'reconnecting'
                  ? 'bg-status-warning-bg text-status-warning border-status-warning-border'
                  : 'bg-inset text-fg-subtle border-line'
            "
            class="inline-flex items-center gap-1.5 rounded-md border px-2 py-1 text-[11px] font-medium"
            data-testid="system-logs-sse-status"
          >
            <span
              :class="
                sseStatus === 'connected'
                  ? 'bg-status-success animate-pulse'
                  : sseStatus === 'reconnecting'
                    ? 'bg-status-warning'
                    : 'bg-fg-subtle'
              "
              class="h-1.5 w-1.5 rounded-full"
            />
            <span>
              {{
                sseStatus === 'connected'
                  ? t('logsCenter.system.liveConnected')
                  : sseStatus === 'reconnecting'
                    ? t('logsCenter.system.liveReconnecting')
                    : t('logsCenter.system.livePaused')
              }}
            </span>
          </span>

          <div class="flex items-center gap-1.5 text-xs text-fg-muted">
            <span class="whitespace-nowrap">{{ t('logsCenter.system.serverLevel') }}:</span>
            <Select
              :disabled="updatingSettings"
              :model-value="serverLevel"
              @update:model-value="handleServerLevelChange(String($event))"
            >
              <SelectTrigger class="h-8 w-26 text-xs" data-testid="server-log-level-select">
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
            <span>{{ t('logsCenter.system.logHttpAll') }}</span>
          </label>
        </div>

        <div class="flex flex-wrap items-center gap-2">
          <Select v-if="selectableFiles.length > 1" v-model="selectedFile">
            <SelectTrigger class="h-8 w-42.5 text-xs font-mono">
              <SelectValue :placeholder="t('logsCenter.system.fileLabel')" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem v-for="f in selectableFiles" :key="f.name" :value="f.name">
                {{ f.name }}
              </SelectItem>
            </SelectContent>
          </Select>

          <Button
            :disabled="downloading"
            data-testid="system-logs-download-btn"
            size="sm"
            type="button"
            variant="secondary"
            @click="handleDownload"
          >
            <Loader2 v-if="downloading" class="h-3.5 w-3.5 animate-spin" />
            <Download v-else class="h-3.5 w-3.5" />
            <span>{{ downloading ? t('logsCenter.system.downloading') : t('logsCenter.system.downloadBtn') }}</span>
          </Button>

          <Button
            :disabled="loading"
            data-testid="system-logs-refresh-btn"
            size="sm"
            type="button"
            variant="secondary"
            @click="loadLogs"
          >
            <RefreshCw :class="{ 'animate-spin': loading }" class="h-3.5 w-3.5" />
            <span>{{ t('logsCenter.system.refresh') }}</span>
          </Button>

          <Button
            :disabled="clearing"
            data-testid="system-logs-clear-btn"
            size="sm"
            type="button"
            variant="danger"
            @click="handleClearBuffer"
          >
            <Trash2 class="h-3.5 w-3.5" />
            <span>{{ t('logsCenter.system.clearBuffer') }}</span>
          </Button>
        </div>
      </div>

      <!-- Filter row -->
      <div class="flex flex-wrap items-center gap-2 pt-2 border-t border-line-subtle">
        <div class="relative flex-1 min-w-52.5">
          <Search class="h-3.5 w-3.5 text-fg-subtle absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
          <Input
            v-model="searchQuery"
            :placeholder="t('logsCenter.system.searchPlaceholder')"
            class="h-8 pl-8 text-xs"
            data-testid="system-logs-search-input"
          />
        </div>

        <Select v-model="filterLevel">
          <SelectTrigger class="h-8 w-31 text-xs" data-testid="system-logs-level-filter">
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

        <Select v-model="filterModule">
          <SelectTrigger class="h-8 w-35 text-xs" data-testid="system-logs-module-filter">
            <SelectValue :placeholder="t('logsCenter.system.moduleFilter')" />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">{{ t('logsCenter.system.moduleAll') }}</SelectItem>
            <SelectItem v-for="mod in moduleOptions" :key="mod" :value="mod">
              {{ mod }}
            </SelectItem>
          </SelectContent>
        </Select>

        <button
          v-if="activeReqId"
          :aria-label="t('logsCenter.system.clearReqId')"
          :title="t('logsCenter.system.clearReqId')"
          class="inline-flex items-center gap-1 rounded-md border border-line-strong bg-active px-2 py-1 text-xs font-mono text-fg hover:bg-hover"
          data-testid="active-reqid-chip"
          type="button"
          @click="activeReqId = ''"
        >
          <span>{{ t('logsCenter.system.reqIdBadge', { id: activeReqId }) }}</span>
          <X class="h-3 w-3" />
        </button>

        <span class="text-[11px] text-fg-subtle ml-auto">
          {{ t('logsCenter.system.bufferStatus', { size: bufferSize, cap: bufferCap, format: logFormat }) }}
        </span>
      </div>
    </div>

    <!-- Entries list -->
    <div class="rounded-md border border-line bg-surface card-shadow overflow-hidden">
      <div v-if="loading && entries.length === 0" class="p-10 text-center text-xs text-fg-muted">
        <Loader2 class="h-5 w-5 animate-spin mx-auto mb-2" />
        <p>{{ t('logsCenter.system.loading') }}</p>
      </div>

      <div v-else-if="filteredEntries.length === 0" class="p-10 text-center text-xs text-fg-subtle">
        {{ t('logsCenter.system.empty') }}
      </div>

      <div v-else class="divide-y divide-line-subtle max-h-[65vh] overflow-y-auto">
        <div
          v-for="item in filteredEntries"
          :key="item.seq"
          class="px-4 py-2.5 hover:bg-hover/60 transition-colors cursor-pointer"
          data-testid="system-log-row"
          @click="expandedSeq = expandedSeq === item.seq ? null : item.seq"
        >
          <div class="flex flex-wrap items-baseline gap-x-2 gap-y-1 font-mono text-xs">
            <span class="text-fg-subtle shrink-0">{{ formatTime(item.time) }}</span>
            <span
              :class="levelBadgeClass(item.level)"
              class="inline-flex items-center rounded border px-1.5 py-0.2 text-[10px] font-semibold uppercase shrink-0"
            >
              {{ item.level }}
            </span>
            <span class="rounded bg-inset border border-line px-1.5 py-0.2 text-[11px] text-fg-muted shrink-0">
              {{ item.module }}
            </span>
            <button
              v-if="item.reqId"
              :title="t('logsCenter.system.reqIdBadge', { id: item.reqId })"
              class="rounded border border-line bg-inset px-1.5 py-0.2 text-[11px] text-status-info hover:border-line-strong shrink-0"
              data-testid="log-reqid-btn"
              type="button"
              @click.stop="activeReqId = activeReqId === item.reqId ? '' : item.reqId || ''"
            >
              {{ item.reqId }}
            </button>
            <span class="text-fg break-all font-sans font-medium">{{ item.message }}</span>
          </div>

          <div
            v-if="item.attrs && Object.keys(item.attrs).length > 0"
            class="mt-1 flex flex-wrap gap-x-3 gap-y-0.5 font-mono text-[11px] text-fg-muted pl-1"
          >
            <span v-for="[k, v] in summarizeAttrs(item.attrs)" :key="k">
              <span class="text-fg-subtle">{{ k }}=</span><span class="text-fg">{{ v }}</span>
            </span>
          </div>

          <div
            v-if="expandedSeq === item.seq"
            class="mt-2 rounded-md border border-line bg-inset p-2.5 font-mono text-[11px] text-fg space-y-2"
            @click.stop
          >
            <div class="flex items-center justify-between">
              <span class="text-fg-subtle">#{{ item.seq }} · {{ item.time }}</span>
              <Button size="sm" type="button" variant="secondary" @click="copyEntry(item)">
                <Check v-if="copiedSeq === item.seq" class="h-3 w-3" />
                <Copy v-else class="h-3 w-3" />
                <span>{{ t('logsCenter.system.copyEntry') }}</span>
              </Button>
            </div>
            <pre class="overflow-x-auto whitespace-pre-wrap break-all text-fg-muted">{{ JSON.stringify(item, null, 2) }}</pre>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

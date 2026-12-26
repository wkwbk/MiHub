<script lang="ts" setup>
import { computed, onMounted, ref, watch } from 'vue';
import { Check, Copy, RefreshCw, Wifi, WifiOff } from '@lucide/vue';
import type { WorkerCommandResult, WorkerInfo, WorkerLogsMeta } from '@/components/agents/types.js';
import TabSkeleton from '@/components/ui/TabSkeleton.vue';
import { Button } from '@/components/ui/button/index.js';
import { SearchInput } from '@/components/ui/search-input/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { useI18n } from '@/i18n/index.js';
import { useSwrCache } from '@/composables/useSwrCache.js';
import { fetchAgentWorkerLogs, fetchAgentWorkers } from '@/lib/agent-api.js';
import { QUERY_KEYS } from '@/lib/query-client.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import { extractErrorMessage } from '@/utils/error-handler.js';

interface WorkersLogsListCache {
  workers: WorkerInfo[];
  selectedWorkerId: string;
}

interface WorkerLogDetailCache {
  lines: string[];
  logsUpdatedAt: string;
  meta: WorkerLogsMeta;
}

const { t, locale } = useI18n();
const { showToast } = useToastStore();
const workersSwr = useSwrCache<WorkersLogsListCache>(QUERY_KEYS.logsWorkers);
const detailSwr = useSwrCache<WorkerLogDetailCache>();

const initialWorkersCache = workersSwr.read();
const hasLoadedWorkers = ref(Boolean(initialWorkersCache));
const workers = ref<WorkerInfo[]>(initialWorkersCache?.workers ?? []);
const selectedWorkerId = ref(initialWorkersCache?.selectedWorkerId ?? '');
const initialDetailCache = selectedWorkerId.value
  ? detailSwr.read(QUERY_KEYS.logsWorkerDetail(selectedWorkerId.value))
  : undefined;
const loadingWorkers = ref(false);
const loadingLogs = ref(false);
const lines = ref<string[]>(initialDetailCache?.lines ?? []);
const logsUpdatedAt = ref(initialDetailCache?.logsUpdatedAt ?? '');
const meta = ref<WorkerLogsMeta>(initialDetailCache?.meta ?? {});
const searchQuery = ref('');
const copied = ref(false);

function formatUpdatedAt(iso?: string): string {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleTimeString(locale.value, { hour12: false });
}

const selectedWorker = computed(() => workers.value.find((w) => w.id === selectedWorkerId.value) || null);

const coreBadges = computed(() => {
  const items: Array<{ key: string; name: string; version: string; running: boolean }> = [];
  const xray = meta.value.cores?.xray;
  if (xray?.version) {
    items.push({
      key: 'xray',
      name: 'Xray',
      version: xray.version,
      running: Boolean(xray.running),
    });
  }
  const singbox = meta.value.cores?.['sing-box'];
  if (singbox?.version) {
    items.push({
      key: 'sing-box',
      name: 'sing-box',
      version: singbox.version,
      running: Boolean(singbox.running),
    });
  }
  return items;
});

const filteredLines = computed(() => {
  const q = searchQuery.value.trim().toLowerCase();
  if (!q) return lines.value;
  return lines.value.filter((line) => line.toLowerCase().includes(q));
});

async function loadWorkers(silent = false): Promise<void> {
  if (!silent) {
    loadingWorkers.value = true;
  }
  try {
    const res = await fetchAgentWorkers<{ success?: boolean; workers?: WorkerInfo[] }>();
    const list = Array.isArray(res?.workers) ? res.workers : [];
    workers.value = list;
    if (!selectedWorkerId.value && list.length > 0) {
      selectedWorkerId.value = list[0].id;
    }
    hasLoadedWorkers.value = true;
    workersSwr.write({
      workers: workers.value,
      selectedWorkerId: selectedWorkerId.value,
    });
  } catch (err) {
    if (!silent) {
      showToast(t('logsCenter.workers.loadFailed', { message: extractErrorMessage(err, 'error') }), 'error');
    }
  } finally {
    hasLoadedWorkers.value = true;
    loadingWorkers.value = false;
  }
}

async function loadSelectedWorkerLogs(refresh = false, silent = false): Promise<void> {
  const targetWorkerId = selectedWorkerId.value;
  if (!targetWorkerId) {
    lines.value = [];
    logsUpdatedAt.value = '';
    meta.value = {};
    return;
  }
  const detailKey = QUERY_KEYS.logsWorkerDetail(targetWorkerId);
  const cachedDetail = !refresh ? detailSwr.read(detailKey) : undefined;
  if (cachedDetail) {
    lines.value = cachedDetail.lines;
    logsUpdatedAt.value = cachedDetail.logsUpdatedAt;
    meta.value = cachedDetail.meta;
    if (detailSwr.isFresh(detailKey)) return;
  }
  const isSilent = silent || Boolean(cachedDetail);
  if (!isSilent) {
    loadingLogs.value = true;
  }
  try {
    const res = await fetchAgentWorkerLogs<{
      success?: boolean;
      lines?: string[];
      logsUpdatedAt?: string;
      cores?: Record<string, { installed?: boolean; running?: boolean; version?: string }>;
      lastError?: string;
      lastCommandResult?: WorkerCommandResult;
      error?: string;
    }>(targetWorkerId, { refresh });
    if (selectedWorkerId.value !== targetWorkerId) return;
    if (res?.success) {
      const nextLines = Array.isArray(res.lines) ? res.lines : [];
      const nextUpdatedAt = typeof res.logsUpdatedAt === 'string' ? res.logsUpdatedAt : '';
      const nextMeta: WorkerLogsMeta = {
        cores: res.cores
          ? {
              ...(res.cores.xray
                ? {
                    xray: {
                      installed: Boolean(res.cores.xray.installed),
                      running: Boolean(res.cores.xray.running),
                      version: res.cores.xray.version,
                    },
                  }
                : {}),
              ...(res.cores['sing-box']
                ? {
                    'sing-box': {
                      installed: Boolean(res.cores['sing-box'].installed),
                      running: Boolean(res.cores['sing-box'].running),
                      version: res.cores['sing-box'].version,
                    },
                  }
                : {}),
            }
          : undefined,
        lastError: res.lastError,
        lastCommandResult: res.lastCommandResult,
      };
      lines.value = nextLines;
      logsUpdatedAt.value = nextUpdatedAt;
      meta.value = nextMeta;
      detailSwr.write(
        {
          lines: nextLines,
          logsUpdatedAt: nextUpdatedAt,
          meta: nextMeta,
        },
        detailKey,
      );
    } else if (!isSilent) {
      showToast(t('logsCenter.workers.loadFailed', { message: res?.error || 'error' }), 'error');
    }
  } catch (err) {
    if (!isSilent) {
      showToast(t('logsCenter.workers.loadFailed', { message: extractErrorMessage(err, 'error') }), 'error');
    }
  } finally {
    loadingLogs.value = false;
  }
}

async function handleCopyAll(): Promise<void> {
  if (filteredLines.value.length === 0) return;
  const ok = await copyTextToClipboard(filteredLines.value.join('\n'));
  if (ok) {
    copied.value = true;
    showToast(t('logsCenter.workers.copied'), 'success');
    setTimeout(() => {
      copied.value = false;
    }, 1500);
  }
}

watch(selectedWorkerId, (nextId) => {
  if (hasLoadedWorkers.value) {
    workersSwr.write({
      workers: workers.value,
      selectedWorkerId: nextId,
    });
  }
  void loadSelectedWorkerLogs(false);
});

onMounted(async () => {
  if (!initialWorkersCache) {
    await loadWorkers(false);
    return;
  }
  if (!workersSwr.isFresh()) {
    void loadWorkers(true);
  }
  if (selectedWorkerId.value) {
    void loadSelectedWorkerLogs(false, true);
  }
});
</script>

<template>
  <div class="space-y-4">
    <TabSkeleton
      v-if="!hasLoadedWorkers && loadingWorkers"
      :label="t('logsCenter.workers.loading')"
      :show-subbar="false"
      data-testid="worker-logs-loading"
      variant="logs"
    />

    <template v-else>
      <div class="bezel-card">
        <div class="bezel-card-inner p-3.5 sm:p-4 space-y-2.5">
          <div class="flex flex-wrap items-center justify-between md:justify-start gap-2">
            <div class="order-1 flex-1 min-w-0 sm:w-60 sm:flex-none">
              <Select v-model="selectedWorkerId" :disabled="workers.length === 0">
                <SelectTrigger data-testid="worker-logs-select" size="sm">
                  <SelectValue :placeholder="t('logsCenter.workers.selectWorker')" />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem v-for="wk in workers" :key="wk.id" :value="wk.id">
                    {{ wk.name || wk.id }} ({{
                      wk.online ? t('logsCenter.workers.online') : t('logsCenter.workers.offline')
                    }})
                  </SelectItem>
                </SelectContent>
              </Select>
            </div>

            <div class="order-2 md:order-3 md:ml-auto flex items-center gap-1.5 shrink-0">
              <Button
                :aria-label="t('logsCenter.workers.copyAll')"
                :disabled="filteredLines.length === 0"
                :title="t('logsCenter.workers.copyAll')"
                class="w-8 px-0 sm:w-auto sm:px-2.5"
                size="sm"
                type="button"
                variant="secondary"
                @click="handleCopyAll"
              >
                <Check v-if="copied" class="h-3.5 w-3.5 shrink-0" />
                <Copy v-else class="h-3.5 w-3.5 shrink-0" />
                <span class="hidden sm:inline">{{ t('logsCenter.workers.copyAll') }}</span>
              </Button>
              <Button
                :aria-label="t('logsCenter.workers.refresh')"
                :disabled="loadingLogs || !selectedWorkerId"
                :title="t('logsCenter.workers.refresh')"
                class="w-8 px-0 sm:w-auto sm:px-2.5"
                size="sm"
                type="button"
                variant="secondary"
                @click="loadSelectedWorkerLogs(true)"
              >
                <RefreshCw :class="{ 'animate-spin': loadingLogs }" class="h-3.5 w-3.5 shrink-0" />
                <span class="hidden sm:inline">{{ t('logsCenter.workers.refresh') }}</span>
              </Button>
            </div>

            <div
              v-if="selectedWorker"
              class="order-3 basis-full md:order-2 md:basis-auto flex flex-wrap items-center gap-2"
              data-testid="worker-logs-status-badges"
            >
              <span
                :class="
                  selectedWorker.online
                    ? 'border-status-success-border bg-status-success-bg text-status-success'
                    : 'border-line bg-canvas/80 dark:bg-inset text-fg-muted'
                "
                class="inline-flex h-7 items-center gap-1.5 rounded-md border px-2.5 text-xs font-medium whitespace-nowrap"
                data-testid="worker-logs-status-badge"
              >
                <Wifi v-if="selectedWorker.online" aria-hidden="true" class="h-3 w-3 text-emerald-500 shrink-0" />
                <WifiOff v-else aria-hidden="true" class="h-3 w-3 text-fg-muted shrink-0" />
                <span>{{
                  selectedWorker.online ? t('logsCenter.workers.online') : t('logsCenter.workers.offline')
                }}</span>
              </span>

              <span
                v-for="core in coreBadges"
                :key="core.key"
                :data-testid="`worker-logs-core-${core.key}`"
                class="inline-flex h-7 items-center gap-1.5 rounded-md border border-line bg-canvas/80 dark:bg-inset px-2.5 text-xs whitespace-nowrap"
              >
                <span
                  :class="core.running ? 'bg-emerald-500' : 'bg-fg-subtle'"
                  class="h-1.5 w-1.5 rounded-full shrink-0"
                />
                <span class="font-medium text-fg">{{ core.name }}</span>
                <span class="font-mono text-[11px] text-fg-muted tabular-nums">{{ core.version }}</span>
                <span aria-hidden="true" class="h-3 w-px bg-line" />
                <span
                  :class="core.running ? 'text-status-success' : 'text-fg-subtle'"
                  class="font-mono text-[11px] font-semibold"
                >
                  {{ core.running ? 'UP' : 'DOWN' }}
                </span>
              </span>
            </div>
          </div>

          <SearchInput
            v-model="searchQuery"
            :clear-label="t('logsCenter.system.clearSearch')"
            :placeholder="t('logsCenter.workers.searchPlaceholder')"
            size="sm"
          />

          <div class="flex flex-wrap items-center justify-between gap-2 text-[11px] text-fg-subtle">
            <span>{{ t('logsCenter.workers.onDemandHint') }}</span>
            <span v-if="lines.length > 0 || logsUpdatedAt" class="font-mono tabular-nums">
              {{ t('logsCenter.workers.linesCount', { count: lines.length }) }}
              <template v-if="logsUpdatedAt">
                · {{ t('logsCenter.workers.updatedAt', { time: formatUpdatedAt(logsUpdatedAt) }) }}</template
              >
            </span>
          </div>

          <div
            v-if="meta.lastError"
            class="rounded-md border border-status-danger-border bg-status-danger-bg px-3 py-2 text-xs text-status-danger font-mono wrap-break-word"
          >
            {{ t('logsCenter.workers.lastError', { msg: meta.lastError }) }}
          </div>
          <div
            v-else-if="meta.lastCommandResult"
            class="rounded-md border border-line bg-inset px-3 py-1.5 text-xs text-fg-muted font-mono wrap-break-word"
          >
            {{
              t('logsCenter.workers.lastCommand', {
                action: meta.lastCommandResult.action,
                status: meta.lastCommandResult.ok ? 'OK' : meta.lastCommandResult.message || 'FAIL',
              })
            }}
          </div>
        </div>
      </div>

      <div class="bezel-card overflow-hidden">
        <div class="bezel-card-inner overflow-hidden">
          <div v-if="loadingWorkers || loadingLogs">
            <TabSkeleton
              :label="t('logsCenter.workers.loading')"
              :list-only="true"
              data-testid="worker-logs-loading"
              variant="logs"
            />
          </div>
          <div v-else-if="workers.length === 0" class="p-10 text-center text-xs text-fg-subtle">
            {{ t('logsCenter.workers.noWorkers') }}
          </div>
          <div v-else-if="filteredLines.length === 0" class="p-10 text-center text-xs text-fg-subtle">
            {{ t('logsCenter.workers.empty') }}
          </div>
          <pre
            v-else
            class="p-4 font-mono text-xs text-fg leading-relaxed whitespace-pre-wrap break-all max-h-[65vh] overflow-y-auto overflow-x-hidden bg-inset"
            >{{ filteredLines.join('\n') }}</pre>
        </div>
      </div>
    </template>
  </div>
</template>

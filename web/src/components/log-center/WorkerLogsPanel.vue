<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue';
import { Check, Copy, Loader2, RefreshCw, Search } from '@lucide/vue';
import type { WorkerCommandResult, WorkerInfo, WorkerLogsMeta } from '@/components/agents/types.js';
import { Button } from '@/components/ui/button/index.js';
import { Input } from '@/components/ui/input/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { useI18n } from '@/i18n/index.js';
import { fetchAgentWorkerLogs, fetchAgentWorkers } from '@/lib/agent-api.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import { extractErrorMessage } from '@/utils/error-handler.js';

const { t, locale } = useI18n();
const { showToast } = useToastStore();

const workers = ref<WorkerInfo[]>([]);
const selectedWorkerId = ref('');
const loadingWorkers = ref(false);
const loadingLogs = ref(false);
const lines = ref<string[]>([]);
const logsUpdatedAt = ref('');
const meta = ref<WorkerLogsMeta>({});
const searchQuery = ref('');
const copied = ref(false);

function formatUpdatedAt(iso?: string): string {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleTimeString(locale.value, { hour12: false });
}

const selectedWorker = computed(() => workers.value.find((w) => w.id === selectedWorkerId.value) || null);

const filteredLines = computed(() => {
  const q = searchQuery.value.trim().toLowerCase();
  if (!q) return lines.value;
  return lines.value.filter((line) => line.toLowerCase().includes(q));
});

async function loadWorkers(): Promise<void> {
  loadingWorkers.value = true;
  try {
    const res = await fetchAgentWorkers<{ success?: boolean; workers?: WorkerInfo[] }>();
    const list = Array.isArray(res?.workers) ? res.workers : [];
    workers.value = list;
    if (!selectedWorkerId.value && list.length > 0) {
      selectedWorkerId.value = list[0].id;
    }
  } catch (err) {
    showToast(
      t('logsCenter.workers.loadFailed', { message: extractErrorMessage(err, 'error') }),
      'error',
    );
  } finally {
    loadingWorkers.value = false;
  }
}

async function loadSelectedWorkerLogs(refresh = false): Promise<void> {
  if (!selectedWorkerId.value) {
    lines.value = [];
    logsUpdatedAt.value = '';
    meta.value = {};
    return;
  }
  loadingLogs.value = true;
  try {
    const res = await fetchAgentWorkerLogs<{
      success?: boolean;
      lines?: string[];
      logsUpdatedAt?: string;
      xrayRunning?: boolean;
      xrayVersion?: string;
      singboxRunning?: boolean;
      singboxVersion?: string;
      lastError?: string;
      lastCommandResult?: WorkerCommandResult;
      error?: string;
    }>(selectedWorkerId.value, { refresh });
    if (res?.success) {
      lines.value = Array.isArray(res.lines) ? res.lines : [];
      logsUpdatedAt.value = typeof res.logsUpdatedAt === 'string' ? res.logsUpdatedAt : '';
      meta.value = {
        xrayRunning: res.xrayRunning,
        xrayVersion: res.xrayVersion,
        singboxRunning: res.singboxRunning,
        singboxVersion: res.singboxVersion,
        lastError: res.lastError,
        lastCommandResult: res.lastCommandResult,
      };
    } else {
      showToast(
        t('logsCenter.workers.loadFailed', { message: res?.error || 'error' }),
        'error',
      );
    }
  } catch (err) {
    showToast(
      t('logsCenter.workers.loadFailed', { message: extractErrorMessage(err, 'error') }),
      'error',
    );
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

watch(selectedWorkerId, () => {
  void loadSelectedWorkerLogs(false);
});

onMounted(async () => {
  await loadWorkers();
});
</script>

<template>
  <div class="space-y-4">
    <div class="rounded-md border border-line bg-surface card-shadow p-4 space-y-3">
      <div class="flex flex-wrap items-center justify-between gap-2.5">
        <div class="flex flex-wrap items-center gap-2">
          <Select v-model="selectedWorkerId" :disabled="workers.length === 0">
            <SelectTrigger class="h-8 w-[240px] text-xs" data-testid="worker-logs-select">
              <SelectValue :placeholder="t('logsCenter.workers.selectWorker')" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem v-for="wk in workers" :key="wk.id" :value="wk.id">
                {{ wk.name || wk.id }} ({{ wk.online ? t('logsCenter.workers.online') : t('logsCenter.workers.offline') }})
              </SelectItem>
            </SelectContent>
          </Select>

          <div v-if="selectedWorker" class="flex flex-wrap items-center gap-1.5 text-[11px] font-mono">
            <span
              :class="
                selectedWorker.online
                  ? 'bg-status-success-bg text-status-success border-status-success-border'
                  : 'bg-inset text-fg-subtle border-line'
              "
              class="rounded border px-2 py-0.5"
            >
              {{ selectedWorker.online ? t('logsCenter.workers.online') : t('logsCenter.workers.offline') }}
            </span>
            <span v-if="meta.xrayVersion" class="rounded border border-line bg-inset px-2 py-0.5 text-fg-muted">
              Xray {{ meta.xrayVersion }} · {{ meta.xrayRunning ? 'UP' : 'DOWN' }}
            </span>
            <span v-if="meta.singboxVersion" class="rounded border border-line bg-inset px-2 py-0.5 text-fg-muted">
              sing-box {{ meta.singboxVersion }} · {{ meta.singboxRunning ? 'UP' : 'DOWN' }}
            </span>
          </div>
        </div>

        <div class="flex items-center gap-2">
          <Button
            :disabled="filteredLines.length === 0"
            size="sm"
            type="button"
            variant="secondary"
            @click="handleCopyAll"
          >
            <Check v-if="copied" class="h-3.5 w-3.5" />
            <Copy v-else class="h-3.5 w-3.5" />
            <span>{{ t('logsCenter.workers.copyAll') }}</span>
          </Button>
          <Button
            :disabled="loadingLogs || !selectedWorkerId"
            size="sm"
            type="button"
            variant="secondary"
            @click="loadSelectedWorkerLogs(true)"
          >
            <RefreshCw :class="{ 'animate-spin': loadingLogs }" class="h-3.5 w-3.5" />
            <span>{{ t('logsCenter.workers.refresh') }}</span>
          </Button>
        </div>
      </div>

      <div class="flex flex-wrap items-center justify-between gap-2 text-[11px] text-fg-subtle">
        <span>{{ t('logsCenter.workers.onDemandHint') }}</span>
        <span v-if="lines.length > 0 || logsUpdatedAt" class="font-mono">
          {{ t('logsCenter.workers.linesCount', { count: lines.length }) }}
          <template v-if="logsUpdatedAt"> · {{ t('logsCenter.workers.updatedAt', { time: formatUpdatedAt(logsUpdatedAt) }) }}</template>
        </span>
      </div>

      <div class="relative">
        <Search class="h-3.5 w-3.5 text-fg-subtle absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
        <Input
          v-model="searchQuery"
          :placeholder="t('logsCenter.workers.searchPlaceholder')"
          class="h-8 pl-8 text-xs"
        />
      </div>

      <div
        v-if="meta.lastError"
        class="rounded-md border border-status-danger-border bg-status-danger-bg px-3 py-2 text-xs text-status-danger font-mono"
      >
        {{ t('logsCenter.workers.lastError', { msg: meta.lastError }) }}
      </div>
      <div
        v-else-if="meta.lastCommandResult"
        class="rounded-md border border-line bg-inset px-3 py-1.5 text-xs text-fg-muted font-mono"
      >
        {{
          t('logsCenter.workers.lastCommand', {
            action: meta.lastCommandResult.action,
            status: meta.lastCommandResult.ok ? 'OK' : meta.lastCommandResult.message || 'FAIL',
          })
        }}
      </div>
    </div>

    <div class="rounded-md border border-line bg-surface card-shadow overflow-hidden">
      <div v-if="loadingWorkers || loadingLogs" class="p-10 text-center text-xs text-fg-muted">
        <Loader2 class="h-5 w-5 animate-spin mx-auto mb-2" />
        <p>{{ t('logsCenter.workers.loading') }}</p>
      </div>
      <div v-else-if="workers.length === 0" class="p-10 text-center text-xs text-fg-subtle">
        {{ t('logsCenter.workers.noWorkers') }}
      </div>
      <div v-else-if="filteredLines.length === 0" class="p-10 text-center text-xs text-fg-subtle">
        {{ t('logsCenter.workers.empty') }}
      </div>
      <pre
        v-else
        class="p-4 font-mono text-xs text-fg leading-relaxed whitespace-pre-wrap break-all max-h-[65vh] overflow-y-auto bg-inset"
      >{{ filteredLines.join('\n') }}</pre>
    </div>
  </div>
</template>

<script lang="ts" setup>
import { computed, ref, watch } from 'vue';
import { Loader2, RefreshCw } from '@lucide/vue';
import { fetchAgentWorkerLogs } from '@/lib/agent-api.js';
import { useI18n } from '@/i18n/index.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { formatCoreVersion } from '../constants.js';
import type { WorkerCommandAction, WorkerCommandResult, WorkerInfo, WorkerLogsMeta } from '../types.js';

const props = defineProps<{
  logsShow: boolean;
  logsWorker: WorkerInfo | null;
  upgradeShow: boolean;
  upgradeWorker: WorkerInfo | null;
  commandBusy: boolean;
}>();

const emit = defineEmits<{
  'update:logsShow': [value: boolean];
  'update:upgradeShow': [value: boolean];
  'confirm-upgrade': [worker: WorkerInfo, action: WorkerCommandAction, proxyPrefix: string, useMasterProxy: boolean];
  flash: [message: string, isError?: boolean];
}>();

const { t } = useI18n();

const upgradeCoreOptions = computed(() => [
  { value: 'upgrade_xray', label: 'Xray-core (VLESS / VMess / Trojan / SS)' },
  { value: 'upgrade_singbox', label: 'sing-box (Hysteria2 / TUIC v5 / AnyTLS)' },
  { value: 'upgrade_worker', label: t('agents.modals.workerLogs.upgradeWorkerOption') },
  { value: 'update_geodata', label: t('agents.modals.workerLogs.updateGeodataOption') },
]);

const logsLoading = ref(false);
const logsLoaded = ref(false);
const logsLines = ref<string[]>([]);
const logsMeta = ref<WorkerLogsMeta>({});
let logsSeq = 0;
const upgradeProxyPrefix = ref('');
const useMasterProxy = ref(false);
const upgradeTarget = ref<WorkerCommandAction>('upgrade_xray');

async function refreshWorkerLogs(seq?: number, forceRefresh = false) {
  if (!props.logsWorker) return;
  const activeSeq = typeof seq === 'number' ? seq : ++logsSeq;
  logsLoading.value = true;
  try {
    const res = await fetchAgentWorkerLogs<{
      success: boolean;
      lines?: string[];
      xrayRunning?: boolean;
      xrayVersion?: string;
      singboxRunning?: boolean;
      singboxVersion?: string;
      lastError?: string;
      lastCommandResult?: WorkerCommandResult;
      error?: string;
    }>(props.logsWorker.id, forceRefresh ? { refresh: true } : undefined);
    if (activeSeq !== logsSeq) return;
    if (res.success) {
      logsLines.value = Array.isArray(res.lines) ? res.lines : [];
      logsMeta.value = {
        xrayRunning: res.xrayRunning,
        xrayVersion: res.xrayVersion,
        singboxRunning: res.singboxRunning,
        singboxVersion: res.singboxVersion,
        lastError: res.lastError,
        lastCommandResult: res.lastCommandResult,
      };
    } else {
      emit('flash', res.error || t('agents.modals.workerLogs.fetchLogsFailed'), true);
    }
  } catch (err) {
    if (activeSeq === logsSeq) {
      emit('flash', err instanceof Error ? err.message : String(err), true);
    }
  } finally {
    if (activeSeq === logsSeq) {
      logsLoaded.value = true;
      logsLoading.value = false;
    }
  }
}

watch(
  () => [props.logsShow, props.logsWorker?.id] as const,
  ([open, workerId]) => {
    if (open && workerId) {
      logsLines.value = [];
      logsMeta.value = {};
      logsLoaded.value = false;
      logsLoading.value = true;
      void refreshWorkerLogs(++logsSeq);
    } else {
      logsSeq += 1;
      logsLoading.value = false;
      logsLoaded.value = Boolean(open && !workerId);
      logsLines.value = [];
      logsMeta.value = {};
    }
  },
  { immediate: true },
);

async function copyWorkerLogs() {
  if (logsLines.value.length === 0) return;
  const ok = await copyTextToClipboard(logsLines.value.join('\n'));
  emit('flash', ok ? t('agents.modals.workerLogs.logsCopied') : t('agents.modals.workerLogs.logsCopyFailed'), !ok);
}

function submitUpgrade() {
  if (!props.upgradeWorker) return;
  emit('confirm-upgrade', props.upgradeWorker, upgradeTarget.value, upgradeProxyPrefix.value, useMasterProxy.value);
}
</script>

<template>
  <!-- Worker Core Logs Modal -->
  <Dialog :open="logsShow" @update:open="(val) => emit('update:logsShow', val)">
    <DialogContent :aria-describedby="undefined" size="4xl">
      <DialogHeader>
        <div class="flex flex-wrap items-center justify-between gap-2.5">
          <div class="min-w-0">
            <DialogTitle class="truncate">
              {{ t('agents.modals.workerLogs.logsTitle', { name: logsWorker?.name || logsWorker?.id || '' }) }}
            </DialogTitle>
            <p class="text-xs text-fg-muted mt-0.5 font-mono">
              <span v-if="logsLoading && !logsLoaded">{{ t('agents.modals.workerLogs.detectingStatus') }}</span>
              <template v-else>
                <span :title="logsMeta.xrayVersion || ''">
                  Xray:
                  {{
                    logsMeta.xrayRunning
                      ? t('agents.modals.workerLogs.running')
                      : t('agents.modals.workerLogs.stopped')
                  }}<span v-if="formatCoreVersion(logsMeta.xrayVersion)">
                    ({{ formatCoreVersion(logsMeta.xrayVersion) }})
                  </span>
                </span>
                <span :title="logsMeta.singboxVersion || ''">
                  · sing-box:
                  {{
                    logsMeta.singboxRunning
                      ? t('agents.modals.workerLogs.running')
                      : t('agents.modals.workerLogs.standby')
                  }}<span v-if="formatCoreVersion(logsMeta.singboxVersion)">
                    ({{ formatCoreVersion(logsMeta.singboxVersion) }})
                  </span>
                </span>
              </template>
            </p>
          </div>
          <div class="flex items-center gap-2 shrink-0">
            <button
              class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
              type="button"
              @click="copyWorkerLogs"
            >
              {{ t('agents.modals.workerLogs.copyLogs') }}
            </button>
            <button
              :disabled="logsLoading"
              class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50"
              type="button"
              @click="refreshWorkerLogs(undefined, true)"
            >
              <RefreshCw :class="logsLoading ? 'animate-spin' : ''" class="h-3 w-3" />
              {{ t('agents.modals.workerLogs.refresh') }}
            </button>
          </div>
        </div>
      </DialogHeader>
      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
        <div class="space-y-2.5 text-xs">
          <div v-if="logsMeta.lastError" class="callout-danger font-mono wrap-break-word">
            {{ t('agents.modals.workerLogs.lastErrorPrefix') }} {{ logsMeta.lastError }}
          </div>
          <div
            v-if="logsMeta.lastCommandResult"
            :class="logsMeta.lastCommandResult.ok ? 'callout-success font-mono' : 'callout-danger font-mono'"
          >
            {{ t('agents.modals.workerLogs.lastCommandResultPrefix') }} [{{ logsMeta.lastCommandResult.action }}]:
            {{
              logsMeta.lastCommandResult.message ||
              (logsMeta.lastCommandResult.ok
                ? t('agents.modals.workerLogs.commandOk')
                : t('agents.modals.workerLogs.commandFail'))
            }}
          </div>
          <pre
            class="max-h-[60vh] overflow-auto rounded-md modal-inset-surface text-fg p-3.5 font-mono text-xs leading-relaxed whitespace-pre"
            >{{
              (logsLoading || !logsLoaded) && logsLines.length === 0
                ? t('agents.modals.workerLogs.loadingLogs')
                : logsLines.length > 0
                  ? logsLines.join('\n')
                  : t('agents.modals.workerLogs.emptyLogs')
            }}</pre>
        </div>
      </div>
      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:logsShow', false)">
          {{ t('agents.modals.workerLogs.close') }}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>

  <!-- Upgrade Core Modal -->
  <Dialog :open="upgradeShow" @update:open="(val) => emit('update:upgradeShow', val)">
    <DialogContent :aria-describedby="undefined" size="md">
      <DialogHeader>
        <DialogTitle>
          {{ t('agents.modals.workerLogs.upgradeTitle', { name: upgradeWorker?.name || '' }) }}
        </DialogTitle>
        <p class="text-xs text-fg-muted mt-0.5">
          {{ t('agents.modals.workerLogs.upgradeSubtitle') }}
        </p>
      </DialogHeader>
      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
        <div class="space-y-3 text-xs">
          <div class="space-y-1">
            <span class="block text-fg-muted">{{ t('agents.modals.workerLogs.selectTargetLabel') }}</span>
            <Select
              :model-value="upgradeTarget"
              @update:model-value="
                (val) => {
                  upgradeTarget = String(val) as typeof upgradeTarget;
                }
              "
            >
              <SelectTrigger size="sm">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem v-for="opt in upgradeCoreOptions" :key="opt.value" :value="opt.value">
                  {{ opt.label }}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div class="modal-section-card rounded-md px-3.5 py-2.5 flex items-center justify-between gap-4">
            <div class="min-w-0">
              <p class="font-medium text-fg">{{ t('agents.modals.workerLogs.useMasterProxyTitle') }}</p>
              <p class="text-[11px] text-fg-muted mt-0.5">
                {{ t('agents.modals.workerLogs.useMasterProxyDesc') }}
              </p>
            </div>
            <Switch v-model="useMasterProxy" :aria-label="t('agents.modals.workerLogs.useMasterProxyTitle')" />
          </div>
          <label v-if="!useMasterProxy" class="block space-y-1">
            <span class="text-fg-muted">{{ t('agents.modals.workerLogs.ghProxyLabel') }}</span>
            <input
              v-model="upgradeProxyPrefix"
              :placeholder="t('agents.modals.workerLogs.ghProxyPlaceholder')"
              class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
              type="text"
            />
          </label>
        </div>
      </div>
      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:upgradeShow', false)">
          {{ t('actions.cancel') }}
        </Button>
        <Button :disabled="commandBusy" type="button" variant="primary" @click="submitUpgrade">
          <Loader2 v-if="commandBusy" class="h-3.5 w-3.5 animate-spin shrink-0" />
          <span>{{ t('agents.modals.workerLogs.dispatchUpgrade') }}</span>
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>

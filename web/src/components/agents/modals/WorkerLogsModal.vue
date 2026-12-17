<script lang="ts" setup>
import { computed, ref, watch } from 'vue';
import { Loader2, RefreshCw, Wifi } from '@lucide/vue';
import { fetchAgentWorkerLogs } from '@/lib/agent-api.js';
import { useI18n } from '@/i18n/index.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Checkbox } from '@/components/ui/checkbox/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import CountryFlag from '@/components/shared/CountryFlag.vue';
import { formatCoreVersion } from '../constants.js';
import type {
  CoreRuntimeStatus,
  WorkerCommandAction,
  WorkerCommandResult,
  WorkerInfo,
  WorkerLogsMeta,
} from '../types.js';

const props = withDefaults(
  defineProps<{
    logsShow: boolean;
    logsWorker: WorkerInfo | null;
    upgradeShow: boolean;
    upgradeWorker: WorkerInfo | null;
    upgradeWorkers?: WorkerInfo[];
    commandBusy: boolean;
  }>(),
  {
    upgradeWorkers: () => [],
  },
);

const emit = defineEmits<{
  'update:logsShow': [value: boolean];
  'update:upgradeShow': [value: boolean];
  'confirm-upgrade': [worker: WorkerInfo, action: WorkerCommandAction, proxyPrefix: string, useMasterProxy: boolean];
  'confirm-batch-upgrade': [
    workers: WorkerInfo[],
    action: WorkerCommandAction,
    proxyPrefix: string,
    useMasterProxy: boolean,
  ];
  flash: [message: string, isError?: boolean];
}>();

const { t } = useI18n();

const upgradeCoreOptions = computed(() => [
  { value: 'upgrade_worker', label: t('agents.modals.workerLogs.upgradeWorkerOption') },
  { value: 'upgrade_xray', label: 'Xray-core (VLESS / VMess / Trojan / SS)' },
  { value: 'upgrade_singbox', label: 'sing-box (Hysteria2 / TUIC v5 / AnyTLS)' },
  { value: 'update_geodata', label: t('agents.modals.workerLogs.updateGeodataOption') },
]);

const logsLoading = ref(false);
const logsLoaded = ref(false);
const logsLines = ref<string[]>([]);
const logsMeta = ref<WorkerLogsMeta>({});
let logsSeq = 0;
const upgradeProxyPrefix = ref('');
const useMasterProxy = ref(false);
const upgradeTarget = ref<WorkerCommandAction>('upgrade_worker');

const isBatchUpgrade = computed(() => !props.upgradeWorker);
const onlineUpgradeWorkers = computed(() => props.upgradeWorkers.filter((w) => w.online));
const offlineUpgradeWorkersCount = computed(() => props.upgradeWorkers.length - onlineUpgradeWorkers.value.length);
const selectedUpgradeWorkerIds = ref<string[]>([]);
const selectedUpgradeWorkers = computed(() =>
  onlineUpgradeWorkers.value.filter((w) => selectedUpgradeWorkerIds.value.includes(w.id)),
);
const allOnlineSelected = computed(
  () =>
    onlineUpgradeWorkers.value.length > 0 && selectedUpgradeWorkers.value.length === onlineUpgradeWorkers.value.length,
);

watch(
  () => [props.upgradeShow, props.upgradeWorker?.id] as const,
  ([open, workerId]) => {
    if (open && !workerId) {
      selectedUpgradeWorkerIds.value = onlineUpgradeWorkers.value.map((w) => w.id);
    }
  },
  { immediate: true },
);

function toggleUpgradeWorker(workerId: string) {
  if (selectedUpgradeWorkerIds.value.includes(workerId)) {
    selectedUpgradeWorkerIds.value = selectedUpgradeWorkerIds.value.filter((id) => id !== workerId);
  } else {
    selectedUpgradeWorkerIds.value = [...selectedUpgradeWorkerIds.value, workerId];
  }
}

function toggleSelectAllOnline() {
  if (allOnlineSelected.value) {
    selectedUpgradeWorkerIds.value = [];
  } else {
    selectedUpgradeWorkerIds.value = onlineUpgradeWorkers.value.map((w) => w.id);
  }
}

async function refreshWorkerLogs(seq?: number, forceRefresh = false) {
  if (!props.logsWorker) return;
  const activeSeq = typeof seq === 'number' ? seq : ++logsSeq;
  logsLoading.value = true;
  try {
    const res = await fetchAgentWorkerLogs<{
      success: boolean;
      lines?: string[];
      cores?: Record<string, CoreRuntimeStatus>;
      lastError?: string;
      lastCommandResult?: WorkerCommandResult;
      error?: string;
    }>(props.logsWorker.id, forceRefresh ? { refresh: true } : undefined);
    if (activeSeq !== logsSeq) return;
    if (res.success) {
      logsLines.value = Array.isArray(res.lines) ? res.lines : [];
      logsMeta.value = {
        cores: res.cores,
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
  if (isBatchUpgrade.value) {
    if (selectedUpgradeWorkers.value.length === 0) return;
    emit(
      'confirm-batch-upgrade',
      selectedUpgradeWorkers.value,
      upgradeTarget.value,
      upgradeProxyPrefix.value,
      useMasterProxy.value,
    );
    return;
  }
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
                <span :title="logsMeta.cores?.xray?.version || ''">
                  Xray:
                  {{
                    logsMeta.cores?.xray?.running
                      ? t('agents.modals.workerLogs.running')
                      : t('agents.modals.workerLogs.stopped')
                  }}<span v-if="formatCoreVersion(logsMeta.cores?.xray?.version)">
                    ({{ formatCoreVersion(logsMeta.cores?.xray?.version) }})
                  </span>
                </span>
                <span :title="logsMeta.cores?.['sing-box']?.version || ''">
                  · sing-box:
                  {{
                    logsMeta.cores?.['sing-box']?.running
                      ? t('agents.modals.workerLogs.running')
                      : t('agents.modals.workerLogs.standby')
                  }}<span v-if="formatCoreVersion(logsMeta.cores?.['sing-box']?.version)">
                    ({{ formatCoreVersion(logsMeta.cores?.['sing-box']?.version) }})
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
          {{
            isBatchUpgrade
              ? t('agents.modals.workerLogs.upgradeAllTitle')
              : t('agents.modals.workerLogs.upgradeTitle', { name: upgradeWorker?.name || '' })
          }}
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
          <div v-if="isBatchUpgrade" class="space-y-1.5">
            <div class="flex items-center justify-between gap-2">
              <span class="text-fg-muted">
                {{
                  t('agents.modals.workerLogs.batchTargetsLabel', {
                    selected: selectedUpgradeWorkers.length,
                    online: onlineUpgradeWorkers.length,
                  })
                }}
              </span>
              <button
                v-if="onlineUpgradeWorkers.length > 0"
                class="text-[11px] font-medium text-fg-muted hover:text-fg transition-colors cursor-pointer"
                data-testid="batch-upgrade-toggle-all"
                type="button"
                @click="toggleSelectAllOnline"
              >
                {{
                  allOnlineSelected
                    ? t('agents.modals.workerLogs.deselectAll')
                    : t('agents.modals.workerLogs.selectAllOnline')
                }}
              </button>
            </div>
            <div v-if="onlineUpgradeWorkers.length > 0" class="flex flex-wrap gap-1.5 max-h-36 overflow-y-auto">
              <label
                v-for="wk in onlineUpgradeWorkers"
                :key="wk.id"
                class="inline-flex h-7 items-center gap-1.5 px-2.5 rounded-md border border-line bg-surface cursor-pointer select-none"
              >
                <Checkbox
                  :model-value="selectedUpgradeWorkerIds.includes(wk.id)"
                  @update:model-value="toggleUpgradeWorker(wk.id)"
                />
                <Wifi aria-hidden="true" class="h-3.5 w-3.5 text-emerald-500 shrink-0" />
                <CountryFlag :code="wk.region" size="xs" />
                <span class="text-fg">{{ wk.name }}</span>
              </label>
            </div>
            <p v-else class="text-[11px] text-fg-muted">
              {{ t('agents.modals.workerLogs.batchNoOnline') }}
            </p>
            <p v-if="offlineUpgradeWorkersCount > 0" class="text-[11px] text-fg-muted">
              {{ t('agents.modals.workerLogs.batchSkippedOffline', { count: offlineUpgradeWorkersCount }) }}
            </p>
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
        <Button
          :disabled="commandBusy || (isBatchUpgrade && selectedUpgradeWorkers.length === 0)"
          data-testid="upgrade-dispatch-btn"
          type="button"
          variant="primary"
          @click="submitUpgrade"
        >
          <Loader2 v-if="commandBusy" class="h-3.5 w-3.5 animate-spin shrink-0" />
          <span>
            {{
              isBatchUpgrade
                ? t('agents.modals.workerLogs.dispatchUpgradeBatch', { count: selectedUpgradeWorkers.length })
                : t('agents.modals.workerLogs.dispatchUpgrade')
            }}
          </span>
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>

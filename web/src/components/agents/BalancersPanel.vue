<script lang="ts" setup>
import { reactive, ref, watch } from 'vue';
import { Activity, GitFork, Pencil, Plus, Save, Trash2 } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { confirmAction } from '@/composables/useConfirm.js';
import { deleteAgentBalancer, saveAgentObservatory, toggleAgentBalancer } from '@/lib/agent-api.js';
import { Button } from '@/components/ui/button/index.js';
import {
  Dialog,
  DialogBody,
  DialogCloseButton,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { DEFAULT_PROBE_URL } from '@/core/domain/default-settings.js';
import { splitCommaList } from './constants.js';
import type { BalancerSpec, ObservatoryConfig, WorkerInfo } from './types.js';

const props = defineProps<{
  balancers: BalancerSpec[];
  observatory: ObservatoryConfig;
  workers: WorkerInfo[];
}>();

const emit = defineEmits<{
  create: [];
  edit: [balancer: BalancerSpec];
  refresh: [];
  flash: [message: string, isError?: boolean];
}>();

const { t } = useI18n();
const togglingId = ref('');
const savingObs = ref(false);
const obsModalOpen = ref(false);

const obsForm = reactive({
  enabled: false,
  probeUrl: DEFAULT_PROBE_URL,
  probeInterval: '1m',
  enableConcurrency: false,
  subjectSelectorText: '',
});

function syncObsForm(val?: ObservatoryConfig) {
  obsForm.enabled = Boolean(val?.enabled);
  obsForm.probeUrl = val?.probeUrl || DEFAULT_PROBE_URL;
  obsForm.probeInterval = val?.probeInterval || '1m';
  obsForm.enableConcurrency = Boolean(val?.enableConcurrency);
  obsForm.subjectSelectorText = (val?.subjectSelector || []).join(', ');
}

function openObsModal() {
  syncObsForm(props.observatory);
  obsModalOpen.value = true;
}

watch(
  () => props.observatory,
  (val) => {
    if (!obsModalOpen.value) {
      syncObsForm(val);
    }
  },
  { immediate: true, deep: true },
);

function workerNameById(id: string): string {
  return props.workers.find((w) => w.id === id)?.name || id;
}

async function saveObservatory() {
  savingObs.value = true;
  try {
    const res = await saveAgentObservatory<{ success: boolean; error?: string }>({
      enabled: obsForm.enabled,
      probeUrl: obsForm.probeUrl.trim() || DEFAULT_PROBE_URL,
      probeInterval: obsForm.probeInterval.trim() || '1m',
      enableConcurrency: obsForm.enableConcurrency,
      subjectSelector: splitCommaList(obsForm.subjectSelectorText),
    });
    if (res.success) {
      obsModalOpen.value = false;
      emit('flash', t('agents.balancers.obsSaveSuccess'));
      emit('refresh');
    } else {
      emit('flash', res.error || t('agents.balancers.obsSaveFailed'), true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    savingObs.value = false;
  }
}

async function toggleBalancer(b: BalancerSpec) {
  togglingId.value = b.id;
  try {
    const nextEnabled = !b.enabled;
    const res = await toggleAgentBalancer<{ success: boolean; error?: string }>(b.id, nextEnabled);
    if (res.success) {
      emit(
        'flash',
        t('agents.balancers.toggleSuccess', {
          tag: b.tag,
          action: nextEnabled ? t('agents.balancers.actionEnable') : t('agents.balancers.actionDisable'),
        }),
      );
      emit('refresh');
    } else {
      emit('flash', res.error || t('agents.balancers.toggleFailed'), true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    togglingId.value = '';
  }
}

async function deleteBalancer(b: BalancerSpec) {
  const confirmed = await confirmAction({
    title: t('agents.balancers.deleteConfirmTitle'),
    message: t('agents.balancers.deleteConfirmMessage', { tag: b.tag }),
    confirmText: t('agents.balancers.delete'),
    variant: 'danger',
  });
  if (!confirmed) return;
  try {
    const res = await deleteAgentBalancer<{ success: boolean; error?: string }>(b.id);
    if (res.success) {
      emit('flash', t('agents.balancers.deleteSuccess', { tag: b.tag }));
      emit('refresh');
    } else {
      emit('flash', res.error || t('agents.balancers.deleteFailed'), true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  }
}
</script>

<template>
  <div class="space-y-4 text-xs">
    <!-- Top Bar Card (Sub-tabs + Balancers Toolbar) -->
    <div class="bezel-card">
      <div class="bezel-card-inner p-3.5 sm:p-4 space-y-3">
        <div v-if="$slots.subtabs" class="border-b border-line pb-3">
          <slot name="subtabs" />
        </div>

        <div class="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-2.5">
          <div class="text-fg-muted">
            {{ t('agents.balancers.headerTipPrefix') }}<code class="px-1 rounded-sm bg-hover">balancer:&lt;tag&gt;</code
            >{{ t('agents.balancers.headerTipSuffix') }}
          </div>
          <div class="flex flex-wrap items-center gap-2 w-full sm:w-auto sm:shrink-0">
            <button
              class="flex-1 sm:flex-none inline-flex h-8 px-3 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors cursor-pointer"
              data-testid="open-observatory-modal-btn"
              type="button"
              @click="openObsModal"
            >
              <Activity class="h-3.5 w-3.5 shrink-0" />
              <span>{{ t('agents.balancers.obsConfigBtn') }}</span>
              <span
                :class="observatory?.enabled ? 'bg-emerald-500' : 'bg-fg-subtle'"
                class="h-1.5 w-1.5 rounded-full shrink-0"
              />
            </button>
            <button
              class="flex-1 sm:flex-none inline-flex h-8 px-3 justify-center shrink-0 items-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors cursor-pointer"
              type="button"
              @click="emit('create')"
            >
              <Plus class="h-3.5 w-3.5" />
              {{ t('agents.balancers.createBalancer') }}
            </button>
          </div>
        </div>
      </div>
    </div>

    <div v-if="balancers.length === 0" class="bezel-card">
      <div class="bezel-card-inner py-10 px-4 flex flex-col items-center justify-center text-center gap-3">
        <div class="h-10 w-10 rounded-full border border-line bg-inset flex items-center justify-center text-fg-muted">
          <GitFork class="h-5 w-5" />
        </div>
        <div class="space-y-1 max-w-md">
          <p class="text-sm font-medium text-fg">{{ t('agents.balancers.emptyTitle') }}</p>
          <p class="text-xs text-fg-muted">
            {{ t('agents.balancers.emptyDescPrefix') }}<code class="px-1 rounded-sm bg-hover">hk-</code
            >{{ t('agents.balancers.emptyDescSuffix') }}
          </p>
        </div>
      </div>
    </div>

    <div v-else class="bezel-card overflow-hidden">
      <div class="bezel-card-inner overflow-hidden">
        <div class="overflow-x-auto">
          <table class="w-full text-left text-xs border-collapse">
            <thead>
              <tr class="border-b border-line bg-inset/60 text-[11px] text-fg-muted">
                <th class="py-2.5 px-3 font-medium">Balancer Tag</th>
                <th class="py-2.5 px-3 font-medium">{{ t('agents.balancers.colStrategy') }}</th>
                <th class="py-2.5 px-3 font-medium">{{ t('agents.balancers.colSelector') }}</th>
                <th class="py-2.5 px-3 font-medium">{{ t('agents.balancers.colFallback') }}</th>
                <th class="py-2.5 px-3 font-medium">{{ t('agents.balancers.colWorkers') }}</th>
                <th class="w-16 py-2.5 px-3 font-medium">{{ t('agents.balancers.colEnabled') }}</th>
                <th class="py-2.5 px-3 font-medium text-right">{{ t('agents.balancers.colActions') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="b in balancers"
                :key="b.id"
                :class="b.enabled ? '' : 'opacity-65'"
                class="border-b border-line-subtle last:border-b-0 hover:bg-hover/40 transition-colors"
              >
                <td class="py-2.5 px-3">
                  <div class="font-mono font-semibold text-fg">{{ b.tag }}</div>
                  <div v-if="b.remark" class="text-[11px] text-fg-muted">{{ b.remark }}</div>
                </td>
                <td class="py-2.5 px-3 whitespace-nowrap">
                  <span class="px-1.5 py-0.5 rounded-sm border border-line bg-hover font-mono text-[11px] text-fg">
                    {{ b.strategy }}
                  </span>
                </td>
                <td class="py-2.5 px-3 font-mono text-[11px] text-fg-muted">
                  <span
                    v-for="sel in b.selector || []"
                    :key="sel"
                    class="mr-1 inline-flex px-1.5 py-0.5 rounded-sm border border-line bg-inset text-fg"
                  >
                    {{ sel }}*
                  </span>
                </td>
                <td class="py-2.5 px-3 font-mono text-fg-muted">{{ b.fallbackTag || '-' }}</td>
                <td class="py-2.5 px-3">
                  <span
                    v-if="b.applyAllWorkers"
                    class="inline-flex items-center px-2 py-0.5 rounded-sm border border-status-success-border bg-status-success-bg text-status-success text-[11px]"
                  >
                    {{ t('agents.balancers.allWorkersCount', { count: workers.length }) }}
                  </span>
                  <div v-else-if="(b.workerIds || []).length > 0" class="flex flex-wrap gap-1">
                    <span
                      v-for="wid in b.workerIds || []"
                      :key="wid"
                      class="px-1.5 py-0.5 rounded-sm border border-line bg-inset/60 text-fg text-[11px]"
                    >
                      {{ workerNameById(wid) }}
                    </span>
                  </div>
                  <span v-else class="text-fg-muted">{{ t('agents.balancers.unmounted') }}</span>
                </td>
                <td class="py-2.5 px-3 whitespace-nowrap align-middle">
                  <Switch
                    :aria-label="t('agents.balancers.toggleAria', { tag: b.tag })"
                    :disabled="togglingId === b.id"
                    :model-value="b.enabled"
                    @update:model-value="toggleBalancer(b)"
                  />
                </td>
                <td class="py-2.5 px-3 text-right whitespace-nowrap space-x-1.5">
                  <button
                    class="inline-flex h-7 px-2.5 items-center gap-1 rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
                    type="button"
                    @click="emit('edit', b)"
                  >
                    <Pencil class="h-3 w-3" />
                    {{ t('agents.balancers.edit') }}
                  </button>
                  <button
                    class="inline-flex h-7 px-2.5 items-center gap-1 rounded-md border border-line bg-transparent text-xs font-medium text-status-danger hover:border-status-danger-border hover:bg-status-danger-bg transition-colors"
                    type="button"
                    @click="deleteBalancer(b)"
                  >
                    <Trash2 class="h-3 w-3" />
                    {{ t('agents.balancers.delete') }}
                  </button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </div>

    <!-- Observatory Configuration Modal -->
    <Dialog v-model:open="obsModalOpen">
      <DialogContent :aria-describedby="undefined" size="md">
        <DialogHeader>
          <div class="flex items-start justify-between gap-3">
            <div class="min-w-0">
              <DialogTitle class="flex items-center gap-2 text-base font-semibold text-fg">
                <Activity class="h-4 w-4 text-fg-muted shrink-0" />
                <span>{{ t('agents.balancers.obsTitle') }}</span>
              </DialogTitle>
              <p class="text-xs text-fg-muted mt-1 leading-relaxed">
                {{ t('agents.balancers.obsDescPrefix') }}<code class="px-1 rounded-sm bg-hover">leastPing</code
                >{{ t('agents.balancers.obsDescMid') }}<code class="px-1 rounded-sm bg-hover">leastLoad</code
                >{{ t('agents.balancers.obsDescSuffix') }}
              </p>
            </div>
            <DialogCloseButton @click="obsModalOpen = false" />
          </div>
        </DialogHeader>

        <DialogBody class="p-0 sm:p-0">
          <div class="bezel-sections text-xs">
            <div class="flex items-center justify-between gap-3">
              <span class="font-medium text-fg">{{ t('agents.balancers.obsGlobalEnable') }}</span>
              <Switch v-model="obsForm.enabled" />
            </div>

            <div class="grid grid-cols-1 sm:grid-cols-3 gap-3 items-end">
              <div class="sm:col-span-2 space-y-1.5">
                <label class="block text-[11px] font-medium text-fg-muted">{{
                  t('agents.balancers.probeUrlLabel')
                }}</label>
                <input
                  v-model="obsForm.probeUrl"
                  :placeholder="t('agents.balancers.probeUrlPlaceholder')"
                  class="w-full h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
                  type="text"
                />
              </div>
              <div class="space-y-1.5">
                <label class="block text-[11px] font-medium text-fg-muted">{{
                  t('agents.balancers.probeIntervalLabel')
                }}</label>
                <input
                  v-model="obsForm.probeInterval"
                  :placeholder="t('agents.balancers.probeIntervalPlaceholder')"
                  class="w-full h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
                  type="text"
                />
              </div>
            </div>

            <div class="flex items-center justify-between gap-3">
              <span class="font-medium text-fg">{{ t('agents.balancers.concurrentProbe') }}</span>
              <Switch v-model="obsForm.enableConcurrency" />
            </div>
          </div>
        </DialogBody>

        <DialogFooter>
          <Button type="button" variant="secondary" @click="obsModalOpen = false">
            {{ t('agents.balancers.obsCancel') }}
          </Button>
          <Button :disabled="savingObs" type="button" @click="saveObservatory">
            <Save class="h-3.5 w-3.5" />
            <span>{{ savingObs ? t('agents.balancers.saving') : t('agents.balancers.saveObsConfig') }}</span>
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  </div>
</template>

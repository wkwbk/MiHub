<script setup lang="ts">
import { reactive, ref, watch } from 'vue';
import { Activity, GitFork, Pencil, Plus, Save, Trash2 } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { deleteAgentBalancer, saveAgentObservatory, toggleAgentBalancer } from '@/lib/agent-api.js';
import { Switch } from '@/components/ui/switch/index.js';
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

const obsForm = reactive({
  enabled: false,
  probeUrl: 'https://www.gstatic.com/generate_204',
  probeInterval: '1m',
  enableConcurrency: false,
  subjectSelectorText: '',
});

watch(
  () => props.observatory,
  (val) => {
    obsForm.enabled = Boolean(val?.enabled);
    obsForm.probeUrl = val?.probeUrl || 'https://www.gstatic.com/generate_204';
    obsForm.probeInterval = val?.probeInterval || '1m';
    obsForm.enableConcurrency = Boolean(val?.enableConcurrency);
    obsForm.subjectSelectorText = (val?.subjectSelector || []).join(', ');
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
      probeUrl: obsForm.probeUrl.trim() || 'https://www.gstatic.com/generate_204',
      probeInterval: obsForm.probeInterval.trim() || '1m',
      enableConcurrency: obsForm.enableConcurrency,
      subjectSelector: splitCommaList(obsForm.subjectSelectorText),
    });
    if (res.success) {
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
    <!-- Observatory Settings Card -->
    <div class="rounded-md border border-line bg-surface card-shadow p-3.5 sm:p-4 space-y-3">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div class="flex items-start sm:items-center gap-2 min-w-0">
          <Activity class="h-4 w-4 text-fg-muted shrink-0 mt-0.5 sm:mt-0" />
          <div>
            <div class="font-semibold text-fg">{{ t('agents.balancers.obsTitle') }}</div>
            <div class="text-[11px] text-fg-muted">
              {{ t('agents.balancers.obsDescPrefix') }}<code class="px-1 rounded bg-hover">leastPing</code>{{ t('agents.balancers.obsDescMid') }}<code class="px-1 rounded bg-hover">leastLoad</code>{{ t('agents.balancers.obsDescSuffix') }}
            </div>
          </div>
        </div>
        <div class="flex flex-wrap items-center justify-between sm:justify-end gap-3 w-full sm:w-auto">
          <label class="inline-flex items-center gap-2.5 cursor-pointer select-none">
            <Switch v-model="obsForm.enabled" />
            <span class="text-xs sm:text-sm font-medium text-fg-muted whitespace-nowrap shrink-0">{{ t('agents.balancers.obsGlobalEnable') }}</span>
          </label>
          <button
            type="button"
            :disabled="savingObs"
            class="inline-flex h-8 px-3 items-center gap-1.5 rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover disabled:opacity-50 transition-colors"
            @click="saveObservatory"
          >
            <Save class="h-3.5 w-3.5" />
            {{ savingObs ? t('agents.balancers.saving') : t('agents.balancers.saveObsConfig') }}
          </button>
        </div>
      </div>
      <div class="grid grid-cols-1 sm:grid-cols-4 gap-2.5 items-center">
        <input
          v-model="obsForm.probeUrl"
          type="text"
          :placeholder="t('agents.balancers.probeUrlPlaceholder')"
          class="sm:col-span-2 h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
        />
        <input
          v-model="obsForm.probeInterval"
          type="text"
          :placeholder="t('agents.balancers.probeIntervalPlaceholder')"
          class="h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
        />
        <div class="px-1">
          <label class="inline-flex items-center gap-2.5 cursor-pointer select-none">
            <Switch v-model="obsForm.enableConcurrency" />
            <span class="text-xs sm:text-sm font-medium text-fg-muted whitespace-nowrap shrink-0">{{ t('agents.balancers.concurrentProbe') }}</span>
          </label>
        </div>
      </div>
    </div>

    <!-- Balancers Header Card -->
    <div class="rounded-md border border-line bg-surface card-shadow p-3.5 sm:p-4">
      <div class="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-2.5">
        <div class="text-fg-muted">
          {{ t('agents.balancers.headerTipPrefix') }}<code class="px-1 rounded bg-hover">balancer:&lt;tag&gt;</code>{{ t('agents.balancers.headerTipSuffix') }}
        </div>
        <button
          type="button"
          class="inline-flex h-8 px-3 w-full sm:w-auto justify-center shrink-0 items-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors"
          @click="emit('create')"
        >
          <Plus class="h-3.5 w-3.5" />
          {{ t('agents.balancers.createBalancer') }}
        </button>
      </div>
    </div>

    <div
      v-if="balancers.length === 0"
      class="py-10 px-4 flex flex-col items-center justify-center text-center gap-3 rounded-md border border-line bg-surface card-shadow"
    >
      <div class="h-10 w-10 rounded-full border border-line bg-inset flex items-center justify-center text-fg-muted">
        <GitFork class="h-5 w-5" />
      </div>
      <div class="space-y-1 max-w-md">
        <p class="text-sm font-medium text-fg">{{ t('agents.balancers.emptyTitle') }}</p>
        <p class="text-xs text-fg-muted">
          {{ t('agents.balancers.emptyDescPrefix') }}<code class="px-1 rounded bg-hover">hk-</code>{{ t('agents.balancers.emptyDescSuffix') }}
        </p>
      </div>
    </div>

    <div v-else class="rounded-md border border-line bg-surface card-shadow overflow-hidden">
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
              class="border-b border-line/60 last:border-b-0 hover:bg-hover/40 transition-colors"
              :class="b.enabled ? '' : 'opacity-65'"
            >
              <td class="py-2.5 px-3">
                <div class="font-mono font-semibold text-fg">{{ b.tag }}</div>
                <div v-if="b.remark" class="text-[11px] text-fg-muted">{{ b.remark }}</div>
              </td>
              <td class="py-2.5 px-3 whitespace-nowrap">
                <span class="px-1.5 py-0.5 rounded border border-line bg-hover font-mono text-[11px] text-fg">
                  {{ b.strategy }}
                </span>
              </td>
              <td class="py-2.5 px-3 font-mono text-[11px] text-fg-muted">
                <span
                  v-for="sel in b.selector || []"
                  :key="sel"
                  class="mr-1 inline-flex px-1.5 py-0.5 rounded border border-line bg-inset text-fg"
                >
                  {{ sel }}*
                </span>
              </td>
              <td class="py-2.5 px-3 font-mono text-fg-muted">{{ b.fallbackTag || '-' }}</td>
              <td class="py-2.5 px-3">
                <span
                  v-if="b.applyAllWorkers"
                  class="inline-flex items-center px-2 py-0.5 rounded-md border border-status-success-border bg-status-success-bg text-status-success text-[11px]"
                >
                  {{ t('agents.balancers.allWorkersCount', { count: workers.length }) }}
                </span>
                <div v-else-if="(b.workerIds || []).length > 0" class="flex flex-wrap gap-1">
                  <span
                    v-for="wid in b.workerIds || []"
                    :key="wid"
                    class="px-1.5 py-0.5 rounded border border-line bg-inset/60 text-fg text-[11px]"
                  >
                    {{ workerNameById(wid) }}
                  </span>
                </div>
                <span v-else class="text-fg-muted">{{ t('agents.balancers.unmounted') }}</span>
              </td>
              <td class="py-2.5 px-3 whitespace-nowrap align-middle">
                <Switch
                  :model-value="b.enabled"
                  :disabled="togglingId === b.id"
                  :aria-label="t('agents.balancers.toggleAria', { tag: b.tag })"
                  @update:model-value="toggleBalancer(b)"
                />
              </td>
              <td class="py-2.5 px-3 text-right whitespace-nowrap space-x-1.5">
                <button
                  type="button"
                  class="inline-flex h-7 px-2.5 items-center gap-1 rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
                  @click="emit('edit', b)"
                >
                  <Pencil class="h-3 w-3" /> {{ t('agents.balancers.edit') }}
                </button>
                <button
                  type="button"
                  class="inline-flex h-7 px-2.5 items-center gap-1 rounded-md border border-line bg-transparent text-xs font-medium text-status-danger hover:border-status-danger-border hover:bg-status-danger-bg transition-colors"
                  @click="deleteBalancer(b)"
                >
                  <Trash2 class="h-3 w-3" /> {{ t('agents.balancers.delete') }}
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
  </div>
</template>

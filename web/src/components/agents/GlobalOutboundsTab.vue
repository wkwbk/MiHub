<script lang="ts" setup>
import { computed, ref } from 'vue';
import { Activity, Globe2, Pencil, Plus, Trash2, Zap } from '@lucide/vue';
import { Button } from '@/components/ui/button/index.js';
import EmptyState from '@/components/ui/EmptyState.vue';
import { SearchInput } from '@/components/ui/search-input/index.js';
import { useI18n } from '@/i18n/index.js';
import { confirmAction } from '@/composables/useConfirm.js';
import { deleteAgentOutbound, testAgentOutbounds, toggleAgentOutbound } from '@/lib/agent-api.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Badge } from '@/components/ui/badge/index.js';
import PanelHeaderCard from '@/components/shared/PanelHeaderCard.vue';
import CountryFlag from '@/components/shared/CountryFlag.vue';
import TabSkeleton from '@/components/ui/TabSkeleton.vue';
import { formatIPStrategyLabel, formatLatencyBadgeClass } from './constants.js';
import type { GlobalOutboundSpec, OutboundTestResult, WorkerInfo } from './types.js';

const props = defineProps<{
  outbounds: GlobalOutboundSpec[];
  workers: WorkerInfo[];
  loading?: boolean;
}>();

const emit = defineEmits<{
  create: [];
  edit: [ob: GlobalOutboundSpec];
  refresh: [];
  flash: [message: string, isError?: boolean];
}>();

const { t } = useI18n();
const searchQuery = ref('');
const togglingId = ref('');
const testingId = ref('');
const testingAll = ref(false);
const localTests = ref<Record<string, OutboundTestResult>>({});

function getTestResult(ob: GlobalOutboundSpec): OutboundTestResult | undefined {
  return localTests.value[ob.id] || ob.lastTest;
}

async function testGlobalOutbounds(ids?: string[]) {
  if (ids?.length === 1) {
    testingId.value = ids[0];
  } else {
    testingAll.value = true;
  }
  try {
    const res = await testAgentOutbounds<{ success: boolean; results?: OutboundTestResult[]; error?: string }>({
      ids: ids || [],
    });
    if (!res.success) {
      emit('flash', res.error || t('agents.outbounds.testFailed'), true);
      return;
    }
    const next = { ...localTests.value };
    for (const r of res.results || []) {
      if (r.id) next[r.id] = r;
    }
    localTests.value = next;
    const okCount = (res.results || []).filter((r) => r.ok).length;
    emit('flash', t('agents.outbounds.testDone', { ok: okCount, total: (res.results || []).length }));
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    testingId.value = '';
    testingAll.value = false;
  }
}

const filteredOutbounds = computed(() => {
  const q = searchQuery.value.trim().toLowerCase();
  if (!q) return props.outbounds;
  return props.outbounds.filter((ob) => {
    const hay = `${ob.tag} ${ob.protocol} ${ob.remark || ''}`.toLowerCase();
    return hay.includes(q);
  });
});

function workerNameById(id: string): string {
  return props.workers.find((w) => w.id === id)?.name || id;
}

async function toggleOutbound(ob: GlobalOutboundSpec) {
  togglingId.value = ob.id;
  try {
    const nextEnabled = !ob.enabled;
    const res = await toggleAgentOutbound<{ success: boolean; error?: string }>(ob.id, nextEnabled);
    if (res.success) {
      emit(
        'flash',
        t('agents.outbounds.toggleSuccess', {
          tag: ob.tag,
          action: nextEnabled ? t('agents.outbounds.actionEnable') : t('agents.outbounds.actionDisable'),
        }),
      );
      emit('refresh');
    } else {
      emit('flash', res.error || t('agents.outbounds.toggleFailed'), true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    togglingId.value = '';
  }
}

async function deleteOutbound(ob: GlobalOutboundSpec) {
  const confirmed = await confirmAction({
    title: t('agents.outbounds.deleteConfirmTitle'),
    message: t('agents.outbounds.deleteConfirmMessage', { tag: ob.tag }),
    confirmText: t('agents.outbounds.delete'),
    variant: 'danger',
  });
  if (!confirmed) return;
  try {
    const res = await deleteAgentOutbound<{ success: boolean; error?: string }>(ob.id);
    if (res.success) {
      emit('flash', t('agents.outbounds.deleteSuccess', { tag: ob.tag }));
      emit('refresh');
    } else {
      emit('flash', res.error || t('agents.outbounds.deleteFailed'), true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  }
}
</script>

<template>
  <div class="space-y-4 text-xs">
    <TabSkeleton v-if="loading" :label="t('common.loading')" data-testid="global-outbounds-loading" variant="table" />

    <template v-else>
      <!-- Top Header Card + Filter Tray -->
      <PanelHeaderCard :subtitle="t('agents.outbounds.subtitle')" :title="t('agents.outbounds.title')">
        <template #meta>
          <Badge class="px-2 font-mono" size="sm" variant="default">
            {{ outbounds.length }}
          </Badge>
        </template>

        <template #actions>
          <Button
            v-if="outbounds.length > 0"
            :disabled="testingAll"
            size="sm"
            type="button"
            variant="secondary"
            @click="testGlobalOutbounds()"
          >
            <Activity :class="testingAll ? 'animate-pulse text-emerald-500' : ''" class="h-3.5 w-3.5" />
            {{ testingAll ? t('agents.outbounds.testingAll') : t('agents.outbounds.testAllBtn') }}
          </Button>
          <Button size="sm" type="button" variant="default" @click="emit('create')">
            <Plus class="h-3.5 w-3.5" />
            {{ t('agents.outbounds.createOutbound') }}
          </Button>
        </template>

        <template #tray>
          <div class="bezel-card-filter-tray">
            <SearchInput
              v-model="searchQuery"
              :clear-label="t('actions.clearSearch')"
              :count-text="`${filteredOutbounds.length}/${outbounds.length}`"
              :placeholder="t('agents.outbounds.searchPlaceholder')"
              class="w-full sm:w-64"
              size="sm"
            />
          </div>
        </template>
      </PanelHeaderCard>

      <!-- Empty State -->
      <div v-if="filteredOutbounds.length === 0" class="bezel-card">
        <div class="bezel-card-inner py-2">
          <EmptyState
            :description="t('agents.outbounds.emptyDesc')"
            :hide-actions="outbounds.length > 0"
            :title="
              outbounds.length === 0 ? t('agents.outbounds.emptyNoOutbounds') : t('agents.outbounds.emptyNoMatch')
            "
          >
            <template #icon>
              <Globe2 class="h-5 w-5" stroke-width="1.5" />
            </template>
            <template v-if="outbounds.length === 0">
              <Button size="sm" type="button" variant="default" @click="emit('create')">
                <Plus class="h-3.5 w-3.5" />
                {{ t('agents.outbounds.createFirstOutbound') }}
              </Button>
            </template>
          </EmptyState>
        </div>
      </div>

      <!-- Table -->
      <div v-else class="bezel-card overflow-hidden">
        <div class="bezel-card-inner overflow-hidden">
          <div class="overflow-x-auto">
            <table class="w-full text-left text-xs border-collapse">
              <thead>
                <tr class="border-b border-line bg-inset/60 text-[11px] text-fg-muted">
                  <th class="py-2.5 px-3 font-medium whitespace-nowrap">Tag</th>
                  <th class="py-2.5 px-3 font-medium whitespace-nowrap">{{ t('agents.outbounds.colProtocol') }}</th>
                  <th class="py-2.5 px-3 font-medium">{{ t('agents.outbounds.colRemarkStrategy') }}</th>
                  <th class="py-2.5 px-3 font-medium whitespace-nowrap">
                    {{ t('agents.outbounds.colLatencyCountry') }}
                  </th>
                  <th class="py-2.5 px-3 font-medium">{{ t('agents.outbounds.colWorkers') }}</th>
                  <th class="w-16 py-2.5 px-3 font-medium whitespace-nowrap">{{ t('agents.outbounds.colEnabled') }}</th>
                  <th class="py-2.5 px-3 font-medium text-right whitespace-nowrap">
                    {{ t('agents.outbounds.colActions') }}
                  </th>
                </tr>
              </thead>
              <tbody>
                <tr
                  v-for="ob in filteredOutbounds"
                  :key="ob.id"
                  :class="ob.enabled ? '' : 'opacity-65'"
                  class="border-b border-line-subtle last:border-b-0 hover:bg-hover/40 transition-colors"
                >
                  <td class="py-2.5 px-3 font-mono font-semibold text-fg whitespace-nowrap">
                    {{ ob.tag }}
                  </td>
                  <td class="py-2.5 px-3 whitespace-nowrap">
                    <span
                      class="px-1.5 py-0.5 rounded-sm border border-line bg-hover text-fg uppercase font-mono text-[11px] font-medium"
                    >
                      {{ ob.protocol }}
                    </span>
                  </td>
                  <td class="py-2.5 px-3 text-fg-muted">
                    <span>{{ ob.remark || '-' }}</span>
                    <Badge
                      v-if="ob.protocol === 'freedom' && ob.domainStrategy && ob.domainStrategy !== 'auto'"
                      class="ml-1.5"
                      size="xs"
                      variant="muted"
                    >
                      {{ formatIPStrategyLabel(ob.domainStrategy) }}
                    </Badge>
                  </td>
                  <td class="py-2.5 px-3 whitespace-nowrap">
                    <template v-if="getTestResult(ob)">
                      <div
                        :title="
                          [
                            getTestResult(ob)?.exitIp ? `IP: ${getTestResult(ob)?.exitIp}` : '',
                            getTestResult(ob)?.org ? `Org: ${getTestResult(ob)?.org}` : '',
                            getTestResult(ob)?.probeMode ? `Mode: ${getTestResult(ob)?.probeMode}` : '',
                            getTestResult(ob)?.error ? `Err: ${getTestResult(ob)?.error}` : '',
                          ]
                            .filter(Boolean)
                            .join(' · ')
                        "
                        class="inline-flex items-center gap-1.5"
                      >
                        <Badge
                          :class="formatLatencyBadgeClass(getTestResult(ob)!.latencyMs, getTestResult(ob)!.ok)"
                          size="xs"
                        >
                          {{
                            getTestResult(ob)!.probeMode === 'skipped'
                              ? t('agents.outbounds.skipped')
                              : getTestResult(ob)!.ok
                                ? `${getTestResult(ob)!.latencyMs}ms`
                                : t('agents.outbounds.failed')
                          }}
                        </Badge>
                        <span
                          v-if="getTestResult(ob)?.country"
                          class="inline-flex items-center gap-1 px-1.5 py-0.5 rounded-sm border border-line bg-inset text-[11px] text-fg"
                        >
                          <CountryFlag :code="getTestResult(ob)!.country" decorative size="xs" />
                          <span class="font-mono">{{ getTestResult(ob)!.country }}</span>
                        </span>
                      </div>
                    </template>
                    <span v-else class="text-fg-subtle">{{ t('agents.outbounds.untested') }}</span>
                  </td>
                  <td class="py-2.5 px-3">
                    <span
                      v-if="ob.applyAllWorkers"
                      class="inline-flex items-center px-2 py-0.5 rounded-sm border border-status-success-border bg-status-success-bg text-status-success text-[11px]"
                    >
                      {{ t('agents.outbounds.allWorkersCount', { count: workers.length }) }}
                    </span>
                    <div v-else-if="(ob.workerIds || []).length > 0" class="flex flex-wrap gap-1">
                      <span
                        v-for="wid in ob.workerIds || []"
                        :key="wid"
                        class="px-1.5 py-0.5 rounded-sm border border-line bg-inset/60 text-fg text-[11px]"
                      >
                        {{ workerNameById(wid) }}
                      </span>
                    </div>
                    <span v-else class="text-fg-muted">{{ t('agents.outbounds.unmounted') }}</span>
                  </td>
                  <td class="py-2.5 px-3 whitespace-nowrap align-middle">
                    <div class="flex items-center h-7">
                      <Switch
                        :aria-label="t('agents.outbounds.toggleAria', { tag: ob.tag })"
                        :disabled="togglingId === ob.id"
                        :model-value="ob.enabled"
                        @update:model-value="toggleOutbound(ob)"
                      />
                    </div>
                  </td>
                  <td class="py-2.5 px-3 text-right whitespace-nowrap space-x-1.5">
                    <button
                      :disabled="testingId === ob.id || testingAll"
                      :title="t('agents.outbounds.testRowTip')"
                      class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50"
                      type="button"
                      @click="testGlobalOutbounds([ob.id])"
                    >
                      <Zap :class="testingId === ob.id ? 'animate-pulse text-emerald-500' : ''" class="h-3 w-3" />
                      {{ testingId === ob.id ? t('agents.outbounds.testingOne') : t('agents.outbounds.testOne') }}
                    </button>
                    <button
                      class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
                      type="button"
                      @click="emit('edit', ob)"
                    >
                      <Pencil class="h-3 w-3" />
                      {{ t('agents.outbounds.edit') }}
                    </button>
                    <button
                      class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-status-danger hover:border-status-danger-border hover:bg-status-danger-bg transition-colors"
                      type="button"
                      @click="deleteOutbound(ob)"
                    >
                      <Trash2 class="h-3 w-3" />
                      {{ t('agents.outbounds.delete') }}
                    </button>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
      </div>
    </template>
  </div>
</template>

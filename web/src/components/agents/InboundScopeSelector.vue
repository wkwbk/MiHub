<script lang="ts" setup>
import { computed, onUnmounted, ref, watch } from 'vue';
import {
  ChevronDown,
  ChevronRight,
  Cpu,
  Layers,
  Loader2,
  RefreshCw,
  SlidersHorizontal,
  Wifi,
  WifiOff,
} from '@lucide/vue';
import type {
  InboundScope,
  InboundScopeHostOverrideMode,
  InboundScopePreviewResult,
  InboundSpec,
  WorkerInfo,
} from '@/core/agent-types.js';
import { previewAgentInboundScope } from '@/lib/agent-api.js';
import { hasAdvancedScopeFilters, normalizeInboundScope } from '@/core/domain/inbound-scope.js';
import { useI18n } from '@/i18n/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Checkbox } from '@/components/ui/checkbox/index.js';
import { SearchInput } from '@/components/ui/search-input/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { FilterChip } from '@/components/ui/filter-chip/index.js';
import { Badge } from '@/components/ui/badge/index.js';
import CountryFlag from '@/components/shared/CountryFlag.vue';

const props = withDefaults(
  defineProps<{
    modelValue?: InboundScope | null;
    workers?: WorkerInfo[];
    inbounds?: InboundSpec[];
  }>(),
  {
    modelValue: null,
    workers: () => [],
    inbounds: () => [],
  },
);

const emit = defineEmits<{
  'update:modelValue': [value: InboundScope];
}>();

const { t } = useI18n();

const scope = computed(() => normalizeInboundScope(props.modelValue));
const showAdvanced = ref(hasAdvancedScopeFilters(scope.value));
const userToggledAdvanced = ref(false);
const workerSearch = ref('');
const manualInboundSearch = ref('');

const previewLoading = ref(false);
const previewError = ref('');
const previewResult = ref<InboundScopePreviewResult | null>(null);
let previewTimer: ReturnType<typeof setTimeout> | null = null;
let previewSeq = 0;

watch(
  () => props.modelValue,
  () => {
    if (!userToggledAdvanced.value && hasAdvancedScopeFilters(scope.value)) {
      showAdvanced.value = true;
    }
  },
  { immediate: true },
);

function toggleAdvancedPanel(): void {
  userToggledAdvanced.value = true;
  showAdvanced.value = !showAdvanced.value;
}

const advancedConfigCount = computed(() => {
  const s = scope.value;
  let count = 0;
  if (s.mode === 'manual') count++;
  if ((s.regions?.length || 0) > 0) count++;
  if ((s.workerTags?.length || 0) > 0) count++;
  if ((s.protocols?.length || 0) > 0) count++;
  if ((s.cores?.length || 0) > 0) count++;
  if ((s.inboundTags?.length || 0) > 0) count++;
  if ((s.excludeInboundIds?.length || 0) > 0) count++;
  if (s.tagMatchMode === 'all') count++;
  if (s.hostOverrideMode && s.hostOverrideMode !== 'both') count++;
  if (s.skipOfflineWorkers === false) count++;
  if (s.includeClientless === false) count++;
  if ((s.nameTemplate || '').trim()) count++;
  return count;
});

const hasConditionFilters = computed(() => {
  const s = scope.value;
  return Boolean(
    (s.regions?.length || 0) > 0 ||
    (s.workerTags?.length || 0) > 0 ||
    (s.protocols?.length || 0) > 0 ||
    (s.cores?.length || 0) > 0 ||
    (s.inboundTags?.length || 0) > 0,
  );
});

function patchScope(patch: Partial<InboundScope>) {
  emit('update:modelValue', {
    ...scope.value,
    ...patch,
  });
}

function handleEnabledToggle(enabled: boolean): void {
  patchScope({ enabled });
}

function handleAllServersToggle(isAll: boolean): void {
  if (isAll) {
    patchScope({
      enabled: true,
      mode: 'all',
      workerIds: [],
      regions: [],
      workerTags: [],
      protocols: [],
      cores: [],
      inboundTags: [],
      inboundIds: [],
    });
  } else {
    patchScope({ mode: 'selector' });
  }
}

function handleManualModeToggle(enabled: boolean): void {
  patchScope({ mode: enabled ? 'manual' : 'selector' });
}

type ArrayScopeKey =
  'regions' | 'workerTags' | 'workerIds' | 'protocols' | 'cores' | 'inboundTags' | 'inboundIds' | 'excludeInboundIds';

function toggleArrayItem(key: ArrayScopeKey, value: string, forceSelectorMode = false) {
  const current = [...(scope.value[key] || [])];
  const idx = current.findIndex((item) => item.toLowerCase() === value.toLowerCase());
  if (idx >= 0) {
    current.splice(idx, 1);
  } else {
    current.push(value);
  }
  const patch: Partial<InboundScope> = { [key]: current };
  if (forceSelectorMode && scope.value.mode !== 'selector') {
    patch.mode = 'selector';
  }
  patchScope(patch);
}

function toggleWorkerSelection(workerId: string): void {
  toggleArrayItem('workerIds', workerId, true);
}

function selectAllWorkers(): void {
  patchScope({
    mode: 'selector',
    workerIds: (props.workers || []).map((w) => w.id),
  });
}

function clearSelectedWorkers(): void {
  patchScope({
    mode: 'selector',
    workerIds: [],
  });
}

function hasArrayItem(list: string[] | undefined, value: string): boolean {
  if (!Array.isArray(list)) return false;
  return list.some((item) => item.toLowerCase() === value.toLowerCase());
}

function uniqueSorted(values: Array<string | undefined | null>): string[] {
  const seen = new Map<string, string>();
  for (const v of values) {
    const clean = String(v || '').trim();
    if (!clean) continue;
    const key = clean.toLowerCase();
    if (!seen.has(key)) seen.set(key, clean);
  }
  return Array.from(seen.values()).sort((a, b) => a.localeCompare(b));
}

const workerById = computed(() => new Map((props.workers || []).map((w) => [w.id, w])));

const inboundCountByWorkerId = computed(() => {
  const counts = new Map<string, number>();
  for (const ib of props.inbounds || []) {
    if (!ib || ib.tag?.startsWith('relay-in-')) continue;
    counts.set(ib.workerId, (counts.get(ib.workerId) || 0) + 1);
  }
  return counts;
});

function getWorkerInboundCount(wk: WorkerInfo): number {
  const mapped = inboundCountByWorkerId.value.get(wk.id);
  if (typeof mapped === 'number') return mapped;
  return typeof wk.inboundsCount === 'number' ? wk.inboundsCount : 0;
}

const filteredWorkers = computed(() => {
  const q = workerSearch.value.trim().toLowerCase();
  const list = [...(props.workers || [])].sort((a, b) => {
    if (Boolean(a.online) !== Boolean(b.online)) return a.online ? -1 : 1;
    return String(a.name || a.id).localeCompare(String(b.name || b.id));
  });
  if (!q) return list;
  return list.filter((wk) => {
    const tags = (wk.tags || []).join(' ');
    return `${wk.name || ''} ${wk.id} ${wk.region || ''} ${tags}`.toLowerCase().includes(q);
  });
});

const selectedWorkersCount = computed(() => {
  const existing = new Set((props.workers || []).map((w) => w.id.toLowerCase()));
  return (scope.value.workerIds || []).filter((id) => existing.has(id.toLowerCase())).length;
});

const availableRegions = computed(() =>
  uniqueSorted([...(props.workers || []).map((w) => w.region), ...(scope.value.regions || [])]),
);
const availableWorkerTags = computed(() =>
  uniqueSorted([...(props.workers || []).flatMap((w) => w.tags || []), ...(scope.value.workerTags || [])]),
);
const availableProtocols = computed(() =>
  uniqueSorted([...(props.inbounds || []).map((ib) => ib.protocol), ...(scope.value.protocols || [])]),
);
const availableCores = computed(() =>
  uniqueSorted([...(props.inbounds || []).map((ib) => ib.core || 'xray'), ...(scope.value.cores || [])]),
);
const availableInboundTags = computed(() =>
  uniqueSorted([...(props.inbounds || []).flatMap((ib) => ib.tags || []), ...(scope.value.inboundTags || [])]),
);

const selectableInbounds = computed(() => {
  const q = manualInboundSearch.value.trim().toLowerCase();
  return (props.inbounds || [])
    .filter((ib) => !ib.tag?.startsWith('relay-in-'))
    .filter((ib) => {
      if (!q) return true;
      const wkName = workerById.value.get(ib.workerId)?.name || '';
      const tags = (ib.tags || []).join(' ');
      return `${ib.remark} ${ib.protocol} ${ib.core || ''} ${ib.port} ${wkName} ${tags}`.toLowerCase().includes(q);
    });
});

async function runPreviewNow() {
  if (!scope.value.enabled) {
    previewResult.value = null;
    previewError.value = '';
    previewLoading.value = false;
    return;
  }
  const seq = ++previewSeq;
  previewLoading.value = true;
  previewError.value = '';
  try {
    const res = await previewAgentInboundScope(scope.value);
    if (seq !== previewSeq) return;
    previewResult.value = res && res.summary ? res : null;
  } catch (err) {
    if (seq !== previewSeq) return;
    previewError.value = err instanceof Error ? err.message : t('profileModal.selfHosted.previewFailed');
  } finally {
    if (seq === previewSeq) {
      previewLoading.value = false;
    }
  }
}

function schedulePreview() {
  if (previewTimer) {
    clearTimeout(previewTimer);
    previewTimer = null;
  }
  if (!scope.value.enabled) {
    previewResult.value = null;
    previewError.value = '';
    previewLoading.value = false;
    return;
  }
  previewTimer = setTimeout(() => {
    void runPreviewNow();
  }, 220);
}

watch(
  () => JSON.stringify(scope.value),
  () => {
    schedulePreview();
  },
  { immediate: true },
);

onUnmounted(() => {
  if (previewTimer) clearTimeout(previewTimer);
});
</script>

<template>
  <div class="space-y-3 text-xs" data-testid="inbound-scope-selector">
    <!-- Master Enable Switch (explicit opt-in; default false) -->
    <div class="rounded-md border border-line bg-surface px-3.5 py-2.5 flex items-center justify-between gap-3">
      <div class="min-w-0">
        <div class="font-medium text-fg">{{ t('agents.users.scopeEnableTitle') }}</div>
        <div class="mt-0.5 text-[11px] text-fg-subtle">{{ t('agents.users.scopeEnableDesc') }}</div>
      </div>
      <Switch
        :aria-label="t('agents.users.scopeEnableTitle')"
        :model-value="scope.enabled"
        class="shrink-0"
        data-testid="inbound-scope-enabled-toggle"
        @update:model-value="handleEnabledToggle(Boolean($event))"
      />
    </div>

    <div
      v-if="!scope.enabled"
      class="rounded-md border border-dashed border-line bg-inset/20 px-3.5 py-3 text-[11px] text-fg-muted"
      data-testid="inbound-scope-disabled-hint"
    >
      {{ t('agents.users.scopeDisabledHint') }}
    </div>

    <template v-else>
      <div
        v-if="(workers || []).length === 0"
        class="rounded-md border border-dashed border-line bg-surface px-3.5 py-2.5 text-[11px] text-fg-muted"
      >
        {{ t('profileModal.selfHosted.noWorkersHint') }}
      </div>

      <template v-else>
        <!-- Primary Toggle (All Servers) + Server Checkbox List / Manual Banner -->
        <div class="rounded-md border border-line bg-surface divide-y divide-line-subtle overflow-hidden">
          <div class="flex items-center justify-between gap-3 px-3.5 py-2.5">
            <div class="min-w-0">
              <div class="font-medium text-fg">{{ t('profileModal.selfHosted.allServersTitle') }}</div>
              <div class="mt-0.5 text-[11px] text-fg-subtle">
                {{ t('profileModal.selfHosted.allServersDesc') }}
              </div>
            </div>
            <Switch
              :aria-label="t('profileModal.selfHosted.allServersTitle')"
              :model-value="scope.mode === 'all'"
              class="shrink-0"
              data-testid="inbound-scope-all-servers-toggle"
              @update:model-value="handleAllServersToggle(Boolean($event))"
            />
          </div>

          <div v-if="scope.mode === 'selector'" data-testid="inbound-scope-worker-list">
            <div class="px-3.5 py-2.5 space-y-2 border-b border-line-subtle bg-inset/20">
              <div class="flex flex-wrap items-center justify-between gap-2">
                <span class="font-medium text-fg">
                  {{
                    t('profileModal.selfHosted.selectServersCount', {
                      selected: selectedWorkersCount,
                      total: workers.length,
                    })
                  }}
                </span>
                <div class="flex items-center gap-1.5">
                  <button
                    v-if="workers.length > 1"
                    class="rounded-sm border border-line bg-surface px-2 py-0.5 text-[11px] text-fg-muted hover:border-line-strong hover:text-fg transition-colors cursor-pointer"
                    type="button"
                    @click="selectAllWorkers"
                  >
                    {{ t('profileModal.selfHosted.selectAll') }}
                  </button>
                  <button
                    v-if="(scope.workerIds?.length || 0) > 0"
                    class="rounded-sm border border-line bg-surface px-2 py-0.5 text-[11px] text-fg-muted hover:border-line-strong hover:text-fg transition-colors cursor-pointer"
                    type="button"
                    @click="clearSelectedWorkers"
                  >
                    {{ t('profileModal.selfHosted.clear') }}
                  </button>
                </div>
              </div>

              <SearchInput
                v-if="workers.length > 6"
                v-model="workerSearch"
                :clear-label="t('profileModal.selfHosted.searchWorkersClear')"
                :placeholder="t('profileModal.selfHosted.searchWorkersPlaceholder')"
                size="xs"
              />

              <p v-if="(scope.workerIds?.length || 0) === 0" class="text-[11px] text-fg-subtle">
                {{
                  hasConditionFilters
                    ? t('profileModal.selfHosted.noWorkerSelectedWithFilters')
                    : t('profileModal.selfHosted.noWorkerSelectedHint')
                }}
              </p>
            </div>

            <div v-if="filteredWorkers.length === 0" class="py-4 text-center text-[11px] text-fg-subtle">
              {{ t('profileModal.selfHosted.noMatchingWorkers') }}
            </div>

            <div v-else class="max-h-52 overflow-y-auto divide-y divide-line-subtle bg-surface">
              <label
                v-for="wk in filteredWorkers"
                :key="wk.id"
                class="flex items-center justify-between gap-2.5 px-3 py-2 hover:bg-hover/50 cursor-pointer"
              >
                <div class="flex items-center gap-2.5 min-w-0">
                  <Checkbox
                    :model-value="hasArrayItem(scope.workerIds, wk.id)"
                    @update:model-value="toggleWorkerSelection(wk.id)"
                  />
                  <Wifi v-if="wk.online" aria-hidden="true" class="h-3.5 w-3.5 text-emerald-500 shrink-0" />
                  <WifiOff v-else aria-hidden="true" class="h-3.5 w-3.5 text-fg-muted shrink-0" />
                  <CountryFlag :code="wk.region" />
                  <span :class="wk.online ? 'text-fg' : 'text-fg-muted'" class="font-medium truncate">{{
                    wk.name || wk.id
                  }}</span>
                  <template v-if="wk.tags && wk.tags.length > 0">
                    <Badge
                      v-for="tag in wk.tags.slice(0, 2)"
                      :key="tag"
                      class="text-fg-subtle"
                      size="2xs"
                      variant="muted"
                    >
                      #{{ tag }}
                    </Badge>
                  </template>
                </div>
                <span class="shrink-0 font-mono text-[11px] text-fg-muted">
                  {{ t('profileModal.selfHosted.inboundsCount', { count: getWorkerInboundCount(wk) }) }}
                </span>
              </label>
            </div>
          </div>

          <div
            v-else-if="scope.mode === 'manual'"
            class="flex flex-wrap items-center justify-between gap-2 bg-inset/20 px-3.5 py-2.5 text-[11px]"
          >
            <span class="text-fg-muted">
              {{ t('profileModal.selfHosted.manualModeBannerBefore') }}
              <strong class="font-mono text-fg">{{ scope.inboundIds?.length || 0 }}</strong>
              {{ t('profileModal.selfHosted.manualModeBannerAfter') }}
            </span>
            <button
              class="h-6 inline-flex items-center justify-center rounded-sm border border-line bg-surface px-2 font-medium text-fg hover:border-line-strong transition-colors cursor-pointer shrink-0"
              type="button"
              @click="patchScope({ mode: 'selector' })"
            >
              {{ t('profileModal.selfHosted.switchToSelector') }}
            </button>
          </div>
        </div>

        <!-- Collapsible Advanced Filtering & Output Options -->
        <div class="rounded-md border border-line bg-surface overflow-hidden">
          <button
            class="flex w-full items-center justify-between gap-2 rounded-none px-3.5 py-2.5 text-left text-xs font-medium text-fg-muted hover:bg-hover/40 hover:text-fg transition-colors cursor-pointer"
            type="button"
            @click="toggleAdvancedPanel"
          >
            <span class="inline-flex items-center gap-1.5 min-w-0">
              <SlidersHorizontal class="h-3.5 w-3.5 shrink-0" />
              <span>{{ t('profileModal.selfHosted.advancedToggle') }}</span>
              <Badge v-if="advancedConfigCount > 0" class="bg-surface text-fg" size="xs" variant="default">
                {{ t('profileModal.selfHosted.advancedConfiguredCount', { count: advancedConfigCount }) }}
              </Badge>
            </span>
            <ChevronDown v-if="showAdvanced" class="h-3.5 w-3.5 shrink-0" />
            <ChevronRight v-else class="h-3.5 w-3.5 shrink-0" />
          </button>

          <div v-if="showAdvanced" class="border-t border-line-subtle bg-inset/15 p-3.5 space-y-3.5">
            <label class="flex items-center justify-between gap-2 cursor-pointer">
              <div>
                <div class="font-medium text-fg">{{ t('profileModal.selfHosted.manualModeTitle') }}</div>
                <div class="text-[10px] text-fg-subtle">{{ t('profileModal.selfHosted.manualModeDesc') }}</div>
              </div>
              <Switch
                :model-value="scope.mode === 'manual'"
                @update:model-value="handleManualModeToggle(Boolean($event))"
              />
            </label>

            <div v-if="scope.mode === 'manual'" class="rounded-md border border-line bg-surface overflow-hidden">
              <div
                class="px-3.5 py-2.5 border-b border-line-subtle bg-inset/20 flex flex-wrap items-center justify-between gap-2"
              >
                <span class="font-medium text-fg">{{
                  t('profileModal.selfHosted.selectInboundsCount', { count: scope.inboundIds?.length || 0 })
                }}</span>
                <input
                  v-model="manualInboundSearch"
                  :placeholder="t('profileModal.selfHosted.searchInboundsPlaceholder')"
                  class="h-7 w-full sm:w-56 px-2.5 rounded-md border border-line bg-surface text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
                  type="text"
                />
              </div>
              <div v-if="selectableInbounds.length === 0" class="py-4 text-center text-fg-subtle">
                {{ t('profileModal.selfHosted.noSelectableInbounds') }}
              </div>
              <div v-else class="max-h-52 overflow-y-auto divide-y divide-line-subtle bg-surface">
                <label
                  v-for="ib in selectableInbounds"
                  :key="ib.id"
                  class="flex items-center justify-between gap-2 px-3 py-2 hover:bg-hover/50 cursor-pointer"
                >
                  <div class="flex items-center gap-2 min-w-0">
                    <Checkbox
                      :model-value="hasArrayItem(scope.inboundIds, ib.id)"
                      @update:model-value="toggleArrayItem('inboundIds', ib.id)"
                    />
                    <div class="min-w-0">
                      <div class="flex items-center gap-1.5">
                        <span class="font-medium text-fg truncate">{{ ib.remark || ib.tag }}</span>
                        <Badge class="px-1 font-mono uppercase" size="2xs" variant="muted">
                          {{ ib.protocol }}
                        </Badge>
                        <span class="font-mono text-[10px] text-fg-subtle">:{{ ib.port }}</span>
                      </div>
                      <div class="text-[10px] text-fg-subtle truncate">
                        {{ workerById.get(ib.workerId)?.name || ib.workerId }}
                      </div>
                    </div>
                  </div>
                  <span :class="ib.enabled ? 'text-emerald-500' : 'text-fg-subtle'" class="shrink-0 text-[10px]">
                    {{
                      ib.enabled
                        ? t('profileModal.selfHosted.statusEnabled')
                        : t('profileModal.selfHosted.statusDisabled')
                    }}
                  </span>
                </label>
              </div>
            </div>

            <div v-else class="border-t border-line-subtle pt-3.5 space-y-3">
              <div class="text-[11px] font-medium text-fg">{{ t('profileModal.selfHosted.filterHint') }}</div>
              <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div class="space-y-1.5">
                  <div class="text-[11px] font-medium text-fg-muted">
                    {{ t('profileModal.selfHosted.filterRegion') }}
                  </div>
                  <div v-if="availableRegions.length > 0" class="flex flex-wrap gap-1.5">
                    <FilterChip
                      v-for="r in availableRegions"
                      :key="r"
                      :active="hasArrayItem(scope.regions, r)"
                      class="font-mono"
                      size="sm"
                      variant="subtle"
                      @click="toggleArrayItem('regions', r, true)"
                    >
                      <CountryFlag :code="r" decorative size="xs" />
                      <span>{{ r }}</span>
                    </FilterChip>
                  </div>
                  <p v-else class="text-[11px] text-fg-subtle">{{ t('profileModal.selfHosted.emptyRegions') }}</p>
                </div>

                <div class="space-y-1.5">
                  <div class="text-[11px] font-medium text-fg-muted">
                    {{ t('profileModal.selfHosted.filterWorkerTags') }}
                  </div>
                  <div v-if="availableWorkerTags.length > 0" class="flex flex-wrap gap-1.5">
                    <FilterChip
                      v-for="tag in availableWorkerTags"
                      :key="tag"
                      :active="hasArrayItem(scope.workerTags, tag)"
                      size="sm"
                      variant="subtle"
                      @click="toggleArrayItem('workerTags', tag, true)"
                    >
                      #{{ tag }}
                    </FilterChip>
                  </div>
                  <p v-else class="text-[11px] text-fg-subtle">{{ t('profileModal.selfHosted.emptyWorkerTags') }}</p>
                </div>

                <div class="space-y-1.5">
                  <div class="text-[11px] font-medium text-fg-muted">
                    {{ t('profileModal.selfHosted.filterInboundTags') }}
                  </div>
                  <div v-if="availableInboundTags.length > 0" class="flex flex-wrap gap-1.5">
                    <FilterChip
                      v-for="tag in availableInboundTags"
                      :key="tag"
                      :active="hasArrayItem(scope.inboundTags, tag)"
                      size="sm"
                      variant="subtle"
                      @click="toggleArrayItem('inboundTags', tag, true)"
                    >
                      #{{ tag }}
                    </FilterChip>
                  </div>
                  <p v-else class="text-[11px] text-fg-subtle">{{ t('profileModal.selfHosted.emptyInboundTags') }}</p>
                </div>

                <div class="space-y-1.5">
                  <div class="text-[11px] font-medium text-fg-muted">
                    {{ t('profileModal.selfHosted.filterProtocols') }}
                  </div>
                  <div v-if="availableProtocols.length > 0" class="flex flex-wrap gap-1.5">
                    <FilterChip
                      v-for="proto in availableProtocols"
                      :key="proto"
                      :active="hasArrayItem(scope.protocols, proto)"
                      class="font-mono uppercase"
                      size="sm"
                      variant="subtle"
                      @click="toggleArrayItem('protocols', proto, true)"
                    >
                      {{ proto }}
                    </FilterChip>
                  </div>
                  <p v-else class="text-[11px] text-fg-subtle">{{ t('profileModal.selfHosted.emptyProtocols') }}</p>
                </div>

                <div class="space-y-1.5">
                  <div class="text-[11px] font-medium text-fg-muted">
                    {{ t('profileModal.selfHosted.filterCores') }}
                  </div>
                  <div v-if="availableCores.length > 0" class="flex flex-wrap gap-1.5">
                    <FilterChip
                      v-for="core in availableCores"
                      :key="core"
                      :active="hasArrayItem(scope.cores, core)"
                      class="font-mono"
                      size="sm"
                      variant="subtle"
                      @click="toggleArrayItem('cores', core, true)"
                    >
                      {{ core }}
                    </FilterChip>
                  </div>
                  <p v-else class="text-[11px] text-fg-subtle">{{ t('profileModal.selfHosted.emptyCores') }}</p>
                </div>
              </div>
            </div>

            <div class="border-t border-line-subtle pt-3.5 space-y-3.5">
              <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div class="space-y-1">
                  <span class="block text-[11px] text-fg-muted">{{
                    t('profileModal.selfHosted.tagMatchModeLabel')
                  }}</span>
                  <Select
                    :model-value="scope.tagMatchMode || 'any'"
                    @update:model-value="patchScope({ tagMatchMode: $event === 'all' ? 'all' : 'any' })"
                  >
                    <SelectTrigger size="sm">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="any">{{ t('profileModal.selfHosted.tagMatchAny') }}</SelectItem>
                      <SelectItem value="all">{{ t('profileModal.selfHosted.tagMatchAll') }}</SelectItem>
                    </SelectContent>
                  </Select>
                </div>

                <div class="space-y-1">
                  <span class="block text-[11px] text-fg-muted">{{
                    t('profileModal.selfHosted.overrideModeLabel')
                  }}</span>
                  <Select
                    :model-value="scope.hostOverrideMode || 'both'"
                    @update:model-value="
                      patchScope({
                        hostOverrideMode: ($event === 'override_only' || $event === 'direct_only'
                          ? $event
                          : 'both') as InboundScopeHostOverrideMode,
                      })
                    "
                  >
                    <SelectTrigger size="sm">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="both">{{ t('profileModal.selfHosted.overrideModeBoth') }}</SelectItem>
                      <SelectItem value="override_only">{{
                        t('profileModal.selfHosted.overrideModeOverrideOnly')
                      }}</SelectItem>
                      <SelectItem value="direct_only">{{
                        t('profileModal.selfHosted.overrideModeDirectOnly')
                      }}</SelectItem>
                    </SelectContent>
                  </Select>
                </div>
              </div>

              <div
                class="grid grid-cols-1 sm:grid-cols-2 divide-y sm:divide-y-0 sm:divide-x divide-line-subtle rounded-md border border-line bg-surface overflow-hidden"
              >
                <label class="flex items-center justify-between gap-2 px-3 py-2 cursor-pointer">
                  <div>
                    <div class="font-medium text-fg">{{ t('profileModal.selfHosted.skipOfflineTitle') }}</div>
                    <div class="text-[10px] text-fg-subtle">{{ t('profileModal.selfHosted.skipOfflineDesc') }}</div>
                  </div>
                  <Switch
                    :model-value="scope.skipOfflineWorkers !== false"
                    @update:model-value="patchScope({ skipOfflineWorkers: Boolean($event) })"
                  />
                </label>

                <label class="flex items-center justify-between gap-2 px-3 py-2 cursor-pointer">
                  <div>
                    <div class="font-medium text-fg">{{ t('profileModal.selfHosted.includeClientlessTitle') }}</div>
                    <div class="text-[10px] text-fg-subtle">
                      {{ t('profileModal.selfHosted.includeClientlessDesc') }}
                    </div>
                  </div>
                  <Switch
                    :model-value="scope.includeClientless !== false"
                    @update:model-value="patchScope({ includeClientless: Boolean($event) })"
                  />
                </label>
              </div>
            </div>
          </div>
        </div>

        <!-- Live Preview Strip -->
        <div
          class="rounded-md border border-line bg-surface px-3.5 py-2.5 flex flex-wrap items-center justify-between gap-2 text-[11px]"
          data-testid="inbound-scope-preview-bar"
        >
          <div class="flex flex-wrap items-center gap-2 text-fg-muted">
            <Loader2 v-if="previewLoading" class="h-3.5 w-3.5 animate-spin text-fg-muted" />
            <span v-if="previewError" class="text-status-danger">{{ previewError }}</span>
            <template v-else-if="previewResult?.summary">
              <span class="inline-flex items-center gap-1 font-medium text-fg">
                <Cpu class="h-3.5 w-3.5 text-fg-muted" />
                {{
                  t('agents.users.scopePreviewSummary', {
                    workers: previewResult.summary.onlineWorkers,
                    inbounds: previewResult.summary.activeInbounds,
                    nodes: previewResult.summary.estimatedNodeCount,
                  })
                }}
              </span>
            </template>
            <span v-else class="inline-flex items-center gap-1">
              <Layers class="h-3.5 w-3.5 text-fg-muted" />
              {{ t('agents.users.scopePreviewPending') }}
            </span>
          </div>
          <button
            :disabled="previewLoading"
            class="inline-flex h-6 items-center gap-1 rounded-sm border border-line bg-inset/40 px-2 text-[11px] text-fg-muted hover:text-fg hover:border-line-strong transition-colors cursor-pointer disabled:opacity-50"
            type="button"
            @click="runPreviewNow"
          >
            <RefreshCw :class="previewLoading ? 'animate-spin' : ''" class="h-3 w-3" />
            <span>{{ t('actions.refresh') }}</span>
          </button>
        </div>
      </template>
    </template>
  </div>
</template>

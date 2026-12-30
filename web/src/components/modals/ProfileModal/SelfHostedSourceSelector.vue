<script lang="ts" setup>
import { computed, onUnmounted, ref, watch } from 'vue';
import {
  ArrowRight,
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
  ProfileSelfHostedHostOverrideMode,
  ProfileSelfHostedSource,
  ProfileSelfHostedTagMatchMode,
  SelfHostedSourcePreviewResult,
} from '@/core/types.js';
import type { InboundSpec, WorkerInfo } from '@/components/agents/types.js';
import { previewSelfHostedSource } from '@/lib/api/resources.js';
import { deriveSelfHostedEnabled, normalizeSelfHostedMode } from '@/core/domain/self-hosted-source.js';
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
    modelValue?: ProfileSelfHostedSource | null;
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
  'update:modelValue': [value: ProfileSelfHostedSource];
  'preview-summary': [summary: { totalInbounds: number; enabled: boolean } | null];
  'go-hosts': [];
}>();

const { t } = useI18n();

function normalizeSource(raw?: ProfileSelfHostedSource | null): ProfileSelfHostedSource {
  const mode = normalizeSelfHostedMode(raw?.mode, raw?.enabled);
  const tagMatchMode: ProfileSelfHostedTagMatchMode = raw?.tagMatchMode === 'all' ? 'all' : 'any';
  const hostOverrideMode: ProfileSelfHostedHostOverrideMode =
    raw?.hostOverrideMode === 'override_only' || raw?.hostOverrideMode === 'direct_only'
      ? raw.hostOverrideMode
      : 'both';
  return {
    enabled: Boolean(raw?.enabled),
    mode,
    regions: Array.isArray(raw?.regions) ? [...raw.regions] : [],
    workerTags: Array.isArray(raw?.workerTags) ? [...raw.workerTags] : [],
    workerIds: Array.isArray(raw?.workerIds) ? [...raw.workerIds] : [],
    protocols: Array.isArray(raw?.protocols) ? [...raw.protocols] : [],
    cores: Array.isArray(raw?.cores) ? [...raw.cores] : [],
    inboundTags: Array.isArray(raw?.inboundTags) ? [...raw.inboundTags] : [],
    inboundIds: Array.isArray(raw?.inboundIds) ? [...raw.inboundIds] : [],
    excludeInboundIds: Array.isArray(raw?.excludeInboundIds) ? [...raw.excludeInboundIds] : [],
    tagMatchMode,
    skipOfflineWorkers: raw?.skipOfflineWorkers !== false,
    hostOverrideMode,
    includeClientless: raw?.includeClientless !== false,
    nameTemplate: typeof raw?.nameTemplate === 'string' ? raw.nameTemplate : '',
  };
}

function hasExistingAdvancedRules(src: ProfileSelfHostedSource): boolean {
  return Boolean(
    src.mode === 'manual' ||
    (src.regions && src.regions.length > 0) ||
    (src.workerTags && src.workerTags.length > 0) ||
    (src.protocols && src.protocols.length > 0) ||
    (src.cores && src.cores.length > 0) ||
    (src.inboundTags && src.inboundTags.length > 0) ||
    (src.excludeInboundIds && src.excludeInboundIds.length > 0),
  );
}

const source = computed(() => normalizeSource(props.modelValue));
const showAdvanced = ref(hasExistingAdvancedRules(source.value));
const userToggledAdvanced = ref(false);
const workerSearch = ref('');
const manualInboundSearch = ref('');

const previewLoading = ref(false);
const previewError = ref('');
const previewResult = ref<SelfHostedSourcePreviewResult | null>(null);
let previewTimer: ReturnType<typeof setTimeout> | null = null;
let previewSeq = 0;

watch(
  () => props.modelValue,
  () => {
    if (!userToggledAdvanced.value && hasExistingAdvancedRules(source.value)) {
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
  const s = source.value;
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
  const s = source.value;
  return Boolean(
    (s.regions?.length || 0) > 0 ||
    (s.workerTags?.length || 0) > 0 ||
    (s.protocols?.length || 0) > 0 ||
    (s.cores?.length || 0) > 0 ||
    (s.inboundTags?.length || 0) > 0,
  );
});

function patchSource(patch: Partial<ProfileSelfHostedSource>) {
  const next: ProfileSelfHostedSource = {
    ...source.value,
    ...patch,
  };
  if (!('enabled' in patch)) {
    next.enabled = deriveSelfHostedEnabled(next);
  }
  emit('update:modelValue', next);
}

function handleAllServersToggle(isAll: boolean): void {
  if (isAll) {
    patchSource({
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
    patchSource({ mode: 'selector' });
  }
}

function handleManualModeToggle(enabled: boolean): void {
  if (enabled) {
    patchSource({ mode: 'manual' });
  } else {
    patchSource({ mode: 'selector' });
  }
}

type ArraySourceKey =
  'regions' | 'workerTags' | 'workerIds' | 'protocols' | 'cores' | 'inboundTags' | 'inboundIds' | 'excludeInboundIds';

function toggleArrayItem(key: ArraySourceKey, value: string, forceSelectorMode = false) {
  const current = [...(source.value[key] || [])];
  const idx = current.findIndex((item) => item.toLowerCase() === value.toLowerCase());
  if (idx >= 0) {
    current.splice(idx, 1);
  } else {
    current.push(value);
  }
  const patch: Partial<ProfileSelfHostedSource> = { [key]: current };
  if (forceSelectorMode && source.value.mode !== 'selector') {
    patch.mode = 'selector';
  }
  patchSource(patch);
}

function toggleWorkerSelection(workerId: string): void {
  toggleArrayItem('workerIds', workerId, true);
}

function selectAllWorkers(): void {
  patchSource({
    mode: 'selector',
    workerIds: (props.workers || []).map((w) => w.id),
  });
}

function clearSelectedWorkers(): void {
  patchSource({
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
  return (source.value.workerIds || []).filter((id) => existing.has(id.toLowerCase())).length;
});

const availableRegions = computed(() =>
  uniqueSorted([...(props.workers || []).map((w) => w.region), ...(source.value.regions || [])]),
);
const availableWorkerTags = computed(() =>
  uniqueSorted([...(props.workers || []).flatMap((w) => w.tags || []), ...(source.value.workerTags || [])]),
);
const availableProtocols = computed(() =>
  uniqueSorted([...(props.inbounds || []).map((ib) => ib.protocol), ...(source.value.protocols || [])]),
);
const availableCores = computed(() =>
  uniqueSorted([...(props.inbounds || []).map((ib) => ib.core || 'xray'), ...(source.value.cores || [])]),
);
const availableInboundTags = computed(() =>
  uniqueSorted([...(props.inbounds || []).flatMap((ib) => ib.tags || []), ...(source.value.inboundTags || [])]),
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
  if (!source.value.enabled) {
    previewResult.value = null;
    previewError.value = '';
    previewLoading.value = false;
    emit('preview-summary', null);
    return;
  }
  const seq = ++previewSeq;
  previewLoading.value = true;
  previewError.value = '';
  try {
    const res = await previewSelfHostedSource(source.value);
    if (seq !== previewSeq) return;
    previewResult.value = res && res.summary ? res : null;
    emit('preview-summary', res && res.summary ? { totalInbounds: res.summary.totalInbounds, enabled: true } : null);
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
  if (!source.value.enabled) {
    previewResult.value = null;
    previewError.value = '';
    previewLoading.value = false;
    emit('preview-summary', null);
    return;
  }
  previewTimer = setTimeout(() => {
    void runPreviewNow();
  }, 220);
}

watch(
  () => JSON.stringify(source.value),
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
  <div class="space-y-3 text-xs" data-testid="self-hosted-source-selector">
    <!-- 0 Servers Empty Prompt -->
    <div
      v-if="(workers || []).length === 0"
      class="flex flex-wrap items-center justify-between gap-2 rounded-md border border-dashed border-line bg-surface px-3.5 py-2.5 text-[11px] text-fg-muted"
      data-testid="self-hosted-no-workers-hint"
    >
      <span>{{ t('profileModal.selfHosted.noWorkersHint') }}</span>
      <button
        class="inline-flex items-center gap-1 font-medium text-fg hover:text-accent transition-colors cursor-pointer shrink-0"
        data-testid="self-hosted-go-hosts-btn"
        type="button"
        @click="emit('go-hosts')"
      >
        <span>{{ t('profileModal.selfHosted.goHosts') }}</span>
        <ArrowRight class="h-3 w-3" />
      </button>
    </div>

    <template v-else>
      <!-- Block 1: Primary Toggle (All Servers) + Server Checkbox List / Manual Banner -->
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
            :model-value="source.mode === 'all'"
            class="shrink-0"
            data-testid="self-hosted-all-servers-toggle"
            @update:model-value="handleAllServersToggle(Boolean($event))"
          />
        </div>

        <!-- Default Flat Server Checkbox List when not "all" -->
        <div v-if="source.mode === 'selector'" data-testid="self-hosted-worker-list">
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
                  data-testid="self-hosted-select-all-workers"
                  type="button"
                  @click="selectAllWorkers"
                >
                  {{ t('profileModal.selfHosted.selectAll') }}
                </button>
                <button
                  v-if="(source.workerIds?.length || 0) > 0"
                  class="rounded-sm border border-line bg-surface px-2 py-0.5 text-[11px] text-fg-muted hover:border-line-strong hover:text-fg transition-colors cursor-pointer"
                  data-testid="self-hosted-clear-workers"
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
              input-test-id="self-hosted-worker-search"
              size="xs"
            />

            <p v-if="(source.workerIds?.length || 0) === 0" class="text-[11px] text-fg-subtle">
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

          <div v-else class="max-h-56 overflow-y-auto divide-y divide-line-subtle bg-surface">
            <label
              v-for="wk in filteredWorkers"
              :key="wk.id"
              :data-testid="`self-hosted-worker-item-${wk.id}`"
              class="flex items-center justify-between gap-2.5 px-3 py-2 hover:bg-hover/50 cursor-pointer"
            >
              <div class="flex items-center gap-2.5 min-w-0">
                <Checkbox
                  :data-testid="`self-hosted-worker-checkbox-${wk.id}`"
                  :model-value="hasArrayItem(source.workerIds, wk.id)"
                  @update:model-value="toggleWorkerSelection(wk.id)"
                />
                <Wifi
                  v-if="wk.online"
                  aria-hidden="true"
                  :title="t('profileModal.selfHosted.statusOnline')"
                  class="h-3.5 w-3.5 text-emerald-500 shrink-0"
                />
                <WifiOff
                  v-else
                  aria-hidden="true"
                  :title="t('profileModal.selfHosted.statusOffline')"
                  class="h-3.5 w-3.5 text-fg-muted shrink-0"
                />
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
                  <Badge v-if="wk.tags.length > 2" class="px-1 font-mono text-fg-subtle" size="2xs" variant="muted">
                    +{{ wk.tags.length - 2 }}
                  </Badge>
                </template>
              </div>
              <span class="shrink-0 font-mono text-[11px] text-fg-muted">
                {{ t('profileModal.selfHosted.inboundsCount', { count: getWorkerInboundCount(wk) }) }}
              </span>
            </label>
          </div>
        </div>

        <!-- Compact Banner when Manual Inbound Mode is active -->
        <div
          v-else-if="source.mode === 'manual'"
          class="flex flex-wrap items-center justify-between gap-2 bg-inset/20 px-3.5 py-2.5 text-[11px]"
          data-testid="self-hosted-manual-mode-banner"
        >
          <span class="text-fg-muted">
            {{ t('profileModal.selfHosted.manualModeBannerBefore') }}
            <strong class="font-mono text-fg">{{ source.inboundIds?.length || 0 }}</strong>
            {{ t('profileModal.selfHosted.manualModeBannerAfter') }}
          </span>
          <button
            class="h-6 inline-flex items-center justify-center rounded-sm border border-line bg-surface px-2 font-medium text-fg hover:border-line-strong transition-colors cursor-pointer shrink-0"
            data-testid="self-hosted-switch-to-selector-btn"
            type="button"
            @click="patchSource({ mode: 'selector' })"
          >
            {{ t('profileModal.selfHosted.switchToSelector') }}
          </button>
        </div>
      </div>

      <!-- Block 2: Collapsible Advanced Filtering & Output Options -->
      <div class="rounded-md border border-line bg-surface overflow-hidden">
        <button
          class="flex w-full items-center justify-between gap-2 rounded-none px-3.5 py-2.5 text-left text-xs font-medium text-fg-muted hover:bg-hover/40 hover:text-fg transition-colors cursor-pointer"
          data-testid="self-hosted-advanced-toggle"
          type="button"
          @click="toggleAdvancedPanel"
        >
          <span class="inline-flex items-center gap-1.5 min-w-0">
            <SlidersHorizontal class="h-3.5 w-3.5 shrink-0" />
            <span>{{ t('profileModal.selfHosted.advancedToggle') }}</span>
            <Badge
              v-if="advancedConfigCount > 0"
              class="bg-surface text-fg"
              data-testid="self-hosted-advanced-badge"
              size="xs"
              variant="default"
            >
              {{ t('profileModal.selfHosted.advancedConfiguredCount', { count: advancedConfigCount }) }}
            </Badge>
          </span>
          <ChevronDown v-if="showAdvanced" class="h-3.5 w-3.5 shrink-0" />
          <ChevronRight v-else class="h-3.5 w-3.5 shrink-0" />
        </button>

        <div
          v-if="showAdvanced"
          class="border-t border-line-subtle bg-inset/15 p-3.5 space-y-3.5"
          data-testid="self-hosted-advanced-panel"
        >
          <!-- Switch to Per-Inbound Manual Picker -->
          <label class="flex items-center justify-between gap-2 cursor-pointer">
            <div>
              <div class="font-medium text-fg">{{ t('profileModal.selfHosted.manualModeTitle') }}</div>
              <div class="text-[10px] text-fg-subtle">{{ t('profileModal.selfHosted.manualModeDesc') }}</div>
            </div>
            <Switch
              :model-value="source.mode === 'manual'"
              data-testid="self-hosted-manual-mode-toggle"
              @update:model-value="handleManualModeToggle(Boolean($event))"
            />
          </label>

          <!-- Per-Inbound Manual Picker -->
          <div
            v-if="source.mode === 'manual'"
            class="rounded-md border border-line bg-surface overflow-hidden"
            data-testid="self-hosted-manual-panel"
          >
            <div
              class="px-3.5 py-2.5 border-b border-line-subtle bg-inset/20 flex flex-wrap items-center justify-between gap-2"
            >
              <span class="font-medium text-fg">{{
                t('profileModal.selfHosted.selectInboundsCount', { count: source.inboundIds?.length || 0 })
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
                    :model-value="hasArrayItem(source.inboundIds, ib.id)"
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
                      <template v-if="ib.tags && ib.tags.length > 0">
                        · {{ ib.tags.map((tag) => `#${tag}`).join(' ') }}</template
                      >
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

          <!-- Dynamic Attribute Filters (when not manual inbound mode) -->
          <div v-else class="border-t border-line-subtle pt-3.5 space-y-3" data-testid="self-hosted-filter-panel">
            <div class="text-[11px] font-medium text-fg">
              {{ t('profileModal.selfHosted.filterHint') }}
            </div>

            <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <div class="space-y-1.5">
                <div class="text-[11px] font-medium text-fg-muted">{{ t('profileModal.selfHosted.filterRegion') }}</div>
                <div v-if="availableRegions.length > 0" class="flex flex-wrap gap-1.5">
                  <FilterChip
                    v-for="r in availableRegions"
                    :key="r"
                    :active="hasArrayItem(source.regions, r)"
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
                    :active="hasArrayItem(source.workerTags, tag)"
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
                    :active="hasArrayItem(source.inboundTags, tag)"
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
                    :active="hasArrayItem(source.protocols, proto)"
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
                <div class="text-[11px] font-medium text-fg-muted">{{ t('profileModal.selfHosted.filterCores') }}</div>
                <div v-if="availableCores.length > 0" class="flex flex-wrap gap-1.5">
                  <FilterChip
                    v-for="core in availableCores"
                    :key="core"
                    :active="hasArrayItem(source.cores, core)"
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

          <!-- Output Options -->
          <div class="border-t border-line-subtle pt-3.5 space-y-3.5">
            <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <div class="space-y-1">
                <span class="block text-[11px] text-fg-muted">{{
                  t('profileModal.selfHosted.tagMatchModeLabel')
                }}</span>
                <Select
                  :model-value="source.tagMatchMode || 'any'"
                  @update:model-value="patchSource({ tagMatchMode: $event === 'all' ? 'all' : 'any' })"
                >
                  <SelectTrigger data-testid="self-hosted-tag-match-mode" size="sm">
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
                  :model-value="source.hostOverrideMode || 'both'"
                  @update:model-value="
                    patchSource({
                      hostOverrideMode: $event === 'override_only' || $event === 'direct_only' ? $event : 'both',
                    })
                  "
                >
                  <SelectTrigger data-testid="self-hosted-override-mode" size="sm">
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
                  :model-value="source.skipOfflineWorkers !== false"
                  @update:model-value="patchSource({ skipOfflineWorkers: Boolean($event) })"
                />
              </label>

              <label class="flex items-center justify-between gap-2 px-3 py-2 cursor-pointer">
                <div>
                  <div class="font-medium text-fg">{{ t('profileModal.selfHosted.includeClientlessTitle') }}</div>
                  <div class="text-[10px] text-fg-subtle">{{ t('profileModal.selfHosted.includeClientlessDesc') }}</div>
                </div>
                <Switch
                  :model-value="source.includeClientless !== false"
                  @update:model-value="patchSource({ includeClientless: Boolean($event) })"
                />
              </label>
            </div>

            <div class="space-y-1">
              <span class="block text-[11px] text-fg-muted">{{ t('profileModal.selfHosted.nameTemplateLabel') }}</span>
              <input
                :placeholder="t('profileModal.selfHosted.nameTemplatePlaceholder')"
                :value="source.nameTemplate || ''"
                class="w-full h-8 px-3 rounded-md border border-line bg-surface text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                type="text"
                @input="patchSource({ nameTemplate: ($event.target as HTMLInputElement).value })"
              />
            </div>

            <div v-if="source.mode !== 'manual' && (inbounds || []).length > 0" class="space-y-1.5">
              <div class="text-[11px] text-fg-muted">
                {{
                  t('profileModal.selfHosted.excludeInboundsLabel', {
                    count: source.excludeInboundIds?.length || 0,
                  })
                }}
              </div>
              <div class="max-h-32 overflow-y-auto flex flex-wrap gap-1.5 rounded-md border border-line bg-surface p-2">
                <button
                  v-for="ib in (inbounds || []).filter((x) => !x.tag?.startsWith('relay-in-'))"
                  :key="ib.id"
                  :class="
                    hasArrayItem(source.excludeInboundIds, ib.id)
                      ? 'border-status-danger-border bg-status-danger-bg text-status-danger font-medium'
                      : 'border-line bg-inset/50 text-fg-muted hover:border-line-strong hover:text-fg'
                  "
                  class="px-2 py-0.5 rounded-sm border text-[11px] transition-colors cursor-pointer"
                  type="button"
                  @click="toggleArrayItem('excludeInboundIds', ib.id)"
                >
                  {{ workerById.get(ib.workerId)?.name || ib.workerId }} / {{ ib.remark || ib.tag }}
                </button>
              </div>
            </div>
          </div>
        </div>
      </div>
    </template>

    <!-- Block 3: Inline Real-Time Match Previewer -->
    <div
      v-if="source.enabled"
      class="rounded-md border border-line bg-surface p-3.5 space-y-2.5"
      data-testid="self-hosted-live-preview"
    >
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div class="flex flex-wrap items-center gap-2">
          <Layers class="h-3.5 w-3.5 text-fg-muted" />
          <span class="font-semibold text-fg">{{ t('profileModal.selfHosted.livePreviewTitle') }}</span>
          <Loader2 v-if="previewLoading" class="h-3.5 w-3.5 animate-spin text-fg-muted" />
          <template v-else-if="previewResult?.summary">
            <Badge class="px-2 text-fg" size="xs" variant="muted">
              {{
                t('profileModal.selfHosted.previewSummary', {
                  workers: previewResult.summary.totalWorkers,
                  inbounds: previewResult.summary.totalInbounds,
                  nodes: previewResult.summary.estimatedNodeCount,
                })
              }}
            </Badge>
            <span
              v-if="previewResult.summary.skippedOfflineInbounds > 0"
              class="px-2 py-0.5 rounded-sm border border-amber-500/30 bg-amber-500/10 text-amber-600 dark:text-amber-400 text-[11px]"
            >
              {{
                t('profileModal.selfHosted.skippedOfflineBadge', {
                  count: previewResult.summary.skippedOfflineInbounds,
                })
              }}
            </span>
          </template>
        </div>
        <button
          :disabled="previewLoading"
          class="inline-flex h-6 px-2 items-center gap-1 rounded-sm border border-line bg-transparent text-[11px] text-fg-muted hover:border-line-strong hover:text-fg transition-colors disabled:opacity-50"
          type="button"
          @click="runPreviewNow"
        >
          <RefreshCw class="h-3 w-3" />
          {{ t('profileModal.selfHosted.refreshPreview') }}
        </button>
      </div>

      <div v-if="previewError" class="callout-danger text-[11px]">
        {{ previewError }}
      </div>

      <template v-else-if="previewResult?.matchedInbounds">
        <div v-if="previewResult.matchedInbounds.length === 0" class="py-3 text-center text-fg-subtle text-[11px]">
          {{ t('profileModal.selfHosted.emptyPreviewMatch') }}
        </div>

        <div v-else class="space-y-2">
          <!-- Matched Workers Summary Chips -->
          <div class="flex flex-wrap gap-1.5">
            <span
              v-for="wk in previewResult.matchedWorkers"
              :key="wk.id"
              :class="wk.skippedByOffline ? 'opacity-60 border-dashed' : ''"
              class="inline-flex items-center gap-1.5 px-2 py-0.5 rounded-sm border border-line bg-inset/60 text-[11px] text-fg"
            >
              <Wifi v-if="wk.online" aria-hidden="true" class="h-3 w-3 text-emerald-500 shrink-0" />
              <WifiOff v-else aria-hidden="true" class="h-3 w-3 text-fg-muted shrink-0" />
              <CountryFlag :code="wk.region" size="xs" />
              <span>{{ wk.name }}</span>
              <span class="font-mono text-[10px] text-fg-muted">({{ wk.inboundCount }})</span>
            </span>
          </div>

          <!-- Matched Inbounds Compact List -->
          <div class="max-h-44 overflow-y-auto divide-y divide-line-subtle rounded-md border border-line bg-inset/20">
            <div
              v-for="ib in previewResult.matchedInbounds"
              :key="ib.id"
              :class="ib.skippedByOffline ? 'opacity-55' : ''"
              class="flex flex-wrap items-center justify-between gap-2 px-3 py-1.5 text-[11px]"
            >
              <div class="flex items-center gap-2 min-w-0">
                <Wifi
                  v-if="ib.workerOnline"
                  :title="t('profileModal.selfHosted.statusOnline')"
                  aria-hidden="true"
                  class="h-3 w-3 text-emerald-500 shrink-0"
                />
                <WifiOff
                  v-else
                  :title="t('profileModal.selfHosted.statusOffline')"
                  aria-hidden="true"
                  class="h-3 w-3 text-fg-muted shrink-0"
                />
                <span class="font-medium text-fg truncate">{{ ib.remark || ib.id }}</span>
                <span class="text-fg-subtle truncate">@ {{ ib.workerName }}</span>
                <Badge class="bg-surface px-1 font-mono uppercase" size="2xs" variant="default">
                  {{ ib.protocol }}
                </Badge>
                <span class="inline-flex items-center gap-0.5 text-[10px] font-mono text-fg-subtle">
                  <Cpu class="h-2.5 w-2.5" />{{ ib.core || 'xray' }}
                </span>
              </div>
              <div class="flex items-center gap-1.5 shrink-0 font-mono text-[10px]">
                <span v-if="ib.skippedByOffline" class="text-amber-500">{{
                  t('profileModal.selfHosted.skippedOfflineLabel')
                }}</span>
                <span v-else class="text-fg-muted">
                  {{ t('profileModal.selfHosted.estimatedNodes', { count: ib.estimatedNodeCount }) }}
                  <template v-if="ib.hostOverrideCount > 0">{{
                    t('profileModal.selfHosted.hostOverrideSuffix', { count: ib.hostOverrideCount })
                  }}</template>
                </span>
              </div>
            </div>
          </div>
        </div>
      </template>
    </div>
  </div>
</template>

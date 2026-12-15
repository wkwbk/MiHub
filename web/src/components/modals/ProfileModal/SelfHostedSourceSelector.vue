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
  Search,
  Server,
  SlidersHorizontal,
  Wifi,
  WifiOff,
} from '@lucide/vue';
import type {
  ProfileSelfHostedHostOverrideMode,
  ProfileSelfHostedSource,
  ProfileSelfHostedSourceMode,
  ProfileSelfHostedTagMatchMode,
  SelfHostedSourcePreviewResult,
} from '@/core/types.js';
import type { InboundSpec, WorkerInfo } from '@/components/agents/types.js';
import { previewSelfHostedSource } from '@/lib/api.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Checkbox } from '@/components/ui/checkbox/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';

const props = withDefaults(
  defineProps<{
    modelValue?: ProfileSelfHostedSource | null;
    workers?: WorkerInfo[];
    inbounds?: InboundSpec[];
    headless?: boolean;
  }>(),
  {
    modelValue: null,
    workers: () => [],
    inbounds: () => [],
    headless: false,
  },
);

const emit = defineEmits<{
  'update:modelValue': [value: ProfileSelfHostedSource];
  'go-hosts': [];
}>();

function normalizeMode(rawMode: unknown): ProfileSelfHostedSourceMode {
  if (rawMode === 'selector' || rawMode === 'filter') return 'selector';
  if (rawMode === 'manual') return 'manual';
  return 'all';
}

function normalizeSource(raw?: ProfileSelfHostedSource | null): ProfileSelfHostedSource {
  const mode = normalizeMode(raw?.mode);
  const tagMatchMode: ProfileSelfHostedTagMatchMode = raw?.tagMatchMode === 'all' ? 'all' : 'any';
  const hostOverrideMode: ProfileSelfHostedHostOverrideMode =
    raw?.hostOverrideMode === 'override_only' || raw?.hostOverrideMode === 'direct_only'
      ? raw.hostOverrideMode
      : 'both';
  const normalizedRegions = Array.isArray(raw?.regions)
    ? [...raw.regions]
    : Array.isArray(raw?.workerRegions)
      ? [...raw.workerRegions]
      : [];
  return {
    enabled: Boolean(raw?.enabled),
    mode,
    workerGroups: Array.isArray(raw?.workerGroups) ? [...raw.workerGroups] : [],
    regions: normalizedRegions,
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
      (src.workerGroups && src.workerGroups.length > 0) ||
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
  if ((s.workerGroups?.length || 0) > 0) count++;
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
    (s.workerGroups?.length || 0) > 0 ||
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
  delete next.workerRegions;
  emit('update:modelValue', next);
}

function handleAllServersToggle(isAll: boolean): void {
  if (isAll) {
    patchSource({
      mode: 'all',
      workerIds: [],
      workerGroups: [],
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
  | 'workerGroups'
  | 'regions'
  | 'workerTags'
  | 'workerIds'
  | 'protocols'
  | 'cores'
  | 'inboundTags'
  | 'inboundIds'
  | 'excludeInboundIds';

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
    return `${wk.name || ''} ${wk.id} ${wk.region || ''} ${wk.group || ''} ${tags}`
      .toLowerCase()
      .includes(q);
  });
});

const selectedWorkersCount = computed(() => {
  const existing = new Set((props.workers || []).map((w) => w.id.toLowerCase()));
  return (source.value.workerIds || []).filter((id) => existing.has(id.toLowerCase())).length;
});

const availableGroups = computed(() =>
  uniqueSorted([...(props.workers || []).map((w) => w.group), ...(source.value.workerGroups || [])]),
);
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
  uniqueSorted([
    ...(props.inbounds || []).map((ib) => ib.core || 'xray'),
    ...(source.value.cores || []),
  ]),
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
      return `${ib.remark} ${ib.protocol} ${ib.core || ''} ${ib.port} ${wkName} ${tags}`
        .toLowerCase()
        .includes(q);
    });
});

async function runPreviewNow() {
  if (!source.value.enabled) {
    previewResult.value = null;
    previewError.value = '';
    previewLoading.value = false;
    return;
  }
  const seq = ++previewSeq;
  previewLoading.value = true;
  previewError.value = '';
  try {
    const res = await previewSelfHostedSource(source.value);
    if (seq !== previewSeq) return;
    previewResult.value = res && res.summary ? res : null;
  } catch (err) {
    if (seq !== previewSeq) return;
    previewError.value = err instanceof Error ? err.message : '匹配预览请求失败';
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
  <div class="space-y-3.5 text-xs" data-testid="self-hosted-source-selector">
    <!-- Standalone Header Bar (hidden when embedded in ProfileModal accordion header) -->
    <div
      v-if="!headless"
      class="flex items-start justify-between gap-3 rounded-md border border-line bg-inset/40 p-3.5"
    >
      <div class="flex items-start gap-2.5 min-w-0">
        <div class="mt-0.5 flex h-7 w-7 shrink-0 items-center justify-center rounded-md border border-line bg-surface text-fg">
          <Server class="h-3.5 w-3.5" />
        </div>
        <div class="min-w-0">
          <div class="font-semibold text-fg">自建节点</div>
          <p class="mt-0.5 text-[11px] text-fg-muted leading-relaxed">
            勾选服务器后，该服务器上新建或修改的入站会自动同步到此订阅组。
          </p>
        </div>
      </div>
      <Switch
        :model-value="source.enabled"
        aria-label="自建节点"
        class="shrink-0 mt-0.5"
        data-testid="self-hosted-source-enable-switch"
        @update:model-value="patchSource({ enabled: Boolean($event) })"
      />
    </div>

    <template v-if="source.enabled">
      <!-- 0 Servers Empty Prompt -->
      <div
        v-if="(workers || []).length === 0"
        class="flex flex-wrap items-center justify-between gap-2 rounded-md border border-dashed border-line bg-inset/25 px-3 py-2.5 text-[11px] text-fg-muted"
        data-testid="self-hosted-no-workers-hint"
      >
        <span>当前尚未接入服务器，接入后即可在此勾选服务器并自动同步自建节点。</span>
        <button
          class="inline-flex items-center gap-1 font-medium text-fg hover:text-accent transition-colors cursor-pointer shrink-0"
          data-testid="self-hosted-go-hosts-btn"
          type="button"
          @click="emit('go-hosts')"
        >
          <span>去接入服务器</span>
          <ArrowRight class="h-3 w-3" />
        </button>
      </div>

      <template v-else>
        <!-- Top Primary Toggle: All Servers -->
        <div class="flex items-center justify-between gap-3 rounded-md border border-line bg-surface px-3.5 py-2.5">
          <div class="min-w-0">
            <div class="font-medium text-fg">全部服务器（新接入服务器自动包含）</div>
            <div class="mt-0.5 text-[11px] text-fg-subtle">
              开启时自动包含所有服务器上的可用入站；关闭后可直接勾选特定服务器
            </div>
          </div>
          <Switch
            :model-value="source.mode === 'all'"
            aria-label="全部服务器（新接入服务器自动包含）"
            class="shrink-0"
            data-testid="self-hosted-all-servers-toggle"
            @update:model-value="handleAllServersToggle(Boolean($event))"
          />
        </div>

        <!-- Default Flat Server Checkbox List when not "all" -->
        <div
          v-if="source.mode === 'selector'"
          class="rounded-md border border-line bg-inset/25 p-3 space-y-2.5"
          data-testid="self-hosted-worker-list"
        >
          <div class="flex flex-wrap items-center justify-between gap-2">
            <span class="font-medium text-fg">
              选择服务器（已选 {{ selectedWorkersCount }} / {{ workers.length }} 台）
            </span>
            <div class="flex items-center gap-1.5">
              <button
                v-if="workers.length > 1"
                class="rounded border border-line bg-surface px-2 py-0.5 text-[11px] text-fg-muted hover:border-line-strong hover:text-fg transition-colors cursor-pointer"
                data-testid="self-hosted-select-all-workers"
                type="button"
                @click="selectAllWorkers"
              >
                全选
              </button>
              <button
                v-if="(source.workerIds?.length || 0) > 0"
                class="rounded border border-line bg-surface px-2 py-0.5 text-[11px] text-fg-muted hover:border-line-strong hover:text-fg transition-colors cursor-pointer"
                data-testid="self-hosted-clear-workers"
                type="button"
                @click="clearSelectedWorkers"
              >
                清空
              </button>
            </div>
          </div>

          <div v-if="workers.length > 6" class="relative">
            <Search class="pointer-events-none absolute left-2.5 top-1/2 -translate-y-1/2 h-3.5 w-3.5 text-fg-subtle" />
            <input
              v-model="workerSearch"
              class="h-7 w-full pl-8 pr-3 rounded-md border border-line bg-surface text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
              data-testid="self-hosted-worker-search"
              placeholder="搜索服务器名称、地区、分组或标签..."
              type="text"
            />
          </div>

          <p
            v-if="(source.workerIds?.length || 0) === 0"
            class="text-[11px] text-fg-subtle"
          >
            {{
              hasConditionFilters
                ? '当前未单独勾选服务器，将从符合下方高级筛选条件的所有服务器中汇总入站。'
                : '当前未单独勾选服务器，默认会包含全部服务器；勾选下方服务器可精确限定范围。'
            }}
          </p>

          <div
            v-if="filteredWorkers.length === 0"
            class="py-3 text-center text-[11px] text-fg-subtle rounded border border-dashed border-line bg-surface"
          >
            没有匹配的服务器
          </div>

          <div v-else class="max-h-56 overflow-y-auto divide-y divide-line/60 rounded-md border border-line bg-surface">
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
                <span
                  :class="wk.online ? 'bg-emerald-500' : 'bg-fg-subtle'"
                  :title="wk.online ? '在线' : '离线'"
                  class="h-2 w-2 rounded-full shrink-0"
                />
                <span class="font-medium text-fg truncate">{{ wk.name || wk.id }}</span>
                <span
                  v-if="wk.region"
                  class="px-1.5 py-0.2 rounded border border-line bg-inset font-mono text-[10px] text-fg-muted shrink-0"
                >
                  {{ wk.region }}
                </span>
                <span
                  v-if="wk.group"
                  class="px-1.5 py-0.2 rounded border border-line bg-inset text-[10px] text-fg-subtle shrink-0"
                >
                  {{ wk.group }}
                </span>
              </div>
              <span class="shrink-0 font-mono text-[11px] text-fg-muted">
                {{ getWorkerInboundCount(wk) }} 个入站
              </span>
            </label>
          </div>
        </div>

        <!-- Compact Banner when Manual Inbound Mode is active -->
        <div
          v-else-if="source.mode === 'manual'"
          class="flex flex-wrap items-center justify-between gap-2 rounded-md border border-line bg-inset/35 px-3.5 py-2.5 text-[11px]"
          data-testid="self-hosted-manual-mode-banner"
        >
          <span class="text-fg-muted">
            当前正在使用「按单个入站手动挑选」（已选
            <strong class="font-mono text-fg">{{ source.inboundIds?.length || 0 }}</strong> 个入站），可在下方高级区调整。
          </span>
          <button
            class="rounded border border-line bg-surface px-2 py-0.5 font-medium text-fg hover:border-line-strong transition-colors cursor-pointer shrink-0"
            data-testid="self-hosted-switch-to-selector-btn"
            type="button"
            @click="patchSource({ mode: 'selector' })"
          >
            切回勾选服务器
          </button>
        </div>

        <!-- Collapsible Advanced Filtering & Output Options -->
        <div class="rounded-md border border-line bg-inset/20">
          <button
            class="flex w-full items-center justify-between gap-2 px-3.5 py-2.5 text-left text-xs font-medium text-fg-muted hover:text-fg transition-colors cursor-pointer"
            data-testid="self-hosted-advanced-toggle"
            type="button"
            @click="toggleAdvancedPanel"
          >
            <span class="inline-flex items-center gap-1.5 min-w-0">
              <SlidersHorizontal class="h-3.5 w-3.5 shrink-0" />
              <span>高级筛选与选项</span>
              <span
                v-if="advancedConfigCount > 0"
                class="px-1.5 py-0.5 rounded-full border border-line bg-surface font-mono text-[10px] text-fg"
                data-testid="self-hosted-advanced-badge"
              >
                已配置 {{ advancedConfigCount }} 项
              </span>
            </span>
            <ChevronDown v-if="showAdvanced" class="h-3.5 w-3.5 shrink-0" />
            <ChevronRight v-else class="h-3.5 w-3.5 shrink-0" />
          </button>

          <div
            v-if="showAdvanced"
            class="border-t border-line px-3.5 py-3 space-y-3.5"
            data-testid="self-hosted-advanced-panel"
          >
            <!-- Switch to Per-Inbound Manual Picker -->
            <label
              class="flex items-center justify-between gap-2 rounded-md border border-line bg-surface px-3 py-2 cursor-pointer"
            >
              <div>
                <div class="font-medium text-fg">改为按单个入站手动挑选</div>
                <div class="text-[10px] text-fg-subtle">
                  开启后可精确勾选单条入站配置（不会自动包含后续新建入站）
                </div>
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
              class="rounded-md border border-line bg-inset/30 p-3 space-y-2.5"
              data-testid="self-hosted-manual-panel"
            >
              <div class="flex flex-wrap items-center justify-between gap-2">
                <span class="font-medium text-fg">选择入站（已选 {{ source.inboundIds?.length || 0 }} 个）</span>
                <input
                  v-model="manualInboundSearch"
                  class="h-7 w-full sm:w-56 px-2.5 rounded-md border border-line bg-surface text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
                  placeholder="搜索备注、服务器、协议或端口..."
                  type="text"
                />
              </div>
              <div v-if="selectableInbounds.length === 0" class="py-4 text-center text-fg-subtle">
                暂无可选入站
              </div>
              <div v-else class="max-h-52 overflow-y-auto divide-y divide-line/60 rounded-md border border-line bg-surface">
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
                        <span class="px-1 py-0.2 rounded border border-line bg-inset font-mono text-[10px] uppercase text-fg-muted">
                          {{ ib.protocol }}
                        </span>
                        <span class="font-mono text-[10px] text-fg-subtle">:{{ ib.port }}</span>
                      </div>
                      <div class="text-[10px] text-fg-subtle truncate">
                        {{ workerById.get(ib.workerId)?.name || ib.workerId }}
                        <template v-if="ib.tags && ib.tags.length > 0"> · {{ ib.tags.map((t) => `#${t}`).join(' ') }}</template>
                      </div>
                    </div>
                  </div>
                  <span
                    :class="ib.enabled ? 'text-emerald-500' : 'text-fg-subtle'"
                    class="shrink-0 text-[10px]"
                  >
                    {{ ib.enabled ? '启用' : '停用' }}
                  </span>
                </label>
              </div>
            </div>

            <!-- Dynamic Attribute Filters (when not manual inbound mode) -->
            <div
              v-else
              class="rounded-md border border-line bg-inset/30 p-3 space-y-3"
              data-testid="self-hosted-filter-panel"
            >
              <div class="text-[11px] font-medium text-fg">
                按属性条件筛选（点击任意条件后将切换为按条件匹配，留空表示不限）
              </div>

              <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div class="space-y-1.5">
                  <div class="text-[11px] font-medium text-fg-muted">服务器分组</div>
                  <div v-if="availableGroups.length > 0" class="flex flex-wrap gap-1.5">
                    <button
                      v-for="g in availableGroups"
                      :key="g"
                      :class="
                        hasArrayItem(source.workerGroups, g)
                          ? 'border-accent bg-accent/15 text-fg font-medium'
                          : 'border-line bg-surface text-fg-muted hover:border-line-strong hover:text-fg'
                      "
                      class="px-2 py-0.5 rounded-md border text-[11px] transition-colors cursor-pointer"
                      type="button"
                      @click="toggleArrayItem('workerGroups', g, true)"
                    >
                      {{ g }}
                    </button>
                  </div>
                  <p v-else class="text-[11px] text-fg-subtle">暂无服务器分组</p>
                </div>

                <div class="space-y-1.5">
                  <div class="text-[11px] font-medium text-fg-muted">地区</div>
                  <div v-if="availableRegions.length > 0" class="flex flex-wrap gap-1.5">
                    <button
                      v-for="r in availableRegions"
                      :key="r"
                      :class="
                        hasArrayItem(source.regions, r)
                          ? 'border-accent bg-accent/15 text-fg font-medium'
                          : 'border-line bg-surface text-fg-muted hover:border-line-strong hover:text-fg'
                      "
                      class="px-2 py-0.5 rounded-md border text-[11px] font-mono transition-colors cursor-pointer"
                      type="button"
                      @click="toggleArrayItem('regions', r, true)"
                    >
                      {{ r }}
                    </button>
                  </div>
                  <p v-else class="text-[11px] text-fg-subtle">暂无地区标签</p>
                </div>

                <div class="space-y-1.5">
                  <div class="text-[11px] font-medium text-fg-muted">服务器标签</div>
                  <div v-if="availableWorkerTags.length > 0" class="flex flex-wrap gap-1.5">
                    <button
                      v-for="tag in availableWorkerTags"
                      :key="tag"
                      :class="
                        hasArrayItem(source.workerTags, tag)
                          ? 'border-accent bg-accent/15 text-fg font-medium'
                          : 'border-line bg-surface text-fg-muted hover:border-line-strong hover:text-fg'
                      "
                      class="px-2 py-0.5 rounded-md border text-[11px] transition-colors cursor-pointer"
                      type="button"
                      @click="toggleArrayItem('workerTags', tag, true)"
                    >
                      #{{ tag }}
                    </button>
                  </div>
                  <p v-else class="text-[11px] text-fg-subtle">暂无服务器标签</p>
                </div>

                <div class="space-y-1.5">
                  <div class="text-[11px] font-medium text-fg-muted">入站标签</div>
                  <div v-if="availableInboundTags.length > 0" class="flex flex-wrap gap-1.5">
                    <button
                      v-for="tag in availableInboundTags"
                      :key="tag"
                      :class="
                        hasArrayItem(source.inboundTags, tag)
                          ? 'border-accent bg-accent/15 text-fg font-medium'
                          : 'border-line bg-surface text-fg-muted hover:border-line-strong hover:text-fg'
                      "
                      class="px-2 py-0.5 rounded-md border text-[11px] transition-colors cursor-pointer"
                      type="button"
                      @click="toggleArrayItem('inboundTags', tag, true)"
                    >
                      #{{ tag }}
                    </button>
                  </div>
                  <p v-else class="text-[11px] text-fg-subtle">暂无入站标签</p>
                </div>

                <div class="space-y-1.5">
                  <div class="text-[11px] font-medium text-fg-muted">协议类型</div>
                  <div v-if="availableProtocols.length > 0" class="flex flex-wrap gap-1.5">
                    <button
                      v-for="proto in availableProtocols"
                      :key="proto"
                      :class="
                        hasArrayItem(source.protocols, proto)
                          ? 'border-accent bg-accent/15 text-fg font-medium'
                          : 'border-line bg-surface text-fg-muted hover:border-line-strong hover:text-fg'
                      "
                      class="px-2 py-0.5 rounded-md border text-[11px] font-mono uppercase transition-colors cursor-pointer"
                      type="button"
                      @click="toggleArrayItem('protocols', proto, true)"
                    >
                      {{ proto }}
                    </button>
                  </div>
                  <p v-else class="text-[11px] text-fg-subtle">暂无入站协议</p>
                </div>

                <div class="space-y-1.5">
                  <div class="text-[11px] font-medium text-fg-muted">内核类型</div>
                  <div v-if="availableCores.length > 0" class="flex flex-wrap gap-1.5">
                    <button
                      v-for="core in availableCores"
                      :key="core"
                      :class="
                        hasArrayItem(source.cores, core)
                          ? 'border-accent bg-accent/15 text-fg font-medium'
                          : 'border-line bg-surface text-fg-muted hover:border-line-strong hover:text-fg'
                      "
                      class="px-2 py-0.5 rounded-md border text-[11px] font-mono transition-colors cursor-pointer"
                      type="button"
                      @click="toggleArrayItem('cores', core, true)"
                    >
                      {{ core }}
                    </button>
                  </div>
                  <p v-else class="text-[11px] text-fg-subtle">暂无内核信息</p>
                </div>
              </div>
            </div>

            <!-- Output Options -->
            <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <div class="space-y-1">
                <span class="block text-[11px] text-fg-muted">标签多选匹配方式</span>
                <Select
                  :model-value="source.tagMatchMode || 'any'"
                  @update:model-value="patchSource({ tagMatchMode: ($event === 'all' ? 'all' : 'any') })"
                >
                  <SelectTrigger data-testid="self-hosted-tag-match-mode" size="sm">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="any">满足任一项即可（默认）</SelectItem>
                    <SelectItem value="all">必须同时满足全部已选项</SelectItem>
                  </SelectContent>
                </Select>
              </div>

              <div class="space-y-1">
                <span class="block text-[11px] text-fg-muted">端点覆写输出方式</span>
                <Select
                  :model-value="source.hostOverrideMode || 'both'"
                  @update:model-value="
                    patchSource({
                      hostOverrideMode:
                        $event === 'override_only' || $event === 'direct_only' ? $event : 'both',
                    })
                  "
                >
                  <SelectTrigger data-testid="self-hosted-override-mode" size="sm">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="both">直连 + 优选域名都输出（默认）</SelectItem>
                    <SelectItem value="override_only">仅输出优选域名（无优选时回退直连）</SelectItem>
                    <SelectItem value="direct_only">仅输出服务器直连地址</SelectItem>
                  </SelectContent>
                </Select>
              </div>
            </div>

            <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <label class="flex items-center justify-between gap-2 rounded-md border border-line bg-surface px-3 py-2 cursor-pointer">
                <div>
                  <div class="font-medium text-fg">自动跳过离线服务器</div>
                  <div class="text-[10px] text-fg-subtle">拉取订阅时不返回离线服务器上的节点</div>
                </div>
                <Switch
                  :model-value="source.skipOfflineWorkers !== false"
                  @update:model-value="patchSource({ skipOfflineWorkers: Boolean($event) })"
                />
              </label>

              <label class="flex items-center justify-between gap-2 rounded-md border border-line bg-surface px-3 py-2 cursor-pointer">
                <div>
                  <div class="font-medium text-fg">包含无用户协议（如 WireGuard）</div>
                  <div class="text-[10px] text-fg-subtle">同时包含 WireGuard / Mixed / HTTP 等无需独立凭据的入站</div>
                </div>
                <Switch
                  :model-value="source.includeClientless !== false"
                  @update:model-value="patchSource({ includeClientless: Boolean($event) })"
                />
              </label>
            </div>

            <div class="space-y-1">
              <span class="block text-[11px] text-fg-muted">节点命名模板（可选）</span>
              <input
                :value="source.nameTemplate || ''"
                class="w-full h-8 px-3 rounded-md border border-line bg-surface text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                placeholder="例如: {workerName}-{remark}"
                type="text"
                @input="patchSource({ nameTemplate: ($event.target as HTMLInputElement).value })"
              />
            </div>

            <div v-if="source.mode !== 'manual' && (inbounds || []).length > 0" class="space-y-1.5">
              <div class="text-[11px] text-fg-muted">
                排除指定入站（已排除 {{ source.excludeInboundIds?.length || 0 }} 个）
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
                  class="px-2 py-0.5 rounded border text-[11px] transition-colors cursor-pointer"
                  type="button"
                  @click="toggleArrayItem('excludeInboundIds', ib.id)"
                >
                  {{ workerById.get(ib.workerId)?.name || ib.workerId }} / {{ ib.remark || ib.tag }}
                </button>
              </div>
            </div>
          </div>
        </div>
      </template>

      <!-- Inline Real-Time Match Previewer -->
      <div class="rounded-md border border-line bg-surface p-3.5 space-y-2.5" data-testid="self-hosted-live-preview">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="flex items-center gap-2">
            <Layers class="h-3.5 w-3.5 text-fg-muted" />
            <span class="font-semibold text-fg">实时匹配预览</span>
            <Loader2 v-if="previewLoading" class="h-3.5 w-3.5 animate-spin text-fg-muted" />
            <template v-else-if="previewResult?.summary">
              <span class="px-2 py-0.5 rounded-md border border-line bg-inset font-mono text-[11px] text-fg">
                {{ previewResult.summary.totalWorkers }} 台服务器 · {{ previewResult.summary.totalInbounds }} 个入站 · 预计
                {{ previewResult.summary.estimatedNodeCount }} 个节点
              </span>
              <span
                v-if="previewResult.summary.skippedOfflineInbounds > 0"
                class="px-2 py-0.5 rounded-md border border-amber-500/30 bg-amber-500/10 text-amber-600 dark:text-amber-400 text-[11px]"
              >
                离线跳过 {{ previewResult.summary.skippedOfflineInbounds }} 个入站
              </span>
            </template>
          </div>
          <button
            :disabled="previewLoading"
            class="inline-flex h-6 px-2 items-center gap-1 rounded border border-line bg-transparent text-[11px] text-fg-muted hover:border-line-strong hover:text-fg transition-colors disabled:opacity-50"
            type="button"
            @click="runPreviewNow"
          >
            <RefreshCw class="h-3 w-3" />
            刷新预览
          </button>
        </div>

        <div v-if="previewError" class="callout-danger text-[11px]">
          {{ previewError }}
        </div>

        <template v-else-if="previewResult?.matchedInbounds">
          <div
            v-if="previewResult.matchedInbounds.length === 0"
            class="py-3 text-center text-fg-subtle text-[11px] rounded border border-dashed border-line"
          >
            当前条件未命中任何启用中的自建入站
          </div>

          <div v-else class="space-y-2">
            <!-- Matched Workers Summary Chips -->
            <div class="flex flex-wrap gap-1.5">
              <span
                v-for="wk in previewResult.matchedWorkers"
                :key="wk.id"
                :class="wk.skippedByOffline ? 'opacity-60 border-dashed' : ''"
                class="inline-flex items-center gap-1.5 px-2 py-0.5 rounded-md border border-line bg-inset/60 text-[11px] text-fg"
              >
                <Wifi v-if="wk.online" class="h-3 w-3 text-emerald-500 shrink-0" />
                <WifiOff v-else class="h-3 w-3 text-fg-subtle shrink-0" />
                <span>{{ wk.name }}</span>
                <span class="font-mono text-[10px] text-fg-muted">({{ wk.inboundCount }})</span>
              </span>
            </div>

            <!-- Matched Inbounds Compact List -->
            <div class="max-h-44 overflow-y-auto divide-y divide-line/60 rounded-md border border-line bg-inset/25">
              <div
                v-for="ib in previewResult.matchedInbounds"
                :key="ib.id"
                :class="ib.skippedByOffline ? 'opacity-55' : ''"
                class="flex flex-wrap items-center justify-between gap-2 px-3 py-1.5 text-[11px]"
              >
                <div class="flex items-center gap-2 min-w-0">
                  <span
                    :class="ib.workerOnline ? 'bg-emerald-500' : 'bg-fg-subtle'"
                    class="h-1.5 w-1.5 rounded-full shrink-0"
                  />
                  <span class="font-medium text-fg truncate">{{ ib.remark || ib.id }}</span>
                  <span class="text-fg-subtle truncate">@ {{ ib.workerName }}</span>
                  <span class="px-1 py-0.2 rounded border border-line bg-surface font-mono text-[10px] uppercase text-fg-muted">
                    {{ ib.protocol }}
                  </span>
                  <span class="inline-flex items-center gap-0.5 text-[10px] font-mono text-fg-subtle">
                    <Cpu class="h-2.5 w-2.5" />{{ ib.core || 'xray' }}
                  </span>
                </div>
                <div class="flex items-center gap-1.5 shrink-0 font-mono text-[10px]">
                  <span v-if="ib.skippedByOffline" class="text-amber-500">离线已跳过</span>
                  <span v-else class="text-fg-muted">
                    {{ ib.variantCount }} 个节点
                    <template v-if="ib.hostOverrideCount > 0">（含 {{ ib.hostOverrideCount }} 个优选地址）</template>
                  </span>
                </div>
              </div>
            </div>
          </div>
        </template>
      </div>
    </template>
  </div>
</template>

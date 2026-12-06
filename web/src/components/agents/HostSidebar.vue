<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import {
  ArrowUpDown,
  ChevronDown,
  ChevronRight,
  Eye,
  EyeOff,
  Layers,
  Loader2,
  Plus,
  Search,
  X,
} from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { BLURRED_IP_CLASS, getMemPercent, getPublicHostText } from './constants.js';
import type { WorkerInfo } from './types.js';

type HostSortBy = 'attention' | 'name' | 'region' | 'cpu' | 'mem';

const props = withDefaults(
  defineProps<{
    workers: WorkerInfo[];
    selectedWorkerId: string;
    hideIp: boolean;
    loading?: boolean;
  }>(),
  {
    loading: false,
  },
);

const emit = defineEmits<{
  select: [workerId: string];
  onboard: [];
  'toggle-hide-ip': [];
}>();

const { t } = useI18n();
const hostSearchQuery = ref('');
const hostStatusFilter = ref<'all' | 'online' | 'offline'>('all');
const hostRegionFilter = ref<string>('all');
const hostSortBy = ref<HostSortBy>('attention');
const groupByRegion = ref(false);
const collapsedRegions = ref<Record<string, boolean>>({});

const onlineWorkers = computed(() => props.workers.filter((w) => w.online));

function normalizeRegion(region?: string): string {
  const val = (region || '').trim();
  return val ? val.toUpperCase() : 'AUTO';
}

const regionStats = computed(() => {
  const counts = new Map<string, { region: string; total: number; online: number }>();
  for (const wk of props.workers) {
    const region = normalizeRegion(wk.region);
    const entry = counts.get(region) || { region, total: 0, online: 0 };
    entry.total += 1;
    if (wk.online) entry.online += 1;
    counts.set(region, entry);
  }
  return Array.from(counts.values()).sort((a, b) => a.region.localeCompare(b.region));
});

watch(regionStats, (stats) => {
  if (hostRegionFilter.value !== 'all' && !stats.some((s) => s.region === hostRegionFilter.value)) {
    hostRegionFilter.value = 'all';
  }
});

function getAttentionScore(wk: WorkerInfo): number {
  const cpu = wk.metrics?.cpuPercent ?? 0;
  const mem = wk.metrics ? getMemPercent(wk.metrics) : 0;
  const peak = Math.max(cpu, mem);
  if (!wk.online) return 1000 + peak;
  const syncingBonus = wk.appliedVersion !== wk.configVersion ? 200 : 0;
  const highLoadBonus = peak >= 85 ? 100 : 0;
  return syncingBonus + highLoadBonus + peak;
}

function compareWorkers(a: WorkerInfo, b: WorkerInfo): number {
  switch (hostSortBy.value) {
    case 'attention': {
      const diff = getAttentionScore(b) - getAttentionScore(a);
      if (diff !== 0) return diff;
      return a.name.localeCompare(b.name);
    }
    case 'cpu': {
      const diff = (b.metrics?.cpuPercent ?? -1) - (a.metrics?.cpuPercent ?? -1);
      if (diff !== 0) return diff;
      return a.name.localeCompare(b.name);
    }
    case 'mem': {
      const aMem = a.metrics ? getMemPercent(a.metrics) : -1;
      const bMem = b.metrics ? getMemPercent(b.metrics) : -1;
      if (bMem !== aMem) return bMem - aMem;
      return a.name.localeCompare(b.name);
    }
    case 'region': {
      const rDiff = normalizeRegion(a.region).localeCompare(normalizeRegion(b.region));
      if (rDiff !== 0) return rDiff;
      return a.name.localeCompare(b.name);
    }
    case 'name':
    default:
      return a.name.localeCompare(b.name);
  }
}

const filteredWorkers = computed(() => {
  const q = hostSearchQuery.value.trim().toLowerCase();
  return props.workers
    .filter((wk) => {
      if (hostStatusFilter.value === 'online' && !wk.online) return false;
      if (hostStatusFilter.value === 'offline' && wk.online) return false;
      if (hostRegionFilter.value !== 'all' && normalizeRegion(wk.region) !== hostRegionFilter.value) {
        return false;
      }
      if (!q) return true;
      const hostPart = props.hideIp ? '' : wk.publicHost;
      const hay = `${wk.name} ${wk.region || ''} ${hostPart} ${wk.id}`.toLowerCase();
      return hay.includes(q);
    })
    .sort(compareWorkers);
});

const groupedWorkers = computed(() => {
  const groups = new Map<string, { region: string; onlineCount: number; workers: WorkerInfo[] }>();
  for (const wk of filteredWorkers.value) {
    const region = normalizeRegion(wk.region);
    let group = groups.get(region);
    if (!group) {
      group = { region, onlineCount: 0, workers: [] };
      groups.set(region, group);
    }
    group.workers.push(wk);
    if (wk.online) group.onlineCount += 1;
  }
  return Array.from(groups.values()).sort((a, b) => {
    if (hostSortBy.value === 'attention') {
      const aOffline = a.workers.length - a.onlineCount;
      const bOffline = b.workers.length - b.onlineCount;
      if (bOffline !== aOffline) return bOffline - aOffline;
    }
    return a.region.localeCompare(b.region);
  });
});

function toggleRegionGroup(region: string) {
  collapsedRegions.value = {
    ...collapsedRegions.value,
    [region]: !collapsedRegions.value[region],
  };
}
</script>

<template>
  <aside class="w-full lg:w-[296px] lg:shrink-0 rounded-md border border-line bg-surface card-shadow overflow-hidden">
    <div class="p-3 border-b border-line space-y-2.5">
      <div class="flex items-center justify-between gap-2">
        <h2 class="text-xs font-semibold text-fg truncate">
          {{ t('agents.sidebar.title', { online: onlineWorkers.length, total: workers.length }) }}
        </h2>
        <div class="flex items-center gap-1.5 shrink-0">
          <button
            type="button"
            class="inline-flex h-7 w-7 items-center justify-center rounded-md border transition-colors"
            :class="
              hideIp
                ? 'border-line-strong bg-active text-fg'
                : 'border-line bg-transparent text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg'
            "
            :title="hideIp ? t('agents.sidebar.showIp') : t('agents.sidebar.hideIp')"
            :aria-label="hideIp ? t('agents.sidebar.showIp') : t('agents.sidebar.hideIp')"
            @click="emit('toggle-hide-ip')"
          >
            <EyeOff v-if="hideIp" class="h-3.5 w-3.5" />
            <Eye v-else class="h-3.5 w-3.5" />
          </button>
          <button
            type="button"
            class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
            @click="emit('onboard')"
          >
            <Plus class="h-3 w-3" />
            {{ t('agents.sidebar.onboardHost') }}
          </button>
        </div>
      </div>

      <!-- Host Search Box -->
      <div class="relative">
        <Search class="h-3.5 w-3.5 text-fg-muted absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
        <input
          v-model="hostSearchQuery"
          type="text"
          :placeholder="t('agents.sidebar.searchPlaceholder')"
          class="w-full h-8 pl-8 pr-7 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
        />
        <button
          v-if="hostSearchQuery"
          type="button"
          class="absolute right-1.5 top-1/2 -translate-y-1/2 inline-flex h-5 w-5 items-center justify-center rounded text-fg-muted hover:text-fg hover:bg-hover transition-colors"
          :aria-label="t('agents.sidebar.clearSearch')"
          @click="hostSearchQuery = ''"
        >
          <X class="h-3 w-3" />
        </button>
      </div>

      <!-- Status Filter Pills -->
      <div class="grid grid-cols-3 gap-0.5 rounded-md border border-line bg-inset p-0.5 text-[11px]">
        <button
          type="button"
          class="py-1 rounded-sm font-medium transition-colors"
          :class="
            hostStatusFilter === 'all'
              ? 'bg-active text-fg font-semibold'
              : 'text-fg-muted hover:text-fg hover:bg-hover/60'
          "
          @click="hostStatusFilter = 'all'"
        >
          {{ t('agents.sidebar.filterAll', { count: workers.length }) }}
        </button>
        <button
          type="button"
          class="py-1 rounded-sm font-medium transition-colors"
          :class="
            hostStatusFilter === 'online'
              ? 'bg-active text-fg font-semibold'
              : 'text-fg-muted hover:text-fg hover:bg-hover/60'
          "
          @click="hostStatusFilter = 'online'"
        >
          {{ t('agents.sidebar.filterOnline', { count: onlineWorkers.length }) }}
        </button>
        <button
          type="button"
          class="py-1 rounded-sm font-medium transition-colors"
          :class="
            hostStatusFilter === 'offline'
              ? 'bg-active text-fg font-semibold'
              : 'text-fg-muted hover:text-fg hover:bg-hover/60'
          "
          @click="hostStatusFilter = 'offline'"
        >
          {{ t('agents.sidebar.filterOffline', { count: workers.length - onlineWorkers.length }) }}
        </button>
      </div>

      <!-- Sort & Region Group Toolbar -->
      <div v-if="workers.length > 1" class="flex items-center gap-1.5">
        <label class="relative flex-1 min-w-0">
          <ArrowUpDown class="h-3 w-3 text-fg-muted absolute left-2 top-1/2 -translate-y-1/2 pointer-events-none" />
          <select
            v-model="hostSortBy"
            data-testid="host-sidebar-sort"
            :aria-label="t('agents.sidebar.sortLabel')"
            class="w-full h-7 pl-6 pr-2 rounded-md border border-line bg-inset text-[11px] text-fg focus:border-line-strong focus:outline-none cursor-pointer"
          >
            <option value="attention">{{ t('agents.sidebar.sortAttention') }}</option>
            <option value="name">{{ t('agents.sidebar.sortName') }}</option>
            <option value="region">{{ t('agents.sidebar.sortRegion') }}</option>
            <option value="cpu">{{ t('agents.sidebar.sortCpu') }}</option>
            <option value="mem">{{ t('agents.sidebar.sortMem') }}</option>
          </select>
        </label>
        <button
          type="button"
          data-testid="host-sidebar-group-toggle"
          class="inline-flex h-7 px-2 items-center justify-center gap-1 whitespace-nowrap rounded-md border text-[11px] font-medium transition-colors shrink-0"
          :class="
            groupByRegion
              ? 'border-line-strong bg-active text-fg'
              : 'border-line bg-inset text-fg-muted hover:border-line-strong hover:text-fg'
          "
          :title="t('agents.sidebar.groupByRegion')"
          @click="groupByRegion = !groupByRegion"
        >
          <Layers class="h-3 w-3 shrink-0" />
          <span>{{ t('agents.sidebar.groupByRegion') }}</span>
        </button>
      </div>

      <!-- Quick Region Filter Chips (shown when 2+ regions exist) -->
      <div
        v-if="regionStats.length > 1"
        data-testid="host-sidebar-region-chips"
        class="flex items-center gap-1 overflow-x-auto no-scrollbar pt-0.5"
      >
        <button
          type="button"
          class="shrink-0 px-2 py-0.5 rounded-md border text-[11px] font-medium transition-colors"
          :class="
            hostRegionFilter === 'all'
              ? 'border-line-strong bg-active text-fg'
              : 'border-line bg-inset/60 text-fg-muted hover:text-fg hover:border-line-strong'
          "
          @click="hostRegionFilter = 'all'"
        >
          {{ t('agents.sidebar.allRegions') }}
        </button>
        <button
          v-for="item in regionStats"
          :key="item.region"
          type="button"
          class="shrink-0 px-2 py-0.5 rounded-md border text-[11px] font-mono transition-colors"
          :class="
            hostRegionFilter === item.region
              ? 'border-line-strong bg-active text-fg font-semibold'
              : 'border-line bg-inset/60 text-fg-muted hover:text-fg hover:border-line-strong'
          "
          @click="hostRegionFilter = hostRegionFilter === item.region ? 'all' : item.region"
        >
          {{ item.region }} <span class="text-fg-subtle">{{ item.total }}</span>
        </button>
      </div>
    </div>

    <div v-if="loading && workers.length === 0" class="p-4 flex items-center gap-2 text-xs text-fg-muted">
      <Loader2 class="h-3.5 w-3.5 animate-spin shrink-0" />
      <span>{{ t('agents.sidebar.loading') }}</span>
    </div>
    <div v-else-if="workers.length === 0" class="p-4 text-xs text-fg-muted">
      {{ t('agents.sidebar.emptyPrefix') }}<code class="px-1 py-0.5 rounded bg-hover">worker-agent</code>{{ t('agents.sidebar.emptySuffix') }}
    </div>
    <div v-else-if="filteredWorkers.length === 0" class="p-4 text-xs text-fg-muted">
      {{ t('agents.sidebar.noMatch') }}
    </div>

    <!-- Grouped by Region Vertical List -->
    <div
      v-else-if="groupByRegion"
      class="flex flex-col gap-2 lg:overflow-y-auto lg:max-h-[calc(100vh-270px)] p-2.5"
    >
      <div v-for="group in groupedWorkers" :key="group.region" class="space-y-1">
        <button
          type="button"
          class="w-full flex items-center justify-between gap-2 px-2 py-1 rounded text-[11px] font-medium text-fg-muted hover:bg-hover/60 hover:text-fg transition-colors"
          @click="toggleRegionGroup(group.region)"
        >
          <span class="inline-flex items-center gap-1 min-w-0">
            <ChevronRight v-if="collapsedRegions[group.region]" class="h-3 w-3 shrink-0" />
            <ChevronDown v-else class="h-3 w-3 shrink-0" />
            <span class="font-mono font-semibold text-fg">{{ group.region }}</span>
          </span>
          <span class="font-mono text-[10px] text-fg-subtle shrink-0">
            {{ group.onlineCount }}/{{ group.workers.length }}
          </span>
        </button>

        <div v-if="!collapsedRegions[group.region]" class="flex flex-col gap-1.5">
          <button
            v-for="wk in group.workers"
            :key="wk.id"
            type="button"
            data-testid="host-sidebar-item"
            class="w-full text-left rounded-md border px-2.5 py-2 transition-colors space-y-1"
            :class="
              selectedWorkerId === wk.id
                ? 'border-line-strong bg-active'
                : 'border-line bg-inset/50 hover:border-line-strong hover:bg-hover/60'
            "
            @click="emit('select', wk.id)"
          >
            <div class="flex items-center justify-between gap-2">
              <div class="flex items-center gap-1.5 min-w-0">
                <span
                  class="h-2 w-2 rounded-full shrink-0"
                  :class="wk.online ? 'bg-emerald-500' : 'bg-fg-subtle'"
                />
                <span class="text-xs font-semibold text-fg truncate">{{ wk.name }}</span>
                <span
                  v-if="wk.connectionMode === 'dial'"
                  class="text-[10px] px-1 py-px rounded border border-line bg-inset/80 text-fg-muted shrink-0"
                >
                  {{ t('agents.sidebar.modeDial') }}
                </span>
              </div>
              <div class="flex items-center gap-1 shrink-0">
                <span class="text-[10px] font-mono text-fg-muted">{{ t('agents.sidebar.inboundsCount', { count: wk.inboundsCount }) }}</span>
                <ChevronRight class="h-3.5 w-3.5 text-fg-subtle lg:hidden" />
              </div>
            </div>

            <div class="flex items-center justify-between gap-2 text-[11px] font-mono text-fg-muted">
              <div class="flex items-center gap-1.5 min-w-0">
                <span class="truncate" :class="hideIp && wk.publicHost?.trim() ? BLURRED_IP_CLASS : ''">{{ getPublicHostText(wk.publicHost) }}</span>
                <span
                  class="shrink-0 text-[10px]"
                  :class="wk.appliedVersion !== wk.configVersion ? 'text-amber-500 font-semibold' : 'text-fg-subtle'"
                >
                  v{{ wk.appliedVersion }}/v{{ wk.configVersion }}
                </span>
              </div>
              <div v-if="wk.metrics" class="flex items-center gap-1.5 shrink-0 text-[10px]">
                <span :class="wk.metrics.cpuPercent >= 85 ? 'text-rose-500 font-semibold' : ''">
                  C {{ wk.metrics.cpuPercent.toFixed(0) }}%
                </span>
                <span :class="getMemPercent(wk.metrics) >= 85 ? 'text-rose-500 font-semibold' : ''">
                  M {{ getMemPercent(wk.metrics) }}%
                </span>
              </div>
            </div>

            <div v-if="wk.metrics" class="grid grid-cols-2 gap-1.5 pt-0.5">
              <div class="h-1 rounded-full bg-line overflow-hidden">
                <div
                  class="h-full rounded-full transition-all"
                  :class="wk.metrics.cpuPercent >= 85 ? 'bg-rose-500' : 'bg-emerald-500'"
                  :style="{ width: `${Math.min(100, wk.metrics.cpuPercent)}%` }"
                />
              </div>
              <div class="h-1 rounded-full bg-line overflow-hidden">
                <div
                  class="h-full rounded-full transition-all"
                  :class="getMemPercent(wk.metrics) >= 85 ? 'bg-rose-500' : 'bg-sky-500'"
                  :style="{ width: `${getMemPercent(wk.metrics)}%` }"
                />
              </div>
            </div>
          </button>
        </div>
      </div>
    </div>

    <!-- Flat Compact Vertical List -->
    <div
      v-else
      class="flex flex-col gap-1.5 lg:overflow-y-auto lg:max-h-[calc(100vh-270px)] p-2.5"
    >
      <button
        v-for="wk in filteredWorkers"
        :key="wk.id"
        type="button"
        data-testid="host-sidebar-item"
        class="w-full text-left rounded-md border px-2.5 py-2 transition-colors space-y-1"
        :class="
          selectedWorkerId === wk.id
            ? 'border-line-strong bg-active'
            : 'border-line bg-inset/50 hover:border-line-strong hover:bg-hover/60'
        "
        @click="emit('select', wk.id)"
      >
        <div class="flex items-center justify-between gap-2">
          <div class="flex items-center gap-1.5 min-w-0">
            <span
              class="h-2 w-2 rounded-full shrink-0"
              :class="wk.online ? 'bg-emerald-500' : 'bg-fg-subtle'"
            />
            <span class="text-xs font-semibold text-fg truncate">{{ wk.name }}</span>
            <span
              v-if="wk.connectionMode === 'dial'"
              class="text-[10px] px-1 py-px rounded border border-line bg-inset/80 text-fg-muted shrink-0"
            >
              {{ t('agents.sidebar.modeDial') }}
            </span>
            <span class="text-[10px] px-1 py-px rounded border border-line bg-inset/60 text-fg-muted font-mono shrink-0">
              {{ wk.region || 'AUTO' }}
            </span>
          </div>
          <div class="flex items-center gap-1 shrink-0">
            <span class="text-[10px] font-mono text-fg-muted">{{ t('agents.sidebar.inboundsCount', { count: wk.inboundsCount }) }}</span>
            <ChevronRight class="h-3.5 w-3.5 text-fg-subtle lg:hidden" />
          </div>
        </div>

        <div class="flex items-center justify-between gap-2 text-[11px] font-mono text-fg-muted">
          <div class="flex items-center gap-1.5 min-w-0">
            <span class="truncate" :class="hideIp && wk.publicHost?.trim() ? BLURRED_IP_CLASS : ''">{{ getPublicHostText(wk.publicHost) }}</span>
            <span
              class="shrink-0 text-[10px]"
              :class="wk.appliedVersion !== wk.configVersion ? 'text-amber-500 font-semibold' : 'text-fg-subtle'"
            >
              v{{ wk.appliedVersion }}/v{{ wk.configVersion }}
            </span>
          </div>
          <div v-if="wk.metrics" class="flex items-center gap-1.5 shrink-0 text-[10px]">
            <span :class="wk.metrics.cpuPercent >= 85 ? 'text-rose-500 font-semibold' : ''">
              C {{ wk.metrics.cpuPercent.toFixed(0) }}%
            </span>
            <span :class="getMemPercent(wk.metrics) >= 85 ? 'text-rose-500 font-semibold' : ''">
              M {{ getMemPercent(wk.metrics) }}%
            </span>
          </div>
        </div>

        <div v-if="wk.metrics" class="grid grid-cols-2 gap-1.5 pt-0.5">
          <div class="h-1 rounded-full bg-line overflow-hidden">
            <div
              class="h-full rounded-full transition-all"
              :class="wk.metrics.cpuPercent >= 85 ? 'bg-rose-500' : 'bg-emerald-500'"
              :style="{ width: `${Math.min(100, wk.metrics.cpuPercent)}%` }"
            />
          </div>
          <div class="h-1 rounded-full bg-line overflow-hidden">
            <div
              class="h-full rounded-full transition-all"
              :class="getMemPercent(wk.metrics) >= 85 ? 'bg-rose-500' : 'bg-sky-500'"
              :style="{ width: `${getMemPercent(wk.metrics)}%` }"
            />
          </div>
        </div>
      </button>
    </div>
  </aside>
</template>

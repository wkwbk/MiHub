<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import {
  Activity,
  ArrowUpDown,
  ChevronDown,
  ChevronRight,
  Code2,
  Download,
  Eye,
  EyeOff,
  Info,
  Layers,
  LayoutGrid,
  Loader2,
  Pencil,
  Plus,
  RefreshCw,
  RotateCcw,
  Rows3,
  Search,
  Terminal,
  Trash2,
  X,
} from '@lucide/vue';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select/index.js';
import { formatBytes, formatDuration } from '@/core/utils/format-utils.js';
import { useI18n } from '@/i18n/index.js';
import { openContextMenu, type ContextMenuItem } from '@/composables/useContextMenu.js';
import { readPreference, writePreference } from '@/utils/local-preference.js';
import {
  BLURRED_IP_CLASS,
  formatRate,
  getDiskPercent,
  getMemPercent,
  getPublicHostText,
} from './constants.js';
import type { WorkerInfo } from './types.js';

type HostSortBy = 'attention' | 'name' | 'region' | 'cpu' | 'mem';
type HostViewMode = 'cards' | 'list';

const VIEW_MODE_STORAGE_KEY = 'mihub:agentHostListViewMode';

function readSavedViewMode(): HostViewMode {
  return readPreference<HostViewMode>(
    VIEW_MODE_STORAGE_KEY,
    (v) => (v === 'list' || v === 'cards' ? v : undefined),
    'cards',
  );
}

const props = withDefaults(
  defineProps<{
    workers: WorkerInfo[];
    selectedWorkerId: string;
    hideIp: boolean;
    loading?: boolean;
    commandBusyWorker?: string;
  }>(),
  {
    loading: false,
    commandBusyWorker: '',
  },
);

const emit = defineEmits<{
  select: [workerId: string];
  onboard: [];
  'toggle-hide-ip': [];
  'update:ordered-ids': [ids: string[]];
  logs: [worker: WorkerInfo];
  preview: [worker: WorkerInfo];
  netdiag: [worker: WorkerInfo];
  restart: [worker: WorkerInfo, action: 'restart_xray' | 'restart_singbox'];
  upgrade: [worker: WorkerInfo];
  reconnect: [worker: WorkerInfo];
  'edit-dial': [worker: WorkerInfo];
  delete: [worker: WorkerInfo];
}>();

const { t } = useI18n();
const hostSearchQuery = ref('');
const hostStatusFilter = ref<'all' | 'online' | 'offline'>('all');
const hostRegionFilter = ref<string>('all');
const hostSortBy = ref<HostSortBy>('attention');
const groupByRegion = ref(false);
const viewMode = ref<HostViewMode>(readSavedViewMode());
const collapsedRegions = ref<Record<string, boolean>>({});

function setViewMode(mode: HostViewMode) {
  viewMode.value = mode;
  writePreference(VIEW_MODE_STORAGE_KEY, mode);
}

const onlineWorkers = computed(() => props.workers.filter((w) => w.online));

const clusterLiveSpeed = computed(() => {
  let tx = 0;
  let rx = 0;
  for (const wk of onlineWorkers.value) {
    if (!wk.metrics) continue;
    tx += wk.metrics.txBytesPerSec || 0;
    rx += wk.metrics.rxBytesPerSec || 0;
  }
  return { tx, rx };
});

function normalizeRegion(region?: string): string {
  const val = (region || '').trim();
  return val ? val.toUpperCase() : 'AUTO';
}

function formatOSLabel(wk: WorkerInfo): string {
  const os = (wk.os || '').trim();
  if (!os) return '-';
  return os.charAt(0).toUpperCase() + os.slice(1);
}

function formatCompactUptime(seconds: number): string {
  if (!seconds || seconds <= 0) return '-';
  const days = Math.floor(seconds / 86400);
  if (days >= 1) return t('agents.sidebar.uptimeDays', { count: days });
  const hours = Math.floor(seconds / 3600);
  if (hours >= 1) return t('agents.sidebar.uptimeHours', { count: hours });
  const mins = Math.floor(seconds / 60);
  if (mins >= 1) return t('agents.sidebar.uptimeMinutes', { count: mins });
  return t('agents.sidebar.uptimeLessThanMinute');
}

function cpuBarClass(pct: number): string {
  if (pct >= 85) return 'bg-rose-500';
  if (pct >= 70) return 'bg-amber-500';
  return 'bg-emerald-500';
}

function memBarClass(pct: number): string {
  if (pct >= 85) return 'bg-rose-500';
  if (pct >= 70) return 'bg-amber-500';
  return 'bg-sky-500';
}

function diskBarClass(pct: number): string {
  if (pct >= 85) return 'bg-rose-500';
  if (pct >= 70) return 'bg-amber-500';
  return 'bg-emerald-500';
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

const displaySections = computed(() => {
  if (groupByRegion.value) {
    return groupedWorkers.value;
  }
  return [{ region: '', onlineCount: 0, workers: filteredWorkers.value }];
});

const orderedDisplayedIds = computed(() =>
  displaySections.value.flatMap((section) => section.workers.map((wk) => wk.id)),
);

let lastEmittedIds: string[] | null = null;

watch(
  orderedDisplayedIds,
  (ids) => {
    if (
      lastEmittedIds &&
      ids.length === lastEmittedIds.length &&
      ids.every((id, index) => id === lastEmittedIds![index])
    ) {
      return;
    }
    lastEmittedIds = ids;
    emit('update:ordered-ids', ids);
  },
  { immediate: true },
);

function toggleRegionGroup(region: string) {
  collapsedRegions.value = {
    ...collapsedRegions.value,
    [region]: !collapsedRegions.value[region],
  };
}

function handleHostContextMenu(event: MouseEvent, wk: WorkerInfo): void {
  const busy = props.commandBusyWorker === wk.id;
  const items: ContextMenuItem[] = [
    {
      label: t('actions.viewDetail'),
      icon: Info,
      action: () => emit('select', wk.id),
    },
    {
      label: t('agents.telemetry.viewLogs'),
      icon: Terminal,
      action: () => emit('logs', wk),
    },
    {
      label: t('agents.telemetry.previewConfig'),
      icon: Code2,
      action: () => emit('preview', wk),
    },
    {
      label: t('agents.hub.cmdRunNetdiag'),
      icon: Activity,
      action: () => emit('netdiag', wk),
    },
    { type: 'separator' },
    {
      label: t('agents.telemetry.restartXray'),
      icon: RotateCcw,
      disabled: !wk.online || busy,
      action: () => emit('restart', wk, 'restart_xray'),
    },
  ];

  if (wk.singboxRunning || wk.singboxInstalled) {
    items.push({
      label: t('agents.telemetry.restartSingbox'),
      icon: RotateCcw,
      disabled: !wk.online || busy,
      action: () => emit('restart', wk, 'restart_singbox'),
    });
  }

  items.push({
    label: t('agents.telemetry.upgradeMaintenance'),
    icon: Download,
    disabled: !wk.online || busy,
    action: () => emit('upgrade', wk),
  });

  if (wk.connectionMode === 'dial') {
    items.push(
      { type: 'separator' },
      {
        label: t('agents.telemetry.reconnectNow'),
        icon: RefreshCw,
        disabled: busy,
        action: () => emit('reconnect', wk),
      },
      {
        label: t('agents.telemetry.editConnection'),
        icon: Pencil,
        disabled: busy,
        action: () => emit('edit-dial', wk),
      },
    );
  }

  items.push(
    { type: 'separator' },
    {
      label: t('agents.telemetry.removeHost'),
      icon: Trash2,
      destructive: true,
      disabled: busy,
      action: () => emit('delete', wk),
    },
  );

  openContextMenu(event, items);
}
</script>

<template>
  <section class="w-full space-y-4">
    <div class="rounded-md border border-line bg-surface card-shadow p-3.5 sm:p-4 space-y-2.5 sm:space-y-3">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div class="flex flex-wrap items-center gap-x-3 gap-y-1 min-w-0">
          <h2 class="text-xs sm:text-sm font-semibold text-fg truncate">
            {{ t('agents.sidebar.title', { online: onlineWorkers.length, total: workers.length }) }}
          </h2>
          <div
            v-if="onlineWorkers.length > 0"
            class="hidden sm:inline-flex items-center gap-2 text-[11px] font-mono text-fg-muted tabular-nums"
          >
            <span class="text-fg-subtle">·</span>
            <span>↑ {{ formatRate(clusterLiveSpeed.tx) }}</span>
            <span>↓ {{ formatRate(clusterLiveSpeed.rx) }}</span>
          </div>
        </div>
        <div class="flex items-center gap-1.5 shrink-0">
          <!-- View Mode Toggle (Cards / List) -->
          <div
            class="inline-flex h-8 items-center rounded-md border border-line bg-inset p-0.5"
            role="group"
          >
            <button
              type="button"
              data-testid="host-sidebar-view-cards"
              class="inline-flex h-full w-7 items-center justify-center rounded-sm transition-colors cursor-pointer"
              :class="
                viewMode === 'cards'
                  ? 'bg-active text-fg'
                  : 'text-fg-muted hover:text-fg'
              "
              :title="t('agents.sidebar.viewCards')"
              :aria-label="t('agents.sidebar.viewCards')"
              @click="setViewMode('cards')"
            >
              <LayoutGrid class="h-3.5 w-3.5" />
            </button>
            <button
              type="button"
              data-testid="host-sidebar-view-list"
              class="inline-flex h-full w-7 items-center justify-center rounded-sm transition-colors cursor-pointer"
              :class="
                viewMode === 'list'
                  ? 'bg-active text-fg'
                  : 'text-fg-muted hover:text-fg'
              "
              :title="t('agents.sidebar.viewList')"
              :aria-label="t('agents.sidebar.viewList')"
              @click="setViewMode('list')"
            >
              <Rows3 class="h-3.5 w-3.5" />
            </button>
          </div>

          <button
            type="button"
            class="inline-flex h-8 w-8 items-center justify-center rounded-md border transition-colors cursor-pointer"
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
            class="inline-flex h-8 px-2.5 sm:px-3 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors cursor-pointer"
            @click="emit('onboard')"
          >
            <Plus class="h-3.5 w-3.5" />
            {{ t('agents.sidebar.onboardHost') }}
          </button>
        </div>
      </div>

      <!-- Unified Filter & Sort Toolbar -->
      <div class="flex flex-col lg:flex-row lg:items-center gap-2">
        <!-- Host Search Box -->
        <div class="relative w-full lg:flex-1 lg:min-w-50 lg:max-w-sm">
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
            class="absolute right-1.5 top-1/2 -translate-y-1/2 inline-flex h-5 w-5 items-center justify-center rounded text-fg-muted hover:text-fg hover:bg-hover transition-colors cursor-pointer"
            :aria-label="t('agents.sidebar.clearSearch')"
            @click="hostSearchQuery = ''"
          >
            <X class="h-3 w-3" />
          </button>
        </div>

        <!-- Status Filter Pills -->
        <div class="grid grid-cols-3 lg:inline-grid lg:shrink-0 gap-0.5 h-8 items-center rounded-md border border-line bg-inset p-0.5 text-[11px] sm:text-xs">
          <button
            type="button"
            class="px-2.5 h-full flex items-center justify-center rounded-sm font-medium transition-colors cursor-pointer whitespace-nowrap"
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
            class="px-2.5 h-full flex items-center justify-center rounded-sm font-medium transition-colors cursor-pointer whitespace-nowrap"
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
            class="px-2.5 h-full flex items-center justify-center rounded-sm font-medium transition-colors cursor-pointer whitespace-nowrap"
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

        <!-- Sort Select & Region Group Toggle -->
        <div v-if="workers.length > 1" class="flex items-center gap-2 lg:ml-auto lg:shrink-0">
          <div class="flex-1 min-w-0 lg:flex-none lg:w-40">
            <Select
              :model-value="hostSortBy"
              @update:model-value="(val) => { if (val) hostSortBy = String(val) as HostSortBy; }"
            >
              <SelectTrigger
                data-testid="host-sidebar-sort"
                :aria-label="t('agents.sidebar.sortLabel')"
                size="sm"
                class="w-full cursor-pointer"
              >
                <span class="inline-flex items-center gap-1.5 min-w-0 truncate">
                  <ArrowUpDown class="h-3.5 w-3.5 text-fg-muted shrink-0" />
                  <SelectValue />
                </span>
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="attention">{{ t('agents.sidebar.sortAttention') }}</SelectItem>
                <SelectItem value="name">{{ t('agents.sidebar.sortName') }}</SelectItem>
                <SelectItem value="region">{{ t('agents.sidebar.sortRegion') }}</SelectItem>
                <SelectItem value="cpu">{{ t('agents.sidebar.sortCpu') }}</SelectItem>
                <SelectItem value="mem">{{ t('agents.sidebar.sortMem') }}</SelectItem>
              </SelectContent>
            </Select>
          </div>
          <button
            type="button"
            data-testid="host-sidebar-group-toggle"
            class="inline-flex h-8 px-2.5 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border text-xs font-medium transition-colors shrink-0 cursor-pointer"
            :class="
              groupByRegion
                ? 'border-line-strong bg-active text-fg'
                : 'border-line bg-inset text-fg-muted hover:border-line-strong hover:text-fg'
            "
            :title="t('agents.sidebar.groupByRegion')"
            @click="groupByRegion = !groupByRegion"
          >
            <Layers class="h-3.5 w-3.5 shrink-0" />
            <span>{{ t('agents.sidebar.groupByRegion') }}</span>
          </button>
        </div>
      </div>

      <!-- Quick Region Filter Chips (shown when 2+ regions exist) -->
      <div
        v-if="regionStats.length > 1"
        data-testid="host-sidebar-region-chips"
        class="flex items-center gap-1.5 overflow-x-auto no-scrollbar pt-0.5"
      >
        <button
          type="button"
          class="shrink-0 px-2.5 py-0.5 rounded-md border text-[11px] font-medium transition-colors cursor-pointer"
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
          class="shrink-0 px-2.5 py-0.5 rounded-md border text-[11px] font-mono transition-colors cursor-pointer"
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

    <div
      v-if="loading && workers.length === 0"
      class="rounded-md border border-line bg-surface card-shadow py-10 px-4 flex items-center justify-center gap-2 text-xs text-fg-muted"
    >
      <Loader2 class="h-4 w-4 animate-spin shrink-0" />
      <span>{{ t('agents.sidebar.loading') }}</span>
    </div>
    <div
      v-else-if="workers.length === 0"
      class="rounded-md border border-line bg-surface card-shadow py-10 px-4 text-center text-xs text-fg-muted"
    >
      {{ t('agents.sidebar.emptyPrefix') }}<code class="px-1 py-0.5 rounded bg-hover">mihub-worker</code>{{ t('agents.sidebar.emptySuffix') }}
    </div>
    <div
      v-else-if="filteredWorkers.length === 0"
      class="rounded-md border border-line bg-surface card-shadow py-10 px-4 text-center text-xs text-fg-muted"
    >
      {{ t('agents.sidebar.noMatch') }}
    </div>

    <!-- Host Fleet Container -->
    <div v-else class="@container space-y-4">
      <div v-for="section in displaySections" :key="section.region || 'all'" class="space-y-2.5">
        <button
          v-if="groupByRegion"
          type="button"
          class="w-full flex items-center justify-between gap-2 px-2.5 py-1.5 rounded-md border border-line bg-surface card-shadow text-xs font-medium text-fg-muted hover:border-line-strong hover:text-fg transition-colors cursor-pointer"
          @click="toggleRegionGroup(section.region)"
        >
          <span class="inline-flex items-center gap-1.5 min-w-0">
            <ChevronRight v-if="collapsedRegions[section.region]" class="h-3.5 w-3.5 shrink-0" />
            <ChevronDown v-else class="h-3.5 w-3.5 shrink-0" />
            <span class="font-mono font-semibold text-fg">{{ section.region }}</span>
          </span>
          <span class="font-mono text-[11px] text-fg-subtle shrink-0">
            {{ section.onlineCount }}/{{ section.workers.length }}
          </span>
        </button>

        <!-- Mode A: 2-Column Nezha-Inspired Compact Metric Cards -->
        <div
          v-if="viewMode === 'cards' && (!groupByRegion || !collapsedRegions[section.region])"
          data-testid="host-sidebar-cards-grid"
          class="grid grid-cols-1 @[880px]:grid-cols-2 gap-3 sm:gap-4"
        >
          <button
            v-for="wk in section.workers"
            :key="wk.id"
            type="button"
            data-testid="host-sidebar-item"
            class="group w-full text-left rounded-md border border-line bg-surface card-shadow hover:-translate-y-0.5 hover:z-10 px-3.5 py-3 transition-all duration-200 cursor-pointer flex flex-col @[520px]:flex-row @[520px]:items-stretch gap-3 overflow-hidden"
            @click="emit('select', wk.id)"
            @contextmenu="handleHostContextMenu($event, wk)"
          >
            <!-- Left Identity Block -->
            <div class="@[520px]:w-41 shrink-0 min-w-0 flex flex-col justify-center space-y-1">
              <div class="flex items-center gap-1.5 min-w-0">
                <span
                  class="h-2 w-2 rounded-full shrink-0"
                  :class="wk.online ? 'bg-emerald-500' : 'bg-fg-subtle'"
                />
                <span
                  v-if="!groupByRegion"
                  class="text-[10px] px-1.5 py-px rounded border border-line bg-inset/70 text-fg-muted font-mono shrink-0"
                >
                  {{ wk.region || 'AUTO' }}
                </span>
                <span class="text-xs font-semibold text-fg truncate">{{ wk.name }}</span>
              </div>
              <div class="flex items-center gap-1.5 text-[11px] font-mono text-fg-muted min-w-0">
                <span
                  class="truncate"
                  :class="hideIp && wk.publicHost?.trim() ? BLURRED_IP_CLASS : ''"
                >
                  {{ getPublicHostText(wk.publicHost) }}
                </span>
                <span
                  v-if="wk.connectionMode === 'dial'"
                  class="text-[10px] px-1 py-px rounded border border-line bg-inset/70 text-fg-muted shrink-0"
                >
                  {{ t('agents.sidebar.modeDial') }}
                </span>
              </div>
              <div class="flex items-center gap-2 text-[11px] font-mono text-fg-muted">
                <span>{{ t('agents.sidebar.inboundsCount', { count: wk.inboundsCount }) }}</span>
                <span
                  v-if="wk.appliedVersion !== wk.configVersion"
                  class="text-amber-500 font-semibold"
                >
                  v{{ wk.appliedVersion }}/v{{ wk.configVersion }}
                </span>
                <span
                  v-else-if="wk.metrics?.uptimeSec"
                  class="truncate"
                  :title="formatDuration(wk.metrics.uptimeSec)"
                >
                  {{ formatCompactUptime(wk.metrics.uptimeSec) }}
                </span>
              </div>
            </div>

            <!-- Right Telemetry Grid + Cumulative Traffic Pill -->
            <div class="flex-1 min-w-0 space-y-2 border-t border-line/70 pt-2.5 @[520px]:border-t-0 @[520px]:pt-0 @[520px]:border-l @[520px]:border-line/70 @[520px]:pl-3.5">
              <div
                v-if="wk.metrics"
                class="grid grid-cols-5 gap-2 font-mono tabular-nums"
              >
                <!-- CPU -->
                <div class="min-w-0 space-y-1">
                  <div class="text-[11px] font-sans text-fg-muted truncate">{{ t('agents.sidebar.colCpu') }}</div>
                  <div
                    class="text-xs font-semibold truncate"
                    :class="wk.metrics.cpuPercent >= 85 ? 'text-rose-500' : 'text-fg'"
                  >
                    {{ wk.metrics.cpuPercent.toFixed(1) }}%
                  </div>
                  <div class="h-1.5 w-full rounded-full bg-line overflow-hidden">
                    <div
                      class="h-full rounded-full transition-all"
                      :class="cpuBarClass(wk.metrics.cpuPercent)"
                      :style="{ width: `${Math.min(100, wk.metrics.cpuPercent)}%` }"
                    />
                  </div>
                </div>

                <!-- Memory -->
                <div class="min-w-0 space-y-1">
                  <div class="text-[11px] font-sans text-fg-muted truncate">{{ t('agents.sidebar.colMem') }}</div>
                  <div
                    class="text-xs font-semibold truncate"
                    :class="getMemPercent(wk.metrics) >= 85 ? 'text-rose-500' : 'text-fg'"
                  >
                    {{ getMemPercent(wk.metrics) }}%
                  </div>
                  <div class="h-1.5 w-full rounded-full bg-line overflow-hidden">
                    <div
                      class="h-full rounded-full transition-all"
                      :class="memBarClass(getMemPercent(wk.metrics))"
                      :style="{ width: `${getMemPercent(wk.metrics)}%` }"
                    />
                  </div>
                </div>

                <!-- Disk -->
                <div class="min-w-0 space-y-1">
                  <div class="text-[11px] font-sans text-fg-muted truncate">{{ t('agents.sidebar.colDisk') }}</div>
                  <div class="text-xs font-semibold text-fg truncate">
                    {{ wk.metrics.diskTotalBytes ? `${getDiskPercent(wk.metrics)}%` : '-' }}
                  </div>
                  <div class="h-1.5 w-full rounded-full bg-line overflow-hidden">
                    <div
                      v-if="wk.metrics.diskTotalBytes"
                      class="h-full rounded-full transition-all"
                      :class="diskBarClass(getDiskPercent(wk.metrics))"
                      :style="{ width: `${getDiskPercent(wk.metrics)}%` }"
                    />
                  </div>
                </div>

                <!-- Upload Speed -->
                <div class="min-w-0 space-y-1">
                  <div class="text-[11px] font-sans text-fg-muted truncate">{{ t('agents.sidebar.colUpSpeed') }}</div>
                  <div class="text-xs font-medium text-fg truncate">
                    {{ formatRate(wk.metrics.txBytesPerSec) }}
                  </div>
                </div>

                <!-- Download Speed -->
                <div class="min-w-0 space-y-1">
                  <div class="text-[11px] font-sans text-fg-muted truncate">{{ t('agents.sidebar.colDownSpeed') }}</div>
                  <div class="text-xs font-medium text-fg truncate">
                    {{ formatRate(wk.metrics.rxBytesPerSec) }}
                  </div>
                </div>
              </div>

              <div
                v-else
                class="text-[11px] font-mono text-fg-muted py-1"
              >
                {{ wk.online ? '-' : t('agents.sidebar.offlineStatus') }}
              </div>

              <!-- Bottom Cumulative Traffic Strip -->
              <div
                v-if="wk.metrics"
                class="grid grid-cols-2 gap-2 rounded border border-line/60 bg-inset/60 px-2.5 py-1 text-[11px] font-mono tabular-nums"
              >
                <div class="flex items-center justify-between gap-1.5 min-w-0">
                  <span class="font-sans text-[11px] text-fg-muted shrink-0">{{ t('agents.sidebar.colUpSpeed') }}</span>
                  <span class="font-medium text-fg truncate">
                    {{ wk.metrics.txTotalBytes ? formatBytes(wk.metrics.txTotalBytes, 2) : '-' }}
                  </span>
                </div>
                <div class="flex items-center justify-between gap-1.5 min-w-0 border-l border-line/60 pl-2">
                  <span class="font-sans text-[11px] text-fg-muted shrink-0">{{ t('agents.sidebar.colDownSpeed') }}</span>
                  <span class="font-medium text-fg truncate">
                    {{ wk.metrics.rxTotalBytes ? formatBytes(wk.metrics.rxTotalBytes, 2) : '-' }}
                  </span>
                </div>
              </div>
            </div>
          </button>
        </div>

        <!-- Mode B: 1-Column Nezha-Inspired Wide Row List (Container-Responsive) -->
        <div
          v-else-if="viewMode === 'list' && (!groupByRegion || !collapsedRegions[section.region])"
          data-testid="host-sidebar-list-rows"
          class="space-y-2.5"
        >
          <button
            v-for="wk in section.workers"
            :key="wk.id"
            type="button"
            data-testid="host-sidebar-item"
            class="group w-full text-left rounded-md border border-line bg-surface card-shadow hover:-translate-y-0.5 hover:z-10 px-3.5 py-2.5 transition-all duration-200 cursor-pointer grid grid-cols-1 @[700px]:grid-cols-[minmax(140px,1.35fr)_minmax(72px,0.75fr)_repeat(3,minmax(58px,0.72fr))_repeat(2,minmax(68px,0.8fr))_16px] @[960px]:grid-cols-[minmax(160px,1.4fr)_minmax(56px,0.55fr)_minmax(74px,0.75fr)_repeat(3,minmax(62px,0.72fr))_repeat(4,minmax(70px,0.82fr))_16px] items-center gap-x-2.5 @[960px]:gap-x-3 gap-y-2 overflow-hidden"
            @click="emit('select', wk.id)"
            @contextmenu="handleHostContextMenu($event, wk)"
          >
            <!-- Identity -->
            <div class="min-w-0 space-y-0.5">
              <div class="flex items-center gap-1.5 min-w-0">
                <span
                  class="h-2 w-2 rounded-full shrink-0"
                  :class="wk.online ? 'bg-emerald-500' : 'bg-fg-subtle'"
                />
                <span
                  v-if="!groupByRegion"
                  class="text-[10px] px-1.5 py-px rounded border border-line bg-inset/70 text-fg-muted font-mono shrink-0"
                >
                  {{ wk.region || 'AUTO' }}
                </span>
                <span class="text-xs font-semibold text-fg truncate">{{ wk.name }}</span>
                <span
                  v-if="wk.connectionMode === 'dial'"
                  class="text-[10px] px-1 py-px rounded border border-line bg-inset/70 text-fg-muted shrink-0"
                >
                  {{ t('agents.sidebar.modeDial') }}
                </span>
              </div>
              <div class="flex items-center gap-1.5 text-[11px] font-mono text-fg-muted min-w-0">
                <span
                  class="truncate"
                  :class="hideIp && wk.publicHost?.trim() ? BLURRED_IP_CLASS : ''"
                >
                  {{ getPublicHostText(wk.publicHost) }}
                </span>
                <span class="text-fg-subtle">·</span>
                <span class="shrink-0">{{ t('agents.sidebar.inboundsCount', { count: wk.inboundsCount }) }}</span>
              </div>
            </div>

            <!-- System (shown at >= 960px container width) -->
            <div class="hidden @[960px]:block min-w-0">
              <div class="text-[11px] text-fg-muted truncate">{{ t('agents.sidebar.colSystem') }}</div>
              <div class="text-xs font-mono text-fg truncate">{{ formatOSLabel(wk) }}</div>
            </div>

            <!-- Uptime (shown at >= 700px container width) -->
            <div class="hidden @[700px]:block min-w-0">
              <div class="text-[11px] text-fg-muted truncate">{{ t('agents.sidebar.colUptime') }}</div>
              <div
                class="text-xs font-mono text-fg tabular-nums truncate"
                :title="wk.metrics?.uptimeSec ? formatDuration(wk.metrics.uptimeSec) : ''"
              >
                {{ wk.metrics?.uptimeSec ? formatCompactUptime(wk.metrics.uptimeSec) : '-' }}
              </div>
            </div>

            <!-- Metrics Columns -->
            <template v-if="wk.metrics">
              <!-- CPU -->
              <div class="hidden @[700px]:block min-w-0 space-y-1 font-mono tabular-nums">
                <div class="text-[11px] font-sans text-fg-muted truncate">{{ t('agents.sidebar.colCpu') }}</div>
                <div
                  class="text-xs font-semibold truncate"
                  :class="wk.metrics.cpuPercent >= 85 ? 'text-rose-500' : 'text-fg'"
                >
                  {{ wk.metrics.cpuPercent.toFixed(1) }}%
                </div>
                <div class="h-1.5 w-full rounded-full bg-line overflow-hidden">
                  <div
                    class="h-full rounded-full transition-all"
                    :class="cpuBarClass(wk.metrics.cpuPercent)"
                    :style="{ width: `${Math.min(100, wk.metrics.cpuPercent)}%` }"
                  />
                </div>
              </div>

              <!-- Mem -->
              <div class="hidden @[700px]:block min-w-0 space-y-1 font-mono tabular-nums">
                <div class="text-[11px] font-sans text-fg-muted truncate">{{ t('agents.sidebar.colMem') }}</div>
                <div
                  class="text-xs font-semibold truncate"
                  :class="getMemPercent(wk.metrics) >= 85 ? 'text-rose-500' : 'text-fg'"
                >
                  {{ getMemPercent(wk.metrics) }}%
                </div>
                <div class="h-1.5 w-full rounded-full bg-line overflow-hidden">
                  <div
                    class="h-full rounded-full transition-all"
                    :class="memBarClass(getMemPercent(wk.metrics))"
                    :style="{ width: `${getMemPercent(wk.metrics)}%` }"
                  />
                </div>
              </div>

              <!-- Disk -->
              <div class="hidden @[700px]:block min-w-0 space-y-1 font-mono tabular-nums">
                <div class="text-[11px] font-sans text-fg-muted truncate">{{ t('agents.sidebar.colDisk') }}</div>
                <div class="text-xs font-semibold text-fg truncate">
                  {{ wk.metrics.diskTotalBytes ? `${getDiskPercent(wk.metrics)}%` : '-' }}
                </div>
                <div class="h-1.5 w-full rounded-full bg-line overflow-hidden">
                  <div
                    v-if="wk.metrics.diskTotalBytes"
                    class="h-full rounded-full transition-all"
                    :class="diskBarClass(getDiskPercent(wk.metrics))"
                    :style="{ width: `${getDiskPercent(wk.metrics)}%` }"
                  />
                </div>
              </div>

              <!-- Up Speed -->
              <div class="hidden @[700px]:block min-w-0 font-mono tabular-nums">
                <div class="text-[11px] font-sans text-fg-muted truncate">{{ t('agents.sidebar.colUpSpeed') }}</div>
                <div class="text-xs font-medium text-fg truncate">{{ formatRate(wk.metrics.txBytesPerSec) }}</div>
              </div>

              <!-- Down Speed -->
              <div class="hidden @[700px]:block min-w-0 font-mono tabular-nums">
                <div class="text-[11px] font-sans text-fg-muted truncate">{{ t('agents.sidebar.colDownSpeed') }}</div>
                <div class="text-xs font-medium text-fg truncate">{{ formatRate(wk.metrics.rxBytesPerSec) }}</div>
              </div>

              <!-- Total Up (shown at >= 960px container width) -->
              <div class="hidden @[960px]:block min-w-0 font-mono tabular-nums">
                <div class="text-[11px] font-sans text-fg-muted truncate">{{ t('agents.sidebar.colTotalUp') }}</div>
                <div class="text-xs font-medium text-fg truncate">
                  {{ wk.metrics.txTotalBytes ? formatBytes(wk.metrics.txTotalBytes, 2) : '-' }}
                </div>
              </div>

              <!-- Total Down (shown at >= 960px container width) -->
              <div class="hidden @[960px]:block min-w-0 font-mono tabular-nums">
                <div class="text-[11px] font-sans text-fg-muted truncate">{{ t('agents.sidebar.colTotalDown') }}</div>
                <div class="text-xs font-medium text-fg truncate">
                  {{ wk.metrics.rxTotalBytes ? formatBytes(wk.metrics.rxTotalBytes, 2) : '-' }}
                </div>
              </div>

              <!-- Compact Narrow-Container Metrics Strip (< 700px container width) -->
              <div class="grid grid-cols-5 gap-2 @[700px]:hidden font-mono tabular-nums text-[11px] pt-1.5 border-t border-line/50">
                <div class="min-w-0 space-y-1">
                  <span class="block text-[11px] font-sans text-fg-muted truncate">{{ t('agents.sidebar.colCpu') }}</span>
                  <span class="font-semibold text-fg block truncate">{{ wk.metrics.cpuPercent.toFixed(0) }}%</span>
                  <div class="h-1.5 w-full rounded-full bg-line overflow-hidden">
                    <div
                      class="h-full rounded-full"
                      :class="cpuBarClass(wk.metrics.cpuPercent)"
                      :style="{ width: `${Math.min(100, wk.metrics.cpuPercent)}%` }"
                    />
                  </div>
                </div>
                <div class="min-w-0 space-y-1">
                  <span class="block text-[11px] font-sans text-fg-muted truncate">{{ t('agents.sidebar.colMem') }}</span>
                  <span class="font-semibold text-fg block truncate">{{ getMemPercent(wk.metrics) }}%</span>
                  <div class="h-1.5 w-full rounded-full bg-line overflow-hidden">
                    <div
                      class="h-full rounded-full"
                      :class="memBarClass(getMemPercent(wk.metrics))"
                      :style="{ width: `${getMemPercent(wk.metrics)}%` }"
                    />
                  </div>
                </div>
                <div class="min-w-0 space-y-1">
                  <span class="block text-[11px] font-sans text-fg-muted truncate">{{ t('agents.sidebar.colDisk') }}</span>
                  <span class="font-semibold text-fg block truncate">{{ wk.metrics.diskTotalBytes ? `${getDiskPercent(wk.metrics)}%` : '-' }}</span>
                  <div class="h-1.5 w-full rounded-full bg-line overflow-hidden">
                    <div
                      v-if="wk.metrics.diskTotalBytes"
                      class="h-full rounded-full"
                      :class="diskBarClass(getDiskPercent(wk.metrics))"
                      :style="{ width: `${getDiskPercent(wk.metrics)}%` }"
                    />
                  </div>
                </div>
                <div class="min-w-0 space-y-1">
                  <span class="block text-[11px] font-sans text-fg-muted truncate">{{ t('agents.sidebar.colUpSpeed') }}</span>
                  <span class="text-fg truncate block">{{ formatRate(wk.metrics.txBytesPerSec) }}</span>
                </div>
                <div class="min-w-0 space-y-1">
                  <span class="block text-[11px] font-sans text-fg-muted truncate">{{ t('agents.sidebar.colDownSpeed') }}</span>
                  <span class="text-fg truncate block">{{ formatRate(wk.metrics.rxBytesPerSec) }}</span>
                </div>
              </div>
            </template>

            <div
              v-else
              class="@[700px]:col-span-5 @[960px]:col-span-7 text-[11px] font-mono text-fg-muted"
            >
              {{ wk.online ? '-' : t('agents.sidebar.offlineStatus') }}
            </div>

            <ChevronRight class="hidden @[700px]:block h-3.5 w-3.5 text-fg-subtle transition-transform group-hover:translate-x-0.5 group-hover:text-fg justify-self-end" />
          </button>
        </div>
      </div>
    </div>
  </section>
</template>

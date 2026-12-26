<script lang="ts" setup>
import { computed, ref, watch } from 'vue';
import {
  Activity,
  ArrowUpDown,
  ChevronRight,
  Code2,
  Download,
  Eye,
  EyeOff,
  Globe,
  Info,
  LayoutGrid,
  Pencil,
  Plus,
  RefreshCw,
  RotateCcw,
  Rows3,
  Server,
  Tag,
  Terminal,
  Trash2,
  Wifi,
  WifiOff,
} from '@lucide/vue';
import { Badge } from '@/components/ui/badge/index.js';
import { Button } from '@/components/ui/button/index.js';
import EmptyState from '@/components/ui/EmptyState.vue';
import { SearchInput } from '@/components/ui/search-input/index.js';
import { SegmentedControl, type SegmentedControlOption } from '@/components/ui/segmented-control/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import TagFilterBar from '@/components/shared/TagFilterBar.vue';
import TabSkeleton from '@/components/ui/TabSkeleton.vue';
import { formatDuration } from '@/core/utils/format-utils.js';
import { useI18n } from '@/i18n/index.js';
import { type ContextMenuItem, openContextMenu } from '@/composables/useContextMenu.js';
import { readPreference, writePreference } from '@/utils/local-preference.js';
import { getItemTags, matchesTagFilter, normalizeTagName, UNTAGGED_KEY } from '@/utils/tags.js';
import {
  BLURRED_IP_CLASS,
  formatFixedBytes,
  formatRate,
  getDiskPercent,
  getMemPercent,
  getPublicHostText,
} from './constants.js';
import CountryFlag from '@/components/shared/CountryFlag.vue';
import PanelHeaderCard from '@/components/shared/PanelHeaderCard.vue';
import TrafficPair from '@/components/shared/TrafficPair.vue';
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
    tags?: string[];
    hideIp: boolean;
    loading?: boolean;
    commandBusyWorker?: string;
    batchUpgradeBusy?: boolean;
  }>(),
  {
    tags: () => [],
    loading: false,
    commandBusyWorker: '',
    batchUpgradeBusy: false,
  },
);

const emit = defineEmits<{
  select: [workerId: string];
  onboard: [];
  'manage-tags': [];
  'toggle-hide-ip': [];
  'update:ordered-ids': [ids: string[]];
  logs: [worker: WorkerInfo];
  preview: [worker: WorkerInfo];
  netdiag: [worker: WorkerInfo];
  restart: [worker: WorkerInfo, action: 'restart_xray' | 'restart_singbox'];
  upgrade: [worker: WorkerInfo];
  'upgrade-all': [];
  reconnect: [worker: WorkerInfo];
  'edit-dial': [worker: WorkerInfo];
  'quick-bind-dns': [worker: WorkerInfo];
  delete: [worker: WorkerInfo];
}>();

const { t } = useI18n();
const hostSearchQuery = ref('');
const hostStatusFilter = ref<'all' | 'online' | 'offline'>('all');
const activeTagFilters = ref<string[]>([]);
const hostSortBy = ref<HostSortBy>('name');
const viewMode = ref<HostViewMode>(readSavedViewMode());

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
  const distro = (wk.osDistro || '').trim();
  if (distro) return distro;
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

const availableTags = computed(() => {
  const seen = new Set<string>();
  const ordered: string[] = [];
  for (const raw of props.tags || []) {
    const tag = normalizeTagName(raw);
    if (!tag) continue;
    const key = tag.toLowerCase();
    if (seen.has(key)) continue;
    seen.add(key);
    ordered.push(tag);
  }
  const extra: string[] = [];
  for (const wk of props.workers) {
    for (const tag of getItemTags(wk)) {
      const key = tag.toLowerCase();
      if (seen.has(key)) continue;
      seen.add(key);
      extra.push(tag);
    }
  }
  if (extra.length > 0) {
    extra.sort((a, b) => a.localeCompare(b));
    ordered.push(...extra);
  }
  return ordered;
});

const hasUntaggedWorkers = computed(() => props.workers.some((wk) => getItemTags(wk).length === 0));

watch([availableTags, hasUntaggedWorkers], ([tags, hasUntagged]) => {
  if (activeTagFilters.value.length === 0) return;
  if (activeTagFilters.value.includes(UNTAGGED_KEY)) {
    if (!hasUntagged) {
      activeTagFilters.value = [];
    }
    return;
  }
  const allowedByLower = new Map(tags.map((tag) => [tag.toLowerCase(), tag]));
  const next = activeTagFilters.value
    .map((tag) => allowedByLower.get(tag.toLowerCase()))
    .filter((tag): tag is string => Boolean(tag));
  if (next.length !== activeTagFilters.value.length || next.some((tag, idx) => tag !== activeTagFilters.value[idx])) {
    activeTagFilters.value = next;
  }
});

function getAttentionScore(wk: WorkerInfo): number {
  const cpu = wk.metrics?.cpuPercent ?? 0;
  const mem = wk.metrics ? getMemPercent(wk.metrics) : 0;
  const peak = Math.max(cpu, mem);
  if (!wk.online) return 1000 + peak;
  const syncState = wk.configSync?.state;
  const syncingBonus = syncState === 'failed' || syncState === 'retrying' || syncState === 'syncing' ? 200 : 0;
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

const tagScopedWorkers = computed(() => {
  if (activeTagFilters.value.length === 0) {
    return props.workers;
  }
  return props.workers.filter((wk) => matchesTagFilter(wk, activeTagFilters.value));
});

const tagScopedOnlineWorkers = computed(() => tagScopedWorkers.value.filter((w) => w.online));

const hostStatusFilterOptions = computed(() => [
  { value: 'all', label: t('agents.sidebar.filterAll'), count: tagScopedWorkers.value.length },
  { value: 'online', label: t('agents.sidebar.filterOnline'), count: tagScopedOnlineWorkers.value.length },
  {
    value: 'offline',
    label: t('agents.sidebar.filterOffline'),
    count: tagScopedWorkers.value.length - tagScopedOnlineWorkers.value.length,
  },
]);

const filteredWorkers = computed(() => {
  const q = hostSearchQuery.value.trim().toLowerCase();
  return tagScopedWorkers.value
    .filter((wk) => {
      if (hostStatusFilter.value === 'online' && !wk.online) return false;
      if (hostStatusFilter.value === 'offline' && wk.online) return false;
      if (!q) return true;
      const hostPart = props.hideIp ? '' : wk.publicHost;
      const hay = `${wk.name} ${getItemTags(wk).join(' ')} ${wk.region || ''} ${hostPart} ${wk.id}`.toLowerCase();
      return hay.includes(q);
    })
    .sort(compareWorkers);
});

const orderedDisplayedIds = computed(() => filteredWorkers.value.map((wk) => wk.id));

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
    {
      label: t('agents.telemetry.quickBindDns'),
      icon: Globe,
      action: () => emit('quick-bind-dns', wk),
    },
    { type: 'separator' },
    {
      label: t('agents.telemetry.restartXray'),
      icon: RotateCcw,
      disabled: !wk.online || busy,
      action: () => emit('restart', wk, 'restart_xray'),
    },
  ];

  if (wk.cores?.['sing-box']?.running || wk.cores?.['sing-box']?.installed) {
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
  } else {
    items.push(
      { type: 'separator' },
      {
        label: t('agents.telemetry.editHost'),
        icon: Pencil,
        disabled: busy,
        action: () => emit('edit-dial', wk),
      },
    );
  }

  items.push(
    { type: 'separator' },
    {
      label: t('agents.sidebar.manageTags'),
      icon: Tag,
      action: () => emit('manage-tags'),
    },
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
    <TabSkeleton
      v-if="loading"
      :columns="2"
      :filter-rows="1"
      :label="t('agents.sidebar.loading')"
      data-testid="host-sidebar-loading"
      variant="cards"
    />

    <template v-else>
      <PanelHeaderCard :subtitle="t('agents.sidebar.subtitle')" :title="t('agents.sidebar.title')">
        <template #meta>
          <Badge class="px-2" data-testid="host-sidebar-count-badge" size="sm" variant="default">
            {{ t('agents.sidebar.onlineCount', { online: onlineWorkers.length, total: workers.length }) }}
          </Badge>
          <span v-if="onlineWorkers.length > 0" aria-hidden="true" class="hidden sm:block h-3.5 w-px bg-line" />
          <TrafficPair
            v-if="onlineWorkers.length > 0"
            :down="formatRate(clusterLiveSpeed.rx)"
            :up="formatRate(clusterLiveSpeed.tx)"
            class="hidden sm:inline-flex text-xs text-fg-muted"
          />
        </template>

        <template #actions>
          <!-- View Mode Toggle (Cards / List) -->
          <SegmentedControl
            :model-value="viewMode"
            :options="
              [
                {
                  value: 'cards',
                  label: t('agents.sidebar.viewCards'),
                  ariaLabel: t('agents.sidebar.viewCards'),
                  title: t('agents.sidebar.viewCards'),
                  testId: 'host-sidebar-view-cards',
                },
                {
                  value: 'list',
                  label: t('agents.sidebar.viewList'),
                  ariaLabel: t('agents.sidebar.viewList'),
                  title: t('agents.sidebar.viewList'),
                  testId: 'host-sidebar-view-list',
                },
              ] as SegmentedControlOption[]
            "
            item-class="w-7 px-0"
            size="sm"
            @update:model-value="(val) => setViewMode(val as 'cards' | 'list')"
          >
            <template #option="{ option }">
              <LayoutGrid v-if="option.value === 'cards'" class="h-3.5 w-3.5" />
              <Rows3 v-else class="h-3.5 w-3.5" />
            </template>
          </SegmentedControl>

          <button
            :aria-label="hideIp ? t('agents.sidebar.showIp') : t('agents.sidebar.hideIp')"
            :class="
              hideIp
                ? 'border-line-strong bg-active text-fg'
                : 'border-line bg-transparent text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg'
            "
            :title="hideIp ? t('agents.sidebar.showIp') : t('agents.sidebar.hideIp')"
            class="inline-flex h-8 w-8 items-center justify-center rounded-md border transition-colors cursor-pointer shrink-0"
            type="button"
            @click="emit('toggle-hide-ip')"
          >
            <EyeOff v-if="hideIp" class="h-3.5 w-3.5" />
            <Eye v-else class="h-3.5 w-3.5" />
          </button>
          <Button
            v-if="workers.length > 0"
            :disabled="onlineWorkers.length === 0 || Boolean(commandBusyWorker) || batchUpgradeBusy"
            :title="
              onlineWorkers.length === 0
                ? t('agents.sidebar.upgradeAllNoOnline')
                : t('agents.sidebar.upgradeAllTip', { count: onlineWorkers.length })
            "
            class="shrink-0"
            data-testid="host-sidebar-batch-upgrade"
            size="sm"
            type="button"
            variant="secondary"
            @click="emit('upgrade-all')"
          >
            <Download class="h-3.5 w-3.5 shrink-0" stroke-width="1.5" />
            {{ t('agents.sidebar.upgradeAll') }}
          </Button>
          <Button
            class="shrink-0"
            data-testid="host-sidebar-onboard-btn"
            size="sm"
            type="button"
            variant="default"
            @click="emit('onboard')"
          >
            <Plus class="h-3.5 w-3.5 shrink-0" stroke-width="2" />
            {{ t('agents.sidebar.onboardHost') }}
          </Button>
        </template>

        <template #tray>
          <!-- Unified Filter & Sort Toolbar (Outer Tray) -->
          <div class="bezel-card-filter-tray">
            <div class="flex flex-col lg:flex-row lg:items-center gap-2">
              <!-- Host Search Box -->
              <SearchInput
                v-model="hostSearchQuery"
                :clear-label="t('agents.sidebar.clearSearch')"
                :placeholder="t('agents.sidebar.searchPlaceholder')"
                class="w-full lg:flex-1 lg:min-w-50 lg:max-w-sm"
              />

              <!-- Status Filter Pills -->
              <SegmentedControl
                :model-value="hostStatusFilter"
                :options="hostStatusFilterOptions"
                class="lg:inline-grid lg:shrink-0"
                full-width
                size="sm"
                @update:model-value="(val) => (hostStatusFilter = val as 'all' | 'online' | 'offline')"
              />

              <!-- Sort Select & Group Management Trigger -->
              <div class="flex items-center gap-2 lg:ml-auto lg:shrink-0">
                <div v-if="workers.length > 1" class="flex-1 min-w-0 lg:flex-none lg:w-40">
                  <Select
                    :model-value="hostSortBy"
                    @update:model-value="
                      (val) => {
                        if (val) hostSortBy = String(val) as HostSortBy;
                      }
                    "
                  >
                    <SelectTrigger
                      :aria-label="t('agents.sidebar.sortLabel')"
                      class="w-full cursor-pointer"
                      data-testid="host-sidebar-sort"
                      size="sm"
                    >
                      <span class="inline-flex items-center gap-1.5 min-w-0">
                        <ArrowUpDown class="h-3.5 w-3.5 text-fg-muted shrink-0" />
                        <SelectValue class="truncate" />
                      </span>
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="name">{{ t('agents.sidebar.sortName') }}</SelectItem>
                      <SelectItem value="attention">{{ t('agents.sidebar.sortAttention') }}</SelectItem>
                      <SelectItem value="region">{{ t('agents.sidebar.sortRegion') }}</SelectItem>
                      <SelectItem value="cpu">{{ t('agents.sidebar.sortCpu') }}</SelectItem>
                      <SelectItem value="mem">{{ t('agents.sidebar.sortMem') }}</SelectItem>
                    </SelectContent>
                  </Select>
                </div>
                <button
                  :title="t('agents.sidebar.manageTags')"
                  class="inline-flex h-8 px-2.5 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-card-inner text-xs font-medium text-fg-muted hover:border-line-strong hover:text-fg transition-colors shrink-0 cursor-pointer"
                  data-testid="host-sidebar-manage-tags"
                  type="button"
                  @click="emit('manage-tags')"
                >
                  <Tag class="h-3.5 w-3.5 shrink-0" />
                  <span>{{ t('agents.sidebar.manageTags') }}</span>
                </button>
              </div>
            </div>

            <!-- Tag Filter Bar -->
            <div v-if="availableTags.length > 0 || activeTagFilters.length > 0">
              <TagFilterBar
                :active-filters="activeTagFilters"
                :show-untagged="hasUntaggedWorkers || activeTagFilters.includes(UNTAGGED_KEY)"
                :tags="availableTags"
                test-id-prefix="host-sidebar-tag"
                @update:active-filters="activeTagFilters = $event"
              />
            </div>
          </div>
        </template>
      </PanelHeaderCard>

      <div v-if="workers.length === 0" class="bezel-card">
        <div class="bezel-card-inner py-2">
          <EmptyState hide-actions hide-title>
            <template #icon>
              <Server class="h-5 w-5" stroke-width="1.5" />
            </template>
            <template #description>
              <p class="text-xs leading-relaxed text-fg-muted">
                {{ t('agents.sidebar.emptyPrefix') }}<code class="px-1 py-0.5 rounded-sm bg-hover">mihub-worker</code
                >{{ t('agents.sidebar.emptySuffix') }}
              </p>
            </template>
          </EmptyState>
        </div>
      </div>
      <div v-else-if="filteredWorkers.length === 0" class="bezel-card">
        <div class="bezel-card-inner py-2">
          <EmptyState
            :filtered-count="0"
            :title="t('agents.sidebar.noMatch')"
            :total-count="workers.length"
            icon="search"
            @reset="
              hostSearchQuery = '';
              hostStatusFilter = 'all';
              activeTagFilters = [];
            "
          />
        </div>
      </div>

      <!-- Host Fleet Container -->
      <div v-else class="@container space-y-4">
        <!-- Mode A: 2-Column Nezha-Inspired Compact Metric Cards -->
        <div
          v-if="viewMode === 'cards'"
          class="grid grid-cols-1 @[880px]:grid-cols-2 gap-4"
          data-testid="host-sidebar-cards-grid"
        >
          <div v-for="wk in filteredWorkers" :key="wk.id" class="group relative h-full hover:z-10">
            <button
              :class="wk.online ? '' : 'border-dashed opacity-85'"
              :data-online="wk.online ? 'true' : 'false'"
              class="bezel-card bezel-card-interactive w-full h-full text-left cursor-pointer flex flex-col overflow-hidden"
              data-testid="host-sidebar-item"
              type="button"
              @click="emit('select', wk.id)"
              @contextmenu="handleHostContextMenu($event, wk)"
            >
              <div
                class="bezel-card-inner flex-1 w-full px-3 py-2.5 flex flex-col @[520px]:flex-row @[520px]:items-stretch gap-3"
              >
                <!-- Left Identity Block -->
                <div class="@[520px]:w-41 shrink-0 min-w-0 flex flex-col justify-center space-y-1">
                  <div class="flex items-center gap-1.5 min-w-0">
                    <Wifi
                      v-if="wk.online"
                      :title="t('agents.telemetry.online')"
                      aria-hidden="true"
                      class="h-3.5 w-3.5 text-emerald-500 shrink-0"
                      data-testid="host-status-online-icon"
                    />
                    <WifiOff
                      v-else
                      :title="t('agents.telemetry.offline')"
                      aria-hidden="true"
                      class="h-3.5 w-3.5 text-fg-muted shrink-0"
                      data-testid="host-status-offline-icon"
                    />
                    <CountryFlag :code="wk.region" />
                    <span :class="wk.online ? 'text-fg' : 'text-fg-muted'" class="text-xs font-semibold truncate">{{
                      wk.name
                    }}</span>
                  </div>
                  <div class="flex items-center gap-1.5 text-[11px] font-mono text-fg-muted min-w-0">
                    <span :class="hideIp && wk.publicHost?.trim() ? BLURRED_IP_CLASS : ''" class="truncate">
                      {{ getPublicHostText(wk.publicHost) }}
                    </span>
                    <Badge v-if="wk.connectionMode === 'dial'" class="bg-inset/70 px-1" size="2xs" variant="default">
                      {{ t('agents.sidebar.modeDial') }}
                    </Badge>
                  </div>
                  <div class="flex items-center gap-2 text-[11px] font-mono text-fg-muted">
                    <span>{{ t('agents.sidebar.inboundsCount', { count: wk.inboundsCount }) }}</span>
                    <span
                      v-if="
                        wk.configSync?.state === 'failed' ||
                        wk.configSync?.state === 'retrying' ||
                        wk.configSync?.state === 'syncing'
                      "
                      :class="
                        wk.configSync?.state === 'failed'
                          ? 'text-status-danger font-semibold'
                          : 'text-amber-500 font-semibold'
                      "
                      :title="wk.configSync?.error || ''"
                      data-testid="sidebar-worker-sync"
                    >
                      {{
                        wk.configSync?.state === 'failed'
                          ? t('agents.sidebar.syncStatusFailed')
                          : wk.configSync?.state === 'retrying'
                            ? t('agents.sidebar.syncStatusRetrying')
                            : t('agents.sidebar.syncStatusSyncing')
                      }}
                    </span>
                    <span
                      v-else-if="wk.metrics?.uptimeSec"
                      :title="formatDuration(wk.metrics.uptimeSec)"
                      class="truncate"
                    >
                      {{ formatCompactUptime(wk.metrics.uptimeSec) }}
                    </span>
                  </div>
                </div>

                <!-- Right Telemetry Grid -->
                <div
                  :class="wk.online ? '' : 'grayscale opacity-60 group-hover:opacity-85 transition-opacity'"
                  class="flex-1 min-w-0 flex flex-col justify-center border-t border-line-subtle pt-2.5 @[520px]:border-t-0 @[520px]:pt-0 @[520px]:border-l @[520px]:border-line-subtle @[520px]:pl-3.5"
                >
                  <div v-if="wk.metrics" class="grid grid-cols-5 gap-2 font-mono tabular-nums">
                    <!-- CPU -->
                    <div class="min-w-0 space-y-1">
                      <div class="text-[11px] font-sans text-fg-muted truncate">{{ t('agents.sidebar.colCpu') }}</div>
                      <div
                        :class="wk.metrics.cpuPercent >= 85 ? 'text-rose-500' : 'text-fg'"
                        class="text-xs font-semibold truncate"
                      >
                        {{ wk.metrics.cpuPercent.toFixed(2) }}%
                      </div>
                      <div class="h-1.5 w-full rounded-full bg-line overflow-hidden">
                        <div
                          :class="cpuBarClass(wk.metrics.cpuPercent)"
                          :style="{ width: `${Math.min(100, wk.metrics.cpuPercent)}%` }"
                          class="h-full rounded-full transition-all"
                        />
                      </div>
                    </div>

                    <!-- Memory -->
                    <div class="min-w-0 space-y-1">
                      <div class="text-[11px] font-sans text-fg-muted truncate">{{ t('agents.sidebar.colMem') }}</div>
                      <div
                        :class="getMemPercent(wk.metrics) >= 85 ? 'text-rose-500' : 'text-fg'"
                        class="text-xs font-semibold truncate"
                      >
                        {{ getMemPercent(wk.metrics).toFixed(2) }}%
                      </div>
                      <div class="h-1.5 w-full rounded-full bg-line overflow-hidden">
                        <div
                          :class="memBarClass(getMemPercent(wk.metrics))"
                          :style="{ width: `${getMemPercent(wk.metrics)}%` }"
                          class="h-full rounded-full transition-all"
                        />
                      </div>
                    </div>

                    <!-- Disk -->
                    <div class="min-w-0 space-y-1">
                      <div class="text-[11px] font-sans text-fg-muted truncate">{{ t('agents.sidebar.colDisk') }}</div>
                      <div class="text-xs font-semibold text-fg truncate">
                        {{ wk.metrics.diskTotalBytes ? `${getDiskPercent(wk.metrics).toFixed(2)}%` : '-' }}
                      </div>
                      <div class="h-1.5 w-full rounded-full bg-line overflow-hidden">
                        <div
                          v-if="wk.metrics.diskTotalBytes"
                          :class="diskBarClass(getDiskPercent(wk.metrics))"
                          :style="{ width: `${getDiskPercent(wk.metrics)}%` }"
                          class="h-full rounded-full transition-all"
                        />
                      </div>
                    </div>

                    <!-- Upload Speed -->
                    <div class="min-w-0 space-y-1">
                      <div class="text-[11px] font-sans text-fg-muted truncate">
                        {{ t('agents.sidebar.colUpSpeed') }}
                      </div>
                      <div class="text-xs font-medium text-fg truncate">
                        {{ wk.online ? formatRate(wk.metrics.txBytesPerSec) : '-' }}
                      </div>
                    </div>

                    <!-- Download Speed -->
                    <div class="min-w-0 space-y-1">
                      <div class="text-[11px] font-sans text-fg-muted truncate">
                        {{ t('agents.sidebar.colDownSpeed') }}
                      </div>
                      <div class="text-xs font-medium text-fg truncate">
                        {{ wk.online ? formatRate(wk.metrics.rxBytesPerSec) : '-' }}
                      </div>
                    </div>
                  </div>

                  <div v-else class="text-[11px] font-mono text-fg-muted py-1">
                    {{ wk.online ? '-' : t('agents.sidebar.offlineStatus') }}
                  </div>
                </div>
              </div>

              <!-- Outer Tray: Cumulative Traffic & Tags -->
              <div v-if="wk.metrics || getItemTags(wk).length > 0" class="bezel-card-tray w-full flex-wrap">
                <div
                  v-if="getItemTags(wk).length > 0"
                  :title="getItemTags(wk).join(', ')"
                  class="flex flex-wrap items-center gap-1"
                  data-testid="host-sidebar-item-tags"
                >
                  <Badge
                    v-for="tag in getItemTags(wk).slice(0, 3)"
                    :key="tag"
                    class="bg-card-inner max-w-20 text-[10px]"
                    size="xs"
                    variant="default"
                  >
                    <span class="truncate">{{ tag }}</span>
                  </Badge>
                  <Badge
                    v-if="getItemTags(wk).length > 3"
                    class="bg-card-inner font-mono text-[10px] text-fg-subtle"
                    size="xs"
                    variant="default"
                  >
                    +{{ getItemTags(wk).length - 3 }}
                  </Badge>
                </div>
                <TrafficPair
                  v-if="wk.metrics"
                  :down="wk.metrics.rxTotalBytes ? formatFixedBytes(wk.metrics.rxTotalBytes, 2) : '-'"
                  :up="wk.metrics.txTotalBytes ? formatFixedBytes(wk.metrics.txTotalBytes, 2) : '-'"
                  class="ml-auto text-[11px] text-fg-muted"
                />
              </div>
            </button>
          </div>
        </div>

        <!-- Mode B: 1-Column Nezha-Inspired Wide Row List (Container-Responsive) -->
        <div v-else-if="viewMode === 'list'" class="space-y-2.5" data-testid="host-sidebar-list-rows">
          <div v-for="wk in filteredWorkers" :key="wk.id" class="group relative hover:z-10">
            <button
              :class="wk.online ? '' : 'border-dashed opacity-85'"
              :data-online="wk.online ? 'true' : 'false'"
              class="bezel-card bezel-card-interactive w-full text-left cursor-pointer overflow-hidden"
              data-testid="host-sidebar-item"
              type="button"
              @click="emit('select', wk.id)"
              @contextmenu="handleHostContextMenu($event, wk)"
            >
              <div
                class="bezel-card-inner px-3.5 py-2.5 grid grid-cols-1 @[700px]:grid-cols-[minmax(140px,1.35fr)_minmax(72px,0.75fr)_repeat(3,minmax(58px,0.72fr))_repeat(2,minmax(68px,0.8fr))_16px] @[960px]:grid-cols-[minmax(160px,1.4fr)_minmax(78px,0.75fr)_minmax(74px,0.75fr)_repeat(3,minmax(62px,0.72fr))_repeat(4,minmax(70px,0.82fr))_16px] items-center gap-x-2.5 @[960px]:gap-x-3 gap-y-2 overflow-hidden"
              >
                <!-- Identity -->
                <div class="min-w-0 space-y-0.5">
                  <div class="flex items-center gap-1.5 min-w-0">
                    <Wifi
                      v-if="wk.online"
                      :title="t('agents.telemetry.online')"
                      aria-hidden="true"
                      class="h-3.5 w-3.5 text-emerald-500 shrink-0"
                      data-testid="host-status-online-icon"
                    />
                    <WifiOff
                      v-else
                      :title="t('agents.telemetry.offline')"
                      aria-hidden="true"
                      class="h-3.5 w-3.5 text-fg-muted shrink-0"
                      data-testid="host-status-offline-icon"
                    />
                    <CountryFlag :code="wk.region" />
                    <span :class="wk.online ? 'text-fg' : 'text-fg-muted'" class="text-xs font-semibold truncate">{{
                      wk.name
                    }}</span>
                    <Badge v-if="wk.connectionMode === 'dial'" class="bg-inset/70 px-1" size="2xs" variant="default">
                      {{ t('agents.sidebar.modeDial') }}
                    </Badge>
                  </div>
                  <div class="flex items-center gap-1.5 text-[11px] font-mono text-fg-muted min-w-0">
                    <span :class="hideIp && wk.publicHost?.trim() ? BLURRED_IP_CLASS : ''" class="truncate">
                      {{ getPublicHostText(wk.publicHost) }}
                    </span>
                    <span class="text-fg-subtle">·</span>
                    <span class="shrink-0">{{ t('agents.sidebar.inboundsCount', { count: wk.inboundsCount }) }}</span>
                  </div>
                  <div
                    v-if="getItemTags(wk).length > 0"
                    :title="getItemTags(wk).join(', ')"
                    class="flex flex-wrap items-center gap-1 pt-0.5"
                    data-testid="host-sidebar-item-tags"
                  >
                    <Badge
                      v-for="tag in getItemTags(wk).slice(0, 3)"
                      :key="tag"
                      class="max-w-20 text-[10px]"
                      size="xs"
                      variant="muted"
                    >
                      <span class="truncate">{{ tag }}</span>
                    </Badge>
                    <Badge
                      v-if="getItemTags(wk).length > 3"
                      class="font-mono text-[10px] text-fg-subtle"
                      size="xs"
                      variant="muted"
                    >
                      +{{ getItemTags(wk).length - 3 }}
                    </Badge>
                  </div>
                </div>

                <!-- System (shown at >= 960px container width) -->
                <div
                  :class="wk.online ? '' : 'grayscale opacity-60 group-hover:opacity-85 transition-opacity'"
                  class="hidden @[960px]:block min-w-0"
                >
                  <div class="text-[11px] text-fg-muted truncate">{{ t('agents.sidebar.colSystem') }}</div>
                  <div :title="formatOSLabel(wk)" class="text-xs font-mono text-fg truncate">
                    {{ formatOSLabel(wk) }}
                  </div>
                </div>

                <!-- Uptime (shown at >= 700px container width) -->
                <div
                  :class="wk.online ? '' : 'grayscale opacity-60 group-hover:opacity-85 transition-opacity'"
                  class="hidden @[700px]:block min-w-0"
                >
                  <div class="text-[11px] text-fg-muted truncate">{{ t('agents.sidebar.colUptime') }}</div>
                  <div
                    :title="wk.metrics?.uptimeSec ? formatDuration(wk.metrics.uptimeSec) : ''"
                    class="text-xs font-mono text-fg tabular-nums truncate"
                  >
                    {{ wk.metrics?.uptimeSec ? formatCompactUptime(wk.metrics.uptimeSec) : '-' }}
                  </div>
                </div>

                <!-- Metrics Columns -->
                <template v-if="wk.metrics">
                  <!-- CPU -->
                  <div
                    :class="wk.online ? '' : 'grayscale opacity-60 group-hover:opacity-85 transition-opacity'"
                    class="hidden @[700px]:block min-w-0 space-y-1 font-mono tabular-nums"
                  >
                    <div class="text-[11px] font-sans text-fg-muted truncate">{{ t('agents.sidebar.colCpu') }}</div>
                    <div
                      :class="wk.metrics.cpuPercent >= 85 ? 'text-rose-500' : 'text-fg'"
                      class="text-xs font-semibold truncate"
                    >
                      {{ wk.metrics.cpuPercent.toFixed(2) }}%
                    </div>
                    <div class="h-1.5 w-full rounded-full bg-line overflow-hidden">
                      <div
                        :class="cpuBarClass(wk.metrics.cpuPercent)"
                        :style="{ width: `${Math.min(100, wk.metrics.cpuPercent)}%` }"
                        class="h-full rounded-full transition-all"
                      />
                    </div>
                  </div>

                  <!-- Mem -->
                  <div
                    :class="wk.online ? '' : 'grayscale opacity-60 group-hover:opacity-85 transition-opacity'"
                    class="hidden @[700px]:block min-w-0 space-y-1 font-mono tabular-nums"
                  >
                    <div class="text-[11px] font-sans text-fg-muted truncate">{{ t('agents.sidebar.colMem') }}</div>
                    <div
                      :class="getMemPercent(wk.metrics) >= 85 ? 'text-rose-500' : 'text-fg'"
                      class="text-xs font-semibold truncate"
                    >
                      {{ getMemPercent(wk.metrics).toFixed(2) }}%
                    </div>
                    <div class="h-1.5 w-full rounded-full bg-line overflow-hidden">
                      <div
                        :class="memBarClass(getMemPercent(wk.metrics))"
                        :style="{ width: `${getMemPercent(wk.metrics)}%` }"
                        class="h-full rounded-full transition-all"
                      />
                    </div>
                  </div>

                  <!-- Disk -->
                  <div
                    :class="wk.online ? '' : 'grayscale opacity-60 group-hover:opacity-85 transition-opacity'"
                    class="hidden @[700px]:block min-w-0 space-y-1 font-mono tabular-nums"
                  >
                    <div class="text-[11px] font-sans text-fg-muted truncate">{{ t('agents.sidebar.colDisk') }}</div>
                    <div class="text-xs font-semibold text-fg truncate">
                      {{ wk.metrics.diskTotalBytes ? `${getDiskPercent(wk.metrics).toFixed(2)}%` : '-' }}
                    </div>
                    <div class="h-1.5 w-full rounded-full bg-line overflow-hidden">
                      <div
                        v-if="wk.metrics.diskTotalBytes"
                        :class="diskBarClass(getDiskPercent(wk.metrics))"
                        :style="{ width: `${getDiskPercent(wk.metrics)}%` }"
                        class="h-full rounded-full transition-all"
                      />
                    </div>
                  </div>

                  <!-- Up Speed -->
                  <div
                    :class="wk.online ? '' : 'grayscale opacity-60 group-hover:opacity-85 transition-opacity'"
                    class="hidden @[700px]:block min-w-0 font-mono tabular-nums"
                  >
                    <div class="text-[11px] font-sans text-fg-muted truncate">{{ t('agents.sidebar.colUpSpeed') }}</div>
                    <div class="text-xs font-medium text-fg truncate">
                      {{ wk.online ? formatRate(wk.metrics.txBytesPerSec) : '-' }}
                    </div>
                  </div>

                  <!-- Down Speed -->
                  <div
                    :class="wk.online ? '' : 'grayscale opacity-60 group-hover:opacity-85 transition-opacity'"
                    class="hidden @[700px]:block min-w-0 font-mono tabular-nums"
                  >
                    <div class="text-[11px] font-sans text-fg-muted truncate">
                      {{ t('agents.sidebar.colDownSpeed') }}
                    </div>
                    <div class="text-xs font-medium text-fg truncate">
                      {{ wk.online ? formatRate(wk.metrics.rxBytesPerSec) : '-' }}
                    </div>
                  </div>

                  <!-- Total Up (shown at >= 960px container width) -->
                  <div
                    :class="wk.online ? '' : 'grayscale opacity-60 group-hover:opacity-85 transition-opacity'"
                    class="hidden @[960px]:block min-w-0 font-mono tabular-nums"
                  >
                    <div class="text-[11px] font-sans text-fg-muted truncate">{{ t('agents.sidebar.colTotalUp') }}</div>
                    <div class="text-xs font-medium text-fg truncate">
                      {{ wk.metrics.txTotalBytes ? formatFixedBytes(wk.metrics.txTotalBytes, 2) : '-' }}
                    </div>
                  </div>

                  <!-- Total Down (shown at >= 960px container width) -->
                  <div
                    :class="wk.online ? '' : 'grayscale opacity-60 group-hover:opacity-85 transition-opacity'"
                    class="hidden @[960px]:block min-w-0 font-mono tabular-nums"
                  >
                    <div class="text-[11px] font-sans text-fg-muted truncate">
                      {{ t('agents.sidebar.colTotalDown') }}
                    </div>
                    <div class="text-xs font-medium text-fg truncate">
                      {{ wk.metrics.rxTotalBytes ? formatFixedBytes(wk.metrics.rxTotalBytes, 2) : '-' }}
                    </div>
                  </div>

                  <!-- Compact Narrow-Container Metrics Strip (< 700px container width) -->
                  <div
                    :class="wk.online ? '' : 'grayscale opacity-60 group-hover:opacity-85 transition-opacity'"
                    class="grid grid-cols-5 gap-2 @[700px]:hidden font-mono tabular-nums text-[11px] pt-1.5 border-t border-line-subtle"
                  >
                    <div class="min-w-0 space-y-1">
                      <span class="block text-[11px] font-sans text-fg-muted truncate">{{
                        t('agents.sidebar.colCpu')
                      }}</span>
                      <span class="font-semibold text-fg block truncate">{{ wk.metrics.cpuPercent.toFixed(2) }}%</span>
                      <div class="h-1.5 w-full rounded-full bg-line overflow-hidden">
                        <div
                          :class="cpuBarClass(wk.metrics.cpuPercent)"
                          :style="{ width: `${Math.min(100, wk.metrics.cpuPercent)}%` }"
                          class="h-full rounded-full"
                        />
                      </div>
                    </div>
                    <div class="min-w-0 space-y-1">
                      <span class="block text-[11px] font-sans text-fg-muted truncate">{{
                        t('agents.sidebar.colMem')
                      }}</span>
                      <span class="font-semibold text-fg block truncate"
                        >{{ getMemPercent(wk.metrics).toFixed(2) }}%</span
                      >
                      <div class="h-1.5 w-full rounded-full bg-line overflow-hidden">
                        <div
                          :class="memBarClass(getMemPercent(wk.metrics))"
                          :style="{ width: `${getMemPercent(wk.metrics)}%` }"
                          class="h-full rounded-full"
                        />
                      </div>
                    </div>
                    <div class="min-w-0 space-y-1">
                      <span class="block text-[11px] font-sans text-fg-muted truncate">{{
                        t('agents.sidebar.colDisk')
                      }}</span>
                      <span class="font-semibold text-fg block truncate">{{
                        wk.metrics.diskTotalBytes ? `${getDiskPercent(wk.metrics).toFixed(2)}%` : '-'
                      }}</span>
                      <div class="h-1.5 w-full rounded-full bg-line overflow-hidden">
                        <div
                          v-if="wk.metrics.diskTotalBytes"
                          :class="diskBarClass(getDiskPercent(wk.metrics))"
                          :style="{ width: `${getDiskPercent(wk.metrics)}%` }"
                          class="h-full rounded-full"
                        />
                      </div>
                    </div>
                    <div class="min-w-0 space-y-1">
                      <span class="block text-[11px] font-sans text-fg-muted truncate">{{
                        t('agents.sidebar.colUpSpeed')
                      }}</span>
                      <span class="text-fg truncate block">{{
                        wk.online ? formatRate(wk.metrics.txBytesPerSec) : '-'
                      }}</span>
                    </div>
                    <div class="min-w-0 space-y-1">
                      <span class="block text-[11px] font-sans text-fg-muted truncate">{{
                        t('agents.sidebar.colDownSpeed')
                      }}</span>
                      <span class="text-fg truncate block">{{
                        wk.online ? formatRate(wk.metrics.rxBytesPerSec) : '-'
                      }}</span>
                    </div>
                  </div>
                </template>

                <div v-else class="@[700px]:col-span-5 @[960px]:col-span-7 text-[11px] font-mono text-fg-muted">
                  {{ wk.online ? '-' : t('agents.sidebar.offlineStatus') }}
                </div>

                <ChevronRight
                  class="hidden @[700px]:block h-3.5 w-3.5 text-fg-subtle transition-transform group-hover:translate-x-0.5 group-hover:text-fg justify-self-end"
                />
              </div>
            </button>
          </div>
        </div>
      </div>
    </template>
  </section>
</template>

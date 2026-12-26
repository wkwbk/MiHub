<script lang="ts">
import { defineAsyncComponent, h } from 'vue';
import { Skeleton } from '@/components/ui/skeleton/index.js';

const AnalyticsTrendChart = defineAsyncComponent({
  loader: () => import('@/components/analytics/AnalyticsTrendChart.vue'),
  loadingComponent: {
    render: () => h(Skeleton, { class: 'h-52 w-full rounded-md', 'data-testid': 'analytics-trend-loading' }),
  },
  delay: 200,
});

const AnalyticsWorldMap = defineAsyncComponent({
  loader: () => import('@/components/analytics/AnalyticsWorldMap.vue'),
  loadingComponent: {
    render: () =>
      h(Skeleton, { class: 'h-full min-h-80 w-full flex-1 rounded-none', 'data-testid': 'analytics-map-loading' }),
  },
  delay: 200,
});
</script>

<script lang="ts" setup>
import { computed, nextTick, onUnmounted, ref, watch } from 'vue';
import { getActivePinia } from 'pinia';
import { useRoute, useRouter } from 'vue-router';
import {
  Activity,
  ChevronDown,
  Globe2,
  Pause,
  Play,
  RefreshCw,
  Search,
  ShieldAlert,
  Trash2,
  TrendingUp,
  Users,
  X,
} from '@lucide/vue';
import type { ProfileConfig } from '@/core/types.js';
import { Button } from '@/components/ui/button/index.js';
import { Input } from '@/components/ui/input/index.js';
import { SegmentedControl, type SegmentedControlOption } from '@/components/ui/segmented-control/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import PanelPagination from '@/components/shared/PanelPagination.vue';
import AnalyticsBreakdownCard, { type BreakdownTab } from '@/components/analytics/AnalyticsBreakdownCard.vue';
import TabSkeleton from '@/components/ui/TabSkeleton.vue';
import { confirmAction } from '@/composables/useConfirm.js';
import { useI18n } from '@/i18n/index.js';
import { resolveComponentQueryClient } from '@/lib/query-client.js';
import {
  type AnalyticsRange,
  clearAnalyticsWithQuery,
  useAnalyticsEventsQuery,
  useAnalyticsGeoQuery,
  useAnalyticsSummaryQuery,
} from '@/queries/useAnalyticsQueries.js';
import { useDataStore } from '@/stores/useDataStore.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { formatRejectReason } from '@/utils/access-log-format.js';
import { buildPanelPath } from '@/utils/panel-path.js';
import { countryCodeToFlag, getCountryDisplayName } from '@/utils/country-flag.js';
import { scrollToPaginationStart } from '@/utils/scroll.js';

const { t, locale } = useI18n();
const route = useRoute();
const router = useRouter();
const activePinia = getActivePinia();
const dataStore = activePinia ? useDataStore() : null;
const toastStore = activePinia ? useToastStore() : null;
const profiles = computed(() => dataStore?.profiles || []);
const settings = computed<Record<string, unknown>>(() => (dataStore?.settings as Record<string, unknown>) || {});
const queryClient = resolveComponentQueryClient();

const initialProfileId = typeof route?.query?.profileId === 'string' ? route.query.profileId : '';
const selectedProfileId = ref(initialProfileId);
const selectedRange = ref<AnalyticsRange>('24h');
const selectedOutcome = ref('all');
const selectedClientKind = ref('all');
const selectedRejectReason = ref('');
const searchQuery = ref('');
const debouncedSearchQuery = ref('');
const eventsPage = ref(1);
const eventsPageSize = 50;
const eventsListRef = ref<HTMLDivElement | null>(null);
const autoRefresh = ref(true);
const clearing = ref(false);
const expandedEventId = ref<string | null>(null);

let searchDebounceTimer: ReturnType<typeof setTimeout> | null = null;
watch(searchQuery, (next) => {
  if (searchDebounceTimer !== null) {
    clearTimeout(searchDebounceTimer);
    searchDebounceTimer = null;
  }
  const trimmed = next.trim();
  if (!trimmed) {
    debouncedSearchQuery.value = '';
    return;
  }
  searchDebounceTimer = setTimeout(() => {
    debouncedSearchQuery.value = trimmed;
    searchDebounceTimer = null;
  }, 200);
});

onUnmounted(() => {
  if (searchDebounceTimer !== null) {
    clearTimeout(searchDebounceTimer);
    searchDebounceTimer = null;
  }
});

watch(selectedOutcome, (next) => {
  if (next !== 'all' && next !== 'blocked' && selectedRejectReason.value) {
    selectedRejectReason.value = '';
  }
});

watch(
  [selectedProfileId, selectedRange, selectedOutcome, selectedClientKind, debouncedSearchQuery, selectedRejectReason],
  () => {
    eventsPage.value = 1;
  },
);

const geoTab = ref('countries');
const clientTab = ref('clients');
const sourceTab = ref('referers');

type TrendSeriesKey = 'allowed' | 'blocked' | 'visitors';
const hiddenTrendSeries = ref<Record<TrendSeriesKey, boolean>>({
  allowed: false,
  blocked: false,
  visitors: false,
});

const trendLegendItems = computed<Array<{ key: TrendSeriesKey; label: string; colorClass: string }>>(() => [
  { key: 'allowed', label: t('analytics.trendAllowed'), colorClass: 'bg-emerald-500' },
  { key: 'blocked', label: t('analytics.trendBlocked'), colorClass: 'bg-amber-500' },
  { key: 'visitors', label: t('analytics.trendVisitors'), colorClass: 'bg-sky-400' },
]);

function toggleTrendSeries(key: TrendSeriesKey): void {
  hiddenTrendSeries.value = {
    ...hiddenTrendSeries.value,
    [key]: !hiddenTrendSeries.value[key],
  };
}

watch(
  () => route?.query?.profileId,
  (next) => {
    const val = typeof next === 'string' ? next : '';
    if (val !== selectedProfileId.value) {
      selectedProfileId.value = val;
    }
  },
);

function selectProfile(id: string): void {
  const normalized = id === '__all__' ? '' : id;
  selectedProfileId.value = normalized;
  if (router && typeof router.replace === 'function' && route) {
    const nextQuery = { ...route.query };
    if (normalized) {
      nextQuery.profileId = normalized;
    } else {
      delete nextQuery.profileId;
    }
    void router.replace({ query: nextQuery }).catch(() => {});
  }
}

const filterState = computed(() => ({
  profileId: selectedProfileId.value,
  range: selectedRange.value,
  outcome: selectedOutcome.value,
  clientKind: selectedClientKind.value,
}));

const eventsFilterState = computed(() => ({
  profileId: selectedProfileId.value,
  range: selectedRange.value,
  outcome: selectedOutcome.value,
  clientKind: selectedClientKind.value,
  rejectReason: selectedRejectReason.value,
  q: debouncedSearchQuery.value,
  page: eventsPage.value,
  pageSize: eventsPageSize,
}));

const pollInterval = computed<number | false>(() => (autoRefresh.value ? 10_000 : false));

const summaryQuery = useAnalyticsSummaryQuery(filterState, {
  refetchInterval: pollInterval,
  queryClient,
});
const geoQuery = useAnalyticsGeoQuery(filterState, {
  refetchInterval: pollInterval,
  queryClient,
});
const eventsQuery = useAnalyticsEventsQuery(eventsFilterState, {
  refetchInterval: pollInterval,
  queryClient,
});

const isInitialLoading = computed(() => summaryQuery.isPending.value && !summaryQuery.data.value);
const isRefreshing = computed(
  () => summaryQuery.isFetching.value || geoQuery.isFetching.value || eventsQuery.isFetching.value,
);
const isSwitchingFilter = computed(
  () => summaryQuery.isPlaceholderData.value || geoQuery.isPlaceholderData.value || eventsQuery.isPlaceholderData.value,
);

const overview = computed(
  () =>
    summaryQuery.data.value?.overview || {
      totalVisits: 0,
      uniqueVisitors: 0,
      realtimeVisits5m: 0,
      realtimeVisits1h: 0,
      allowedVisits: 0,
      blockedVisits: 0,
      errorVisits: 0,
      blockRate: 0,
      avgDurationMs: 0,
      topCountryCode: '',
      topCountry: '',
      topCountryVisits: 0,
    },
);

const timeseries = computed(() => summaryQuery.data.value?.timeseries || []);
const breakdowns = computed(
  () =>
    summaryQuery.data.value?.breakdowns || {
      countries: [],
      cities: [],
      clients: [],
      browsers: [],
      browserTypes: [],
      oses: [],
      devices: [],
      deviceTypes: [],
      referers: [],
      languages: [],
      timezones: [],
      rejectReasons: [],
      profiles: [],
    },
);
const geoData = computed(() => geoQuery.data.value || { countries: [], cities: [] });
const eventsPageData = computed(
  () =>
    eventsQuery.data.value || {
      items: [],
      total: 0,
      page: 1,
      pageSize: eventsPageSize,
      totalPages: 1,
    },
);
const recentEvents = computed(() => eventsPageData.value.items);
const eventsTotal = computed(() => eventsPageData.value.total);
const eventsTotalPages = computed(() => eventsPageData.value.totalPages);

const topRejectReasons = computed(() =>
  (breakdowns.value.rejectReasons || []).slice(0, 6).map((item) => ({
    reason: item.key,
    label: formatRejectReason(item.key, t),
    count: item.count,
  })),
);

const targetProfileDownloadCount = computed(() => {
  const list = (dataStore?.profiles || []) as ProfileConfig[];
  if (selectedProfileId.value) {
    const p = list.find((item) => item?.id === selectedProfileId.value);
    return Number(p?.downloadCount) || 0;
  }
  return list.reduce((sum, item) => sum + (Number(item?.downloadCount) || 0), 0);
});

function toggleRejectReasonFilter(reason: string): void {
  if (selectedRejectReason.value === reason) {
    selectedRejectReason.value = '';
    return;
  }
  selectedRejectReason.value = reason;
}

function handleEventsPageChange(nextPage: number): void {
  eventsPage.value = nextPage;
  void nextTick(() => {
    scrollToPaginationStart(eventsListRef.value);
  });
}

const accessLogDisabled = computed(() => settings.value?.enableAccessLog === false);
const settingsPath = computed(() => buildPanelPath('/settings'));

const visitsPerVisitor = computed(() => {
  if (!overview.value.uniqueVisitors) return '0.0';
  return (overview.value.totalVisits / overview.value.uniqueVisitors).toFixed(1);
});

const topCountryDisplay = computed(() => {
  const code = overview.value.topCountryCode;
  if (!code) return t('analytics.kpiTopCountryEmpty');
  const flag = countryCodeToFlag(code);
  const name = getCountryDisplayName(code, overview.value.topCountry, locale.value);
  return flag ? `${flag} ${name}` : name;
});

const rangeOptions: Array<{ value: AnalyticsRange; labelKey: string }> = [
  { value: '1h', labelKey: 'analytics.range1h' },
  { value: '24h', labelKey: 'analytics.range24h' },
  { value: '7d', labelKey: 'analytics.range7d' },
  { value: '30d', labelKey: 'analytics.range30d' },
];

const rangeControlOptions = computed<SegmentedControlOption[]>(() =>
  rangeOptions.map((opt) => ({
    value: opt.value,
    label: t(opt.labelKey),
    testId: `analytics-range-${opt.value}`,
  })),
);

const geoTabs = computed<BreakdownTab[]>(() => [
  { key: 'countries', label: t('analytics.tabCountries'), items: breakdowns.value.countries, kind: 'country' },
  { key: 'cities', label: t('analytics.tabCities'), items: breakdowns.value.cities, kind: 'city' },
  { key: 'timezones', label: t('analytics.tabTimezones'), items: breakdowns.value.timezones },
]);

const clientTabs = computed<BreakdownTab[]>(() => [
  { key: 'clients', label: t('analytics.tabClients'), items: breakdowns.value.clients },
  { key: 'oses', label: t('analytics.tabOses'), items: breakdowns.value.oses },
  { key: 'devices', label: t('analytics.tabDevices'), items: breakdowns.value.devices },
  { key: 'deviceTypes', label: t('analytics.tabDeviceTypes'), items: breakdowns.value.deviceTypes },
  { key: 'browsers', label: t('analytics.tabBrowsers'), items: breakdowns.value.browsers },
  { key: 'browserTypes', label: t('analytics.tabBrowserTypes'), items: breakdowns.value.browserTypes },
]);

const sourceTabs = computed<BreakdownTab[]>(() => [
  { key: 'referers', label: t('analytics.tabReferers'), items: breakdowns.value.referers, kind: 'referer' },
  { key: 'languages', label: t('analytics.tabLanguages'), items: breakdowns.value.languages },
  {
    key: 'rejectReasons',
    label: t('analytics.tabRejectReasons'),
    items: breakdowns.value.rejectReasons,
    kind: 'reason',
  },
]);

const selectedProfileName = computed(() => {
  if (!selectedProfileId.value) return '';
  const match = (profiles.value || []).find((p) => p.id === selectedProfileId.value);
  return match?.name || selectedProfileId.value;
});

async function handleRefreshAll(): Promise<void> {
  await Promise.all([summaryQuery.refetch(), geoQuery.refetch(), eventsQuery.refetch()]);
}

async function handleClearAnalytics(): Promise<void> {
  if (clearing.value) return;
  const confirmed = await confirmAction({
    title: t('analytics.clearConfirmTitle'),
    message: selectedProfileId.value
      ? t('analytics.clearConfirmProfile', { name: selectedProfileName.value })
      : t('analytics.clearConfirmAll'),
    variant: 'danger',
  });
  if (!confirmed) return;
  clearing.value = true;
  try {
    await clearAnalyticsWithQuery(queryClient, {
      profileId: selectedProfileId.value,
      resetCounts: true,
    });
    const storeProfiles = (dataStore?.profiles || []) as ProfileConfig[];
    if (selectedProfileId.value) {
      const target = storeProfiles.find((p) => p?.id === selectedProfileId.value);
      if (target) target.downloadCount = 0;
    } else {
      storeProfiles.forEach((p) => {
        if (p) p.downloadCount = 0;
      });
    }
    selectedRejectReason.value = '';
    eventsPage.value = 1;
    toastStore?.showToast(t('analytics.cleared'), 'success');
    await handleRefreshAll();
  } finally {
    clearing.value = false;
  }
}

function formatTime(tsMs: number): string {
  if (!tsMs) return '-';
  return new Date(tsMs).toLocaleString(locale.value, { hour12: false });
}

function formatLocationLabel(ev: { countryCode?: string; country?: string; city?: string }): string {
  const flag = countryCodeToFlag(ev.countryCode);
  const country = ev.countryCode
    ? getCountryDisplayName(ev.countryCode, ev.country, locale.value)
    : ev.country || 'Unknown';
  const base = flag ? `${flag} ${country}` : country;
  return ev.city ? `${base} · ${ev.city}` : base;
}
</script>

<template>
  <div class="space-y-4 text-fg">
    <TabSkeleton
      v-if="isInitialLoading"
      :label="t('common.loading')"
      data-testid="analytics-initial-loading"
      variant="analytics"
    />

    <template v-else>
      <!-- Top Header & Controls -->
      <section class="bezel-card">
        <div class="bezel-card-inner p-4 sm:p-5">
          <div class="flex flex-col lg:flex-row lg:items-center justify-between gap-4">
            <div class="min-w-0">
              <div class="flex flex-wrap items-center gap-2.5">
                <h1 class="text-xl sm:text-2xl font-semibold tracking-tight text-fg truncate">
                  {{ t('analytics.title') }}
                </h1>
                <span
                  class="inline-flex items-center gap-2 rounded-md border border-line bg-transparent px-2.5 py-1 text-xs font-medium text-fg-muted shrink-0"
                >
                  <span
                    :class="autoRefresh ? 'bg-emerald-500' : 'bg-fg-subtle'"
                    class="h-1.5 w-1.5 rounded-full shrink-0"
                  />
                  {{ autoRefresh ? t('analytics.autoRefreshOn') : t('analytics.autoRefreshOff') }}
                </span>
              </div>
              <p class="mt-2 text-xs sm:text-sm text-fg-muted">{{ t('analytics.subtitle') }}</p>
            </div>

            <div class="flex flex-wrap items-center gap-2 shrink-0">
              <Button
                :title="autoRefresh ? t('analytics.autoRefreshOn') : t('analytics.autoRefreshOff')"
                size="sm"
                type="button"
                variant="secondary"
                @click="autoRefresh = !autoRefresh"
              >
                <Pause v-if="autoRefresh" class="h-3.5 w-3.5" />
                <Play v-else class="h-3.5 w-3.5" />
                <span class="hidden sm:inline">{{
                  autoRefresh ? t('analytics.autoRefreshOn') : t('analytics.autoRefreshOff')
                }}</span>
              </Button>
              <Button
                :disabled="isRefreshing"
                data-testid="analytics-refresh-btn"
                size="sm"
                type="button"
                variant="secondary"
                @click="handleRefreshAll"
              >
                <RefreshCw :class="{ 'animate-spin': isRefreshing }" class="h-3.5 w-3.5" />
                <span>{{ t('analytics.refresh') }}</span>
              </Button>
              <Button
                :disabled="
                  clearing || (overview.totalVisits === 0 && eventsTotal === 0 && targetProfileDownloadCount === 0)
                "
                data-testid="analytics-clear-btn"
                size="sm"
                type="button"
                variant="destructive"
                @click="handleClearAnalytics"
              >
                <Trash2 class="h-3.5 w-3.5" />
                <span class="hidden sm:inline">{{ t('analytics.clearData') }}</span>
              </Button>
            </div>
          </div>

          <div
            v-if="accessLogDisabled"
            class="mt-3 rounded-md border border-status-warning-border bg-status-warning-bg px-3 py-2 text-xs text-status-warning flex flex-wrap items-center justify-between gap-2"
          >
            <span>{{ t('analytics.accessLogDisabledHint') }}</span>
            <router-link :to="settingsPath" class="font-medium underline hover:opacity-80">
              {{ t('analytics.goSettings') }}
            </router-link>
          </div>
        </div>

        <!-- Filters -->
        <div class="bezel-card-filter-tray sm:flex-row sm:flex-wrap sm:items-center">
          <div class="w-full sm:w-52">
            <Select :model-value="selectedProfileId || '__all__'" @update:model-value="selectProfile(String($event))">
              <SelectTrigger data-testid="analytics-profile-select" size="sm">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="__all__">{{ t('analytics.allProfiles') }}</SelectItem>
                <SelectItem v-for="prof in profiles" :key="prof.id" :value="prof.id">
                  {{ prof.name || prof.id }}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>

          <SegmentedControl
            :model-value="selectedRange"
            :options="rangeControlOptions"
            class="w-full sm:inline-flex sm:w-auto"
            full-width
            size="sm"
            @update:model-value="(val) => (selectedRange = val as AnalyticsRange)"
          />

          <div class="grid w-full grid-cols-2 gap-2 sm:contents">
            <div class="min-w-0 sm:w-36">
              <Select v-model="selectedOutcome">
                <SelectTrigger data-testid="analytics-outcome-select" size="sm">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="all">{{ t('analytics.outcomeAll') }}</SelectItem>
                  <SelectItem value="allowed">{{ t('analytics.outcomeAllowed') }}</SelectItem>
                  <SelectItem value="partial">{{ t('analytics.outcomePartial') }}</SelectItem>
                  <SelectItem value="blocked">{{ t('analytics.outcomeBlocked') }}</SelectItem>
                  <SelectItem value="error">{{ t('analytics.outcomeError') }}</SelectItem>
                </SelectContent>
              </Select>
            </div>

            <div class="min-w-0 sm:w-40">
              <Select v-model="selectedClientKind">
                <SelectTrigger data-testid="analytics-client-kind-select" size="sm">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="all">{{ t('analytics.clientAll') }}</SelectItem>
                  <SelectItem value="proxy">{{ t('analytics.clientProxy') }}</SelectItem>
                  <SelectItem value="browser">{{ t('analytics.clientBrowser') }}</SelectItem>
                </SelectContent>
              </Select>
            </div>
          </div>
        </div>
      </section>

      <div :class="isSwitchingFilter ? 'opacity-75' : 'opacity-100'" class="space-y-4 transition-opacity duration-150">
        <!-- 5 KPI Cards -->
        <div class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-5 gap-3 sm:gap-4">
          <div class="bezel-card flex flex-col">
            <div class="bezel-card-inner flex flex-1 flex-col justify-between p-3.5 sm:p-4">
              <div class="flex items-center justify-between gap-2 mb-2.5">
                <h3 class="text-xs font-medium text-fg-muted truncate">{{ t('analytics.kpiRealtime') }}</h3>
                <Activity class="h-4 w-4 text-fg-subtle shrink-0" stroke-width="1.5" />
              </div>
              <div
                class="text-2xl font-semibold font-mono tabular-nums tracking-tight leading-none text-fg"
                data-testid="kpi-realtime"
              >
                {{ overview.realtimeVisits5m }}
              </div>
            </div>
            <div class="bezel-card-tray font-mono">
              <span class="h-1.5 w-1.5 rounded-full bg-emerald-500 shrink-0" />
              <span class="truncate flex-1">{{
                t('analytics.kpiRealtimeSub', { count: overview.realtimeVisits1h })
              }}</span>
            </div>
          </div>

          <div class="bezel-card flex flex-col">
            <div class="bezel-card-inner flex flex-1 flex-col justify-between p-3.5 sm:p-4">
              <div class="flex items-center justify-between gap-2 mb-2.5">
                <h3 class="text-xs font-medium text-fg-muted truncate">{{ t('analytics.kpiTotalVisits') }}</h3>
                <TrendingUp class="h-4 w-4 text-fg-subtle shrink-0" stroke-width="1.5" />
              </div>
              <div
                class="text-2xl font-semibold font-mono tabular-nums tracking-tight leading-none text-fg"
                data-testid="kpi-total"
              >
                {{ overview.totalVisits }}
              </div>
            </div>
            <div class="bezel-card-tray font-mono">
              <span class="h-1.5 w-1.5 rounded-full bg-sky-500 shrink-0" />
              <span class="truncate flex-1">{{ t('analytics.kpiAvgDuration', { ms: overview.avgDurationMs }) }}</span>
            </div>
          </div>

          <div class="bezel-card flex flex-col">
            <div class="bezel-card-inner flex flex-1 flex-col justify-between p-3.5 sm:p-4">
              <div class="flex items-center justify-between gap-2 mb-2.5">
                <h3 class="text-xs font-medium text-fg-muted truncate">{{ t('analytics.kpiUniqueVisitors') }}</h3>
                <Users class="h-4 w-4 text-fg-subtle shrink-0" stroke-width="1.5" />
              </div>
              <div
                class="text-2xl font-semibold font-mono tabular-nums tracking-tight leading-none text-fg"
                data-testid="kpi-visitors"
              >
                {{ overview.uniqueVisitors }}
              </div>
            </div>
            <div class="bezel-card-tray font-mono">
              <span class="h-1.5 w-1.5 rounded-full bg-indigo-500 shrink-0" />
              <span class="truncate flex-1">{{ t('analytics.kpiVisitsPerVisitor', { ratio: visitsPerVisitor }) }}</span>
            </div>
          </div>

          <div class="bezel-card flex flex-col">
            <div class="bezel-card-inner flex flex-1 flex-col justify-between p-3.5 sm:p-4">
              <div class="flex items-center justify-between gap-2 mb-2.5">
                <h3 class="text-xs font-medium text-fg-muted truncate">{{ t('analytics.kpiTopCountry') }}</h3>
                <Globe2 class="h-4 w-4 text-fg-subtle shrink-0" stroke-width="1.5" />
              </div>
              <div
                class="min-h-6 flex items-center text-lg sm:text-xl font-semibold tracking-tight leading-tight text-fg"
                data-testid="kpi-top-country"
                :title="topCountryDisplay"
              >
                <span class="truncate">{{ topCountryDisplay }}</span>
              </div>
            </div>
            <div class="bezel-card-tray font-mono">
              <span class="h-1.5 w-1.5 rounded-full bg-cyan-500 shrink-0" />
              <span class="truncate flex-1">{{
                t('analytics.visitsLabel', { count: overview.topCountryVisits })
              }}</span>
            </div>
          </div>

          <div class="bezel-card flex flex-col">
            <div class="bezel-card-inner flex flex-1 flex-col justify-between p-3.5 sm:p-4">
              <div class="flex items-center justify-between gap-2 mb-2.5">
                <h3 class="text-xs font-medium text-fg-muted truncate">{{ t('analytics.kpiBlocked') }}</h3>
                <ShieldAlert class="h-4 w-4 text-fg-subtle shrink-0" stroke-width="1.5" />
              </div>
              <div
                class="text-2xl font-semibold font-mono tabular-nums tracking-tight leading-none text-fg"
                data-testid="kpi-blocked"
              >
                {{ overview.blockedVisits }}
              </div>
            </div>
            <div class="bezel-card-tray font-mono">
              <span
                :class="overview.blockedVisits > 0 ? 'bg-amber-500' : 'bg-fg-subtle'"
                class="h-1.5 w-1.5 rounded-full shrink-0"
              />
              <span class="truncate flex-1">{{
                t('analytics.kpiBlockRate', { rate: overview.blockRate.toFixed(1) })
              }}</span>
            </div>
          </div>
        </div>

        <!-- Map + Trend + Top Profiles -->
        <div class="grid grid-cols-1 lg:grid-cols-12 gap-4 items-stretch">
          <section class="lg:col-span-7 xl:col-span-8 bezel-card flex flex-col min-w-0">
            <div class="bezel-card-tray-top">
              <div class="min-w-0">
                <h2 class="text-sm font-semibold text-fg">{{ t('analytics.mapTitle') }}</h2>
                <p class="mt-0.5 text-xs text-fg-muted">{{ t('analytics.mapSubtitle') }}</p>
              </div>
            </div>
            <div class="bezel-card-inner overflow-hidden flex-1 flex flex-col min-h-[340px] sm:min-h-[380px]">
              <AnalyticsWorldMap :cities="geoData.cities" :countries="geoData.countries" />
            </div>
          </section>

          <div class="lg:col-span-5 xl:col-span-4 flex flex-col gap-4 min-w-0">
            <section class="bezel-card flex flex-col shrink-0">
              <div class="bezel-card-tray-top flex-wrap">
                <h2 class="text-sm font-semibold text-fg">{{ t('analytics.trendTitle') }}</h2>
                <div class="flex flex-wrap items-center gap-3 text-[11px] text-fg-muted">
                  <button
                    v-for="item in trendLegendItems"
                    :key="item.key"
                    :class="hiddenTrendSeries[item.key] ? 'opacity-40 line-through' : 'hover:text-fg'"
                    class="inline-flex items-center gap-1.5 transition-opacity cursor-pointer"
                    type="button"
                    @click="toggleTrendSeries(item.key)"
                  >
                    <span :class="item.colorClass" class="h-2 w-2 rounded-full shrink-0" />
                    <span>{{ item.label }}</span>
                  </button>
                </div>
              </div>
              <div class="bezel-card-inner p-3.5 sm:p-4 min-h-52">
                <AnalyticsTrendChart :hidden-series="hiddenTrendSeries" :points="timeseries" :range="selectedRange" />
              </div>
            </section>

            <section class="bezel-card flex flex-col flex-1 min-h-[168px]">
              <div class="bezel-card-tray-top">
                <h2 class="text-sm font-semibold text-fg">{{ t('analytics.profilesRankTitle') }}</h2>
                <span class="text-xs text-fg-muted shrink-0">{{ t('analytics.profilesRankSubtitle') }}</span>
              </div>
              <div class="bezel-card-inner p-3.5 flex-1 flex flex-col">
                <div
                  v-if="breakdowns.profiles.length === 0"
                  class="flex-1 flex items-center justify-center py-6 text-center text-xs text-fg-subtle"
                >
                  {{ t('analytics.dimEmpty') }}
                </div>
                <ul v-else class="space-y-1.5 flex-1 max-h-48 overflow-y-auto pr-1">
                  <li v-for="prof in breakdowns.profiles" :key="prof.key">
                    <button
                      :class="
                        selectedProfileId === prof.key
                          ? 'border-line-strong bg-active font-semibold text-fg'
                          : 'border-line-subtle bg-card-well text-fg-muted hover:border-line hover:text-fg hover:bg-hover'
                      "
                      class="w-full flex items-center justify-between gap-2 rounded-md border px-2.5 py-1.5 text-xs transition-colors cursor-pointer"
                      type="button"
                      @click="
                        selectProfile(prof.key === '__global__' ? '' : selectedProfileId === prof.key ? '' : prof.key)
                      "
                    >
                      <span class="truncate">{{
                        prof.key === '__global__' ? t('analytics.globalFallback') : prof.label
                      }}</span>
                      <span class="font-mono text-[11px] tabular-nums shrink-0">{{ prof.count }}</span>
                    </button>
                  </li>
                </ul>
              </div>
            </section>
          </div>
        </div>

        <!-- 3-Column Multi-Dimensional Breakdowns -->
        <div class="grid grid-cols-1 lg:grid-cols-3 gap-4 items-stretch">
          <AnalyticsBreakdownCard v-model="geoTab" :tabs="geoTabs" :title="t('analytics.geoCardTitle')" />
          <AnalyticsBreakdownCard v-model="clientTab" :tabs="clientTabs" :title="t('analytics.clientCardTitle')" />
          <AnalyticsBreakdownCard v-model="sourceTab" :tabs="sourceTabs" :title="t('analytics.sourceCardTitle')" />
        </div>

        <!-- Access Events Detail Table -->
        <section class="bezel-card overflow-hidden">
          <div class="bezel-card-tray-top">
            <div class="min-w-0">
              <h2 class="text-sm font-semibold text-fg">{{ t('analytics.recentTitle') }}</h2>
              <p class="mt-0.5 text-xs text-fg-muted">
                {{ t('analytics.recentSubtitle', { count: eventsTotal }) }}
              </p>
            </div>
            <span
              class="bezel-well inline-flex h-6 items-center px-2 text-xs font-mono font-medium text-fg-muted tabular-nums shrink-0"
              data-testid="analytics-events-total-badge"
            >
              {{ eventsTotal }}
            </span>
          </div>

          <div class="bezel-card-inner overflow-hidden">
            <div class="px-3.5 py-3 border-b border-line space-y-2.5">
              <div class="relative w-full">
                <Search
                  class="h-3.5 w-3.5 text-fg-subtle absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none"
                />
                <Input
                  size="sm"
                  v-model="searchQuery"
                  :placeholder="t('analytics.eventsSearchPlaceholder')"
                  class="pl-8 pr-7"
                  data-testid="analytics-events-search"
                />
                <button
                  v-if="searchQuery"
                  :aria-label="t('analytics.clearSearch')"
                  :title="t('analytics.clearSearch')"
                  class="absolute right-1.5 top-1/2 -translate-y-1/2 inline-flex h-5 w-5 items-center justify-center rounded-sm text-fg-muted hover:text-fg hover:bg-hover transition-colors cursor-pointer"
                  type="button"
                  @click="
                    searchQuery = '';
                    debouncedSearchQuery = '';
                  "
                >
                  <X class="h-3 w-3" />
                </button>
              </div>

              <div
                v-if="topRejectReasons.length > 0"
                class="flex flex-wrap items-center gap-1.5 text-xs"
                data-testid="analytics-reject-reasons-bar"
              >
                <span class="text-fg-subtle shrink-0">{{ t('analytics.topRejectReasons') }}:</span>
                <button
                  v-for="item in topRejectReasons"
                  :key="item.reason"
                  :class="
                    selectedRejectReason === item.reason
                      ? 'border-status-warning-border bg-status-warning-bg text-status-warning font-medium'
                      : 'border-line bg-card-well text-fg-muted hover:border-line-strong hover:text-fg'
                  "
                  class="h-7 inline-flex items-center gap-1.5 rounded-md border px-2.5 leading-snug transition-colors cursor-pointer"
                  type="button"
                  @click="toggleRejectReasonFilter(item.reason)"
                >
                  <span>{{ item.label }}</span>
                  <span class="font-mono tabular-nums opacity-80">{{ item.count }}</span>
                </button>
                <button
                  v-if="selectedRejectReason"
                  class="text-fg-subtle hover:text-fg underline cursor-pointer ml-1"
                  type="button"
                  @click="selectedRejectReason = ''"
                >
                  {{ t('analytics.clearReasonFilter') }}
                </button>
              </div>
            </div>

            <div v-if="recentEvents.length === 0" class="py-12 px-4 text-center text-xs text-fg-subtle">
              {{ t('analytics.recentEmpty') }}
            </div>

            <div v-else ref="eventsListRef" class="divide-y divide-line-subtle max-h-[55vh] overflow-y-auto">
              <div
                v-for="ev in recentEvents"
                :key="ev.id"
                class="px-4 sm:px-5 py-3.5 hover:bg-hover/50 transition-colors cursor-pointer"
                data-testid="analytics-event-row"
                @click="expandedEventId = expandedEventId === ev.id ? null : ev.id"
              >
                <div class="flex flex-wrap items-center justify-between gap-2">
                  <div class="flex flex-wrap items-center gap-2 min-w-0">
                    <span
                      :class="
                        ev.outcome === 'blocked' || (ev.outcome === 'allowed' && (ev.failCount ?? 0) > 0)
                          ? 'bg-status-warning-bg text-status-warning border-status-warning-border'
                          : ev.outcome === 'error'
                            ? 'bg-status-danger-bg text-status-danger border-status-danger-border'
                            : 'bg-status-success-bg text-status-success border-status-success-border'
                      "
                      class="inline-flex items-center rounded-sm border px-2 py-0.5 text-xs font-medium leading-snug shrink-0"
                    >
                      {{
                        ev.outcome === 'blocked'
                          ? t('logsCenter.access.statusBlocked')
                          : ev.outcome === 'error'
                            ? t('logsCenter.access.statusError')
                            : (ev.failCount ?? 0) > 0
                              ? t('logsCenter.access.statusPartial')
                              : t('logsCenter.access.statusSuccess')
                      }}
                    </span>
                    <span
                      v-if="ev.outcome === 'blocked' && ev.rejectReason"
                      class="inline-flex items-center rounded-sm border border-status-warning-border bg-status-warning-bg/70 px-2 py-0.5 text-xs font-medium leading-snug text-status-warning shrink-0"
                      data-testid="analytics-event-reject-reason"
                    >
                      {{ formatRejectReason(ev.rejectReason, t) }}
                    </span>
                    <span class="text-sm font-semibold text-fg truncate">
                      {{ ev.profileName || ev.profileId || t('analytics.globalFallback') }}
                    </span>
                    <span
                      v-if="ev.shareRemark || ev.shareId"
                      class="inline-flex items-center rounded-sm border border-sky-500/30 bg-sky-500/10 px-2 py-0.5 text-xs font-medium leading-snug text-sky-600 dark:text-sky-400 shrink-0"
                    >
                      {{ ev.shareRemark || ev.shareId }}
                    </span>
                  </div>

                  <div class="flex items-center gap-2 text-xs font-mono text-fg-subtle tabular-nums shrink-0">
                    <span>{{ formatTime(ev.tsMs) }}</span>
                    <ChevronDown
                      :class="{ 'rotate-180': expandedEventId === ev.id }"
                      class="h-3.5 w-3.5 transition-transform"
                    />
                  </div>
                </div>

                <div class="mt-2 flex flex-wrap items-center gap-1.5 text-[11px] text-fg-muted">
                  <span
                    v-if="ev.targetFormat"
                    class="inline-flex items-center rounded-sm border border-line bg-canvas/70 dark:bg-inset px-2 py-0.5 leading-snug font-mono"
                  >
                    {{ ev.targetFormat }}
                  </span>
                  <span
                    class="inline-flex items-center rounded-sm border border-line-subtle bg-canvas/70 dark:bg-inset px-2 py-0.5 leading-snug"
                  >
                    {{ formatLocationLabel(ev) }}
                  </span>
                  <span
                    v-if="ev.timezone"
                    class="inline-flex items-center rounded-sm border border-line-subtle bg-canvas/70 dark:bg-inset px-2 py-0.5 leading-snug font-mono text-fg-subtle"
                  >
                    {{ ev.timezone }}
                  </span>
                  <span
                    class="inline-flex items-center rounded-sm border border-line bg-canvas/70 dark:bg-inset px-2 py-0.5 leading-snug font-medium text-fg"
                  >
                    {{ ev.clientName || 'Unknown' }}
                  </span>
                  <span
                    v-if="ev.browserType"
                    class="inline-flex items-center rounded-sm border border-line-subtle bg-canvas/70 dark:bg-inset px-2 py-0.5 leading-snug"
                  >
                    {{ ev.browserType }}
                  </span>
                  <span
                    class="inline-flex items-center rounded-sm border border-line-subtle bg-canvas/70 dark:bg-inset px-2 py-0.5 leading-snug"
                  >
                    {{ ev.os }} · {{ ev.device }} ({{ ev.deviceType }})
                  </span>
                  <span
                    v-if="ev.refererHost"
                    class="inline-flex items-center rounded-sm border border-line-subtle bg-canvas/70 dark:bg-inset px-2 py-0.5 leading-snug"
                  >
                    {{ ev.refererHost }}
                  </span>
                  <span
                    v-if="ev.language"
                    class="inline-flex items-center rounded-sm border border-line-subtle bg-canvas/70 dark:bg-inset px-2 py-0.5 leading-snug font-mono"
                  >
                    {{ ev.language }}
                  </span>
                  <span
                    class="inline-flex items-center rounded-sm border border-line-subtle bg-canvas/70 dark:bg-inset px-2 py-0.5 leading-snug font-mono text-fg-subtle"
                  >
                    {{ ev.clientIp }}
                  </span>
                  <span
                    v-if="(ev.sourceCount ?? 0) > 0"
                    class="inline-flex h-5 items-center rounded-sm border border-line-subtle bg-canvas/70 dark:bg-inset px-2 leading-none tabular-nums"
                  >
                    {{ t('analytics.sourceSummary', { sources: ev.sourceCount ?? 0, success: ev.successCount ?? 0 }) }}
                  </span>
                  <span v-if="ev.nodeCount > 0" class="text-xs font-mono text-fg-subtle ml-0.5">{{
                    t('logsCenter.access.nodesCount', { count: ev.nodeCount })
                  }}</span>
                  <span v-if="ev.durationMs > 0" class="text-xs font-mono text-fg-subtle ml-0.5"
                    >{{ ev.durationMs }} ms</span
                  >
                </div>

                <div
                  v-if="expandedEventId === ev.id"
                  class="mt-2 rounded-md border border-line bg-canvas/80 dark:bg-inset p-2.5 font-mono text-[11px] text-fg-muted"
                  @click.stop
                >
                  <pre class="overflow-x-auto whitespace-pre-wrap break-all">{{ JSON.stringify(ev, null, 2) }}</pre>
                </div>
              </div>
            </div>
          </div>

          <PanelPagination
            v-if="eventsTotal > eventsPageSize"
            :current-page="eventsPage"
            :total-items="eventsTotal"
            :total-pages="eventsTotalPages"
            class="mt-1 border-0 bg-transparent p-0 shadow-none"
            show-total-items
            variant="panel"
            @change-page="handleEventsPageChange"
          />
        </section>
      </div>
    </template>
  </div>
</template>

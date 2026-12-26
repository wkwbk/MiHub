<script lang="ts">
import { defineAsyncPanel } from '@/utils/async-panel.js';

const loadAnalyticsPanel = () => import('@/components/analytics/DashboardAnalyticsPanel.vue');
const DashboardAnalyticsPanel = defineAsyncPanel(loadAnalyticsPanel, { skeleton: 'analytics' });
const loadLogsCenterView = () => import('@/views/LogsCenterView.vue');
const LogsCenterView = defineAsyncPanel(loadLogsCenterView, { skeleton: 'logs' });
</script>

<script lang="ts" setup>
import { computed, defineAsyncComponent, markRaw, onMounted, ref } from 'vue';
import { BarChart3, FileText, LayoutDashboard, Plus, RefreshCw, ScrollText, Upload, Wrench, X } from '@lucide/vue';
import { useDataStore } from '@/stores/useDataStore.js';
import { useAgentStore } from '@/stores/useAgentStore.js';
import { fetchAgentCerts, fetchAgentWorkers } from '@/lib/agent-api.js';
import type { ManagedCertInfo, WorkerInfo } from '@/components/agents/types.js';
import { useBulkImportLogic } from '@/composables/useBulkImportLogic.js';
import { useWorkspaceTabs } from '@/composables/useWorkspaceTabs.js';
import { storeToRefs } from 'pinia';
import WorkspaceTabsTopBar from '@/components/layout/WorkspaceTabsTopBar.vue';
import { Badge } from '@/components/ui/badge/index.js';
import { Button } from '@/components/ui/button/index.js';
import TabSkeleton from '@/components/ui/TabSkeleton.vue';
import RightPanel from '@/components/profiles/RightPanel.vue';
import { useSubscriptions } from '@/composables/useSubscriptions.js';
import { useRouter } from 'vue-router';
import { useProfiles } from '@/composables/useProfiles.js';
import { useManualNodes } from '@/composables/useManualNodes.js';
import { formatBytes } from '@/core/utils/format-utils.js';
import StatCards from '@/components/dashboard/StatCards.vue';
import {
  addDismissedHealthItem,
  filterDismissedHealthItems,
  isHealthItemDismissed,
  normalizeDismissedHealthItemIds,
} from '@/utils/health-item-dismissal.js';
import { getDashboardHealthItems, resolveHealthItemCopy, shouldShowFullGuide } from '@/utils/dashboard-health.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { useI18n } from '@/i18n/index.js';
import { prefetchLoader } from '@/utils/prefetch.js';
import { useLazyModals } from '@/composables/useLazyModal.js';
import { DASHBOARD_ACTIVE_TAB_STORAGE_KEY } from '@/utils/workspace-tab-memory.js';

const loadImportModal = () => import('@/components/modals/ImportModal.vue');
const loadProfileModal = () => import('@/components/modals/ProfileModal.vue');
const loadLogModal = () => import('@/components/modals/LogModal.vue');
const loadQRCodeModal = () => import('@/components/modals/QRCodeModal.vue');

const { t } = useI18n();
const { showToast } = useToastStore();

const dataStore = useDataStore();
const agentStore = useAgentStore();
const { settings, profiles, activeProfiles, isLoading, isRefreshing, lastUpdated } = storeToRefs(dataStore);
const agentManagedCerts = ref<ManagedCertInfo[]>([]);
const dashboardWorkers = ref<WorkerInfo[]>([]);

async function loadAgentHealthSnapshot(force = false) {
  const shouldFetchWorkers = force || (!agentStore.hasLoaded && dashboardWorkers.value.length === 0);
  try {
    const [wkRes, certRes] = await Promise.all([
      shouldFetchWorkers
        ? Promise.resolve(fetchAgentWorkers<{ success?: boolean; workers?: WorkerInfo[] }>()).catch(() => null)
        : Promise.resolve(null),
      Promise.resolve(fetchAgentCerts<{ success?: boolean; certs?: ManagedCertInfo[] }>()).catch(() => null),
    ]);
    if (wkRes && Array.isArray(wkRes.workers)) {
      dashboardWorkers.value = wkRes.workers;
    }
    if (certRes && Array.isArray(certRes.certs)) {
      agentManagedCerts.value = certRes.certs;
    }
  } catch {
    // Agent Hub may be unconfigured or disabled; fail silently on dashboard
  }
}

onMounted(() => {
  void loadAgentHealthSnapshot();
});

const handleManualRefresh = async () => {
  const ok = await dataStore.fetchData(true);
  void loadAgentHealthSnapshot(true);
  if (ok) {
    showToast(t('store.dataRefreshed'), 'success');
  }
};

const {
  totalRemainingTraffic: trafficVal,
  enabledSubscriptionsCount,
  subscriptions,
  addSubscriptionsFromBulk,
} = useSubscriptions();

const { manualNodes, addNodesFromBulk, batchRenameNodes } = useManualNodes();

const router = useRouter();
type DashboardTab = 'overview' | 'analytics' | 'logs';

const dashboardTabs = computed(() => [
  { id: 'overview' as const, labelKey: 'dashboard.tabs.overview', icon: markRaw(LayoutDashboard) },
  { id: 'analytics' as const, labelKey: 'dashboard.tabs.analytics', icon: markRaw(BarChart3) },
  { id: 'logs' as const, labelKey: 'dashboard.tabs.logs', icon: markRaw(ScrollText) },
]);

const { activeTab, setTabsWrapperRef, handleTabChange, prefetchTab } = useWorkspaceTabs<DashboardTab>({
  tabs: ['overview', 'analytics', 'logs'],
  defaultTab: 'overview',
  storageKey: DASHBOARD_ACTIVE_TAB_STORAGE_KEY,
  loaders: {
    analytics: loadAnalyticsPanel,
    logs: loadLogsCenterView,
  },
  clearQueryKeysOnSwitch: (tab) => (tab === 'analytics' ? [] : ['profileId']),
});

const formattedTotalRemainingTraffic = computed(() => formatBytes(trafficVal.value));

const totalNodesCount = computed(() => {
  return (subscriptions.value || []).reduce((acc, sub) => acc + (sub.nodeCount || 0), 0);
});

const subscriptionsCount = computed(() => (subscriptions.value || []).length);
const manualNodesCount = computed(() => (manualNodes.value || []).length);
const enabledManualNodesCount = computed(() => (manualNodes.value || []).filter((node) => node.enabled).length);
const activeProfilesCount = computed(() => (activeProfiles.value || []).length);

const lastUpdatedTime = computed(() => {
  if (!lastUpdated.value) return t('dashboard.never');
  return new Date(lastUpdated.value).toLocaleString();
});

const trafficStats = computed(() => {
  let totalUsed = 0;
  let totalMax = 0;
  (subscriptions.value || []).forEach((sub) => {
    if (sub.excludeTraffic) return;
    if (sub.userInfo) {
      totalUsed += (sub.userInfo.upload || 0) + (sub.userInfo.download || 0);
      totalMax += sub.userInfo.total || 0;
    }
  });
  const percentage = totalMax > 0 ? Math.min(100, (totalUsed / totalMax) * 100).toFixed(1) : 0;
  return {
    used: formatBytes(totalUsed),
    total: formatBytes(totalMax),
    percentage,
  };
});

// 已忽略的待处理项，直接派生自设置（settings.dismissedHealthItems）。
// 放在设置里而不是 localStorage，是为了跨设备同步。
// 用 computed 而不是本地 ref 镜像：保存成功后 settings 更新，列表自动重算。
const dismissedHealthItemIds = computed(() => normalizeDismissedHealthItemIds(settings.value?.dismissedHealthItems));

const backupFailedTargets = computed(() => {
  const out: string[] = [];
  const wd = settings.value?.webdavBackup as { enabled?: boolean; lastBackupStatus?: string } | undefined;
  if (wd?.enabled && wd?.lastBackupStatus === 'failed') {
    out.push('WebDAV');
  }
  const r2 = settings.value?.r2Backup as { enabled?: boolean; lastBackupStatus?: string } | undefined;
  if (r2?.enabled && r2?.lastBackupStatus === 'failed') {
    out.push('Cloudflare R2');
  }
  return out;
});

const allHealthItems = computed(() =>
  getDashboardHealthItems({
    subscriptions: subscriptions.value || [],
    profiles: profiles.value || [],
    settings: settings.value || {},
    totalNodesCount: totalNodesCount.value,
    workers: agentStore.hasLoaded ? agentStore.workers : dashboardWorkers.value,
    managedCerts: agentManagedCerts.value || [],
    backupFailedTargets: backupFailedTargets.value,
  }).map((item) => resolveHealthItemCopy(item, t)),
);

const dashboardHealthItems = computed(() =>
  filterDismissedHealthItems(allHealthItems.value, dismissedHealthItemIds.value),
);

const dismissedHealthItemsCount = computed(() => allHealthItems.value.length - dashboardHealthItems.value.length);

const hasHealthItems = computed(() => dashboardHealthItems.value.length > 0);

const HEALTH_ITEMS_COLLAPSED_COUNT = 4;
const showAllHealthItems = ref(false);
const visibleHealthItems = computed(() =>
  showAllHealthItems.value
    ? dashboardHealthItems.value
    : dashboardHealthItems.value.slice(0, HEALTH_ITEMS_COLLAPSED_COUNT),
);
const hiddenHealthItemsCount = computed(() =>
  Math.max(0, dashboardHealthItems.value.length - visibleHealthItems.value.length),
);

const showFullGuide = computed(() =>
  (shouldShowFullGuide as (input: Record<string, unknown>) => boolean)({
    subscriptions: subscriptions.value || [],
    profiles: profiles.value || [],
  }),
);

const readinessText = computed(() => {
  if (subscriptionsCount.value === 0) return t('dashboard.readiness.waitingForSubscriptions');
  if (activeProfilesCount.value === 0) return t('dashboard.readiness.waitingForProfiles');
  if (totalNodesCount.value === 0) return t('dashboard.readiness.needsRefresh');
  if (hasHealthItems.value) return t('dashboard.readiness.hasPendingItems');
  return t('dashboard.readiness.ready');
});

const readinessToneClass = computed(() => {
  return 'bg-transparent text-fg-muted border-line';
});

const readinessDotClass = computed(() => {
  if (!hasHealthItems.value && totalNodesCount.value > 0) {
    return 'bg-emerald-500';
  }
  return 'bg-amber-500';
});

const healthToneClasses: Record<string, string> = {
  danger: 'bg-transparent text-fg',
  warning: 'bg-transparent text-fg',
  info: 'bg-transparent text-fg',
};

const healthDotClasses: Record<string, string> = {
  danger: 'bg-red-500',
  warning: 'bg-amber-500',
  info: 'bg-sky-500',
};

const handleStatNavigate = (path: string, query: Record<string, string> = {}) => {
  router.push({ path, query });
};

const { showModal: showBulkImportModal, handleBulkImport } = useBulkImportLogic({
  addSubscriptionsFromBulk,
  addNodesFromBulk,
  batchRenameNodes,
});

const openBulkImportModal = () => {
  showBulkImportModal.value = true;
};

const ImportModal = defineAsyncComponent(loadImportModal);

const {
  handleAddProfile,
  handleSaveProfile,
  reloadProfileFromConflict,
  handleForceSaveProfile,
  editingProfile,
  isNewProfile,
  isSavingProfile,
  profileConflict,
  showProfileModal,
} = useProfiles();

const ProfileModal = defineAsyncComponent(loadProfileModal);

const showLogModal = ref(false);
const LogModal = defineAsyncComponent(loadLogModal);

//
// error card links to the filtered list AND offers "打开日志"), and reading
const handleHealthAction = (item: { actionRoute?: string; actionQuery?: Record<string, string> }) => {
  if (item.actionRoute) {
    router.push({ path: item.actionRoute, query: item.actionQuery || {} });
  }
};

const handleHealthSecondaryAction = (item: { action?: string }) => {
  if (item.action === 'openLog') {
    showLogModal.value = true;
  }
};

// 隐藏某个待处理项只是记一条偏好，底层问题不动，所以「全部恢复」能把它放回来。
// 这份偏好现在存在设置里并同步到服务端（跨设备生效），
// 写入失败必须明确告知用户，否则表现为「点了没反应」且没有任何提示。
// silent=true：忽略某个待处理项不该弹「设置已更新」，失败文案也用下面更贴切的两句。
// preferencesOnly=true：这个字段不影响节点处理，让服务端跳过清缓存与 TG 通知。
const persistDismissedHealthItems = async (ids: string[]) => {
  try {
    await dataStore.saveSettings({ dismissedHealthItems: ids }, { silent: true, preferencesOnly: true });
    return true;
  } catch {
    // saveSettings 已在控制台留下原因，这里只负责给用户一句能看懂的提示
    return false;
  }
};

const isUpdatingHealthDismissal = ref(false);

const dismissHealthItemById = async (id: string) => {
  if (isUpdatingHealthDismissal.value) return;
  const current = dismissedHealthItemIds.value;
  // 已经忽略过就不必再往返一次服务端
  if (isHealthItemDismissed(current, id)) return;
  isUpdatingHealthDismissal.value = true;
  try {
    const persisted = await persistDismissedHealthItems(addDismissedHealthItem(current, id));
    if (!persisted) {
      showToast(t('dashboard.health.dismissFailed'), 'error');
    }
  } finally {
    isUpdatingHealthDismissal.value = false;
  }
};

const restoreDismissedHealthItems = async () => {
  if (isUpdatingHealthDismissal.value || dismissedHealthItemIds.value.length === 0) return;
  isUpdatingHealthDismissal.value = true;
  try {
    const persisted = await persistDismissedHealthItems([]);
    if (!persisted) {
      showToast(t('dashboard.health.restoreFailed'), 'error');
    }
  } finally {
    isUpdatingHealthDismissal.value = false;
  }
};

const QRCodeModal = defineAsyncComponent(loadQRCodeModal);
const showQRCodeModal = ref(false);
const qrCodeUrl = ref('');
const qrCodeTitle = ref('');

const handleQRCode = (url: string, title: string) => {
  qrCodeUrl.value = url;
  qrCodeTitle.value = title;
  showQRCodeModal.value = true;
};

const lazyModals = useLazyModals({
  bulkImport: showBulkImportModal,
  profile: showProfileModal,
  log: showLogModal,
  qr: showQRCodeModal,
});
</script>

<template>
  <div class="w-full">
    <WorkspaceTabsTopBar
      :active-tab="activeTab"
      :nav-label="t('dashboard.navLabel')"
      :on-prefetch-tab="prefetchTab"
      :on-tab-change="handleTabChange"
      :set-tabs-wrapper-ref="setTabsWrapperRef"
      :tabs="dashboardTabs"
      test-id-prefix="dashboard"
    />

    <div class="app-page-container app-page-top">
      <Transition mode="out-in" name="tab-fade">
        <DashboardAnalyticsPanel v-if="activeTab === 'analytics'" key="analytics" />
        <LogsCenterView v-else-if="activeTab === 'logs'" key="logs" />
        <div v-else key="overview" class="space-y-4 text-fg">
          <div v-if="isLoading">
            <TabSkeleton :label="t('common.loading')" data-testid="dashboard-initial-loading" variant="overview" />
          </div>

          <template v-else>
            <section class="bezel-card relative overflow-hidden">
              <div class="bezel-card-inner p-4 sm:p-5">
                <div class="flex flex-col lg:flex-row justify-between items-start lg:items-center gap-4">
                  <div class="min-w-0">
                    <div class="flex flex-wrap items-center gap-2.5">
                      <h1 class="text-xl sm:text-2xl font-semibold tracking-tight text-fg">
                        {{ t('dashboard.title') }}
                      </h1>
                      <span
                        :class="readinessToneClass"
                        class="inline-flex items-center gap-2 rounded-md border px-2.5 py-1 text-xs font-medium"
                      >
                        <span :class="readinessDotClass" class="h-1.5 w-1.5 rounded-full shrink-0"></span>
                        {{ readinessText }}
                      </span>
                    </div>
                    <p class="mt-2 text-xs sm:text-sm text-fg-muted">
                      {{ t('dashboard.subtitle') }}
                    </p>
                  </div>

                  <div class="flex flex-wrap items-center gap-2 w-full lg:w-auto lg:shrink-0">
                    <Button
                      class="min-h-10 h-auto px-3.5 py-2 text-xs sm:text-sm shrink-0"
                      type="button"
                      variant="secondary"
                      @click="showLogModal = true"
                      @focus="prefetchLoader(loadLogModal)"
                      @mouseenter="prefetchLoader(loadLogModal)"
                    >
                      <FileText class="h-4 w-4 shrink-0" stroke-width="1.5" />
                      {{ t('dashboard.actions.viewLog') }}
                    </Button>
                    <Button
                      class="min-h-10 h-auto px-3.5 py-2 text-xs sm:text-sm shrink-0"
                      type="button"
                      variant="secondary"
                      @click="openBulkImportModal"
                      @focus="prefetchLoader(loadImportModal)"
                      @mouseenter="prefetchLoader(loadImportModal)"
                    >
                      <Upload class="h-4 w-4 shrink-0" stroke-width="1.5" />
                      {{ t('dashboard.actions.bulkImport') }}
                    </Button>
                    <Button
                      class="min-h-10 h-auto px-3.5 py-2 text-xs sm:text-sm shrink-0"
                      type="button"
                      variant="default"
                      @click="handleAddProfile"
                      @focus="prefetchLoader(loadProfileModal)"
                      @mouseenter="prefetchLoader(loadProfileModal)"
                    >
                      <Plus class="h-4 w-4 shrink-0" stroke-width="2" />
                      {{ t('dashboard.actions.addProfile') }}
                    </Button>
                  </div>
                </div>
              </div>
              <div class="bezel-card-tray">
                <span class="inline-flex items-center gap-1.5 text-xs text-fg-muted">
                  <span>{{ t('dashboard.lastUpdate') }}:</span>
                  <span class="font-mono text-fg-muted">{{ lastUpdatedTime }}</span>
                </span>
                <button
                  :aria-label="t('actions.syncData')"
                  :disabled="isRefreshing"
                  :title="t('actions.syncData')"
                  class="inline-flex h-6 items-center gap-1 rounded-sm px-2 text-xs text-fg-muted hover:bg-hover hover:text-fg transition-colors disabled:opacity-50 disabled:cursor-not-allowed cursor-pointer"
                  data-testid="dashboard-refresh-btn"
                  type="button"
                  @click="handleManualRefresh"
                >
                  <RefreshCw :class="isRefreshing ? 'animate-spin' : ''" class="h-3.5 w-3.5" />
                </button>
              </div>
            </section>

            <StatCards
              :active-profiles-count="activeProfilesCount"
              :active-subscriptions-count="enabledSubscriptionsCount"
              :enabled-manual-nodes-count="enabledManualNodesCount"
              :formatted-total-remaining-traffic="formattedTotalRemainingTraffic"
              :manual-nodes-count="manualNodesCount"
              :subscriptions-count="subscriptionsCount"
              :total-nodes-count="totalNodesCount"
              :traffic-stats="trafficStats"
              @navigate="handleStatNavigate"
            />

            <div class="grid grid-cols-1 lg:grid-cols-3 gap-4">
              <div class="lg:col-span-2 space-y-4">
                <section class="bezel-card">
                  <div class="bezel-card-tray-top flex-wrap">
                    <div class="min-w-0">
                      <h3 class="text-sm font-semibold text-fg flex items-center gap-2">
                        <span
                          :class="hasHealthItems ? 'bg-amber-500' : 'bg-emerald-500'"
                          class="h-1.5 w-1.5 rounded-full shrink-0"
                        ></span>
                        {{ t('dashboard.health.title') }}
                      </h3>
                      <p class="mt-0.5 text-xs text-fg-muted">
                        {{ t('dashboard.health.subtitle') }}
                      </p>
                    </div>
                    <Badge class="px-2" size="sm" variant="default">
                      {{
                        t('dashboard.health.itemsCount', {
                          count: dashboardHealthItems.length,
                        })
                      }}
                    </Badge>
                  </div>

                  <div class="bezel-card-inner overflow-hidden">
                    <div v-if="hasHealthItems" class="divide-y divide-line-subtle">
                      <div
                        v-for="item in visibleHealthItems"
                        :key="item.id"
                        :class="healthToneClasses[item.tone] || healthToneClasses.info"
                        class="flex flex-col sm:flex-row sm:items-center justify-between gap-3 px-4 py-3.5 font-mono"
                      >
                        <div class="flex gap-3 min-w-0 font-sans">
                          <span
                            :class="healthDotClasses[item.tone] || healthDotClasses.info"
                            class="mt-2 h-1.5 w-1.5 shrink-0 rounded-full"
                          ></span>
                          <div class="min-w-0">
                            <p class="text-sm font-medium text-fg font-mono">
                              {{ item.title }}
                            </p>
                            <p class="mt-0.5 text-xs sm:text-sm text-fg-muted">
                              {{ item.description }}
                            </p>
                          </div>
                        </div>
                        <div class="flex shrink-0 flex-wrap items-center gap-2 font-sans pl-4 sm:pl-0">
                          <button
                            v-if="item.actionLabel"
                            class="h-8 inline-flex items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong bg-active text-fg px-3 text-xs font-semibold hover:bg-hover transition-colors shadow-none"
                            type="button"
                            @click="handleHealthAction(item)"
                          >
                            <Wrench class="h-3.5 w-3.5 shrink-0" stroke-width="1.75" />
                            {{ item.actionLabel }}
                          </button>
                          <button
                            v-if="item.secondaryActionLabel"
                            class="h-8 inline-flex items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-transparent text-fg-muted px-3 text-xs font-medium hover:bg-hover hover:text-fg hover:border-line-strong transition-colors shadow-none"
                            type="button"
                            @click="handleHealthSecondaryAction(item)"
                          >
                            {{ item.secondaryActionLabel }}
                          </button>
                          <button
                            :aria-label="t('dashboard.health.dismissItem')"
                            :disabled="isUpdatingHealthDismissal"
                            :title="t('dashboard.health.dismissItem')"
                            class="h-8 inline-flex items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-transparent text-fg-muted px-3 text-xs font-medium hover:bg-hover hover:text-fg hover:border-line-strong transition-colors shadow-none disabled:opacity-50 disabled:cursor-not-allowed"
                            data-testid="health-item-dismiss"
                            type="button"
                            @click="dismissHealthItemById(item.id)"
                          >
                            <X class="h-3.5 w-3.5 shrink-0" stroke-width="1.75" />
                            {{ t('dashboard.health.dismiss') }}
                          </button>
                        </div>
                      </div>
                      <div v-if="hiddenHealthItemsCount > 0 || showAllHealthItems" class="px-4 py-3">
                        <button
                          class="h-8 inline-flex items-center justify-center rounded-md border border-line bg-transparent px-3 text-xs font-mono font-medium text-fg-muted hover:bg-hover hover:text-fg transition-colors shadow-none"
                          type="button"
                          @click="showAllHealthItems = !showAllHealthItems"
                        >
                          {{
                            showAllHealthItems
                              ? t('dashboard.health.showLess')
                              : t('dashboard.health.showMore', {
                                  count: hiddenHealthItemsCount,
                                })
                          }}
                        </button>
                      </div>
                    </div>
                    <div v-else class="p-4 text-fg flex items-start gap-3">
                      <span class="mt-1.5 h-1.5 w-1.5 rounded-full bg-emerald-500 shrink-0"></span>
                      <div>
                        <p class="text-sm font-medium text-fg">
                          {{ t('dashboard.health.allGood') }}
                        </p>
                        <p class="mt-1 text-xs sm:text-sm text-fg-muted">
                          {{ t('dashboard.health.allGoodDesc') }}
                        </p>
                      </div>
                    </div>
                  </div>

                  <div v-if="dismissedHealthItemsCount > 0" class="bezel-card-tray">
                    <button
                      :disabled="isUpdatingHealthDismissal"
                      class="text-xs font-mono font-medium text-fg-muted underline decoration-line-strong underline-offset-4 hover:text-fg transition-colors disabled:opacity-50 disabled:cursor-not-allowed"
                      data-testid="health-items-restore"
                      type="button"
                      @click="restoreDismissedHealthItems"
                    >
                      {{
                        t('dashboard.health.restoreDismissed', {
                          count: dismissedHealthItemsCount,
                        })
                      }}
                    </button>
                  </div>
                </section>

                <section v-if="showFullGuide" class="bezel-card">
                  <div class="bezel-card-tray-top">
                    <h3 class="text-sm font-semibold text-fg flex items-center gap-2">
                      <span class="h-1.5 w-1.5 rounded-full bg-fg-subtle shrink-0"></span>
                      {{ t('dashboard.guide.title') }}
                    </h3>
                  </div>
                  <div
                    class="bezel-card-inner grid md:grid-cols-2 divide-y md:divide-y-0 md:divide-x divide-line-subtle overflow-hidden md:[&>*:nth-child(n+3)]:border-t md:[&>*:nth-child(n+3)]:border-line-subtle"
                  >
                    <div class="p-4 bg-transparent">
                      <h4 class="text-sm font-mono font-medium text-fg mb-1.5">
                        {{ t('dashboard.guide.step1Title') }}
                      </h4>
                      <p class="text-xs sm:text-sm text-fg-muted">
                        {{ t('dashboard.guide.step1Desc') }}
                      </p>
                    </div>
                    <div class="p-4 bg-transparent">
                      <h4 class="text-sm font-mono font-medium text-fg mb-1.5">
                        {{ t('dashboard.guide.step2Title') }}
                      </h4>
                      <p class="text-xs sm:text-sm text-fg-muted">
                        {{ t('dashboard.guide.step2Desc') }}
                      </p>
                    </div>
                    <div class="p-4 bg-transparent">
                      <h4 class="text-sm font-mono font-medium text-fg mb-1.5">
                        {{ t('dashboard.guide.step3Title') }}
                      </h4>
                      <p class="text-xs sm:text-sm text-fg-muted">
                        {{ t('dashboard.guide.step3Desc') }}
                      </p>
                    </div>
                    <div class="p-4 bg-transparent">
                      <h4 class="text-sm font-mono font-medium text-fg mb-1.5">
                        {{ t('dashboard.guide.step4Title') }}
                      </h4>
                      <p class="text-xs sm:text-sm text-fg-muted">
                        {{ t('dashboard.guide.step4Desc') }}
                      </p>
                    </div>
                  </div>
                </section>
              </div>

              <div class="lg:col-span-1">
                <RightPanel :config="settings" :profiles="profiles" @qrcode="handleQRCode" />
              </div>
            </div>

            <ImportModal
              v-if="lazyModals.bulkImport"
              :batch-rename-nodes="batchRenameNodes"
              :show="showBulkImportModal"
              mode="bulk"
              @import="(txt, tag) => handleBulkImport(txt, tag)"
              @update:show="showBulkImportModal = $event"
              @files-imported="(nodes, group) => addNodesFromBulk(nodes, group)"
            />

            <ProfileModal
              v-if="lazyModals.profile"
              v-model:show="showProfileModal"
              :all-manual-nodes="manualNodes"
              :all-subscriptions="subscriptions"
              :conflict="profileConflict"
              :is-new="isNewProfile"
              :is-saving="isSavingProfile"
              :profile="editingProfile"
              @save="handleSaveProfile"
              @force-save-conflict="handleForceSaveProfile"
              @reload-conflict="reloadProfileFromConflict"
            />

            <LogModal v-if="lazyModals.log" :show="showLogModal" @update:show="showLogModal = $event" />

            <QRCodeModal v-if="lazyModals.qr" v-model:show="showQRCodeModal" :title="qrCodeTitle" :url="qrCodeUrl" />
          </template>
        </div>
      </Transition>
    </div>
  </div>
</template>

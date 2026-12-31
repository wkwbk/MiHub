<script lang="ts">
import { defineAsyncPanel } from '@/utils/async-panel.js';

const loadHostDetailPanel = () => import('@/components/agents/HostDetailPanel.vue');
const loadInboundListTab = () => import('@/components/agents/InboundListTab.vue');
const loadUsersListTab = () => import('@/components/agents/UsersListTab.vue');
const loadDomainsCertsTab = () => import('@/components/agents/DomainsCertsTab.vue');
const loadHostOverridesTab = () => import('@/components/agents/HostOverridesTab.vue');
const loadGlobalOutboundsTab = () => import('@/components/agents/GlobalOutboundsTab.vue');
const loadRoutingProfilesTab = () => import('@/components/agents/RoutingProfilesTab.vue');
const loadBalancersPanel = () => import('@/components/agents/BalancersPanel.vue');

const HostDetailPanel = defineAsyncPanel(loadHostDetailPanel, { skeleton: 'overview' });
const InboundListTab = defineAsyncPanel(loadInboundListTab, { skeleton: 'table' });
const UsersListTab = defineAsyncPanel(loadUsersListTab, { skeleton: 'table' });
const HostOverridesTab = defineAsyncPanel(loadHostOverridesTab, { skeleton: 'table' });
const GlobalOutboundsTab = defineAsyncPanel(loadGlobalOutboundsTab, { skeleton: 'table' });
const RoutingProfilesTab = defineAsyncPanel(loadRoutingProfilesTab, { skeleton: 'table' });
const BalancersPanel = defineAsyncPanel(loadBalancersPanel, { skeleton: 'table' });
const DomainsCertsTab = defineAsyncPanel(loadDomainsCertsTab, { skeleton: 'table' });
</script>

<script lang="ts" setup>
import { computed, defineAsyncComponent, nextTick, onMounted, onUnmounted, ref, watch, type Component } from 'vue';
import { storeToRefs } from 'pinia';
import { useRouter } from 'vue-router';
import {
  ArrowLeft,
  Check,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  Cloud,
  GitFork,
  Globe2,
  Layers,
  Loader2,
  Network,
  RefreshCw,
  Route,
  Server,
  ShieldCheck,
  Users,
  Wifi,
  WifiOff,
} from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu/index.js';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover/index.js';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip/index.js';
import CountryFlag from '@/components/shared/CountryFlag.vue';
import WorkspaceTopBar from '@/components/layout/WorkspaceTopBar.vue';
import HostSidebar from '@/components/agents/HostSidebar.vue';
import { HIDE_IP_STORAGE_KEY } from '@/components/agents/constants.js';
import {
  AGENT_TAB_DOMAINS,
  HOST_DETAIL_DOMAINS,
  useAgentHubData,
  type AgentRefreshDomain,
} from '@/composables/useAgentHubData.js';
import { useAgentHubActions } from '@/composables/useAgentHubActions.js';
import { useAgentHubModals } from '@/composables/useAgentHubModals.js';
import { useLiveStreamIndicator } from '@/composables/useLiveStreamIndicator.js';
import { useWorkspaceTabs } from '@/composables/useWorkspaceTabs.js';
import { scrollPrimaryContainerToTop, scrollPrimaryContainerToTopIfScrolled } from '@/utils/desktop.js';
import { prefetchLoader, scheduleIdlePrefetch, type PrefetchLoader } from '@/utils/prefetch.js';
import { writeRawPreference, readRawPreference, writeSessionPreference } from '@/utils/local-preference.js';
import { AGENT_HUB_ACTIVE_TAB_STORAGE_KEY } from '@/utils/workspace-tab-memory.js';
import { useAgentStore, type AgentMainTab } from '@/stores/useAgentStore.js';
import { useToastStore } from '@/stores/useToastStore.js';
import type { OutboundSpec, WorkerInfo } from '@/core/agent-types.js';

const toastStore = useToastStore();
const agentStore = useAgentStore();
const { t } = useI18n();

const loadQRCodeModal = () => import('@/components/modals/QRCodeModal.vue');
const loadInboundEditorModal = () => import('@/components/agents/modals/InboundEditorModal.vue');
const loadInboundTemplateModal = () => import('@/components/agents/modals/InboundTemplateModal.vue');
const loadHostOverrideModal = () => import('@/components/agents/modals/HostOverrideModal.vue');
const loadGlobalOutboundModal = () => import('@/components/agents/modals/GlobalOutboundModal.vue');
const loadRoutingProfileEditorModal = () => import('@/components/agents/modals/RoutingProfileEditorModal.vue');
const loadBalancerEditorModal = () => import('@/components/agents/modals/BalancerEditorModal.vue');
const loadOnboardHostModal = () => import('@/components/agents/modals/OnboardHostModal.vue');
const loadHostTagsModal = () => import('@/components/agents/modals/HostTagsModal.vue');
const loadWorkerLogsModal = () => import('@/components/agents/modals/WorkerLogsModal.vue');
const loadMasterOpsModals = () => import('@/components/agents/modals/MasterOpsModals.vue');
const loadDeleteWorkerModal = () => import('@/components/agents/modals/DeleteWorkerModal.vue');
const loadQuickBindDnsModal = () => import('@/components/agents/modals/QuickBindDnsModal.vue');
const loadAgentUserEditorModal = () => import('@/components/agents/modals/AgentUserEditorModal.vue');
const loadAgentUserLinksModal = () => import('@/components/agents/modals/AgentUserLinksModal.vue');
const loadAgentUserTrafficModal = () => import('@/components/agents/modals/AgentUserTrafficModal.vue');

const QRCodeModal = defineAsyncComponent(loadQRCodeModal);
const InboundEditorModal = defineAsyncComponent(loadInboundEditorModal);
const InboundTemplateModal = defineAsyncComponent(loadInboundTemplateModal);
const HostOverrideModal = defineAsyncComponent(loadHostOverrideModal);
const GlobalOutboundModal = defineAsyncComponent(loadGlobalOutboundModal);
const RoutingProfileEditorModal = defineAsyncComponent(loadRoutingProfileEditorModal);
const BalancerEditorModal = defineAsyncComponent(loadBalancerEditorModal);
const OnboardHostModal = defineAsyncComponent(loadOnboardHostModal);
const HostTagsModal = defineAsyncComponent(loadHostTagsModal);
const WorkerLogsModal = defineAsyncComponent(loadWorkerLogsModal);
const MasterOpsModals = defineAsyncComponent(loadMasterOpsModals);
const DeleteWorkerModal = defineAsyncComponent(loadDeleteWorkerModal);
const QuickBindDnsModal = defineAsyncComponent(loadQuickBindDnsModal);
const AgentUserEditorModal = defineAsyncComponent(loadAgentUserEditorModal);
const AgentUserLinksModal = defineAsyncComponent(loadAgentUserLinksModal);
const AgentUserTrafficModal = defineAsyncComponent(loadAgentUserTrafficModal);

const MAIN_TAB_PREFETCH_LOADERS: Partial<Record<AgentMainTab, PrefetchLoader>> = {
  inbounds: loadInboundListTab,
  users: loadUsersListTab,
  endpoints: loadHostOverridesTab,
  outbounds: loadGlobalOutboundsTab,
  routing: loadRoutingProfilesTab,
  balancers: loadBalancersPanel,
  certs: loadDomainsCertsTab,
  dns: loadDomainsCertsTab,
};
const {
  endpoint,
  workerToken,
  hasToken,
  githubProxy,
  configLoaded,
  loadingData,
  isRevalidating,
  hasLoaded: initialLoaded,
  health,
  workers,
  workersLoaded,
  workerTags,
  selectedWorkerId,
  hostDetailOpen,
  activeMainTab,
  inbounds,
  users: agentUsers,
  hostOverrides,
  globalOutbounds,
  routingProfiles,
  balancers,
  observatory,
  outboundsByWorker,
  liveEnabled,
  streamStatus,
  isPageVisible,
  resourcesDirty,
} = storeToRefs(agentStore);

const { indicator: streamIndicator } = useLiveStreamIndicator(liveEnabled, streamStatus, { isPageVisible });

const router = useRouter();

const orderedWorkerIds = ref<string[]>([]);
const {
  setTabsWrapperRef: setMainTabsWrapperRef,
  canScrollLeft: tabsCanScrollLeft,
  canScrollRight: tabsCanScrollRight,
  updateScrollHints: updateTabsScrollHints,
  syncTabToRoute: syncMainTabToRoute,
} = useWorkspaceTabs<AgentMainTab>({
  tabs: ['hosts', 'inbounds', 'users', 'endpoints', 'outbounds', 'routing', 'balancers', 'certs', 'dns'],
  defaultTab: 'hosts',
  storageKey: AGENT_HUB_ACTIVE_TAB_STORAGE_KEY,
  activeTabRef: activeMainTab,
});
const inboundFilterWorkerId = ref('');

const mainTabs = computed<Array<{ id: AgentMainTab; label: string; icon: Component }>>(() => [
  { id: 'hosts', label: t('agents.hub.tabHosts'), icon: Server },
  { id: 'inbounds', label: t('agents.hub.tabInbounds'), icon: Layers },
  { id: 'users', label: t('agents.hub.tabUsers'), icon: Users },
  { id: 'endpoints', label: t('agents.hub.tabEndpoints'), icon: Network },
  { id: 'outbounds', label: t('agents.hub.tabOutbounds'), icon: Globe2 },
  { id: 'routing', label: t('agents.hub.tabRouting'), icon: Route },
  { id: 'balancers', label: t('agents.hub.tabBalancers'), icon: GitFork },
  { id: 'certs', label: t('agents.hub.tabCerts'), icon: ShieldCheck },
  { id: 'dns', label: t('agents.hub.tabDns'), icon: Cloud },
]);

const domainsTabRef = ref<{ refresh: () => Promise<void>; refreshDnsRecords?: () => Promise<void> } | null>(null);

const selectedWorker = computed(
  () => workers.value.find((w) => w.id === selectedWorkerId.value) || workers.value[0] || null,
);

const {
  masterPopoverOpen,
  onboardModalOpen,
  editingDialWorker,
  hostTagsModalOpen,
  inboundModalOpen,
  editingInbound,
  cloningInbound,
  templateModalOpen,
  templateDefaultWorkerIds,
  hostOverrideModalOpen,
  editingHostOverride,
  globalOutboundModalOpen,
  editingGlobalOutbound,
  routingProfileModalOpen,
  editingRoutingProfile,
  cloningRoutingProfile,
  balancerModalOpen,
  editingBalancer,
  configPreviewModalOpen,
  configPreviewWorker,
  upgradeModalOpen,
  upgradeTargetWorker,
  logsModalOpen,
  logsModalWorker,
  qrModalOpen,
  qrModalUrl,
  qrModalTitle,
  deleteWorkerModalOpen,
  deleteTargetWorker,
  quickBindModalOpen,
  quickBindTargetWorkerId,
  agentUserModalOpen,
  editingAgentUser,
  agentUserLinksModalOpen,
  linksTargetAgentUser,
  agentUserTrafficModalOpen,
  trafficTargetAgentUser,
  lazyModals,
  anyModalOpen,
  handleHostQuickBindDns,
  openCreateInbound,
  openEditInbound,
  openCloneInbound,
  openDeployTemplate,
  openCreateGlobalOutbound,
  openEditGlobalOutbound,
  openCreateHostOverride,
  openEditHostOverride,
  openCreateBalancer,
  openEditBalancer,
  openCreateRoutingProfile,
  openEditRoutingProfile,
  openCloneRoutingProfile,
  openBatchUpgradeModal,
  openNewOnboardModal,
  openEditDialWorker,
  openDeleteWorkerModal,
  openCreateAgentUser,
  openEditAgentUser,
  openAgentUserLinks,
  openAgentUserTraffic,
} = useAgentHubModals({ selectedWorker });

const hidePublicIp = ref(readRawPreference(HIDE_IP_STORAGE_KEY) === '1');

function toggleHidePublicIp() {
  hidePublicIp.value = !hidePublicIp.value;
  writeRawPreference(HIDE_IP_STORAGE_KEY, hidePublicIp.value ? '1' : '0');
}

let unmounted = false;
let bootAbortController: AbortController | null = null;

const onlineWorkers = computed(() => workers.value.filter((w) => w.online));
const outbounds = computed<OutboundSpec[]>(() =>
  selectedWorker.value ? (outboundsByWorker.value[selectedWorker.value.id] ?? []) : [],
);
const orderedNavWorkers = computed(() => {
  if (orderedWorkerIds.value.length === 0) return workers.value;
  const byId = new Map(workers.value.map((w) => [w.id, w]));
  const resolved = orderedWorkerIds.value.map((id) => byId.get(id)).filter((w): w is WorkerInfo => Boolean(w));
  if (resolved.length === 0 || (selectedWorker.value && !resolved.some((w) => w.id === selectedWorker.value?.id))) {
    return workers.value;
  }
  return resolved;
});
const selectedWorkerIndex = computed(() =>
  selectedWorker.value ? orderedNavWorkers.value.findIndex((w) => w.id === selectedWorker.value?.id) : -1,
);
const isHostDetailMode = computed(
  () => activeMainTab.value === 'hosts' && hostDetailOpen.value && Boolean(selectedWorker.value),
);
const isAgentStreamConnected = computed(() => liveEnabled.value && streamStatus.value === 'connected');

let activeMainTabOnMouseDown: AgentMainTab | null = null;

function handleMainTabsListMouseDown(): void {
  activeMainTabOnMouseDown = activeMainTab.value;
}

function handleMainTabClick(tabId: (typeof mainTabs.value)[number]['id']) {
  const prevActive = activeMainTabOnMouseDown;
  activeMainTabOnMouseDown = null;
  if (tabId === 'hosts' && activeMainTab.value === 'hosts' && hostDetailOpen.value) {
    hostDetailOpen.value = false;
  }
  if (tabId === activeMainTab.value && (prevActive === null || prevActive === tabId)) {
    scrollPrimaryContainerToTop('smooth');
  }
}

watch(activeMainTab, (tab) => {
  writeSessionPreference(AGENT_HUB_ACTIVE_TAB_STORAGE_KEY, tab);
  syncMainTabToRoute(tab);
  scrollPrimaryContainerToTopIfScrolled();

  if (tab !== 'hosts') {
    hostDetailOpen.value = false;
  }
  if (tab === 'certs' || tab === 'dns') {
    abortInFlightResourceRefresh();
    return;
  }
  abortInFlightResourceRefresh();
  if (!initialLoaded.value || !endpoint.value) {
    return;
  }
  const needed = AGENT_TAB_DOMAINS[tab];
  if (!agentStore.areDomainsLoaded(needed)) {
    void ensureDomainsLoaded(needed);
    return;
  }
  if (isPageVisible.value && !anyModalOpen.value) {
    void silentRefreshResources(true);
  }
});

watch(hostDetailOpen, (open) => {
  if (open && initialLoaded.value && endpoint.value && !agentStore.areDomainsLoaded(HOST_DETAIL_DOMAINS)) {
    void ensureDomainsLoaded(HOST_DETAIL_DOMAINS);
  }
});
const probeCoreSummary = computed(() => {
  const map = health.value?.probeCores;
  if (map) {
    const names = ['sing-box', 'xray'].filter((name) => Boolean(map[name]?.Engine));
    if (names.length > 0) return names.join(' + ');
  }
  return health.value?.probeCore || '';
});

function setFlash(msg: string, isError = false) {
  if (!msg) return;
  toastStore.showToast(msg, isError ? 'error' : 'success');
}

const {
  scheduleDelayedRefresh,
  abortInFlightResourceRefresh,
  cleanupPendingDataTasks,
  refreshHealthOnly,
  loadConfig,
  loadWorkerNetworkConfig,
  refreshDomains,
  ensureDomainsLoaded,
  refreshAll,
  silentRefreshResources,
  revalidateOnReturn,
} = useAgentHubData({
  agentStore,
  endpoint,
  liveEnabled,
  loadingData,
  isRevalidating,
  activeMainTab,
  hostDetailOpen,
  anyModalOpen,
  selectedWorker,
  isPageVisible: () => isPageVisible.value,
  isUnmounted: () => unmounted,
  setFlash,
  refreshDomainsTab: () => domainsTabRef.value?.refresh(),
  health,
  workers,
  workersLoaded,
  workerTags,
  inbounds,
  users: agentUsers,
  hostOverrides,
  globalOutbounds,
  routingProfiles,
  balancers,
  observatory,
});

const {
  commandBusyWorker,
  batchCommandBusy,
  manualRefreshing,
  pendingWorkerCommands,
  openDnsProviderSettings,
  handleQuickBindSaved,
  selectWorker,
  handleInboundSaved,
  handleAgentUserSaved,
  jumpToInboundsForWorker,
  handleTemplateDeployed,
  handleHostOverrideSaved,
  handleBalancerSaved,
  handleGlobalOutboundSaved,
  handleRoutingProfileSaved,
  sendWorkerCommand,
  sendBatchUpgradeCommand,
  handleOnboardSaved,
  handleReconnectWorker,
  handleManualRefresh,
  handleWorkerDeleted,
} = useAgentHubActions({
  router,
  t,
  setFlash,
  workers,
  selectedWorkerId,
  hostDetailOpen,
  activeMainTab,
  domainsTabRef,
  editingDialWorker,
  upgradeModalOpen,
  deleteTargetWorker,
  inboundFilterWorkerId,
  isAgentStreamConnected,
  refreshDomains,
  ensureDomainsLoaded,
  refreshAll,
  refreshHealthOnly,
  loadWorkerNetworkConfig,
  scheduleDelayedRefresh,
});

function triggerSilentRefreshIfIdle(): boolean {
  if (unmounted || anyModalOpen.value || !isPageVisible.value) {
    return false;
  }
  void silentRefreshResources();
  return true;
}

let unregisterStreamListener: (() => void) | null = null;

watch(anyModalOpen, (open) => {
  if (!open && resourcesDirty.value && initialLoaded.value && endpoint.value && isPageVisible.value) {
    void silentRefreshResources();
  }
});

function stepSelectedWorker(delta: -1 | 1) {
  const list = orderedNavWorkers.value;
  if (list.length <= 1 || selectedWorkerIndex.value < 0) return;
  const nextIdx = (selectedWorkerIndex.value + delta + list.length) % list.length;
  const next = list[nextIdx];
  if (next) {
    void selectWorker(next.id, true);
  }
}

let cancelModalPrefetch = () => {};

function scheduleModalPrefetchIfMounted() {
  if (unmounted) return;
  cancelModalPrefetch = scheduleIdlePrefetch([
    loadInboundEditorModal,
    loadOnboardHostModal,
    loadWorkerLogsModal,
    loadQRCodeModal,
    loadInboundTemplateModal,
    loadHostOverrideModal,
    loadGlobalOutboundModal,
    loadRoutingProfileEditorModal,
    loadBalancerEditorModal,
    loadMasterOpsModals,
    loadDeleteWorkerModal,
    loadHostDetailPanel,
    loadInboundListTab,
    loadHostOverridesTab,
    loadGlobalOutboundsTab,
    loadRoutingProfilesTab,
    loadBalancersPanel,
    loadDomainsCertsTab,
  ]);
}

async function openWorkerNetdiag(wk: WorkerInfo) {
  await selectWorker(wk.id);
  await nextTick();
  if (typeof document !== 'undefined') {
    document.getElementById('host-netdiag-card')?.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
  }
}

onMounted(async () => {
  unmounted = false;
  unregisterStreamListener?.();
  unregisterStreamListener = agentStore.registerStreamListener({
    onResourcesChanged: triggerSilentRefreshIfIdle,
    onReconnected: triggerSilentRefreshIfIdle,
    onVisibilityResumed: triggerSilentRefreshIfIdle,
  });

  if (activeMainTab.value !== 'hosts') {
    writeSessionPreference(AGENT_HUB_ACTIVE_TAB_STORAGE_KEY, activeMainTab.value);
  }

  if (initialLoaded.value) {
    loadingData.value = false;
    updateTabsScrollHints();
    const needed =
      activeMainTab.value === 'hosts' && hostDetailOpen.value
        ? HOST_DETAIL_DOMAINS
        : AGENT_TAB_DOMAINS[activeMainTab.value];
    if (endpoint.value && !agentStore.areDomainsLoaded(needed)) {
      void ensureDomainsLoaded(needed);
    }
    const streamHealthy = liveEnabled.value && streamStatus.value === 'connected';
    if (!streamHealthy || resourcesDirty.value || hostDetailOpen.value) {
      void revalidateOnReturn();
    }
    scheduleModalPrefetchIfMounted();
    return;
  }

  loadingData.value = true;
  try {
    if (!configLoaded.value) {
      await loadConfig();
    }
    if (unmounted) {
      return;
    }
    if (endpoint.value) {
      bootAbortController = new AbortController();

      const tabDomains =
        activeMainTab.value === 'hosts' && hostDetailOpen.value
          ? HOST_DETAIL_DOMAINS
          : AGENT_TAB_DOMAINS[activeMainTab.value];
      const criticalDomains: AgentRefreshDomain[] = Array.from(
        new Set<AgentRefreshDomain>(['workers', 'health', ...tabDomains]),
      );

      await refreshDomains(criticalDomains, { showMainLoading: true, signal: bootAbortController.signal });
      if (!unmounted && !bootAbortController.signal.aborted) {
        initialLoaded.value = true;
      }
    } else if (!unmounted) {
      initialLoaded.value = true;
      agentStore.markDomainsLoaded([
        'workers',
        'inbounds',
        'users',
        'hosts',
        'outbounds',
        'routing',
        'balancers',
        'observatory',
        'health',
      ]);
    }
  } finally {
    loadingData.value = false;
    updateTabsScrollHints();
    scheduleModalPrefetchIfMounted();
  }
});

onUnmounted(() => {
  unmounted = true;
  cancelModalPrefetch();
  bootAbortController?.abort();
  bootAbortController = null;
  pendingWorkerCommands.clear();
  cleanupPendingDataTasks();
  unregisterStreamListener?.();
  unregisterStreamListener = null;
});
</script>

<template>
  <div class="w-full">
    <!-- Unified Single-Row Workspace Top Bar -->
    <TooltipProvider :delay-duration="250">
      <WorkspaceTopBar stack-actions-on-mobile>
        <!-- Left Zone: Detail Focus Breadcrumb OR 6-Domain Underline Tabs -->
        <div
          v-if="isHostDetailMode && selectedWorker"
          class="flex h-(--mihub-nav-track-height) basis-full md:basis-auto md:flex-1 min-w-0 items-center justify-between md:justify-start gap-2"
          data-testid="agent-hub-detail-back-bar"
        >
          <div class="flex min-w-0 items-center gap-1">
            <button
              class="h-7 inline-flex shrink-0 items-center gap-1 rounded-md px-1.5 sm:px-2 text-xs sm:text-sm font-medium text-fg-muted hover:bg-active hover:text-fg transition-colors cursor-pointer"
              data-testid="agent-hub-detail-back-btn"
              type="button"
              @click="hostDetailOpen = false"
            >
              <ArrowLeft class="h-3.5 w-3.5 shrink-0" />
              <span>{{ t('agents.hub.hostListBreadcrumb') }}</span>
            </button>
            <span aria-hidden="true" class="text-fg-subtle/60 select-none text-sm shrink-0">/</span>

            <!-- Host Switcher Dropdown -->
            <DropdownMenu v-if="orderedNavWorkers.length > 1">
              <DropdownMenuTrigger as-child>
                <button
                  :aria-label="t('agents.hub.switchHost')"
                  class="h-7 inline-flex min-w-0 items-center gap-1.5 rounded-md px-1.5 sm:px-2 text-xs sm:text-sm font-semibold text-fg hover:bg-active data-[state=open]:bg-active transition-colors cursor-pointer"
                  type="button"
                >
                  <Wifi
                    v-if="selectedWorker.online"
                    :title="t('agents.telemetry.online')"
                    aria-hidden="true"
                    class="h-3 w-3 text-emerald-500 shrink-0"
                  />
                  <WifiOff
                    v-else
                    :title="t('agents.telemetry.offline')"
                    aria-hidden="true"
                    class="h-3 w-3 text-fg-muted shrink-0"
                  />
                  <CountryFlag :code="selectedWorker.region" />
                  <span :class="selectedWorker.online ? '' : 'text-fg-muted'" class="truncate max-w-35 sm:max-w-60">{{
                    selectedWorker.name
                  }}</span>
                  <ChevronDown class="h-3.5 w-3.5 shrink-0 text-fg-muted" />
                </button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="start" class="w-56 max-h-72 overflow-y-auto">
                <DropdownMenuItem
                  v-for="wk in orderedNavWorkers"
                  :key="wk.id"
                  class="flex items-center justify-between gap-2"
                  @select="selectWorker(wk.id, true)"
                >
                  <span class="flex min-w-0 items-center gap-2">
                    <Wifi
                      v-if="wk.online"
                      :title="t('agents.telemetry.online')"
                      aria-hidden="true"
                      class="h-3 w-3 text-emerald-500 shrink-0"
                    />
                    <WifiOff
                      v-else
                      :title="t('agents.telemetry.offline')"
                      aria-hidden="true"
                      class="h-3 w-3 text-fg-muted shrink-0"
                    />
                    <CountryFlag :code="wk.region" />
                    <span :class="wk.online ? '' : 'text-fg-muted'" class="truncate">{{ wk.name }}</span>
                  </span>
                  <Check v-if="wk.id === selectedWorker.id" class="h-3.5 w-3.5 shrink-0 text-fg" />
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
            <div
              v-else
              class="h-7 inline-flex min-w-0 items-center gap-1.5 px-1.5 sm:px-2 text-xs sm:text-sm font-semibold text-fg"
            >
              <Wifi
                v-if="selectedWorker.online"
                :title="t('agents.telemetry.online')"
                aria-hidden="true"
                class="h-3 w-3 text-emerald-500 shrink-0"
              />
              <WifiOff
                v-else
                :title="t('agents.telemetry.offline')"
                aria-hidden="true"
                class="h-3 w-3 text-fg-muted shrink-0"
              />
              <CountryFlag :code="selectedWorker.region" />
              <span :class="selectedWorker.online ? '' : 'text-fg-muted'" class="truncate max-w-40 sm:max-w-65">{{
                selectedWorker.name
              }}</span>
            </div>
          </div>

          <!-- Quick Prev / Next Pager -->
          <div v-if="orderedNavWorkers.length > 1" class="md:ml-1 inline-flex shrink-0 items-center gap-0.5">
            <button
              :aria-label="t('agents.hub.prevHost')"
              :title="t('agents.hub.prevHost')"
              class="inline-flex h-6 w-6 items-center justify-center rounded-sm text-fg-muted hover:bg-active hover:text-fg transition-colors cursor-pointer"
              type="button"
              @click="stepSelectedWorker(-1)"
            >
              <ChevronLeft class="h-3.5 w-3.5" />
            </button>
            <span class="px-1 text-[11px] font-mono tabular-nums text-fg-muted select-none">
              {{ selectedWorkerIndex + 1 }} / {{ orderedNavWorkers.length }}
            </span>
            <button
              :aria-label="t('agents.hub.nextHost')"
              :title="t('agents.hub.nextHost')"
              class="inline-flex h-6 w-6 items-center justify-center rounded-sm text-fg-muted hover:bg-active hover:text-fg transition-colors cursor-pointer"
              type="button"
              @click="stepSelectedWorker(1)"
            >
              <ChevronRight class="h-3.5 w-3.5" />
            </button>
          </div>
        </div>

        <div v-else :ref="setMainTabsWrapperRef" class="relative basis-full md:basis-auto min-w-0 max-w-full md:flex-1">
          <Tabs v-model="activeMainTab">
            <TabsList
              class="flex-nowrap justify-start"
              variant="underline"
              @mousedown.capture="handleMainTabsListMouseDown"
            >
              <TabsTrigger
                v-for="tab in mainTabs"
                :key="tab.id"
                :value="tab.id"
                class="shrink-0"
                variant="underline"
                @click="handleMainTabClick(tab.id)"
                @focus="prefetchLoader(MAIN_TAB_PREFETCH_LOADERS[tab.id])"
                @mouseenter="prefetchLoader(MAIN_TAB_PREFETCH_LOADERS[tab.id])"
              >
                <component :is="tab.icon" class="hidden sm:block h-3.5 w-3.5 shrink-0" stroke-width="1.75" />
                <span class="truncate">{{ tab.label }}</span>
              </TabsTrigger>
            </TabsList>
          </Tabs>
          <div
            v-if="tabsCanScrollLeft"
            aria-hidden="true"
            class="pointer-events-none lg:hidden absolute inset-y-px left-px w-6 bezel-nav-track-fade-left"
            data-corner="surface"
          />
          <div
            v-if="tabsCanScrollRight"
            aria-hidden="true"
            class="pointer-events-none lg:hidden absolute inset-y-px right-px w-7 bezel-nav-track-fade-right"
            data-corner="surface"
          />
        </div>

        <!-- Right Zone: Compact Master Status Popover + Live WebSocket Push + Refresh -->
        <template #actions>
          <!-- Master Status Pill -->
          <span
            v-if="!initialLoaded"
            class="inline-flex h-(--mihub-nav-track-height) items-center gap-1.5 px-3 rounded-md border text-xs bg-surface text-fg-muted border-line"
            data-testid="agent-hub-header-loading"
          >
            <Loader2 class="h-3 w-3 animate-spin shrink-0" />
            {{ t('agents.hub.connectingMaster') }}
          </span>
          <Popover v-else v-model:open="masterPopoverOpen" modal>
            <PopoverTrigger as-child>
              <button
                :class="
                  health?.success
                    ? 'border-line bg-surface/80 text-fg-muted hover:border-line-strong hover:text-fg'
                    : 'border-status-warning-border bg-status-warning-bg text-status-warning'
                "
                class="inline-flex h-(--mihub-nav-track-height) items-center gap-1.5 rounded-md border px-3 text-xs font-medium transition-colors cursor-pointer"
                type="button"
              >
                <span
                  :class="health?.success ? 'bg-emerald-500' : 'bg-amber-500'"
                  class="h-1.5 w-1.5 rounded-full shrink-0"
                />
                <span>{{ health?.success ? 'Master' : t('agents.hub.masterNotReady') }}</span>
                <ChevronDown class="h-3 w-3 opacity-60 shrink-0" />
              </button>
            </PopoverTrigger>
            <PopoverContent align="end" class="w-64 p-3 space-y-2.5 text-xs">
              <div class="flex items-center justify-between gap-2">
                <span class="inline-flex items-center gap-1.5 font-semibold text-fg">
                  <span
                    :class="health?.success ? 'bg-emerald-500' : 'bg-amber-500'"
                    class="h-2 w-2 rounded-full shrink-0"
                  />
                  Master
                </span>
                <span
                  :class="
                    health?.success
                      ? 'bg-status-success-bg text-status-success'
                      : 'bg-status-warning-bg text-status-warning'
                  "
                  class="rounded-sm px-1.5 py-0.5 text-[11px] font-medium"
                >
                  {{
                    health?.success
                      ? t('agents.hub.masterOnlineCount', {
                          online: health.workersOnline ?? onlineWorkers.length,
                          total: health.workersTotal ?? workers.length,
                        })
                      : t('agents.hub.masterNotReady')
                  }}
                </span>
              </div>
              <div v-if="health?.success" class="space-y-1.5 border-t border-line pt-2 text-fg-muted">
                <div class="flex items-center justify-between gap-2">
                  <span>{{ t('agents.hub.masterVersion') }}</span>
                  <span class="font-mono text-fg truncate">v{{ health.version }}</span>
                </div>
                <div class="flex items-center justify-between gap-2">
                  <span>{{ t('agents.hub.masterProbeCore') }}</span>
                  <span class="font-mono text-fg truncate">
                    {{ probeCoreSummary || t('agents.hub.tcpFallback') }}
                  </span>
                </div>
              </div>
            </PopoverContent>
          </Popover>

          <!-- Combined Live WebSocket Push + Refresh Pill -->
          <div
            class="inline-flex h-(--mihub-nav-track-height) items-center rounded-md border border-line bg-surface/80 p-1 gap-1 shrink-0"
          >
            <Tooltip>
              <TooltipTrigger as-child>
                <button
                  :class="liveEnabled ? 'text-fg' : 'text-fg-muted'"
                  class="inline-flex h-full items-center gap-1.5 rounded-sm px-2 text-xs font-medium transition-colors hover:bg-hover cursor-pointer"
                  data-testid="agent-hub-live-toggle"
                  type="button"
                  @click="liveEnabled = !liveEnabled"
                >
                  <span
                    :class="
                      streamIndicator === 'healthy'
                        ? 'bg-emerald-500 animate-pulse'
                        : streamIndicator === 'degraded'
                          ? 'bg-amber-500 animate-pulse'
                          : 'bg-fg-subtle'
                    "
                    class="h-1.5 w-1.5 rounded-full shrink-0"
                    data-testid="agent-hub-stream-dot"
                  />
                  <span>
                    {{ liveEnabled ? t('agents.hub.liveConnected') : t('agents.hub.livePaused') }}
                  </span>
                </button>
              </TooltipTrigger>
              <TooltipContent side="bottom">
                {{
                  !liveEnabled
                    ? t('agents.hub.livePausedTip')
                    : !isPageVisible
                      ? t('agents.hub.liveBgPausedTip')
                      : streamStatus === 'reconnecting'
                        ? t('agents.hub.liveReconnectingTip')
                        : streamIndicator === 'degraded'
                          ? t('agents.hub.liveConnectingTip')
                          : t('agents.hub.liveConnectedTip')
                }}
              </TooltipContent>
            </Tooltip>
            <span aria-hidden="true" class="h-3.5 w-px bg-line" />
            <Tooltip>
              <TooltipTrigger as-child>
                <button
                  :aria-label="t('agents.hub.refreshNow')"
                  :disabled="loadingData || manualRefreshing"
                  class="inline-flex h-full items-center justify-center rounded-sm px-1.5 text-fg-muted hover:bg-hover hover:text-fg transition-colors disabled:opacity-50 cursor-pointer"
                  type="button"
                  @click="handleManualRefresh"
                >
                  <RefreshCw :class="manualRefreshing ? 'animate-spin' : ''" class="h-3.5 w-3.5" />
                </button>
              </TooltipTrigger>
              <TooltipContent align="end" side="bottom">{{ t('agents.hub.refreshNow') }}</TooltipContent>
            </Tooltip>
          </div>
        </template>
      </WorkspaceTopBar>
    </TooltipProvider>

    <div class="app-page-container app-page-top">
      <Transition mode="out-in" name="tab-fade">
        <!-- 1. Hosts Workspace (Unified Master-Detail on All Viewports) -->
        <div v-if="activeMainTab === 'hosts'" key="hosts" class="w-full">
          <Transition name="tab-enter">
            <HostSidebar
              v-show="!hostDetailOpen"
              :batch-upgrade-busy="batchCommandBusy"
              :command-busy-worker="commandBusyWorker"
              :hide-ip="hidePublicIp"
              :loading="!initialLoaded"
              :tags="workerTags"
              :workers="workers"
              @delete="openDeleteWorkerModal"
              @manage-tags="hostTagsModalOpen = true"
              @logs="
                (wk) => {
                  logsModalWorker = wk;
                  logsModalOpen = true;
                }
              "
              @netdiag="openWorkerNetdiag"
              @onboard="openNewOnboardModal"
              @preview="
                (wk) => {
                  configPreviewWorker = wk;
                  configPreviewModalOpen = true;
                }
              "
              @reconnect="handleReconnectWorker"
              @restart="(wk, action) => sendWorkerCommand(wk, action)"
              @select="selectWorker"
              @upgrade="
                (wk) => {
                  upgradeTargetWorker = wk;
                  upgradeModalOpen = true;
                }
              "
              @upgrade-all="openBatchUpgradeModal"
              @toggle-hide-ip="toggleHidePublicIp"
              @update:ordered-ids="
                (ids) => {
                  orderedWorkerIds = ids;
                }
              "
              @edit-dial="openEditDialWorker"
              @quick-bind-dns="handleHostQuickBindDns"
            />
          </Transition>

          <Transition name="tab-enter">
            <HostDetailPanel
              v-if="hostDetailOpen"
              :command-busy="Boolean(selectedWorker && commandBusyWorker === selectedWorker.id)"
              :hide-ip="hidePublicIp"
              :inbounds="inbounds"
              :loading="!initialLoaded || !agentStore.areDomainsLoaded(HOST_DETAIL_DOMAINS)"
              :outbounds="outbounds"
              :routing-profiles="routingProfiles"
              :worker="selectedWorker"
              @ddns-synced="refreshDomains(['workers'])"
              @delete="selectedWorker && openDeleteWorkerModal(selectedWorker)"
              @deploy-template="openDeployTemplate"
              @edit-dial="selectedWorker && openEditDialWorker(selectedWorker)"
              @flash="setFlash"
              @logs="
                if (selectedWorker) {
                  logsModalWorker = selectedWorker;
                  logsModalOpen = true;
                }
              "
              @manage-inbounds="jumpToInboundsForWorker"
              @manage-outbounds="activeMainTab = 'outbounds'"
              @manage-routing="activeMainTab = 'routing'"
              @preview="
                if (selectedWorker) {
                  configPreviewWorker = selectedWorker;
                  configPreviewModalOpen = true;
                }
              "
              @quick-bind-dns="selectedWorker && handleHostQuickBindDns(selectedWorker)"
              @reconnect="selectedWorker && handleReconnectWorker(selectedWorker)"
              @refresh-overview="refreshDomains(['workers', 'routing', 'workerOutbounds'])"
              @restart="(action) => selectedWorker && sendWorkerCommand(selectedWorker, action)"
              @retry-sync="selectedWorker && sendWorkerCommand(selectedWorker, 'retry_config_sync')"
              @update:outbounds="
                (list) => {
                  if (selectedWorker) {
                    agentStore.setWorkerOutbounds(selectedWorker.id, list);
                  }
                }
              "
              @upgrade="
                if (selectedWorker) {
                  upgradeTargetWorker = selectedWorker;
                  upgradeModalOpen = true;
                }
              "
            />
          </Transition>
        </div>

        <!-- 2. Global Inbounds Table -->
        <section v-else-if="activeMainTab === 'inbounds'" key="inbounds" class="w-full">
          <InboundListTab
            :filter-worker-id="inboundFilterWorkerId"
            :inbounds="inbounds"
            :loading="!initialLoaded || !agentStore.areDomainsLoaded(AGENT_TAB_DOMAINS.inbounds)"
            :workers="workers"
            @clone="openCloneInbound"
            @create="openCreateInbound"
            @edit="openEditInbound"
            @flash="setFlash"
            @refresh="refreshDomains(['workers', 'inbounds', 'users'])"
            @update:filter-worker-id="
              (id) => {
                inboundFilterWorkerId = id;
              }
            "
            @deploy-template="openDeployTemplate(inboundFilterWorkerId || undefined)"
          />
        </section>

        <!-- 2b. Self-Hosted Proxy Users -->
        <section v-else-if="activeMainTab === 'users'" key="users" class="w-full">
          <UsersListTab
            :inbounds="inbounds"
            :loading="!initialLoaded || !agentStore.areDomainsLoaded(AGENT_TAB_DOMAINS.users)"
            :users="agentUsers"
            :workers="workers"
            @create="openCreateAgentUser"
            @edit="openEditAgentUser"
            @flash="setFlash"
            @links="openAgentUserLinks"
            @refresh="refreshDomains(['workers', 'inbounds', 'users', 'health'])"
            @traffic="openAgentUserTraffic"
          />
        </section>

        <!-- 3. External Host Overrides (Endpoints) -->
        <section v-else-if="activeMainTab === 'endpoints'" key="endpoints" class="w-full">
          <HostOverridesTab
            :hosts="hostOverrides"
            :inbounds="inbounds"
            :loading="!initialLoaded || !agentStore.areDomainsLoaded(AGENT_TAB_DOMAINS.endpoints)"
            :workers="workers"
            @create="openCreateHostOverride"
            @edit="openEditHostOverride"
            @flash="setFlash"
            @refresh="refreshDomains(['workers', 'inbounds', 'hosts'])"
          />
        </section>

        <!-- 5. Global Reusable Outbounds Library -->
        <section v-else-if="activeMainTab === 'outbounds'" key="outbounds" class="w-full">
          <GlobalOutboundsTab
            :loading="!initialLoaded || !agentStore.areDomainsLoaded(AGENT_TAB_DOMAINS.outbounds)"
            :outbounds="globalOutbounds"
            :workers="workers"
            @create="openCreateGlobalOutbound"
            @edit="openEditGlobalOutbound"
            @flash="setFlash"
            @refresh="
              refreshDomains(hostDetailOpen ? ['workers', 'outbounds', 'workerOutbounds'] : ['workers', 'outbounds'])
            "
          />
        </section>

        <!-- 6. Global Routing Profiles & Route Tester -->
        <section v-else-if="activeMainTab === 'routing'" key="routing" class="w-full">
          <RoutingProfilesTab
            :inbounds="inbounds"
            :loading="!initialLoaded || !agentStore.areDomainsLoaded(AGENT_TAB_DOMAINS.routing)"
            :profiles="routingProfiles"
            :workers="workers"
            @clone="openCloneRoutingProfile"
            @create="openCreateRoutingProfile"
            @edit="openEditRoutingProfile"
            @flash="setFlash"
            @refresh="refreshDomains(['workers', 'routing', 'balancers'])"
          />
        </section>

        <!-- 7. Global Load Balancers & Observatory -->
        <section v-else-if="activeMainTab === 'balancers'" key="balancers" class="w-full">
          <BalancersPanel
            :balancers="balancers"
            :loading="!initialLoaded || !agentStore.areDomainsLoaded(AGENT_TAB_DOMAINS.balancers)"
            :observatory="observatory"
            :workers="workers"
            @create="openCreateBalancer"
            @edit="openEditBalancer"
            @flash="setFlash"
            @refresh="refreshDomains(['workers', 'routing', 'balancers', 'observatory'])"
          />
        </section>

        <!-- 8 & 9. TLS Certificates & DNS Records (Shared SWR-cached panel) -->
        <section v-else-if="activeMainTab === 'certs' || activeMainTab === 'dns'" key="domains-certs" class="w-full">
          <DomainsCertsTab
            ref="domainsTabRef"
            :hide-ip="hidePublicIp"
            :live-connected="isAgentStreamConnected"
            :sub-tab="activeMainTab === 'dns' ? 'dns' : 'certs'"
            :workers="workers"
            @flash="setFlash"
            @refresh-workers="refreshDomains(['workers', 'inbounds'])"
          />
        </section>
      </Transition>
    </div>

    <InboundEditorModal
      v-if="lazyModals.inbound"
      v-model:show="inboundModalOpen"
      :cloning-inbound="cloningInbound"
      :default-worker-id="inboundFilterWorkerId || selectedWorker?.id || ''"
      :editing-inbound="editingInbound"
      :hide-ip="hidePublicIp"
      :inbounds="inbounds"
      :inbounds-count="inbounds.length"
      :workers="workers"
      @flash="setFlash"
      @saved="handleInboundSaved"
      @refresh-workers="refreshDomains(['workers', 'inbounds'])"
    />
    <InboundTemplateModal
      v-if="lazyModals.template"
      v-model:show="templateModalOpen"
      :default-worker-ids="templateDefaultWorkerIds"
      :hide-ip="hidePublicIp"
      :workers="workers"
      @deployed="handleTemplateDeployed"
      @flash="setFlash"
    />
    <HostOverrideModal
      v-if="lazyModals.hostOverride"
      v-model:show="hostOverrideModalOpen"
      :editing-host="editingHostOverride"
      :inbounds="inbounds"
      :workers="workers"
      @flash="setFlash"
      @saved="handleHostOverrideSaved"
    />
    <GlobalOutboundModal
      v-if="lazyModals.globalOutbound"
      v-model:show="globalOutboundModalOpen"
      :editing-outbound="editingGlobalOutbound"
      :hide-ip="hidePublicIp"
      :workers="workers"
      @flash="setFlash"
      @saved="handleGlobalOutboundSaved"
    />
    <RoutingProfileEditorModal
      v-if="lazyModals.routingProfile"
      v-model:show="routingProfileModalOpen"
      :balancers="balancers"
      :cloning-profile="cloningRoutingProfile"
      :editing-profile="editingRoutingProfile"
      :global-outbounds="globalOutbounds"
      :hide-ip="hidePublicIp"
      :inbounds="inbounds"
      :outbounds-by-worker="outboundsByWorker"
      :workers="workers"
      @flash="setFlash"
      @saved="handleRoutingProfileSaved"
    />
    <BalancerEditorModal
      v-if="lazyModals.balancer"
      v-model:show="balancerModalOpen"
      :editing-balancer="editingBalancer"
      :global-outbounds="globalOutbounds"
      :hide-ip="hidePublicIp"
      :workers="workers"
      @flash="setFlash"
      @saved="handleBalancerSaved"
    />
    <OnboardHostModal
      v-if="lazyModals.onboard"
      v-model:show="onboardModalOpen"
      :editing-worker="editingDialWorker"
      :endpoint="endpoint"
      :github-proxy="githubProxy"
      :has-token="hasToken"
      :stream-status="streamStatus"
      :tags="workerTags"
      :temp-token="workerToken"
      :workers="workers"
      :workers-loaded="workersLoaded"
      @flash="setFlash"
      @saved="handleOnboardSaved"
      @select-worker="
        (id) => {
          onboardModalOpen = false;
          selectWorker(id);
        }
      "
    />
    <HostTagsModal
      v-if="lazyModals.hostTags"
      v-model:show="hostTagsModalOpen"
      :tags="workerTags"
      :workers="workers"
      @flash="setFlash"
      @saved="
        (payload) => {
          workerTags = payload.tags;
          workers = payload.workers;
          if (Array.isArray(payload.workers)) {
            workersLoaded = true;
          }
          agentStore.syncSelectedWorker(workers);
        }
      "
    />
    <WorkerLogsModal
      v-if="lazyModals.workerLogs"
      v-model:logs-show="logsModalOpen"
      v-model:upgrade-show="upgradeModalOpen"
      :command-busy="Boolean(commandBusyWorker) || batchCommandBusy"
      :logs-worker="logsModalWorker"
      :upgrade-worker="upgradeTargetWorker"
      :upgrade-workers="workers"
      @flash="setFlash"
      @confirm-upgrade="(wk, action, proxy, useMaster) => sendWorkerCommand(wk, action, proxy, useMaster)"
      @confirm-batch-upgrade="
        (list, action, proxy, useMaster) => sendBatchUpgradeCommand(list, action, proxy, useMaster)
      "
    />
    <MasterOpsModals
      v-if="lazyModals.configPreview"
      v-model:preview-show="configPreviewModalOpen"
      :preview-worker="configPreviewWorker"
      @flash="setFlash"
    />
    <QRCodeModal
      v-if="lazyModals.qr"
      v-model:show="qrModalOpen"
      :subscription="false"
      :title="qrModalTitle"
      :url="qrModalUrl"
    />
    <DeleteWorkerModal
      v-model:show="deleteWorkerModalOpen"
      :hide-public-ip="hidePublicIp"
      :worker="deleteTargetWorker"
      @deleted="handleWorkerDeleted"
      @flash="setFlash"
    />
    <QuickBindDnsModal
      v-if="lazyModals.quickBind"
      v-model:show="quickBindModalOpen"
      :hide-ip="hidePublicIp"
      :initial-worker-id="quickBindTargetWorkerId"
      :workers="workers"
      @flash="setFlash"
      @manage-providers="openDnsProviderSettings"
      @saved="handleQuickBindSaved"
    />
    <AgentUserEditorModal
      v-if="lazyModals.agentUser"
      v-model:show="agentUserModalOpen"
      :editing-user="editingAgentUser"
      :inbounds="inbounds"
      :workers="workers"
      @flash="setFlash"
      @saved="handleAgentUserSaved"
    />
    <AgentUserLinksModal
      v-if="lazyModals.agentUserLinks"
      v-model:show="agentUserLinksModalOpen"
      :user="linksTargetAgentUser"
      @flash="setFlash"
      @open-qrcode="
        (payload) => {
          qrModalTitle = payload.title;
          qrModalUrl = payload.url;
          qrModalOpen = true;
        }
      "
    />
    <AgentUserTrafficModal
      v-if="lazyModals.agentUserTraffic"
      v-model:show="agentUserTrafficModalOpen"
      :user="trafficTargetAgentUser"
    />
  </div>
</template>

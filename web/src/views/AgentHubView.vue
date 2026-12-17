<script lang="ts" setup>
import { computed, defineAsyncComponent, onMounted, onUnmounted, ref, watch, type Component } from 'vue';
import { storeToRefs } from 'pinia';
import { useRouter } from 'vue-router';
import {
  ArrowLeft,
  Check,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  Cpu,
  Globe,
  Globe2,
  Layers,
  Loader2,
  Network,
  RefreshCw,
  Route,
  Server,
  Wifi,
  WifiOff,
} from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { reconnectAgentWorker, sendAgentWorkerCommand } from '@/lib/agent-api.js';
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
import HostTelemetryBar from '@/components/agents/HostTelemetryBar.vue';
import HostOverviewCard from '@/components/agents/HostOverviewCard.vue';
import { HIDE_IP_STORAGE_KEY } from '@/components/agents/constants.js';
import { useAgentHubData, type AgentRefreshDomain } from '@/composables/useAgentHubData.js';
import { useLiveStreamIndicator } from '@/composables/useLiveStreamIndicator.js';
import { useWorkspaceTabs } from '@/composables/useWorkspaceTabs.js';
import { useLazyModals } from '@/composables/useLazyModal.js';
import { defineAsyncPanel } from '@/utils/async-panel.js';
import { scrollPrimaryContainerToTop, scrollPrimaryContainerToTopIfScrolled } from '@/utils/desktop.js';
import { prefetchLoader, scheduleIdlePrefetch } from '@/utils/prefetch.js';
import { readRawPreference, writeRawPreference, writeSessionPreference } from '@/utils/local-preference.js';
import { AGENT_HUB_ACTIVE_TAB_STORAGE_KEY } from '@/utils/workspace-tab-memory.js';
import { buildPanelPath } from '@/utils/panel-path.js';
import { useAgentStore, type AgentMainTab } from '@/stores/useAgentStore.js';
import { useToastStore } from '@/stores/useToastStore.js';
import type {
  BalancerSpec,
  GlobalOutboundSpec,
  HostOverrideSpec,
  InboundSpec,
  OutboundSpec,
  RoutingProfileSpec,
  WorkerCommandAction,
  WorkerInfo,
} from '@/components/agents/types.js';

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
const loadCoreManagerModal = () => import('@/components/agents/modals/CoreManagerModal.vue');
const loadOnboardHostModal = () => import('@/components/agents/modals/OnboardHostModal.vue');
const loadHostTagsModal = () => import('@/components/agents/modals/HostTagsModal.vue');
const loadWorkerLogsModal = () => import('@/components/agents/modals/WorkerLogsModal.vue');
const loadMasterOpsModals = () => import('@/components/agents/modals/MasterOpsModals.vue');
const loadDomainsCertsTab = () => import('@/components/agents/DomainsCertsTab.vue');
const loadInboundListTab = () => import('@/components/agents/InboundListTab.vue');
const loadHostOverridesTab = () => import('@/components/agents/HostOverridesTab.vue');
const loadGlobalOutboundsTab = () => import('@/components/agents/GlobalOutboundsTab.vue');
const loadRoutingProfilesTab = () => import('@/components/agents/RoutingProfilesTab.vue');
const loadDeleteWorkerModal = () => import('@/components/agents/modals/DeleteWorkerModal.vue');
const loadNetDiagModal = () => import('@/components/agents/modals/NetDiagModal.vue');

const QRCodeModal = defineAsyncComponent(loadQRCodeModal);
const InboundEditorModal = defineAsyncComponent(loadInboundEditorModal);
const InboundTemplateModal = defineAsyncComponent(loadInboundTemplateModal);
const HostOverrideModal = defineAsyncComponent(loadHostOverrideModal);
const GlobalOutboundModal = defineAsyncComponent(loadGlobalOutboundModal);
const RoutingProfileEditorModal = defineAsyncComponent(loadRoutingProfileEditorModal);
const BalancerEditorModal = defineAsyncComponent(loadBalancerEditorModal);
const CoreManagerModal = defineAsyncComponent(loadCoreManagerModal);
const OnboardHostModal = defineAsyncComponent(loadOnboardHostModal);
const HostTagsModal = defineAsyncComponent(loadHostTagsModal);
const WorkerLogsModal = defineAsyncComponent(loadWorkerLogsModal);
const MasterOpsModals = defineAsyncComponent(loadMasterOpsModals);
const DeleteWorkerModal = defineAsyncComponent(loadDeleteWorkerModal);
const InboundListTab = defineAsyncPanel(loadInboundListTab);
const HostOverridesTab = defineAsyncPanel(loadHostOverridesTab);
const GlobalOutboundsTab = defineAsyncPanel(loadGlobalOutboundsTab);
const RoutingProfilesTab = defineAsyncPanel(loadRoutingProfilesTab);
const DomainsCertsTab = defineAsyncPanel(loadDomainsCertsTab);
const NetDiagModal = defineAsyncComponent(loadNetDiagModal);
const {
  endpoint,
  workerToken,
  hasToken,
  githubProxy,
  configLoaded,
  loadingData,
  isRevalidating,
  hasLoaded: initialLoaded,
  secondaryLoaded,
  health,
  workers,
  workerTags,
  selectedWorkerId,
  hostDetailOpen,
  activeMainTab,
  activeDomainsSubTab,
  inbounds,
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
const manualRefreshing = ref(false);

const router = useRouter();

const orderedWorkerIds = ref<string[]>([]);
const {
  setTabsWrapperRef: setMainTabsWrapperRef,
  canScrollLeft: tabsCanScrollLeft,
  canScrollRight: tabsCanScrollRight,
  updateScrollHints: updateTabsScrollHints,
  syncTabToRoute: syncMainTabToRoute,
} = useWorkspaceTabs<AgentMainTab>({
  tabs: ['hosts', 'inbounds', 'endpoints', 'outbounds', 'routing', 'domains'],
  defaultTab: 'hosts',
  storageKey: AGENT_HUB_ACTIVE_TAB_STORAGE_KEY,
  activeTabRef: activeMainTab,
});
const inboundFilterWorkerId = ref('');

const mainTabs = computed<Array<{ id: AgentMainTab; label: string; icon: Component; count?: number }>>(() => [
  { id: 'hosts', label: t('agents.hub.tabHosts'), icon: Server, count: workers.value.length },
  { id: 'inbounds', label: t('agents.hub.tabInbounds'), icon: Layers, count: inbounds.value.length },
  { id: 'endpoints', label: t('agents.hub.tabEndpoints'), icon: Network, count: hostOverrides.value.length },
  { id: 'outbounds', label: t('agents.hub.tabOutbounds'), icon: Globe2, count: globalOutbounds.value.length },
  { id: 'routing', label: t('agents.hub.tabRouting'), icon: Route, count: routingProfiles.value.length },
  { id: 'domains', label: t('agents.hub.domainCerts'), icon: Globe },
]);

// Modals & control state
const masterPopoverOpen = ref(false);
const coreManagerModalOpen = ref(false);
const onboardModalOpen = ref(false);
const editingDialWorker = ref<WorkerInfo | null>(null);
const hostTagsModalOpen = ref(false);
const inboundModalOpen = ref(false);
const editingInbound = ref<InboundSpec | null>(null);
const cloningInbound = ref<InboundSpec | null>(null);
const templateModalOpen = ref(false);
const templateDefaultWorkerIds = ref<string[]>([]);
const hostOverrideModalOpen = ref(false);
const editingHostOverride = ref<HostOverrideSpec | null>(null);
const globalOutboundModalOpen = ref(false);
const editingGlobalOutbound = ref<GlobalOutboundSpec | null>(null);
const routingProfileModalOpen = ref(false);
const editingRoutingProfile = ref<RoutingProfileSpec | null>(null);
const cloningRoutingProfile = ref<RoutingProfileSpec | null>(null);
const balancerModalOpen = ref(false);
const editingBalancer = ref<BalancerSpec | null>(null);
const configPreviewModalOpen = ref(false);
const configPreviewWorker = ref<WorkerInfo | null>(null);
const commandBusyWorker = ref('');
const batchCommandBusy = ref(false);
const upgradeModalOpen = ref(false);
const upgradeTargetWorker = ref<WorkerInfo | null>(null);
const logsModalOpen = ref(false);
const logsModalWorker = ref<WorkerInfo | null>(null);
const qrModalOpen = ref(false);
const qrModalUrl = ref('');
const qrModalTitle = ref('');
const deleteWorkerModalOpen = ref(false);
const deleteTargetWorker = ref<WorkerInfo | null>(null);
const domainsTabMounted = ref(activeMainTab.value === 'domains');
const domainsTabRef = ref<{ refresh: () => Promise<void>; openQuickBindForWorker?: (workerId: string) => void } | null>(
  null,
);
const pendingQuickBindRequest = ref<{ workerId: string; seq: number } | null>(null);
let quickBindSeq = 0;
const netdiagModalOpen = ref(false);
const netdiagTargetWorkerSnapshot = ref<WorkerInfo | null>(null);
const netdiagTargetWorker = computed<WorkerInfo | null>(() => {
  const snap = netdiagTargetWorkerSnapshot.value;
  if (!snap) return null;
  return workers.value.find((w) => w.id === snap.id) || snap;
});

function openDomainsTab(subTab: 'dns' | 'certs' = 'dns') {
  activeDomainsSubTab.value = subTab;
  domainsTabMounted.value = true;
  activeMainTab.value = 'domains';
}

function handleHostQuickBindDns(wk: WorkerInfo | null) {
  if (!wk?.id) return;
  pendingQuickBindRequest.value = { workerId: wk.id, seq: ++quickBindSeq };
  openDomainsTab('dns');
}

const hidePublicIp = ref(readRawPreference(HIDE_IP_STORAGE_KEY) === '1');

const lazyModals = useLazyModals({
  inbound: inboundModalOpen,
  template: templateModalOpen,
  hostOverride: hostOverrideModalOpen,
  globalOutbound: globalOutboundModalOpen,
  routingProfile: routingProfileModalOpen,
  balancer: balancerModalOpen,
  coreManager: coreManagerModalOpen,
  onboard: onboardModalOpen,
  hostTags: hostTagsModalOpen,
  workerLogs: () => logsModalOpen.value || upgradeModalOpen.value,
  netdiag: netdiagModalOpen,
  configPreview: configPreviewModalOpen,
  qr: qrModalOpen,
});

function toggleHidePublicIp() {
  hidePublicIp.value = !hidePublicIp.value;
  writeRawPreference(HIDE_IP_STORAGE_KEY, hidePublicIp.value ? '1' : '0');
}

let unmounted = false;
let bootAbortController: AbortController | null = null;

const anyModalOpen = computed(
  () =>
    coreManagerModalOpen.value ||
    onboardModalOpen.value ||
    hostTagsModalOpen.value ||
    inboundModalOpen.value ||
    templateModalOpen.value ||
    hostOverrideModalOpen.value ||
    globalOutboundModalOpen.value ||
    routingProfileModalOpen.value ||
    balancerModalOpen.value ||
    configPreviewModalOpen.value ||
    upgradeModalOpen.value ||
    logsModalOpen.value ||
    qrModalOpen.value ||
    deleteWorkerModalOpen.value ||
    netdiagModalOpen.value,
);

const onlineWorkers = computed(() => workers.value.filter((w) => w.online));
const selectedWorker = computed(
  () => workers.value.find((w) => w.id === selectedWorkerId.value) || workers.value[0] || null,
);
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
  if (tab === 'domains') {
    domainsTabMounted.value = true;
    abortInFlightResourceRefresh();
    return;
  }
  abortInFlightResourceRefresh();
  if (initialLoaded.value && endpoint.value && isPageVisible.value && !anyModalOpen.value) {
    void silentRefreshResources(true);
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
  startSecondaryRefresh,
  cleanupPendingDataTasks,
  refreshHealthOnly,
  loadConfig,
  loadWorkerNetworkConfig,
  refreshDomains,
  refreshAll,
  silentRefreshResources,
  revalidateOnReturn,
} = useAgentHubData({
  agentStore,
  endpoint,
  liveEnabled,
  loadingData,
  isRevalidating,
  secondaryLoaded,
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
  workerTags,
  inbounds,
  hostOverrides,
  globalOutbounds,
  routingProfiles,
  balancers,
  observatory,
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

async function selectWorker(workerId: string, openDetail = true) {
  selectedWorkerId.value = workerId;
  if (openDetail) {
    hostDetailOpen.value = true;
  }
  await loadWorkerNetworkConfig(workerId);
}

function stepSelectedWorker(delta: -1 | 1) {
  const list = orderedNavWorkers.value;
  if (list.length <= 1 || selectedWorkerIndex.value < 0) return;
  const nextIdx = (selectedWorkerIndex.value + delta + list.length) % list.length;
  const next = list[nextIdx];
  if (next) {
    void selectWorker(next.id, true);
  }
}

function openCreateInbound() {
  editingInbound.value = null;
  cloningInbound.value = null;
  inboundModalOpen.value = true;
}

function openEditInbound(ib: InboundSpec) {
  editingInbound.value = ib;
  cloningInbound.value = null;
  inboundModalOpen.value = true;
}

function openCloneInbound(ib: InboundSpec) {
  editingInbound.value = null;
  cloningInbound.value = ib;
  inboundModalOpen.value = true;
}

async function handleInboundSaved(_inboundId: string | undefined, message: string) {
  setFlash(message);
  await refreshDomains(['workers', 'inbounds']);
}

function jumpToProfile(profileId: string) {
  if (!profileId || !router) return;
  void router.push({
    path: buildPanelPath('/subscriptions'),
    query: { tab: 'profiles', focus: profileId },
  });
}

function jumpToInboundsForWorker(workerId: string) {
  inboundFilterWorkerId.value = workerId;
  activeMainTab.value = 'inbounds';
}

function openDeployTemplate(workerId?: string) {
  templateDefaultWorkerIds.value = workerId ? [workerId] : selectedWorker.value ? [selectedWorker.value.id] : [];
  templateModalOpen.value = true;
}

async function handleTemplateDeployed(message: string) {
  setFlash(message);
  await refreshDomains(['workers', 'inbounds']);
}

function openCreateGlobalOutbound() {
  editingGlobalOutbound.value = null;
  globalOutboundModalOpen.value = true;
}

function openCreateHostOverride() {
  editingHostOverride.value = null;
  hostOverrideModalOpen.value = true;
}

function openEditHostOverride(h: HostOverrideSpec) {
  editingHostOverride.value = h;
  hostOverrideModalOpen.value = true;
}

async function handleHostOverrideSaved(message: string) {
  setFlash(message);
  await refreshDomains(['workers', 'inbounds', 'hosts']);
}

function openCreateBalancer() {
  editingBalancer.value = null;
  balancerModalOpen.value = true;
}

function openEditBalancer(b: BalancerSpec) {
  editingBalancer.value = b;
  balancerModalOpen.value = true;
}

async function handleBalancerSaved(message: string) {
  setFlash(message);
  await refreshDomains(['workers', 'routing', 'balancers', 'observatory']);
}

function openEditGlobalOutbound(ob: GlobalOutboundSpec) {
  editingGlobalOutbound.value = ob;
  globalOutboundModalOpen.value = true;
}

async function handleGlobalOutboundSaved(message: string) {
  setFlash(message);
  await refreshDomains(hostDetailOpen.value ? ['workers', 'outbounds', 'workerOutbounds'] : ['workers', 'outbounds']);
}

function openCreateRoutingProfile() {
  editingRoutingProfile.value = null;
  cloningRoutingProfile.value = null;
  routingProfileModalOpen.value = true;
}

function openEditRoutingProfile(rp: RoutingProfileSpec) {
  editingRoutingProfile.value = rp;
  cloningRoutingProfile.value = null;
  routingProfileModalOpen.value = true;
}

function openCloneRoutingProfile(rp: RoutingProfileSpec) {
  editingRoutingProfile.value = null;
  cloningRoutingProfile.value = rp;
  routingProfileModalOpen.value = true;
}

async function handleRoutingProfileSaved(message: string) {
  setFlash(message);
  await refreshDomains(['workers', 'routing', 'balancers', 'observatory']);
}

const pendingWorkerCommands = new Map<string, { id: string; workerName: string; actionLabel: string }>();

watch(workers, (list) => {
  if (pendingWorkerCommands.size === 0) return;
  for (const wk of list) {
    const pending = pendingWorkerCommands.get(wk.id);
    if (!pending || wk.lastCommandResult?.id !== pending.id) continue;
    pendingWorkerCommands.delete(wk.id);
    if (!wk.lastCommandResult.ok) {
      setFlash(
        wk.lastCommandResult.message ||
          `${pending.workerName}: ${pending.actionLabel} - ${t('agents.hub.commandFailed')}`,
        true,
      );
    }
    void refreshHealthOnly();
  }
});

function getWorkerCommandLabel(action: WorkerCommandAction): string {
  const labelMap: Record<WorkerCommandAction, string> = {
    restart_xray: t('agents.hub.cmdRestartXray'),
    upgrade_xray: t('agents.hub.cmdUpgradeXray'),
    restart_singbox: t('agents.hub.cmdRestartSingbox'),
    upgrade_singbox: t('agents.hub.cmdUpgradeSingbox'),
    upgrade_worker: t('agents.hub.cmdUpgradeWorker'),
    update_geodata: t('agents.hub.cmdUpdateGeodata'),
    run_netdiag: t('agents.hub.cmdRunNetdiag'),
    retry_config_sync: t('agents.hub.cmdRetryConfigSync'),
  };
  return labelMap[action];
}

async function sendWorkerCommand(
  wk: WorkerInfo,
  action: WorkerCommandAction,
  proxyPrefix = '',
  useMasterProxy = false,
) {
  commandBusyWorker.value = wk.id;
  try {
    const res = await sendAgentWorkerCommand<{ success: boolean; error?: string; command?: { id?: string } }>(wk.id, {
      action,
      proxyPrefix: useMasterProxy ? undefined : proxyPrefix.trim() || undefined,
      useMasterProxy: useMasterProxy || undefined,
    });
    if (!res.success) {
      setFlash(res.error || t('agents.hub.commandFailed'), true);
      return;
    }
    const label = getWorkerCommandLabel(action);
    if (res.command?.id) {
      pendingWorkerCommands.set(wk.id, { id: res.command.id, workerName: wk.name, actionLabel: label });
    }
    setFlash(t('agents.hub.commandDispatched', { name: wk.name, action: label }));
    if (
      action === 'upgrade_xray' ||
      action === 'upgrade_singbox' ||
      action === 'upgrade_worker' ||
      action === 'update_geodata'
    ) {
      upgradeModalOpen.value = false;
    }
    if (!isAgentStreamConnected.value) {
      scheduleDelayedRefresh(2500);
    }
  } catch (err) {
    setFlash(err instanceof Error ? err.message : String(err), true);
  } finally {
    commandBusyWorker.value = '';
  }
}

function openBatchUpgradeModal() {
  upgradeTargetWorker.value = null;
  upgradeModalOpen.value = true;
}

async function sendBatchUpgradeCommand(
  targetWorkers: WorkerInfo[],
  action: WorkerCommandAction,
  proxyPrefix = '',
  useMasterProxy = false,
) {
  const targets = targetWorkers.filter((w) => w.online);
  if (targets.length === 0 || batchCommandBusy.value) return;
  batchCommandBusy.value = true;
  try {
    const payload = {
      action,
      proxyPrefix: useMasterProxy ? undefined : proxyPrefix.trim() || undefined,
      useMasterProxy: useMasterProxy || undefined,
    };
    const label = getWorkerCommandLabel(action);
    const results = await Promise.allSettled(
      targets.map((wk) =>
        sendAgentWorkerCommand<{ success: boolean; error?: string; command?: { id?: string } }>(wk.id, payload),
      ),
    );
    let succeeded = 0;
    let failed = 0;
    results.forEach((result, index) => {
      const wk = targets[index];
      if (result.status === 'fulfilled' && result.value.success) {
        succeeded += 1;
        if (result.value.command?.id) {
          pendingWorkerCommands.set(wk.id, { id: result.value.command.id, workerName: wk.name, actionLabel: label });
        }
      } else {
        failed += 1;
      }
    });

    if (failed === 0) {
      setFlash(t('agents.hub.batchCommandDispatched', { count: succeeded, action: label }));
    } else if (succeeded > 0) {
      setFlash(t('agents.hub.batchCommandPartial', { succeeded, failed, action: label }), true);
    } else {
      setFlash(t('agents.hub.batchCommandFailed', { action: label }), true);
    }

    if (succeeded > 0) {
      upgradeModalOpen.value = false;
      if (!isAgentStreamConnected.value) {
        scheduleDelayedRefresh(2500);
      }
    }
  } finally {
    batchCommandBusy.value = false;
  }
}

function openNewOnboardModal() {
  editingDialWorker.value = null;
  onboardModalOpen.value = true;
}

function openEditDialWorker(wk: WorkerInfo) {
  editingDialWorker.value = wk;
  onboardModalOpen.value = true;
}

async function handleOnboardSaved(workerId?: string) {
  editingDialWorker.value = null;
  await refreshDomains(['workers', 'health']);
  if (workerId) {
    await selectWorker(workerId);
  }
}

async function handleReconnectWorker(wk: WorkerInfo) {
  commandBusyWorker.value = wk.id;
  try {
    const res = await reconnectAgentWorker<{ success: boolean; error?: string }>(wk.id);
    if (!res.success) {
      setFlash(res.error || t('agents.hub.reconnectFailed'), true);
      return;
    }
    setFlash(t('agents.hub.reconnectDispatched', { name: wk.name }));
    if (!isAgentStreamConnected.value) {
      scheduleDelayedRefresh(1200);
    }
  } catch (err) {
    setFlash(err instanceof Error ? err.message : String(err), true);
  } finally {
    commandBusyWorker.value = '';
  }
}

function openDeleteWorkerModal(wk: WorkerInfo) {
  deleteTargetWorker.value = wk;
  deleteWorkerModalOpen.value = true;
}

async function handleManualRefresh() {
  if (manualRefreshing.value) return;
  manualRefreshing.value = true;
  try {
    await refreshAll();
  } finally {
    manualRefreshing.value = false;
  }
}

async function handleWorkerDeleted(workerId: string) {
  deleteTargetWorker.value = null;
  if (selectedWorkerId.value === workerId) {
    selectedWorkerId.value = '';
    hostDetailOpen.value = false;
  }
  await refreshAll();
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
    loadCoreManagerModal,
    loadMasterOpsModals,
    loadDeleteWorkerModal,
    loadInboundListTab,
    loadHostOverridesTab,
    loadGlobalOutboundsTab,
    loadRoutingProfilesTab,
    loadDomainsCertsTab,
    loadNetDiagModal,
  ]);
}

function openCoreManagerFromMasterPopover() {
  masterPopoverOpen.value = false;
  coreManagerModalOpen.value = true;
}

function handleCoreManagerChanged() {
  agentStore.invalidateProbeCores();
  void refreshHealthOnly();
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
    const streamHealthy = liveEnabled.value && streamStatus.value === 'connected';
    if (!streamHealthy || resourcesDirty.value || !secondaryLoaded.value || hostDetailOpen.value) {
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

      const tab = activeMainTab.value;
      const criticalDomains: AgentRefreshDomain[] = ['workers', 'inbounds', 'health'];
      if (tab === 'endpoints') {
        criticalDomains.push('hosts');
      } else if (tab === 'outbounds') {
        criticalDomains.push('outbounds');
      } else if (tab === 'routing') {
        criticalDomains.push('routing', 'balancers', 'observatory');
      }

      void startSecondaryRefresh(new Set(criticalDomains));
      await refreshDomains(criticalDomains, { showMainLoading: true, signal: bootAbortController.signal });
      if (!unmounted && !bootAbortController.signal.aborted) {
        initialLoaded.value = true;
      }
    } else if (!unmounted) {
      initialLoaded.value = true;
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
          class="flex basis-full md:basis-auto md:flex-1 min-w-0 items-center justify-between md:justify-start gap-2 py-1.5"
          data-testid="agent-hub-detail-back-bar"
        >
          <div class="flex min-w-0 items-center gap-1">
            <button
              class="inline-flex shrink-0 items-center gap-1 rounded-md px-1.5 sm:px-2 py-1 text-xs sm:text-sm font-medium text-fg-muted hover:bg-active hover:text-fg transition-colors cursor-pointer"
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
                  class="inline-flex min-w-0 items-center gap-1.5 rounded-md px-1.5 sm:px-2 py-1 text-xs sm:text-sm font-semibold text-fg hover:bg-active data-[state=open]:bg-active transition-colors cursor-pointer"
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
              class="inline-flex min-w-0 items-center gap-1.5 px-1.5 sm:px-2 py-1 text-xs sm:text-sm font-semibold text-fg"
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
              class="inline-flex h-6 w-6 items-center justify-center rounded text-fg-muted hover:bg-active hover:text-fg transition-colors cursor-pointer"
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
              class="inline-flex h-6 w-6 items-center justify-center rounded text-fg-muted hover:bg-active hover:text-fg transition-colors cursor-pointer"
              type="button"
              @click="stepSelectedWorker(1)"
            >
              <ChevronRight class="h-3.5 w-3.5" />
            </button>
          </div>
        </div>

        <div
          v-else
          :ref="setMainTabsWrapperRef"
          class="relative basis-full md:basis-auto min-w-0 max-w-full md:flex-1 -mb-px"
        >
          <Tabs v-model="activeMainTab">
            <TabsList
              class="flex flex-nowrap justify-start"
              variant="underline"
              @mousedown.capture="handleMainTabsListMouseDown"
            >
              <TabsTrigger
                v-for="tab in mainTabs"
                :key="tab.id"
                :value="tab.id"
                class="group shrink-0"
                variant="underline"
                @click="handleMainTabClick(tab.id)"
                @focus="tab.id === 'domains' && prefetchLoader(loadDomainsCertsTab)"
                @mouseenter="tab.id === 'domains' && prefetchLoader(loadDomainsCertsTab)"
              >
                <component :is="tab.icon" class="hidden sm:block h-3.5 w-3.5 shrink-0" stroke-width="1.75" />
                <span class="truncate">{{ tab.label }}</span>
                <span
                  v-if="tab.count !== undefined"
                  :class="
                    tab.count > 0
                      ? 'rounded px-1.5 py-0.5 bg-active/80 text-fg-muted group-hover:bg-surface/90 group-data-[state=active]:bg-active group-data-[state=active]:text-fg'
                      : 'text-fg-subtle'
                  "
                  class="shrink-0 text-[11px] font-mono tabular-nums leading-none"
                >
                  {{ tab.count }}
                </span>
              </TabsTrigger>
            </TabsList>
          </Tabs>
          <div
            v-if="tabsCanScrollLeft"
            aria-hidden="true"
            class="pointer-events-none lg:hidden absolute inset-y-0 left-0 w-6 app-chrome-fade-left"
          />
          <div
            v-if="tabsCanScrollRight"
            aria-hidden="true"
            class="pointer-events-none lg:hidden absolute inset-y-0 right-0 w-7 app-chrome-fade-right"
          />
        </div>

        <!-- Right Zone: Compact Master Status Popover + Live WebSocket Push + Refresh -->
        <template #actions>
          <!-- Master Status Pill -->
          <span
            v-if="!initialLoaded"
            class="inline-flex h-7 items-center gap-1.5 px-2 rounded-md border text-xs bg-surface text-fg-muted border-line"
            data-testid="agent-hub-header-loading"
          >
            <Loader2 class="h-3 w-3 animate-spin shrink-0" />
            {{ t('agents.hub.connectingMaster') }}
          </span>
          <Popover v-else v-model:open="masterPopoverOpen">
            <PopoverTrigger as-child>
              <button
                :class="
                  health?.success
                    ? 'border-line bg-surface/80 text-fg-muted hover:border-line-strong hover:text-fg'
                    : 'border-status-warning-border bg-status-warning-bg text-status-warning'
                "
                class="inline-flex h-7 items-center gap-1.5 rounded-md border px-2 text-xs font-medium transition-colors cursor-pointer"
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
                  class="rounded px-1.5 py-0.5 text-[11px] font-medium"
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
              <div class="border-t border-line pt-2">
                <button
                  class="inline-flex h-7 w-full items-center justify-center gap-1.5 rounded-md border border-line bg-inset/60 px-2.5 text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors cursor-pointer"
                  data-testid="agent-hub-core-manager-btn"
                  type="button"
                  @click="openCoreManagerFromMasterPopover"
                >
                  <Cpu class="h-3.5 w-3.5 shrink-0" />
                  <span>{{ t('agents.hub.coreManager') }}</span>
                </button>
              </div>
            </PopoverContent>
          </Popover>

          <!-- Combined Live WebSocket Push + Refresh Pill -->
          <div class="inline-flex h-7 items-center rounded-md border border-line bg-surface/80 p-0.5 gap-0.5 shrink-0">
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
            <span aria-hidden="true" class="h-3.5 w-px bg-line/70" />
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
      <!-- 1. Hosts Workspace (Unified Master-Detail on All Viewports) -->
      <div v-if="activeMainTab === 'hosts'" class="w-full">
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
          @netdiag="
            (wk) => {
              netdiagTargetWorkerSnapshot = wk;
              netdiagModalOpen = true;
            }
          "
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

        <main v-if="hostDetailOpen" class="w-full space-y-4">
          <div
            v-if="!initialLoaded && !selectedWorker"
            class="rounded-md border border-line bg-surface card-shadow p-8 flex flex-col items-center justify-center gap-2 text-xs text-fg-muted"
            data-testid="agent-hub-loading"
          >
            <Loader2 class="h-5 w-5 animate-spin" />
            <span>{{ t('agents.hub.loadingCluster') }}</span>
          </div>

          <div
            v-else-if="!selectedWorker"
            class="rounded-md border border-line bg-surface card-shadow p-8 text-center text-xs text-fg-muted"
          >
            {{ t('agents.hub.emptyWorkersPrefix') }}<code class="px-1 py-0.5 rounded bg-hover">mihub-worker</code
            >{{ t('agents.hub.emptyWorkersSuffix') }}
          </div>

          <template v-else>
            <HostTelemetryBar
              :command-busy="commandBusyWorker === selectedWorker.id"
              :hide-ip="hidePublicIp"
              :worker="selectedWorker"
              @delete="openDeleteWorkerModal(selectedWorker)"
              @logs="
                logsModalWorker = selectedWorker;
                logsModalOpen = true;
              "
              @netdiag="
                netdiagTargetWorkerSnapshot = selectedWorker;
                netdiagModalOpen = true;
              "
              @preview="
                configPreviewWorker = selectedWorker;
                configPreviewModalOpen = true;
              "
              @reconnect="handleReconnectWorker(selectedWorker)"
              @restart="(action) => sendWorkerCommand(selectedWorker, action)"
              @retry-sync="sendWorkerCommand(selectedWorker, 'retry_config_sync')"
              @upgrade="
                upgradeTargetWorker = selectedWorker;
                upgradeModalOpen = true;
              "
              @edit-dial="openEditDialWorker(selectedWorker)"
              @quick-bind-dns="handleHostQuickBindDns(selectedWorker)"
              @ddns-synced="refreshDomains(['workers'])"
              @flash="setFlash"
            />

            <HostOverviewCard
              :inbounds="inbounds"
              :outbounds="outbounds"
              :routing-profiles="routingProfiles"
              :worker="selectedWorker"
              @flash="setFlash"
              @refresh="refreshDomains(['workers', 'routing', 'workerOutbounds'])"
              @update:outbounds="
                (list) => {
                  if (selectedWorker) {
                    agentStore.setWorkerOutbounds(selectedWorker.id, list);
                  }
                }
              "
              @manage-inbounds="jumpToInboundsForWorker"
              @deploy-template="openDeployTemplate"
              @manage-outbounds="activeMainTab = 'outbounds'"
              @manage-routing="activeMainTab = 'routing'"
              @preview-config="
                configPreviewWorker = selectedWorker;
                configPreviewModalOpen = true;
              "
            />
          </template>
        </main>
      </div>

      <!-- 2. Global Inbounds Table -->
      <section v-else-if="activeMainTab === 'inbounds'" class="w-full">
        <InboundListTab
          :filter-worker-id="inboundFilterWorkerId"
          :inbounds="inbounds"
          :workers="workers"
          @clone="openCloneInbound"
          @create="openCreateInbound"
          @edit="openEditInbound"
          @flash="setFlash"
          @open-profile="jumpToProfile"
          @refresh="refreshDomains(['workers', 'inbounds'])"
          @update:filter-worker-id="
            (id) => {
              inboundFilterWorkerId = id;
            }
          "
          @deploy-template="openDeployTemplate(inboundFilterWorkerId || undefined)"
        />
      </section>

      <!-- 3. External Host Overrides (Endpoints) -->
      <section v-else-if="activeMainTab === 'endpoints'" class="w-full">
        <HostOverridesTab
          :hosts="hostOverrides"
          :inbounds="inbounds"
          :workers="workers"
          @create="openCreateHostOverride"
          @edit="openEditHostOverride"
          @flash="setFlash"
          @refresh="refreshDomains(['workers', 'inbounds', 'hosts'])"
        />
      </section>

      <!-- 5. Global Reusable Outbounds Library -->
      <section v-else-if="activeMainTab === 'outbounds'" class="w-full">
        <GlobalOutboundsTab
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

      <!-- 6. Global Routing Profiles, Balancers & Route Tester -->
      <section v-else-if="activeMainTab === 'routing'" class="w-full">
        <RoutingProfilesTab
          :balancers="balancers"
          :inbounds="inbounds"
          :observatory="observatory"
          :profiles="routingProfiles"
          :workers="workers"
          @clone="openCloneRoutingProfile"
          @create="openCreateRoutingProfile"
          @edit="openEditRoutingProfile"
          @flash="setFlash"
          @refresh="refreshDomains(['workers', 'routing', 'balancers', 'observatory'])"
          @create-balancer="openCreateBalancer"
          @edit-balancer="openEditBalancer"
        />
      </section>

      <!-- 7. Cloudflare Domains & DNS-01 Certificates (Lazy-mounted & state-preserved) -->
      <section v-if="domainsTabMounted" v-show="activeMainTab === 'domains'" class="w-full">
        <DomainsCertsTab
          ref="domainsTabRef"
          v-model:sub-tab="activeDomainsSubTab"
          :hide-ip="hidePublicIp"
          :live-connected="isAgentStreamConnected"
          :pending-quick-bind-request="pendingQuickBindRequest"
          :workers="workers"
          @flash="setFlash"
          @refresh-workers="refreshDomains(['workers', 'inbounds'])"
        />
      </section>
    </div>

    <InboundEditorModal
      v-if="lazyModals.inbound"
      v-model:show="inboundModalOpen"
      :cloning-inbound="cloningInbound"
      :default-worker-id="inboundFilterWorkerId || selectedWorker?.id || ''"
      :editing-inbound="editingInbound"
      :hide-ip="hidePublicIp"
      :inbounds-count="inbounds.length"
      :workers="workers"
      @flash="setFlash"
      @saved="handleInboundSaved"
      @refresh-workers="refreshDomains(['workers', 'inbounds'])"
      @open-dns-certs="
        inboundModalOpen = false;
        openDomainsTab('certs');
      "
    />
    <InboundTemplateModal
      v-if="lazyModals.template"
      v-model:show="templateModalOpen"
      :default-worker-ids="templateDefaultWorkerIds"
      :hide-ip="hidePublicIp"
      :workers="workers"
      @deployed="handleTemplateDeployed"
      @flash="setFlash"
      @open-dns-certs="
        templateModalOpen = false;
        openDomainsTab('certs');
      "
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
    <CoreManagerModal
      v-if="lazyModals.coreManager"
      v-model:show="coreManagerModalOpen"
      @changed="handleCoreManagerChanged"
      @flash="setFlash"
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
    <NetDiagModal
      v-if="lazyModals.netdiag"
      v-model:show="netdiagModalOpen"
      :live-connected="isAgentStreamConnected"
      :worker="netdiagTargetWorker"
      @flash="setFlash"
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
  </div>
</template>

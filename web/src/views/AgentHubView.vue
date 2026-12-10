<script lang="ts" setup>
import { computed, defineAsyncComponent, onMounted, onUnmounted, ref, watch, type Component } from 'vue';
import { storeToRefs } from 'pinia';
import {
  Activity,
  ArrowLeft,
  Check,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  Copy,
  Cpu,
  Globe,
  Globe2,
  Layers,
  Loader2,
  MoreHorizontal,
  Network,
  RefreshCw,
  Route,
  Server,
  Users,
} from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import {
  deleteAgentWorker,
  fetchAgentBalancers,
  fetchAgentHealth,
  fetchAgentHosts,
  fetchAgentInbounds,
  fetchAgentObservatory,
  fetchAgentOutbounds,
  fetchAgentRoutingProfiles,
  fetchAgentUsers,
  fetchAgentWorkerOutbounds,
  fetchAgentWorkers,
  reconnectAgentWorker,
  sendAgentWorkerCommand,
} from '@/lib/agent-api.js';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu/index.js';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover/index.js';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip/index.js';
import WorkspaceTopBar from '@/components/layout/WorkspaceTopBar.vue';
import HostSidebar from '@/components/agents/HostSidebar.vue';
import HostTelemetryBar from '@/components/agents/HostTelemetryBar.vue';
import HostOverviewCard from '@/components/agents/HostOverviewCard.vue';
import InboundListTab from '@/components/agents/InboundListTab.vue';
import UserListTab from '@/components/agents/UserListTab.vue';
import HostOverridesTab from '@/components/agents/HostOverridesTab.vue';
import GlobalOutboundsTab from '@/components/agents/GlobalOutboundsTab.vue';
import RoutingProfilesTab from '@/components/agents/RoutingProfilesTab.vue';
import { BLURRED_IP_CLASS, getPublicHostText, HIDE_IP_STORAGE_KEY } from '@/components/agents/constants.js';
import { API_ENDPOINTS } from '@/constants/api-endpoints.js';
import { useScrollableTabs } from '@/composables/useScrollableTabs.js';
import { useLazyModals } from '@/composables/useLazyModal.js';
import { scheduleIdlePrefetch } from '@/utils/prefetch.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import { readRawPreference, writeRawPreference } from '@/utils/local-preference.js';
import { notifyAppDataStale } from '@/utils/data-stale-bus.js';
import { ensureAgentUserProfile } from '@/lib/api.js';
import { useAgentStore, type AgentMainTab, type AgentPanelStreamEvent } from '@/stores/useAgentStore.js';
import { useDataStore } from '@/stores/useDataStore.js';
import { useSettingsStore } from '@/stores/useSettingsStore.js';
import { useToastStore } from '@/stores/useToastStore.js';
import type { ProfileConfig } from '@/core/types.js';
import type {
  BalancerSpec,
  GlobalOutboundSpec,
  HealthInfo,
  HostOverrideSpec,
  InboundSpec,
  ObservatoryConfig,
  OutboundSpec,
  RoutingProfileSpec,
  UserInboundLink,
  UserSpec,
  WorkerCommandAction,
  WorkerInfo,
} from '@/components/agents/types.js';

import { ensureCoreCapabilitiesLoaded } from '@/components/agents/modals/inbound-editor/coreCapabilities.js';

const toastStore = useToastStore();
const agentStore = useAgentStore();
const dataStore = useDataStore();
const settingsStore = useSettingsStore();
const { t } = useI18n();

const loadQRCodeModal = () => import('@/components/modals/QRCodeModal.vue');
const loadCopyLinkModal = () => import('@/components/modals/CopyLinkModal.vue');
const loadInboundEditorModal = () => import('@/components/agents/modals/InboundEditorModal.vue');
const loadInboundTemplateModal = () => import('@/components/agents/modals/InboundTemplateModal.vue');
const loadUserEditorModal = () => import('@/components/agents/modals/UserEditorModal.vue');
const loadHostOverrideModal = () => import('@/components/agents/modals/HostOverrideModal.vue');
const loadGlobalOutboundModal = () => import('@/components/agents/modals/GlobalOutboundModal.vue');
const loadRoutingProfileEditorModal = () => import('@/components/agents/modals/RoutingProfileEditorModal.vue');
const loadBalancerEditorModal = () => import('@/components/agents/modals/BalancerEditorModal.vue');
const loadCoreManagerModal = () => import('@/components/agents/modals/CoreManagerModal.vue');
const loadDiagnosticsModal = () => import('@/components/agents/modals/DiagnosticsModal.vue');
const loadOnboardHostModal = () => import('@/components/agents/modals/OnboardHostModal.vue');
const loadHostGroupsModal = () => import('@/components/agents/modals/HostGroupsModal.vue');
const loadWorkerLogsModal = () => import('@/components/agents/modals/WorkerLogsModal.vue');
const loadMasterOpsModals = () => import('@/components/agents/modals/MasterOpsModals.vue');
const loadDomainsCertsTab = () => import('@/components/agents/DomainsCertsTab.vue');
const loadNetDiagModal = () => import('@/components/agents/modals/NetDiagModal.vue');

const QRCodeModal = defineAsyncComponent(loadQRCodeModal);
const CopyLinkModal = defineAsyncComponent(loadCopyLinkModal);
const InboundEditorModal = defineAsyncComponent(loadInboundEditorModal);
const InboundTemplateModal = defineAsyncComponent(loadInboundTemplateModal);
const UserEditorModal = defineAsyncComponent(loadUserEditorModal);
const HostOverrideModal = defineAsyncComponent(loadHostOverrideModal);
const GlobalOutboundModal = defineAsyncComponent(loadGlobalOutboundModal);
const RoutingProfileEditorModal = defineAsyncComponent(loadRoutingProfileEditorModal);
const BalancerEditorModal = defineAsyncComponent(loadBalancerEditorModal);
const CoreManagerModal = defineAsyncComponent(loadCoreManagerModal);
const DiagnosticsModal = defineAsyncComponent(loadDiagnosticsModal);
const OnboardHostModal = defineAsyncComponent(loadOnboardHostModal);
const HostGroupsModal = defineAsyncComponent(loadHostGroupsModal);
const WorkerLogsModal = defineAsyncComponent(loadWorkerLogsModal);
const MasterOpsModals = defineAsyncComponent(loadMasterOpsModals);
const DomainsCertsTab = defineAsyncComponent(loadDomainsCertsTab);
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
  workerGroups,
  selectedWorkerId,
  hostDetailOpen,
  activeMainTab,
  activeDomainsSubTab,
  inbounds,
  users,
  hostOverrides,
  globalOutbounds,
  routingProfiles,
  balancers,
  observatory,
  outboundsByWorker,
  liveEnabled,
} = storeToRefs(agentStore);
const orderedWorkerIds = ref<string[]>([]);
const {
  wrapperRef: mainTabsWrapperRef,
  canScrollLeft: tabsCanScrollLeft,
  canScrollRight: tabsCanScrollRight,
  updateScrollHints: updateTabsScrollHints,
} = useScrollableTabs(activeMainTab);
const inboundFilterWorkerId = ref('');
const userFilterInboundId = ref('');

const mainTabs = computed<Array<{ id: AgentMainTab; label: string; icon: Component; count?: number }>>(() => [
  { id: 'hosts', label: t('agents.hub.tabHosts'), icon: Server, count: workers.value.length },
  { id: 'inbounds', label: t('agents.hub.tabInbounds'), icon: Layers, count: inbounds.value.length },
  { id: 'users', label: t('agents.hub.tabUsers'), icon: Users, count: users.value.length },
  { id: 'endpoints', label: t('agents.hub.tabEndpoints'), icon: Network, count: hostOverrides.value.length },
  { id: 'outbounds', label: t('agents.hub.tabOutbounds'), icon: Globe2, count: globalOutbounds.value.length },
  { id: 'routing', label: t('agents.hub.tabRouting'), icon: Route, count: routingProfiles.value.length },
  { id: 'domains', label: t('agents.hub.domainCerts'), icon: Globe },
]);

// Modals & control state
const coreManagerModalOpen = ref(false);
const diagnosticsModalOpen = ref(false);
const onboardModalOpen = ref(false);
const editingDialWorker = ref<WorkerInfo | null>(null);
const hostGroupsModalOpen = ref(false);
const inboundModalOpen = ref(false);
const editingInbound = ref<InboundSpec | null>(null);
const cloningInbound = ref<InboundSpec | null>(null);
const templateModalOpen = ref(false);
const templateDefaultWorkerIds = ref<string[]>([]);
const userModalOpen = ref(false);
const editingUser = ref<UserSpec | null>(null);
const userModalInitialTab = ref<'basic' | 'inbounds'>('basic');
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
const upgradeModalOpen = ref(false);
const upgradeTargetWorker = ref<WorkerInfo | null>(null);
const logsModalOpen = ref(false);
const logsModalWorker = ref<WorkerInfo | null>(null);
const qrModalOpen = ref(false);
const qrModalUrl = ref('');
const qrModalTitle = ref('');
const copyLinkModalOpen = ref(false);
const copyLinkProfile = ref<ProfileConfig | null>(null);
const boundProfileMap = computed<Record<string, { id: string; name: string; linkId?: string }>>(() => {
  const map: Record<string, { id: string; name: string; linkId?: string }> = {};
  for (const p of dataStore.profiles || []) {
    const uid = typeof p.agentUserId === 'string' ? p.agentUserId.trim() : '';
    if (uid) {
      map[uid] = { id: p.id, name: p.name, linkId: p.linkId };
    }
  }
  return map;
});
const deleteWorkerModalOpen = ref(false);
const deleteTargetWorker = ref<WorkerInfo | null>(null);
const deleteRevokeReconnect = ref(false);
const deleteUninstallPurge = ref(false);
const uninstallCmdCopied = ref(false);
let uninstallCopyTimer: ReturnType<typeof setTimeout> | null = null;
const deletingWorker = ref(false);

const deleteUninstallCommand = computed(() =>
  deleteUninstallPurge.value
    ? 'sudo /usr/local/bin/mihub-worker uninstall --purge'
    : 'sudo /usr/local/bin/mihub-worker uninstall',
);
const domainsTabMounted = ref(activeMainTab.value === 'domains');
const domainsTabRef = ref<{ refresh: () => Promise<void>; openQuickBindForWorker?: (workerId: string) => void } | null>(
  null,
);
const pendingQuickBindRequest = ref<{ workerId: string; seq: number } | null>(null);
let quickBindSeq = 0;
const netdiagModalOpen = ref(false);
const netdiagTargetWorker = ref<WorkerInfo | null>(null);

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
  user: userModalOpen,
  hostOverride: hostOverrideModalOpen,
  globalOutbound: globalOutboundModalOpen,
  routingProfile: routingProfileModalOpen,
  balancer: balancerModalOpen,
  coreManager: coreManagerModalOpen,
  diagnostics: diagnosticsModalOpen,
  onboard: onboardModalOpen,
  hostGroups: hostGroupsModalOpen,
  workerLogs: () => logsModalOpen.value || upgradeModalOpen.value,
  netdiag: netdiagModalOpen,
  configPreview: configPreviewModalOpen,
  qr: qrModalOpen,
  copyLink: copyLinkModalOpen,
});

function toggleHidePublicIp() {
  hidePublicIp.value = !hidePublicIp.value;
  writeRawPreference(HIDE_IP_STORAGE_KEY, hidePublicIp.value ? '1' : '0');
}

const sseStatus = ref<'connected' | 'reconnecting' | 'paused'>('paused');
const isPageVisible = ref(typeof document === 'undefined' ? true : document.visibilityState === 'visible');
let eventSource: EventSource | null = null;
let reconnectTimer: ReturnType<typeof setTimeout> | null = null;
let reconnectDelayMs = 2000;
let hasEverConnected = false;
let unmounted = false;
let resourceRefreshAbortController: AbortController | null = null;
let bootAbortController: AbortController | null = null;
let secondaryAbortController: AbortController | null = null;
let activeRevalidations = 0;
const pendingRefreshTimers = new Set<ReturnType<typeof setTimeout>>();

function beginRevalidation() {
  activeRevalidations += 1;
  isRevalidating.value = true;
}

function endRevalidation() {
  activeRevalidations = Math.max(0, activeRevalidations - 1);
  if (activeRevalidations === 0) {
    isRevalidating.value = false;
  }
}

function scheduleDelayedRefresh(delayMs: number) {
  const timer = setTimeout(() => {
    pendingRefreshTimers.delete(timer);
    if (!unmounted) {
      void refreshDomains(['workers', 'health']);
    }
  }, delayMs);
  pendingRefreshTimers.add(timer);
}

function abortInFlightResourceRefresh() {
  if (resourceRefreshAbortController) {
    resourceRefreshAbortController.abort();
    resourceRefreshAbortController = null;
  }
}

const anyModalOpen = computed(
  () =>
    coreManagerModalOpen.value ||
    diagnosticsModalOpen.value ||
    onboardModalOpen.value ||
    hostGroupsModalOpen.value ||
    inboundModalOpen.value ||
    templateModalOpen.value ||
    userModalOpen.value ||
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

const shouldStream = computed(
  () => initialLoaded.value && liveEnabled.value && Boolean(endpoint.value) && isPageVisible.value,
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

function handleMainTabClick(tabId: (typeof mainTabs.value)[number]['id']) {
  if (tabId === 'hosts' && activeMainTab.value === 'hosts' && hostDetailOpen.value) {
    hostDetailOpen.value = false;
  }
}

watch(activeMainTab, (tab) => {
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

async function refreshHealthOnly() {
  try {
    const hRes = await fetchAgentHealth<HealthInfo>();
    if (hRes) health.value = hRes;
  } catch {
    // ignore background health refresh errors
  }
}

function setFlash(msg: string, isError = false) {
  if (!msg) return;
  toastStore.showToast(msg, isError ? 'error' : 'success');
}

async function loadConfig(force = false) {
  try {
    await agentStore.loadConfig(force);
  } catch (err) {
    if (!unmounted) {
      setFlash(err instanceof Error ? err.message : String(err), true);
    }
  }
}

async function loadWorkerNetworkConfig(workerId: string) {
  if (!workerId) {
    return;
  }
  try {
    const oRes = await fetchAgentWorkerOutbounds<{ success: boolean; outbounds?: OutboundSpec[] }>(workerId);
    if (unmounted) return;
    agentStore.setWorkerOutbounds(workerId, Array.isArray(oRes.outbounds) ? oRes.outbounds : []);
  } catch (err) {
    if (!unmounted) {
      setFlash(err instanceof Error ? err.message : String(err), true);
    }
  }
}

type AgentRefreshDomain =
  | 'workers'
  | 'inbounds'
  | 'users'
  | 'hosts'
  | 'outbounds'
  | 'routing'
  | 'balancers'
  | 'observatory'
  | 'health'
  | 'workerOutbounds';

async function loadSecondaryResources(signal?: AbortSignal, skipDomains: ReadonlySet<AgentRefreshDomain> = new Set()) {
  try {
    const needUsers = !skipDomains.has('users');
    const needHosts = !skipDomains.has('hosts');
    const needOutbounds = !skipDomains.has('outbounds');
    const needRouting = !skipDomains.has('routing');
    const needBalancers = !skipDomains.has('balancers');
    const needObservatory = !skipDomains.has('observatory');

    const [uRes, hostRes, gobRes, rpRes, balRes, obsRes] = await Promise.all([
      needUsers
        ? fetchAgentUsers<{ success: boolean; users?: UserSpec[] }>(signal).catch(() => ({
            success: false,
            users: undefined,
          }))
        : Promise.resolve({ success: false, users: undefined }),
      needHosts
        ? fetchAgentHosts<{ success: boolean; hosts?: HostOverrideSpec[] }>(signal).catch(() => ({
            success: false,
            hosts: undefined,
          }))
        : Promise.resolve({ success: false, hosts: undefined }),
      needOutbounds
        ? fetchAgentOutbounds<{ success: boolean; outbounds?: GlobalOutboundSpec[] }>(signal).catch(() => ({
            success: false,
            outbounds: undefined,
          }))
        : Promise.resolve({ success: false, outbounds: undefined }),
      needRouting
        ? fetchAgentRoutingProfiles<{ success: boolean; profiles?: RoutingProfileSpec[] }>(signal).catch(() => ({
            success: false,
            profiles: undefined,
          }))
        : Promise.resolve({ success: false, profiles: undefined }),
      needBalancers
        ? fetchAgentBalancers<{ success: boolean; balancers?: BalancerSpec[] }>(signal).catch(() => ({
            success: false,
            balancers: undefined,
          }))
        : Promise.resolve({ success: false, balancers: undefined }),
      needObservatory
        ? fetchAgentObservatory<{ success: boolean; observatory?: ObservatoryConfig }>().catch(() => ({
            success: false,
            observatory: undefined,
          }))
        : Promise.resolve({ success: false, observatory: undefined }),
    ]);

    if (signal?.aborted || unmounted) return;
    if (Array.isArray(uRes.users)) users.value = uRes.users;
    if (Array.isArray(hostRes.hosts)) hostOverrides.value = hostRes.hosts;
    if (Array.isArray(gobRes.outbounds)) globalOutbounds.value = gobRes.outbounds;
    if (Array.isArray(rpRes.profiles)) routingProfiles.value = rpRes.profiles;
    if (Array.isArray(balRes.balancers)) balancers.value = balRes.balancers;
    if (obsRes.observatory) observatory.value = obsRes.observatory;
    secondaryLoaded.value = true;
  } catch {
    // Background secondary hydration is best-effort
  }
}

async function refreshDomains(
  domains: AgentRefreshDomain[],
  options: { showMainLoading?: boolean; signal?: AbortSignal } = {},
) {
  if (domains.length === 0) return;
  const want = new Set(domains);
  const { showMainLoading = false, signal } = options;

  if (showMainLoading) {
    loadingData.value = true;
  } else {
    beginRevalidation();
  }

  try {
    const workersPromise = want.has('workers')
      ? fetchAgentWorkers<{ success: boolean; workers?: WorkerInfo[]; groups?: string[] }>(signal)
      : Promise.resolve(null);
    const inboundsPromise = want.has('inbounds')
      ? fetchAgentInbounds<{ success: boolean; inbounds?: InboundSpec[] }>(signal)
      : Promise.resolve(null);
    const usersPromise = want.has('users')
      ? fetchAgentUsers<{ success: boolean; users?: UserSpec[] }>(signal).catch(() => ({
          success: false,
          users: undefined,
        }))
      : Promise.resolve(null);
    const hostsPromise = want.has('hosts')
      ? fetchAgentHosts<{ success: boolean; hosts?: HostOverrideSpec[] }>(signal).catch(() => ({
          success: false,
          hosts: undefined,
        }))
      : Promise.resolve(null);
    const outboundsPromise = want.has('outbounds')
      ? fetchAgentOutbounds<{ success: boolean; outbounds?: GlobalOutboundSpec[] }>(signal).catch(() => ({
          success: false,
          outbounds: undefined,
        }))
      : Promise.resolve(null);
    const routingPromise = want.has('routing')
      ? fetchAgentRoutingProfiles<{ success: boolean; profiles?: RoutingProfileSpec[] }>(signal).catch(() => ({
          success: false,
          profiles: undefined,
        }))
      : Promise.resolve(null);
    const balancersPromise = want.has('balancers')
      ? fetchAgentBalancers<{ success: boolean; balancers?: BalancerSpec[] }>(signal).catch(() => ({
          success: false,
          balancers: undefined,
        }))
      : Promise.resolve(null);
    const observatoryPromise = want.has('observatory')
      ? fetchAgentObservatory<{ success: boolean; observatory?: ObservatoryConfig }>().catch(() => ({
          success: false,
          observatory: undefined,
        }))
      : Promise.resolve(null);
    const healthPromise = want.has('health') ? fetchAgentHealth<HealthInfo>().catch(() => null) : Promise.resolve(null);

    const [wRes, iRes, uRes, hostRes, gobRes, rpRes, balRes, obsRes, hRes] = await Promise.all([
      workersPromise,
      inboundsPromise,
      usersPromise,
      hostsPromise,
      outboundsPromise,
      routingPromise,
      balancersPromise,
      observatoryPromise,
      healthPromise,
    ]);

    if (signal?.aborted || unmounted) {
      return;
    }

    if (hRes) health.value = hRes;
    if (wRes) {
      workers.value = Array.isArray(wRes.workers) ? wRes.workers : [];
      if (Array.isArray(wRes.groups)) {
        workerGroups.value = wRes.groups;
      }
      agentStore.syncSelectedWorker(workers.value);
    }
    if (iRes) {
      inbounds.value = Array.isArray(iRes.inbounds) ? iRes.inbounds : [];
    }
    if (uRes && Array.isArray(uRes.users)) {
      users.value = uRes.users;
    }
    if (hostRes && Array.isArray(hostRes.hosts)) {
      hostOverrides.value = hostRes.hosts;
    }
    if (gobRes && Array.isArray(gobRes.outbounds)) {
      globalOutbounds.value = gobRes.outbounds;
    }
    if (rpRes && Array.isArray(rpRes.profiles)) {
      routingProfiles.value = rpRes.profiles;
    }
    if (balRes && Array.isArray(balRes.balancers)) {
      balancers.value = balRes.balancers;
    }
    if (obsRes && obsRes.observatory) {
      observatory.value = obsRes.observatory;
    }
    if (
      want.has('users') &&
      want.has('hosts') &&
      want.has('outbounds') &&
      want.has('routing') &&
      want.has('balancers') &&
      want.has('observatory')
    ) {
      secondaryLoaded.value = true;
    }

    if (want.has('workerOutbounds') && hostDetailOpen.value && selectedWorker.value) {
      await loadWorkerNetworkConfig(selectedWorker.value.id);
    }
  } catch (err) {
    if (!signal?.aborted && !unmounted) {
      setFlash(err instanceof Error ? err.message : String(err), true);
    }
  } finally {
    if (showMainLoading) {
      loadingData.value = false;
    } else {
      endRevalidation();
    }
  }
}

async function refreshAll() {
  const domains: AgentRefreshDomain[] = [
    'workers',
    'inbounds',
    'users',
    'hosts',
    'outbounds',
    'routing',
    'balancers',
    'observatory',
    'health',
  ];
  if (hostDetailOpen.value) {
    domains.push('workerOutbounds');
  }
  await refreshDomains(domains, { showMainLoading: true });
  if (activeMainTab.value === 'domains') {
    await domainsTabRef.value?.refresh();
  }
}

function applyStreamWorkers(payload: AgentPanelStreamEvent) {
  agentStore.applyStreamWorkers(payload);
}

async function silentRefreshResources(force = false) {
  if (
    !endpoint.value ||
    (!force && resourceRefreshAbortController !== null) ||
    loadingData.value ||
    anyModalOpen.value ||
    !isPageVisible.value
  ) {
    return;
  }
  abortInFlightResourceRefresh();
  const controller = new AbortController();
  const { signal } = controller;
  resourceRefreshAbortController = controller;
  const tab = activeMainTab.value;
  try {
    const emptyResult = <T extends Record<string, unknown>>(fallback: T): Promise<T> => Promise.resolve(fallback);
    const needInbounds = tab === 'hosts' || tab === 'inbounds' || tab === 'users' || tab === 'endpoints';
    const inboundsReq = needInbounds
      ? fetchAgentInbounds<{ success: boolean; inbounds?: InboundSpec[] }>(signal)
      : emptyResult<{ success: boolean; inbounds?: InboundSpec[] }>({ success: false });
    const usersReq =
      tab === 'users'
        ? fetchAgentUsers<{ success: boolean; users?: UserSpec[] }>(signal).catch(() => ({
            success: false,
            users: undefined,
          }))
        : emptyResult<{ success: boolean; users?: UserSpec[] }>({ success: false, users: undefined });
    const hostsReq =
      tab === 'endpoints'
        ? fetchAgentHosts<{ success: boolean; hosts?: HostOverrideSpec[] }>(signal).catch(() => ({
            success: false,
            hosts: undefined,
          }))
        : emptyResult<{ success: boolean; hosts?: HostOverrideSpec[] }>({ success: false, hosts: undefined });
    const outboundsReq =
      tab === 'outbounds'
        ? fetchAgentOutbounds<{ success: boolean; outbounds?: GlobalOutboundSpec[] }>(signal).catch(() => ({
            success: false,
            outbounds: undefined,
          }))
        : emptyResult<{ success: boolean; outbounds?: GlobalOutboundSpec[] }>({
            success: false,
            outbounds: undefined,
          });
    const routingReq =
      tab === 'routing'
        ? fetchAgentRoutingProfiles<{ success: boolean; profiles?: RoutingProfileSpec[] }>(signal).catch(() => ({
            success: false,
            profiles: undefined,
          }))
        : emptyResult<{ success: boolean; profiles?: RoutingProfileSpec[] }>({
            success: false,
            profiles: undefined,
          });
    const balancersReq =
      tab === 'routing'
        ? fetchAgentBalancers<{ success: boolean; balancers?: BalancerSpec[] }>(signal).catch(() => ({
            success: false,
            balancers: undefined,
          }))
        : emptyResult<{ success: boolean; balancers?: BalancerSpec[] }>({
            success: false,
            balancers: undefined,
          });

    const [iRes, uRes, hostRes, gobRes, rpRes, balRes] = await Promise.all([
      inboundsReq,
      usersReq,
      hostsReq,
      outboundsReq,
      routingReq,
      balancersReq,
    ]);
    if (signal.aborted || resourceRefreshAbortController !== controller) {
      return;
    }
    if (Array.isArray(iRes.inbounds)) {
      inbounds.value = iRes.inbounds;
    }
    if (Array.isArray(uRes.users)) {
      users.value = uRes.users;
    }
    if (Array.isArray(hostRes.hosts)) {
      hostOverrides.value = hostRes.hosts;
    }
    if (Array.isArray(gobRes.outbounds)) {
      globalOutbounds.value = gobRes.outbounds;
    }
    if (Array.isArray(rpRes.profiles)) {
      routingProfiles.value = rpRes.profiles;
    }
    if (Array.isArray(balRes.balancers)) {
      balancers.value = balRes.balancers;
    }
  } catch {
    // Silent background refresh avoids overwriting active flash banners
  } finally {
    if (resourceRefreshAbortController === controller) {
      resourceRefreshAbortController = null;
    }
  }
}

async function revalidateOnReturn() {
  if (!endpoint.value || unmounted) return;
  beginRevalidation();
  try {
    const tasks: Array<Promise<unknown>> = [silentRefreshResources(true), refreshHealthOnly()];
    if (!liveEnabled.value) {
      tasks.push(refreshDomains(['workers']));
    }
    if (hostDetailOpen.value && selectedWorker.value) {
      tasks.push(loadWorkerNetworkConfig(selectedWorker.value.id));
    }
    if (!secondaryLoaded.value) {
      secondaryAbortController?.abort();
      secondaryAbortController = new AbortController();
      tasks.push(loadSecondaryResources(secondaryAbortController.signal));
    }
    await Promise.all(tasks);
  } finally {
    endRevalidation();
  }
}

function closeEventStream() {
  if (reconnectTimer !== null) {
    clearTimeout(reconnectTimer);
    reconnectTimer = null;
  }
  if (eventSource) {
    eventSource.close();
    eventSource = null;
  }
  if (!shouldStream.value || unmounted) {
    sseStatus.value = 'paused';
  }
}

function connectEventStream() {
  closeEventStream();
  if (!shouldStream.value || unmounted || typeof EventSource === 'undefined') {
    sseStatus.value = 'paused';
    return;
  }

  sseStatus.value = 'reconnecting';
  const es = new EventSource(API_ENDPOINTS.AGENT_EVENTS, { withCredentials: true });
  eventSource = es;

  es.addEventListener('ready', (evt: MessageEvent<string>) => {
    if (eventSource !== es || unmounted) return;
    const wasReconnecting = hasEverConnected;
    hasEverConnected = true;
    reconnectDelayMs = 2000;
    sseStatus.value = 'connected';
    try {
      const parsed = JSON.parse(evt.data) as AgentPanelStreamEvent;
      applyStreamWorkers(parsed);
    } catch {
      // ignore malformed frame
    }
    if (wasReconnecting && !anyModalOpen.value && isPageVisible.value) {
      void silentRefreshResources();
    }
  });

  es.addEventListener('update', (evt: MessageEvent<string>) => {
    if (eventSource !== es || unmounted) return;
    sseStatus.value = 'connected';
    try {
      const parsed = JSON.parse(evt.data) as AgentPanelStreamEvent;
      applyStreamWorkers(parsed);
      if (parsed.resourcesChanged) {
        notifyAppDataStale();
        if (!anyModalOpen.value && isPageVisible.value) {
          void silentRefreshResources();
        }
      }
    } catch {
      // ignore malformed frame
    }
  });

  es.onerror = () => {
    es.close();
    if (eventSource === es) {
      eventSource = null;
    }
    if (!shouldStream.value || unmounted) {
      sseStatus.value = 'paused';
      return;
    }
    sseStatus.value = 'reconnecting';
    const delay = reconnectDelayMs;
    reconnectDelayMs = Math.min(reconnectDelayMs * 2, 15000);
    reconnectTimer = setTimeout(() => {
      reconnectTimer = null;
      if (shouldStream.value && !unmounted) {
        connectEventStream();
      }
    }, delay);
  };
}

watch(
  shouldStream,
  (active) => {
    if (active) {
      connectEventStream();
    } else {
      closeEventStream();
    }
  },
  { immediate: true },
);

function handleVisibilityChange() {
  const visible = document.visibilityState === 'visible';
  const wasHidden = !isPageVisible.value;
  isPageVisible.value = visible;
  if (visible && wasHidden && liveEnabled.value && endpoint.value && !anyModalOpen.value) {
    void silentRefreshResources();
  }
}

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
  await refreshDomains(['workers', 'inbounds', 'users']);
}

function openCreateUser() {
  editingUser.value = null;
  userModalInitialTab.value = 'basic';
  userModalOpen.value = true;
}

function openEditUser(user: UserSpec, initialTab: 'basic' | 'inbounds' = 'basic') {
  editingUser.value = user;
  userModalInitialTab.value = initialTab;
  userModalOpen.value = true;
}

async function handleUserSaved(_userId: string | undefined, message: string) {
  setFlash(message);
  await refreshDomains(['workers', 'inbounds', 'users']);
}

function jumpToUsersForInbound(inboundId: string) {
  userFilterInboundId.value = inboundId;
  activeMainTab.value = 'users';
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
  await refreshDomains(['workers', 'inbounds', 'users']);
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

function openUserQr(user: UserSpec, link: UserInboundLink) {
  if (!link.shareLink) {
    setFlash(t('agents.hub.noUserShareLink'), true);
    return;
  }
  qrModalTitle.value = `${link.remark || link.inboundId} - ${user.email}`;
  qrModalUrl.value = link.shareLink;
  qrModalOpen.value = true;
}

async function openUserSubscription(user: UserSpec) {
  try {
    const res = await ensureAgentUserProfile(user.id);
    if (!res?.success || !res.data) {
      setFlash(t('agents.users.dedicatedSubFailed'), true);
      return;
    }
    copyLinkProfile.value = res.data;
    copyLinkModalOpen.value = true;
    notifyAppDataStale();
    void dataStore.fetchData(true, { silent: true, background: true });
  } catch (err) {
    setFlash(err instanceof Error ? err.message : t('agents.users.dedicatedSubFailed'), true);
  }
}

async function sendWorkerCommand(
  wk: WorkerInfo,
  action: WorkerCommandAction,
  proxyPrefix = '',
  useMasterProxy = false,
) {
  commandBusyWorker.value = wk.id;
  try {
    const res = await sendAgentWorkerCommand<{ success: boolean; error?: string }>(wk.id, {
      action,
      proxyPrefix: useMasterProxy ? undefined : proxyPrefix.trim() || undefined,
      useMasterProxy: useMasterProxy || undefined,
    });
    if (!res.success) {
      setFlash(res.error || t('agents.hub.commandFailed'), true);
      return;
    }
    const labelMap: Record<WorkerCommandAction, string> = {
      restart_xray: t('agents.hub.cmdRestartXray'),
      upgrade_xray: t('agents.hub.cmdUpgradeXray'),
      restart_singbox: t('agents.hub.cmdRestartSingbox'),
      upgrade_singbox: t('agents.hub.cmdUpgradeSingbox'),
      upgrade_worker: t('agents.hub.cmdUpgradeWorker'),
      update_geodata: t('agents.hub.cmdUpdateGeodata'),
      run_netdiag: t('agents.hub.cmdRunNetdiag'),
    };
    const label = labelMap[action];
    setFlash(t('agents.hub.commandDispatched', { name: wk.name, action: label }));
    if (
      action === 'upgrade_xray' ||
      action === 'upgrade_singbox' ||
      action === 'upgrade_worker' ||
      action === 'update_geodata'
    ) {
      upgradeModalOpen.value = false;
    }
    scheduleDelayedRefresh(2500);
  } catch (err) {
    setFlash(err instanceof Error ? err.message : String(err), true);
  } finally {
    commandBusyWorker.value = '';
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
    scheduleDelayedRefresh(1200);
  } catch (err) {
    setFlash(err instanceof Error ? err.message : String(err), true);
  } finally {
    commandBusyWorker.value = '';
  }
}

function openDeleteWorkerModal(wk: WorkerInfo) {
  deleteTargetWorker.value = wk;
  deleteRevokeReconnect.value = Boolean(wk.online && wk.connectionMode !== 'dial');
  deleteUninstallPurge.value = false;
  uninstallCmdCopied.value = false;
  if (uninstallCopyTimer) {
    clearTimeout(uninstallCopyTimer);
    uninstallCopyTimer = null;
  }
  deleteWorkerModalOpen.value = true;
}

async function copyDeleteUninstallCommand() {
  const ok = await copyTextToClipboard(deleteUninstallCommand.value);
  if (ok) {
    uninstallCmdCopied.value = true;
    if (uninstallCopyTimer) clearTimeout(uninstallCopyTimer);
    uninstallCopyTimer = setTimeout(() => {
      uninstallCmdCopied.value = false;
      uninstallCopyTimer = null;
    }, 1800);
    setFlash(t('agents.hub.removeWorkerUninstallCopied'));
  } else {
    setFlash(t('agents.hub.removeWorkerUninstallCopyFailed'), true);
  }
}

async function confirmDeleteWorker() {
  const target = deleteTargetWorker.value;
  if (!target) return;
  deletingWorker.value = true;
  try {
    const revoke = target.connectionMode !== 'dial' && deleteRevokeReconnect.value;
    const res = await deleteAgentWorker<{
      success: boolean;
      revoked?: boolean;
      deletedInboundsCount?: number;
      removedNodesCount?: number;
      error?: string;
    }>(target.id, { revoke });
    if (!res.success) {
      setFlash(res.error || t('agents.hub.removeWorkerFailed'), true);
      return;
    }
    deleteWorkerModalOpen.value = false;
    deleteTargetWorker.value = null;
    deleteRevokeReconnect.value = false;
    if (selectedWorkerId.value === target.id) {
      selectedWorkerId.value = '';
      hostDetailOpen.value = false;
    }
    setFlash(
      t(res.revoked ? 'agents.hub.removeWorkerSuccessRevoked' : 'agents.hub.removeWorkerSuccess', {
        name: target.name,
        inbounds: res.deletedInboundsCount ?? 0,
        nodes: res.removedNodesCount ?? 0,
      }),
    );
    await refreshAll();
  } catch (err) {
    setFlash(err instanceof Error ? err.message : String(err), true);
  } finally {
    deletingWorker.value = false;
  }
}

let cancelModalPrefetch = () => {};

function scheduleModalPrefetchIfMounted() {
  if (unmounted) return;
  cancelModalPrefetch = scheduleIdlePrefetch([
    loadInboundEditorModal,
    loadUserEditorModal,
    loadOnboardHostModal,
    loadWorkerLogsModal,
    loadQRCodeModal,
    loadInboundTemplateModal,
    loadHostOverrideModal,
    loadGlobalOutboundModal,
    loadRoutingProfileEditorModal,
    loadBalancerEditorModal,
    loadCoreManagerModal,
    loadDiagnosticsModal,
    loadMasterOpsModals,
    loadDomainsCertsTab,
    loadNetDiagModal,
  ]);
}

function handleCoreManagerChanged() {
  agentStore.invalidateProbeCores();
  void refreshHealthOnly();
}

onMounted(async () => {
  unmounted = false;
  document.addEventListener('visibilitychange', handleVisibilityChange);

  if (initialLoaded.value) {
    loadingData.value = false;
    if (endpoint.value) {
      void ensureCoreCapabilitiesLoaded();
    }
    updateTabsScrollHints();
    void revalidateOnReturn();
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
      void ensureCoreCapabilitiesLoaded();
      bootAbortController = new AbortController();
      secondaryAbortController = new AbortController();

      const tab = activeMainTab.value;
      const criticalDomains: AgentRefreshDomain[] = ['workers', 'inbounds', 'health'];
      if (tab === 'users') {
        criticalDomains.push('users');
      } else if (tab === 'endpoints') {
        criticalDomains.push('hosts');
      } else if (tab === 'outbounds') {
        criticalDomains.push('outbounds');
      } else if (tab === 'routing') {
        criticalDomains.push('routing', 'balancers', 'observatory');
      }

      void loadSecondaryResources(secondaryAbortController.signal, new Set(criticalDomains));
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
  secondaryAbortController?.abort();
  secondaryAbortController = null;
  abortInFlightResourceRefresh();
  closeEventStream();
  for (const timer of pendingRefreshTimers) {
    clearTimeout(timer);
  }
  pendingRefreshTimers.clear();
  activeRevalidations = 0;
  loadingData.value = false;
  isRevalidating.value = false;
  if (uninstallCopyTimer) {
    clearTimeout(uninstallCopyTimer);
    uninstallCopyTimer = null;
  }
  if (typeof document !== 'undefined') {
    document.removeEventListener('visibilitychange', handleVisibilityChange);
  }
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
                  <span
                    :class="selectedWorker.online ? 'bg-emerald-500' : 'bg-fg-subtle'"
                    class="h-2 w-2 rounded-full shrink-0"
                  />
                  <span class="truncate max-w-35 sm:max-w-60">{{ selectedWorker.name }}</span>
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
                    <span
                      :class="wk.online ? 'bg-emerald-500' : 'bg-fg-subtle'"
                      class="h-1.5 w-1.5 rounded-full shrink-0"
                    />
                    <span class="truncate">{{ wk.name }}</span>
                    <span
                      v-if="wk.region"
                      class="shrink-0 rounded bg-hover px-1 py-0.5 text-[10px] font-mono text-fg-muted uppercase"
                    >
                      {{ wk.region }}
                    </span>
                  </span>
                  <Check v-if="wk.id === selectedWorker.id" class="h-3.5 w-3.5 shrink-0 text-fg" />
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
            <div
              v-else
              class="inline-flex min-w-0 items-center gap-1.5 px-1.5 sm:px-2 py-1 text-xs sm:text-sm font-semibold text-fg"
            >
              <span
                :class="selectedWorker.online ? 'bg-emerald-500' : 'bg-fg-subtle'"
                class="h-2 w-2 rounded-full shrink-0"
              />
              <span class="truncate max-w-40 sm:max-w-65">{{ selectedWorker.name }}</span>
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
          ref="mainTabsWrapperRef"
          class="relative basis-full md:basis-auto min-w-0 max-w-full md:flex-1 -mb-px"
        >
          <Tabs v-model="activeMainTab">
            <TabsList class="flex flex-nowrap justify-start" variant="underline">
              <TabsTrigger
                v-for="tab in mainTabs"
                :key="tab.id"
                :value="tab.id"
                class="group shrink-0"
                variant="underline"
                @click="handleMainTabClick(tab.id)"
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

        <!-- Right Zone: Compact Master Status Popover + Live SSE Push + More Actions -->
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
          <Popover v-else>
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
            </PopoverContent>
          </Popover>

          <!-- Combined Live SSE Push + Refresh Pill & Secondary Ops -->
          <div class="flex items-center gap-2 shrink-0">
            <div class="inline-flex h-7 items-center rounded-md border border-line bg-surface/80 p-0.5 gap-0.5">
              <Tooltip>
                <TooltipTrigger as-child>
                  <button
                    :class="sseStatus === 'connected' ? 'text-fg' : 'text-fg-muted'"
                    class="inline-flex h-full items-center gap-1.5 rounded-sm px-2 text-xs font-medium transition-colors hover:bg-hover cursor-pointer"
                    data-testid="agent-hub-live-toggle"
                    type="button"
                    @click="liveEnabled = !liveEnabled"
                  >
                    <span
                      :class="
                        sseStatus === 'connected'
                          ? 'bg-emerald-500 animate-pulse'
                          : sseStatus === 'reconnecting'
                            ? 'bg-amber-500 animate-pulse'
                            : 'bg-fg-subtle'
                      "
                      class="h-1.5 w-1.5 rounded-full shrink-0"
                    />
                    <span>
                      {{
                        !liveEnabled
                          ? t('agents.hub.livePaused')
                          : sseStatus === 'connected'
                            ? t('agents.hub.liveConnected')
                            : sseStatus === 'reconnecting'
                              ? t('agents.hub.liveReconnecting')
                              : t('agents.hub.livePaused')
                      }}
                    </span>
                  </button>
                </TooltipTrigger>
                <TooltipContent>
                  {{
                    !liveEnabled
                      ? t('agents.hub.livePausedTip')
                      : !isPageVisible
                        ? t('agents.hub.liveBgPausedTip')
                        : sseStatus === 'reconnecting'
                          ? t('agents.hub.liveReconnectingTip')
                          : t('agents.hub.liveConnectedTip')
                  }}
                </TooltipContent>
              </Tooltip>
              <Tooltip>
                <TooltipTrigger as-child>
                  <button
                    :aria-label="t('agents.hub.refreshNow')"
                    :disabled="loadingData"
                    class="inline-flex h-full items-center justify-center rounded-sm px-1.5 text-fg-muted hover:bg-hover hover:text-fg transition-colors disabled:opacity-50 cursor-pointer"
                    type="button"
                    @click="refreshAll"
                  >
                    <RefreshCw :class="loadingData || isRevalidating ? 'animate-spin' : ''" class="h-3.5 w-3.5" />
                  </button>
                </TooltipTrigger>
                <TooltipContent>{{ t('agents.hub.refreshNow') }}</TooltipContent>
              </Tooltip>
            </div>

            <!-- Secondary Ops Dropdown (shadcn-vue DropdownMenu) -->
            <DropdownMenu>
              <DropdownMenuTrigger as-child>
                <button
                  :aria-label="t('agents.hub.moreActions')"
                  :title="t('agents.hub.moreActions')"
                  class="inline-flex h-7 w-7 items-center justify-center rounded-md border border-line bg-surface/80 text-fg-muted hover:text-fg hover:bg-hover hover:border-line-strong transition-colors cursor-pointer"
                  type="button"
                >
                  <MoreHorizontal class="h-4 w-4" />
                </button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end" class="w-40">
                <DropdownMenuItem @select="diagnosticsModalOpen = true">
                  <Activity />
                  {{ t('agents.hub.diagnostics') }}
                </DropdownMenuItem>
                <DropdownMenuItem @select="coreManagerModalOpen = true">
                  <Cpu />
                  {{ t('agents.hub.coreManager') }}
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          </div>
        </template>
      </WorkspaceTopBar>
    </TooltipProvider>

    <div class="app-page-container app-page-top">
      <!-- 1. Hosts Workspace (Unified Master-Detail on All Viewports) -->
      <div v-if="activeMainTab === 'hosts'" class="w-full">
        <HostSidebar
          v-show="!hostDetailOpen"
          :command-busy-worker="commandBusyWorker"
          :groups="workerGroups"
          :hide-ip="hidePublicIp"
          :loading="!initialLoaded"
          :selected-worker-id="selectedWorker?.id || ''"
          :workers="workers"
          @delete="openDeleteWorkerModal"
          @manage-groups="hostGroupsModalOpen = true"
          @logs="
            (wk) => {
              logsModalWorker = wk;
              logsModalOpen = true;
            }
          "
          @netdiag="
            (wk) => {
              netdiagTargetWorker = wk;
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
                netdiagTargetWorker = selectedWorker;
                netdiagModalOpen = true;
              "
              @preview="
                configPreviewWorker = selectedWorker;
                configPreviewModalOpen = true;
              "
              @reconnect="handleReconnectWorker(selectedWorker)"
              @restart="(action) => sendWorkerCommand(selectedWorker, action)"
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
          @refresh="refreshDomains(['workers', 'inbounds', 'users'])"
          @update:filter-worker-id="
            (id) => {
              inboundFilterWorkerId = id;
            }
          "
          @deploy-template="openDeployTemplate(inboundFilterWorkerId || undefined)"
          @view-users="jumpToUsersForInbound"
        />
      </section>

      <!-- 3. Global Multi-Host Users Workspace -->
      <section v-else-if="activeMainTab === 'users'" class="w-full">
        <UserListTab
          :bound-profile-map="boundProfileMap"
          :filter-inbound-id="userFilterInboundId"
          :inbounds="inbounds"
          :users="users"
          :workers="workers"
          @create="openCreateUser"
          @edit="(u) => openEditUser(u, 'basic')"
          @flash="setFlash"
          @open-subscription="openUserSubscription"
          @refresh="refreshDomains(['workers', 'inbounds', 'users'])"
          @edit-inbounds="(u) => openEditUser(u, 'inbounds')"
          @user-qr="openUserQr"
          @clear-inbound-filter="userFilterInboundId = ''"
        />
      </section>

      <!-- 4. External Host Overrides (Endpoints) -->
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
      @open-cloudflare-certs="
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
      @open-cloudflare-certs="
        templateModalOpen = false;
        openDomainsTab('certs');
      "
    />
    <UserEditorModal
      v-if="lazyModals.user"
      v-model:show="userModalOpen"
      :default-inbound-ids="userFilterInboundId ? [userFilterInboundId] : []"
      :editing-user="editingUser"
      :hide-ip="hidePublicIp"
      :inbounds="inbounds"
      :initial-tab="userModalInitialTab"
      :workers="workers"
      @flash="setFlash"
      @saved="handleUserSaved"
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
    <DiagnosticsModal
      v-if="lazyModals.diagnostics"
      v-model:show="diagnosticsModalOpen"
      :default-probe-core="probeCoreSummary"
      :inbounds="inbounds"
      @flash="setFlash"
      @open-core-manager="
        diagnosticsModalOpen = false;
        coreManagerModalOpen = true;
      "
    />
    <OnboardHostModal
      v-if="lazyModals.onboard"
      v-model:show="onboardModalOpen"
      :editing-worker="editingDialWorker"
      :endpoint="endpoint"
      :github-proxy="githubProxy"
      :groups="workerGroups"
      :has-token="hasToken"
      :sse-status="sseStatus"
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
    <HostGroupsModal
      v-if="lazyModals.hostGroups"
      v-model:show="hostGroupsModalOpen"
      :groups="workerGroups"
      :workers="workers"
      @flash="setFlash"
      @saved="
        (payload) => {
          workerGroups = payload.groups;
          workers = payload.workers;
          agentStore.syncSelectedWorker(workers);
        }
      "
    />
    <WorkerLogsModal
      v-if="lazyModals.workerLogs"
      v-model:logs-show="logsModalOpen"
      v-model:upgrade-show="upgradeModalOpen"
      :command-busy="Boolean(commandBusyWorker)"
      :logs-worker="logsModalWorker"
      :upgrade-worker="upgradeTargetWorker"
      @flash="setFlash"
      @confirm-upgrade="(wk, action, proxy, useMaster) => sendWorkerCommand(wk, action, proxy, useMaster)"
    />
    <NetDiagModal
      v-if="lazyModals.netdiag"
      v-model:show="netdiagModalOpen"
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
    <CopyLinkModal
      v-if="lazyModals.copyLink"
      v-model:show="copyLinkModalOpen"
      :profile="copyLinkProfile"
      :token="settingsStore.config?.profileToken || ''"
    />
    <Dialog v-model:open="deleteWorkerModalOpen">
      <DialogContent :aria-describedby="undefined" size="sm">
        <DialogHeader>
          <DialogTitle class="text-base font-semibold text-fg">{{ t('agents.hub.removeWorkerTitle') }}</DialogTitle>
        </DialogHeader>
        <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
          <div class="space-y-2.5 text-xs">
            <p class="text-fg">
              {{ t('agents.hub.removeWorkerConfirmPrefix') }}
              <strong class="font-semibold">{{ deleteTargetWorker?.name }}</strong>
              <span class="font-mono text-fg-muted">
                (<span
                  :class="hidePublicIp && deleteTargetWorker?.publicHost?.trim() ? BLURRED_IP_CLASS : ''"
                  class="inline-block"
                  >{{ getPublicHostText(deleteTargetWorker?.publicHost) }}</span
                >)
              </span>
              {{ t('agents.hub.removeWorkerConfirmSuffix') }}
            </p>
            <div v-if="deleteTargetWorker?.online" class="callout-warning">
              {{ t('agents.hub.removeWorkerOnlineWarning') }}
            </div>
            <div
              v-if="deleteTargetWorker && deleteTargetWorker.connectionMode !== 'dial'"
              class="rounded-md border border-line bg-inset p-2.5 space-y-2"
            >
              <div class="space-y-1">
                <label class="flex items-center justify-between gap-3 cursor-pointer">
                  <span class="text-xs font-medium text-fg">{{ t('agents.hub.removeWorkerRevokeLabel') }}</span>
                  <Switch v-model="deleteRevokeReconnect" />
                </label>
                <p class="text-[11px] text-fg-muted leading-relaxed">
                  {{ t('agents.hub.removeWorkerRevokeHint') }}
                </p>
              </div>
              <div class="border-t border-line/70 pt-2 space-y-1.5">
                <div class="flex items-center justify-between gap-2">
                  <span class="text-xs font-medium text-fg">{{ t('agents.hub.removeWorkerUninstallTitle') }}</span>
                  <button
                    class="inline-flex h-6 px-2 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-surface text-[11px] font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors shrink-0"
                    data-testid="copy-uninstall-cmd-btn"
                    type="button"
                    @click="copyDeleteUninstallCommand"
                  >
                    <Check v-if="uninstallCmdCopied" class="h-3 w-3 text-tone-success" />
                    <Copy v-else class="h-3 w-3" />
                    <span>{{ uninstallCmdCopied ? t('agents.hub.copied') : t('agents.hub.copy') }}</span>
                  </button>
                </div>
                <pre
                  class="overflow-x-auto rounded-md border border-line bg-surface px-2.5 py-2 font-mono text-[11px] text-fg select-all whitespace-pre"
                  data-testid="remove-worker-uninstall-cmd"
                  >{{ deleteUninstallCommand }}</pre>
                <label class="flex items-center justify-between gap-3 cursor-pointer pt-0.5">
                  <span class="text-[11px] text-fg-muted">{{ t('agents.hub.removeWorkerUninstallPurgeLabel') }}</span>
                  <Switch v-model="deleteUninstallPurge" />
                </label>
              </div>
            </div>
            <div class="callout-danger">
              {{ t('agents.hub.removeWorkerDangerBefore', { count: deleteTargetWorker?.inboundsCount ?? 0 })
              }}<code class="px-1 py-0.5 rounded bg-hover">agent:*</code>{{ t('agents.hub.removeWorkerDangerAfter') }}
            </div>
          </div>
        </div>
        <DialogFooter>
          <Button type="button" variant="secondary" @click="deleteWorkerModalOpen = false"
            >{{ t('agents.hub.cancel') }}
          </Button>
          <Button :disabled="deletingWorker" type="button" variant="danger" @click="confirmDeleteWorker">
            <Loader2 v-if="deletingWorker" class="h-3.5 w-3.5 animate-spin shrink-0" />
            <span>{{ t('agents.hub.confirmRemove') }}</span>
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  </div>
</template>

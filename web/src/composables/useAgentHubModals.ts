import { computed, ref, type Ref } from 'vue';
import { useLazyModals } from '@/composables/useLazyModal.js';
import type {
  BalancerSpec,
  GlobalOutboundSpec,
  HostOverrideSpec,
  InboundSpec,
  RoutingProfileSpec,
  UserSpec,
  WorkerInfo,
} from '@/core/agent-types.js';

export interface UseAgentHubModalsOptions {
  selectedWorker: Ref<WorkerInfo | null>;
}

export function useAgentHubModals(options: UseAgentHubModalsOptions) {
  const { selectedWorker } = options;

  const masterPopoverOpen = ref(false);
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
  const upgradeModalOpen = ref(false);
  const upgradeTargetWorker = ref<WorkerInfo | null>(null);
  const logsModalOpen = ref(false);
  const logsModalWorker = ref<WorkerInfo | null>(null);
  const qrModalOpen = ref(false);
  const qrModalUrl = ref('');
  const qrModalTitle = ref('');
  const deleteWorkerModalOpen = ref(false);
  const deleteTargetWorker = ref<WorkerInfo | null>(null);
  const quickBindModalOpen = ref(false);
  const quickBindTargetWorkerId = ref('');
  const agentUserModalOpen = ref(false);
  const editingAgentUser = ref<UserSpec | null>(null);
  const agentUserLinksModalOpen = ref(false);
  const linksTargetAgentUser = ref<UserSpec | null>(null);
  const agentUserTrafficModalOpen = ref(false);
  const trafficTargetAgentUser = ref<UserSpec | null>(null);

  const lazyModals = useLazyModals({
    inbound: inboundModalOpen,
    template: templateModalOpen,
    hostOverride: hostOverrideModalOpen,
    globalOutbound: globalOutboundModalOpen,
    routingProfile: routingProfileModalOpen,
    balancer: balancerModalOpen,
    onboard: onboardModalOpen,
    hostTags: hostTagsModalOpen,
    workerLogs: () => logsModalOpen.value || upgradeModalOpen.value,
    quickBind: quickBindModalOpen,
    configPreview: configPreviewModalOpen,
    qr: qrModalOpen,
    agentUser: agentUserModalOpen,
    agentUserLinks: agentUserLinksModalOpen,
    agentUserTraffic: agentUserTrafficModalOpen,
  });

  const anyModalOpen = computed(
    () =>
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
      quickBindModalOpen.value ||
      agentUserModalOpen.value ||
      agentUserLinksModalOpen.value ||
      agentUserTrafficModalOpen.value,
  );

  function handleHostQuickBindDns(wk: WorkerInfo | null) {
    if (!wk?.id) return;
    quickBindTargetWorkerId.value = wk.id;
    quickBindModalOpen.value = true;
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

  function openDeployTemplate(workerId?: string) {
    templateDefaultWorkerIds.value = workerId ? [workerId] : selectedWorker.value ? [selectedWorker.value.id] : [];
    templateModalOpen.value = true;
  }

  function openCreateGlobalOutbound() {
    editingGlobalOutbound.value = null;
    globalOutboundModalOpen.value = true;
  }

  function openEditGlobalOutbound(ob: GlobalOutboundSpec) {
    editingGlobalOutbound.value = ob;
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

  function openCreateBalancer() {
    editingBalancer.value = null;
    balancerModalOpen.value = true;
  }

  function openEditBalancer(b: BalancerSpec) {
    editingBalancer.value = b;
    balancerModalOpen.value = true;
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

  function openBatchUpgradeModal() {
    upgradeTargetWorker.value = null;
    upgradeModalOpen.value = true;
  }

  function openNewOnboardModal() {
    editingDialWorker.value = null;
    onboardModalOpen.value = true;
  }

  function openEditDialWorker(wk: WorkerInfo) {
    editingDialWorker.value = wk;
    onboardModalOpen.value = true;
  }

  function openDeleteWorkerModal(wk: WorkerInfo) {
    deleteTargetWorker.value = wk;
    deleteWorkerModalOpen.value = true;
  }

  function openCreateAgentUser() {
    editingAgentUser.value = null;
    agentUserModalOpen.value = true;
  }

  function openEditAgentUser(user: UserSpec) {
    editingAgentUser.value = user;
    agentUserModalOpen.value = true;
  }

  function openAgentUserLinks(user: UserSpec) {
    linksTargetAgentUser.value = user;
    agentUserLinksModalOpen.value = true;
  }

  function openAgentUserTraffic(user: UserSpec) {
    trafficTargetAgentUser.value = user;
    agentUserTrafficModalOpen.value = true;
  }

  return {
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
  };
}

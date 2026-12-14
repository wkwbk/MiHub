import { defineStore } from 'pinia';
import { ref, shallowRef, watch } from 'vue';
import { useAgentEventStream, type AgentStreamStatus } from '@/composables/useAgentEventStream.js';
import { DEFAULT_PROBE_URL } from '@/core/domain/default-settings.js';
import { fetchAgentConfig, fetchProbeCores } from '@/lib/agent-api.js';
import { useSessionClearVersion } from '@/utils/data-stale-bus.js';
import type {
  AgentConfig,
  BalancerSpec,
  GlobalOutboundSpec,
  HealthInfo,
  HostOverrideSpec,
  InboundSpec,
  ObservatoryConfig,
  OutboundSpec,
  ProbeCoresStatus,
  RoutingProfileSpec,
  UserSpec,
  WorkerInfo,
} from '@/components/agents/types.js';

export type AgentMainTab = 'hosts' | 'inbounds' | 'users' | 'endpoints' | 'outbounds' | 'routing' | 'domains';
export type AgentDomainsSubTab = 'dns' | 'certs';

export interface AgentPanelTrafficCounter {
  up: number;
  down: number;
}

export interface AgentPanelStreamEvent {
  seq?: number;
  timestamp?: string;
  workers?: WorkerInfo[];
  workerGroups?: string[];
  workersOnline?: number;
  workersTotal?: number;
  inboundTraffic?: Record<string, AgentPanelTrafficCounter>;
  userTraffic?: Record<string, AgentPanelTrafficCounter>;
  resourcesChanged?: boolean;
}

export interface AgentStreamViewListener {
  onResourcesChanged?: () => boolean | void;
  onReconnected?: () => boolean | void;
  onVisibilityResumed?: () => boolean | void;
}

export type { AgentStreamStatus };

function applyTrafficPatch<T extends { id: string; up?: number; down?: number }>(
  list: T[],
  patch?: Record<string, AgentPanelTrafficCounter>,
): T[] | null {
  if (!patch || list.length === 0) {
    return null;
  }
  let changed = false;
  const nextList = list.map((item) => {
    if (!Object.prototype.hasOwnProperty.call(patch, item.id)) {
      return item;
    }
    const counter = patch[item.id];
    if (!counter || typeof counter.up !== 'number' || typeof counter.down !== 'number') {
      return item;
    }
    if (item.up === counter.up && item.down === counter.down) {
      return item;
    }
    changed = true;
    return { ...item, up: counter.up, down: counter.down };
  });
  return changed ? nextList : null;
}

function createDefaultObservatory(): ObservatoryConfig {
  return {
    enabled: false,
    probeUrl: DEFAULT_PROBE_URL,
    probeInterval: '1m',
    enableConcurrency: false,
  };
}

export const useAgentStore = defineStore('agent', () => {
  const endpoint = ref('http://127.0.0.1:18080');
  const workerToken = ref('');
  const hasToken = ref(false);
  const githubProxy = ref('');
  const configLoaded = ref(false);

  const health = ref<HealthInfo | null>(null);
  const workers = shallowRef<WorkerInfo[]>([]);
  const workerGroups = ref<string[]>([]);
  const inbounds = shallowRef<InboundSpec[]>([]);
  const users = shallowRef<UserSpec[]>([]);
  const hostOverrides = shallowRef<HostOverrideSpec[]>([]);
  const globalOutbounds = shallowRef<GlobalOutboundSpec[]>([]);
  const routingProfiles = shallowRef<RoutingProfileSpec[]>([]);
  const balancers = shallowRef<BalancerSpec[]>([]);
  const observatory = ref<ObservatoryConfig>(createDefaultObservatory());
  const outboundsByWorker = shallowRef<Record<string, OutboundSpec[]>>({});

  const activeMainTab = ref<AgentMainTab>('hosts');
  const activeDomainsSubTab = ref<AgentDomainsSubTab>('certs');
  const selectedWorkerId = ref('');
  const hostDetailOpen = ref(false);
  const liveEnabled = ref(true);

  const hasLoaded = ref(false);
  const secondaryLoaded = ref(false);
  const loadingData = ref(false);
  const isRevalidating = ref(false);

  const availableProbeCores = ref<string[] | null>(null);
  const hasLoadedProbeCores = ref(false);
  const isLoadingProbeCores = ref(false);
  const resourcesDirty = ref(false);

  let configInFlight: Promise<void> | null = null;
  let probeCoresInFlight: Promise<string[] | null> | null = null;
  const streamListeners = new Set<AgentStreamViewListener>();

  function syncSelectedWorker(list: WorkerInfo[] = workers.value): void {
    if (!selectedWorkerId.value && list.length > 0) {
      selectedWorkerId.value = list[0].id;
      return;
    }
    if (selectedWorkerId.value && !list.some((w) => w.id === selectedWorkerId.value)) {
      selectedWorkerId.value = list[0]?.id || '';
      if (!selectedWorkerId.value) {
        hostDetailOpen.value = false;
      }
    }
  }

  function applyStreamWorkers(payload: AgentPanelStreamEvent): void {
    const nextInbounds = applyTrafficPatch(inbounds.value, payload.inboundTraffic);
    if (nextInbounds) {
      inbounds.value = nextInbounds;
    }
    const nextUsers = applyTrafficPatch(users.value, payload.userTraffic);
    if (nextUsers) {
      users.value = nextUsers;
    }
    if (!Array.isArray(payload.workers)) {
      return;
    }
    workers.value = payload.workers;
    if (Array.isArray(payload.workerGroups)) {
      workerGroups.value = payload.workerGroups;
    }
    if (health.value?.success) {
      health.value.workersOnline =
        typeof payload.workersOnline === 'number'
          ? payload.workersOnline
          : workers.value.filter((w) => w.online).length;
      health.value.workersTotal =
        typeof payload.workersTotal === 'number' ? payload.workersTotal : workers.value.length;
    }
    syncSelectedWorker(workers.value);
  }

  function registerStreamListener(listener: AgentStreamViewListener): () => void {
    streamListeners.add(listener);
    return () => {
      streamListeners.delete(listener);
    };
  }

  function markResourcesFresh(): void {
    resourcesDirty.value = false;
  }

  function dispatchStreamCallback(kind: keyof AgentStreamViewListener): void {
    let handled = false;
    for (const listener of streamListeners) {
      if (listener[kind]?.() === true) {
        handled = true;
      }
    }
    if (streamListeners.size === 0 || !handled) {
      resourcesDirty.value = true;
    }
  }

  const { streamStatus, isPageVisible, stopEventStream } = useAgentEventStream({
    initialLoaded: hasLoaded,
    initialLoading: loadingData,
    liveEnabled,
    endpoint,
    onWorkersPayload: applyStreamWorkers,
    onResourcesChanged: () => dispatchStreamCallback('onResourcesChanged'),
    onReconnected: () => dispatchStreamCallback('onReconnected'),
    onVisibilityResumed: () => dispatchStreamCallback('onVisibilityResumed'),
  });

  function setWorkerOutbounds(workerId: string, list: OutboundSpec[]): void {
    if (!workerId) return;
    outboundsByWorker.value = {
      ...outboundsByWorker.value,
      [workerId]: list,
    };
  }

  async function loadConfig(force = false): Promise<void> {
    if (configLoaded.value && !force) return;
    if (configInFlight) {
      await configInFlight;
      return;
    }
    configInFlight = (async () => {
      const res = await fetchAgentConfig<{ success: boolean; config?: AgentConfig }>();
      if (res.config) {
        if (res.config.endpoint) endpoint.value = res.config.endpoint;
        hasToken.value = Boolean(res.config.hasToken);
        if (res.config.workerToken !== undefined) workerToken.value = res.config.workerToken;
        githubProxy.value = res.config.githubProxy ? String(res.config.githubProxy).trim() : '';
      }
      configLoaded.value = true;
    })().finally(() => {
      configInFlight = null;
    });
    await configInFlight;
  }

  async function refreshProbeCores(force = true): Promise<string[] | null> {
    if (!force && hasLoadedProbeCores.value) {
      return availableProbeCores.value;
    }
    if (probeCoresInFlight) {
      return await probeCoresInFlight;
    }
    isLoadingProbeCores.value = true;
    probeCoresInFlight = (async (): Promise<string[] | null> => {
      try {
        const res = await fetchProbeCores<ProbeCoresStatus>();
        if (res?.success && res.engines && typeof res.engines === 'object') {
          const detected = (['sing-box', 'xray'] as const).filter((eng) =>
            Boolean(res.engines?.[eng]?.detected?.Engine || res.engines?.[eng]?.detected?.Path),
          );
          availableProbeCores.value = detected;
          hasLoadedProbeCores.value = true;
          return detected;
        }
        availableProbeCores.value = [];
        hasLoadedProbeCores.value = false;
        return [];
      } catch {
        availableProbeCores.value = [];
        hasLoadedProbeCores.value = false;
        return [];
      } finally {
        isLoadingProbeCores.value = false;
        probeCoresInFlight = null;
      }
    })();
    return await probeCoresInFlight;
  }

  function invalidateProbeCores(): void {
    hasLoadedProbeCores.value = false;
  }

  function clearCachedData(): void {
    stopEventStream();

    endpoint.value = 'http://127.0.0.1:18080';
    workerToken.value = '';
    hasToken.value = false;
    githubProxy.value = '';
    configLoaded.value = false;

    health.value = null;
    workers.value = [];
    workerGroups.value = [];
    inbounds.value = [];
    users.value = [];
    hostOverrides.value = [];
    globalOutbounds.value = [];
    routingProfiles.value = [];
    balancers.value = [];
    observatory.value = createDefaultObservatory();
    outboundsByWorker.value = {};

    activeMainTab.value = 'hosts';
    activeDomainsSubTab.value = 'certs';
    selectedWorkerId.value = '';
    hostDetailOpen.value = false;
    liveEnabled.value = true;

    hasLoaded.value = false;
    secondaryLoaded.value = false;
    loadingData.value = false;
    isRevalidating.value = false;

    availableProbeCores.value = null;
    hasLoadedProbeCores.value = false;
    isLoadingProbeCores.value = false;
    resourcesDirty.value = false;

    configInFlight = null;
    probeCoresInFlight = null;
  }

  watch(
    useSessionClearVersion(),
    () => {
      clearCachedData();
    },
    { flush: 'sync' },
  );

  return {
    endpoint,
    workerToken,
    hasToken,
    githubProxy,
    configLoaded,
    health,
    workers,
    workerGroups,
    inbounds,
    users,
    hostOverrides,
    globalOutbounds,
    routingProfiles,
    balancers,
    observatory,
    outboundsByWorker,
    activeMainTab,
    activeDomainsSubTab,
    selectedWorkerId,
    hostDetailOpen,
    liveEnabled,
    hasLoaded,
    secondaryLoaded,
    loadingData,
    isRevalidating,
    availableProbeCores,
    hasLoadedProbeCores,
    isLoadingProbeCores,
    streamStatus,
    isPageVisible,
    resourcesDirty,
    syncSelectedWorker,
    setWorkerOutbounds,
    loadConfig,
    refreshProbeCores,
    invalidateProbeCores,
    registerStreamListener,
    markResourcesFresh,
    stopEventStream,
    clearCachedData,
  };
});

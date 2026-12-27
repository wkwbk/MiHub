import { defineStore } from 'pinia';
import { computed, ref, shallowRef } from 'vue';
import { useAgentEventStream, type AgentStreamStatus } from '@/composables/useAgentEventStream.js';
import { DEFAULT_PROBE_URL } from '@/core/domain/default-settings.js';
import { registerCacheResetHook } from '@/lib/cache-reset.js';
import { resolvePiniaQueryClient } from '@/lib/query-client.js';
import {
  clearAgentQueries,
  fetchAgentConfigWithQueryClient,
  fetchProbeCoresWithQueryClient,
  invalidateProbeCoresQuery,
} from '@/queries/useAgentQueries.js';
import type {
  BalancerSpec,
  GlobalOutboundSpec,
  HealthInfo,
  HostOverrideSpec,
  InboundSpec,
  ObservatoryConfig,
  OutboundSpec,
  RoutingProfileSpec,
  WorkerInfo,
} from '@/core/agent-types.js';

export type AgentMainTab = 'hosts' | 'inbounds' | 'endpoints' | 'outbounds' | 'routing' | 'domains';
export type AgentDomainsSubTab = 'dns' | 'certs';

export interface AgentPanelTrafficCounter {
  up: number;
  down: number;
}

export interface AgentPanelStreamEvent {
  seq?: number;
  timestamp?: string;
  workers?: WorkerInfo[];
  workerTags?: string[];
  workersOnline?: number;
  workersTotal?: number;
  inboundTraffic?: Record<string, AgentPanelTrafficCounter>;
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
  const workerTags = ref<string[]>([]);
  const inbounds = shallowRef<InboundSpec[]>([]);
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
  const workersLoaded = ref(false);
  const loadedDomains = ref<Partial<Record<string, boolean>>>({});
  const loadingData = ref(false);
  const isRevalidating = ref(false);

  const availableProbeCores = ref<string[] | null>(null);
  const hasLoadedProbeCores = ref(false);
  const isLoadingProbeCores = ref(false);
  const resourcesDirty = ref(false);

  let probeCoresLoadingCount = 0;
  const streamListeners = new Set<AgentStreamViewListener>();
  const streamConsumerCount = ref(0);
  const hasStreamConsumers = computed(() => streamConsumerCount.value > 0);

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
    if (!Array.isArray(payload.workers)) {
      return;
    }
    workers.value = payload.workers;
    workersLoaded.value = true;
    if (Array.isArray(payload.workerTags)) {
      workerTags.value = payload.workerTags;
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
    let active = true;
    streamListeners.add(listener);
    streamConsumerCount.value = streamListeners.size;
    return () => {
      if (!active) return;
      active = false;
      streamListeners.delete(listener);
      streamConsumerCount.value = streamListeners.size;
    };
  }

  function markResourcesFresh(): void {
    resourcesDirty.value = false;
  }

  function markDomainsLoaded(domains: readonly string[]): void {
    if (domains.length === 0) return;
    const next = { ...loadedDomains.value };
    for (const domain of domains) {
      next[domain] = true;
    }
    loadedDomains.value = next;
  }

  function isDomainLoaded(domain: string): boolean {
    return Boolean(loadedDomains.value[domain]);
  }

  function areDomainsLoaded(domains: readonly string[]): boolean {
    return domains.every((domain) => Boolean(loadedDomains.value[domain]));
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
    hasConsumers: hasStreamConsumers,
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
    const cfg = await fetchAgentConfigWithQueryClient(resolvePiniaQueryClient(), { force });
    if (cfg) {
      if (cfg.endpoint) endpoint.value = cfg.endpoint;
      hasToken.value = Boolean(cfg.hasToken);
      if (cfg.workerToken !== undefined) workerToken.value = cfg.workerToken;
      githubProxy.value = cfg.githubProxy ? String(cfg.githubProxy).trim() : '';
    }
    configLoaded.value = true;
  }

  async function refreshProbeCores(force = true): Promise<string[] | null> {
    if (!force && hasLoadedProbeCores.value) {
      return availableProbeCores.value;
    }
    probeCoresLoadingCount += 1;
    isLoadingProbeCores.value = true;
    try {
      const detected = await fetchProbeCoresWithQueryClient(resolvePiniaQueryClient(), { force });
      availableProbeCores.value = detected;
      hasLoadedProbeCores.value = true;
      return detected;
    } catch {
      availableProbeCores.value = [];
      hasLoadedProbeCores.value = false;
      return [];
    } finally {
      probeCoresLoadingCount = Math.max(0, probeCoresLoadingCount - 1);
      isLoadingProbeCores.value = probeCoresLoadingCount > 0;
    }
  }

  function invalidateProbeCores(): void {
    hasLoadedProbeCores.value = false;
    invalidateProbeCoresQuery(resolvePiniaQueryClient());
  }

  function clearCachedData(): void {
    streamListeners.clear();
    streamConsumerCount.value = 0;
    stopEventStream();

    endpoint.value = 'http://127.0.0.1:18080';
    workerToken.value = '';
    hasToken.value = false;
    githubProxy.value = '';
    configLoaded.value = false;

    health.value = null;
    workers.value = [];
    workerTags.value = [];
    inbounds.value = [];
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
    workersLoaded.value = false;
    loadedDomains.value = {};
    loadingData.value = false;
    isRevalidating.value = false;

    availableProbeCores.value = null;
    hasLoadedProbeCores.value = false;
    probeCoresLoadingCount = 0;
    isLoadingProbeCores.value = false;
    resourcesDirty.value = false;

    clearAgentQueries(resolvePiniaQueryClient());
  }

  registerCacheResetHook(clearCachedData);

  return {
    endpoint,
    workerToken,
    hasToken,
    githubProxy,
    configLoaded,
    health,
    workers,
    workerTags,
    inbounds,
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
    workersLoaded,
    loadedDomains,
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
    markDomainsLoaded,
    isDomainLoaded,
    areDomainsLoaded,
    stopEventStream,
    clearCachedData,
  };
});

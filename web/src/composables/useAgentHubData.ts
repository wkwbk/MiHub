import type { ComputedRef, Ref } from 'vue';
import {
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
} from '@/lib/agent-api.js';
import type { AgentMainTab } from '@/stores/useAgentStore.js';
import type {
  BalancerSpec,
  GlobalOutboundSpec,
  HealthInfo,
  HostOverrideSpec,
  InboundSpec,
  ObservatoryConfig,
  OutboundSpec,
  RoutingProfileSpec,
  UserSpec,
  WorkerInfo,
} from '@/components/agents/types.js';

export type AgentRefreshDomain =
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

export interface UseAgentHubDataOptions {
  agentStore: {
    loadConfig: (force?: boolean) => Promise<void>;
    setWorkerOutbounds: (workerId: string, outbounds: OutboundSpec[]) => void;
    syncSelectedWorker: (workers: WorkerInfo[]) => void;
    markResourcesFresh?: () => void;
  };
  endpoint: Ref<string>;
  liveEnabled: Ref<boolean>;
  loadingData: Ref<boolean>;
  isRevalidating: Ref<boolean>;
  secondaryLoaded: Ref<boolean>;
  activeMainTab: Ref<AgentMainTab>;
  hostDetailOpen: Ref<boolean>;
  anyModalOpen: ComputedRef<boolean>;
  selectedWorker: ComputedRef<WorkerInfo | null>;
  isPageVisible: () => boolean;
  isUnmounted: () => boolean;
  setFlash: (msg: string, isError?: boolean) => void;
  refreshDomainsTab: () => Promise<void> | undefined;
  health: Ref<HealthInfo | null>;
  workers: Ref<WorkerInfo[]>;
  workerTags: Ref<string[]>;
  inbounds: Ref<InboundSpec[]>;
  users: Ref<UserSpec[]>;
  hostOverrides: Ref<HostOverrideSpec[]>;
  globalOutbounds: Ref<GlobalOutboundSpec[]>;
  routingProfiles: Ref<RoutingProfileSpec[]>;
  balancers: Ref<BalancerSpec[]>;
  observatory: Ref<ObservatoryConfig>;
}

export function useAgentHubData(options: UseAgentHubDataOptions) {
  let resourceRefreshAbortController: AbortController | null = null;
  let secondaryAbortController: AbortController | null = null;
  let activeRevalidations = 0;
  const pendingRefreshTimers = new Set<ReturnType<typeof setTimeout>>();

  function beginRevalidation() {
    activeRevalidations += 1;
    options.isRevalidating.value = true;
  }

  function endRevalidation() {
    activeRevalidations = Math.max(0, activeRevalidations - 1);
    if (activeRevalidations === 0) {
      options.isRevalidating.value = false;
    }
  }

  function scheduleDelayedRefresh(delayMs: number) {
    const timer = setTimeout(() => {
      pendingRefreshTimers.delete(timer);
      if (!options.isUnmounted()) {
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

  function abortSecondaryRefresh() {
    secondaryAbortController?.abort();
    secondaryAbortController = null;
  }

  function startSecondaryRefresh(skipDomains: ReadonlySet<AgentRefreshDomain> = new Set()) {
    secondaryAbortController?.abort();
    secondaryAbortController = new AbortController();
    return loadSecondaryResources(secondaryAbortController.signal, skipDomains);
  }

  function cleanupPendingDataTasks() {
    abortSecondaryRefresh();
    abortInFlightResourceRefresh();
    for (const timer of pendingRefreshTimers) {
      clearTimeout(timer);
    }
    pendingRefreshTimers.clear();
    activeRevalidations = 0;
    options.loadingData.value = false;
    options.isRevalidating.value = false;
  }

  async function refreshHealthOnly() {
    try {
      const hRes = await fetchAgentHealth<HealthInfo>();
      if (hRes) options.health.value = hRes;
    } catch {
      // ignore background health refresh errors
    }
  }

  async function loadConfig(force = false) {
    try {
      await options.agentStore.loadConfig(force);
    } catch (err) {
      if (!options.isUnmounted()) {
        options.setFlash(err instanceof Error ? err.message : String(err), true);
      }
    }
  }

  async function loadWorkerNetworkConfig(workerId: string) {
    if (!workerId) {
      return;
    }
    try {
      const oRes = await fetchAgentWorkerOutbounds<{ success: boolean; outbounds?: OutboundSpec[] }>(workerId);
      if (options.isUnmounted()) return;
      options.agentStore.setWorkerOutbounds(workerId, Array.isArray(oRes.outbounds) ? oRes.outbounds : []);
    } catch (err) {
      if (!options.isUnmounted()) {
        options.setFlash(err instanceof Error ? err.message : String(err), true);
      }
    }
  }

  const SECONDARY_DOMAINS: AgentRefreshDomain[] = ['users', 'hosts', 'outbounds', 'routing', 'balancers', 'observatory'];
  const ALL_REFRESH_DOMAINS: AgentRefreshDomain[] = ['workers', 'inbounds', ...SECONDARY_DOMAINS, 'health'];

  const DOMAIN_SPECS: Record<
    Exclude<AgentRefreshDomain, 'workerOutbounds'>,
    {
      fetch: (signal?: AbortSignal) => Promise<unknown>;
      apply: (res: unknown) => void;
    }
  > = {
    workers: {
      fetch: (signal) => fetchAgentWorkers<{ success: boolean; workers?: WorkerInfo[]; tags?: string[] }>(signal),
      apply: (raw) => {
        const res = raw as { workers?: WorkerInfo[]; tags?: string[] };
        options.workers.value = Array.isArray(res.workers) ? res.workers : [];
        if (Array.isArray(res.tags)) options.workerTags.value = res.tags;
        options.agentStore.syncSelectedWorker(options.workers.value);
      },
    },
    inbounds: {
      fetch: (signal) => fetchAgentInbounds<{ success: boolean; inbounds?: InboundSpec[] }>(signal),
      apply: (raw) => {
        const res = raw as { inbounds?: InboundSpec[] };
        options.inbounds.value = Array.isArray(res.inbounds) ? res.inbounds : [];
      },
    },
    users: {
      fetch: (signal) => fetchAgentUsers<{ success: boolean; users?: UserSpec[] }>(signal).catch(() => null),
      apply: (raw) => {
        const res = raw as { users?: UserSpec[] };
        if (Array.isArray(res.users)) options.users.value = res.users;
      },
    },
    hosts: {
      fetch: (signal) => fetchAgentHosts<{ success: boolean; hosts?: HostOverrideSpec[] }>(signal).catch(() => null),
      apply: (raw) => {
        const res = raw as { hosts?: HostOverrideSpec[] };
        if (Array.isArray(res.hosts)) options.hostOverrides.value = res.hosts;
      },
    },
    outbounds: {
      fetch: (signal) =>
        fetchAgentOutbounds<{ success: boolean; outbounds?: GlobalOutboundSpec[] }>(signal).catch(() => null),
      apply: (raw) => {
        const res = raw as { outbounds?: GlobalOutboundSpec[] };
        if (Array.isArray(res.outbounds)) options.globalOutbounds.value = res.outbounds;
      },
    },
    routing: {
      fetch: (signal) =>
        fetchAgentRoutingProfiles<{ success: boolean; profiles?: RoutingProfileSpec[] }>(signal).catch(() => null),
      apply: (raw) => {
        const res = raw as { profiles?: RoutingProfileSpec[] };
        if (Array.isArray(res.profiles)) options.routingProfiles.value = res.profiles;
      },
    },
    balancers: {
      fetch: (signal) => fetchAgentBalancers<{ success: boolean; balancers?: BalancerSpec[] }>(signal).catch(() => null),
      apply: (raw) => {
        const res = raw as { balancers?: BalancerSpec[] };
        if (Array.isArray(res.balancers)) options.balancers.value = res.balancers;
      },
    },
    observatory: {
      fetch: () => fetchAgentObservatory<{ success: boolean; observatory?: ObservatoryConfig }>().catch(() => null),
      apply: (raw) => {
        const res = raw as { observatory?: ObservatoryConfig };
        if (res.observatory) options.observatory.value = res.observatory;
      },
    },
    health: {
      fetch: () => fetchAgentHealth<HealthInfo>().catch(() => null),
      apply: (raw) => {
        options.health.value = raw as HealthInfo;
      },
    },
  };

  async function fetchAndApplyDomains(
    domains: ReadonlyArray<Exclude<AgentRefreshDomain, 'workerOutbounds'>>,
    signal?: AbortSignal,
    isStale?: () => boolean,
  ) {
    if (domains.length === 0) return;
    const results = await Promise.all(domains.map((domain) => DOMAIN_SPECS[domain].fetch(signal)));
    if (signal?.aborted || options.isUnmounted() || isStale?.()) return;
    domains.forEach((domain, idx) => {
      const res = results[idx];
      if (res) DOMAIN_SPECS[domain].apply(res);
    });
  }

  async function loadSecondaryResources(
    signal?: AbortSignal,
    skipDomains: ReadonlySet<AgentRefreshDomain> = new Set(),
  ) {
    try {
      const target = SECONDARY_DOMAINS.filter((domain) => !skipDomains.has(domain)) as Array<
        Exclude<AgentRefreshDomain, 'workerOutbounds'>
      >;
      await fetchAndApplyDomains(target, signal);
      if (!signal?.aborted && !options.isUnmounted()) {
        options.secondaryLoaded.value = true;
      }
    } catch {
      // Background secondary hydration is best-effort
    }
  }

  async function refreshDomains(
    domains: AgentRefreshDomain[],
    refreshOpts: { showMainLoading?: boolean; signal?: AbortSignal } = {},
  ) {
    if (domains.length === 0) return;
    const want = new Set(domains);
    const { showMainLoading = false, signal } = refreshOpts;

    if (showMainLoading) {
      options.loadingData.value = true;
    } else {
      beginRevalidation();
    }

    try {
      const tableDomains = domains.filter(
        (d): d is Exclude<AgentRefreshDomain, 'workerOutbounds'> => d !== 'workerOutbounds',
      );
      await fetchAndApplyDomains(tableDomains, signal);
      if (signal?.aborted || options.isUnmounted()) {
        return;
      }
      if (SECONDARY_DOMAINS.every((d) => want.has(d))) {
        options.secondaryLoaded.value = true;
      }
      if (want.has('workerOutbounds') && options.hostDetailOpen.value && options.selectedWorker.value) {
        await loadWorkerNetworkConfig(options.selectedWorker.value.id);
      }
    } catch (err) {
      if (!signal?.aborted && !options.isUnmounted()) {
        options.setFlash(err instanceof Error ? err.message : String(err), true);
      }
    } finally {
      if (showMainLoading) {
        options.loadingData.value = false;
      } else {
        endRevalidation();
      }
    }
  }

  async function refreshAll() {
    const domains: AgentRefreshDomain[] = [...ALL_REFRESH_DOMAINS];
    if (options.hostDetailOpen.value) {
      domains.push('workerOutbounds');
    }
    await refreshDomains(domains, { showMainLoading: true });
    if (options.activeMainTab.value === 'domains') {
      await options.refreshDomainsTab();
    }
    if (!options.isUnmounted()) {
      options.agentStore.markResourcesFresh?.();
    }
  }

  async function silentRefreshResources(force = false) {
    if (
      !options.endpoint.value ||
      (!force && resourceRefreshAbortController !== null) ||
      options.loadingData.value ||
      options.anyModalOpen.value ||
      !options.isPageVisible()
    ) {
      return;
    }
    abortInFlightResourceRefresh();
    const controller = new AbortController();
    const { signal } = controller;
    resourceRefreshAbortController = controller;
    const tab = options.activeMainTab.value;
    const tabDomains: Array<Exclude<AgentRefreshDomain, 'workerOutbounds'>> = [];
    if (tab === 'hosts' || tab === 'inbounds' || tab === 'endpoints') tabDomains.push('inbounds');
    if (tab === 'endpoints') tabDomains.push('hosts');
    if (tab === 'outbounds') tabDomains.push('outbounds');
    if (tab === 'routing') tabDomains.push('routing', 'balancers');

    try {
      await fetchAndApplyDomains(tabDomains, signal, () => resourceRefreshAbortController !== controller);
      if (!signal.aborted && resourceRefreshAbortController === controller) {
        options.agentStore.markResourcesFresh?.();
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
    if (!options.endpoint.value || options.isUnmounted()) return;
    beginRevalidation();
    try {
      const tasks: Array<Promise<unknown>> = [silentRefreshResources(true), refreshHealthOnly()];
      if (!options.liveEnabled.value) {
        tasks.push(refreshDomains(['workers']));
      }
      if (options.hostDetailOpen.value && options.selectedWorker.value) {
        tasks.push(loadWorkerNetworkConfig(options.selectedWorker.value.id));
      }
      if (!options.secondaryLoaded.value) {
        tasks.push(startSecondaryRefresh());
      }
      await Promise.all(tasks);
    } finally {
      endRevalidation();
    }
  }

  return {
    scheduleDelayedRefresh,
    abortInFlightResourceRefresh,
    startSecondaryRefresh,
    cleanupPendingDataTasks,
    refreshHealthOnly,
    loadConfig,
    loadWorkerNetworkConfig,
    loadSecondaryResources,
    refreshDomains,
    refreshAll,
    silentRefreshResources,
    revalidateOnReturn,
  };
}

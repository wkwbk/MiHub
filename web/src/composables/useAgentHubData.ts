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
import type { AgentMainTab, AgentPanelStreamEvent } from '@/stores/useAgentStore.js';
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
    applyStreamWorkers: (payload: AgentPanelStreamEvent) => void;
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
  workerGroups: Ref<string[]>;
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

  async function loadSecondaryResources(
    signal?: AbortSignal,
    skipDomains: ReadonlySet<AgentRefreshDomain> = new Set(),
  ) {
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

      if (signal?.aborted || options.isUnmounted()) return;
      if (Array.isArray(uRes.users)) options.users.value = uRes.users;
      if (Array.isArray(hostRes.hosts)) options.hostOverrides.value = hostRes.hosts;
      if (Array.isArray(gobRes.outbounds)) options.globalOutbounds.value = gobRes.outbounds;
      if (Array.isArray(rpRes.profiles)) options.routingProfiles.value = rpRes.profiles;
      if (Array.isArray(balRes.balancers)) options.balancers.value = balRes.balancers;
      if (obsRes.observatory) options.observatory.value = obsRes.observatory;
      options.secondaryLoaded.value = true;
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
      const healthPromise = want.has('health')
        ? fetchAgentHealth<HealthInfo>().catch(() => null)
        : Promise.resolve(null);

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

      if (signal?.aborted || options.isUnmounted()) {
        return;
      }

      if (hRes) options.health.value = hRes;
      if (wRes) {
        options.workers.value = Array.isArray(wRes.workers) ? wRes.workers : [];
        if (Array.isArray(wRes.groups)) {
          options.workerGroups.value = wRes.groups;
        }
        options.agentStore.syncSelectedWorker(options.workers.value);
      }
      if (iRes) {
        options.inbounds.value = Array.isArray(iRes.inbounds) ? iRes.inbounds : [];
      }
      if (uRes && Array.isArray(uRes.users)) {
        options.users.value = uRes.users;
      }
      if (hostRes && Array.isArray(hostRes.hosts)) {
        options.hostOverrides.value = hostRes.hosts;
      }
      if (gobRes && Array.isArray(gobRes.outbounds)) {
        options.globalOutbounds.value = gobRes.outbounds;
      }
      if (rpRes && Array.isArray(rpRes.profiles)) {
        options.routingProfiles.value = rpRes.profiles;
      }
      if (balRes && Array.isArray(balRes.balancers)) {
        options.balancers.value = balRes.balancers;
      }
      if (obsRes && obsRes.observatory) {
        options.observatory.value = obsRes.observatory;
      }
      if (
        want.has('users') &&
        want.has('hosts') &&
        want.has('outbounds') &&
        want.has('routing') &&
        want.has('balancers') &&
        want.has('observatory')
      ) {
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

  function applyStreamWorkers(payload: AgentPanelStreamEvent) {
    options.agentStore.applyStreamWorkers(payload);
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
        options.inbounds.value = iRes.inbounds;
      }
      if (Array.isArray(uRes.users)) {
        options.users.value = uRes.users;
      }
      if (Array.isArray(hostRes.hosts)) {
        options.hostOverrides.value = hostRes.hosts;
      }
      if (Array.isArray(gobRes.outbounds)) {
        options.globalOutbounds.value = gobRes.outbounds;
      }
      if (Array.isArray(rpRes.profiles)) {
        options.routingProfiles.value = rpRes.profiles;
      }
      if (Array.isArray(balRes.balancers)) {
        options.balancers.value = balRes.balancers;
      }
      options.agentStore.markResourcesFresh?.();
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
    applyStreamWorkers,
    silentRefreshResources,
    revalidateOnReturn,
  };
}

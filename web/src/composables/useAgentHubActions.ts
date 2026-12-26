import { ref, watch, type ComputedRef, type Ref } from 'vue';
import type { Router } from 'vue-router';
import { reconnectAgentWorker, sendAgentWorkerCommand } from '@/lib/agent-api.js';
import { QUERY_KEYS, resolvePiniaQueryClient } from '@/lib/query-client.js';
import { buildPanelPath } from '@/utils/panel-path.js';
import { HOST_DETAIL_DOMAINS, type AgentRefreshDomain, type AgentTableDomain } from '@/composables/useAgentHubData.js';
import type { AgentMainTab } from '@/stores/useAgentStore.js';
import type { WorkerCommandAction, WorkerInfo } from '@/core/agent-types.js';

export interface UseAgentHubActionsOptions {
  router: Router | null;
  t: (key: string, params?: Record<string, unknown>) => string;
  setFlash: (msg: string, isError?: boolean) => void;
  workers: Ref<WorkerInfo[]>;
  selectedWorkerId: Ref<string>;
  hostDetailOpen: Ref<boolean>;
  activeMainTab: Ref<AgentMainTab>;
  domainsTabRef: Ref<{ refresh: () => Promise<void>; refreshDnsRecords?: () => Promise<void> } | null>;
  editingDialWorker: Ref<WorkerInfo | null>;
  upgradeModalOpen: Ref<boolean>;
  deleteTargetWorker: Ref<WorkerInfo | null>;
  inboundFilterWorkerId: Ref<string>;
  isAgentStreamConnected: ComputedRef<boolean>;
  refreshDomains: (
    domains: AgentRefreshDomain[],
    opts?: { showMainLoading?: boolean; signal?: AbortSignal },
  ) => Promise<void>;
  ensureDomainsLoaded: (domains: readonly AgentTableDomain[]) => Promise<void>;
  refreshAll: () => Promise<void>;
  refreshHealthOnly: () => Promise<void>;
  loadWorkerNetworkConfig: (workerId: string) => Promise<void>;
  scheduleDelayedRefresh: (delayMs: number) => void;
}

export function useAgentHubActions(opts: UseAgentHubActionsOptions) {
  const commandBusyWorker = ref('');
  const batchCommandBusy = ref(false);
  const manualRefreshing = ref(false);
  const pendingWorkerCommands = new Map<string, { id: string; workerName: string; actionLabel: string }>();

  watch(opts.workers, (list) => {
    if (pendingWorkerCommands.size === 0) return;
    for (const wk of list) {
      const pending = pendingWorkerCommands.get(wk.id);
      if (!pending || wk.lastCommandResult?.id !== pending.id) continue;
      pendingWorkerCommands.delete(wk.id);
      if (!wk.lastCommandResult.ok) {
        opts.setFlash(
          wk.lastCommandResult.message ||
            `${pending.workerName}: ${pending.actionLabel} - ${opts.t('agents.hub.commandFailed')}`,
          true,
        );
      }
      void opts.refreshHealthOnly();
    }
  });

  function openDnsProviderSettings() {
    const path = buildPanelPath('/settings');
    if (opts.router) {
      void opts.router.push({ path, query: { tab: 'service', focus: 'dns' } });
    } else if (typeof window !== 'undefined') {
      window.location.assign(`${path}?tab=service&focus=dns`);
    }
  }

  function handleQuickBindSaved() {
    void opts.refreshDomains(['workers', 'inbounds']);
    void resolvePiniaQueryClient().invalidateQueries({ queryKey: QUERY_KEYS.agentDomainsCerts, refetchType: 'none' });
    void opts.domainsTabRef.value?.refreshDnsRecords?.();
  }

  async function selectWorker(workerId: string, openDetail = true) {
    opts.selectedWorkerId.value = workerId;
    if (openDetail) {
      opts.hostDetailOpen.value = true;
    }
    await Promise.all([
      openDetail ? opts.ensureDomainsLoaded(HOST_DETAIL_DOMAINS) : Promise.resolve(),
      opts.loadWorkerNetworkConfig(workerId),
    ]);
  }

  async function handleInboundSaved(_inboundId: string | undefined, message: string) {
    opts.setFlash(message);
    await opts.refreshDomains(['workers', 'inbounds']);
  }

  function jumpToProfile(profileId: string) {
    if (!profileId || !opts.router) return;
    void opts.router.push({
      path: buildPanelPath('/subscriptions'),
      query: { tab: 'profiles', focus: profileId },
    });
  }

  function jumpToInboundsForWorker(workerId: string) {
    opts.inboundFilterWorkerId.value = workerId;
    opts.activeMainTab.value = 'inbounds';
  }

  async function handleTemplateDeployed(message: string) {
    opts.setFlash(message);
    await opts.refreshDomains(['workers', 'inbounds']);
  }

  async function handleHostOverrideSaved(message: string) {
    opts.setFlash(message);
    await opts.refreshDomains(['workers', 'inbounds', 'hosts']);
  }

  async function handleBalancerSaved(message: string) {
    opts.setFlash(message);
    await opts.refreshDomains(['workers', 'routing', 'balancers', 'observatory']);
  }

  async function handleGlobalOutboundSaved(message: string) {
    opts.setFlash(message);
    await opts.refreshDomains(
      opts.hostDetailOpen.value ? ['workers', 'outbounds', 'workerOutbounds'] : ['workers', 'outbounds'],
    );
  }

  async function handleRoutingProfileSaved(message: string) {
    opts.setFlash(message);
    await opts.refreshDomains(['workers', 'routing', 'balancers', 'observatory']);
  }

  function getWorkerCommandLabel(action: WorkerCommandAction): string {
    const labelMap: Record<WorkerCommandAction, string> = {
      restart_xray: opts.t('agents.hub.cmdRestartXray'),
      upgrade_xray: opts.t('agents.hub.cmdUpgradeXray'),
      restart_singbox: opts.t('agents.hub.cmdRestartSingbox'),
      upgrade_singbox: opts.t('agents.hub.cmdUpgradeSingbox'),
      upgrade_worker: opts.t('agents.hub.cmdUpgradeWorker'),
      update_geodata: opts.t('agents.hub.cmdUpdateGeodata'),
      run_netdiag: opts.t('agents.hub.cmdRunNetdiag'),
      retry_config_sync: opts.t('agents.hub.cmdRetryConfigSync'),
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
        opts.setFlash(res.error || opts.t('agents.hub.commandFailed'), true);
        return;
      }
      const label = getWorkerCommandLabel(action);
      if (res.command?.id) {
        pendingWorkerCommands.set(wk.id, { id: res.command.id, workerName: wk.name, actionLabel: label });
      }
      opts.setFlash(opts.t('agents.hub.commandDispatched', { name: wk.name, action: label }));
      if (
        action === 'upgrade_xray' ||
        action === 'upgrade_singbox' ||
        action === 'upgrade_worker' ||
        action === 'update_geodata'
      ) {
        opts.upgradeModalOpen.value = false;
      }
      if (!opts.isAgentStreamConnected.value) {
        opts.scheduleDelayedRefresh(2500);
      }
    } catch (err) {
      opts.setFlash(err instanceof Error ? err.message : String(err), true);
    } finally {
      commandBusyWorker.value = '';
    }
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
        opts.setFlash(opts.t('agents.hub.batchCommandDispatched', { count: succeeded, action: label }));
      } else if (succeeded > 0) {
        opts.setFlash(opts.t('agents.hub.batchCommandPartial', { succeeded, failed, action: label }), true);
      } else {
        opts.setFlash(opts.t('agents.hub.batchCommandFailed', { action: label }), true);
      }

      if (succeeded > 0) {
        opts.upgradeModalOpen.value = false;
        if (!opts.isAgentStreamConnected.value) {
          opts.scheduleDelayedRefresh(2500);
        }
      }
    } finally {
      batchCommandBusy.value = false;
    }
  }

  async function handleOnboardSaved(workerId?: string) {
    opts.editingDialWorker.value = null;
    await opts.refreshDomains(['workers', 'health']);
    if (workerId) {
      await selectWorker(workerId);
    }
  }

  async function handleReconnectWorker(wk: WorkerInfo) {
    commandBusyWorker.value = wk.id;
    try {
      const res = await reconnectAgentWorker<{ success: boolean; error?: string }>(wk.id);
      if (!res.success) {
        opts.setFlash(res.error || opts.t('agents.hub.reconnectFailed'), true);
        return;
      }
      opts.setFlash(opts.t('agents.hub.reconnectDispatched', { name: wk.name }));
      if (!opts.isAgentStreamConnected.value) {
        opts.scheduleDelayedRefresh(1200);
      }
    } catch (err) {
      opts.setFlash(err instanceof Error ? err.message : String(err), true);
    } finally {
      commandBusyWorker.value = '';
    }
  }

  async function handleManualRefresh() {
    if (manualRefreshing.value) return;
    manualRefreshing.value = true;
    try {
      await opts.refreshAll();
    } finally {
      manualRefreshing.value = false;
    }
  }

  async function handleWorkerDeleted(workerId: string) {
    opts.deleteTargetWorker.value = null;
    if (opts.selectedWorkerId.value === workerId) {
      opts.selectedWorkerId.value = '';
      opts.hostDetailOpen.value = false;
    }
    await opts.refreshAll();
  }

  return {
    commandBusyWorker,
    batchCommandBusy,
    manualRefreshing,
    pendingWorkerCommands,
    openDnsProviderSettings,
    handleQuickBindSaved,
    selectWorker,
    handleInboundSaved,
    jumpToProfile,
    jumpToInboundsForWorker,
    handleTemplateDeployed,
    handleHostOverrideSaved,
    handleBalancerSaved,
    handleGlobalOutboundSaved,
    handleRoutingProfileSaved,
    getWorkerCommandLabel,
    sendWorkerCommand,
    sendBatchUpgradeCommand,
    handleOnboardSaved,
    handleReconnectWorker,
    handleManualRefresh,
    handleWorkerDeleted,
  };
}

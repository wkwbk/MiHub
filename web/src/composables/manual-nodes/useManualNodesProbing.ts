import { computed, getCurrentInstance, onUnmounted, ref, type ComputedRef } from 'vue';
import type { StoreResourceItem } from '@/queries/useAppDataQueries.js';
import type { NodeNetworkRuntime, NodeProbeRuntime } from '@/core/types.js';
import { isUdpOnlyProtocol } from '@/core/protocols/constants.js';
import { extractHostAndPort } from '@/lib/utils.js';
import { tcpingNodes } from '@/utils/ping.js';
import { extractErrorMessage } from '@/utils/error-handler.js';
import type { NodeInspectInfo, NodeInspectMap } from '@/composables/manual-nodes/filters.js';
import {
  type AgentProbeMode,
  executeAgentProbeBatch,
  executeAgentProbeChunk,
  executeInspectBatch,
  executeTcpingBatch,
  isAbortError,
  type NodeProbePreset,
  normalizeTcpingToRuntime,
  type PingMode,
  type PingResult,
  probeRuntimeToPingResult,
  useProbePreferences,
} from '@/composables/useNodeProbe.js';
import { t } from '@/i18n/index.js';

export interface UseManualNodesProbingOptions {
  manualNodes: ComputedRef<StoreResourceItem[]>;
  enabledManualNodes: ComputedRef<StoreResourceItem[]>;
  effectiveNodesPool: ComputedRef<StoreResourceItem[]>;
  patchNodesRuntime: (patches: Record<string, { probe?: NodeProbeRuntime; network?: NodeNetworkRuntime }>) => void;
  showToast: (message: string, type?: 'success' | 'error' | 'info' | 'warning') => void;
}

/** Manages node network inspection, TCPing, and Agent probing state and batches. */
export function useManualNodesProbing(options: UseManualNodesProbingOptions) {
  const { manualNodes, enabledManualNodes, effectiveNodesPool, patchNodesRuntime, showToast } = options;

  const nodeInspectMap = computed<NodeInspectMap>(() => {
    const map: NodeInspectMap = {};
    for (const node of effectiveNodesPool.value) {
      if (node.id && node.network && typeof node.network === 'object') {
        map[node.id] = node.network as NodeInspectInfo;
      }
    }
    return map;
  });

  const isInspectingNodes = ref(false);
  const probeProgress = ref<{ done: number; total: number }>({ done: 0, total: 0 });
  let inspectController: AbortController | null = null;
  let pingAllController: AbortController | null = null;

  if (getCurrentInstance()) {
    onUnmounted(() => {
      inspectController?.abort();
      pingAllController?.abort();
    });
  }

  const {
    probePreset,
    setProbePreset,
    pingMode,
    setPingMode,
    agentProbeMode,
    setAgentProbeMode,
    agentProbeSettings,
    updateAgentProbeSettings,
    availableProbeCores,
    isLoadingProbeCores,
    refreshProbeCores,
    ensureProbeCoresLoaded,
  } = useProbePreferences();

  const transientPingResults = ref<Record<string, PingResult>>({});
  const pingingNodes = ref<Set<string>>(new Set());
  const isPingingAll = ref(false);

  const pingResults = computed<Record<string, PingResult>>(() => {
    const map: Record<string, PingResult> = {};
    for (const node of effectiveNodesPool.value) {
      if (!node.id || !node.probe || typeof node.probe !== 'object') continue;
      map[node.id] = probeRuntimeToPingResult(node.probe, node.network);
    }
    for (const [id, transient] of Object.entries(transientPingResults.value)) {
      map[id] = transient;
    }
    return map;
  });

  function setTransientPings(updates: Record<string, PingResult>): void {
    transientPingResults.value = { ...transientPingResults.value, ...updates };
  }

  function clearTransientPings(ids: string[]): void {
    if (ids.length === 0) return;
    const next = { ...transientPingResults.value };
    let changed = false;
    for (const id of ids) {
      if (id in next) {
        delete next[id];
        changed = true;
      }
    }
    if (changed) {
      transientPingResults.value = next;
    }
  }

  async function inspectNodes(
    targetNodes: StoreResourceItem[] = manualNodes.value,
    { force = false, silent = false }: { force?: boolean; silent?: boolean } = {},
  ): Promise<void> {
    const list = (Array.isArray(targetNodes) ? targetNodes : []).filter((n) => n && n.id && n.url);
    if (list.length === 0) return;

    const toQuery: Array<{ id: string; url: string }> = [];
    for (const node of list) {
      if (force || !node.network?.ip) {
        toQuery.push({ id: node.id, url: node.url });
      }
    }

    if (toQuery.length === 0) {
      if (!silent) {
        showToast(t('manualNodes.inspectCompleted', { count: list.length }), 'success');
      }
      return;
    }

    if (isInspectingNodes.value) return;
    isInspectingNodes.value = true;
    inspectController?.abort();
    const controller = new AbortController();
    inspectController = controller;
    if (!silent) {
      probeProgress.value = { done: 0, total: toQuery.length };
    }

    try {
      const { resolvedCount } = await executeInspectBatch(toQuery, {
        forceRefresh: force,
        persist: true,
        signal: controller.signal,
        onChunk: (chunkNetworks, chunkCount) => {
          if (Object.keys(chunkNetworks).length > 0) {
            const runtimePatches: Record<string, { network: NodeNetworkRuntime }> = {};
            for (const [id, network] of Object.entries(chunkNetworks)) {
              runtimePatches[id] = { network };
            }
            patchNodesRuntime(runtimePatches);
          }
          if (!silent) {
            probeProgress.value = {
              done: Math.min(toQuery.length, probeProgress.value.done + chunkCount),
              total: toQuery.length,
            };
          }
        },
      });

      if (controller.signal.aborted) return;

      if (!silent) {
        if (resolvedCount === 0) {
          showToast(t('manualNodes.inspectFailed'), 'error');
        } else if (resolvedCount < toQuery.length) {
          showToast(t('manualNodes.inspectPartial', { resolved: resolvedCount, total: toQuery.length }), 'warning');
        } else {
          showToast(t('manualNodes.inspectCompleted', { count: resolvedCount }), 'success');
        }
      }
    } catch (error: unknown) {
      if (controller.signal.aborted || isAbortError(error)) {
        return;
      }
      if (!silent) {
        showToast(extractErrorMessage(error, t('manualNodes.inspectFailed')), 'error');
      }
    } finally {
      if (inspectController === controller) {
        inspectController = null;
      }
      if (!silent) {
        probeProgress.value = { done: 0, total: 0 };
      }
      isInspectingNodes.value = false;
    }
  }

  async function probeNodesViaAgent(
    targets: Array<{
      id: string;
      name: string;
      url: string;
      rawFormat?: string;
      rawConfig?: Record<string, unknown>;
    }>,
    mode: AgentProbeMode,
    signal?: AbortSignal,
    refreshEntry = false,
  ): Promise<Record<string, NodeProbeRuntime>> {
    const { probes, networks } = await executeAgentProbeChunk(targets, {
      mode,
      settings: agentProbeSettings.value,
      refreshEntry,
      persist: true,
      signal,
    });

    const runtimePatches: Record<string, { probe?: NodeProbeRuntime; network?: NodeNetworkRuntime }> = {};
    for (const target of targets) {
      const probe = probes[target.id];
      const network = networks[target.id];
      runtimePatches[target.id] = {
        probe,
        ...(network ? { network } : {}),
      };
    }

    patchNodesRuntime(runtimePatches);
    return probes;
  }

  async function inspectNodeId(nodeId: string): Promise<void> {
    if (pingingNodes.value.has(nodeId)) return;
    const node = effectiveNodesPool.value.find((n) => n.id === nodeId);
    if (!node || !node.url) return;
    pingingNodes.value.add(nodeId);
    try {
      await inspectNodes([node], { force: true });
    } finally {
      pingingNodes.value.delete(nodeId);
    }
  }

  async function pingNodeId(
    nodeId: string,
    probeOpts?: { preset?: NodeProbePreset; refreshEntry?: boolean },
  ): Promise<void> {
    if (pingingNodes.value.has(nodeId)) return;
    const node = effectiveNodesPool.value.find((n) => n.id === nodeId);
    if (!node) return;

    const effectivePreset: NodeProbePreset = probeOpts?.preset ?? probePreset.value;
    if (effectivePreset === 'inspect') {
      await inspectNodeId(nodeId);
      return;
    }

    const useAgent = effectivePreset === 'standard' || effectivePreset === 'speed';
    const effectivePingMode: PingMode = useAgent ? 'agent' : 'tcping';
    const effectiveAgentMode: AgentProbeMode =
      effectivePreset === 'speed' ? 'speed' : probeOpts?.preset ? 'geo' : agentProbeMode.value;
    const refreshEntry = Boolean(probeOpts?.refreshEntry);

    const hasRawConfig = Boolean(node.rawFormat && node.rawConfig && typeof node.rawConfig === 'object');
    const parsedEndpoint = node.url ? extractHostAndPort(node.url) : { host: '', port: 0 };
    const host = String(parsedEndpoint.host || node.server || '').trim();
    const port = Number(parsedEndpoint.port || node.port || 0);
    if (!hasRawConfig && (!host || !port)) {
      setTransientPings({
        [nodeId]: {
          status: 'error',
          latency: -1,
          mode: effectivePingMode,
          message: t('manualNodes.parseAddressFailed'),
        },
      });
      return;
    }

    if (!useAgent && (!node.url || (typeof isUdpOnlyProtocol === 'function' && isUdpOnlyProtocol(node.url)))) {
      setTransientPings({
        [nodeId]: {
          status: 'unsupported',
          latency: -1,
          mode: 'tcping',
          message: t('manualNodes.udpPingUnsupported'),
        },
      });
      return;
    }

    if (useAgent && availableProbeCores.value !== null && availableProbeCores.value.length === 0) {
      showToast(t('manualNodes.pingAgentCoreMissing'), 'warning');
      return;
    }

    pingingNodes.value.add(nodeId);
    setTransientPings({ [nodeId]: { status: 'loading', latency: 0, mode: effectivePingMode } });

    try {
      if (useAgent) {
        await probeNodesViaAgent(
          [
            {
              id: node.id,
              name: node.name || '',
              url: node.url || '',
              ...(hasRawConfig ? { rawFormat: node.rawFormat, rawConfig: node.rawConfig } : {}),
            },
          ],
          effectiveAgentMode,
          undefined,
          refreshEntry,
        );
        clearTransientPings([nodeId]);
      } else {
        const inspectHost = nodeInspectMap.value[nodeId]?.ip || host;
        const { results, networks, testedAt } = await tcpingNodes(
          [{ id: nodeId, host: inspectHost, port }],
          3000,
          true,
          { includeEntry: true, refreshEntry },
        );
        clearTransientPings([nodeId]);
        const network = networks?.[nodeId];
        patchNodesRuntime({
          [nodeId]: {
            probe: normalizeTcpingToRuntime(results[nodeId], testedAt || new Date().toISOString()),
            ...(network ? { network } : {}),
          },
        });
      }
    } catch (err: unknown) {
      const errMsg = err instanceof Error ? err.message : undefined;
      if (useAgent && errMsg) {
        showToast(errMsg, 'warning');
      }
      setTransientPings({
        [nodeId]: { status: 'error', latency: -1, mode: effectivePingMode, ...(errMsg ? { message: errMsg } : {}) },
      });
    } finally {
      pingingNodes.value.delete(nodeId);
    }
  }

  async function pingAllNodes(
    targetIds: string[] | null = null,
    probeOpts?: { preset?: NodeProbePreset; refreshEntry?: boolean },
  ): Promise<void> {
    if (isPingingAll.value) return;
    const effectivePreset: NodeProbePreset = probeOpts?.preset ?? probePreset.value;
    const refreshEntry = Boolean(probeOpts?.refreshEntry);

    if (effectivePreset === 'inspect') {
      const targetNodes = Array.isArray(targetIds)
        ? manualNodes.value.filter((n) => targetIds.includes(n.id) && Boolean(n.url))
        : enabledManualNodes.value.filter((n) => Boolean(n.url));
      if (targetNodes.length === 0) return;
      isPingingAll.value = true;
      try {
        await inspectNodes(targetNodes, { force: true });
      } finally {
        isPingingAll.value = false;
      }
      return;
    }

    const useAgent = effectivePreset === 'standard' || effectivePreset === 'speed';
    const effectiveAgentMode: AgentProbeMode =
      effectivePreset === 'speed' ? 'speed' : probeOpts?.preset ? 'geo' : agentProbeMode.value;

    if (useAgent && availableProbeCores.value !== null && availableProbeCores.value.length === 0) {
      showToast(t('manualNodes.pingAgentCoreMissing'), 'warning');
      return;
    }
    const nodesToTest = Array.isArray(targetIds)
      ? targetIds.filter((id) => manualNodes.value.some((n) => n.id === id))
      : enabledManualNodes.value.map((n) => n.id);
    if (nodesToTest.length === 0) return;

    isPingingAll.value = true;
    pingAllController?.abort();
    const controller = new AbortController();
    pingAllController = controller;
    showToast(t('manualNodes.pingStarted', { count: nodesToTest.length }), 'info');

    try {
      if (useAgent) {
        const agentTargets: Array<{
          id: string;
          name: string;
          url: string;
          rawFormat?: string;
          rawConfig?: Record<string, unknown>;
        }> = [];
        const initialUpdates: Record<string, PingResult> = {};
        for (const nodeId of nodesToTest) {
          const node = manualNodes.value.find((n) => n.id === nodeId);
          if (!node) continue;
          const hasRaw = Boolean(node.rawFormat && node.rawConfig && typeof node.rawConfig === 'object');
          if (!node.url && !hasRaw) continue;
          pingingNodes.value.add(nodeId);
          initialUpdates[nodeId] = { status: 'loading', latency: 0, mode: 'agent' };
          agentTargets.push({
            id: node.id,
            name: node.name || '',
            url: node.url || '',
            ...(hasRaw ? { rawFormat: node.rawFormat, rawConfig: node.rawConfig } : {}),
          });
        }
        setTransientPings(initialUpdates);

        let testedCount = 0;
        probeProgress.value = { done: 0, total: agentTargets.length };

        const batchOutcome = await executeAgentProbeBatch(agentTargets, {
          mode: effectiveAgentMode,
          settings: agentProbeSettings.value,
          refreshEntry,
          persist: true,
          signal: controller.signal,
          onAborted: (remaining) => {
            const remIds = remaining.map((item) => item.id);
            clearTransientPings(remIds);
            remIds.forEach((id) => pingingNodes.value.delete(id));
          },
          onChunk: (chunk, { probes, networks }) => {
            const runtimePatches: Record<string, { probe?: NodeProbeRuntime; network?: NodeNetworkRuntime }> = {};
            for (const target of chunk) {
              const probe = probes[target.id];
              const network = networks[target.id];
              runtimePatches[target.id] = {
                probe,
                ...(network ? { network } : {}),
              };
            }
            patchNodesRuntime(runtimePatches);
            clearTransientPings(chunk.map((item) => item.id));
            for (const item of chunk) {
              testedCount++;
              pingingNodes.value.delete(item.id);
            }
            probeProgress.value = { done: Math.min(agentTargets.length, testedCount), total: agentTargets.length };
          },
          onError: (remaining, errMsg) => {
            const failUpdates: Record<string, PingResult> = {};
            for (const rem of remaining) {
              failUpdates[rem.id] = { status: 'error', latency: -1, mode: 'agent', message: errMsg };
              pingingNodes.value.delete(rem.id);
            }
            setTransientPings(failUpdates);
            showToast(errMsg, 'error');
          },
        });
        if (!batchOutcome.aborted && !batchOutcome.error && !controller.signal.aborted) {
          showToast(t('manualNodes.pingAgentCompleted', { ok: batchOutcome.okCount, total: testedCount }), 'success');
        }
        return;
      }

      const batchTargets: Array<{ id: string; host: string; port: string | number }> = [];
      const loadingUpdates: Record<string, PingResult> = {};
      for (const nodeId of nodesToTest) {
        const node = manualNodes.value.find((n) => n.id === nodeId);
        if (!node) continue;
        const { host, port } = extractHostAndPort(node.url);
        if (!host || !port) {
          loadingUpdates[nodeId] = {
            status: 'error',
            latency: -1,
            mode: 'tcping',
            message: t('manualNodes.parseAddressFailed'),
          };
        } else if (typeof isUdpOnlyProtocol === 'function' && isUdpOnlyProtocol(node.url)) {
          loadingUpdates[nodeId] = {
            status: 'unsupported',
            latency: -1,
            mode: 'tcping',
            message: t('manualNodes.udpPingUnsupported'),
          };
        } else {
          pingingNodes.value.add(nodeId);
          loadingUpdates[nodeId] = { status: 'loading', latency: 0, mode: 'tcping' };
          batchTargets.push({ id: nodeId, host: nodeInspectMap.value[nodeId]?.ip || host, port });
        }
      }
      setTransientPings(loadingUpdates);
      probeProgress.value = { done: nodesToTest.length - batchTargets.length, total: nodesToTest.length };

      const tcpingOutcome = await executeTcpingBatch(batchTargets, {
        timeoutMs: 3000,
        persist: true,
        includeEntry: true,
        refreshEntry,
        chunkSize: 20,
        signal: controller.signal,
        onAborted: (remaining) => {
          const remIds = remaining.map((item) => item.id);
          clearTransientPings(remIds);
        },
        onChunk: (chunk, { results, networks, testedAt }) => {
          clearTransientPings(chunk.map((item) => item.id));
          const runtimePatches: Record<string, { probe: NodeProbeRuntime; network?: NodeNetworkRuntime }> = {};
          const fallbackAt = testedAt || new Date().toISOString();
          for (const item of chunk) {
            const network = networks?.[item.id];
            runtimePatches[item.id] = {
              probe: normalizeTcpingToRuntime(results[item.id], fallbackAt),
              ...(network ? { network } : {}),
            };
            pingingNodes.value.delete(item.id);
          }
          patchNodesRuntime(runtimePatches);
          probeProgress.value = {
            done: Math.min(nodesToTest.length, probeProgress.value.done + chunk.length),
            total: nodesToTest.length,
          };
        },
        onChunkError: (chunk) => {
          const errUpdates: Record<string, PingResult> = {};
          for (const item of chunk) {
            errUpdates[item.id] = { status: 'error', latency: -1, mode: 'tcping' };
            pingingNodes.value.delete(item.id);
          }
          setTransientPings(errUpdates);
          probeProgress.value = {
            done: Math.min(nodesToTest.length, probeProgress.value.done + chunk.length),
            total: nodesToTest.length,
          };
        },
      });
      if (tcpingOutcome.aborted) {
        return;
      }
      if (!controller.signal.aborted) {
        showToast(t('manualNodes.pingCompleted', { count: nodesToTest.length }), 'success');
      }
    } finally {
      if (pingAllController === controller) {
        pingAllController = null;
      }
      nodesToTest.forEach((id) => pingingNodes.value.delete(id));
      probeProgress.value = { done: 0, total: 0 };
      isPingingAll.value = false;
    }
  }

  function stopProbing(): void {
    pingAllController?.abort();
    inspectController?.abort();
    const loadingIds = Object.entries(transientPingResults.value)
      .filter(([, result]) => result.status === 'loading')
      .map(([id]) => id);
    if (loadingIds.length > 0) {
      clearTransientPings(loadingIds);
      for (const id of loadingIds) {
        pingingNodes.value.delete(id);
      }
    }
    probeProgress.value = { done: 0, total: 0 };
  }

  return {
    nodeInspectMap,
    isInspectingNodes,
    probePreset,
    setProbePreset,
    pingMode,
    setPingMode,
    agentProbeMode,
    setAgentProbeMode,
    agentProbeSettings,
    updateAgentProbeSettings,
    availableProbeCores,
    isLoadingProbeCores,
    ensureProbeCoresLoaded,
    refreshProbeCores,
    inspectNodes,
    inspectNodeId,
    pingResults,
    pingingNodes,
    isPingingAll,
    probeProgress,
    stopProbing,
    pingNodeId,
    pingAllNodes,
  };
}

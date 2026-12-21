import { computed, getCurrentInstance, onUnmounted, ref } from 'vue';
import { storeToRefs } from 'pinia';
import type { MutationResult, NodeRenameUpdate, RecordPatchOptions } from '@/stores/data-store/types.js';
import { useDataStore } from '@/stores/useDataStore.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { useResourceTags, type TagBatchMode, type TagBatchUpdatePayload } from '@/composables/useResourceTags.js';
import type { StoreResourceItem } from '@/queries/useAppDataQueries.js';
import type { NodeNetworkRuntime, NodeProbeRuntime } from '@/core/types.js';
import { cleanNodeUrl } from '@/core/node/node-cleaner.js';
import { extractNodeName } from '@/core/node/node-name.js';
import { isUdpOnlyProtocol } from '@/core/protocols/constants.js';
import { extractHostAndPort } from '@/lib/utils.js';
import { isRemoteSubscriptionItem } from '@/core/utils/url-validators.js';
import { tcpingNodes } from '@/utils/ping.js';
import { extractErrorMessage } from '@/utils/error-handler.js';
import {
  filterManualNodes,
  isManualNodeEntry,
  type NodeAttributeFilters,
  type NodeInspectInfo,
  type NodeInspectMap,
} from '@/composables/manual-nodes/filters.js';
import { useListPagination } from '@/composables/useListPagination.js';
import { buildDedupPlan as buildDedupPlanCore, type DedupPlan } from '@/composables/manual-nodes/dedup.js';
import { buildAutoSortedSubscriptions, sortNodesByLatencyList } from '@/composables/manual-nodes/sorting.js';
import { applyItemTags, getItemTags, normalizeTagList } from '@/utils/tags.js';
import { confirmAction } from '@/composables/useConfirm.js';
import {
  type AgentProbeMode,
  type AgentProbeSettings,
  DEFAULT_AGENT_PROBE_SETTINGS,
  executeAgentProbeChunk,
  executeInspectBatch,
  isAbortError,
  type NodeProbePreset,
  normalizeAgentProbeSettings,
  normalizeTcpingToRuntime,
  type PingMode,
  type PingResult,
  useProbePreferences,
} from '@/composables/useNodeProbe.js';
import { t } from '@/i18n/index.js';

export type {
  AgentProbeMode,
  AgentProbeSettings,
  NodeProbePreset,
  PingMode,
  PingResult,
  TagBatchMode,
  TagBatchUpdatePayload,
};
export { DEFAULT_AGENT_PROBE_SETTINGS, normalizeAgentProbeSettings };

export function useManualNodes() {
  const { showToast } = useToastStore();
  const dataStore = useDataStore();
  const { subscriptions: allSubscriptions } = storeToRefs(dataStore);

  const manualNodes = computed<StoreResourceItem[]>(() => {
    return (allSubscriptions.value || []).filter(isManualNodeEntry);
  });

  const searchTerm = ref('');
  const {
    activeTagFilters,
    tags: manualNodeTags,
    setTagFilters,
    toggleTagFilter,
    renameTag,
    deleteTag,
    reorderTags,
    batchUpdateTags,
  } = useResourceTags({
    items: manualNodes,
    tagOrderKey: 'manualNodeTagOrder',
    batchUpdateTagsRecord: (updates) => dataStore.batchUpdateNodeTagsRecord(updates),
    batchTagsUpdatedKey: 'manualNodes.batchTagsUpdated',
  });
  const attrFilters = ref<Required<NodeAttributeFilters>>({ protocol: '', country: '', network: '' });

  // --- 节点网络与测速状态（由 SQLite 持久化字段 node.network / node.probe 直接派生） ---
  const nodeInspectMap = computed<NodeInspectMap>(() => {
    const map: NodeInspectMap = {};
    for (const node of manualNodes.value) {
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

  function toggleProtocolFilter(protocol: string): void {
    const normalized = String(protocol || '')
      .trim()
      .toLowerCase();
    attrFilters.value = {
      ...attrFilters.value,
      protocol: attrFilters.value.protocol === normalized ? '' : normalized,
    };
  }

  function toggleCountryFilter(countryCode: string): void {
    const normalized = String(countryCode || '')
      .trim()
      .toUpperCase();
    attrFilters.value = {
      ...attrFilters.value,
      country: attrFilters.value.country === normalized ? '' : normalized,
    };
  }

  function toggleNetworkFilter(networkType: string): void {
    const normalized = String(networkType || '')
      .trim()
      .toLowerCase();
    attrFilters.value = {
      ...attrFilters.value,
      network: attrFilters.value.network === normalized ? '' : normalized,
    };
  }

  function clearAttrFilters(): void {
    attrFilters.value = { protocol: '', country: '', network: '' };
  }

  const filteredManualNodes = computed<StoreResourceItem[]>(() => {
    return filterManualNodes(
      manualNodes.value,
      searchTerm.value,
      activeTagFilters.value,
      attrFilters.value,
      nodeInspectMap.value,
    );
  });

  const {
    currentPage: manualNodesCurrentPage,
    itemsPerPage: manualNodesPerPage,
    totalPages: manualNodesTotalPages,
    paginatedItems: paginatedManualNodes,
    changePage: changeManualNodesPage,
  } = useListPagination(filteredManualNodes, {
    storageKey: 'manualNodesPPS',
    resetDeps: [searchTerm, activeTagFilters, attrFilters],
  });

  const enabledManualNodes = computed(() => manualNodes.value.filter((n) => n.enabled));

  async function batchDeleteNodes(nodeIds: string[]) {
    if (!nodeIds || nodeIds.length === 0) {
      return { ok: true, data: { deletedIds: [], updatedProfiles: [] } };
    }

    const res = await dataStore.batchDeleteNodesRecord({ ids: nodeIds });
    if (res.ok) {
      showToast(t('manualNodes.deletedCount', { count: nodeIds.length }), 'success');
    }
    return res;
  }

  async function batchRenameNodes(
    updates: NodeRenameUpdate[],
    options: { silent?: boolean } = {},
  ): Promise<MutationResult<StoreResourceItem[]>> {
    if (!Array.isArray(updates) || updates.length === 0) {
      return { ok: true, data: [] };
    }

    const res = await dataStore.batchRenameNodesRecord(updates, options);
    if (!options.silent && res.ok) {
      showToast(t('manualNodes.batchRenamed', { count: updates.length }), 'success');
    }
    return res;
  }

  async function addNode(node: StoreResourceItem): Promise<MutationResult<StoreResourceItem>> {
    const cleanedUrl = cleanNodeUrl(node.url);
    const normalizedNode = applyItemTags(
      {
        ...node,
        url: cleanedUrl,
        ...(/^https?:\/\//i.test(cleanedUrl) ? { isManualNode: true } : {}),
      },
      node.tags,
    );
    if (!normalizedNode.name) {
      normalizedNode.name = extractNodeName(normalizedNode.url);
    }
    const res = await dataStore.createNode(normalizedNode);
    if (res.ok) {
      manualNodesCurrentPage.value = 1;
    }
    return res;
  }

  async function updateNode(
    updatedNode: StoreResourceItem,
    options: RecordPatchOptions = {},
  ): Promise<MutationResult<StoreResourceItem>> {
    const cleanedUrl = cleanNodeUrl(updatedNode.url);
    const normalizedNode = applyItemTags(
      {
        ...updatedNode,
        url: cleanedUrl,
        ...(/^https?:\/\//i.test(cleanedUrl) ? { isManualNode: true } : {}),
      },
      updatedNode.tags,
    );
    return await dataStore.updateNodeRecord(normalizedNode.id, normalizedNode, options);
  }

  async function deleteNode(nodeId: string) {
    const target = manualNodes.value.find((n) => n.id === nodeId);
    const displayName = target?.name?.trim() || t('manualNodes.unnamed');
    const confirmed = await confirmAction({
      title: t('manualNodes.deleteConfirmTitle'),
      message: t('manualNodes.deleteConfirmBody', { name: displayName }),
      confirmText: t('actions.delete'),
      variant: 'danger',
    });
    if (!confirmed) return null;
    return await dataStore.deleteNodeRecord(nodeId);
  }

  async function deleteAllNodes() {
    if (manualNodes.value.length === 0) {
      showToast(t('manualNodes.noNodesToDelete'), 'info');
      return { ok: true, data: { deletedIds: [], updatedProfiles: [] } };
    }

    const res = await dataStore.batchDeleteNodesRecord({ all: true });
    if (res.ok) {
      manualNodesCurrentPage.value = 1;
      showToast(t('manualNodes.clearedCount', { count: manualNodes.value.length }), 'success');
    }
    return res;
  }

  async function addNodesFromBulk(
    nodes: Array<
      | StoreResourceItem
      | { id?: string; name: string; url: string; enabled: boolean; tags?: string[]; [key: string]: unknown }
    >,
    tagsInput: string | string[] = [],
  ): Promise<MutationResult<StoreResourceItem[]>> {
    const extraTags = normalizeTagList(tagsInput);
    const prepared = nodes.map((raw) => {
      const node = { ...raw };
      node.url = cleanNodeUrl(node.url);
      if (/^https?:\/\//i.test(node.url)) {
        (node as Record<string, unknown>).isManualNode = true;
      }
      const mergedTags =
        extraTags.length > 0 ? normalizeTagList([...extraTags, ...getItemTags(node)]) : getItemTags(node);
      return applyItemTags(node, mergedTags) as StoreResourceItem;
    });
    return await dataStore.createNodesBatch(prepared);
  }

  const buildDedupPlan = (): DedupPlan => buildDedupPlanCore(manualNodes.value);

  async function applyDedupPlan(plan: DedupPlan | null | undefined) {
    if (!plan || !plan.removeNodes || plan.removeNodes.length === 0) {
      showToast(t('manualNodes.noDuplicates'), 'info');
      return { ok: true, data: { deletedIds: [], updatedProfiles: [] } };
    }

    const idsToRemove = plan.removeNodes.map((node) => node.id);
    if (idsToRemove.length === 0) {
      showToast(t('manualNodes.noDuplicates'), 'info');
      return { ok: true, data: { deletedIds: [], updatedProfiles: [] } };
    }
    const res = await dataStore.batchDeleteNodesRecord({ ids: idsToRemove });
    if (res.ok) {
      showToast(t('manualNodes.removedDuplicates', { count: idsToRemove.length }), 'success');
      manualNodesCurrentPage.value = 1;
    }
    return res;
  }

  async function autoSortNodes(): Promise<MutationResult<StoreResourceItem[]>> {
    const mergedList = buildAutoSortedSubscriptions(allSubscriptions.value || [], manualNodes.value);
    const orderedIds = mergedList.filter((item) => isManualNodeEntry(item)).map((item) => item.id);
    const res = await dataStore.reorderNodesRecord(orderedIds, mergedList);
    if (res.ok) {
      manualNodesCurrentPage.value = 1;
    }
    return res;
  }

  async function sortNodesByLatency(): Promise<boolean> {
    const results = pingResults.value || {};
    const hasAnyLatency = Object.values(results).some(
      (item) => item && item.status === 'ok' && Number.isFinite(item.latency),
    );
    if (!hasAnyLatency) return false;

    const nodes = sortNodesByLatencyList(manualNodes.value, results);

    const otherItems = (allSubscriptions.value || []).filter((item) => !nodes.some((n) => n.id === item.id));
    const res = await dataStore.reorderNodesRecord(
      nodes.map((n) => n.id),
      [...nodes, ...otherItems],
    );

    if (res.ok) {
      manualNodesCurrentPage.value = 1;
    }
    return res.ok;
  }

  async function reorderManualNodes(newOrder: StoreResourceItem[]): Promise<MutationResult<StoreResourceItem[]>> {
    const currentManualNodes = manualNodes.value;
    const reorderedVisibleNodes = [...(newOrder || [])];
    const newOrderIds = new Set(reorderedVisibleNodes.map((node) => node.id));
    const orderedManualNodes =
      newOrderIds.size > 0 && newOrderIds.size < currentManualNodes.length
        ? currentManualNodes.map((node) => {
            if (!newOrderIds.has(node.id)) return node;
            return reorderedVisibleNodes.shift() ?? node;
          })
        : reorderedVisibleNodes;

    const currentSubscriptions = (allSubscriptions.value || []).filter((item) => isRemoteSubscriptionItem(item));

    const mergedList = [...orderedManualNodes, ...currentSubscriptions];
    return await dataStore.reorderNodesRecord(
      orderedManualNodes.map((n) => n.id),
      mergedList,
    );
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
            dataStore.patchNodesRuntime(runtimePatches);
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
          showToast(
            t('manualNodes.inspectPartial', { resolved: resolvedCount, total: toQuery.length }),
            'warning',
          );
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

    dataStore.patchNodesRuntime(runtimePatches);
    return probes;
  }

  const transientPingResults = ref<Record<string, PingResult>>({});
  const pingingNodes = ref<Set<string>>(new Set());
  const isPingingAll = ref(false);

  const pingResults = computed<Record<string, PingResult>>(() => {
    const map: Record<string, PingResult> = {};
    for (const node of manualNodes.value) {
      if (!node.id || !node.probe || typeof node.probe !== 'object') continue;
      const p = node.probe;
      const status: PingResult['status'] =
        p.status === 'ok' || p.status === 'timeout' || p.status === 'error' || p.status === 'unsupported'
          ? p.status
          : 'error';
      map[node.id] = {
        status,
        latency: typeof p.latency === 'number' ? p.latency : -1,
        mode: p.mode === 'agent' ? 'agent' : 'tcping',
        ...(p.message ? { message: p.message } : {}),
        ...(p.probeMode ? { probeMode: p.probeMode } : {}),
        ...(p.coreEngine ? { coreEngine: p.coreEngine } : {}),
        ...(typeof p.speedMbps === 'number' && p.speedMbps > 0 ? { speedMbps: p.speedMbps } : {}),
        ...(p.speedError ? { speedError: p.speedError } : {}),
        ...(p.testedAt ? { testedAt: p.testedAt } : {}),
        ...(node.network?.exitCountryCode ? { country: node.network.exitCountryCode } : {}),
        ...(node.network?.exitIp ? { exitIp: node.network.exitIp } : {}),
        ...(node.network?.exitAsn ? { asn: node.network.exitAsn } : {}),
        ...(node.network?.exitOrg ? { org: node.network.exitOrg } : {}),
      };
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

  async function inspectNodeId(nodeId: string): Promise<void> {
    if (pingingNodes.value.has(nodeId)) return;
    const node = manualNodes.value.find((n) => n.id === nodeId);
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
    options?: { preset?: NodeProbePreset; refreshEntry?: boolean },
  ): Promise<void> {
    if (pingingNodes.value.has(nodeId)) return;
    const node = manualNodes.value.find((n) => n.id === nodeId);
    if (!node) return;

    const effectivePreset: NodeProbePreset = options?.preset ?? probePreset.value;
    if (effectivePreset === 'inspect') {
      await inspectNodeId(nodeId);
      return;
    }

    const useAgent = effectivePreset === 'standard' || effectivePreset === 'speed';
    const effectivePingMode: PingMode = useAgent ? 'agent' : 'tcping';
    const effectiveAgentMode: AgentProbeMode =
      effectivePreset === 'speed' ? 'speed' : options?.preset ? 'geo' : agentProbeMode.value;
    const refreshEntry = Boolean(options?.refreshEntry);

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
        dataStore.patchNodesRuntime({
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
    options?: { preset?: NodeProbePreset; refreshEntry?: boolean },
  ): Promise<void> {
    if (isPingingAll.value) return;
    const effectivePreset: NodeProbePreset = options?.preset ?? probePreset.value;
    const refreshEntry = Boolean(options?.refreshEntry);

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
      effectivePreset === 'speed' ? 'speed' : options?.preset ? 'geo' : agentProbeMode.value;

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

        const chunkSize =
          effectiveAgentMode === 'speed'
            ? Math.min(10, Math.max(agentProbeSettings.value.speedConcurrency * 2, 2))
            : 20;
        let okCount = 0;
        let testedCount = 0;
        probeProgress.value = { done: 0, total: agentTargets.length };

        for (let i = 0; i < agentTargets.length; i += chunkSize) {
          if (controller.signal.aborted) {
            const remIds = agentTargets.slice(i).map((item) => item.id);
            clearTransientPings(remIds);
            remIds.forEach((id) => pingingNodes.value.delete(id));
            return;
          }
          const chunk = agentTargets.slice(i, i + chunkSize);
          try {
            const chunkMap = await probeNodesViaAgent(
              chunk,
              effectiveAgentMode,
              controller.signal,
              refreshEntry,
            );
            if (controller.signal.aborted) {
              const remIds = agentTargets.slice(i).map((item) => item.id);
              clearTransientPings(remIds);
              remIds.forEach((id) => pingingNodes.value.delete(id));
              return;
            }
            clearTransientPings(chunk.map((item) => item.id));
            for (const item of chunk) {
              if (chunkMap[item.id]?.status === 'ok') okCount++;
              testedCount++;
              pingingNodes.value.delete(item.id);
            }
            probeProgress.value = { done: Math.min(agentTargets.length, testedCount), total: agentTargets.length };
          } catch (err: unknown) {
            if (controller.signal.aborted || isAbortError(err)) {
              const remIds = agentTargets.slice(i).map((item) => item.id);
              clearTransientPings(remIds);
              remIds.forEach((id) => pingingNodes.value.delete(id));
              return;
            }
            const errMsg = extractErrorMessage(err, t('manualNodes.pingAgentFailed'));
            const failUpdates: Record<string, PingResult> = {};
            for (let j = i; j < agentTargets.length; j++) {
              const rem = agentTargets[j];
              failUpdates[rem.id] = { status: 'error', latency: -1, mode: 'agent', message: errMsg };
              pingingNodes.value.delete(rem.id);
            }
            setTransientPings(failUpdates);
            showToast(errMsg, 'error');
            return;
          }
        }
        if (!controller.signal.aborted) {
          showToast(t('manualNodes.pingAgentCompleted', { ok: okCount, total: testedCount }), 'success');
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

      const CHUNK_SIZE = 20;
      for (let i = 0; i < batchTargets.length; i += CHUNK_SIZE) {
        if (controller.signal.aborted) {
          clearTransientPings(batchTargets.slice(i).map((item) => item.id));
          return;
        }
        const chunk = batchTargets.slice(i, i + CHUNK_SIZE);
        try {
          const { results, networks, testedAt } = await tcpingNodes(chunk, 3000, true, {
            signal: controller.signal,
            includeEntry: true,
            refreshEntry,
          });
          if (controller.signal.aborted) {
            clearTransientPings(batchTargets.slice(i).map((item) => item.id));
            return;
          }
          clearTransientPings(chunk.map((item) => item.id));
          const runtimePatches: Record<string, { probe: NodeProbeRuntime; network?: NodeNetworkRuntime }> = {};
          for (const item of chunk) {
            const network = networks?.[item.id];
            runtimePatches[item.id] = {
              probe: normalizeTcpingToRuntime(results[item.id], testedAt || new Date().toISOString()),
              ...(network ? { network } : {}),
            };
            pingingNodes.value.delete(item.id);
          }
          dataStore.patchNodesRuntime(runtimePatches);
        } catch (err: unknown) {
          if (controller.signal.aborted || isAbortError(err)) {
            clearTransientPings(batchTargets.slice(i).map((item) => item.id));
            return;
          }
          const errUpdates: Record<string, PingResult> = {};
          for (const item of chunk) {
            errUpdates[item.id] = { status: 'error', latency: -1, mode: 'tcping' };
            pingingNodes.value.delete(item.id);
          }
          setTransientPings(errUpdates);
        }
        probeProgress.value = {
          done: Math.min(nodesToTest.length, probeProgress.value.done + chunk.length),
          total: nodesToTest.length,
        };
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
    manualNodes,
    manualNodeTags,
    manualNodesCurrentPage,
    manualNodesTotalPages,
    paginatedManualNodes,
    enabledManualNodesCount: computed(() => enabledManualNodes.value.length),
    searchTerm,
    activeTagFilters,
    attrFilters,
    toggleProtocolFilter,
    toggleCountryFilter,
    toggleNetworkFilter,
    clearAttrFilters,
    changeManualNodesPage,
    addNode,
    updateNode,
    deleteNode,
    deleteAllNodes,
    addNodesFromBulk,
    autoSortNodes,
    sortNodesByLatency,
    buildDedupPlan,
    applyDedupPlan,
    reorderManualNodes,
    renameTag,
    deleteTag,
    reorderTags,
    setTagFilters,
    toggleTagFilter,
    batchUpdateTags,
    batchDeleteNodes,
    batchRenameNodes,
    manualNodesPerPage,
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

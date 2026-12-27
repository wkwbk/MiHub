import { computed, ref } from 'vue';
import { storeToRefs } from 'pinia';
import type { MutationResult, NodeRenameUpdate, RecordPatchOptions } from '@/stores/data-store/types.js';
import { useDataStore } from '@/stores/useDataStore.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { useResourceTags, type TagBatchMode, type TagBatchUpdatePayload } from '@/composables/useResourceTags.js';
import { useManualNodesServerPage } from '@/composables/manual-nodes/useManualNodesServerPage.js';
import { useManualNodesProbing } from '@/composables/manual-nodes/useManualNodesProbing.js';
import type { StoreResourceItem } from '@/queries/useAppDataQueries.js';
import { cleanNodeUrl } from '@/core/node/node-cleaner.js';
import { extractNodeName } from '@/core/node/node-name.js';
import { isRemoteSubscriptionItem } from '@/core/utils/url-validators.js';
import {
  collectNodeAttributeOptions,
  filterManualNodes,
  isManualNodeEntry,
  type NodeAttributeFilters,
  type NodeAttributeOptions,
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
  type NodeProbePreset,
  normalizeAgentProbeSettings,
  type PingMode,
  type PingResult,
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

export interface UseManualNodesOptions {
  serverPagination?: boolean;
}

export function useManualNodes(options: UseManualNodesOptions = {}) {
  const serverPagination = Boolean(options.serverPagination);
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
    renameTag: renameTagBase,
    deleteTag: deleteTagBase,
    reorderTags: reorderTagsBase,
    batchUpdateTags: batchUpdateTagsBase,
  } = useResourceTags({
    items: manualNodes,
    tagOrderKey: 'manualNodeTagOrder',
    batchUpdateTagsRecord: (updates) => dataStore.batchUpdateNodeTagsRecord(updates),
    batchTagsUpdatedKey: 'manualNodes.batchTagsUpdated',
  });
  const attrFilters = ref<Required<NodeAttributeFilters>>({ protocol: '', country: '', network: '' });

  const storeNodesById = computed(() => {
    const map = new Map<string, StoreResourceItem>();
    for (const node of manualNodes.value) {
      if (node.id) map.set(node.id, node);
    }
    return map;
  });

  const localInspectMap = computed<NodeInspectMap>(() => {
    const map: NodeInspectMap = {};
    for (const node of manualNodes.value) {
      if (node.id && node.network && typeof node.network === 'object') {
        map[node.id] = node.network as NodeInspectInfo;
      }
    }
    return map;
  });

  const filteredManualNodes = computed<StoreResourceItem[]>(() => {
    return filterManualNodes(
      manualNodes.value,
      searchTerm.value,
      activeTagFilters.value,
      attrFilters.value,
      localInspectMap.value,
    );
  });

  const pagination = useListPagination(filteredManualNodes, {
    storageKey: 'manualNodesPPS',
    resetDeps: [searchTerm, activeTagFilters, attrFilters],
  });

  const manualNodesPerPage = pagination.itemsPerPage;
  const serverPage = useManualNodesServerPage({
    enabled: serverPagination,
    itemsPerPage: manualNodesPerPage,
    searchTerm,
    activeTagFilters,
    attrFilters,
    storeNodesById,
    onErrorToast: (msg) => showToast(msg, 'error'),
  });

  const effectiveNodesPool = computed<StoreResourceItem[]>(() => {
    if (!serverPagination) return manualNodes.value;
    const seen = new Set<string>();
    const combined: StoreResourceItem[] = [];
    for (const item of serverPage.paginatedItems.value) {
      if (item.id && !seen.has(item.id)) {
        seen.add(item.id);
        combined.push(item);
      }
    }
    for (const item of manualNodes.value) {
      if (item.id && !seen.has(item.id)) {
        seen.add(item.id);
        combined.push(item);
      }
    }
    return combined;
  });

  const enabledManualNodes = computed(() => manualNodes.value.filter((n) => n.enabled));

  // --- 节点网络与测速状态 ---
  const {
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
  } = useManualNodesProbing({
    manualNodes,
    enabledManualNodes,
    effectiveNodesPool,
    patchNodesRuntime: (patches) => dataStore.patchNodesRuntime(patches),
    showToast,
  });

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

  const manualNodesCurrentPage = serverPagination ? serverPage.currentPage : pagination.currentPage;
  const manualNodesTotalPages = serverPagination ? serverPage.totalPages : pagination.totalPages;
  const paginatedManualNodes = serverPagination ? serverPage.paginatedItems : pagination.paginatedItems;

  function changeManualNodesPage(page: number | string): void {
    if (serverPagination) {
      serverPage.changePage(page);
      return;
    }
    pagination.changePage(page);
  }

  const serverAttributeOptions = computed<NodeAttributeOptions>(() =>
    serverPagination
      ? serverPage.attributeOptions.value
      : collectNodeAttributeOptions(manualNodes.value, nodeInspectMap.value),
  );

  const isInitialLoading = computed(() => (serverPagination ? serverPage.isInitialLoading.value : dataStore.isLoading));
  const isPageFetching = computed(() => serverPagination && serverPage.isPageFetching.value);
  const manualNodesTotalCount = computed(() =>
    serverPagination ? serverPage.totalCount.value : manualNodes.value.length,
  );
  const filteredManualNodesCount = computed(() =>
    serverPagination ? serverPage.filteredCount.value : filteredManualNodes.value.length,
  );
  const effectiveManualNodeTags = computed(() => (serverPagination ? serverPage.tags.value : manualNodeTags.value));

  async function batchDeleteNodes(nodeIds: string[]) {
    if (!nodeIds || nodeIds.length === 0) {
      return { ok: true, data: { deletedIds: [], updatedProfiles: [] } };
    }

    const res = await dataStore.batchDeleteNodesRecord({ ids: nodeIds });
    if (res.ok) {
      showToast(t('manualNodes.deletedCount', { count: nodeIds.length }), 'success');
      serverPage.invalidateAndReload();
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
    if (res.ok) {
      if (!options.silent) {
        showToast(t('manualNodes.batchRenamed', { count: updates.length }), 'success');
      }
      serverPage.invalidateAndReload();
    }
    return res;
  }

  async function renameTag(oldName: string, newName: string): Promise<boolean> {
    const ok = await renameTagBase(oldName, newName);
    if (ok) serverPage.invalidateAndReload();
    return ok;
  }

  async function deleteTag(tagName: string): Promise<boolean> {
    const ok = await deleteTagBase(tagName);
    if (ok) serverPage.invalidateAndReload();
    return ok;
  }

  async function reorderTags(newOrder: string[]): Promise<void> {
    await reorderTagsBase(newOrder);
    serverPage.invalidateAndReload();
  }

  async function batchUpdateTags(nodeIds: string[], payload: TagBatchUpdatePayload) {
    const res = await batchUpdateTagsBase(nodeIds, payload);
    if (res.ok) serverPage.invalidateAndReload();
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
      if (serverPagination) {
        serverPage.invalidateAndReload({ resetToFirstPage: true });
      } else {
        manualNodesCurrentPage.value = 1;
      }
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
    const res = await dataStore.updateNodeRecord(normalizedNode.id, normalizedNode, options);
    if (res.ok) serverPage.invalidateAndReload();
    return res;
  }

  async function deleteNode(nodeId: string) {
    const target = effectiveNodesPool.value.find((n) => n.id === nodeId);
    const displayName = target?.name?.trim() || t('manualNodes.unnamed');
    const confirmed = await confirmAction({
      title: t('manualNodes.deleteConfirmTitle'),
      message: t('manualNodes.deleteConfirmBody', { name: displayName }),
      confirmText: t('actions.delete'),
      variant: 'danger',
    });
    if (!confirmed) return null;
    const res = await dataStore.deleteNodeRecord(nodeId);
    if (res?.ok) serverPage.invalidateAndReload();
    return res;
  }

  async function deleteAllNodes() {
    if (manualNodesTotalCount.value === 0) {
      showToast(t('manualNodes.noNodesToDelete'), 'info');
      return { ok: true, data: { deletedIds: [], updatedProfiles: [] } };
    }

    const res = await dataStore.batchDeleteNodesRecord({ all: true });
    if (res.ok) {
      showToast(t('manualNodes.clearedCount', { count: manualNodesTotalCount.value }), 'success');
      if (serverPagination) {
        serverPage.invalidateAndReload({ resetToFirstPage: true });
      } else {
        manualNodesCurrentPage.value = 1;
      }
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
    const res = await dataStore.createNodesBatch(prepared);
    if (res.ok) serverPage.invalidateAndReload();
    return res;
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
      if (serverPagination) {
        serverPage.invalidateAndReload({ resetToFirstPage: true });
      } else {
        manualNodesCurrentPage.value = 1;
      }
    }
    return res;
  }

  async function autoSortNodes(): Promise<MutationResult<StoreResourceItem[]>> {
    const mergedList = buildAutoSortedSubscriptions(allSubscriptions.value || [], manualNodes.value);
    const orderedIds = mergedList.filter((item) => isManualNodeEntry(item)).map((item) => item.id);
    const res = await dataStore.reorderNodesRecord(orderedIds, mergedList);
    if (res.ok) {
      if (serverPagination) {
        serverPage.invalidateAndReload({ resetToFirstPage: true });
      } else {
        manualNodesCurrentPage.value = 1;
      }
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
      if (serverPagination) {
        serverPage.invalidateAndReload({ resetToFirstPage: true });
      } else {
        manualNodesCurrentPage.value = 1;
      }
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
    const res = await dataStore.reorderNodesRecord(
      orderedManualNodes.map((n) => n.id),
      mergedList,
    );
    if (res.ok) serverPage.invalidateAndReload();
    return res;
  }

  return {
    manualNodes,
    manualNodeTags,
    effectiveManualNodeTags,
    manualNodesCurrentPage,
    manualNodesTotalPages,
    paginatedManualNodes,
    manualNodesTotalCount,
    filteredManualNodesCount,
    serverAttributeOptions,
    isInitialLoading,
    isPageFetching,
    refreshNodesPage: serverPage.loadPage,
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

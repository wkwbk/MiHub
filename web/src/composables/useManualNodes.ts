import { computed, getCurrentInstance, onUnmounted, ref } from 'vue';
import { storeToRefs } from 'pinia';
import {
  type MutationResult,
  type NodeRenameUpdate,
  type RecordPatchOptions,
  useDataStore,
} from '@/stores/useDataStore.js';
import { useAgentStore } from '@/stores/useAgentStore.js';
import { useSettingsStore } from '@/stores/useSettingsStore.js';
import { useToastStore } from '@/stores/useToastStore.js';
import type { StoreResourceItem } from '@/queries/useAppDataQueries.js';
import { isAgentManagedNode, type NodeNetworkRuntime, type NodeProbeRuntime } from '@/core/types.js';
import { cleanNodeUrl, extractHostAndPort, extractNodeName } from '@/lib/utils.js';
import { isRemoteSubscriptionItem } from '@/core/utils/url-validators.js';
import { isUdpOnlyProtocol, type TcpingEntry, tcpingNodes } from '@/utils/ping.js';
import { api, request } from '@/lib/http.js';
import { API_ENDPOINTS } from '@/constants/api-endpoints.js';
import { extractErrorMessage } from '@/utils/error-handler.js';
import {
  readPreference,
  readRawPreference,
  removePreference,
  writePreference,
  writeRawPreference,
} from '@/utils/local-preference.js';
import {
  filterManualNodes,
  isManualNodeEntry,
  type NodeAttributeFilters,
  type NodeInspectInfo,
  type NodeInspectMap,
} from '@/composables/manual-nodes/filters.js';
import { useListPagination } from '@/composables/useListPagination.js';
import { buildDedupPlan as buildDedupPlanCore, type DedupPlan } from '@/composables/manual-nodes/dedup.js';
import { buildAutoSortedSubscriptions } from '@/composables/manual-nodes/sorting.js';
import {
  applyItemTags,
  collectTags,
  computeBatchUpdatedTags,
  getItemTags,
  normalizeActiveTagFilters,
  normalizeTagList,
  normalizeTagName,
  removeTagFromList,
  renameTagInList,
  toggleTagFilterValue,
} from '@/utils/tags.js';
import { confirmAction } from '@/composables/useConfirm.js';
import { DEFAULT_PROBE_URL } from '@/core/domain/default-settings.js';
import { t } from '@/i18n/index.js';

export type PingMode = 'tcping' | 'agent';
export type AgentProbeMode = 'latency' | 'geo' | 'speed';

export interface AgentProbeSettings {
  testUrl: string;
  downloadUrl: string;
  speedConcurrency: number;
  speedTimeoutSec: number;
}

export const DEFAULT_AGENT_PROBE_SETTINGS: AgentProbeSettings = {
  testUrl: DEFAULT_PROBE_URL,
  downloadUrl: 'https://speed.cloudflare.com/__down?bytes=25000000',
  speedConcurrency: 2,
  speedTimeoutSec: 10,
};

export function normalizeAgentProbeSettings(raw?: Partial<AgentProbeSettings> | null): AgentProbeSettings {
  const testUrl =
    typeof raw?.testUrl === 'string' && raw.testUrl.trim() ? raw.testUrl.trim() : DEFAULT_AGENT_PROBE_SETTINGS.testUrl;
  const downloadUrl =
    typeof raw?.downloadUrl === 'string' && raw.downloadUrl.trim()
      ? raw.downloadUrl.trim()
      : DEFAULT_AGENT_PROBE_SETTINGS.downloadUrl;
  const conc = Number(raw?.speedConcurrency);
  const speedConcurrency = Number.isFinite(conc)
    ? Math.min(10, Math.max(1, Math.round(conc)))
    : DEFAULT_AGENT_PROBE_SETTINGS.speedConcurrency;
  const timeout = Number(raw?.speedTimeoutSec);
  const speedTimeoutSec = Number.isFinite(timeout)
    ? Math.min(30, Math.max(3, Math.round(timeout)))
    : DEFAULT_AGENT_PROBE_SETTINGS.speedTimeoutSec;
  return { testUrl, downloadUrl, speedConcurrency, speedTimeoutSec };
}

export interface PingResult {
  status: 'ok' | 'timeout' | 'error' | 'unsupported' | 'loading';
  latency: number;
  mode: PingMode;
  message?: string;
  country?: string;
  exitIp?: string;
  asn?: string;
  org?: string;
  speedMbps?: number;
  coreEngine?: string;
  probeMode?: 'core' | 'tcp-fallback' | 'unsupported';
  testedAt?: string;
}

export type TagBatchMode = 'append' | 'add' | 'replace' | 'remove' | 'clear';

export type TagBatchUpdatePayload =
  | string
  | string[]
  | {
      mode?: TagBatchMode;
      tags?: string | string[];
    };

function normalizeTcpingToRuntime(entry: TcpingEntry | undefined, fallbackTestedAt?: string): NodeProbeRuntime {
  if (!entry) {
    return { status: 'error', latency: -1, mode: 'tcping' };
  }
  const status: NodeProbeRuntime['status'] =
    entry.status === 'ok' || entry.status === 'timeout' || entry.status === 'error' || entry.status === 'unsupported'
      ? entry.status
      : 'error';
  const testedAt = typeof entry.testedAt === 'string' && entry.testedAt ? entry.testedAt : fallbackTestedAt;
  return {
    status,
    latency: typeof entry.latency === 'number' ? entry.latency : -1,
    mode: 'tcping',
    ...(typeof entry.message === 'string' && entry.message ? { message: entry.message } : {}),
    ...(testedAt ? { testedAt } : {}),
  };
}

function isAbortError(error: unknown): boolean {
  return (error instanceof Error && error.name === 'AbortError') || (typeof error === 'object' && error !== null && (error as { name?: unknown }).name === 'AbortError');
}

export function useManualNodes() {
  const { showToast } = useToastStore();
  const dataStore = useDataStore();
  const agentStore = useAgentStore();
  const settingsStore = useSettingsStore();
  const { subscriptions: allSubscriptions } = storeToRefs(dataStore);
  const { availableProbeCores, isLoadingProbeCores } = storeToRefs(agentStore);

  const manualNodes = computed<StoreResourceItem[]>(() => {
    return (allSubscriptions.value || []).filter(isManualNodeEntry);
  });

  const searchTerm = ref('');
  const activeTagFilters = ref<string[]>([]);
  const attrFilters = ref<Required<NodeAttributeFilters>>({ protocol: '', country: '', network: '' });

  // --- 节点网络与测速状态（由 SQLite 持久化字段 node.network / node.probe 直接派生） ---
  const PING_MODE_PREF_KEY = 'mihub_manual_nodes_ping_mode';
  const AGENT_PROBE_MODE_PREF_KEY = 'mihub_manual_nodes_agent_probe_mode';
  const AGENT_PROBE_SETTINGS_PREF_KEY = 'mihub_manual_nodes_agent_probe_settings';

  if (readRawPreference('mihub_node_inspect_cache_v1') !== null) {
    removePreference('mihub_node_inspect_cache_v1');
  }
  if (readRawPreference('mihub_node_inspect_cache_v2') !== null) {
    removePreference('mihub_node_inspect_cache_v2');
  }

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
  let inspectController: AbortController | null = null;
  let pingAllController: AbortController | null = null;
  if (getCurrentInstance()) {
    onUnmounted(() => {
      inspectController?.abort();
      pingAllController?.abort();
    });
  }
  const rawPingPref = readRawPreference(PING_MODE_PREF_KEY);
  const pingMode = ref<PingMode>(rawPingPref === 'agent' ? 'agent' : 'tcping');
  const rawAgentPref = readRawPreference(AGENT_PROBE_MODE_PREF_KEY);
  const agentProbeMode = ref<AgentProbeMode>(
    rawAgentPref === 'latency' || rawAgentPref === 'speed' ? rawAgentPref : 'geo',
  );
  const agentProbeSettings = ref<AgentProbeSettings>(
    readPreference<AgentProbeSettings>(
      AGENT_PROBE_SETTINGS_PREF_KEY,
      (val) =>
        val && typeof val === 'object' && !Array.isArray(val)
          ? normalizeAgentProbeSettings(val as Partial<AgentProbeSettings>)
          : undefined,
      { ...DEFAULT_AGENT_PROBE_SETTINGS },
    ),
  );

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

  function setTagFilters(filters: unknown): void {
    activeTagFilters.value = normalizeActiveTagFilters(filters);
  }

  function toggleTagFilter(tag: string | null | undefined): void {
    activeTagFilters.value = toggleTagFilterValue(activeTagFilters.value, tag);
  }

  async function batchUpdateTags(
    nodeIds: string[],
    payload: TagBatchUpdatePayload,
  ): Promise<MutationResult<StoreResourceItem[]>> {
    if (!nodeIds || nodeIds.length === 0) {
      return { ok: true, data: [] };
    }

    let mode: TagBatchMode = 'replace';
    let inputTags: unknown = payload;
    if (payload && typeof payload === 'object' && !Array.isArray(payload)) {
      mode = payload.mode || 'append';
      inputTags = payload.tags;
    }

    const idsSet = new Set(nodeIds);
    const matchedNodes = manualNodes.value.filter((n) => idsSet.has(n.id));
    const managedSkipped = matchedNodes.filter((n) => isAgentManagedNode(n)).length;
    const updates = matchedNodes
      .filter((n) => !isAgentManagedNode(n))
      .map((n) => {
        const { nextTags, changed } = computeBatchUpdatedTags(getItemTags(n), inputTags, mode);
        if (!changed) return null;
        return { id: n.id, tags: nextTags };
      })
      .filter((item): item is { id: string; tags: string[] } => item !== null);

    if (updates.length === 0) {
      if (managedSkipped > 0) {
        showToast(t('manualNodes.agentManagedSkipToast', { count: managedSkipped }), 'warning');
      }
      return { ok: true, data: [] };
    }

    const res = await dataStore.batchUpdateNodeTagsRecord(updates);
    if (res.ok) {
      showToast(t('manualNodes.batchTagsUpdated', { count: updates.length }), 'success');
      if (managedSkipped > 0) {
        showToast(t('manualNodes.agentManagedSkipToast', { count: managedSkipped }), 'info');
      }
    }
    return res;
  }

  async function batchDeleteNodes(nodeIds: string[]) {
    if (!nodeIds || nodeIds.length === 0) {
      return { ok: true, data: { deletedIds: [], updatedProfiles: [] } };
    }

    const nodeById = new Map(manualNodes.value.map((n) => [n.id, n]));
    const deletableIds = nodeIds.filter((id) => !isAgentManagedNode(nodeById.get(id) ?? { id }));
    const managedSkipped = nodeIds.length - deletableIds.length;
    if (deletableIds.length === 0) {
      if (managedSkipped > 0) {
        showToast(t('manualNodes.agentManagedSkipToast', { count: managedSkipped }), 'warning');
      }
      return { ok: true, data: { deletedIds: [], updatedProfiles: [] } };
    }

    const res = await dataStore.batchDeleteNodesRecord({ ids: deletableIds });
    if (res.ok) {
      showToast(t('manualNodes.deletedCount', { count: deletableIds.length }), 'success');
      if (managedSkipped > 0) {
        showToast(t('manualNodes.agentManagedSkipToast', { count: managedSkipped }), 'info');
      }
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

    const nodeById = new Map(manualNodes.value.map((n) => [n.id, n]));
    const allowedUpdates = updates.filter((u) => !isAgentManagedNode(nodeById.get(u.id) ?? { id: u.id }));
    const managedSkipped = updates.length - allowedUpdates.length;
    if (allowedUpdates.length === 0) {
      if (!options.silent && managedSkipped > 0) {
        showToast(t('manualNodes.agentManagedSkipToast', { count: managedSkipped }), 'warning');
      }
      return { ok: true, data: [] };
    }

    const res = await dataStore.batchRenameNodesRecord(allowedUpdates, options);
    if (!options.silent && res.ok) {
      showToast(t('manualNodes.batchRenamed', { count: allowedUpdates.length }), 'success');
      if (managedSkipped > 0) {
        showToast(t('manualNodes.agentManagedSkipToast', { count: managedSkipped }), 'info');
      }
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
    if (isAgentManagedNode(updatedNode)) {
      const msg = t('manualNodes.agentManagedReadonlyNotice');
      showToast(msg, 'warning');
      return { ok: false, error: msg };
    }
    const cleanedUrl = cleanNodeUrl(updatedNode.url);
    const normalizedNode = applyItemTags(
      {
        ...updatedNode,
        url: cleanedUrl,
        ...(/^https?:\/\//i.test(cleanedUrl) ? { isManualNode: true } : {}),
      },
      updatedNode.tags,
    );
    const {
      id: _id,
      sortIndex: _sortIndex,
      configVersion: _configVersion,
      version: _version,
      createdAt: _createdAt,
      updatedAt: _updatedAt,
      probe: _probe,
      network: _network,
      ...patchFields
    } = normalizedNode as StoreResourceItem;
    return await dataStore.updateNodeRecord(normalizedNode.id, patchFields, options);
  }

  async function deleteNode(nodeId: string) {
    const target = manualNodes.value.find((n) => n.id === nodeId);
    if (isAgentManagedNode(target ?? { id: nodeId })) {
      showToast(t('manualNodes.agentManagedReadonlyNotice'), 'warning');
      return null;
    }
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
    const deletableNodes = manualNodes.value.filter((n) => !isAgentManagedNode(n));
    const managedSkipped = manualNodes.value.length - deletableNodes.length;

    if (deletableNodes.length === 0) {
      showToast(
        managedSkipped > 0
          ? t('manualNodes.agentManagedSkipToast', { count: managedSkipped })
          : t('manualNodes.noNodesToDelete'),
        managedSkipped > 0 ? 'warning' : 'info',
      );
      return { ok: true, data: { deletedIds: [], updatedProfiles: [] } };
    }

    const res = await dataStore.batchDeleteNodesRecord({ all: true });
    if (res.ok) {
      manualNodesCurrentPage.value = 1;
      showToast(t('manualNodes.clearedCount', { count: deletableNodes.length }), 'success');
      if (managedSkipped > 0) {
        showToast(t('manualNodes.agentManagedSkipToast', { count: managedSkipped }), 'info');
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
    return await dataStore.createNodesBatch(prepared);
  }

  const buildDedupPlan = (): DedupPlan => buildDedupPlanCore(manualNodes.value);

  async function applyDedupPlan(plan: DedupPlan | null | undefined) {
    if (!plan || !plan.removeNodes || plan.removeNodes.length === 0) {
      showToast(t('manualNodes.noDuplicates'), 'info');
      return { ok: true, data: { deletedIds: [], updatedProfiles: [] } };
    }

    const idsToRemove = plan.removeNodes.filter((n) => !isAgentManagedNode(n)).map((node) => node.id);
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

    const nodes = [...manualNodes.value];
    const latencyOf = (node: StoreResourceItem): number => {
      const r = results[node.id];
      return r && r.status === 'ok' && Number.isFinite(r.latency) ? r.latency : Infinity;
    };

    nodes.sort((a, b) => {
      const la = latencyOf(a);
      const lb = latencyOf(b);
      if (la !== lb) return la - lb;
      return (a.name || '').localeCompare(b.name || '', 'zh-CN');
    });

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

  const getStoredTagOrder = (): string[] => {
    const tagOrder = settingsStore.config.manualNodeTagOrder;
    return Array.isArray(tagOrder) ? tagOrder : [];
  };

  const manualNodeTags = computed<string[]>(() => {
    return collectTags(manualNodes.value, getStoredTagOrder());
  });

  async function renameTag(oldName: string, newName: string): Promise<boolean> {
    const normalizedOldName = normalizeTagName(oldName);
    const normalizedNewName = normalizeTagName(newName);
    if (!normalizedOldName || !normalizedNewName || normalizedOldName === normalizedNewName) {
      return false;
    }

    const updates: Array<{ id: string; tags: string[] }> = [];
    manualNodes.value.forEach((node) => {
      const { nextTags, changed: itemChanged } = renameTagInList(
        getItemTags(node),
        normalizedOldName,
        normalizedNewName,
      );
      if (itemChanged) {
        updates.push({ id: node.id, tags: nextTags });
      }
    });

    if (updates.length > 0) {
      const res = await dataStore.batchUpdateNodeTagsRecord(updates);
      if (!res.ok) return false;
    }

    const customOrder = getStoredTagOrder();
    if (customOrder.includes(normalizedOldName)) {
      const nextOrder = normalizeTagList(
        customOrder.map((tag) => (tag === normalizedOldName ? normalizedNewName : tag)),
      );
      settingsStore.updateConfig({
        manualNodeTagOrder: nextOrder,
      });
      if (typeof dataStore.saveSettings === 'function') {
        dataStore
          .saveSettings({ manualNodeTagOrder: nextOrder }, { silent: true, preferencesOnly: true })
          .catch(() => {});
      }
    }

    if (activeTagFilters.value.includes(normalizedOldName)) {
      activeTagFilters.value = normalizeTagList(
        activeTagFilters.value.map((tag) => (tag === normalizedOldName ? normalizedNewName : tag)),
      );
    }
    return true;
  }

  async function deleteTag(tagName: string): Promise<boolean> {
    const normalizedTagName = normalizeTagName(tagName);
    if (!normalizedTagName) return false;

    const updates: Array<{ id: string; tags: string[] }> = [];
    manualNodes.value.forEach((node) => {
      const { nextTags, changed: itemChanged } = removeTagFromList(getItemTags(node), normalizedTagName);
      if (itemChanged) {
        updates.push({ id: node.id, tags: nextTags });
      }
    });

    if (updates.length > 0) {
      const res = await dataStore.batchUpdateNodeTagsRecord(updates);
      if (!res.ok) return false;
    }

    const customOrder = getStoredTagOrder();
    const nextOrder = customOrder.filter((tag) => tag !== normalizedTagName);
    if (nextOrder.length !== customOrder.length) {
      settingsStore.updateConfig({
        manualNodeTagOrder: nextOrder,
      });
      if (typeof dataStore.saveSettings === 'function') {
        dataStore
          .saveSettings({ manualNodeTagOrder: nextOrder }, { silent: true, preferencesOnly: true })
          .catch(() => {});
      }
    }

    if (activeTagFilters.value.includes(normalizedTagName)) {
      activeTagFilters.value = activeTagFilters.value.filter((tag) => tag !== normalizedTagName);
    }
    return true;
  }

  function reorderTags(newOrder: string[]): void {
    const normalizedOrder = normalizeTagList(newOrder);
    settingsStore.updateConfig({
      manualNodeTagOrder: normalizedOrder,
    });
    if (typeof dataStore.saveSettings === 'function') {
      dataStore
        .saveSettings({ manualNodeTagOrder: normalizedOrder }, { silent: true, preferencesOnly: true })
        .catch(() => {});
    }
  }

  function setPingMode(mode: string): void {
    const next: PingMode = mode === 'agent' ? 'agent' : 'tcping';
    if (next === 'agent' && availableProbeCores.value !== null && availableProbeCores.value.length === 0) {
      showToast(t('manualNodes.pingAgentCoreMissing'), 'warning');
      return;
    }
    pingMode.value = next;
    writeRawPreference(PING_MODE_PREF_KEY, next);
  }

  async function refreshProbeCores(force = true): Promise<string[] | null> {
    const detected = await agentStore.refreshProbeCores(force);
    if (Array.isArray(detected) && detected.length === 0 && pingMode.value === 'agent') {
      setPingMode('tcping');
    }
    return detected;
  }

  function ensureProbeCoresLoaded(): Promise<string[] | null> {
    return refreshProbeCores(false);
  }

  function setAgentProbeMode(mode: string): void {
    const next: AgentProbeMode = mode === 'latency' ? 'latency' : mode === 'speed' ? 'speed' : 'geo';
    agentProbeMode.value = next;
    writeRawPreference(AGENT_PROBE_MODE_PREF_KEY, next);
  }

  function updateAgentProbeSettings(patch: Partial<AgentProbeSettings>): void {
    const next = normalizeAgentProbeSettings({ ...agentProbeSettings.value, ...patch });
    agentProbeSettings.value = next;
    writePreference(AGENT_PROBE_SETTINGS_PREF_KEY, next);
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

    try {
      const CHUNK_SIZE = 100;
      const runtimePatches: Record<string, { network: NodeNetworkRuntime }> = {};

      for (let i = 0; i < toQuery.length; i += CHUNK_SIZE) {
        if (controller.signal.aborted) break;
        const chunk = toQuery.slice(i, i + CHUNK_SIZE);
        const resp = (await api.post(
          API_ENDPOINTS.NODES_INSPECT,
          {
            nodes: chunk,
            forceRefresh: force,
            persist: true,
          },
          { signal: controller.signal },
        )) as { results?: Record<string, NodeInspectInfo> } | null;
        if (controller.signal.aborted) break;
        const chunkResults = resp?.results || {};
        for (const item of chunk) {
          const info = chunkResults[item.id];
          if (info) {
            const { id: _id, __url: _url, ...cleanInfo } = info;
            runtimePatches[item.id] = { network: cleanInfo as NodeNetworkRuntime };
          }
        }
      }

      if (controller.signal.aborted) return;
      dataStore.patchNodesRuntime(runtimePatches);

      if (!silent) {
        showToast(t('manualNodes.inspectCompleted', { count: toQuery.length }), 'success');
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
      isInspectingNodes.value = false;
    }
  }

  // --- 连通性测试 (服务端 TCPing / Master 真连接) ---
  interface AgentProbeApiItem {
    id?: string;
    name?: string;
    url: string;
    ok: boolean;
    latencyMs: number;
    probeMode?: 'core' | 'tcp-fallback' | 'unsupported';
    coreEngine?: string;
    exitIp?: string;
    country?: string;
    asn?: string;
    org?: string;
    speedMbps?: number;
    error?: string;
  }

  function normalizeAgentProbeToRuntime(
    item: AgentProbeApiItem | undefined,
    fallbackCore?: string,
    testedAt?: string,
  ): NodeProbeRuntime {
    if (!item) {
      return {
        status: 'error',
        latency: -1,
        mode: 'agent',
        ...(fallbackCore ? { coreEngine: fallbackCore } : {}),
        ...(testedAt ? { testedAt } : {}),
      };
    }
    return {
      status: item.ok ? 'ok' : item.probeMode === 'unsupported' ? 'unsupported' : 'error',
      latency: item.ok ? Math.max(1, Math.round(item.latencyMs || 0)) : -1,
      mode: 'agent',
      ...(item.ok ? {} : { message: item.error || t('manualNodes.connectivityFailed') }),
      ...(typeof item.speedMbps === 'number' && item.speedMbps > 0 ? { speedMbps: item.speedMbps } : {}),
      ...(item.coreEngine || fallbackCore ? { coreEngine: item.coreEngine || fallbackCore } : {}),
      ...(item.probeMode ? { probeMode: item.probeMode } : {}),
      ...(testedAt ? { testedAt } : {}),
    };
  }

  async function probeNodesViaAgent(
    targets: Array<{ id: string; name: string; url: string }>,
    mode: AgentProbeMode,
    signal?: AbortSignal,
  ): Promise<Record<string, NodeProbeRuntime>> {
    const res = await request<{
      success: boolean;
      probeCore?: string;
      results?: AgentProbeApiItem[];
      probes?: Record<string, NodeProbeRuntime>;
      networks?: Record<string, NodeNetworkRuntime>;
      testedAt?: string;
      error?: string;
    }>(API_ENDPOINTS.AGENT_PROBE, {
      method: 'POST',
      ...(signal ? { signal } : {}),
      body: JSON.stringify({
        targets,
        mode,
        testUrl: agentProbeSettings.value.testUrl,
        ...(mode === 'speed'
          ? {
              downloadUrl: agentProbeSettings.value.downloadUrl,
              concurrency: agentProbeSettings.value.speedConcurrency,
              speedTimeoutMs: agentProbeSettings.value.speedTimeoutSec * 1000,
              timeoutMs: 8000,
            }
          : { timeoutMs: 5000 }),
      }),
    });
    if (!res.success || !Array.isArray(res.results)) {
      throw new Error(res.error || t('manualNodes.pingAgentFailed'));
    }

    const testedAt = res.testedAt || new Date().toISOString();
    const runtimePatches: Record<string, { probe?: NodeProbeRuntime; network?: NodeNetworkRuntime }> = {};
    const probeMap: Record<string, NodeProbeRuntime> = {};

    for (let i = 0; i < targets.length; i++) {
      const target = targets[i];
      const matched = res.results.find((r) => r.id && r.id === target.id) || res.results[i];
      const probe = res.probes?.[target.id] || normalizeAgentProbeToRuntime(matched, res.probeCore, testedAt);
      const network = res.networks?.[target.id];

      probeMap[target.id] = probe;
      runtimePatches[target.id] = {
        probe,
        ...(network ? { network } : {}),
      };
    }

    dataStore.patchNodesRuntime(runtimePatches);
    return probeMap;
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

  async function pingNodeId(nodeId: string): Promise<void> {
    if (pingingNodes.value.has(nodeId)) return;
    const node = manualNodes.value.find((n) => n.id === nodeId);
    if (!node) return;

    const { host, port } = extractHostAndPort(node.url);
    if (!host || !port) {
      setTransientPings({
        [nodeId]: {
          status: 'error',
          latency: -1,
          mode: pingMode.value,
          message: t('manualNodes.parseAddressFailed'),
        },
      });
      return;
    }

    if (pingMode.value !== 'agent' && typeof isUdpOnlyProtocol === 'function' && isUdpOnlyProtocol(node.url)) {
      setTransientPings({
        [nodeId]: {
          status: 'unsupported',
          latency: -1,
          mode: pingMode.value,
          message: t('manualNodes.udpPingUnsupported'),
        },
      });
      return;
    }

    if (pingMode.value === 'agent' && availableProbeCores.value !== null && availableProbeCores.value.length === 0) {
      showToast(t('manualNodes.pingAgentCoreMissing'), 'warning');
      return;
    }

    pingingNodes.value.add(nodeId);
    setTransientPings({ [nodeId]: { status: 'loading', latency: 0, mode: pingMode.value } });

    try {
      if (pingMode.value === 'agent') {
        await probeNodesViaAgent([{ id: node.id, name: node.name || '', url: node.url }], agentProbeMode.value);
        clearTransientPings([nodeId]);
      } else {
        const inspectHost = nodeInspectMap.value[nodeId]?.ip || host;
        const { results, testedAt } = await tcpingNodes([{ id: nodeId, host: inspectHost, port }], 3000, true);
        clearTransientPings([nodeId]);
        dataStore.patchNodesRuntime({
          [nodeId]: { probe: normalizeTcpingToRuntime(results[nodeId], testedAt) },
        });
      }
    } catch (err: unknown) {
      const errMsg = err instanceof Error ? err.message : undefined;
      if (pingMode.value === 'agent' && errMsg) {
        showToast(errMsg, 'warning');
      }
      setTransientPings({
        [nodeId]: { status: 'error', latency: -1, mode: pingMode.value, ...(errMsg ? { message: errMsg } : {}) },
      });
    } finally {
      pingingNodes.value.delete(nodeId);
    }
  }

  async function pingAllNodes(targetIds: string[] | null = null): Promise<void> {
    if (isPingingAll.value) return;
    if (pingMode.value === 'agent' && availableProbeCores.value !== null && availableProbeCores.value.length === 0) {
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
      if (pingMode.value === 'agent') {
        const agentTargets: Array<{ id: string; name: string; url: string }> = [];
        const initialUpdates: Record<string, PingResult> = {};
        for (const nodeId of nodesToTest) {
          const node = manualNodes.value.find((n) => n.id === nodeId);
          if (!node?.url) continue;
          pingingNodes.value.add(nodeId);
          initialUpdates[nodeId] = { status: 'loading', latency: 0, mode: 'agent' };
          agentTargets.push({ id: node.id, name: node.name || '', url: node.url });
        }
        setTransientPings(initialUpdates);

        const chunkSize =
          agentProbeMode.value === 'speed'
            ? Math.min(10, Math.max(agentProbeSettings.value.speedConcurrency * 2, 2))
            : 20;
        let okCount = 0;
        let testedCount = 0;

        for (let i = 0; i < agentTargets.length; i += chunkSize) {
          if (controller.signal.aborted) return;
          const chunk = agentTargets.slice(i, i + chunkSize);
          try {
            const chunkMap = await probeNodesViaAgent(chunk, agentProbeMode.value, controller.signal);
            if (controller.signal.aborted) return;
            clearTransientPings(chunk.map((item) => item.id));
            for (const item of chunk) {
              if (chunkMap[item.id]?.status === 'ok') okCount++;
              testedCount++;
              pingingNodes.value.delete(item.id);
            }
          } catch (err: unknown) {
            if (controller.signal.aborted || isAbortError(err)) {
              clearTransientPings(agentTargets.slice(i).map((item) => item.id));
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

      const CHUNK_SIZE = 20;
      for (let i = 0; i < batchTargets.length; i += CHUNK_SIZE) {
        if (controller.signal.aborted) return;
        const chunk = batchTargets.slice(i, i + CHUNK_SIZE);
        try {
          const { results, testedAt } = await tcpingNodes(chunk, 3000, true, { signal: controller.signal });
          if (controller.signal.aborted) return;
          clearTransientPings(chunk.map((item) => item.id));
          const runtimePatches: Record<string, { probe: NodeProbeRuntime }> = {};
          for (const item of chunk) {
            runtimePatches[item.id] = { probe: normalizeTcpingToRuntime(results[item.id], testedAt) };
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
      }
      if (!controller.signal.aborted) {
        showToast(t('manualNodes.pingCompleted', { count: nodesToTest.length }), 'success');
      }
    } finally {
      if (pingAllController === controller) {
        pingAllController = null;
      }
      nodesToTest.forEach((id) => pingingNodes.value.delete(id));
      isPingingAll.value = false;
    }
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
    pingResults,
    pingingNodes,
    isPingingAll,
    pingNodeId,
    pingAllNodes,
  };
}

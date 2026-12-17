import { reactive, type InjectionKey } from 'vue';
import { DEFAULT_LIST_PAGE_SIZE } from '@/constants/pagination.js';
import type { ManualNodeItem } from '@/core/types.js';
import type { NodeAttributeFilters, NodeAttributeOptions, NodeInspectMap } from '@/composables/manual-nodes/filters.js';
import type { AgentProbeMode, AgentProbeSettings, NodeProbePreset, PingResult } from '@/composables/useManualNodes.js';
import type { NodeRenameUpdate } from '@/stores/useDataStore.js';

export interface ManualNodePanelContext {
  manualNodes: ManualNodeItem[];
  manualNodesCount: number;
  paginatedNodes: ManualNodeItem[];
  filteredNodes: ManualNodeItem[];
  filteredNodesCount: number;
  draggableManualNodes: ManualNodeItem[];
  currentPage: number;
  totalPages: number;
  itemsPerPage: number;
  isSorting: boolean;
  isSelectionMode: boolean;
  selectedNodeIds: Set<string>;
  searchTerm: string;
  tags: string[];
  activeTagFilters: string[];
  attrFilters: NodeAttributeFilters;
  attributeOptions: NodeAttributeOptions;
  pingResults: Record<string, PingResult>;
  pingingNodes: Set<string>;
  isPingingAll: boolean;
  probeProgress: { done: number; total: number };
  nodeInspectMap: NodeInspectMap;
  isInspectingNodes: boolean;
  isRefreshingData: boolean;
  pingMode: string;
  probePreset: NodeProbePreset;
  refreshEntryDns: boolean;
  agentProbeMode: AgentProbeMode;
  agentProbeSettings: Partial<AgentProbeSettings> | undefined;
  availableProbeCores: string[] | null;

  add: () => void;
  deleteNode: (id: string) => void;
  editNode: (id: string) => void;
  detail: (node: ManualNodeItem) => void;
  changePage: (page: number) => void;
  updateSearchTerm: (value: string) => void;
  toggleSort: () => void;
  sortEnd: () => void;
  autoSort: () => void;
  deduplicate: () => void;
  importNodes: () => void;
  openExport: () => void;
  openBatchRename: () => void;
  openPing: () => void;
  deleteAll: () => void;
  reorder: (nodes: ManualNodeItem[]) => void;
  updateItemsPerPage: (itemsPerPage: number) => void;
  setTagFilters: (filters: string[]) => void;
  toggleTagFilter: (tag: string) => void;
  toggleProtocolFilter: (protocol: string) => void;
  toggleCountryFilter: (country: string) => void;
  toggleNetworkFilter: (network: string) => void;
  clearAttrFilters: () => void;
  toggleSelectionMode: () => void;
  toggleSelectNode: (id: string) => void;
  openBatchTagModal: (ids: string[]) => void;
  batchDeleteNodes: (ids: string[]) => void;
  batchRenameNodes: (updates: NodeRenameUpdate[]) => void;
  pingNode: (id: string) => void;
  inspectNode: (id: string) => void;
  speedTestNode: (id: string) => void;
  pingAll: (targetIds?: string[] | null, options?: { preset?: NodeProbePreset; refreshEntry?: boolean }) => void;
  stopProbing: () => void;
  inspectAll: () => void;
  updatePingMode: (mode: string) => void;
  updateProbePreset: (preset: NodeProbePreset) => void;
  updateRefreshEntryDns: (val: boolean) => void;
  updateAgentProbeMode: (mode: AgentProbeMode) => void;
  updateAgentProbeSettings: (patch: Partial<AgentProbeSettings>) => void;
  refreshProbeCores: () => void;
  sortByLatency: () => void;
  manageTags: () => void;
  refresh: () => void;
}

export const MANUAL_NODE_PANEL_CTX: InjectionKey<ManualNodePanelContext> = Symbol('MANUAL_NODE_PANEL_CTX');

const noop = () => {};

export function createManualNodePanelContext(overrides: Partial<ManualNodePanelContext> = {}): ManualNodePanelContext {
  const manualNodes = overrides.manualNodes ?? [];
  const filteredNodes = overrides.filteredNodes ?? manualNodes;
  const paginatedNodes = overrides.paginatedNodes ?? filteredNodes;

  return reactive({
    manualNodes,
    manualNodesCount: overrides.manualNodesCount ?? manualNodes.length,
    paginatedNodes,
    filteredNodes,
    filteredNodesCount: overrides.filteredNodesCount ?? filteredNodes.length,
    draggableManualNodes: overrides.draggableManualNodes ?? manualNodes,
    currentPage: 1,
    totalPages: 1,
    itemsPerPage: DEFAULT_LIST_PAGE_SIZE,
    isSorting: false,
    isSelectionMode: false,
    selectedNodeIds: new Set<string>(),
    searchTerm: '',
    tags: [],
    activeTagFilters: [],
    attrFilters: { protocol: '', country: '', network: '' },
    attributeOptions: { protocols: [], countries: [], networks: [] },
    pingResults: {},
    pingingNodes: new Set<string>(),
    isPingingAll: false,
    probeProgress: { done: 0, total: 0 },
    nodeInspectMap: {},
    isInspectingNodes: false,
    isRefreshingData: false,
    pingMode: 'local',
    probePreset: 'tcping' as NodeProbePreset,
    refreshEntryDns: false,
    agentProbeMode: 'geo' as AgentProbeMode,
    agentProbeSettings: undefined,
    availableProbeCores: null,

    add: noop,
    deleteNode: noop,
    editNode: noop,
    detail: noop,
    changePage: noop,
    updateSearchTerm: noop,
    toggleSort: noop,
    sortEnd: noop,
    autoSort: noop,
    deduplicate: noop,
    importNodes: noop,
    openExport: noop,
    openBatchRename: noop,
    openPing: noop,
    deleteAll: noop,
    reorder: noop,
    updateItemsPerPage: noop,
    setTagFilters: noop,
    toggleTagFilter: noop,
    toggleProtocolFilter: noop,
    toggleCountryFilter: noop,
    toggleNetworkFilter: noop,
    clearAttrFilters: noop,
    toggleSelectionMode: noop,
    toggleSelectNode: noop,
    openBatchTagModal: noop,
    batchDeleteNodes: noop,
    batchRenameNodes: noop,
    pingNode: noop,
    inspectNode: noop,
    speedTestNode: noop,
    pingAll: noop,
    stopProbing: noop,
    inspectAll: noop,
    updatePingMode: noop,
    updateProbePreset: noop,
    updateRefreshEntryDns: noop,
    updateAgentProbeMode: noop,
    updateAgentProbeSettings: noop,
    refreshProbeCores: noop,
    sortByLatency: noop,
    manageTags: noop,
    refresh: noop,
    ...overrides,
  }) as ManualNodePanelContext;
}

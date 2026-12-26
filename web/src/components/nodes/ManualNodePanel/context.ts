import { computed, reactive, type InjectionKey } from 'vue';
import { DEFAULT_LIST_PAGE_SIZE } from '@/constants/pagination.js';
import type { ManualNodeItem } from '@/core/types.js';
import {
  collectNodeAttributeOptions,
  filterManualNodes,
  type NodeAttributeFilters,
  type NodeAttributeOptions,
  type NodeInspectMap,
} from '@/composables/manual-nodes/filters.js';
import type { NodeProbePreset, PingResult } from '@/composables/useManualNodes.js';
import type { NodeRenameUpdate } from '@/stores/data-store/types.js';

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
  isInitialLoading: boolean;
  isPageFetching: boolean;
  probePreset: NodeProbePreset;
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
  runProbe: () => void;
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
  updateProbePreset: (preset: NodeProbePreset) => void;
  openCoreManager: () => void;
  sortByLatency: () => void;
  manageTags: () => void;
  refresh: () => void;
}

export const MANUAL_NODE_PANEL_CTX: InjectionKey<ManualNodePanelContext> = Symbol('MANUAL_NODE_PANEL_CTX');

const noop = () => {};

export function createManualNodePanelContext(overrides: Partial<ManualNodePanelContext> = {}): ManualNodePanelContext {
  const manualNodes = overrides.manualNodes ?? [];

  const state = reactive({
    manualNodes,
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
    pingResults: {},
    pingingNodes: new Set<string>(),
    isPingingAll: false,
    probeProgress: { done: 0, total: 0 },
    nodeInspectMap: {},
    isInspectingNodes: false,
    isRefreshingData: false,
    isInitialLoading: false,
    isPageFetching: false,
    probePreset: 'tcping' as NodeProbePreset,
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
    runProbe: noop,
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
    updateProbePreset: noop,
    openCoreManager: noop,
    sortByLatency: noop,
    manageTags: noop,
    refresh: noop,
    ...overrides,
  }) as ManualNodePanelContext;

  if (overrides.attributeOptions === undefined) {
    Object.assign(state, {
      attributeOptions: computed(() => collectNodeAttributeOptions(state.manualNodes, state.nodeInspectMap)),
    });
  }
  if (overrides.filteredNodes === undefined) {
    Object.assign(state, {
      filteredNodes: computed(() =>
        filterManualNodes(
          state.manualNodes,
          state.searchTerm,
          state.activeTagFilters,
          state.attrFilters,
          state.nodeInspectMap,
        ),
      ),
    });
  }
  if (overrides.paginatedNodes === undefined) {
    Object.assign(state, {
      paginatedNodes: computed(() => state.filteredNodes),
    });
  }
  if (overrides.manualNodesCount === undefined) {
    Object.assign(state, {
      manualNodesCount: computed(() => state.manualNodes.length),
    });
  }
  if (overrides.filteredNodesCount === undefined) {
    Object.assign(state, {
      filteredNodesCount: computed(() => state.filteredNodes.length),
    });
  }
  if (overrides.draggableManualNodes === undefined) {
    Object.assign(state, {
      draggableManualNodes: computed(() => state.manualNodes),
    });
  }

  return state;
}

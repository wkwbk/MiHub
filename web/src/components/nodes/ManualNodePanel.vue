<script lang="ts" setup>
import { computed, defineAsyncComponent, nextTick, onMounted, onUnmounted, ref } from 'vue';
import type { ManualNodeItem } from '@/core/types.js';
import { useToastStore } from '@/stores/useToastStore.js';
import BulkOperations from '@/components/nodes/ManualNodePanel/BulkOperations.vue';
import NodeActions from '@/components/nodes/ManualNodePanel/NodeActions.vue';
import NodeTable from '@/components/nodes/ManualNodePanel/NodeTable.vue';
import { useLazyModals } from '@/composables/useLazyModal.js';
import { scheduleIdlePrefetch } from '@/utils/prefetch.js';
import { DEFAULT_LIST_PAGE_SIZE } from '@/constants/pagination.js';
import { useManualNodeSearchPagination } from '@/composables/manual-nodes/useManualNodeSearchPagination.js';
import { collectNodeAttributeOptions, type NodeInspectMap } from '@/composables/manual-nodes/filters.js';
import type { NodeExportScope } from '@/composables/manual-nodes/export.js';
import type { AgentProbeMode, AgentProbeSettings, PingResult } from '@/composables/useManualNodes.js';
import type { NodeRenameUpdate } from '@/stores/useDataStore.js';

const loadNodeDetailModal = () => import('@/components/modals/NodeDetailModal.vue');
const loadManualNodeExportModal = () => import('@/components/modals/ManualNodeExportModal.vue');
const loadManualNodeBatchRenameModal = () => import('@/components/modals/ManualNodeBatchRenameModal.vue');
const loadManualNodePingModal = () => import('@/components/modals/ManualNodePingModal.vue');
const loadCoreManagerModal = () => import('@/components/agents/modals/CoreManagerModal.vue');

const NodeDetailModal = defineAsyncComponent(loadNodeDetailModal);
const ManualNodeExportModal = defineAsyncComponent(loadManualNodeExportModal);
const ManualNodeBatchRenameModal = defineAsyncComponent(loadManualNodeBatchRenameModal);
const ManualNodePingModal = defineAsyncComponent(loadManualNodePingModal);
const CoreManagerModal = defineAsyncComponent(loadCoreManagerModal);

interface NodeAttrFilters {
  protocol: string;
  country: string;
  network: string;
}

const props = withDefaults(
  defineProps<{
    manualNodes?: ManualNodeItem[];
    paginatedManualNodes?: ManualNodeItem[];
    currentPage?: number;
    totalPages?: number;
    isSorting?: boolean;
    searchTerm?: string;
    tags?: string[];
    activeTagFilters?: string[];
    itemsPerPage?: number;
    pingResults?: Record<string, PingResult>;
    pingingNodes?: Set<string>;
    isPingingAll?: boolean;
    nodeInspectMap?: NodeInspectMap;
    isInspectingNodes?: boolean;
    isRefreshingData?: boolean;
    pingMode?: string;
    agentProbeMode?: AgentProbeMode;
    agentProbeSettings?: Partial<AgentProbeSettings>;
    availableProbeCores?: string[] | null;
    isLoadingProbeCores?: boolean;
    attrFilters?: NodeAttrFilters;
    compactGrid?: boolean;
  }>(),
  {
    manualNodes: () => [],
    paginatedManualNodes: undefined,
    currentPage: undefined,
    totalPages: undefined,
    isSorting: false,
    searchTerm: '',
    tags: () => [],
    activeTagFilters: () => [],
    itemsPerPage: DEFAULT_LIST_PAGE_SIZE,
    pingResults: () => ({}),
    pingingNodes: () => new Set<string>(),
    isPingingAll: false,
    nodeInspectMap: () => ({}),
    isInspectingNodes: false,
    isRefreshingData: false,
    pingMode: 'local',
    agentProbeMode: 'geo',
    agentProbeSettings: undefined,
    availableProbeCores: null,
    isLoadingProbeCores: false,
    attrFilters: () => ({ protocol: '', country: '', network: '' }),
    compactGrid: false,
  },
);

const emit = defineEmits<{
  add: [];
  delete: [id: string];
  edit: [id: string];
  changePage: [page: number];
  'update:searchTerm': [value: string];
  toggleSort: [];
  autoSort: [];
  deduplicate: [];
  import: [];
  deleteAll: [];
  reorder: [nodes: ManualNodeItem[]];
  'update:itemsPerPage': [itemsPerPage: number];
  'set-tag-filters': [filters: string[]];
  'toggle-tag-filter': [tag: string];
  'toggle-protocol-filter': [protocol: string];
  'toggle-country-filter': [country: string];
  'toggle-network-filter': [network: string];
  'clear-attr-filters': [];
  'open-batch-tag-modal': [ids: string[]];
  'batch-delete-nodes': [ids: string[]];
  'batch-rename-nodes': [updates: NodeRenameUpdate[]];
  ping: [id: string];
  'ping-all': [targetIds?: string[] | null];
  'inspect-all': [];
  'update:pingMode': [mode: string];
  'update:agentProbeMode': [mode: AgentProbeMode];
  'update:agentProbeSettings': [patch: Partial<AgentProbeSettings>];
  'refresh-probe-cores': [];
  'sort-by-latency': [];
  'manage-tags': [];
  refresh: [];
  'open-agent': [];
}>();

const isSelectionMode = ref(false);
const selectedNodeIds = ref(new Set<string>());

const attributeOptions = computed(() => collectNodeAttributeOptions(props.manualNodes, props.nodeInspectMap));

const {
  localSearchTerm,
  filteredNodes,
  paginatedNodes,
  currentSearchPage,
  totalSearchPages,
  useLocalPagination,
  handlePageChange,
} = useManualNodeSearchPagination({
  manualNodes: computed(() => props.manualNodes),
  paginatedManualNodes: computed(() => props.paginatedManualNodes || []),
  initialSearchTerm: computed(() => props.searchTerm || ''),
  activeTagFilters: computed(() => props.activeTagFilters),
  attrFilters: computed(() => props.attrFilters),
  nodeInspectMap: computed(() => props.nodeInspectMap),
  itemsPerPage: computed(() => props.itemsPerPage),
  onBasePageChange: (page: number) => emit('changePage', page),
  onSearchTermChange: (value: string) => emit('update:searchTerm', value),
});

const toggleSelectionMode = () => {
  isSelectionMode.value = !isSelectionMode.value;
  selectedNodeIds.value.clear();
};

const toggleNodeSelection = (nodeId: string) => {
  if (selectedNodeIds.value.has(nodeId)) {
    selectedNodeIds.value.delete(nodeId);
  } else {
    selectedNodeIds.value.add(nodeId);
  }
};

const isAllSelected = computed(() => {
  if (paginatedNodes.value.length === 0) return false;
  return paginatedNodes.value.every((node: ManualNodeItem) => selectedNodeIds.value.has(node.id));
});

const selectedCount = computed(() => selectedNodeIds.value.size);

const toggleSelectAll = () => {
  if (isAllSelected.value) {
    paginatedNodes.value.forEach((node: ManualNodeItem) => selectedNodeIds.value.delete(node.id));
  } else {
    paginatedNodes.value.forEach((node: ManualNodeItem) => selectedNodeIds.value.add(node.id));
  }
};

const handleBatchTag = () => {
  if (selectedNodeIds.value.size === 0) return;
  emit('open-batch-tag-modal', Array.from(selectedNodeIds.value));
};

const handleBatchDelete = () => {
  if (selectedNodeIds.value.size === 0) return;
  emit('batch-delete-nodes', Array.from(selectedNodeIds.value));
  selectedNodeIds.value.clear();
  isSelectionMode.value = false;
};

const draggableManualNodes = computed({
  get: () => (props.isSorting ? [...filteredNodes.value] : [...props.manualNodes]),
  set: (val: ManualNodeItem[]) => emit('reorder', val),
});

const handleDelete = (id: string) => emit('delete', id);
const handleEdit = (id: string) => emit('edit', id);
const detailNode = ref<ManualNodeItem | null>(null);
const showDetailModal = ref(false);
const handleDetail = (node: ManualNodeItem) => {
  detailNode.value = node;
  showDetailModal.value = true;
};
const handleAdd = () => emit('add');
const handleChangePage = (page: number) => handlePageChange(page);
const handleSearchTermUpdate = (value: string) => {
  localSearchTerm.value = value || '';
};
const handleToggleSort = () => {
  emit('toggleSort');
  nextTick(() => {
    if (!props.isSorting && !props.searchTerm) {
      emit('changePage', 1);
    }
  });
};
const handleSortEnd = () => {
  if (!props.searchTerm) {
    emit('changePage', 1);
  }
};
const handleAutoSort = () => emit('autoSort');
const handleDeduplicate = () => emit('deduplicate');
const handleImport = () => emit('import');
const handleDeleteAll = () => emit('deleteAll');

const showExportModal = ref(false);
const exportInitialScope = ref<NodeExportScope>('all');
const showBatchRenameModal = ref(false);
const renameInitialScope = ref<NodeExportScope>('all');
const showPingModal = ref(false);
const showCoreManagerModal = ref(false);
const lazyModals = useLazyModals({
  detail: showDetailModal,
  ping: showPingModal,
  coreManager: showCoreManagerModal,
});
const reopenPingModalAfterCoreManager = ref(false);

let cancelModalPrefetch: () => void = () => {};
onMounted(() => {
  cancelModalPrefetch = scheduleIdlePrefetch([
    loadNodeDetailModal,
    loadManualNodePingModal,
    loadManualNodeExportModal,
    loadManualNodeBatchRenameModal,
  ]);
});
onUnmounted(() => {
  cancelModalPrefetch();
});

const handleOpenCoreManager = () => {
  reopenPingModalAfterCoreManager.value = true;
  showPingModal.value = false;
  showCoreManagerModal.value = true;
};

const handleCoreManagerVisibility = (open: boolean) => {
  showCoreManagerModal.value = open;
  if (!open && reopenPingModalAfterCoreManager.value) {
    reopenPingModalAfterCoreManager.value = false;
    emit('refresh-probe-cores');
    showPingModal.value = true;
  }
};

const handleCoreManagerFlash = (message: string, isError = false) => {
  const { showToast } = useToastStore();
  showToast(message, isError ? 'error' : 'success');
};

const hasActiveFilters = computed(() =>
  Boolean(
    localSearchTerm.value.trim() ||
    (props.activeTagFilters && props.activeTagFilters.length > 0) ||
    props.attrFilters?.protocol ||
    props.attrFilters?.country ||
    props.attrFilters?.network,
  ),
);

const resolveDefaultModalScope = (): NodeExportScope => {
  if (selectedNodeIds.value.size > 0) return 'selected';
  if (hasActiveFilters.value) return 'filtered';
  return 'all';
};

const openExportModal = (preferredScope?: NodeExportScope) => {
  exportInitialScope.value = preferredScope || resolveDefaultModalScope();
  showExportModal.value = true;
};

const openBatchRenameModal = (preferredScope?: NodeExportScope) => {
  renameInitialScope.value = preferredScope || resolveDefaultModalScope();
  showBatchRenameModal.value = true;
};

const handleBatchRenameConfirm = (updates: NodeRenameUpdate[]) => {
  emit('batch-rename-nodes', updates);
  showBatchRenameModal.value = false;
};
</script>

<template>
  <div>
    <NodeActions
      :active-tag-filters="activeTagFilters"
      :attr-filters="attrFilters"
      :attribute-options="attributeOptions"
      :filtered-nodes-count="filteredNodes.length"
      :is-inspecting-nodes="isInspectingNodes"
      :is-pinging-all="isPingingAll"
      :is-refreshing-data="isRefreshingData"
      :is-selection-mode="isSelectionMode"
      :is-sorting="isSorting"
      :manual-node-tags="tags"
      :manual-nodes-count="manualNodes.length"
      :ping-mode="pingMode"
      :search-term="localSearchTerm"
      @add="handleAdd"
      @deduplicate="handleDeduplicate"
      @export="openExportModal()"
      @import="handleImport"
      @clear-attr-filters="emit('clear-attr-filters')"
      @batch-rename="openBatchRenameModal()"
      @update:search-term="handleSearchTermUpdate"
      @set-tag-filters="emit('set-tag-filters', $event)"
      @toggle-country-filter="emit('toggle-country-filter', $event)"
      @toggle-network-filter="emit('toggle-network-filter', $event)"
      @toggle-protocol-filter="emit('toggle-protocol-filter', $event)"
      @auto-sort="handleAutoSort"
      @toggle-sort="handleToggleSort"
      @delete-all="handleDeleteAll"
      @toggle-selection-mode="toggleSelectionMode"
      @ping-all="showPingModal = true"
      @inspect-all="emit('inspect-all')"
      @sort-by-latency="emit('sort-by-latency')"
      @manage-tags="emit('manage-tags')"
      @refresh="emit('refresh')"
    />

    <BulkOperations
      :is-all-selected="isAllSelected"
      :is-selection-mode="isSelectionMode"
      :selected-count="selectedCount"
      @exit="
        () => {
          selectedNodeIds.clear();
          isSelectionMode = false;
        }
      "
      @toggle-select-all="toggleSelectAll"
      @batch-tag="handleBatchTag"
      @batch-rename="openBatchRenameModal('selected')"
      @batch-export="openExportModal('selected')"
      @batch-delete="handleBatchDelete"
    />

    <NodeTable
      v-model:draggable-manual-nodes="draggableManualNodes"
      :attr-filters="attrFilters"
      :base-page="props.currentPage"
      :base-total-pages="props.totalPages"
      :compact-grid="compactGrid"
      :filtered-nodes="filteredNodes"
      :is-selection-mode="isSelectionMode"
      :is-sorting="isSorting"
      :items-per-page="itemsPerPage"
      :local-search-term="localSearchTerm"
      :manual-nodes="manualNodes"
      :node-inspect-map="nodeInspectMap"
      :paginated-nodes="paginatedNodes"
      :ping-results="pingResults"
      :pinging-nodes="pingingNodes"
      :search-page="currentSearchPage"
      :search-total-pages="totalSearchPages"
      :selected-node-ids="selectedNodeIds"
      :use-local-pagination="useLocalPagination"
      @delete="handleDelete"
      @detail="handleDetail"
      @edit="handleEdit"
      @open-agent="emit('open-agent')"
      @ping="emit('ping', $event)"
      @clear-attr-filters="emit('clear-attr-filters')"
      @update:items-per-page="emit('update:itemsPerPage', $event)"
      @toggle-select="toggleNodeSelection"
      @sort-end="handleSortEnd"
      @change-page="handleChangePage"
      @toggle-tag-filter="emit('toggle-tag-filter', $event)"
      @toggle-protocol-filter="emit('toggle-protocol-filter', $event)"
      @toggle-country-filter="emit('toggle-country-filter', $event)"
      @toggle-network-filter="emit('toggle-network-filter', $event)"
      @clear-search="handleSearchTermUpdate('')"
      @add="handleAdd"
      @toggle-sort="handleToggleSort"
    />

    <NodeDetailModal
      v-if="lazyModals.detail"
      v-model:show="showDetailModal"
      :inspect-info="detailNode ? nodeInspectMap[detailNode.id] : undefined"
      :node="detailNode!"
    />

    <ManualNodeExportModal
      v-if="showExportModal"
      v-model:show="showExportModal"
      :filtered-nodes="filteredNodes"
      :has-active-filters="hasActiveFilters"
      :initial-scope="exportInitialScope"
      :manual-nodes="manualNodes"
      :selected-node-ids="selectedNodeIds"
    />

    <ManualNodeBatchRenameModal
      v-if="showBatchRenameModal"
      v-model:show="showBatchRenameModal"
      :filtered-nodes="filteredNodes"
      :has-active-filters="hasActiveFilters"
      :initial-scope="renameInitialScope"
      :manual-nodes="manualNodes"
      :node-inspect-map="nodeInspectMap"
      :selected-node-ids="selectedNodeIds"
      @confirm="handleBatchRenameConfirm"
    />

    <ManualNodePingModal
      v-if="lazyModals.ping"
      v-model:show="showPingModal"
      :agent-probe-mode="agentProbeMode"
      :agent-probe-settings="agentProbeSettings"
      :available-probe-cores="availableProbeCores"
      :filtered-nodes="filteredNodes"
      :has-active-filters="hasActiveFilters"
      :is-loading-probe-cores="isLoadingProbeCores"
      :is-pinging-all="isPingingAll"
      :manual-nodes="manualNodes"
      :ping-mode="pingMode"
      :selected-node-ids="selectedNodeIds"
      @confirm="(ids) => emit('ping-all', ids)"
      @update:ping-mode="emit('update:pingMode', $event)"
      @update:agent-probe-mode="emit('update:agentProbeMode', $event)"
      @update:agent-probe-settings="emit('update:agentProbeSettings', $event)"
      @refresh-probe-cores="emit('refresh-probe-cores')"
      @open-core-manager="handleOpenCoreManager"
    />

    <CoreManagerModal
      v-if="lazyModals.coreManager"
      :show="showCoreManagerModal"
      @changed="emit('refresh-probe-cores')"
      @flash="handleCoreManagerFlash"
      @update:show="handleCoreManagerVisibility"
    />
  </div>
</template>

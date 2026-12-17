<script lang="ts" setup>
import {
  computed,
  defineAsyncComponent,
  inject,
  nextTick,
  onMounted,
  onUnmounted,
  provide,
  reactive,
  ref,
  toRefs,
} from 'vue';
import type { ManualNodeItem } from '@/core/types.js';
import { useToastStore } from '@/stores/useToastStore.js';
import BulkOperationsBar from '@/components/shared/BulkOperationsBar.vue';
import NodeActions from '@/components/nodes/ManualNodePanel/NodeActions.vue';
import NodeTable from '@/components/nodes/ManualNodePanel/NodeTable.vue';
import { MANUAL_NODE_PANEL_CTX, type ManualNodePanelContext } from '@/components/nodes/ManualNodePanel/context.js';
import { useLazyModals } from '@/composables/useLazyModal.js';
import { useSelectionMode } from '@/composables/useSelectionMode.js';
import { scheduleIdlePrefetch } from '@/utils/prefetch.js';
import { collectNodeAttributeOptions, filterManualNodes } from '@/composables/manual-nodes/filters.js';
import type { NodeExportScope } from '@/composables/manual-nodes/export.js';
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

const viewCtx = inject(MANUAL_NODE_PANEL_CTX)!;

const attributeOptions = computed(() => collectNodeAttributeOptions(viewCtx.manualNodes, viewCtx.nodeInspectMap));
const filteredNodes = computed(() =>
  filterManualNodes(
    viewCtx.manualNodes,
    viewCtx.searchTerm || '',
    viewCtx.activeTagFilters || [],
    viewCtx.attrFilters || null,
    viewCtx.nodeInspectMap || null,
  ),
);
const paginatedNodes = computed(() => viewCtx.paginatedNodes ?? filteredNodes.value);

const {
  isSelectionMode,
  selectedIds: selectedNodeIds,
  selectedCount,
  isAllSelected,
  toggleSelectionMode,
  clearSelection,
  toggleSelection: toggleNodeSelection,
  toggleSelectAll,
} = useSelectionMode(paginatedNodes);

const handleBatchTag = () => {
  if (selectedNodeIds.value.size === 0) return;
  viewCtx.openBatchTagModal(Array.from(selectedNodeIds.value));
};

const handleBatchDelete = () => {
  if (selectedNodeIds.value.size === 0) return;
  viewCtx.batchDeleteNodes(Array.from(selectedNodeIds.value));
  clearSelection();
};

const draggableManualNodes = computed({
  get: () => (viewCtx.isSorting ? [...filteredNodes.value] : [...viewCtx.manualNodes]),
  set: (val: ManualNodeItem[]) => viewCtx.reorder(val),
});

const detailNode = ref<ManualNodeItem | null>(null);
const showDetailModal = ref(false);
const handleDetail = (node: ManualNodeItem) => {
  detailNode.value = node;
  showDetailModal.value = true;
};

const handleToggleSort = () => {
  viewCtx.toggleSort();
  nextTick(() => {
    if (!viewCtx.isSorting && !viewCtx.searchTerm) {
      viewCtx.changePage(1);
    }
  });
};

const handleSortEnd = () => {
  if (!viewCtx.searchTerm) {
    viewCtx.changePage(1);
  }
};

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
    viewCtx.refreshProbeCores();
    showPingModal.value = true;
  }
};

const handleCoreManagerFlash = (message: string, isError = false) => {
  const { showToast } = useToastStore();
  showToast(message, isError ? 'error' : 'success');
};

const hasActiveFilters = computed(() =>
  Boolean(
    (viewCtx.searchTerm || '').trim() ||
    (viewCtx.activeTagFilters && viewCtx.activeTagFilters.length > 0) ||
    viewCtx.attrFilters?.protocol ||
    viewCtx.attrFilters?.country ||
    viewCtx.attrFilters?.network,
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
  viewCtx.batchRenameNodes(updates);
  showBatchRenameModal.value = false;
};

const panelCtx = reactive({
  ...toRefs(viewCtx),
  manualNodesCount: computed(() => viewCtx.manualNodes.length),
  filteredNodesCount: computed(() => filteredNodes.value.length),
  filteredNodes,
  paginatedNodes,
  attributeOptions,
  isSelectionMode,
  selectedNodeIds,
  draggableManualNodes,
  toggleSelectionMode,
  toggleSelectNode: toggleNodeSelection,
  toggleSort: handleToggleSort,
  sortEnd: handleSortEnd,
  detail: handleDetail,
  openExport: () => openExportModal(),
  openBatchRename: () => openBatchRenameModal(),
  openPing: () => {
    showPingModal.value = true;
  },
}) as unknown as ManualNodePanelContext;

provide(MANUAL_NODE_PANEL_CTX, panelCtx);
</script>

<template>
  <div>
    <NodeActions />

    <BulkOperationsBar
      :is-all-selected="isAllSelected"
      :is-selection-mode="isSelectionMode"
      :selected-count="selectedCount"
      @exit="clearSelection"
      @toggle-select-all="toggleSelectAll"
      @batch-tag="handleBatchTag"
      @batch-rename="openBatchRenameModal('selected')"
      @batch-export="openExportModal('selected')"
      @batch-delete="handleBatchDelete"
    />

    <NodeTable />

    <NodeDetailModal
      v-if="lazyModals.detail"
      v-model:show="showDetailModal"
      :inspect-info="detailNode ? viewCtx.nodeInspectMap[detailNode.id] : undefined"
      :node="detailNode!"
    />

    <ManualNodeExportModal
      v-if="showExportModal"
      v-model:show="showExportModal"
      :filtered-nodes="filteredNodes"
      :has-active-filters="hasActiveFilters"
      :initial-scope="exportInitialScope"
      :manual-nodes="viewCtx.manualNodes"
      :selected-node-ids="selectedNodeIds"
    />

    <ManualNodeBatchRenameModal
      v-if="showBatchRenameModal"
      v-model:show="showBatchRenameModal"
      :filtered-nodes="filteredNodes"
      :has-active-filters="hasActiveFilters"
      :initial-scope="renameInitialScope"
      :manual-nodes="viewCtx.manualNodes"
      :node-inspect-map="viewCtx.nodeInspectMap"
      :selected-node-ids="selectedNodeIds"
      @confirm="handleBatchRenameConfirm"
    />

    <ManualNodePingModal
      v-if="lazyModals.ping"
      v-model:show="showPingModal"
      :agent-probe-mode="viewCtx.agentProbeMode"
      :agent-probe-settings="viewCtx.agentProbeSettings"
      :available-probe-cores="viewCtx.availableProbeCores"
      :filtered-nodes="filteredNodes"
      :has-active-filters="hasActiveFilters"
      :is-inspecting-nodes="viewCtx.isInspectingNodes"
      :is-pinging-all="viewCtx.isPingingAll"
      :manual-nodes="viewCtx.manualNodes"
      :ping-mode="viewCtx.pingMode"
      :probe-preset="viewCtx.probePreset"
      :refresh-entry-dns="viewCtx.refreshEntryDns"
      :selected-node-ids="selectedNodeIds"
      @confirm="({ targetIds, preset, refreshEntry }) => viewCtx.pingAll(targetIds, { preset, refreshEntry })"
      @update:ping-mode="viewCtx.updatePingMode"
      @update:probe-preset="viewCtx.updateProbePreset"
      @update:refresh-entry-dns="viewCtx.updateRefreshEntryDns"
      @update:agent-probe-mode="viewCtx.updateAgentProbeMode"
      @update:agent-probe-settings="viewCtx.updateAgentProbeSettings"
      @refresh-probe-cores="viewCtx.refreshProbeCores"
      @open-core-manager="handleOpenCoreManager"
    />

    <CoreManagerModal
      v-if="lazyModals.coreManager"
      :show="showCoreManagerModal"
      @changed="viewCtx.refreshProbeCores"
      @flash="handleCoreManagerFlash"
      @update:show="handleCoreManagerVisibility"
    />
  </div>
</template>

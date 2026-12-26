<script lang="ts" setup>
import { computed, defineAsyncComponent, onMounted, onUnmounted, provide, ref, watch } from 'vue';
import { useRouter } from 'vue-router';
import { useDataStore } from '@/stores/useDataStore.js';
import { type TagBatchMode, useManualNodes } from '@/composables/useManualNodes.js';
import type { DedupPlan } from '@/composables/manual-nodes/dedup.js';
import { useSortingMode } from '@/composables/useSortingMode.js';
import { useNodeForms } from '@/composables/useNodeForms.js';
import { useToastStore } from '@/stores/useToastStore.js';
import ManualNodePanel from '@/components/nodes/ManualNodePanel.vue';
import { createManualNodePanelContext, MANUAL_NODE_PANEL_CTX } from '@/components/nodes/ManualNodePanel/context.js';
import { confirmAction } from '@/composables/useConfirm.js';
import { useI18n } from '@/i18n/index.js';
import { scheduleIdlePrefetch } from '@/utils/prefetch.js';
import { useLazyModals } from '@/composables/useLazyModal.js';
import { buildPanelPath } from '@/utils/panel-path.js';

const loadTagManagementModal = () => import('@/components/modals/TagManagementModal.vue');
const loadManualNodeEditModal = () => import('@/components/modals/ManualNodeEditModal.vue');
const loadManualNodeDedupModal = () => import('@/components/modals/ManualNodeDedupModal.vue');
const loadImportModal = () => import('@/components/modals/ImportModal.vue');
const loadBatchTagModal = () => import('@/components/modals/BatchTagModal.vue');

const TagManagementModal = defineAsyncComponent(loadTagManagementModal);
const ManualNodeEditModal = defineAsyncComponent(loadManualNodeEditModal);
const ManualNodeDedupModal = defineAsyncComponent(loadManualNodeDedupModal);
const ImportModal = defineAsyncComponent(loadImportModal);
const BatchTagModal = defineAsyncComponent(loadBatchTagModal);

let cancelModalPrefetch = () => {};
onMounted(() => {
  cancelModalPrefetch = scheduleIdlePrefetch([
    loadTagManagementModal,
    loadManualNodeEditModal,
    loadManualNodeDedupModal,
    loadImportModal,
    loadBatchTagModal,
  ]);
  void ensureProbeCoresLoaded();
  void refreshNodesPage();
});
onUnmounted(() => {
  cancelModalPrefetch();
});

const dataStore = useDataStore();
const { showToast } = useToastStore();
const { t } = useI18n();
const router = useRouter();

const isSortingNodes = useSortingMode();
const showSubscriptionImportModal = ref(false);
const showDedupModal = ref(false);
const dedupPlan = ref<DedupPlan | null>(null);
const showBatchTagModal = ref(false);
const batchTagIds = ref<string[]>([]);
const showTagManagementModal = ref(false);

const {
  manualNodes,
  manualNodesCurrentPage,
  manualNodesTotalPages,
  paginatedManualNodes,
  manualNodesTotalCount,
  filteredManualNodesCount,
  effectiveManualNodeTags,
  serverAttributeOptions,
  isInitialLoading,
  isPageFetching,
  refreshNodesPage,
  searchTerm,
  changeManualNodesPage,
  addNode,
  updateNode,
  deleteNode,
  deleteAllNodes,
  addNodesFromBulk,
  autoSortNodes,
  buildDedupPlan,
  applyDedupPlan,
  reorderManualNodes,
  manualNodeTags,
  renameTag,
  deleteTag,
  reorderTags,
  activeTagFilters,
  setTagFilters,
  toggleTagFilter,
  attrFilters,
  toggleProtocolFilter,
  toggleCountryFilter,
  toggleNetworkFilter,
  clearAttrFilters,
  batchUpdateTags,
  batchDeleteNodes,
  batchRenameNodes,
  manualNodesPerPage,
  nodeInspectMap,
  isInspectingNodes,
  probePreset,
  setProbePreset,
  availableProbeCores,
  ensureProbeCoresLoaded,
  inspectNodes,
  inspectNodeId,
  pingResults,
  pingingNodes,
  isPingingAll,
  probeProgress,
  stopProbing,
  pingNodeId,
  pingAllNodes,
  sortNodesByLatency,
} = useManualNodes({ serverPagination: true });

watch(
  () => paginatedManualNodes.value.map((n) => `${n.id}:${n.url}:${n.network?.ip ? '1' : '0'}`).join('|'),
  () => {
    const uninspected = paginatedManualNodes.value.filter((n) => !n.network?.ip);
    if (uninspected.length > 0) {
      void inspectNodes(uninspected, { silent: true });
    }
  },
  { immediate: true },
);

const handleSearchTermUpdate = (val: string) => {
  searchTerm.value = val;
};

const handleRefreshData = async () => {
  const [ok] = await Promise.all([dataStore.fetchData(true), refreshNodesPage({ force: true })]);
  if (ok) {
    showToast(t('store.dataRefreshed'), 'success');
  }
};

const {
  showModal: showNodeModal,
  isNew: isNewNode,
  editingNode,
  conflictState: nodeConflict,
  openAdd: handleAddNode,
  openEdit: handleEditNode,
  handleUrlInput: handleNodeUrlInput,
  isSaving: isSavingNode,
  handleSave: handleSaveNode,
  reloadFromConflict: reloadNodeConflict,
  forceSaveFromConflict: forceSaveNodeConflict,
} = useNodeForms({ addNode, updateNode });

const handleDeleteNodeWithCleanup = (nodeId: string) => {
  deleteNode(nodeId);
};

const handleDeleteAllNodesWithCleanup = async () => {
  const confirmed = await confirmAction({
    title: t('manualNodes.deleteAllConfirmTitle'),
    message: t('manualNodes.deleteAllConfirmBody'),
    confirmText: t('actions.confirm'),
    cancelText: t('actions.cancel'),
    variant: 'danger',
  });
  if (!confirmed) return;
  deleteAllNodes();
};

const handleAutoSortNodes = async () => {
  const res = await autoSortNodes();
  if (res.ok) {
    showToast(t('manualNodes.sortedByRegion'), 'success');
  }
};

const handleSortByLatency = async () => {
  const ok = await sortNodesByLatency();
  showToast(ok ? t('manualNodes.sortByLatencyDone') : t('manualNodes.sortByLatencyNoData'), ok ? 'success' : 'warning');
};

const handleDeduplicateNodes = () => {
  const plan = buildDedupPlan();
  if (!plan || plan.removeCount === 0) {
    showToast(t('manualNodes.noDuplicates'), 'info');
    return;
  }
  dedupPlan.value = plan;
  showDedupModal.value = true;
};

const handleOpenBatchTagModal = (ids: string[]) => {
  batchTagIds.value = ids;
  showBatchTagModal.value = true;
};

const handleBatchTagConfirm = (payload: { tags: string[]; mode: TagBatchMode }) => {
  batchUpdateTags(batchTagIds.value, payload);
  batchTagIds.value = [];
};

const handleBatchDeleteRequest = async (ids: string[]) => {
  if (!ids || ids.length === 0) return;
  const confirmed = await confirmAction({
    title: t('manualNodes.batchDeleteConfirmTitle'),
    message: t('manualNodes.batchDeleteConfirmBody', { count: ids.length }),
    confirmText: t('actions.confirm'),
    cancelText: t('actions.cancel'),
    variant: 'danger',
  });
  if (!confirmed) return;
  batchDeleteNodes(ids);
};

const handleOpenTagManagement = () => {
  showTagManagementModal.value = true;
};

const handleTagRename = async (oldName: string, newName: string) => {
  const ok = await renameTag(oldName, newName);
  if (ok) {
    showToast(t('tags.tagRenamed', { oldName, newName }), 'success');
  }
};

const handleTagDelete = async (tagName: string) => {
  const ok = await deleteTag(tagName);
  if (ok) {
    showToast(t('tags.tagDeleted', { name: tagName }), 'success');
  }
};

const handleTagReorder = (newOrder: string[]) => {
  reorderTags(newOrder);
};

const lazyModals = useLazyModals({
  node: showNodeModal,
  dedup: () => showDedupModal.value && Boolean(dedupPlan.value),
  batchTag: showBatchTagModal,
  tagManagement: showTagManagementModal,
  import: showSubscriptionImportModal,
});

provide(
  MANUAL_NODE_PANEL_CTX,
  createManualNodePanelContext({
    manualNodes: manualNodes as unknown as typeof manualNodes.value,
    manualNodesCount: manualNodesTotalCount as unknown as number,
    filteredNodes: paginatedManualNodes as unknown as typeof paginatedManualNodes.value,
    filteredNodesCount: filteredManualNodesCount as unknown as number,
    paginatedNodes: paginatedManualNodes as unknown as typeof paginatedManualNodes.value,
    currentPage: manualNodesCurrentPage as unknown as number,
    totalPages: manualNodesTotalPages as unknown as number,
    itemsPerPage: manualNodesPerPage as unknown as number,
    isSorting: isSortingNodes as unknown as boolean,
    searchTerm: searchTerm as unknown as string,
    tags: effectiveManualNodeTags as unknown as string[],
    activeTagFilters: activeTagFilters as unknown as string[],
    attrFilters: attrFilters as unknown as typeof attrFilters.value,
    attributeOptions: serverAttributeOptions as unknown as typeof serverAttributeOptions.value,
    isInitialLoading: isInitialLoading as unknown as boolean,
    isPageFetching: isPageFetching as unknown as boolean,
    pingResults: pingResults as unknown as typeof pingResults.value,
    pingingNodes: pingingNodes as unknown as Set<string>,
    isPingingAll: isPingingAll as unknown as boolean,
    probeProgress: probeProgress as unknown as { done: number; total: number },
    nodeInspectMap: nodeInspectMap as unknown as typeof nodeInspectMap.value,
    isInspectingNodes: isInspectingNodes as unknown as boolean,
    isRefreshingData: computed(() => dataStore.isRefreshing) as unknown as boolean,
    probePreset: probePreset as unknown as typeof probePreset.value,
    availableProbeCores: availableProbeCores as unknown as string[] | null,
    add: handleAddNode,
    deleteNode: handleDeleteNodeWithCleanup,
    editNode: (id) =>
      handleEditNode(paginatedManualNodes.value.find((n) => n.id === id) || manualNodes.value.find((n) => n.id === id)),
    changePage: changeManualNodesPage,
    updateSearchTerm: handleSearchTermUpdate,
    toggleSort: () => {
      isSortingNodes.value = !isSortingNodes.value;
    },
    autoSort: handleAutoSortNodes,
    deduplicate: handleDeduplicateNodes,
    importNodes: () => {
      showSubscriptionImportModal.value = true;
    },
    deleteAll: handleDeleteAllNodesWithCleanup,
    reorder: reorderManualNodes,
    updateItemsPerPage: (val) => {
      manualNodesPerPage.value = val;
    },
    setTagFilters,
    toggleTagFilter,
    toggleProtocolFilter,
    toggleCountryFilter,
    toggleNetworkFilter,
    clearAttrFilters,
    openBatchTagModal: handleOpenBatchTagModal,
    batchDeleteNodes: handleBatchDeleteRequest,
    batchRenameNodes,
    pingNode: (id) => void pingNodeId(id),
    inspectNode: (id) => void inspectNodeId(id),
    speedTestNode: (id) => void pingNodeId(id, { preset: 'speed' }),
    pingAll: pingAllNodes,
    stopProbing,
    inspectAll: () => void inspectNodes(manualNodes.value, { force: true }),
    updateProbePreset: setProbePreset,
    openCoreManager: () => {
      const target = `${buildPanelPath('/settings')}?focus=cores`;
      if (router) {
        void router.push(target);
      } else if (typeof window !== 'undefined') {
        window.location.assign(target);
      }
    },
    sortByLatency: handleSortByLatency,
    manageTags: handleOpenTagManagement,
    refresh: handleRefreshData,
  }),
);
</script>

<template>
  <div class="w-full space-y-3">
    <ManualNodePanel />

    <ManualNodeEditModal
      v-if="lazyModals.node"
      v-model:editing-node="editingNode"
      v-model:show="showNodeModal"
      :conflict="nodeConflict"
      :is-new="isNewNode"
      :is-saving="isSavingNode"
      :tags="manualNodeTags"
      @confirm="handleSaveNode"
      @force-save-conflict="forceSaveNodeConflict"
      @input-url="handleNodeUrlInput"
      @reload-conflict="reloadNodeConflict"
    />
    <ManualNodeDedupModal
      v-if="lazyModals.dedup && dedupPlan"
      v-model:show="showDedupModal"
      :plan="dedupPlan"
      @confirm="
        applyDedupPlan(dedupPlan);
        showDedupModal = false;
        dedupPlan = null;
      "
    />

    <BatchTagModal
      v-if="lazyModals.batchTag"
      v-model:show="showBatchTagModal"
      :tags="manualNodeTags"
      @confirm="handleBatchTagConfirm"
    />

    <TagManagementModal
      v-if="lazyModals.tagManagement"
      v-model:show="showTagManagementModal"
      :tags="manualNodeTags"
      @delete="handleTagDelete"
      @rename="handleTagRename"
      @reorder="handleTagReorder"
    />

    <ImportModal
      v-if="lazyModals.import"
      :add-nodes-from-bulk="addNodesFromBulk"
      :batch-rename-nodes="batchRenameNodes"
      :show="showSubscriptionImportModal"
      :tags="manualNodeTags"
      mode="nodes"
      @update:show="showSubscriptionImportModal = $event"
    />
  </div>
</template>

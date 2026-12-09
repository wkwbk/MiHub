<script lang="ts" setup>
import { defineAsyncComponent, onMounted, onUnmounted, ref, watch } from 'vue';
import { useRouter } from 'vue-router';
import { useDataStore } from '@/stores/useDataStore.js';
import { type TagBatchMode, useManualNodes } from '@/composables/useManualNodes.js';
import type { DedupPlan } from '@/composables/manual-nodes/dedup.js';
import { useSortingMode } from '@/composables/useSortingMode.js';
import { useNodeForms } from '@/composables/useNodeForms.js';
import { useToastStore } from '@/stores/useToastStore.js';
import ManualNodePanel from '@/components/nodes/ManualNodePanel.vue';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { useI18n } from '@/i18n/index.js';
import { scheduleIdlePrefetch } from '@/utils/prefetch.js';
import { useLazyModals } from '@/composables/useLazyModal.js';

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
});
onUnmounted(() => {
  cancelModalPrefetch();
});

const dataStore = useDataStore();
const router = useRouter();
const { showToast } = useToastStore();
const { t } = useI18n();

const isSortingNodes = useSortingMode();
const showDeleteNodesModal = ref(false);
const showBatchDeleteModal = ref(false);
const batchDeleteIds = ref<string[]>([]);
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
  sortNodesByLatency,
} = useManualNodes();

watch(
  () => manualNodes.value.map((n) => `${n.id}:${n.url}:${n.network?.ip ? '1' : '0'}`).join('|'),
  () => {
    const uninspected = manualNodes.value.filter((n) => !n.network?.ip);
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
  const ok = await dataStore.fetchData(true);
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

const handleDeleteAllNodesWithCleanup = () => {
  deleteAllNodes();
  showDeleteNodesModal.value = false;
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

const handleBatchDeleteRequest = (ids: string[]) => {
  if (ids && ids.length > 0) {
    batchDeleteIds.value = ids;
    showBatchDeleteModal.value = true;
  }
};

const confirmBatchDelete = () => {
  batchDeleteNodes(batchDeleteIds.value);
  batchDeleteIds.value = [];
  showBatchDeleteModal.value = false;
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
</script>

<template>
  <div class="w-full">
    <ManualNodePanel
      :active-tag-filters="activeTagFilters"
      :agent-probe-mode="agentProbeMode"
      :agent-probe-settings="agentProbeSettings"
      :attr-filters="attrFilters"
      :available-probe-cores="availableProbeCores"
      :current-page="manualNodesCurrentPage"
      :is-inspecting-nodes="isInspectingNodes"
      :is-loading-probe-cores="isLoadingProbeCores"
      :is-pinging-all="isPingingAll"
      :is-refreshing-data="dataStore.isRefreshing"
      :is-sorting="isSortingNodes"
      :items-per-page="manualNodesPerPage"
      :manual-nodes="manualNodes"
      :node-inspect-map="nodeInspectMap"
      :paginated-manual-nodes="paginatedManualNodes"
      :ping-mode="pingMode"
      :ping-results="pingResults"
      :pinging-nodes="pingingNodes"
      :search-term="searchTerm"
      :tags="manualNodeTags"
      :total-pages="manualNodesTotalPages"
      @add="handleAddNode"
      @deduplicate="handleDeduplicateNodes"
      @delete="handleDeleteNodeWithCleanup"
      @edit="(id) => handleEditNode(manualNodes.find((n) => n.id === id))"
      @import="showSubscriptionImportModal = true"
      @ping="pingNodeId"
      @reorder="reorderManualNodes"
      @inspect-all="inspectNodes(manualNodes, { force: true })"
      @update:items-per-page="(val) => (manualNodesPerPage = val)"
      @update:ping-mode="setPingMode"
      @update:agent-probe-mode="setAgentProbeMode"
      @update:agent-probe-settings="updateAgentProbeSettings"
      @change-page="changeManualNodesPage"
      @update:search-term="handleSearchTermUpdate"
      @toggle-sort="isSortingNodes = !isSortingNodes"
      @auto-sort="handleAutoSortNodes"
      @delete-all="showDeleteNodesModal = true"
      @open-agent="router.push('/agents')"
      @set-tag-filters="setTagFilters"
      @toggle-tag-filter="toggleTagFilter"
      @toggle-protocol-filter="toggleProtocolFilter"
      @toggle-country-filter="toggleCountryFilter"
      @toggle-network-filter="toggleNetworkFilter"
      @clear-attr-filters="clearAttrFilters"
      @batch-delete-nodes="handleBatchDeleteRequest"
      @batch-rename-nodes="batchRenameNodes"
      @open-batch-tag-modal="handleOpenBatchTagModal"
      @manage-tags="handleOpenTagManagement"
      @ping-all="pingAllNodes"
      @refresh="handleRefreshData"
      @refresh-probe-cores="refreshProbeCores(true)"
      @sort-by-latency="handleSortByLatency"
    />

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
      @open-agent="
        showNodeModal = false;
        router.push('/agents');
      "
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

    <Dialog v-model:open="showDeleteNodesModal">
      <DialogContent :aria-describedby="undefined" size="sm">
        <DialogHeader>
          <DialogTitle class="text-lg font-bold text-red-500">
            {{ t('manualNodes.deleteAllConfirmTitle') }}
          </DialogTitle>
        </DialogHeader>
        <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
          <p class="text-sm text-fg-subtle">
            {{ t('manualNodes.deleteAllConfirmBody') }}
          </p>
        </div>
        <DialogFooter>
          <Button type="button" variant="secondary" @click="showDeleteNodesModal = false">
            {{ t('actions.cancel') }}
          </Button>
          <Button
            type="button"
            variant="primary"
            @click="
              async () => {
                await handleDeleteAllNodesWithCleanup();
                showDeleteNodesModal = false;
              }
            "
          >
            {{ t('actions.confirm') }}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>

    <Dialog v-model:open="showBatchDeleteModal">
      <DialogContent :aria-describedby="undefined" size="sm">
        <DialogHeader>
          <DialogTitle class="text-lg font-bold text-red-500">
            {{ t('manualNodes.batchDeleteConfirmTitle') }}
          </DialogTitle>
        </DialogHeader>
        <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
          <p class="text-sm text-fg-muted">
            {{ t('manualNodes.batchDeleteConfirmBody', { count: batchDeleteIds.length }) }}
          </p>
        </div>
        <DialogFooter>
          <Button type="button" variant="secondary" @click="showBatchDeleteModal = false">
            {{ t('actions.cancel') }}
          </Button>
          <Button
            type="button"
            variant="primary"
            @click="
              async () => {
                await confirmBatchDelete();
                showBatchDeleteModal = false;
              }
            "
          >
            {{ t('actions.confirm') }}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>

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

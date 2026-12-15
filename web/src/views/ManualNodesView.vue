<script lang="ts" setup>
import { computed, defineAsyncComponent, onMounted, onUnmounted, ref, watch } from 'vue';
import { useRouter } from 'vue-router';
import { Server, X } from '@lucide/vue';
import { useDataStore } from '@/stores/useDataStore.js';
import { useAgentStore } from '@/stores/useAgentStore.js';
import { buildPanelPath } from '@/utils/panel-path.js';
import { readRawPreference, writeRawPreference } from '@/utils/local-preference.js';
import { type TagBatchMode, useManualNodes } from '@/composables/useManualNodes.js';
import type { DedupPlan } from '@/composables/manual-nodes/dedup.js';
import { useSortingMode } from '@/composables/useSortingMode.js';
import { useNodeForms } from '@/composables/useNodeForms.js';
import { useToastStore } from '@/stores/useToastStore.js';
import ManualNodePanel from '@/components/nodes/ManualNodePanel.vue';
import { confirmAction } from '@/composables/useConfirm.js';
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
const agentStore = useAgentStore();
const router = useRouter();
const { showToast } = useToastStore();
const { t } = useI18n();

const SELF_HOSTED_BANNER_DISMISS_KEY = 'mihub_manual_nodes_self_hosted_hint_dismissed';
const selfHostedHintDismissed = ref(readRawPreference(SELF_HOSTED_BANNER_DISMISS_KEY) === '1');
const onlineHostsCount = computed(() => (agentStore.workers || []).filter((w) => w.online).length);
const showSelfHostedHint = computed(() => !selfHostedHintDismissed.value && onlineHostsCount.value > 0);
function dismissSelfHostedHint() {
  selfHostedHintDismissed.value = true;
  writeRawPreference(SELF_HOSTED_BANNER_DISMISS_KEY, '1');
}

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
</script>

<template>
  <div class="w-full space-y-3">
    <div
      v-if="showSelfHostedHint"
      class="flex flex-wrap items-center justify-between gap-2 rounded-md border border-sky-500/25 bg-sky-500/5 px-3.5 py-2.5 text-xs text-fg-muted"
      data-testid="manual-nodes-self-hosted-hint"
    >
      <div class="flex items-center gap-2 min-w-0">
        <Server class="h-4 w-4 text-sky-500 shrink-0" />
        <span>
          当前有 <strong class="text-fg">{{ onlineHostsCount }}</strong> 台在线自建主机。自建节点已改为在
          <button
            class="font-medium text-fg underline underline-offset-2 hover:text-sky-500 transition-colors"
            type="button"
            @click="router.push({ path: buildPanelPath('/subscriptions'), query: { tab: 'profiles' } })"
          >
            订阅组 → 自建主机源
          </button>
          中按条件动态聚合，无需写入手工节点库。
        </span>
      </div>
      <button
        aria-label="关闭提示"
        class="inline-flex h-6 w-6 items-center justify-center rounded text-fg-subtle hover:bg-hover hover:text-fg transition-colors shrink-0"
        type="button"
        @click="dismissSelfHostedHint"
      >
        <X class="h-3.5 w-3.5" />
      </button>
    </div>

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
      @delete-all="handleDeleteAllNodesWithCleanup"
      @open-agent="router.push(buildPanelPath('/hosts'))"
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
        router.push(buildPanelPath('/hosts'));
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

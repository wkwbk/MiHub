<script lang="ts" setup>
import { computed, defineAsyncComponent, onMounted, onUnmounted, ref, watch } from 'vue';
import { inferAirportRootDomain } from '@/core/domain/airport-domain.js';
import { useRoute, useRouter } from 'vue-router';
import { rememberDomainName } from '@/utils/domain-name-memory.js';
import { useDataStore } from '@/stores/useDataStore.js';
import { useSubscriptions } from '@/composables/useSubscriptions.js';
import { useSortingMode } from '@/composables/useSortingMode.js';
import { useSubscriptionForms } from '@/composables/useSubscriptionForms.js';
import type { TagBatchMode } from '@/composables/useManualNodes.js';
import { useSubscriptionBulkImport } from '@/composables/useSubscriptionBulkImport.js';
import SubscriptionPanel from '@/components/subscriptions/SubscriptionPanel.vue';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { useI18n } from '@/i18n/index.js';
import { matchesSubscriptionStatus, resolveSubscriptionStatusFilter } from '@/utils/dashboard-deeplink.js';
import { scheduleIdlePrefetch } from '@/utils/prefetch.js';
import { useLazyModals } from '@/composables/useLazyModal.js';

const loadTagManagementModal = () => import('@/components/modals/TagManagementModal.vue');
const loadNodePreviewModal = () => import('@/components/modals/NodePreview/NodePreviewModal.vue');
const loadImportModal = () => import('@/components/modals/ImportModal.vue');
const loadQRCodeModal = () => import('@/components/modals/QRCodeModal.vue');
const loadSubscriptionEditModal = () => import('@/components/modals/SubscriptionEditModal.vue');
const loadBatchTagModal = () => import('@/components/modals/BatchTagModal.vue');

const TagManagementModal = defineAsyncComponent(loadTagManagementModal);
const SubscriptionEditModal = defineAsyncComponent(loadSubscriptionEditModal);
const BatchTagModal = defineAsyncComponent(loadBatchTagModal);

const dataStore = useDataStore();
const { showToast } = useToastStore();
const { t } = useI18n();
const route = useRoute();
const router = useRouter();

const isSortingSubs = useSortingMode();
const showDeleteSubsModal = ref(false);
const showBatchDeleteModal = ref(false);
const batchDeleteIds = ref<string[]>([]);
const showBatchTagModal = ref(false);
const batchTagIds = ref<string[]>([]);
const showTagManagementModal = ref(false);

const {
  subscriptions,
  subscriptionTags,
  activeTagFilters,
  setTagFilters,
  renameSubscriptionTag,
  deleteSubscriptionTag,
  reorderSubscriptionTags,
  filteredSubscriptions,
  searchQuery: subscriptionSearchQuery,
  subscriptionsCurrentPage,
  subscriptionsPerPage,
  changeSubscriptionsPage,
  toggleSubscription,
  addSubscription,
  updateSubscription,
  deleteSubscription,
  deleteAllSubscriptions,
  batchUpdateSubscriptionTags,
  batchRenameSubscriptions,
  batchDeleteSubscriptions,
  addSubscriptionsFromBulk,
  handleUpdateNodeCount,
  batchUpdateAllSubscriptions,
  reorderSubscriptions,
  isRefreshing,
  refreshError,
  lastRefreshAt,
} = useSubscriptions();

const {
  showModal: showSubModal,
  isNew: isNewSubscription,
  editingSubscription,
  conflictState: subscriptionConflict,
  openAdd: handleAddSubscription,
  openEdit: handleEditSubscription,
  isSaving: isSavingSub,
  handleSave: handleSaveSubscription,
  reloadFromConflict: reloadSubscriptionConflict,
  forceSaveFromConflict: forceSaveSubscriptionConflict,
} = useSubscriptionForms({ addSubscription, updateSubscription });

const { showModal: showBulkImportModal, handleSubscriptionBulkImport } = useSubscriptionBulkImport({
  addSubscriptionsFromBulk,
  updateSubscription,
});

const openBulkImportModal = () => {
  showBulkImportModal.value = true;
};

const handleDeleteSubscriptionWithCleanup = (subId: string) => {
  deleteSubscription(subId);
};

const handleToggleSubscription = ({ id, enabled }: { id: string; enabled: boolean }) => {
  void toggleSubscription(id, enabled);
};

const handleDeleteAllSubscriptionsWithCleanup = () => {
  deleteAllSubscriptions();
  showDeleteSubsModal.value = false;
};

const handleOpenBatchTagModal = (ids: string[]) => {
  batchTagIds.value = ids;
  showBatchTagModal.value = true;
};

const handleBatchTagConfirm = (payload: { tags: string[]; mode: TagBatchMode }) => {
  batchUpdateSubscriptionTags(batchTagIds.value, payload);
  batchTagIds.value = [];
};

const handleBatchDeleteRequest = (ids: string[]) => {
  if (ids && ids.length > 0) {
    batchDeleteIds.value = ids;
    showBatchDeleteModal.value = true;
  }
};

const confirmBatchDelete = () => {
  batchDeleteSubscriptions(batchDeleteIds.value);
  batchDeleteIds.value = [];
  showBatchDeleteModal.value = false;
};

const NodePreviewModal = defineAsyncComponent(loadNodePreviewModal);
const showNodePreviewModal = ref(false);
const previewSubscriptionId = ref<string | null>(null);
const previewSubscriptionName = ref('');
const previewSubscriptionUrl = ref('');

const handleTagRename = async (oldName: string, newName: string) => {
  const ok = await renameSubscriptionTag(oldName, newName);
  if (ok) {
    showToast(t('tags.tagRenamed', { oldName, newName }), 'success');
  }
};

const handleTagDelete = async (tagName: string) => {
  const ok = await deleteSubscriptionTag(tagName);
  if (ok) {
    showToast(t('tags.tagDeleted', { name: tagName }), 'success');
  }
};

const handleTagReorder = (newOrder: string[]) => {
  reorderSubscriptionTags(newOrder);
};

const handleApplyDetectedName = async (subscriptionId: string | undefined, name: string) => {
  if (!subscriptionId) return;
  const target = String(name || '').trim();
  if (!target) return;
  const targetSub = subscriptions.value.find((s) => s.id === subscriptionId);
  if (!targetSub) return;
  const res = await dataStore.patchSubscription(subscriptionId, { name: target });
  if (res.ok) {
    const domain = inferAirportRootDomain(targetSub.url);
    if (domain) rememberDomainName(domain, target);
    showToast(t('subscriptions.nameApplied', { name: target }), 'success');
  }
};

const handlePreviewSubscription = (subscriptionId: string) => {
  const subscription = subscriptions.value.find((s) => s.id === subscriptionId);
  if (subscription) {
    previewSubscriptionId.value = subscriptionId;
    previewSubscriptionName.value = subscription.name || t('subscriptions.unnamed');
    previewSubscriptionUrl.value = subscription.url;
    showNodePreviewModal.value = true;
  }
};

const ImportModal = defineAsyncComponent(loadImportModal);

const QRCodeModal = defineAsyncComponent(loadQRCodeModal);
const showQRCodeModal = ref(false);
const qrCodeUrl = ref('');
const qrCodeTitle = ref('');

const handleQRCode = (id: string) => {
  const sub = subscriptions.value.find((s) => s.id === id);
  if (sub) {
    qrCodeUrl.value = sub.url;
    qrCodeTitle.value = sub.name || t('subscriptions.qrCodeTitle');
    showQRCodeModal.value = true;
  }
};

const lazyModals = useLazyModals({
  tagManagement: showTagManagementModal,
  bulkImport: showBulkImportModal,
  nodePreview: showNodePreviewModal,
  qr: showQRCodeModal,
  subEdit: showSubModal,
  batchTag: showBatchTagModal,
});

const activeStatusFilter = ref('');
const STATUS_FILTER_LABEL_KEYS: Record<string, string> = {
  disabled: 'subscriptions.filterStatusDisabled',
  error: 'subscriptions.filterStatusError',
  expired: 'subscriptions.filterStatusExpired',
  'low-traffic': 'subscriptions.filterStatusLowTraffic',
  'zero-nodes': 'subscriptions.filterStatusZeroNodes',
};

const statusFilterLabel = computed(() => {
  const key = STATUS_FILTER_LABEL_KEYS[activeStatusFilter.value];
  return key ? t(key) : '';
});

const statusFilteredSubscriptions = computed(() => {
  if (!activeStatusFilter.value) return subscriptions.value;
  return subscriptions.value.filter((sub) => matchesSubscriptionStatus(sub, activeStatusFilter.value));
});

function applyStatusFromQuery() {
  activeStatusFilter.value = resolveSubscriptionStatusFilter(route.query?.status) || '';
}

const clearStatusFilter = () => {
  activeStatusFilter.value = '';
  if (route.query?.status) {
    const nextQuery = { ...route.query };
    delete nextQuery.status;
    router.replace({ query: nextQuery });
  }
};

let cancelModalPrefetch = () => {};

onMounted(() => {
  applyStatusFromQuery();
  cancelModalPrefetch = scheduleIdlePrefetch([
    loadImportModal,
    loadQRCodeModal,
    loadTagManagementModal,
    loadNodePreviewModal,
    loadSubscriptionEditModal,
    loadBatchTagModal,
  ]);
});

onUnmounted(() => {
  cancelModalPrefetch();
});
watch(() => route.query.status, applyStatusFromQuery);

const visibleSubscriptions = computed(() =>
  activeStatusFilter.value ? statusFilteredSubscriptions.value : subscriptions.value,
);
</script>

<template>
  <div class="w-full">
    <SubscriptionPanel
      :active-tag-filters="activeTagFilters"
      :current-page="subscriptionsCurrentPage"
      :filtered-count="activeStatusFilter ? undefined : filteredSubscriptions.length"
      :is-refreshing="isRefreshing"
      :is-sorting="isSortingSubs"
      :items-per-page="subscriptionsPerPage"
      :last-refresh-at="lastRefreshAt"
      :refresh-error="refreshError"
      :search-query="subscriptionSearchQuery"
      :status-filter="activeStatusFilter"
      :status-filter-label="statusFilterLabel"
      :subscriptions="visibleSubscriptions"
      :tags="subscriptionTags"
      searchable
      @add="handleAddSubscription"
      @applyDetectedName="handleApplyDetectedName"
      @delete="handleDeleteSubscriptionWithCleanup"
      @edit="(id) => handleEditSubscription(subscriptions.find((s) => s.id === id))"
      @import="openBulkImportModal"
      @preview="handlePreviewSubscription"
      @qrcode="handleQRCode"
      @reorder="reorderSubscriptions"
      @toggle="handleToggleSubscription"
      @change-page="changeSubscriptionsPage"
      @update:items-per-page="(val) => (subscriptionsPerPage = val)"
      @clear-status-filter="clearStatusFilter"
      @set-tag-filters="setTagFilters"
      @manage-tags="showTagManagementModal = true"
      @update-node-count="handleUpdateNodeCount"
      @refresh-all="batchUpdateAllSubscriptions"
      @toggle-sort="isSortingSubs = !isSortingSubs"
      @delete-all="showDeleteSubsModal = true"
      @update-search="subscriptionSearchQuery = $event"
      @open-batch-tag-modal="handleOpenBatchTagModal"
      @batch-rename-subscriptions="batchRenameSubscriptions"
      @batch-delete-subscriptions="handleBatchDeleteRequest"
    />

    <BatchTagModal
      v-if="lazyModals.batchTag"
      v-model:show="showBatchTagModal"
      :tags="subscriptionTags"
      @confirm="handleBatchTagConfirm"
    />

    <Dialog v-model:open="showBatchDeleteModal">
      <DialogContent :aria-describedby="undefined" size="sm">
        <DialogHeader>
          <DialogTitle class="text-lg font-bold text-red-500">
            {{ t('subscriptions.batchDeleteConfirmTitle') }}
          </DialogTitle>
        </DialogHeader>
        <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
          <p class="text-sm text-fg-muted">
            {{ t('subscriptions.batchDeleteConfirmBody', { count: batchDeleteIds.length }) }}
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

    <TagManagementModal
      v-if="lazyModals.tagManagement"
      v-model:show="showTagManagementModal"
      :tags="subscriptionTags"
      @delete="handleTagDelete"
      @rename="handleTagRename"
      @reorder="handleTagReorder"
    />

    <SubscriptionEditModal
      v-if="lazyModals.subEdit"
      v-model:editing-subscription="editingSubscription"
      v-model:show="showSubModal"
      :conflict="subscriptionConflict"
      :is-new="isNewSubscription"
      :is-saving="isSavingSub"
      @confirm="handleSaveSubscription"
      @force-save-conflict="forceSaveSubscriptionConflict"
      @reload-conflict="reloadSubscriptionConflict"
    />

    <Dialog v-model:open="showDeleteSubsModal">
      <DialogContent :aria-describedby="undefined" size="sm">
        <DialogHeader>
          <DialogTitle class="text-lg font-bold text-red-500">
            {{ t('subscriptions.deleteAllConfirmTitle') }}
          </DialogTitle>
        </DialogHeader>
        <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
          <p class="text-sm text-fg-subtle">
            {{ t('subscriptions.deleteAllConfirmBody') }}
          </p>
        </div>
        <DialogFooter>
          <Button type="button" variant="secondary" @click="showDeleteSubsModal = false">
            {{ t('actions.cancel') }}
          </Button>
          <Button
            type="button"
            variant="primary"
            @click="
              async () => {
                await handleDeleteAllSubscriptionsWithCleanup();
                showDeleteSubsModal = false;
              }
            "
          >
            {{ t('actions.confirm') }}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>

    <ImportModal
      v-if="lazyModals.bulkImport"
      :show="showBulkImportModal"
      mode="subscriptions"
      @import="(txt, tags) => handleSubscriptionBulkImport(txt, tags)"
      @update:show="showBulkImportModal = $event"
    />

    <NodePreviewModal
      v-if="lazyModals.nodePreview"
      :profile-id="null"
      :profile-name="''"
      :show="showNodePreviewModal"
      :subscription-id="previewSubscriptionId"
      :subscription-name="previewSubscriptionName"
      :subscription-url="previewSubscriptionUrl"
      @update:show="showNodePreviewModal = $event"
    />

    <QRCodeModal v-if="lazyModals.qr" v-model:show="showQRCodeModal" :title="qrCodeTitle" :url="qrCodeUrl" />
  </div>
</template>

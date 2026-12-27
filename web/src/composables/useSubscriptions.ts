import { computed, ref, type Ref } from 'vue';
import { storeToRefs } from 'pinia';
import type { MutationResult, RecordPatchOptions, ResourceRenameUpdate } from '@/stores/data-store/types.js';
import { useDataStore } from '@/stores/useDataStore.js';
import { useToastStore } from '@/stores/useToastStore.js';
import type { StoreResourceItem } from '@/queries/useAppDataQueries.js';
import { useResourceTags } from '@/composables/useResourceTags.js';
import { useSubscriptionRefresh } from '@/composables/subscriptions/useSubscriptionRefresh.js';
import { confirmAction } from '@/composables/useConfirm.js';
import { t } from '@/i18n/index.js';
import {
  isLocalSubscriptionItem,
  isRemoteSubscriptionItem,
  isSubscriptionRecordItem,
} from '@/core/utils/url-validators.js';
import { matchesSubscriptionStatus } from '@/utils/dashboard-deeplink.js';
import { useListPagination } from '@/composables/useListPagination.js';
import { filterSubscriptions } from '@/utils/subscription-filter.js';
import { applyItemTags, getItemTags } from '@/utils/tags.js';

export function useSubscriptions(options: { statusFilter?: Ref<string> } = {}) {
  const { showToast } = useToastStore();
  const dataStore = useDataStore();
  const { subscriptions: allSubscriptions } = storeToRefs(dataStore);

  const {
    updatingSubscriptionIds,
    refreshError,
    lastRefreshAt,
    isRefreshing,
    handleUpdateNodeCount,
    batchUpdateAllSubscriptions,
  } = useSubscriptionRefresh({
    getSubscriptions: () => subscriptions.value,
    applyRuntimeUpdate: (id, patch) => dataStore.applySubscriptionRuntimeUpdate(id, patch),
    applyRuntimeUpdatesBatch:
      typeof dataStore.applySubscriptionRuntimeUpdatesBatch === 'function'
        ? (patches) => dataStore.applySubscriptionRuntimeUpdatesBatch(patches)
        : undefined,
    showToast,
  });

  const subscriptions = computed<StoreResourceItem[]>(() => {
    const active = updatingSubscriptionIds.value;
    return (allSubscriptions.value || [])
      .filter((sub) => isSubscriptionRecordItem(sub))
      .map((sub) => {
        const updating = active.has(sub.id);
        return sub.isUpdating === updating ? sub : { ...sub, isUpdating: updating };
      });
  });

  const searchQuery = ref('');

  const {
    activeTagFilters,
    tags: subscriptionTags,
    setTagFilters,
    renameTag: renameSubscriptionTag,
    deleteTag: deleteSubscriptionTag,
    reorderTags: reorderSubscriptionTags,
    batchUpdateTags: batchUpdateSubscriptionTags,
  } = useResourceTags({
    items: subscriptions,
    tagOrderKey: 'subscriptionTagOrder',
    batchUpdateTagsRecord: (updates) => dataStore.batchUpdateSubscriptionTagsRecord(updates),
    batchTagsUpdatedKey: 'subscriptions.batchTagsUpdated',
  });

  const filteredSubscriptions = computed<StoreResourceItem[]>(() => {
    const base = options.statusFilter?.value
      ? subscriptions.value.filter((sub) => matchesSubscriptionStatus(sub, options.statusFilter!.value))
      : subscriptions.value;
    return filterSubscriptions(base, searchQuery.value, activeTagFilters.value);
  });

  const {
    currentPage: subscriptionsCurrentPage,
    itemsPerPage: subscriptionsPerPage,
    totalPages: subscriptionsTotalPages,
    paginatedItems: paginatedSubscriptions,
    changePage: changeSubscriptionsPage,
  } = useListPagination(filteredSubscriptions, {
    storageKey: 'subscriptionsPPS',
    resetDeps: options.statusFilter
      ? [searchQuery, activeTagFilters, options.statusFilter]
      : [searchQuery, activeTagFilters],
  });

  const enabledSubscriptions = computed(() => subscriptions.value.filter((s) => s.enabled));

  const totalRemainingTraffic = computed(() => {
    const REASONABLE_TRAFFIC_LIMIT_BYTES = 10 * 1024 * 1024 * 1024 * 1024 * 1024;
    return subscriptions.value.reduce((acc, sub) => {
      if (sub.excludeTraffic) return acc;
      if (
        sub.enabled &&
        sub.userInfo &&
        typeof sub.userInfo.total === 'number' &&
        sub.userInfo.total > 0 &&
        sub.userInfo.total < REASONABLE_TRAFFIC_LIMIT_BYTES
      ) {
        const used = (sub.userInfo.upload || 0) + (sub.userInfo.download || 0);
        const remaining = sub.userInfo.total - used;
        return acc + Math.max(0, remaining);
      }
      return acc;
    }, 0);
  });

  async function toggleSubscription(id: string, enabled: boolean): Promise<MutationResult<StoreResourceItem>> {
    return await dataStore.patchSubscription(id, { enabled });
  }

  async function addSubscription(
    sub: StoreResourceItem,
    options: { skipInitialFetch?: boolean } = {},
  ): Promise<MutationResult<StoreResourceItem>> {
    const normalized = applyItemTags(sub, sub.tags);
    const res = await dataStore.createSubscription(normalized);
    if (res.ok && res.data?.id && !options.skipInitialFetch) {
      void handleUpdateNodeCount(res.data.id);
    }
    return res;
  }

  async function updateSubscription(
    updatedSub: StoreResourceItem,
    options: RecordPatchOptions & { skipInitialFetch?: boolean } = {},
  ): Promise<MutationResult<StoreResourceItem>> {
    const { skipInitialFetch, ...recordOptions } = options;
    const originalSub = subscriptions.value.find((s) => s.id === updatedSub.id);
    const isLocal = isLocalSubscriptionItem(updatedSub);
    const urlChanged = Boolean(!isLocal && originalSub && originalSub.url !== updatedSub.url);
    const rawTags = updatedSub.tags !== undefined ? updatedSub.tags : getItemTags(updatedSub);
    const normalized = applyItemTags(updatedSub, rawTags);
    const res = await dataStore.updateSubscriptionRecord(normalized.id, normalized, recordOptions);
    if (res.ok && urlChanged) {
      dataStore.applySubscriptionRuntimeUpdate(normalized.id, { nodeCount: 0 });
      if (!skipInitialFetch) {
        void handleUpdateNodeCount(normalized.id);
      }
    }
    return res;
  }

  async function deleteSubscription(subId: string) {
    const target = subscriptions.value.find((s) => s.id === subId);
    const displayName = target?.name?.trim() || t('subscriptions.unnamed');
    const confirmed = await confirmAction({
      title: t('subscriptions.deleteConfirmTitle'),
      message: t('subscriptions.deleteConfirmBody', { name: displayName }),
      confirmText: t('actions.delete'),
      variant: 'danger',
    });
    if (!confirmed) return null;
    return await dataStore.deleteSubscriptionRecord(subId);
  }

  async function batchRenameSubscriptions(
    updates: ResourceRenameUpdate[],
    options: { silent?: boolean } = {},
  ): Promise<MutationResult<StoreResourceItem[]>> {
    if (!Array.isArray(updates) || updates.length === 0) {
      return { ok: true, data: [] };
    }
    const res = await dataStore.batchRenameSubscriptionsRecord(updates, options);
    if (res.ok && !options.silent) {
      showToast(t('subscriptions.batchRenamed', { count: updates.length }), 'success');
    }
    return res;
  }

  async function batchDeleteSubscriptions(subIds: string[]) {
    if (!subIds || subIds.length === 0) {
      return { ok: true, data: { deletedIds: [], updatedProfiles: [] } };
    }

    const res = await dataStore.batchDeleteSubscriptionsRecord({ ids: subIds });
    if (res.ok) {
      showToast(t('subscriptions.deletedCount', { count: subIds.length }), 'success');
    }
    return res;
  }

  async function deleteAllSubscriptions() {
    const idsToRemove = subscriptions.value.map((s) => s.id);

    if (idsToRemove.length === 0) {
      showToast(t('subscriptions.noSubscriptionsToDelete'), 'info');
      return { ok: true, data: { deletedIds: [], updatedProfiles: [] } };
    }

    const res = await dataStore.batchDeleteSubscriptionsRecord({ all: true });
    if (res.ok) {
      showToast(t('subscriptions.clearedCount', { count: idsToRemove.length }), 'success');
    }
    return res;
  }

  async function addSubscriptionsFromBulk(subs: StoreResourceItem[]): Promise<MutationResult<StoreResourceItem[]>> {
    const prepared = subs.map((raw) => applyItemTags(raw, raw.tags));
    const createRes = await dataStore.createSubscriptionsBatch(prepared);
    if (!createRes.ok) {
      return createRes;
    }

    const createdList = createRes.data || prepared;
    const subsToUpdate = createdList.filter((sub) => isRemoteSubscriptionItem(sub));

    if (subsToUpdate.length > 0) {
      showToast(t('subscriptions.batchUpdating', { count: subsToUpdate.length }), 'info');

      const updatePromises = subsToUpdate.map((sub) => handleUpdateNodeCount(sub.id));
      const results = await Promise.allSettled(updatePromises);
      const failedCount = results.filter((result) => result.status === 'rejected' || result.value === false).length;
      if (failedCount > 0) {
        showToast(
          t('subscriptions.bulkUpdatePartial', {
            failed: failedCount,
            total: subsToUpdate.length,
          }),
          'warning',
        );
      } else {
        showToast(t('subscriptions.bulkImportUpdateDone'), 'success');
      }
    } else {
      showToast(t('subscriptions.bulkImportDone'), 'success');
    }

    return createRes;
  }

  async function reorderSubscriptions(newOrder: StoreResourceItem[]): Promise<MutationResult<StoreResourceItem[]>> {
    const currentSubs = subscriptions.value;
    const reorderedVisible = [...(newOrder || [])];
    const newOrderIds = new Set(reorderedVisible.map((s) => s.id));
    const orderedSubs =
      newOrderIds.size > 0 && newOrderIds.size < currentSubs.length
        ? currentSubs.map((sub) => (newOrderIds.has(sub.id) ? (reorderedVisible.shift() ?? sub) : sub))
        : reorderedVisible;

    const currentManualNodes = (allSubscriptions.value || []).filter((item) => !isRemoteSubscriptionItem(item));
    const mergedList = [...orderedSubs, ...currentManualNodes];
    return await dataStore.reorderSubscriptionsRecord(
      orderedSubs.map((s) => s.id),
      mergedList,
    );
  }

  return {
    subscriptions,
    subscriptionTags,
    activeTagFilters,
    setTagFilters,
    renameSubscriptionTag,
    deleteSubscriptionTag,
    reorderSubscriptionTags,
    searchQuery,
    filteredSubscriptions,
    filteredCount: computed(() => filteredSubscriptions.value.length),
    subscriptionsCurrentPage,
    subscriptionsPerPage,
    subscriptionsTotalPages,
    paginatedSubscriptions,
    changeSubscriptionsPage,
    isRefreshing,
    refreshError,
    lastRefreshAt,
    totalRemainingTraffic,
    enabledSubscriptionsCount: computed(() => enabledSubscriptions.value.length),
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
  };
}

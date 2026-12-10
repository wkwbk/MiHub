import { computed, getCurrentInstance, onUnmounted, ref } from 'vue';
import { storeToRefs } from 'pinia';
import {
  type MutationResult,
  type RecordPatchOptions,
  type ResourceRenameUpdate,
  type SubscriptionRuntimePatch,
  useDataStore,
} from '@/stores/useDataStore.js';
import { useToastStore } from '@/stores/useToastStore.js';
import type { StoreResourceItem } from '@/queries/useAppDataQueries.js';
import type { TagBatchMode, TagBatchUpdatePayload } from '@/composables/useManualNodes.js';
import { batchUpdateNodes, fetchNodeCount } from '@/lib/api.js';
import { handleError } from '@/utils/error-handler.js';
import { TIMING } from '@/constants/timing.js';
import { confirmAction } from '@/composables/useConfirm.js';
import { t } from '@/i18n/index.js';
import { isAutoUpdateEnabled } from '@/core/domain/auto-update.js';
import { isRemoteSubscriptionItem } from '@/core/utils/url-validators.js';
import { useListPagination } from '@/composables/useListPagination.js';
import { filterSubscriptions } from '@/utils/subscription-filter.js';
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
} from '@/utils/tags.js';

interface NodeCountPayload {
  count?: number;
  userInfo?: StoreResourceItem['userInfo'];
  detectedName?: string;
  lastUpdate?: string | null;
  nodeCacheUpdatedAt?: string | null;
  nodeCacheCount?: number | null;
  protectiveCache?: boolean;
}

interface FetchNodeCountResult {
  success: boolean;
  data?: NodeCountPayload;
  error?: string;
  errorType?: string;
  status?: number | null;
}

interface BatchUpdateResultItem {
  subscriptionId?: string;
  success?: boolean;
  protectiveCache?: boolean;
  nodeCount?: number;
  userInfo?: StoreResourceItem['userInfo'];
  lastUpdated?: string | null;
  nodeCacheUpdatedAt?: string | null;
  nodeCacheCount?: number | null;
  error?: string;
}

interface BatchUpdateResponseShape {
  success?: boolean;
  results?: BatchUpdateResultItem[];
  error?: string;
  message?: string;
}

export function useSubscriptions() {
  const { showToast } = useToastStore();
  const dataStore = useDataStore();
  const { subscriptions: allSubscriptions } = storeToRefs(dataStore);

  const updatingSubscriptionIds = ref<Set<string>>(new Set());

  const isSubUpdating = (id: string): boolean => updatingSubscriptionIds.value.has(id);

  const setSubUpdating = (ids: string | string[], updating: boolean): void => {
    const idList = Array.isArray(ids) ? ids : [ids];
    const next = new Set(updatingSubscriptionIds.value);
    let changed = false;
    for (const id of idList) {
      if (!id) continue;
      if (updating) {
        if (!next.has(id)) {
          next.add(id);
          changed = true;
        }
      } else if (next.delete(id)) {
        changed = true;
      }
    }
    if (changed) {
      updatingSubscriptionIds.value = next;
    }
  };

  const subscriptions = computed<StoreResourceItem[]>(() => {
    const active = updatingSubscriptionIds.value;
    return (allSubscriptions.value || [])
      .filter((sub) => isRemoteSubscriptionItem(sub))
      .map((sub) => {
        const updating = active.has(sub.id);
        return sub.isUpdating === updating ? sub : { ...sub, isUpdating: updating };
      });
  });

  const searchQuery = ref('');
  const activeTagFilters = ref<string[]>([]);
  const refreshError = ref(false);
  const lastRefreshAt = ref<string | null>(null);
  const isRefreshing = ref(false);

  const getSubscriptionTagOrder = (): string[] => dataStore.settings?.subscriptionTagOrder || [];
  const setSubscriptionTagOrder = (nextOrder: string[]): void => {
    if (dataStore.settings && typeof dataStore.settings === 'object') {
      dataStore.settings.subscriptionTagOrder = nextOrder;
    }
    if (typeof dataStore.saveSettings === 'function') {
      dataStore
        .saveSettings({ subscriptionTagOrder: nextOrder }, { silent: true, preferencesOnly: true })
        .catch(() => {});
    }
  };

  const subscriptionTags = computed<string[]>(() => {
    return collectTags(subscriptions.value, getSubscriptionTagOrder());
  });

  function setTagFilters(filters: unknown): void {
    activeTagFilters.value = normalizeActiveTagFilters(filters);
  }

  async function renameSubscriptionTag(oldName: string, newName: string): Promise<boolean> {
    const normalizedOld = normalizeTagName(oldName);
    const normalizedNew = normalizeTagName(newName);
    if (!normalizedOld || !normalizedNew || normalizedOld === normalizedNew) return false;

    const updates: Array<{ id: string; tags: string[] }> = [];
    subscriptions.value.forEach((sub) => {
      const { nextTags, changed: itemChanged } = renameTagInList(getItemTags(sub), normalizedOld, normalizedNew);
      if (itemChanged) {
        updates.push({ id: sub.id, tags: nextTags });
      }
    });

    if (updates.length > 0) {
      const res = await dataStore.batchUpdateSubscriptionTagsRecord(updates);
      if (!res.ok) return false;
    }

    const customOrder = getSubscriptionTagOrder();
    if (customOrder.includes(normalizedOld)) {
      const nextOrder = normalizeTagList(customOrder.map((tag) => (tag === normalizedOld ? normalizedNew : tag)));
      setSubscriptionTagOrder(nextOrder);
    }

    if (activeTagFilters.value.includes(normalizedOld)) {
      activeTagFilters.value = normalizeTagList(
        activeTagFilters.value.map((tag) => (tag === normalizedOld ? normalizedNew : tag)),
      );
    }
    return true;
  }

  async function deleteSubscriptionTag(tagName: string): Promise<boolean> {
    const normalized = normalizeTagName(tagName);
    if (!normalized) return false;

    const updates: Array<{ id: string; tags: string[] }> = [];
    subscriptions.value.forEach((sub) => {
      const { nextTags, changed: itemChanged } = removeTagFromList(getItemTags(sub), normalized);
      if (itemChanged) {
        updates.push({ id: sub.id, tags: nextTags });
      }
    });

    if (updates.length > 0) {
      const res = await dataStore.batchUpdateSubscriptionTagsRecord(updates);
      if (!res.ok) return false;
    }

    const customOrder = getSubscriptionTagOrder();
    const nextOrder = customOrder.filter((tag) => tag !== normalized);
    if (nextOrder.length !== customOrder.length) {
      setSubscriptionTagOrder(nextOrder);
    }

    if (activeTagFilters.value.includes(normalized)) {
      activeTagFilters.value = activeTagFilters.value.filter((tag) => tag !== normalized);
    }
    return true;
  }

  function reorderSubscriptionTags(newOrder: string[]): void {
    setSubscriptionTagOrder(normalizeTagList(newOrder));
  }

  const filteredSubscriptions = computed<StoreResourceItem[]>(() => {
    return filterSubscriptions(subscriptions.value, searchQuery.value, activeTagFilters.value);
  });

  const {
    currentPage: subscriptionsCurrentPage,
    itemsPerPage: subscriptionsPerPage,
    totalPages: subscriptionsTotalPages,
    paginatedItems: paginatedSubscriptions,
    changePage: changeSubscriptionsPage,
  } = useListPagination(filteredSubscriptions, {
    storageKey: 'subscriptionsPPS',
    resetDeps: [searchQuery, activeTagFilters],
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

  const activeUpdateControllers = new Map<string, AbortController>();
  const activeUpdateTimers = new Map<string, ReturnType<typeof setTimeout>>();

  const clearPendingSubUpdate = (subId: string, controller?: AbortController): void => {
    const active = activeUpdateControllers.get(subId);
    if (controller && active && active !== controller) {
      return;
    }
    const timer = activeUpdateTimers.get(subId);
    if (timer !== undefined) {
      clearTimeout(timer);
      activeUpdateTimers.delete(subId);
    }
    if (!controller || active === controller) {
      activeUpdateControllers.delete(subId);
    }
  };

  if (getCurrentInstance()) {
    onUnmounted(() => {
      for (const timer of activeUpdateTimers.values()) {
        clearTimeout(timer);
      }
      activeUpdateTimers.clear();
      for (const controller of activeUpdateControllers.values()) {
        controller.abort();
      }
      activeUpdateControllers.clear();
    });
  }

  async function handleUpdateNodeCount(subId: string, isInitialLoad = false): Promise<boolean> {
    const subToUpdate = subscriptions.value.find((s) => s.id === subId);
    if (!subToUpdate) return false;
    if (!isRemoteSubscriptionItem(subToUpdate)) return false;
    if (!isInitialLoad && isSubUpdating(subId)) return false;

    const controller = new AbortController();
    let timedOut = false;
    activeUpdateControllers.set(subId, controller);

    if (!isInitialLoad) {
      setSubUpdating(subId, true);
    }

    const timeoutId = setTimeout(() => {
      if (activeUpdateControllers.get(subId) !== controller) return;
      timedOut = true;
      controller.abort();
      clearPendingSubUpdate(subId, controller);
      if (isSubUpdating(subId)) {
        const currentSub = subscriptions.value.find((s) => s.id === subId) || subToUpdate;
        console.warn(`[handleUpdateNodeCount] Timeout protection triggered for ${currentSub.name}`);
        setSubUpdating(subId, false);
        if (!isInitialLoad) {
          showToast(
            t('subscriptions.updateTimeoutReset', {
              name: currentSub.name || t('subscriptions.fallbackName'),
            }),
            'warning',
          );
        }
      }
    }, TIMING.REQUEST_TIMEOUT_MS);
    activeUpdateTimers.set(subId, timeoutId);

    try {
      const result = (await fetchNodeCount(
        subToUpdate.url,
        subToUpdate.fetchProxy,
        Boolean(subToUpdate.plusAsSpace),
        subToUpdate.customUserAgent,
        {
          subscriptionId: subToUpdate.id,
          persist: true,
          signal: controller.signal,
          timeoutMs: TIMING.REQUEST_TIMEOUT_MS,
          ...(subToUpdate.customHeaders && Object.keys(subToUpdate.customHeaders).length > 0
            ? { customHeaders: subToUpdate.customHeaders }
            : {}),
        },
      )) as FetchNodeCountResult;

      clearPendingSubUpdate(subId, controller);
      if (timedOut) {
        return false;
      }

      if (!result.success) {
        const subscriptionName = subToUpdate.name || t('subscriptions.fallbackName');
        const failureData =
          result.data && typeof result.data === 'object' ? (result.data as Record<string, unknown>) : null;
        const usedProtectiveCache = failureData?.protectiveCache === true;

        if (usedProtectiveCache) {
          const fallbackMessage = t('subscriptions.updateFailedUsingCache', {
            name: subscriptionName,
            message: result.error || t('subscriptions.unknownError'),
          });
          if (!isInitialLoad) showToast(fallbackMessage, 'warning');
        } else {
          let userMessage = t('subscriptions.updateFailed', { name: subscriptionName });

          switch (result.errorType) {
            case 'timeout':
              userMessage = t('subscriptions.updateTimeoutRetry', {
                name: subscriptionName,
              });
              break;
            case 'network':
              userMessage = t('subscriptions.networkFailed', { name: subscriptionName });
              break;
            case 'server':
              userMessage = t('subscriptions.serverError', { name: subscriptionName });
              break;
            default:
              userMessage = t('subscriptions.updateFailedWithMessage', {
                name: subscriptionName,
                message: result.error || t('subscriptions.unknownError'),
              });
          }

          if (result.errorType === 'server' && (result.error || result.status)) {
            userMessage = t('subscriptions.updateFailedWithMessage', {
              name: subscriptionName,
              message: result.error || `HTTP ${result.status}`,
            });
          }

          if (!isInitialLoad) showToast(userMessage, 'error');
        }
        console.error(`[handleUpdateNodeCount] Failed for ${subToUpdate.name}:`, result.error);

        const failurePatch: SubscriptionRuntimePatch = {
          lastError: result.error,
          ...(subToUpdate.enableNodeCache !== true ? { nodeCount: 0, userInfo: null } : {}),
        };
        if (failureData) {
          if (typeof failureData.lastUpdate === 'string' && failureData.lastUpdate) {
            failurePatch.lastUpdate = failureData.lastUpdate;
          }
          if (failureData.nodeCacheUpdatedAt !== undefined) {
            failurePatch.nodeCacheUpdatedAt = failureData.nodeCacheUpdatedAt as string | null;
          }
          if (failureData.nodeCacheCount !== undefined) {
            failurePatch.nodeCacheCount = failureData.nodeCacheCount as number | null;
          }
        }
        dataStore.applySubscriptionRuntimeUpdate(subToUpdate.id, failurePatch);
        return false;
      }

      const data = result.data || {};
      const nextCount = data.count || 0;
      const shouldPreserveCached =
        subToUpdate.enableNodeCache === true && nextCount <= 0 && (subToUpdate.nodeCount ?? 0) > 0;
      dataStore.applySubscriptionRuntimeUpdate(subToUpdate.id, {
        ...(shouldPreserveCached
          ? {}
          : {
              nodeCount: nextCount,
              userInfo: data.userInfo || null,
              ...(typeof data.detectedName === 'string' && data.detectedName
                ? { detectedName: data.detectedName }
                : {}),
            }),
        lastUpdate: data.lastUpdate || new Date().toISOString(),
        lastError: null,
        ...(data.nodeCacheUpdatedAt !== undefined ? { nodeCacheUpdatedAt: data.nodeCacheUpdatedAt } : {}),
        ...(data.nodeCacheCount !== undefined ? { nodeCacheCount: data.nodeCacheCount } : {}),
      });

      if (!isInitialLoad) {
        showToast(
          t('subscriptions.updateSuccess', {
            name: subToUpdate.name || t('subscriptions.fallbackName'),
          }),
          'success',
        );
      }
      return true;
    } catch (error: unknown) {
      clearPendingSubUpdate(subId, controller);
      if (timedOut || controller.signal.aborted) {
        return false;
      }

      handleError(error, 'Subscription Update Error', {
        subscriptionName: subToUpdate.name,
        subscriptionId: subId,
        isInitialLoad,
      });

      const errorMessage = t('subscriptions.updateUnexpectedError', {
        name: subToUpdate.name || t('subscriptions.fallbackName'),
      });
      if (!isInitialLoad) {
        showToast(errorMessage, 'error');
      }
      return false;
    } finally {
      const isCurrent = activeUpdateControllers.get(subId) === controller || !activeUpdateControllers.has(subId);
      clearPendingSubUpdate(subId, controller);
      if (!isInitialLoad && isCurrent) {
        setSubUpdating(subId, false);
      }
    }
  }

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
    const urlChanged = Boolean(originalSub && originalSub.url !== updatedSub.url);
    const rawTags = updatedSub.tags !== undefined ? updatedSub.tags : getItemTags(updatedSub);
    const normalized = applyItemTags(updatedSub, rawTags);
    const {
      id: _id,
      sortIndex: _sortIndex,
      configVersion: _configVersion,
      version: _version,
      createdAt: _createdAt,
      updatedAt: _updatedAt,
      isUpdating: _isUpdating,
      nodeCount: _nodeCount,
      lastGoodNodeCount: _lastGood,
      userInfo: _userInfo,
      detectedName: _detectedName,
      lastError: _lastError,
      lastUpdate: _lastUpdate,
      ...patchFields
    } = normalized;

    const res = await dataStore.updateSubscriptionRecord(normalized.id, patchFields, recordOptions);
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

  async function batchUpdateSubscriptionTags(
    subIds: string[],
    payload: TagBatchUpdatePayload,
  ): Promise<MutationResult<StoreResourceItem[]>> {
    if (!subIds || subIds.length === 0) {
      return { ok: true, data: [] };
    }

    let mode: TagBatchMode = 'replace';
    let inputTags: unknown = payload;
    if (payload && typeof payload === 'object' && !Array.isArray(payload)) {
      mode = payload.mode || 'append';
      inputTags = payload.tags;
    }

    const idsSet = new Set(subIds);
    const updates = subscriptions.value
      .filter((s) => idsSet.has(s.id))
      .map((s) => {
        const { nextTags, changed } = computeBatchUpdatedTags(getItemTags(s), inputTags, mode);
        if (!changed) return null;
        return { id: s.id, tags: nextTags };
      })
      .filter((item): item is { id: string; tags: string[] } => item !== null);

    if (updates.length === 0) {
      return { ok: true, data: [] };
    }

    const res = await dataStore.batchUpdateSubscriptionTagsRecord(updates);
    if (res.ok) {
      showToast(t('subscriptions.batchTagsUpdated', { count: updates.length }), 'success');
    }
    return res;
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

  function finalizeRefreshSummary(successCount: number, totalCount: number): void {
    const failedCount = totalCount - successCount;
    refreshError.value = failedCount > 0;
    showToast(
      t('subscriptions.refreshDone', {
        success: successCount,
        total: totalCount,
        failed: failedCount,
      }),
      failedCount === 0 ? 'success' : successCount > 0 ? 'warning' : 'error',
    );
  }

  async function runSequentialFallbackUpdate(subsToUpdate: StoreResourceItem[]): Promise<void> {
    showToast(t('subscriptions.refreshFallback'), 'warning');
    let fallbackSuccessCount = 0;
    for (const sub of subsToUpdate) {
      if (await handleUpdateNodeCount(sub.id, true)) {
        fallbackSuccessCount++;
      }
    }
    finalizeRefreshSummary(fallbackSuccessCount, subsToUpdate.length);
  }

  async function batchUpdateAllSubscriptions(): Promise<void> {
    if (isRefreshing.value) {
      return;
    }

    const subsToUpdate = subscriptions.value.filter(
      (sub) =>
        sub.enabled &&
        isRemoteSubscriptionItem(sub) &&
        isAutoUpdateEnabled({ autoUpdate: sub.autoUpdate }) &&
        !isSubUpdating(sub.id),
    );

    if (subsToUpdate.length === 0) {
      showToast(t('subscriptions.noRefreshableSubscriptions'), 'info');
      return;
    }

    const updatingIds = subsToUpdate.map((sub) => sub.id);
    isRefreshing.value = true;
    refreshError.value = false;
    setSubUpdating(updatingIds, true);
    showToast(t('subscriptions.refreshing', { count: subsToUpdate.length }), 'info');

    try {
      const result = (await batchUpdateNodes(
        subsToUpdate.map((sub) => sub.id),
        subsToUpdate.map((sub) => ({
          id: sub.id,
          name: sub.name,
          url: sub.url,
          enabled: sub.enabled,
          autoUpdate: sub.autoUpdate !== false,
          fetchProxy: sub.fetchProxy,
          plusAsSpace: Boolean(sub.plusAsSpace),
          customUserAgent: sub.customUserAgent,
          ...(sub.customHeaders && Object.keys(sub.customHeaders).length > 0
            ? { customHeaders: sub.customHeaders }
            : {}),
        })),
      )) as BatchUpdateResponseShape | null;

      if (result?.success) {
        let successCount = 0;
        const resultList = Array.isArray(result.results) ? result.results : [];
        const resultMap = new Map<string, BatchUpdateResultItem>(
          resultList
            .map((item): [string, BatchUpdateResultItem] => [item.subscriptionId || '', item])
            .filter(([id]) => Boolean(id)),
        );

        const runtimePatches: Record<string, SubscriptionRuntimePatch> = {};
        for (const sub of subsToUpdate) {
          const updateResult = resultMap.get(sub.id);
          if (updateResult?.success) {
            const nextCount = updateResult.nodeCount ?? 0;
            const shouldPreserveCached = sub.enableNodeCache === true && nextCount <= 0 && (sub.nodeCount ?? 0) > 0;
            runtimePatches[sub.id] = {
              ...(shouldPreserveCached
                ? {}
                : {
                    nodeCount: nextCount,
                    ...(updateResult.userInfo !== undefined ? { userInfo: updateResult.userInfo } : {}),
                  }),
              lastUpdate: updateResult.lastUpdated || new Date().toISOString(),
              lastError: null,
              ...(updateResult.nodeCacheUpdatedAt !== undefined
                ? { nodeCacheUpdatedAt: updateResult.nodeCacheUpdatedAt }
                : {}),
              ...(updateResult.nodeCacheCount !== undefined ? { nodeCacheCount: updateResult.nodeCacheCount } : {}),
            };
            successCount++;
          } else {
            runtimePatches[sub.id] = {
              lastError: updateResult?.error || t('subscriptions.unknownError'),
              ...(updateResult?.lastUpdated ? { lastUpdate: updateResult.lastUpdated } : {}),
              ...(updateResult?.nodeCacheUpdatedAt !== undefined
                ? { nodeCacheUpdatedAt: updateResult.nodeCacheUpdatedAt }
                : {}),
              ...(updateResult?.nodeCacheCount !== undefined ? { nodeCacheCount: updateResult.nodeCacheCount } : {}),
              ...(sub.enableNodeCache !== true ? { nodeCount: 0, userInfo: null } : {}),
            };
          }
        }
        if (typeof dataStore.applySubscriptionRuntimeUpdatesBatch === 'function') {
          dataStore.applySubscriptionRuntimeUpdatesBatch(runtimePatches);
        } else {
          for (const [id, patch] of Object.entries(runtimePatches)) {
            dataStore.applySubscriptionRuntimeUpdate(id, patch);
          }
        }

        finalizeRefreshSummary(successCount, subsToUpdate.length);
      } else {
        const failureReason = result?.error || result?.message || t('subscriptions.unknownError');
        console.warn('[Subscriptions] Batch update failed, falling back to sequential update:', failureReason);
        await runSequentialFallbackUpdate(subsToUpdate);
      }
    } catch (error: unknown) {
      handleError(error, 'Batch Subscription Update Error', {
        subscriptionCount: subsToUpdate.length,
      });
      await runSequentialFallbackUpdate(subsToUpdate);
    } finally {
      lastRefreshAt.value = new Date().toISOString();
      isRefreshing.value = false;
      setSubUpdating(updatingIds, false);
    }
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

import { getCurrentInstance, onUnmounted, ref } from 'vue';
import type { SubscriptionRuntimePatch } from '@/stores/data-store/types.js';
import type { StoreResourceItem } from '@/queries/useAppDataQueries.js';
import { batchUpdateNodes, fetchNodeCount } from '@/lib/api/resources.js';
import { handleError } from '@/utils/error-handler.js';
import { TIMING } from '@/constants/timing.js';
import { t } from '@/i18n/index.js';
import { isAutoUpdateEnabled } from '@/core/domain/auto-update.js';
import { isLocalSubscriptionItem, isRemoteSubscriptionItem } from '@/core/utils/url-validators.js';

interface NodeCountPayload {
  nodeCount?: number;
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
}

export interface UseSubscriptionRefreshOptions {
  getSubscriptions: () => StoreResourceItem[];
  applyRuntimeUpdate: (id: string, patch: SubscriptionRuntimePatch) => void;
  applyRuntimeUpdatesBatch?: (patches: Record<string, SubscriptionRuntimePatch>) => void;
  showToast: (message: string, type?: 'success' | 'error' | 'info' | 'warning') => void;
}

function buildSuccessRuntimePatch(
  sub: StoreResourceItem,
  payload: {
    nodeCount?: number;
    userInfo?: StoreResourceItem['userInfo'];
    detectedName?: string;
    lastUpdate?: string | null;
    nodeCacheUpdatedAt?: string | null;
    nodeCacheCount?: number | null;
  },
  defaultNullUserInfo: boolean,
): SubscriptionRuntimePatch {
  const nextCount = payload.nodeCount ?? 0;
  const shouldPreserveCached = sub.enableNodeCache === true && nextCount <= 0 && (sub.nodeCount ?? 0) > 0;
  return {
    ...(shouldPreserveCached
      ? {}
      : {
          nodeCount: nextCount,
          ...(defaultNullUserInfo
            ? { userInfo: payload.userInfo || null }
            : payload.userInfo !== undefined
              ? { userInfo: payload.userInfo }
              : {}),
          ...(typeof payload.detectedName === 'string' && payload.detectedName
            ? { detectedName: payload.detectedName }
            : {}),
        }),
    lastUpdate: payload.lastUpdate || new Date().toISOString(),
    lastError: null,
    ...(payload.nodeCacheUpdatedAt !== undefined ? { nodeCacheUpdatedAt: payload.nodeCacheUpdatedAt } : {}),
    ...(payload.nodeCacheCount !== undefined ? { nodeCacheCount: payload.nodeCacheCount } : {}),
  };
}

function buildFailureRuntimePatch(
  sub: StoreResourceItem,
  failure: {
    lastError: string | undefined;
    lastUpdate?: string | null;
    nodeCacheUpdatedAt?: unknown;
    nodeCacheCount?: unknown;
  },
): SubscriptionRuntimePatch {
  return {
    lastError: failure.lastError,
    ...(typeof failure.lastUpdate === 'string' && failure.lastUpdate ? { lastUpdate: failure.lastUpdate } : {}),
    ...(failure.nodeCacheUpdatedAt !== undefined
      ? { nodeCacheUpdatedAt: failure.nodeCacheUpdatedAt as string | null }
      : {}),
    ...(failure.nodeCacheCount !== undefined ? { nodeCacheCount: failure.nodeCacheCount as number | null } : {}),
    ...(sub.enableNodeCache !== true ? { nodeCount: 0, userInfo: null } : {}),
  };
}

/** Coordinates single and batch subscription runtime refreshes, timeouts, and protective cache fallbacks. */
export function useSubscriptionRefresh(options: UseSubscriptionRefreshOptions) {
  const { getSubscriptions, applyRuntimeUpdate, applyRuntimeUpdatesBatch, showToast } = options;

  const updatingSubscriptionIds = ref<Set<string>>(new Set());
  const refreshError = ref(false);
  const lastRefreshAt = ref<string | null>(null);
  const isRefreshing = ref(false);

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
    const subToUpdate = getSubscriptions().find((s) => s.id === subId);
    if (!subToUpdate) return false;
    const isLocal = isLocalSubscriptionItem(subToUpdate);
    if (!isLocal && !isRemoteSubscriptionItem(subToUpdate)) return false;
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
        const currentSub = getSubscriptions().find((s) => s.id === subId) || subToUpdate;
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
        isLocal ? '' : subToUpdate.url,
        isLocal ? '' : subToUpdate.fetchProxy,
        isLocal ? false : Boolean(subToUpdate.plusAsSpace),
        isLocal ? '' : subToUpdate.customUserAgent,
        {
          subscriptionId: subToUpdate.id,
          persist: true,
          signal: controller.signal,
          timeoutMs: TIMING.REQUEST_TIMEOUT_MS,
          ...(!isLocal && subToUpdate.customHeaders && Object.keys(subToUpdate.customHeaders).length > 0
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

        applyRuntimeUpdate(
          subToUpdate.id,
          buildFailureRuntimePatch(subToUpdate, {
            lastError: result.error,
            lastUpdate: typeof failureData?.lastUpdate === 'string' ? failureData.lastUpdate : undefined,
            nodeCacheUpdatedAt: failureData?.nodeCacheUpdatedAt,
            nodeCacheCount: failureData?.nodeCacheCount,
          }),
        );
        return false;
      }

      const data = result.data || {};
      applyRuntimeUpdate(subToUpdate.id, buildSuccessRuntimePatch(subToUpdate, data, true));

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

    const subsToUpdate = getSubscriptions().filter(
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
            runtimePatches[sub.id] = buildSuccessRuntimePatch(
              sub,
              {
                nodeCount: updateResult.nodeCount,
                userInfo: updateResult.userInfo,
                lastUpdate: updateResult.lastUpdated,
                nodeCacheUpdatedAt: updateResult.nodeCacheUpdatedAt,
                nodeCacheCount: updateResult.nodeCacheCount,
              },
              false,
            );
            successCount++;
          } else {
            runtimePatches[sub.id] = buildFailureRuntimePatch(sub, {
              lastError: updateResult?.error || t('subscriptions.unknownError'),
              lastUpdate: updateResult?.lastUpdated,
              nodeCacheUpdatedAt: updateResult?.nodeCacheUpdatedAt,
              nodeCacheCount: updateResult?.nodeCacheCount,
            });
          }
        }
        if (applyRuntimeUpdatesBatch) {
          applyRuntimeUpdatesBatch(runtimePatches);
        } else {
          for (const [id, patch] of Object.entries(runtimePatches)) {
            applyRuntimeUpdate(id, patch);
          }
        }

        finalizeRefreshSummary(successCount, subsToUpdate.length);
      } else {
        const failureReason = result?.error || t('subscriptions.unknownError');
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

  return {
    updatingSubscriptionIds,
    refreshError,
    lastRefreshAt,
    isRefreshing,
    handleUpdateNodeCount,
    batchUpdateAllSubscriptions,
  };
}

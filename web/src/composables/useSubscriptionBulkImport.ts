import { ref } from 'vue';
import { isRemoteSubscriptionItem, isValidRemoteSubscriptionUrl } from '@/core/utils/url-validators.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { useDataStore } from '@/stores/useDataStore.js';
import type { StoreResourceItem } from '@/queries/useAppDataQueries.js';
import { extractNodeName } from '@/core/node/node-name.js';
import { generateSubscriptionId } from '@/core/utils/id.js';
import { applyItemTags, collectTags } from '@/utils/tags.js';
import { t } from '@/i18n/index.js';

export interface UseSubscriptionBulkImportOptions {
  addSubscriptionsFromBulk?: (subs: StoreResourceItem[]) => unknown | Promise<unknown>;
  updateSubscription?: (sub: StoreResourceItem) => void;
}

function isBatchOutcomeOk(result: unknown): boolean {
  if (result === false) return false;
  if (result && typeof result === 'object' && 'ok' in result) {
    return Boolean((result as { ok?: boolean }).ok);
  }
  return true;
}

/**
 * 从现有机场订阅中提取当前所有标签名称。
 */
export function extractSubscriptionTagNames(subscriptions: Array<Partial<StoreResourceItem>> = []): string[] {
  const httpSubs = (subscriptions || []).filter((sub) => isRemoteSubscriptionItem(sub));
  return collectTags(httpSubs);
}

/**
 * 校验单行是否为合法的 http:// 或 https:// 订阅链接。
 */
export function isValidSubscriptionUrl(line: string): boolean {
  return isValidRemoteSubscriptionUrl(line);
}

/**
 * 机场订阅专用批量导入逻辑：
 * 仅处理 http:// / https:// 订阅链接，支持统一设置多标签。
 */
export function useSubscriptionBulkImport({ addSubscriptionsFromBulk }: UseSubscriptionBulkImportOptions = {}) {
  const { showToast } = useToastStore();
  const dataStore = useDataStore();
  const showModal = ref(false);
  const isImporting = ref(false);

  const handleSubscriptionBulkImport = async (
    importText: string,
    tagsInput: string | string[] = [],
  ): Promise<boolean> => {
    if (!importText || !String(importText).trim() || isImporting.value) return false;
    isImporting.value = true;
    try {
      const existingUrls = new Set((dataStore.subscriptions || []).map((s) => s.url).filter(Boolean));
      const seenInBatch = new Set<string>();

      const lines = String(importText)
        .split('\n')
        .map((line) => line.trim())
        .filter(Boolean);

      const validSubs: StoreResourceItem[] = [];
      let duplicateCount = 0;
      let invalidCount = 0;

      for (const line of lines) {
        if (!isValidSubscriptionUrl(line)) {
          invalidCount++;
          continue;
        }
        if (existingUrls.has(line) || seenInBatch.has(line)) {
          duplicateCount++;
          continue;
        }
        seenInBatch.add(line);

        validSubs.push(
          applyItemTags<StoreResourceItem>(
            {
              id: generateSubscriptionId(),
              name: extractNodeName(line) || t('bulkImport.unnamed'),
              url: line,
              enabled: true,
              status: 'unchecked',
              exclude: '',
              customUserAgent: '',
              notes: '',
              tags: [],
            },
            tagsInput,
          ),
        );
      }

      let hasFailure = false;
      if (validSubs.length > 0) {
        const outcome = await addSubscriptionsFromBulk?.(validSubs);
        if (!isBatchOutcomeOk(outcome)) {
          hasFailure = true;
        } else {
          const parts = [t('bulkImport.importedSubscriptions', { count: validSubs.length })];
          if (duplicateCount > 0) {
            parts.push(t('bulkImport.skippedDuplicates', { count: duplicateCount }));
          }
          if (invalidCount > 0) {
            parts.push(t('subscriptionBulkImport.ignoredInvalid', { count: invalidCount }));
          }
          const [main, ...details] = parts;
          showToast(details.length > 0 ? `${main} (${details.join('，')})` : main, 'success');
        }
      } else if (duplicateCount > 0) {
        showToast(t('subscriptionBulkImport.allDuplicates', { count: duplicateCount }), 'info');
      } else if (invalidCount > 0) {
        showToast(
          t('subscriptionBulkImport.noValidSubscriptionsWithInvalid', {
            count: invalidCount,
          }),
          'warning',
        );
      } else {
        showToast(t('subscriptionBulkImport.noValidSubscriptions'), 'warning');
      }

      if (!hasFailure) {
        showModal.value = false;
      }
      return !hasFailure;
    } finally {
      isImporting.value = false;
    }
  };

  return {
    showModal,
    isImporting,
    handleSubscriptionBulkImport,
  };
}

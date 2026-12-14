import { ref } from 'vue';
import {
  isExplicitManualHttpProxyUrl,
  isValidHttpUrlString,
  isValidManualNodeUrl,
  isValidRemoteSubscriptionUrl,
} from '@/core/utils/url-validators.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { type NodeRenameUpdate, useDataStore } from '@/stores/useDataStore.js';
import type { StoreResourceItem } from '@/queries/useAppDataQueries.js';
import { cleanNodeUrl } from '@/core/node/node-cleaner.js';
import { extractNodeName } from '@/core/node/node-name.js';
import { generateNodeId, generateSubscriptionId } from '@/core/utils/id.js';
import { applyItemTags, normalizeTagList } from '@/utils/tags.js';
import { parseSubscriptionContent } from '@/lib/api.js';
import { isManualNodeEntry } from '@/composables/manual-nodes/filters.js';
import {
  hasExplicitNodeName,
  type IncomingManualNodeEntry,
  reconcileImportedManualNodes,
} from '@/composables/manual-nodes/node-identity.js';
import { appendResourcesToProfiles } from '@/utils/profile-assignment.js';
import { t } from '@/i18n/index.js';

export interface UseBulkImportLogicOptions {
  addSubscriptionsFromBulk: (subs: StoreResourceItem[]) => unknown | Promise<unknown>;
  addNodesFromBulk: (nodes: StoreResourceItem[], tags?: string[]) => unknown | Promise<unknown>;
  batchRenameNodes?: (updates: NodeRenameUpdate[], options?: { silent?: boolean }) => unknown | Promise<unknown>;
}

function isBatchOutcomeOk(result: unknown): boolean {
  if (result === false) return false;
  if (result && typeof result === 'object' && 'ok' in result) {
    return Boolean((result as { ok?: boolean }).ok);
  }
  return true;
}

const SURGE_LINE_PROTOCOLS = new Set([
  'vmess',
  'ss',
  'shadowsocks',
  'trojan',
  'http',
  'https',
  'http-proxy',
  'https-proxy',
  'snell',
  'hysteria2',
  'hy2',
  'tuic',
  'tuic-v5',
  'vless',
  'anytls',
  'wireguard',
  'socks5',
]);

const QX_LINE_PROTOCOLS = new Set([
  'vmess',
  'vless',
  'shadowsocks',
  'ss',
  'trojan',
  'hysteria2',
  'hy2',
  'tuic',
  'anytls',
  'socks5',
  'http',
  'https',
]);

/**
 * 判断单行文本是否为 Surge 或 Quantumult X 代理配置行（用于按需交由后端解析）。
 * 排除代理 URI / 订阅 URL（含 `://`）与注释/节头行。
 */
export function isClientProxyConfigLine(rawLine: string): boolean {
  if (!rawLine || typeof rawLine !== 'string') return false;
  const line = rawLine.trim();
  if (!line || line.startsWith('#') || line.startsWith(';') || line.startsWith('//') || line.startsWith('[')) {
    return false;
  }
  const eqIndex = line.indexOf('=');
  if (eqIndex <= 0) return false;

  const lhs = line.slice(0, eqIndex).trim();
  if (!lhs || lhs.includes('://')) return false;

  const rhs = line.slice(eqIndex + 1).trim();
  if (!rhs) return false;

  const rhsParts = rhs.split(',');
  if (rhsParts.length >= 3 && SURGE_LINE_PROTOCOLS.has(rhsParts[0].trim().toLowerCase())) {
    return true;
  }
  return QX_LINE_PROTOCOLS.has(lhs.toLowerCase()) && rhs.includes(',');
}

function hasClientProxyConfig(text: string): boolean {
  return text.split(/\r?\n/).some((line) => isClientProxyConfigLine(line));
}

export function needsServerParsing(text: string): boolean {
  if (/^v2rayn:\/\//im.test(text)) return true;
  if (/^\s*(?:proxies|proxy-providers)\s*:/im.test(text)) return true;
  const trimmed = text.trim();
  if (
    trimmed.startsWith('{') &&
    (/"outbounds"\s*:/.test(trimmed) ||
      /"nodes"\s*:/.test(trimmed) ||
      /"proxies"\s*:/.test(trimmed) ||
      /"proxy-providers"\s*:/.test(trimmed))
  ) {
    return true;
  }
  if (trimmed.startsWith('[') && /"url"\s*:/.test(trimmed)) return true;
  return hasClientProxyConfig(text);
}

export function useBulkImportLogic({
  addSubscriptionsFromBulk,
  addNodesFromBulk,
  batchRenameNodes,
}: UseBulkImportLogicOptions) {
  const { showToast } = useToastStore();
  const dataStore = useDataStore();
  const showModal = ref(false);
  const isImporting = ref(false);

  const convertViaServer = async (importText: string): Promise<string> => {
    try {
      const parsed = await parseSubscriptionContent(importText);
      const converted = (parsed?.data?.nodes || []).map((node) => node?.url).filter(Boolean);
      if (!parsed?.success || converted.length === 0) return importText;

      const convertedSet = new Set(converted);
      const keptLines = importText
        .split('\n')
        .map((line) => line.trim())
        .filter((line) => isValidHttpUrlString(line) && !convertedSet.has(line));

      return [...converted, ...keptLines].join('\n');
    } catch (error: unknown) {
      console.error('[bulk import] 后端解析失败，回退到前端解析:', error);
      return importText;
    }
  };

  const handleBulkImport = async (
    importText: string,
    tagsInput: string | string[] = [],
    options: { preferHttpProxyNodes?: boolean; targetProfileIds?: string[] } = {},
  ): Promise<boolean> => {
    if (!importText || isImporting.value) return false;
    isImporting.value = true;
    try {
      const normalizedTags = normalizeTagList(tagsInput);

      let text = importText;
      if (needsServerParsing(importText)) {
        text = await convertViaServer(importText);
      }

      const allExisting = dataStore.subscriptions || [];
      const existingSubUrls = new Set(
        allExisting
          .filter((s) => !isManualNodeEntry(s))
          .map((s) => s.url)
          .filter(Boolean),
      );
      const existingManualNodes = allExisting.filter(isManualNodeEntry);

      const lines = text
        .split('\n')
        .map((line) => cleanNodeUrl(line.trim()))
        .filter(Boolean);
      const validSubs: StoreResourceItem[] = [];
      const candidateNodeEntries: Array<IncomingManualNodeEntry<StoreResourceItem>> = [];
      let subDuplicateCount = 0;

      lines.forEach((line) => {
        const baseItem = applyItemTags(
          {
            name: extractNodeName(line) || t('bulkImport.unnamed'),
            url: line,
            enabled: true,
            status: 'unchecked',
            colorTag: null as string | null,
            exclude: '',
            customUserAgent: '',
            notes: '',
            tags: [] as string[],
          },
          normalizedTags,
        );

        const shouldTreatAsManualHttpProxy =
          Boolean(options.preferHttpProxyNodes) && /^https?:\/\//i.test(line) && isExplicitManualHttpProxyUrl(line);

        if (!shouldTreatAsManualHttpProxy && isValidRemoteSubscriptionUrl(line)) {
          if (!existingSubUrls.has(line)) {
            validSubs.push({ ...baseItem, id: generateSubscriptionId() });
            existingSubUrls.add(line);
          } else {
            subDuplicateCount++;
          }
        } else if (!/^v2rayn:\/\//i.test(line) && isValidManualNodeUrl(line)) {
          const explicit = hasExplicitNodeName(line);
          const explicitName = explicit ? extractNodeName(line) : undefined;
          const nodeItem = /^https?:\/\//i.test(line)
            ? { ...baseItem, isManualNode: true, id: generateNodeId() }
            : { ...baseItem, id: generateNodeId() };
          candidateNodeEntries.push({
            url: line,
            name: explicitName,
            hasExplicitName: explicit,
            item: nodeItem,
          });
        }
      });

      const {
        newItems: validNodes,
        renameUpdates,
        duplicateCount: nodeDuplicateCount,
      } = reconcileImportedManualNodes(existingManualNodes, candidateNodeEntries);
      const duplicateCount = subDuplicateCount + nodeDuplicateCount;

      const targetProfileIds = Array.isArray(options.targetProfileIds)
        ? options.targetProfileIds.filter((id): id is string => typeof id === 'string' && Boolean(id.trim()))
        : [];
      const messageParts: string[] = [];
      let hasFailure = false;

      if (validNodes.length > 0) {
        const nodesOutcome = await addNodesFromBulk(validNodes, normalizedTags);
        if (isBatchOutcomeOk(nodesOutcome)) {
          messageParts.push(t('bulkImport.importedNodes', { count: validNodes.length }));
          if (targetProfileIds.length > 0) {
            const createdNodes =
              nodesOutcome &&
              typeof nodesOutcome === 'object' &&
              'data' in nodesOutcome &&
              Array.isArray((nodesOutcome as { data?: unknown }).data)
                ? (nodesOutcome as { data: StoreResourceItem[] }).data
                : validNodes;
            const createdNodeIds = createdNodes.map((n) => n?.id).filter((id): id is string => Boolean(id));
            const assignRes = await appendResourcesToProfiles(
              dataStore,
              targetProfileIds,
              'manualNodes',
              createdNodeIds,
            );
            if (assignRes.failedCount > 0) {
              hasFailure = true;
            }
          }
        } else {
          hasFailure = true;
        }
      }

      if (renameUpdates.length > 0) {
        const renamePayload: NodeRenameUpdate[] = renameUpdates.map(({ id, name, url }) => ({ id, name, url }));
        const renameOutcome = batchRenameNodes
          ? await batchRenameNodes(renamePayload, { silent: true })
          : await dataStore.batchRenameNodesRecord(renamePayload, { silent: true });
        if (isBatchOutcomeOk(renameOutcome)) {
          messageParts.push(t('bulkImport.renamedNodes', { count: renamePayload.length }));
        } else {
          hasFailure = true;
        }
      }

      if (validSubs.length > 0) {
        const subsOutcome = await addSubscriptionsFromBulk(validSubs);
        if (isBatchOutcomeOk(subsOutcome)) {
          messageParts.unshift(t('bulkImport.importedSubscriptions', { count: validSubs.length }));
          if (targetProfileIds.length > 0) {
            const createdSubs =
              subsOutcome &&
              typeof subsOutcome === 'object' &&
              'data' in subsOutcome &&
              Array.isArray((subsOutcome as { data?: unknown }).data)
                ? (subsOutcome as { data: StoreResourceItem[] }).data
                : validSubs;
            const createdSubIds = createdSubs.map((s) => s?.id).filter((id): id is string => Boolean(id));
            const assignRes = await appendResourcesToProfiles(
              dataStore,
              targetProfileIds,
              'subscriptions',
              createdSubIds,
            );
            if (assignRes.failedCount > 0) {
              hasFailure = true;
            }
          }
        } else {
          hasFailure = true;
        }
      }

      const message = messageParts.join(' ');

      if (message) {
        const trimmedMessage = message.trim();
        showToast(
          duplicateCount > 0
            ? `${trimmedMessage} (${t('bulkImport.skippedDuplicates', { count: duplicateCount })})`
            : trimmedMessage,
          hasFailure ? 'warning' : 'success',
        );
      } else if (!hasFailure && duplicateCount > 0) {
        showToast(t('bulkImport.allDuplicates', { count: duplicateCount }), 'info');
      } else if (!hasFailure) {
        showToast(t('bulkImport.noValidLinks'), 'warning');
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
    handleBulkImport,
  };
}

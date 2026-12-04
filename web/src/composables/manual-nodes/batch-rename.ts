import { applyManualNodeName } from '@/core/node/node-cleaner.js';
import { COUNTRY_CODE_TO_ZH, countryCodeToFlagEmoji, REGION_ZH_TO_CODE } from '@/core/node/country-catalog.js';
import { extractNodeRegion, getRegionEmoji } from '@/core/node/geo-utils.js';
import { extractNodeMetadata } from '@/core/node/metadata-extractor.js';
import type { StoreResourceItem } from '@/queries/useAppDataQueries.js';
import type { NodeRenameUpdate } from '@/stores/useDataStore.js';
import { extractHostAndPort } from '@/lib/utils.js';
import { getItemTags } from '@/utils/tags.js';
import { getManualNodeProtocol, type NodeInspectMap } from './filters.js';
import {
  buildGenericBatchRenamePlan,
  type BatchRenameMode,
  type BatchRenamePlanBase,
  type BatchRenamePreviewBase,
  type BatchRenameRulesConfig,
} from '@/composables/common/batch-rename-core.js';

export type { BatchRenameMode, BatchRenameRulesConfig };
export type BatchRenameIndexScope = 'global' | 'region' | 'protocol' | 'regionProtocol';

export interface BatchRenameTemplateConfig {
  template: string;
  indexStart?: number;
  indexPad?: number;
  indexScope?: BatchRenameIndexScope;
  enableEmoji?: boolean;
}

export interface BatchRenamePreviewItem extends BatchRenamePreviewBase {
  oldUrl: string;
  newUrl: string;
}

export type BatchRenamePlan = BatchRenamePlanBase<BatchRenamePreviewItem>;

export const BATCH_RENAME_TEMPLATE_VARS = [
  '{emoji}',
  '{regionZh}',
  '{region}',
  '{protocol}',
  '{PROTOCOL}',
  '{name}',
  '{cleanName}',
  '{tag}',
  '{server}',
  '{port}',
  '{index}',
  '{index:2}',
] as const;

export const BATCH_RENAME_TEMPLATE_PRESETS = [
  { key: 'regionProtocolIndex', template: '{emoji}{region}-{PROTOCOL}-{index:2}' },
  { key: 'regionZhIndex', template: '{emoji}{regionZh} {index:2}' },
  { key: 'tagName', template: '[{tag}] {cleanName}' },
  { key: 'protocolServer', template: '{PROTOCOL} | {server}:{port}' },
] as const;

function getScopeKey(region: string, protocol: string, scope: BatchRenameIndexScope): string {
  switch (scope) {
    case 'region':
      return `r:${region}`;
    case 'protocol':
      return `p:${protocol}`;
    case 'regionProtocol':
      return `rp:${region}|${protocol}`;
    default:
      return 'global';
  }
}

export function buildBatchRenamePlan(
  nodes: StoreResourceItem[],
  config: {
    mode: BatchRenameMode;
    rules?: BatchRenameRulesConfig;
    template?: BatchRenameTemplateConfig;
    linesText?: string;
    inspectMap?: NodeInspectMap;
  },
): BatchRenamePlan {
  const tpl = config.template || { template: '{emoji}{region}-{PROTOCOL}-{index:2}' };
  const indexStart = typeof tpl.indexStart === 'number' && Number.isFinite(tpl.indexStart) ? tpl.indexStart : 1;
  const indexScope: BatchRenameIndexScope = tpl.indexScope || 'regionProtocol';
  const enableEmoji = tpl.enableEmoji !== false;
  const counters = new Map<string, number>();

  return buildGenericBatchRenamePlan<StoreResourceItem, BatchRenamePreviewItem>(
    nodes,
    {
      mode: config.mode,
      rules: config.rules,
      templateStr: config.template ? tpl.template : '{emoji}{region}-{PROTOCOL}-{index:2}',
      linesText: config.linesText,
    },
    {
      trimOldNameInRules: false,
      emojiStripMode: 'flags',
      cleanupEmptyBrackets: false,
      clampPad: false,
      trimLinesTrailingBlank: 'single',
      getTemplateVars: (node, oldName) => {
        const metadata = extractNodeMetadata(oldName);
        const inspectInfo = node.id ? config.inspectMap?.[node.id] : undefined;
        const protocolLower = getManualNodeProtocol(node.url);
        const protocolUpper = protocolLower.toUpperCase();
        const hostPort = extractHostAndPort(node.url);
        const tags = getItemTags(node);

        let regionZh = '';
        let regionCode = '';
        let emojiRaw = '';

        if (inspectInfo?.countryCode && !inspectInfo.isRelay) {
          regionCode = String(inspectInfo.countryCode).trim().toUpperCase();
          regionZh =
            COUNTRY_CODE_TO_ZH[regionCode] ||
            (typeof inspectInfo.country === 'string' && inspectInfo.country.trim()
              ? inspectInfo.country.trim()
              : regionCode);
          emojiRaw =
            (typeof inspectInfo.flag === 'string' && inspectInfo.flag.trim()) ||
            getRegionEmoji(regionZh) ||
            countryCodeToFlagEmoji(regionCode);
        } else {
          regionZh = extractNodeRegion(oldName);
          regionCode = REGION_ZH_TO_CODE[regionZh] || 'OTHER';
          emojiRaw = (regionZh !== '其他' ? getRegionEmoji(regionZh) : '') || metadata.flag || '';
        }

        const emojiText = enableEmoji ? (emojiRaw ? `${emojiRaw} ` : '') : '';
        const scopeKey = getScopeKey(regionCode, protocolLower, indexScope);
        const currentIdx = counters.get(scopeKey) ?? indexStart;
        counters.set(scopeKey, currentIdx + 1);

        return {
          vars: {
            emoji: emojiText ? `${emojiText} ` : '',
            regionZh,
            region: regionCode,
            protocol: protocolLower,
            PROTOCOL: protocolUpper,
            name: oldName,
            cleanName: metadata.cleanName || oldName,
            tag: tags[0] || '',
            server: hostPort.host || '',
            port: hostPort.port || '',
          },
          indexNum: currentIdx,
        };
      },
      mapItem: (node, oldName, finalName, changed) => ({
        id: node.id,
        oldName,
        newName: finalName,
        oldUrl: node.url,
        newUrl: changed ? applyManualNodeName(node.url, finalName) : node.url,
        changed,
      }),
    },
  );
}

export function extractRenameUpdates(plan: BatchRenamePlan): NodeRenameUpdate[] {
  if (!plan || plan.error) return [];
  return plan.items
    .filter((item) => item.changed && item.newName.trim().length > 0)
    .map((item) => ({
      id: item.id,
      name: item.newName.trim(),
      url: item.newUrl,
    }));
}

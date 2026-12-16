import type { StoreResourceItem } from '@/queries/useAppDataQueries.js';
import { getPrimaryTag } from '@/utils/tags.js';
import { isRemoteSubscriptionItem } from '@/core/utils/url-validators.js';
import { REGION_ZH_TO_CODE } from '@/core/node/country-catalog.js';
import { extractNodeRegion } from '@/core/node/geo-utils.js';

const PRIORITY_REGION_ORDER = ['HK', 'TW', 'SG', 'JP', 'US', 'KR', 'GB', 'DE', 'FR', 'CA', 'AU'] as const;

function resolvePriorityRegionCode(name: string): string {
  const regionZh = extractNodeRegion(name);
  const rawCode = REGION_ZH_TO_CODE[regionZh];
  if (!rawCode) return 'ZZ';
  return rawCode === 'UK' ? 'GB' : rawCode;
}

export function buildAutoSortedSubscriptions(
  allSubscriptions: StoreResourceItem[],
  manualNodes: StoreResourceItem[],
): StoreResourceItem[] {
  const subs = allSubscriptions.filter((s) => isRemoteSubscriptionItem(s));
  const nodes = [...manualNodes];

  nodes.sort((a, b) => {
    const regionA = resolvePriorityRegionCode(a.name || '');
    const regionB = resolvePriorityRegionCode(b.name || '');
    const indexA = (PRIORITY_REGION_ORDER as readonly string[]).indexOf(regionA);
    const indexB = (PRIORITY_REGION_ORDER as readonly string[]).indexOf(regionB);
    const effectiveIndexA = indexA === -1 ? Infinity : indexA;
    const effectiveIndexB = indexB === -1 ? Infinity : indexB;

    const tagA = getPrimaryTag(a);
    const tagB = getPrimaryTag(b);
    if (tagA !== tagB) {
      if (!tagA) return 1;
      if (!tagB) return -1;
      return tagA.localeCompare(tagB, 'zh-CN');
    }

    if (effectiveIndexA !== effectiveIndexB) return effectiveIndexA - effectiveIndexB;
    return (a.name || '').localeCompare(b.name || '', 'zh-CN');
  });

  return [...nodes, ...subs];
}

export function sortNodesByLatencyList<T extends { id: string; name?: string }>(
  manualNodes: readonly T[],
  results: Record<string, { status?: string; latency?: number }> = {},
): T[] {
  const latencyOf = (node: T): number => {
    const r = results[node.id];
    return r && r.status === 'ok' && Number.isFinite(r.latency) ? (r.latency as number) : Infinity;
  };
  return [...manualNodes].sort((a, b) => {
    const la = latencyOf(a);
    const lb = latencyOf(b);
    if (la !== lb) return la - lb;
    return (a.name || '').localeCompare(b.name || '', 'zh-CN');
  });
}

import type { StoreResourceItem } from '@/queries/useAppDataQueries.js';
import { isAgentManagedNode } from '@/core/types.js';
import { getItemTags } from '@/utils/tags.js';
import { normalizeNodeUrlIdentity } from './node-identity.js';

export type DedupNodeItem = StoreResourceItem & { __index: number };

export interface DedupPlan {
  totalNodes: number;
  keepCount: number;
  removeCount: number;
  removeNodes: DedupNodeItem[];
}

const getNodePriorityScore = (node: StoreResourceItem): number => {
  let score = 0;
  if (isAgentManagedNode(node)) score += 100;
  if (node.enabled) score += 8;
  if (node.name && node.name.trim()) score += 4;
  if (getItemTags(node).length > 0) score += 2;
  if (node.colorTag) score += 1;
  if (node.notes && node.notes.trim()) score += 1;
  return score;
};

export function buildDedupPlan(nodes: StoreResourceItem[]): DedupPlan {
  const enrichedNodes: DedupNodeItem[] = nodes.map((node, index) => ({ ...node, __index: index }));
  const bucket = new Map<string, DedupNodeItem[]>();

  for (const node of enrichedNodes) {
    const key = normalizeNodeUrlIdentity(node.url);
    if (!key) continue;
    const list = bucket.get(key) || [];
    list.push(node);
    bucket.set(key, list);
  }

  const removeNodes: DedupNodeItem[] = [];
  const keepNodes: DedupNodeItem[] = [];

  for (const list of bucket.values()) {
    if (list.length === 1) {
      keepNodes.push(list[0]);
      continue;
    }
    const sorted = [...list].sort((a, b) => {
      const scoreDiff = getNodePriorityScore(b) - getNodePriorityScore(a);
      if (scoreDiff !== 0) return scoreDiff;
      const nameDiff = (b.name || '').length - (a.name || '').length;
      if (nameDiff !== 0) return nameDiff;
      return a.__index - b.__index;
    });
    keepNodes.push(sorted[0]);
    for (const candidate of sorted.slice(1)) {
      if (isAgentManagedNode(candidate)) {
        keepNodes.push(candidate);
      } else {
        removeNodes.push(candidate);
      }
    }
  }

  return {
    totalNodes: enrichedNodes.length,
    keepCount: keepNodes.length,
    removeCount: removeNodes.length,
    removeNodes,
  };
}

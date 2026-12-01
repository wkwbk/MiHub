import type { StoreResourceItem } from '@/queries/useAppDataQueries.js';
import { getItemTags, matchesTagFilter } from '@/utils/tags.js';

/**
 * 统一的订阅列表过滤逻辑（标签 + 多字段关键词搜索）
 */
export function filterSubscriptions<T extends Partial<StoreResourceItem>>(
  subscriptions: readonly T[],
  searchQuery = '',
  activeTagFilters: string[] = [],
): T[] {
  const list = (Array.isArray(subscriptions) ? subscriptions : []).filter((sub) =>
    matchesTagFilter(sub, activeTagFilters),
  );

  const query = String(searchQuery || '')
    .trim()
    .toLowerCase();
  if (!query) return list;

  return list.filter((sub) =>
    [
      sub.name,
      sub.description,
      sub.remark,
      sub.note,
      sub.notes,
      sub.website,
      sub.url,
      sub.customId,
      ...getItemTags(sub),
    ].some((value) =>
      String(value || '')
        .toLowerCase()
        .includes(query),
    ),
  );
}

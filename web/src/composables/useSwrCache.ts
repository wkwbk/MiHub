import type { QueryClient, QueryKey } from '@tanstack/vue-query';
import { TIMING } from '@/constants/timing.js';
import { resolveComponentQueryClient } from '@/lib/query-client.js';

export interface SwrCacheHandle<T> {
  queryClient: QueryClient;
  read: (key?: QueryKey) => T | undefined;
  isFresh: (key?: QueryKey, ttlMs?: number) => boolean;
  write: (data: T, key?: QueryKey) => void;
  invalidate: (key?: QueryKey) => void;
}

function requireKey(key: QueryKey | undefined): QueryKey {
  if (!key) {
    throw new Error('useSwrCache requires a QueryKey either at initialization or call time.');
  }
  return key;
}

/**
 * Shared TanStack Vue Query SWR cache helper for page/tab snapshots.
 * Supports synchronous setup hydration (read), TTL freshness check (isFresh),
 * explicit snapshot updates (write), and background stale marking (invalidate).
 */
export function useSwrCache<T>(defaultKey?: QueryKey, defaultTtlMs: number = TIMING.CACHE_TTL_MS): SwrCacheHandle<T> {
  const queryClient = resolveComponentQueryClient();

  function read(key: QueryKey | undefined = defaultKey): T | undefined {
    return queryClient.getQueryData<T>(requireKey(key));
  }

  function isFresh(key: QueryKey | undefined = defaultKey, ttlMs: number = defaultTtlMs): boolean {
    const targetKey = requireKey(key);
    const data = queryClient.getQueryData<T>(targetKey);
    if (data === undefined) return false;
    const state = queryClient.getQueryState(targetKey);
    return Boolean(state && !state.isInvalidated && Date.now() - state.dataUpdatedAt < ttlMs);
  }

  function write(data: T, key: QueryKey | undefined = defaultKey): void {
    queryClient.setQueryData<T>(requireKey(key), data);
  }

  function invalidate(key: QueryKey | undefined = defaultKey): void {
    void queryClient.invalidateQueries({ queryKey: requireKey(key), refetchType: 'none' });
  }

  return {
    queryClient,
    read,
    isFresh,
    write,
    invalidate,
  };
}

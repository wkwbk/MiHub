import { computed, type MaybeRefOrGetter, toValue } from 'vue';
import { type QueryClient, useQuery } from '@tanstack/vue-query';
import { fetchSubUsers, type SubUserOutletItem } from '@/lib/api/members.js';
import { TIMING } from '@/constants/timing.js';
import { QUERY_KEYS, resolveComponentQueryClient } from '@/lib/query-client.js';

export interface MembersCacheSnapshot {
  items: SubUserOutletItem[];
}

export interface UseMembersSnapshotQueryOptions {
  enabled?: MaybeRefOrGetter<boolean>;
  staleTime?: number;
  queryClient?: QueryClient;
}

export async function fetchMembersSnapshotData(): Promise<MembersCacheSnapshot> {
  const items = await fetchSubUsers();
  return { items };
}

export function useMembersSnapshotQuery(options: UseMembersSnapshotQueryOptions = {}) {
  const queryClient = options.queryClient || resolveComponentQueryClient();
  return useQuery(
    {
      queryKey: QUERY_KEYS.members,
      queryFn: fetchMembersSnapshotData,
      enabled: computed(() => (options.enabled === undefined ? true : Boolean(toValue(options.enabled)))),
      staleTime: options.staleTime ?? TIMING.CACHE_TTL_MS,
    },
    queryClient,
  );
}

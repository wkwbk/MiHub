import { computed, type MaybeRefOrGetter, toValue } from 'vue';
import { type QueryClient, useQuery } from '@tanstack/vue-query';
import { fetchMembers, type GlobalMemberItem } from '@/lib/api/members.js';
import { TIMING } from '@/constants/timing.js';
import { fetchAgentInbounds, fetchAgentWorkers } from '@/lib/agent-api.js';
import type { InboundSpec, WorkerInfo } from '@/components/agents/types.js';
import { QUERY_KEYS, resolveComponentQueryClient } from '@/lib/query-client.js';

export interface MembersCacheSnapshot {
  items: GlobalMemberItem[];
  workers: WorkerInfo[];
  inbounds: InboundSpec[];
}

export interface UseMembersSnapshotQueryOptions {
  enabled?: MaybeRefOrGetter<boolean>;
  staleTime?: number;
  queryClient?: QueryClient;
}

export async function fetchMembersSnapshotData(): Promise<MembersCacheSnapshot> {
  const [items, wkRes, ibRes] = await Promise.all([
    fetchMembers(),
    fetchAgentWorkers<{ success?: boolean; workers?: WorkerInfo[] }>().catch(() => null),
    fetchAgentInbounds<{ success?: boolean; inbounds?: InboundSpec[] }>().catch(() => null),
  ]);
  return {
    items,
    workers: wkRes?.success && Array.isArray(wkRes.workers) ? wkRes.workers : [],
    inbounds: ibRes?.success && Array.isArray(ibRes.inbounds) ? ibRes.inbounds : [],
  };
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

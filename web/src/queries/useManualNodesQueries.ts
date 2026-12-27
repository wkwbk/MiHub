import { computed, type MaybeRefOrGetter, toValue } from 'vue';
import { keepPreviousData, type QueryClient, useQuery } from '@tanstack/vue-query';
import { fetchManualNodesPage, type ManualNodesPageData, type ManualNodesPageParams } from '@/lib/api/resources.js';
import { TIMING } from '@/constants/timing.js';
import { type ManualNodesPageQueryKeyParams, QUERY_KEYS, resolveComponentQueryClient } from '@/lib/query-client.js';

export interface UseManualNodesPageQueryOptions {
  enabled?: MaybeRefOrGetter<boolean>;
  staleTime?: number;
  queryClient?: QueryClient;
}

export function normalizeManualNodesPageParams(params: ManualNodesPageQueryKeyParams): ManualNodesPageParams {
  return {
    ...params,
    page: params.page ?? 1,
    pageSize: params.pageSize ?? 24,
  };
}

export async function fetchManualNodesPageOrThrow(params: ManualNodesPageQueryKeyParams): Promise<ManualNodesPageData> {
  const res = await fetchManualNodesPage(normalizeManualNodesPageParams(params));
  if (!res.success || !res.data) {
    throw new Error((!res.success && res.error) || 'Failed to load manual nodes');
  }
  return res.data;
}

export function useManualNodesPageQuery(
  paramsSource: MaybeRefOrGetter<ManualNodesPageQueryKeyParams>,
  options: UseManualNodesPageQueryOptions = {},
) {
  const queryClient = options.queryClient || resolveComponentQueryClient();
  const queryKey = computed(() => QUERY_KEYS.manualNodesPage(toValue(paramsSource)));
  return useQuery(
    {
      queryKey,
      queryFn: () => fetchManualNodesPageOrThrow(toValue(paramsSource)),
      enabled: computed(() => (options.enabled === undefined ? true : Boolean(toValue(options.enabled)))),
      placeholderData: keepPreviousData,
      staleTime: options.staleTime ?? TIMING.CACHE_TTL_MS,
    },
    queryClient,
  );
}

import type { MaybeRefOrGetter } from 'vue';
import { type QueryClient, useQuery } from '@tanstack/vue-query';
import type { AgentConfig, ProbeCoresStatus } from '@/core/agent-types.js';
import { fetchAgentConfig, fetchProbeCores } from '@/lib/agent-api.js';
import { QUERY_KEYS, resolveComponentQueryClient } from '@/lib/query-client.js';

export type ProbeCoreEngine = 'sing-box' | 'xray' | 'mihomo';

const PROBE_CORE_ENGINES: readonly ProbeCoreEngine[] = ['sing-box', 'xray', 'mihomo'];

export interface UseAgentQueryOptions {
  enabled?: MaybeRefOrGetter<boolean>;
  staleTime?: number;
  gcTime?: number;
  retry?: boolean | number;
  refetchOnWindowFocus?: boolean;
  queryClient?: QueryClient;
}

function isFetchingQuery(queryClient: QueryClient, queryKey: readonly unknown[]): boolean {
  return queryClient.getQueryState(queryKey)?.fetchStatus === 'fetching';
}

async function fetchAgentConfigData(): Promise<AgentConfig | null> {
  const res = await fetchAgentConfig<{ success?: boolean; config?: AgentConfig }>();
  return res?.config ?? null;
}

async function fetchProbeCoresData(): Promise<string[]> {
  const res = await fetchProbeCores<ProbeCoresStatus>();
  if (res?.success && res.engines && typeof res.engines === 'object') {
    return PROBE_CORE_ENGINES.filter((eng) =>
      Boolean(res.engines?.[eng]?.detected?.Engine || res.engines?.[eng]?.detected?.Path),
    );
  }
  throw new Error('Probe cores unavailable');
}

export async function fetchAgentConfigWithQueryClient(
  queryClient: QueryClient,
  options: { force?: boolean } = {},
): Promise<AgentConfig | null> {
  const { force = false } = options;
  if (force && !isFetchingQuery(queryClient, QUERY_KEYS.agentConfig)) {
    void queryClient.invalidateQueries({ queryKey: QUERY_KEYS.agentConfig, refetchType: 'none' });
  }
  return queryClient.fetchQuery({
    queryKey: QUERY_KEYS.agentConfig,
    staleTime: force ? 0 : Infinity,
    queryFn: fetchAgentConfigData,
  });
}

export async function fetchProbeCoresWithQueryClient(
  queryClient: QueryClient,
  options: { force?: boolean } = {},
): Promise<string[]> {
  const { force = false } = options;
  if (force && !isFetchingQuery(queryClient, QUERY_KEYS.agentProbeCores)) {
    void queryClient.invalidateQueries({ queryKey: QUERY_KEYS.agentProbeCores, refetchType: 'none' });
  }
  return queryClient.fetchQuery({
    queryKey: QUERY_KEYS.agentProbeCores,
    staleTime: force ? 0 : Infinity,
    queryFn: fetchProbeCoresData,
  });
}

export function invalidateProbeCoresQuery(queryClient: QueryClient | null | undefined): void {
  if (!queryClient) return;
  void queryClient.invalidateQueries({ queryKey: QUERY_KEYS.agentProbeCores });
}

export function clearAgentQueries(queryClient: QueryClient | null | undefined): void {
  if (!queryClient) return;
  queryClient.removeQueries({ queryKey: QUERY_KEYS.agentConfig });
  queryClient.removeQueries({ queryKey: QUERY_KEYS.agentProbeCores });
}

export function useAgentConfigQuery(options: UseAgentQueryOptions = {}) {
  const { queryClient: providedClient, ...queryOptions } = options;
  const queryClient = providedClient || resolveComponentQueryClient();
  return useQuery(
    {
      queryKey: QUERY_KEYS.agentConfig,
      staleTime: options.staleTime ?? Infinity,
      queryFn: fetchAgentConfigData,
      ...queryOptions,
    },
    queryClient,
  );
}

export function useProbeCoresQuery(options: UseAgentQueryOptions = {}) {
  const { queryClient: providedClient, ...queryOptions } = options;
  const queryClient = providedClient || resolveComponentQueryClient();
  return useQuery(
    {
      queryKey: QUERY_KEYS.agentProbeCores,
      staleTime: options.staleTime ?? Infinity,
      queryFn: fetchProbeCoresData,
      ...queryOptions,
    },
    queryClient,
  );
}

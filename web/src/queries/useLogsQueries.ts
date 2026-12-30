import { computed, type MaybeRefOrGetter, toValue } from 'vue';
import { keepPreviousData, type QueryClient, useMutation, useQuery } from '@tanstack/vue-query';
import type { WorkerCommandResult, WorkerInfo, WorkerLogsMeta } from '@/components/agents/types.js';
import {
  type AuditLogEntry,
  clearAuditLogs,
  clearErrorReports,
  fetchAuditLogs,
  fetchErrorReports,
  type FrontendErrorReport,
} from '@/lib/system-logs-api.js';
import { fetchAgentWorkerLogs, fetchAgentWorkers } from '@/lib/agent-api.js';
import { TIMING } from '@/constants/timing.js';
import { QUERY_KEYS, resolveComponentQueryClient } from '@/lib/query-client.js';

export interface AuditLogsSnapshot {
  entries: AuditLogEntry[];
  total: number;
}

export interface WorkerLogDetailSnapshot {
  lines: string[];
  logsUpdatedAt: string;
  meta: WorkerLogsMeta;
}

export interface UseLogsQueryOptions {
  enabled?: MaybeRefOrGetter<boolean>;
  staleTime?: number;
  queryClient?: QueryClient;
}

export async function fetchAuditLogsSnapshot(): Promise<AuditLogsSnapshot> {
  const res = await fetchAuditLogs({ limit: 200 });
  const entries = Array.isArray(res.entries) ? res.entries : [];
  return {
    entries,
    total: Number(res.total || entries.length),
  };
}

export function useAuditLogsQuery(options: UseLogsQueryOptions = {}) {
  const queryClient = options.queryClient || resolveComponentQueryClient();
  return useQuery(
    {
      queryKey: QUERY_KEYS.logsAudit,
      queryFn: fetchAuditLogsSnapshot,
      enabled: computed(() => (options.enabled === undefined ? true : Boolean(toValue(options.enabled)))),
      staleTime: options.staleTime ?? TIMING.CACHE_TTL_MS,
    },
    queryClient,
  );
}

export function useClearAuditLogsMutation(queryClient?: QueryClient) {
  const client = queryClient || resolveComponentQueryClient();
  return useMutation(
    {
      mutationFn: clearAuditLogs,
      onSuccess: async () => {
        await client.invalidateQueries({ queryKey: QUERY_KEYS.logsAudit });
      },
    },
    client,
  );
}

export function useErrorReportsQuery(options: UseLogsQueryOptions = {}) {
  const queryClient = options.queryClient || resolveComponentQueryClient();
  return useQuery(
    {
      queryKey: QUERY_KEYS.logsErrors,
      queryFn: fetchErrorReports,
      enabled: computed(() => (options.enabled === undefined ? true : Boolean(toValue(options.enabled)))),
      staleTime: options.staleTime ?? TIMING.CACHE_TTL_MS,
    },
    queryClient,
  );
}

export function useClearErrorReportsMutation(queryClient?: QueryClient) {
  const client = queryClient || resolveComponentQueryClient();
  return useMutation(
    {
      mutationFn: clearErrorReports,
      onSuccess: () => {
        client.setQueryData<FrontendErrorReport[]>(QUERY_KEYS.logsErrors, []);
      },
    },
    client,
  );
}

export async function fetchWorkerLogsListData(): Promise<WorkerInfo[]> {
  const res = await fetchAgentWorkers<{ success?: boolean; workers?: WorkerInfo[] }>();
  return Array.isArray(res?.workers) ? res.workers : [];
}

export function useWorkerLogsListQuery(options: UseLogsQueryOptions = {}) {
  const queryClient = options.queryClient || resolveComponentQueryClient();
  return useQuery(
    {
      queryKey: QUERY_KEYS.logsWorkers,
      queryFn: fetchWorkerLogsListData,
      enabled: computed(() => (options.enabled === undefined ? true : Boolean(toValue(options.enabled)))),
      staleTime: options.staleTime ?? TIMING.CACHE_TTL_MS,
    },
    queryClient,
  );
}

export async function fetchWorkerLogDetailData(
  workerId: string,
  { refresh = false }: { refresh?: boolean } = {},
): Promise<WorkerLogDetailSnapshot> {
  const res = await fetchAgentWorkerLogs<{
    success?: boolean;
    lines?: string[];
    logsUpdatedAt?: string;
    cores?: Record<string, { installed?: boolean; running?: boolean; version?: string }>;
    lastError?: string;
    lastCommandResult?: WorkerCommandResult;
    error?: string;
  }>(workerId, { refresh });

  if (!res?.success) {
    throw new Error(res?.error || 'error');
  }

  return {
    lines: Array.isArray(res.lines) ? res.lines : [],
    logsUpdatedAt: typeof res.logsUpdatedAt === 'string' ? res.logsUpdatedAt : '',
    meta: {
      cores: res.cores
        ? {
            ...(res.cores.xray
              ? {
                  xray: {
                    installed: Boolean(res.cores.xray.installed),
                    running: Boolean(res.cores.xray.running),
                    version: res.cores.xray.version,
                  },
                }
              : {}),
            ...(res.cores['sing-box']
              ? {
                  'sing-box': {
                    installed: Boolean(res.cores['sing-box'].installed),
                    running: Boolean(res.cores['sing-box'].running),
                    version: res.cores['sing-box'].version,
                  },
                }
              : {}),
          }
        : undefined,
      lastError: res.lastError,
      lastCommandResult: res.lastCommandResult,
    },
  };
}

export function useWorkerLogDetailQuery(workerIdSource: MaybeRefOrGetter<string>, options: UseLogsQueryOptions = {}) {
  const queryClient = options.queryClient || resolveComponentQueryClient();
  const queryKey = computed(() => QUERY_KEYS.logsWorkerDetail(toValue(workerIdSource)));
  return useQuery(
    {
      queryKey,
      queryFn: () => fetchWorkerLogDetailData(toValue(workerIdSource), { refresh: false }),
      enabled: computed(
        () => Boolean(toValue(workerIdSource)) && (options.enabled === undefined || Boolean(toValue(options.enabled))),
      ),
      placeholderData: keepPreviousData,
      staleTime: options.staleTime ?? TIMING.CACHE_TTL_MS,
    },
    queryClient,
  );
}

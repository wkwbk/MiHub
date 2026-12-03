import {
  useMutation,
  useQuery,
  type QueryClient,
  type UseMutationOptions,
  type UseQueryOptions,
} from '@tanstack/vue-query';
import type { R2BackupConfig, R2RemoteFile } from '@/core/types.js';
import {
  deleteR2Backup,
  listR2Backups,
  restoreR2Backup,
  runR2Backup,
  testR2Connection,
  type R2ActionResponse,
} from '@/lib/api.js';
import { QUERY_KEYS, resolveComponentQueryClient } from '@/lib/query-client.js';
import { t } from '@/i18n/index.js';

export type UseR2RemoteFilesQueryOptions = Omit<
  UseQueryOptions<R2RemoteFile[], Error, R2RemoteFile[], typeof QUERY_KEYS.r2RemoteFiles>,
  'queryKey' | 'queryFn'
> & {
  queryClient?: QueryClient;
};

export interface UseR2TestMutationOptions
  extends Omit<UseMutationOptions<R2ActionResponse, Error, Partial<R2BackupConfig>>, 'mutationFn'> {
  queryClient?: QueryClient;
}

export interface UseR2RunBackupMutationOptions {
  queryClient?: QueryClient;
  onSuccess?: (data: R2ActionResponse, variables: string) => unknown | Promise<unknown>;
  onError?: (error: Error, variables: string) => unknown | Promise<unknown>;
}

export interface UseR2RestoreRemoteMutationOptions
  extends Omit<UseMutationOptions<R2ActionResponse, Error, string>, 'mutationFn'> {
  queryClient?: QueryClient;
}

export interface UseR2DeleteRemoteMutationOptions {
  queryClient?: QueryClient;
  onSuccess?: (data: R2ActionResponse, variables: string) => unknown | Promise<unknown>;
  onError?: (error: Error, variables: string) => unknown | Promise<unknown>;
}

export function useR2RemoteFilesQuery(options: UseR2RemoteFilesQueryOptions = {}) {
  const queryClient = options.queryClient || resolveComponentQueryClient();
  return useQuery(
    {
      queryKey: QUERY_KEYS.r2RemoteFiles,
      enabled: false,
      queryFn: async (): Promise<R2RemoteFile[]> => {
        const result = await listR2Backups();
        if (!result?.success) {
          throw new Error(String(result?.message || result?.error || t('settings.r2LoadRemoteFailed')));
        }
        return Array.isArray(result.data) ? result.data : [];
      },
      ...options,
    },
    queryClient,
  );
}

export function useR2TestMutation(options: UseR2TestMutationOptions = {}) {
  const queryClient = options.queryClient || resolveComponentQueryClient();
  return useMutation(
    {
      mutationFn: async (config: Partial<R2BackupConfig>): Promise<R2ActionResponse> => {
        const result = await testR2Connection(config);
        if (!result?.success) {
          throw new Error(String(result?.message || result?.error || t('settings.r2TestFailed')));
        }
        return result;
      },
      ...options,
    },
    queryClient,
  );
}

export function useR2RunBackupMutation(options: UseR2RunBackupMutationOptions = {}) {
  const { queryClient: customClient, onSuccess, ...rest } = options;
  const queryClient = customClient || resolveComponentQueryClient();
  return useMutation(
    {
      mutationFn: async (scope: string): Promise<R2ActionResponse> => {
        const result = await runR2Backup(scope);
        if (!result?.success) {
          throw new Error(String(result?.message || result?.error || t('settings.r2BackupFailed')));
        }
        return result;
      },
      ...rest,
      onSuccess: async (data, variables) => {
        await queryClient.invalidateQueries({ queryKey: QUERY_KEYS.r2RemoteFiles });
        await onSuccess?.(data, variables);
      },
    },
    queryClient,
  );
}

export function useR2RestoreRemoteMutation(options: UseR2RestoreRemoteMutationOptions = {}) {
  const queryClient = options.queryClient || resolveComponentQueryClient();
  return useMutation(
    {
      mutationFn: async (filePath: string): Promise<R2ActionResponse> => {
        const result = await restoreR2Backup(filePath);
        if (!result?.success) {
          throw new Error(String(result?.message || result?.error || t('settings.r2RestoreFailed')));
        }
        return result;
      },
      ...options,
    },
    queryClient,
  );
}

export function useR2DeleteRemoteMutation(options: UseR2DeleteRemoteMutationOptions = {}) {
  const { queryClient: customClient, onSuccess, ...rest } = options;
  const queryClient = customClient || resolveComponentQueryClient();
  return useMutation(
    {
      mutationFn: async (filePath: string): Promise<R2ActionResponse> => {
        const result = await deleteR2Backup(filePath);
        if (!result?.success) {
          throw new Error(String(result?.message || result?.error || t('settings.r2DeleteFailed')));
        }
        return result;
      },
      ...rest,
      onSuccess: async (data, variables) => {
        await queryClient.invalidateQueries({ queryKey: QUERY_KEYS.r2RemoteFiles });
        await onSuccess?.(data, variables);
      },
    },
    queryClient,
  );
}

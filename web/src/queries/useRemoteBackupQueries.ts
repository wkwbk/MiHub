import {
  type QueryClient,
  useMutation,
  type UseMutationOptions,
  useQuery,
  type UseQueryOptions,
} from '@tanstack/vue-query';
import type { RemoteBackupFile } from '@/core/types.js';
import type { RemoteBackupActionResponse, RemoteBackupListResponse, RemoteRunBackupParams } from '@/lib/api.js';
import { resolveComponentQueryClient } from '@/lib/query-client.js';
import { t } from '@/i18n/index.js';

export type UseRemoteFilesQueryOptions<TQueryKey extends readonly unknown[]> = Omit<
  UseQueryOptions<RemoteBackupFile[], Error, RemoteBackupFile[], TQueryKey>,
  'queryKey' | 'queryFn'
> & {
  queryClient?: QueryClient;
};

export interface UseRemoteTestMutationOptions<TConfig> extends Omit<
  UseMutationOptions<RemoteBackupActionResponse, Error, Partial<TConfig>>,
  'mutationFn'
> {
  queryClient?: QueryClient;
}

export interface UseRemoteRunBackupMutationOptions {
  queryClient?: QueryClient;
  onSuccess?: (
    data: RemoteBackupActionResponse,
    variables: string | RemoteRunBackupParams,
  ) => unknown | Promise<unknown>;
  onError?: (error: Error, variables: string | RemoteRunBackupParams) => unknown | Promise<unknown>;
}

export interface UseRemoteRunSqliteBackupMutationOptions {
  queryClient?: QueryClient;
  onSuccess?: (data: RemoteBackupActionResponse) => unknown | Promise<unknown>;
  onError?: (error: Error) => unknown | Promise<unknown>;
}

export interface UseRemoteDownloadMutationOptions extends Omit<
  UseMutationOptions<{ blob: Blob; filename: string }, Error, string>,
  'mutationFn'
> {
  queryClient?: QueryClient;
}

export interface UseRemoteDeleteMutationOptions {
  queryClient?: QueryClient;
  onSuccess?: (data: RemoteBackupActionResponse, variables: string) => unknown | Promise<unknown>;
  onError?: (error: Error, variables: string) => unknown | Promise<unknown>;
}

export interface UseRemoteRestoreMutationOptions extends Omit<
  UseMutationOptions<RemoteBackupActionResponse, Error, string>,
  'mutationFn'
> {
  queryClient?: QueryClient;
}

export interface RemoteBackupQuerySpec<TConfig, TQueryKey extends readonly unknown[]> {
  queryKey: TQueryKey;
  i18nPrefix: 'webdav' | 'r2';
  api: {
    listBackups: () => Promise<RemoteBackupListResponse>;
    testConnection: (config: Partial<TConfig>) => Promise<RemoteBackupActionResponse>;
    runBackup: (params: string | RemoteRunBackupParams) => Promise<RemoteBackupActionResponse>;
    runSqliteBackup: () => Promise<RemoteBackupActionResponse>;
    downloadBackup: (file: string) => Promise<{ blob: Blob; filename: string }>;
    deleteBackup: (file: string) => Promise<RemoteBackupActionResponse>;
    restoreBackup: (file: string) => Promise<RemoteBackupActionResponse>;
  };
}

export function createRemoteBackupQueries<TConfig, const TQueryKey extends readonly unknown[]>(
  spec: RemoteBackupQuerySpec<TConfig, TQueryKey>,
) {
  const errMsg = (suffix: string, result: { message?: unknown; error?: unknown } | null | undefined) =>
    String(result?.message || result?.error || t(`settings.${spec.i18nPrefix}${suffix}`));

  function useRemoteFilesQuery(options: UseRemoteFilesQueryOptions<TQueryKey> = {}) {
    const queryClient = options.queryClient || resolveComponentQueryClient();
    return useQuery(
      {
        queryKey: spec.queryKey,
        enabled: false,
        queryFn: async (): Promise<RemoteBackupFile[]> => {
          const result = await spec.api.listBackups();
          if (!result?.success) {
            throw new Error(errMsg('LoadRemoteFailed', result));
          }
          return Array.isArray(result.data) ? result.data : [];
        },
        ...options,
      },
      queryClient,
    );
  }

  function useTestMutation(options: UseRemoteTestMutationOptions<TConfig> = {}) {
    const queryClient = options.queryClient || resolveComponentQueryClient();
    return useMutation(
      {
        mutationFn: async (config: Partial<TConfig>): Promise<RemoteBackupActionResponse> => {
          const result = await spec.api.testConnection(config);
          if (!result?.success) {
            throw new Error(errMsg('TestFailed', result));
          }
          return result;
        },
        ...options,
      },
      queryClient,
    );
  }

  function useRunBackupMutation(options: UseRemoteRunBackupMutationOptions = {}) {
    const { queryClient: customClient, onSuccess, ...rest } = options;
    const queryClient = customClient || resolveComponentQueryClient();
    return useMutation(
      {
        mutationFn: async (params: string | RemoteRunBackupParams): Promise<RemoteBackupActionResponse> => {
          const result = await spec.api.runBackup(params);
          if (!result?.success) {
            throw new Error(errMsg('BackupFailed', result));
          }
          return result;
        },
        ...rest,
        onSuccess: async (data, variables) => {
          await queryClient.invalidateQueries({ queryKey: spec.queryKey });
          await onSuccess?.(data, variables);
        },
      },
      queryClient,
    );
  }

  function useRunSqliteBackupMutation(options: UseRemoteRunSqliteBackupMutationOptions = {}) {
    const { queryClient: customClient, onSuccess, ...rest } = options;
    const queryClient = customClient || resolveComponentQueryClient();
    return useMutation(
      {
        mutationFn: async (): Promise<RemoteBackupActionResponse> => {
          const result = await spec.api.runSqliteBackup();
          if (!result?.success) {
            throw new Error(errMsg('SqliteBackupFailed', result));
          }
          return result;
        },
        ...rest,
        onSuccess: async (data) => {
          await queryClient.invalidateQueries({ queryKey: spec.queryKey });
          await onSuccess?.(data);
        },
      },
      queryClient,
    );
  }

  function useDownloadRemoteMutation(options: UseRemoteDownloadMutationOptions = {}) {
    const queryClient = options.queryClient || resolveComponentQueryClient();
    return useMutation(
      {
        mutationFn: async (filePath: string): Promise<{ blob: Blob; filename: string }> => {
          return await spec.api.downloadBackup(filePath);
        },
        ...options,
      },
      queryClient,
    );
  }

  function useDeleteRemoteMutation(options: UseRemoteDeleteMutationOptions = {}) {
    const { queryClient: customClient, onSuccess, ...rest } = options;
    const queryClient = customClient || resolveComponentQueryClient();
    return useMutation(
      {
        mutationFn: async (filePath: string): Promise<RemoteBackupActionResponse> => {
          const result = await spec.api.deleteBackup(filePath);
          if (!result?.success) {
            throw new Error(errMsg('DeleteFailed', result));
          }
          return result;
        },
        ...rest,
        onSuccess: async (data, variables) => {
          queryClient.setQueryData<RemoteBackupFile[]>(spec.queryKey, (prev) =>
            Array.isArray(prev) ? prev.filter((item) => item.path !== variables) : prev,
          );
          await queryClient.invalidateQueries({ queryKey: spec.queryKey });
          await onSuccess?.(data, variables);
        },
      },
      queryClient,
    );
  }

  function useRestoreRemoteMutation(options: UseRemoteRestoreMutationOptions = {}) {
    const queryClient = options.queryClient || resolveComponentQueryClient();
    return useMutation(
      {
        mutationFn: async (filePath: string): Promise<RemoteBackupActionResponse> => {
          const result = await spec.api.restoreBackup(filePath);
          if (!result?.success) {
            throw new Error(errMsg('RestoreFailed', result));
          }
          return result;
        },
        ...options,
      },
      queryClient,
    );
  }

  return {
    useRemoteFilesQuery,
    useTestMutation,
    useRunBackupMutation,
    useRunSqliteBackupMutation,
    useDownloadRemoteMutation,
    useDeleteRemoteMutation,
    useRestoreRemoteMutation,
  };
}

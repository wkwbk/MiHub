import {
  type QueryClient,
  useMutation,
  type UseMutationOptions,
  useQuery,
  type UseQueryOptions,
} from '@tanstack/vue-query';
import type { R2BackupConfig, RemoteBackupFile, WebdavBackupConfig } from '@/core/types.js';
import {
  deleteR2Backup,
  deleteWebdavBackup,
  downloadR2Backup,
  downloadWebdavBackup,
  listR2Backups,
  listWebdavBackups,
  type RemoteBackupActionResponse,
  type RemoteBackupListResponse,
  type RemoteRunBackupParams,
  restoreR2Backup,
  restoreWebdavBackup,
  runR2Backup,
  runR2SqliteBackup,
  runWebdavBackup,
  runWebdavSqliteBackup,
  testR2Connection,
  testWebdavConnection,
} from '@/lib/api.js';
import { QUERY_KEYS, resolveComponentQueryClient } from '@/lib/query-client.js';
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
  const errMsg = (fallback: string, result: { message?: unknown; error?: unknown } | null | undefined) =>
    String(result?.message || result?.error || fallback);

  function useRemoteFilesQuery(options: UseRemoteFilesQueryOptions<TQueryKey> = {}) {
    const queryClient = options.queryClient || resolveComponentQueryClient();
    return useQuery(
      {
        queryKey: spec.queryKey,
        enabled: false,
        queryFn: async (): Promise<RemoteBackupFile[]> => {
          const result = await spec.api.listBackups();
          if (!result?.success) {
            throw new Error(errMsg(t('settings.remoteBackup.loadRemoteFailed'), result));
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
            throw new Error(errMsg(t('settings.remoteBackup.testFailed'), result));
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
            throw new Error(errMsg(t('settings.remoteBackup.backupFailed'), result));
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
            throw new Error(errMsg(t('settings.remoteBackup.sqliteBackupFailed'), result));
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
            throw new Error(errMsg(t('settings.remoteBackup.deleteFailed'), result));
          }
          return result;
        },
        ...rest,
        onSuccess: async (data, variables) => {
          queryClient.setQueryData<RemoteBackupFile[]>(spec.queryKey, (prev) =>
            Array.isArray(prev) ? prev.filter((item) => item.path !== variables) : prev,
          );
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
            throw new Error(errMsg(t('settings.remoteBackup.restoreFailed'), result));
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

// Delegate through arrow wrappers so Vitest mocks on `@/lib/api.js` are resolved dynamically at call time.
const webdavQueries = createRemoteBackupQueries<WebdavBackupConfig, typeof QUERY_KEYS.webdavRemoteFiles>({
  queryKey: QUERY_KEYS.webdavRemoteFiles,
  api: {
    listBackups: () => listWebdavBackups(),
    testConnection: (cfg) => testWebdavConnection(cfg),
    runBackup: (params) => runWebdavBackup(params),
    runSqliteBackup: () => runWebdavSqliteBackup(),
    downloadBackup: (file) => downloadWebdavBackup(file),
    deleteBackup: (file) => deleteWebdavBackup(file),
    restoreBackup: (file) => restoreWebdavBackup(file),
  },
});

export const useWebdavRemoteFilesQuery = webdavQueries.useRemoteFilesQuery;
export const useWebdavTestMutation = webdavQueries.useTestMutation;
export const useWebdavRunBackupMutation = webdavQueries.useRunBackupMutation;
export const useWebdavRunSqliteBackupMutation = webdavQueries.useRunSqliteBackupMutation;
export const useWebdavDownloadRemoteMutation = webdavQueries.useDownloadRemoteMutation;
export const useWebdavDeleteRemoteMutation = webdavQueries.useDeleteRemoteMutation;
export const useWebdavRestoreRemoteMutation = webdavQueries.useRestoreRemoteMutation;

const r2Queries = createRemoteBackupQueries<R2BackupConfig, typeof QUERY_KEYS.r2RemoteFiles>({
  queryKey: QUERY_KEYS.r2RemoteFiles,
  api: {
    listBackups: () => listR2Backups(),
    testConnection: (cfg) => testR2Connection(cfg),
    runBackup: (params) => runR2Backup(params),
    runSqliteBackup: () => runR2SqliteBackup(),
    downloadBackup: (file) => downloadR2Backup(file),
    deleteBackup: (file) => deleteR2Backup(file),
    restoreBackup: (file) => restoreR2Backup(file),
  },
});

export const useR2RemoteFilesQuery = r2Queries.useRemoteFilesQuery;
export const useR2TestMutation = r2Queries.useTestMutation;
export const useR2RunBackupMutation = r2Queries.useRunBackupMutation;
export const useR2RunSqliteBackupMutation = r2Queries.useRunSqliteBackupMutation;
export const useR2DownloadRemoteMutation = r2Queries.useDownloadRemoteMutation;
export const useR2DeleteRemoteMutation = r2Queries.useDeleteRemoteMutation;
export const useR2RestoreRemoteMutation = r2Queries.useRestoreRemoteMutation;

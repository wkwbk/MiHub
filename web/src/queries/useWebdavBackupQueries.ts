import {
  useMutation,
  useQuery,
  type QueryClient,
  type UseMutationOptions,
  type UseQueryOptions,
} from '@tanstack/vue-query';
import type { WebdavBackupConfig, WebdavRemoteFile } from '@/core/types.js';
import {
  deleteWebdavBackup,
  downloadWebdavBackup,
  listWebdavBackups,
  restoreLocalBackup,
  restoreWebdavBackup,
  runWebdavBackup,
  runWebdavSqliteBackup,
  testWebdavConnection,
  type BackupRestoreResponse,
  type WebdavActionResponse,
  type WebdavRunBackupParams,
} from '@/lib/api.js';
import { QUERY_KEYS, resolveComponentQueryClient } from '@/lib/query-client.js';
import { t } from '@/i18n/index.js';

export interface LocalBackupRestoreVariables {
  payload: unknown;
  scope: string;
}

export type UseWebdavRemoteFilesQueryOptions = Omit<
  UseQueryOptions<WebdavRemoteFile[], Error, WebdavRemoteFile[], typeof QUERY_KEYS.webdavRemoteFiles>,
  'queryKey' | 'queryFn'
> & {
  queryClient?: QueryClient;
};

export interface UseWebdavTestMutationOptions
  extends Omit<UseMutationOptions<WebdavActionResponse, Error, Partial<WebdavBackupConfig>>, 'mutationFn'> {
  queryClient?: QueryClient;
}

export interface UseWebdavRunBackupMutationOptions {
  queryClient?: QueryClient;
  onSuccess?: (data: WebdavActionResponse, variables: string | WebdavRunBackupParams) => unknown | Promise<unknown>;
  onError?: (error: Error, variables: string | WebdavRunBackupParams) => unknown | Promise<unknown>;
}

export interface UseWebdavRunSqliteBackupMutationOptions {
  queryClient?: QueryClient;
  onSuccess?: (data: WebdavActionResponse) => unknown | Promise<unknown>;
  onError?: (error: Error) => unknown | Promise<unknown>;
}

export interface UseWebdavDownloadRemoteMutationOptions
  extends Omit<UseMutationOptions<{ blob: Blob; filename: string }, Error, string>, 'mutationFn'> {
  queryClient?: QueryClient;
}

export interface UseWebdavDeleteRemoteMutationOptions {
  queryClient?: QueryClient;
  onSuccess?: (data: WebdavActionResponse, variables: string) => unknown | Promise<unknown>;
  onError?: (error: Error, variables: string) => unknown | Promise<unknown>;
}

export interface UseWebdavRestoreRemoteMutationOptions
  extends Omit<UseMutationOptions<WebdavActionResponse, Error, string>, 'mutationFn'> {
  queryClient?: QueryClient;
}

export interface UseLocalBackupRestoreMutationOptions
  extends Omit<UseMutationOptions<BackupRestoreResponse | null, Error, LocalBackupRestoreVariables>, 'mutationFn'> {
  queryClient?: QueryClient;
}

export function useWebdavRemoteFilesQuery(options: UseWebdavRemoteFilesQueryOptions = {}) {
  const queryClient = options.queryClient || resolveComponentQueryClient();
  return useQuery(
    {
      queryKey: QUERY_KEYS.webdavRemoteFiles,
      enabled: false,
      queryFn: async (): Promise<WebdavRemoteFile[]> => {
        const result = await listWebdavBackups();
        if (!result?.success) {
          throw new Error(String(result?.message || result?.error || t('settings.webdavLoadRemoteFailed')));
        }
        return Array.isArray(result.data) ? result.data : [];
      },
      ...options,
    },
    queryClient,
  );
}

export function useWebdavTestMutation(options: UseWebdavTestMutationOptions = {}) {
  const queryClient = options.queryClient || resolveComponentQueryClient();
  return useMutation(
    {
      mutationFn: async (config: Partial<WebdavBackupConfig>): Promise<WebdavActionResponse> => {
        const result = await testWebdavConnection(config);
        if (!result?.success) {
          throw new Error(String(result?.message || result?.error || t('settings.webdavTestFailed')));
        }
        return result;
      },
      ...options,
    },
    queryClient,
  );
}

export function useWebdavRunBackupMutation(options: UseWebdavRunBackupMutationOptions = {}) {
  const { queryClient: customClient, onSuccess, ...rest } = options;
  const queryClient = customClient || resolveComponentQueryClient();
  return useMutation(
    {
      mutationFn: async (params: string | WebdavRunBackupParams): Promise<WebdavActionResponse> => {
        const result = await runWebdavBackup(params);
        if (!result?.success) {
          throw new Error(String(result?.message || result?.error || t('settings.webdavBackupFailed')));
        }
        return result;
      },
      ...rest,
      onSuccess: async (data, variables) => {
        await queryClient.invalidateQueries({ queryKey: QUERY_KEYS.webdavRemoteFiles });
        await onSuccess?.(data, variables);
      },
    },
    queryClient,
  );
}

export function useWebdavRunSqliteBackupMutation(options: UseWebdavRunSqliteBackupMutationOptions = {}) {
  const { queryClient: customClient, onSuccess, ...rest } = options;
  const queryClient = customClient || resolveComponentQueryClient();
  return useMutation(
    {
      mutationFn: async (): Promise<WebdavActionResponse> => {
        const result = await runWebdavSqliteBackup();
        if (!result?.success) {
          throw new Error(String(result?.message || result?.error || t('settings.webdavSqliteBackupFailed')));
        }
        return result;
      },
      ...rest,
      onSuccess: async (data) => {
        await queryClient.invalidateQueries({ queryKey: QUERY_KEYS.webdavRemoteFiles });
        await onSuccess?.(data);
      },
    },
    queryClient,
  );
}

export function useWebdavDownloadRemoteMutation(options: UseWebdavDownloadRemoteMutationOptions = {}) {
  const queryClient = options.queryClient || resolveComponentQueryClient();
  return useMutation(
    {
      mutationFn: async (filePath: string): Promise<{ blob: Blob; filename: string }> => {
        return await downloadWebdavBackup(filePath);
      },
      ...options,
    },
    queryClient,
  );
}

export function useWebdavDeleteRemoteMutation(options: UseWebdavDeleteRemoteMutationOptions = {}) {
  const { queryClient: customClient, onSuccess, ...rest } = options;
  const queryClient = customClient || resolveComponentQueryClient();
  return useMutation(
    {
      mutationFn: async (filePath: string): Promise<WebdavActionResponse> => {
        const result = await deleteWebdavBackup(filePath);
        if (!result?.success) {
          throw new Error(String(result?.message || result?.error || t('settings.webdavDeleteFailed')));
        }
        return result;
      },
      ...rest,
      onSuccess: async (data, variables) => {
        queryClient.setQueryData<WebdavRemoteFile[]>(QUERY_KEYS.webdavRemoteFiles, (prev) =>
          Array.isArray(prev) ? prev.filter((item) => item.path !== variables) : prev,
        );
        await queryClient.invalidateQueries({ queryKey: QUERY_KEYS.webdavRemoteFiles });
        await onSuccess?.(data, variables);
      },
    },
    queryClient,
  );
}

export function useWebdavRestoreRemoteMutation(options: UseWebdavRestoreRemoteMutationOptions = {}) {
  const queryClient = options.queryClient || resolveComponentQueryClient();
  return useMutation(
    {
      mutationFn: async (filePath: string): Promise<WebdavActionResponse> => {
        const result = await restoreWebdavBackup(filePath);
        if (!result?.success) {
          throw new Error(String(result?.message || result?.error || t('settings.webdavRestoreFailed')));
        }
        return result;
      },
      ...options,
    },
    queryClient,
  );
}

export function useLocalBackupRestoreMutation(options: UseLocalBackupRestoreMutationOptions = {}) {
  const queryClient = options.queryClient || resolveComponentQueryClient();
  return useMutation(
    {
      mutationFn: async ({ payload, scope }: LocalBackupRestoreVariables): Promise<BackupRestoreResponse | null> => {
        const result = await restoreLocalBackup(payload, scope);
        if (!result?.success) {
          throw new Error(String(result?.message || result?.error || t('settings.webdavRestoreFailed')));
        }
        return result;
      },
      ...options,
    },
    queryClient,
  );
}

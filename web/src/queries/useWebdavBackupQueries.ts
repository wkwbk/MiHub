import type { WebdavBackupConfig } from '@/core/types.js';
import {
  deleteWebdavBackup,
  downloadWebdavBackup,
  listWebdavBackups,
  restoreWebdavBackup,
  runWebdavBackup,
  runWebdavSqliteBackup,
  testWebdavConnection,
} from '@/lib/api.js';
import { QUERY_KEYS } from '@/lib/query-client.js';
import {
  createRemoteBackupQueries,
  type UseRemoteDeleteMutationOptions,
  type UseRemoteDownloadMutationOptions,
  type UseRemoteFilesQueryOptions,
  type UseRemoteRestoreMutationOptions,
  type UseRemoteRunBackupMutationOptions,
  type UseRemoteRunSqliteBackupMutationOptions,
  type UseRemoteTestMutationOptions,
} from '@/queries/useRemoteBackupQueries.js';

export type UseWebdavRemoteFilesQueryOptions = UseRemoteFilesQueryOptions<typeof QUERY_KEYS.webdavRemoteFiles>;
export type UseWebdavTestMutationOptions = UseRemoteTestMutationOptions<WebdavBackupConfig>;
export type UseWebdavRunBackupMutationOptions = UseRemoteRunBackupMutationOptions;
export type UseWebdavRunSqliteBackupMutationOptions = UseRemoteRunSqliteBackupMutationOptions;
export type UseWebdavDownloadRemoteMutationOptions = UseRemoteDownloadMutationOptions;
export type UseWebdavDeleteRemoteMutationOptions = UseRemoteDeleteMutationOptions;
export type UseWebdavRestoreRemoteMutationOptions = UseRemoteRestoreMutationOptions;

// Delegate through arrow wrappers so Vitest mocks on `@/lib/api.js` are resolved dynamically at call time.
const webdavQueries = createRemoteBackupQueries<WebdavBackupConfig, typeof QUERY_KEYS.webdavRemoteFiles>({
  queryKey: QUERY_KEYS.webdavRemoteFiles,
  i18nPrefix: 'webdav',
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

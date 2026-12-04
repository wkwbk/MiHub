import type { R2BackupConfig } from '@/core/types.js';
import {
  deleteR2Backup,
  downloadR2Backup,
  listR2Backups,
  restoreR2Backup,
  runR2Backup,
  runR2SqliteBackup,
  testR2Connection,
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

export type UseR2RemoteFilesQueryOptions = UseRemoteFilesQueryOptions<typeof QUERY_KEYS.r2RemoteFiles>;
export type UseR2TestMutationOptions = UseRemoteTestMutationOptions<R2BackupConfig>;
export type UseR2RunBackupMutationOptions = UseRemoteRunBackupMutationOptions;
export type UseR2RunSqliteBackupMutationOptions = UseRemoteRunSqliteBackupMutationOptions;
export type UseR2DownloadRemoteMutationOptions = UseRemoteDownloadMutationOptions;
export type UseR2DeleteRemoteMutationOptions = UseRemoteDeleteMutationOptions;
export type UseR2RestoreRemoteMutationOptions = UseRemoteRestoreMutationOptions;

// Delegate through arrow wrappers so Vitest mocks on `@/lib/api.js` are resolved dynamically at call time.
const r2Queries = createRemoteBackupQueries<R2BackupConfig, typeof QUERY_KEYS.r2RemoteFiles>({
  queryKey: QUERY_KEYS.r2RemoteFiles,
  i18nPrefix: 'r2',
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

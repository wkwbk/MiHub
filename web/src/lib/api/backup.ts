import type { R2BackupConfig, RemoteBackupFile, WebdavBackupConfig } from '@/core/types.js';
import { API_ENDPOINTS } from '@/constants/api-endpoints.js';
import { api, downloadProtectedFile } from '@/lib/http.js';

export interface RemoteBackupActionResponse {
  success?: boolean;
  message?: string;
  error?: string;
  timestamp?: string;
  file?: string;
  size?: number;
  sqliteFile?: string;
  sqliteSize?: number;
  kind?: 'json' | 'sqlite';
  configVersion?: number;
  panelBasePath?: string;
  sessionRefreshed?: boolean;
}

export interface RemoteRunBackupParams {
  scope?: string;
  includeAgentState?: boolean;
  includeSqliteBackup?: boolean;
}

export interface RemoteBackupListResponse {
  success?: boolean;
  data?: RemoteBackupFile[];
  message?: string;
  error?: string;
}

export interface LocalBackupExportParams {
  scope?: string;
  encrypted?: boolean;
  password?: string;
  includeAccessLogs?: boolean;
  includeAgentState?: boolean;
}

export interface BackupExportResponse {
  success?: boolean;
  encrypted?: boolean;
  message?: string;
  error?: string;
  exportData?: {
    scope?: string;
    encrypted?: boolean;
    [key: string]: unknown;
  };
}

export interface BackupRestoreResponse {
  success?: boolean;
  message?: string;
  error?: string;
  panelBasePath?: string;
  sessionRefreshed?: boolean;
}

interface RemoteBackupEndpoints {
  test: string;
  run: string;
  sqlite: string;
  list: string;
  download: string;
  restore: string;
  del: string;
}

function createRemoteBackupApi<TConfig>(configKey: 'webdavBackup' | 'r2Backup', endpoints: RemoteBackupEndpoints) {
  return {
    async testConnection(config: Partial<TConfig>): Promise<RemoteBackupActionResponse> {
      return await api.post<RemoteBackupActionResponse>(endpoints.test, { [configKey]: config });
    },
    async runBackup(params: RemoteRunBackupParams): Promise<RemoteBackupActionResponse> {
      return await api.post<RemoteBackupActionResponse>(endpoints.run, params);
    },
    async runSqliteBackup(): Promise<RemoteBackupActionResponse> {
      return await api.post<RemoteBackupActionResponse>(endpoints.sqlite, {});
    },
    async listBackups(): Promise<RemoteBackupListResponse> {
      return await api.get<RemoteBackupListResponse>(endpoints.list);
    },
    async downloadBackup(file: string): Promise<{ blob: Blob; filename: string }> {
      const url = `${endpoints.download}?file=${encodeURIComponent(file)}`;
      const fallbackName = file.split('/').pop() || 'mihub-backup';
      return await downloadProtectedFile(url, fallbackName);
    },
    async restoreBackup(file: string): Promise<RemoteBackupActionResponse> {
      return await api.post<RemoteBackupActionResponse>(endpoints.restore, { file });
    },
    async deleteBackup(file: string): Promise<RemoteBackupActionResponse> {
      return await api.post<RemoteBackupActionResponse>(endpoints.del, { file });
    },
  };
}

const webdavApi = createRemoteBackupApi<WebdavBackupConfig>('webdavBackup', {
  test: API_ENDPOINTS.BACKUP_WEBDAV_TEST,
  run: API_ENDPOINTS.BACKUP_WEBDAV_RUN,
  sqlite: API_ENDPOINTS.BACKUP_WEBDAV_SQLITE,
  list: API_ENDPOINTS.BACKUP_WEBDAV_LIST,
  download: API_ENDPOINTS.BACKUP_WEBDAV_DOWNLOAD,
  restore: API_ENDPOINTS.BACKUP_WEBDAV_RESTORE,
  del: API_ENDPOINTS.BACKUP_WEBDAV_DELETE,
});

const r2Api = createRemoteBackupApi<R2BackupConfig>('r2Backup', {
  test: API_ENDPOINTS.BACKUP_R2_TEST,
  run: API_ENDPOINTS.BACKUP_R2_RUN,
  sqlite: API_ENDPOINTS.BACKUP_R2_SQLITE,
  list: API_ENDPOINTS.BACKUP_R2_LIST,
  download: API_ENDPOINTS.BACKUP_R2_DOWNLOAD,
  restore: API_ENDPOINTS.BACKUP_R2_RESTORE,
  del: API_ENDPOINTS.BACKUP_R2_DELETE,
});

export const {
  testConnection: testWebdavConnection,
  runBackup: runWebdavBackup,
  runSqliteBackup: runWebdavSqliteBackup,
  listBackups: listWebdavBackups,
  downloadBackup: downloadWebdavBackup,
  restoreBackup: restoreWebdavBackup,
  deleteBackup: deleteWebdavBackup,
} = webdavApi;

export const {
  testConnection: testR2Connection,
  runBackup: runR2Backup,
  runSqliteBackup: runR2SqliteBackup,
  listBackups: listR2Backups,
  downloadBackup: downloadR2Backup,
  restoreBackup: restoreR2Backup,
  deleteBackup: deleteR2Backup,
} = r2Api;

export async function exportLocalBackup(
  params: LocalBackupExportParams = { scope: 'full' },
): Promise<BackupExportResponse | null> {
  return await api.post<BackupExportResponse | null>(API_ENDPOINTS.BACKUP_EXPORT, params);
}

export async function downloadLocalSqliteBackup(): Promise<{ blob: Blob; filename: string }> {
  return await downloadProtectedFile(API_ENDPOINTS.BACKUP_SQLITE, 'mihub-backup.db.gz');
}

export async function restoreLocalBackup(
  payload: unknown,
  options: { scope?: string; password?: string; dryRun?: boolean } = {},
): Promise<BackupRestoreResponse | null> {
  const opts = options || {};
  return await api.post<BackupRestoreResponse | null>(API_ENDPOINTS.BACKUP_RESTORE, {
    payload,
    ...(opts.scope ? { scope: opts.scope } : {}),
    ...(opts.password ? { password: opts.password } : {}),
    ...(opts.dryRun ? { dryRun: true } : {}),
  });
}

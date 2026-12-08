import { useToastStore } from '@/stores/useToastStore.js';
import {
  downloadLocalSqliteBackup,
  exportLocalBackup,
  type LocalBackupExportParams,
  restoreLocalBackup,
} from '@/lib/api.js';
import { t } from '@/i18n/index.js';
import { confirmAction } from '@/composables/useConfirm.js';
import { extractErrorMessage } from '@/utils/error-handler.js';
import { downloadBlobFile, downloadJsonFile, pickAndReadJsonFile } from '@/utils/import-file.js';

export type BackupScope = 'dataOnly' | 'dataAndSettings';

interface BackupFilePayload {
  scope?: string;

  [key: string]: unknown;
}

/**
 * 备份和恢复逻辑 composable
 *
 * 本地导出/导入与 WebDAV / R2 备份/恢复共用后端统一备份格式：
 * - dataOnly：订阅/手动节点/订阅组/自定义规则模板
 * - dataAndSettings：dataOnly + 设置（默认排除 WebDAV/R2/2FA/登录密码及集成密钥，可选包含集成配置与密钥）
 */
export function useBackupLogic() {
  const { showToast } = useToastStore();

  /**
   * 导出本地备份。
   * 默认导出“仅数据”，也可按需携带系统设置与集成配置密钥。
   */
  const exportBackup = async (options: BackupScope | LocalBackupExportParams = 'dataOnly'): Promise<void> => {
    try {
      const params: LocalBackupExportParams =
        typeof options === 'string' ? { scope: options } : { scope: 'dataOnly', ...options };
      const result = await exportLocalBackup(params);
      if (!result?.success || !result.exportData) {
        throw new Error(result?.message || t('backup.exportFailed'));
      }
      const timestamp = new Date().toISOString().slice(0, 19).replace('T', '_').replace(/:/g, '-');
      downloadJsonFile(
        result.exportData,
        `mihub-backup-${result.exportData.scope || params.scope || 'dataOnly'}-${timestamp}.json`,
      );
      showToast(t('backup.exportSuccess'), 'success');
    } catch (error: unknown) {
      console.error('Backup export failed:', error);
      showToast(
        t('backup.exportFailedWithMessage', { message: extractErrorMessage(error, t('backup.exportFailed')) }),
        'error',
      );
    }
  };

  /**
   * 下载本地 SQLite 全库热备份（.db.gz）。
   */
  const downloadSqliteBackup = async (): Promise<void> => {
    try {
      const { blob, filename } = await downloadLocalSqliteBackup();
      downloadBlobFile(blob, filename || 'mihub-backup.db.gz');
      showToast(t('systemSettings.sqliteBackupSuccess'), 'success');
    } catch (error: unknown) {
      console.error('SQLite hot backup download failed:', error);
      showToast(
        t('systemSettings.sqliteBackupFailedWithMessage', {
          message: extractErrorMessage(error, t('systemSettings.sqliteBackupFailed')),
        }),
        'error',
      );
    }
  };

  /**
   * 导入本地备份。
   * 后端执行集合级恢复，不会清空整个 SQLite 数据库。
   */
  const importBackup = async (): Promise<void> => {
    try {
      const picked = await pickAndReadJsonFile<BackupFilePayload>('application/json');
      if (!picked) return;

      const data = picked.data;
      const scope = data?.scope || 'dataOnly';
      const scopeLabel = scope === 'dataAndSettings' ? t('backup.scopeDataAndSettings') : t('backup.scopeDataOnly');
      const message = t('backup.restoreConfirm', { scope: scopeLabel });
      const confirmed = await confirmAction({ message, variant: 'danger' });
      if (!confirmed) return;

      const result = await restoreLocalBackup(data, scope);
      if (!result?.success) {
        throw new Error(result?.message || t('backup.restoreFailed'));
      }
      showToast(t('backup.restoreSuccess'), 'success');
      setTimeout(() => window.location.reload(), 800);
    } catch (err: unknown) {
      showToast(
        t('backup.importFailedWithMessage', { message: extractErrorMessage(err, t('backup.restoreFailed')) }),
        'error',
      );
    }
  };

  return {
    exportBackup,
    importBackup,
    downloadSqliteBackup,
  };
}

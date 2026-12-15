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

export type BackupScope = 'full' | 'dataOnly' | 'dataAndSettings';

interface BackupFilePayload {
  scope?: string;
  encrypted?: boolean;

  [key: string]: unknown;
}

/**
 * 备份和恢复逻辑 composable
 *
 * 支持 v3 全量备份（含密码加密信封 Argon2id + AES-256-GCM 或明文 JSON）与 v1/v2 历史备份导入兼容。
 */
export function useBackupLogic() {
  const { showToast } = useToastStore();

  /**
   * 导出全量备份（默认导出加密 JSON，可选明文 JSON 与是否附带访问日志）。
   */
  const exportBackup = async (options: BackupScope | LocalBackupExportParams = { scope: 'full' }): Promise<boolean> => {
    try {
      const params: LocalBackupExportParams =
        typeof options === 'string' ? { scope: options } : { scope: 'full', ...options };
      const result = await exportLocalBackup(params);
      if (!result?.success || !result.exportData) {
        throw new Error(result?.error || result?.message || t('backup.exportFailed'));
      }
      const timestamp = new Date().toISOString().slice(0, 19).replace('T', '_').replace(/:/g, '-');
      const prefix = result.encrypted || result.exportData.encrypted ? 'mihub-backup-encrypted' : 'mihub-backup';
      downloadJsonFile(result.exportData, `${prefix}-${timestamp}.json`);
      showToast(t('backup.exportSuccess'), 'success');
      return true;
    } catch (error: unknown) {
      console.error('Backup export failed:', error);
      showToast(
        t('backup.exportFailedWithMessage', { message: extractErrorMessage(error, t('backup.exportFailed')) }),
        'error',
      );
      return false;
    }
  };

  /**
   * 执行备份恢复请求；失败时抛出包含具体后端原因的 Error 供弹窗内联展示。
   */
  const restoreBackupPayload = async (
    payload: unknown,
    options: { scope?: string; password?: string; dryRun?: boolean } = {},
  ): Promise<void> => {
    const result = await restoreLocalBackup(payload, options);
    if (!result?.success) {
      throw new Error(result?.error || result?.message || t('backup.restoreFailed'));
    }
    showToast(t('backup.restoreSuccess'), 'success');
    setTimeout(() => window.location.reload(), 800);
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
   * 快速导入明文备份（用于兼容外部直接调用）。
   */
  const importBackup = async (): Promise<void> => {
    try {
      const picked = await pickAndReadJsonFile<BackupFilePayload>('application/json');
      if (!picked) return;

      const data = picked.data;
      const scope = data?.scope || 'full';
      const scopeLabel = scope === 'dataOnly' ? t('backup.scopeDataOnly') : t('backup.scopeDataAndSettings');
      const message = t('backup.restoreConfirm', { scope: scopeLabel });
      const confirmed = await confirmAction({ message, variant: 'danger' });
      if (!confirmed) return;

      await restoreBackupPayload(data, { scope });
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
    restoreBackupPayload,
    downloadSqliteBackup,
  };
}

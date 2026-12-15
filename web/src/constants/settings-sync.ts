import type { InjectionKey } from 'vue';
import type { R2BackupConfig, TokenAutoRotateConfig, WebdavBackupConfig } from '@/core/types.js';
import type { AppSettingsConfig } from '@/queries/useAppDataQueries.js';

export type PersistedSettingsPatch = Partial<
  Omit<AppSettingsConfig, 'tokenAutoRotate' | 'webdavBackup' | 'r2Backup'>
> & {
  tokenAutoRotate?: Partial<TokenAutoRotateConfig>;
  webdavBackup?: Partial<WebdavBackupConfig>;
  r2Backup?: Partial<R2BackupConfig>;
};

export type SyncPersistedSettingsFn = (patch: PersistedSettingsPatch) => void;

export const SETTINGS_SERVER_SYNC_KEY: InjectionKey<SyncPersistedSettingsFn> = Symbol('settings-server-sync');

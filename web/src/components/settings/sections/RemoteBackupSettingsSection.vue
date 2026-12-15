<script lang="ts" setup>
import { computed, inject } from 'vue';
import type { UseMutationReturnType, UseQueryReturnType } from '@tanstack/vue-query';
import type { RemoteBackupFile } from '@/core/types.js';
import type { RemoteBackupActionResponse, RemoteRunBackupParams } from '@/lib/api.js';
import { SETTINGS_SERVER_SYNC_KEY } from '@/constants/settings-sync.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { useI18n } from '@/i18n/index.js';
import { confirmAction } from '@/composables/useConfirm.js';
import { resolveComponentQueryClient } from '@/lib/query-client.js';
import { type AppSettingsConfig, clearAppDataQueryCache } from '@/queries/useAppDataQueries.js';
import { Button } from '@/components/ui/button/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import { extractErrorMessage } from '@/utils/error-handler.js';
import { downloadBlobFile } from '@/utils/import-file.js';
import { formatBackupFileSize, formatBackupTimestamp, isSqliteBackupFile } from '@/utils/backup-format.js';

export interface RemoteBackupCommonConfig {
  enabled?: boolean;
  backupScope?: 'dataOnly' | 'dataAndSettings';
  includeAgentState?: boolean;
  includeSqliteBackup?: boolean;
  autoBackup?: boolean;
  interval?: 'hourly' | 'daily' | 'weekly' | 'monthly';
  lastCheckedAt?: string | null;
  lastBackupAt?: string | null;
  lastBackupStatus?: string | null;
  lastBackupMessage?: string;
  lastBackupFile?: string;
}

const props = defineProps<{
  settings: AppSettingsConfig;
  config: RemoteBackupCommonConfig;
  i18nPrefix: 'webdav' | 'r2';
  cronTarget: 'webdav' | 'r2';
  validateTest: () => string | null;
  isTesting: boolean;
  runTestConnection: () => Promise<RemoteBackupActionResponse>;
  remoteFilesQuery: UseQueryReturnType<RemoteBackupFile[], Error>;
  runBackupMutation: UseMutationReturnType<RemoteBackupActionResponse, Error, string | RemoteRunBackupParams, unknown>;
  runSqliteBackupMutation: UseMutationReturnType<RemoteBackupActionResponse, Error, void, unknown>;
  restoreRemoteMutation: UseMutationReturnType<RemoteBackupActionResponse, Error, string, unknown>;
  downloadRemoteMutation: UseMutationReturnType<{ blob: Blob; filename: string }, Error, string, unknown>;
  deleteRemoteMutation: UseMutationReturnType<RemoteBackupActionResponse, Error, string, unknown>;
}>();

const emit = defineEmits<{
  'update-config': [patch: Partial<RemoteBackupCommonConfig>];
}>();

const { showToast } = useToastStore();
const { t } = useI18n();
const queryClient = resolveComponentQueryClient();
const syncPersistedSettings = inject(SETTINGS_SERVER_SYNC_KEY, null);

const tk = (suffix: string, params?: Record<string, unknown>): string =>
  params ? t(`settings.${props.i18nPrefix}${suffix}`, params) : t(`settings.${props.i18nPrefix}${suffix}`);

const isBackingUp = computed(() => props.runBackupMutation.isPending.value);
const isBackingUpSqlite = computed(() => props.runSqliteBackupMutation.isPending.value);
const isRestoring = computed(() => props.restoreRemoteMutation.isPending.value);
const isDownloading = computed(() => props.downloadRemoteMutation.isPending.value);
const isDeleting = computed(() => props.deleteRemoteMutation.isPending.value);
const isLoadingRemoteFiles = computed(() => props.remoteFilesQuery.isFetching.value);
const remoteFiles = computed<RemoteBackupFile[]>(() => props.remoteFilesQuery.data.value ?? []);

function applySuccessMetadata(result: RemoteBackupActionResponse): void {
  const metadataPatch = {
    lastBackupAt: result.timestamp ?? null,
    lastBackupStatus: 'success',
    lastBackupMessage: result.message || '',
    lastBackupFile: result.file || '',
  };
  if (syncPersistedSettings) {
    const backupKey = props.cronTarget === 'r2' ? 'r2Backup' : 'webdavBackup';
    syncPersistedSettings({
      [backupKey]: metadataPatch,
      ...(typeof result.configVersion === 'number' ? { configVersion: result.configVersion } : {}),
    });
  } else {
    emit('update-config', metadataPatch);
  }
  if (remoteFiles.value.length > 0) {
    void props.remoteFilesQuery.refetch();
  }
}

const testConnection = async (): Promise<void> => {
  if (props.isTesting) return;
  const validationError = props.validateTest();
  if (validationError) {
    showToast(validationError, 'error');
    return;
  }

  try {
    const result = await props.runTestConnection();
    showToast(String(result.message || tk('TestSuccess')), 'success');
  } catch (error: unknown) {
    showToast(
      tk('TestFailedWithMessage', {
        message: extractErrorMessage(error, tk('TestFailed')),
      }),
      'error',
    );
  }
};

const runBackup = async (): Promise<void> => {
  if (isBackingUp.value) return;
  const confirmed = await confirmAction({
    message: tk('RunBackupConfirm'),
  });
  if (!confirmed) return;

  try {
    const scope = props.config.backupScope || 'dataOnly';
    const result = await props.runBackupMutation.mutateAsync({
      scope,
      includeAgentState: Boolean(props.config.includeAgentState),
      includeSqliteBackup: Boolean(props.config.includeSqliteBackup),
    });
    applySuccessMetadata(result);
    showToast(tk('BackupSuccess'), 'success');
  } catch (error: unknown) {
    showToast(
      tk('BackupFailedWithMessage', {
        message: extractErrorMessage(error, tk('BackupFailed')),
      }),
      'error',
    );
  }
};

const runSqliteBackup = async (): Promise<void> => {
  if (isBackingUpSqlite.value) return;
  const confirmed = await confirmAction({
    message: tk('SqliteBackupConfirm'),
  });
  if (!confirmed) return;

  try {
    const result = await props.runSqliteBackupMutation.mutateAsync();
    applySuccessMetadata(result);
    showToast(tk('SqliteBackupSuccess'), 'success');
  } catch (error: unknown) {
    showToast(
      tk('SqliteBackupFailedWithMessage', {
        message: extractErrorMessage(error, tk('SqliteBackupFailed')),
      }),
      'error',
    );
  }
};

const loadRemoteFiles = async (): Promise<void> => {
  if (isLoadingRemoteFiles.value) return;
  try {
    const result = await props.remoteFilesQuery.refetch();
    if (result.isError && result.error) {
      throw result.error;
    }
    const files = result.data || [];
    showToast(tk('LoadRemoteSuccess', { count: files.length }), 'success');
  } catch (error: unknown) {
    showToast(
      tk('LoadRemoteFailedWithMessage', {
        message: extractErrorMessage(error, tk('LoadRemoteFailed')),
      }),
      'error',
    );
  }
};

const restoreRemoteFile = async (file: RemoteBackupFile): Promise<void> => {
  if (!file?.path || isRestoring.value) return;
  const confirmed = await confirmAction({
    message: tk('RestoreRemoteConfirm', { name: file.name || file.path }),
    variant: 'danger',
  });
  if (!confirmed) return;

  try {
    await props.restoreRemoteMutation.mutateAsync(file.path);
    clearAppDataQueryCache(queryClient);
    showToast(tk('RestoreRemoteSuccessReload'), 'success');
    setTimeout(() => window.location.reload(), 800);
  } catch (error: unknown) {
    showToast(
      tk('RestoreRemoteFailedWithMessage', {
        message: extractErrorMessage(error, tk('RestoreFailed')),
      }),
      'error',
    );
  }
};

const downloadRemoteFile = async (file: RemoteBackupFile): Promise<void> => {
  if (!file?.path || isDownloading.value) return;
  try {
    const { blob, filename } = await props.downloadRemoteMutation.mutateAsync(file.path);
    downloadBlobFile(blob, filename || file.name || 'mihub-backup');
    showToast(tk('DownloadSuccess'), 'success');
  } catch (error: unknown) {
    showToast(
      tk('DownloadFailedWithMessage', {
        message: extractErrorMessage(error, tk('DownloadFailed')),
      }),
      'error',
    );
  }
};

const deleteRemoteFile = async (file: RemoteBackupFile): Promise<void> => {
  if (!file?.path || isDeleting.value) return;
  const confirmed = await confirmAction({
    message: tk('DeleteConfirm', { name: file.name || file.path }),
    variant: 'danger',
  });
  if (!confirmed) return;

  try {
    await props.deleteRemoteMutation.mutateAsync(file.path);
    showToast(tk('DeleteSuccess'), 'success');
  } catch (error: unknown) {
    showToast(
      tk('DeleteFailedWithMessage', {
        message: extractErrorMessage(error, tk('DeleteFailed')),
      }),
      'error',
    );
  }
};

const copyCronHint = async (): Promise<void> => {
  const secret = props.settings?.cronSecret?.trim();
  const hasSecret = Boolean(
    (props.settings?.hasCronSecret && !props.settings?.clearCronSecret) || props.settings?.hasEnvCronSecret,
  );
  const text = secret
    ? `${window.location.origin}/cron/backup?target=${props.cronTarget}&secret=${encodeURIComponent(secret)}`
    : hasSecret
      ? `${window.location.origin}/cron/backup?target=${props.cronTarget}&secret=<YOUR_CRON_SECRET>`
      : `${window.location.origin}/cron/backup?target=${props.cronTarget}`;
  const copied = await copyTextToClipboard(text);
  showToast(copied ? tk('CronCopied') : tk('CronCopyFailed'), copied ? 'success' : 'error');
};
</script>

<template>
  <div class="space-y-5">
    <div class="setting-switch-card">
      <div class="flex items-center gap-1.5 min-w-0">
        <span class="text-xs font-medium text-fg">
          {{ tk('Enable') }}
        </span>
        <SettingHelpTip :content="tk('Desc')" />
      </div>
      <Switch
        :aria-label="tk('Enable')"
        :model-value="Boolean(config.enabled)"
        class="shrink-0"
        @update:model-value="emit('update-config', { enabled: Boolean($event) })"
      />
    </div>

    <div v-if="config.enabled" class="space-y-5 animate-fade-in-down">
      <slot name="credentials" />

      <div class="space-y-5 pt-5 border-t border-line">
        <div class="space-y-3">
          <div class="flex items-center gap-1.5">
            <h4 class="text-xs font-semibold text-fg">
              {{ tk('BackupScope') }}
            </h4>
            <SettingHelpTip :content="tk('SecurityHint')" tone="warning" />
          </div>
          <div class="grid grid-cols-1 md:grid-cols-3 gap-3">
            <div class="setting-switch-card">
              <div class="flex items-center gap-1.5 min-w-0">
                <span class="text-xs font-medium text-fg">
                  {{ tk('IncludeSettings') }}
                </span>
                <SettingHelpTip :content="tk('IncludeSettingsDesc')" />
              </div>
              <Switch
                :aria-label="tk('IncludeSettings')"
                :model-value="config.backupScope === 'dataAndSettings'"
                class="shrink-0"
                @update:model-value="emit('update-config', { backupScope: $event ? 'dataAndSettings' : 'dataOnly' })"
              />
            </div>
            <div class="setting-switch-card">
              <div class="flex items-center gap-1.5 min-w-0">
                <span class="text-xs font-medium text-fg">
                  {{ tk('IncludeAgentState') }}
                </span>
                <SettingHelpTip :content="tk('IncludeAgentStateDesc')" />
              </div>
              <Switch
                :aria-label="tk('IncludeAgentState')"
                :model-value="Boolean(config.includeAgentState)"
                class="shrink-0"
                @update:model-value="emit('update-config', { includeAgentState: Boolean($event) })"
              />
            </div>
            <div class="setting-switch-card">
              <div class="flex items-center gap-1.5 min-w-0">
                <span class="text-xs font-medium text-fg">
                  {{ tk('IncludeSqliteBackup') }}
                </span>
                <SettingHelpTip :content="tk('IncludeSqliteBackupDesc')" />
              </div>
              <Switch
                :aria-label="tk('IncludeSqliteBackup')"
                :model-value="Boolean(config.includeSqliteBackup)"
                class="shrink-0"
                @update:model-value="emit('update-config', { includeSqliteBackup: Boolean($event) })"
              />
            </div>
          </div>
        </div>

        <div class="space-y-3 pt-5 border-t border-line">
          <div class="flex items-center gap-1.5">
            <h4 class="text-xs font-semibold text-fg">
              {{ tk('RequestAutoBackup') }}
            </h4>
            <SettingHelpTip :content="tk('AutoBackupHint')" />
          </div>
          <div class="grid grid-cols-1 md:grid-cols-2 gap-3 items-center">
            <div class="setting-switch-card">
              <span class="text-xs font-medium text-fg-muted">
                {{ tk('EnableAutoBackup') }}
              </span>
              <Switch
                :model-value="Boolean(config.autoBackup)"
                class="shrink-0"
                @update:model-value="emit('update-config', { autoBackup: Boolean($event) })"
              />
            </div>
            <div>
              <Select
                :disabled="!config.autoBackup"
                :model-value="config.interval"
                @update:model-value="
                  emit('update-config', { interval: String($event) as RemoteBackupCommonConfig['interval'] })
                "
              >
                <SelectTrigger>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="hourly">{{ tk('IntervalHourly') }}</SelectItem>
                  <SelectItem value="daily">{{ tk('IntervalDaily') }}</SelectItem>
                  <SelectItem value="weekly">{{ tk('IntervalWeekly') }}</SelectItem>
                  <SelectItem value="monthly">{{ tk('IntervalMonthly') }}</SelectItem>
                </SelectContent>
              </Select>
            </div>
          </div>
        </div>
      </div>

      <div class="pt-5 border-t border-line space-y-4 text-xs">
        <div class="flex flex-wrap items-center justify-between gap-3">
          <h4 class="text-xs font-semibold text-fg">
            {{ tk('RecentStatus') }}
          </h4>
          <div class="flex flex-wrap items-center gap-2">
            <Button :disabled="isBackingUp" size="sm" type="button" variant="primary" @click="runBackup">
              {{ isBackingUp ? tk('BackingUp') : tk('RunBackup') }}
            </Button>
            <Button :disabled="isBackingUpSqlite" size="sm" type="button" variant="secondary" @click="runSqliteBackup">
              {{ isBackingUpSqlite ? tk('BackingUpSqlite') : tk('BackupSqliteNow') }}
            </Button>
            <Button
              :disabled="isLoadingRemoteFiles"
              size="sm"
              type="button"
              variant="secondary"
              @click="loadRemoteFiles"
            >
              {{ isLoadingRemoteFiles ? tk('LoadingRemote') : tk('LoadRemote') }}
            </Button>
            <span aria-hidden="true" class="hidden sm:block h-4 w-px bg-line mx-0.5" />
            <Button :disabled="isTesting" size="sm" type="button" variant="outline" @click="testConnection">
              {{ isTesting ? tk('Testing') : tk('TestConnection') }}
            </Button>
            <Button size="sm" type="button" variant="outline" @click="copyCronHint">
              {{ tk('CopyCron') }}
            </Button>
          </div>
        </div>

        <div class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-3">
          <div class="rounded-md border border-line bg-inset/40 px-3.5 py-2.5 space-y-1">
            <span class="block text-xs text-fg-muted">{{ tk('LastChecked') }}</span>
            <span :title="config.lastCheckedAt || ''" class="block font-mono text-xs text-fg truncate">
              {{ formatBackupTimestamp(config.lastCheckedAt) || tk('NotChecked') }}
            </span>
          </div>
          <div class="rounded-md border border-line bg-inset/40 px-3.5 py-2.5 space-y-1">
            <span class="block text-xs text-fg-muted">{{ tk('LastBackup') }}</span>
            <span :title="config.lastBackupAt || ''" class="block font-mono text-xs text-fg truncate">
              {{ formatBackupTimestamp(config.lastBackupAt) || tk('NotBackedUp') }}
            </span>
          </div>
          <div class="rounded-md border border-line bg-inset/40 px-3.5 py-2.5 space-y-1">
            <span class="block text-xs text-fg-muted">{{ tk('LastResult') }}</span>
            <span class="block font-mono text-xs text-fg truncate">
              {{ config.lastBackupStatus || tk('None') }}
            </span>
          </div>
          <div class="rounded-md border border-line bg-inset/40 px-3.5 py-2.5 space-y-1">
            <span class="block text-xs text-fg-muted">{{ tk('LastFile') }}</span>
            <span :title="config.lastBackupFile || tk('None')" class="block font-mono text-xs text-fg truncate">
              {{ config.lastBackupFile || tk('None') }}
            </span>
          </div>
        </div>
      </div>

      <div v-if="remoteFiles.length" class="pt-6 border-t border-line">
        <h4 class="text-xs font-semibold text-fg mb-3">
          {{ tk('RemoteFiles') }}
        </h4>
        <div class="divide-y divide-line-subtle max-h-56 overflow-y-auto">
          <div v-for="file in remoteFiles" :key="file.path" class="flex items-center justify-between gap-3 py-2.5">
            <div class="min-w-0">
              <div class="flex items-center gap-1.5 flex-wrap">
                <span
                  :class="
                    isSqliteBackupFile(file)
                      ? 'bg-amber-500/15 text-amber-600 dark:text-amber-400 border-amber-500/30'
                      : 'bg-emerald-500/10 text-emerald-600 dark:text-emerald-400 border-emerald-500/25'
                  "
                  class="inline-flex items-center rounded border px-1.5 py-0.5 text-[10px] font-medium uppercase tracking-wide shrink-0"
                >
                  {{ isSqliteBackupFile(file) ? tk('FileTypeSqlite') : tk('FileTypeJson') }}
                </span>
                <span class="text-xs font-mono text-fg-muted break-all">{{ file.name || file.path }}</span>
              </div>
              <div
                v-if="file.size || file.lastModified || isSqliteBackupFile(file)"
                class="text-[11px] text-fg-subtle flex items-center gap-2 mt-0.5 flex-wrap"
              >
                <span v-if="file.size">{{ formatBackupFileSize(file.size) }}</span>
                <span v-if="file.lastModified" :title="file.lastModified" class="font-mono">
                  {{ formatBackupTimestamp(file.lastModified) }}
                </span>
                <span v-if="isSqliteBackupFile(file)" :title="tk('SqliteRestoreHint')" class="text-fg-muted">
                  {{ tk('SqliteRestoreHint') }}
                </span>
              </div>
            </div>
            <div class="flex items-center gap-1.5 shrink-0">
              <Button
                v-if="!isSqliteBackupFile(file)"
                :disabled="isRestoring"
                size="xs"
                type="button"
                variant="secondary"
                @click="restoreRemoteFile(file)"
              >
                {{ tk('Restore') }}
              </Button>
              <Button
                :disabled="isDownloading"
                size="xs"
                type="button"
                variant="secondary"
                @click="downloadRemoteFile(file)"
              >
                {{ tk('Download') }}
              </Button>
              <Button
                :disabled="isDeleting"
                size="xs"
                type="button"
                variant="secondary"
                @click="deleteRemoteFile(file)"
              >
                {{ tk('Delete') }}
              </Button>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

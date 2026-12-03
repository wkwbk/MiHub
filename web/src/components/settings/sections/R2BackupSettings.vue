<script setup lang="ts">
import { computed } from 'vue';
import type { R2BackupConfig, R2RemoteFile } from '@/core/types.js';
import { isValidHttpUrlString } from '@/core/utils/url-validators.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { useI18n } from '@/i18n/index.js';
import { confirmAction } from '@/composables/useConfirm.js';
import { DEFAULT_SETTINGS } from '@/constants/default-settings.js';
import { resolveComponentQueryClient } from '@/lib/query-client.js';
import { clearAppDataQueryCache, type AppSettingsConfig } from '@/queries/useAppDataQueries.js';
import {
  useR2DeleteRemoteMutation,
  useR2DownloadRemoteMutation,
  useR2RemoteFilesQuery,
  useR2RestoreRemoteMutation,
  useR2RunBackupMutation,
  useR2RunSqliteBackupMutation,
  useR2TestMutation,
} from '@/queries/useR2BackupQueries.js';
import { Button } from '@/components/ui/button/index.js';
import { Input } from '@/components/ui/input/index.js';
import { Label } from '@/components/ui/label/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import { extractErrorMessage } from '@/utils/error-handler.js';
import { downloadBlobFile } from '@/utils/import-file.js';
import { formatBackupFileSize, formatBackupTimestamp, isSqliteBackupFile } from '@/utils/backup-format.js';

const props = defineProps<{
  settings: AppSettingsConfig;
}>();

const emit = defineEmits<{
  'update:settings': [value: AppSettingsConfig];
}>();

const { showToast } = useToastStore();
const { t } = useI18n();

const r2Config = computed<R2BackupConfig>(() => ({
  ...DEFAULT_SETTINGS.r2Backup,
  ...props.settings?.r2Backup,
}));

function updateR2(patch: Partial<R2BackupConfig>): void {
  emit('update:settings', {
    ...props.settings,
    r2Backup: {
      ...r2Config.value,
      ...patch,
    },
  });
}

const testMutation = useR2TestMutation();
const runBackupMutation = useR2RunBackupMutation();
const runSqliteBackupMutation = useR2RunSqliteBackupMutation();
const restoreRemoteMutation = useR2RestoreRemoteMutation();
const downloadRemoteMutation = useR2DownloadRemoteMutation();
const deleteRemoteMutation = useR2DeleteRemoteMutation();
const remoteFilesQuery = useR2RemoteFilesQuery();
const queryClient = resolveComponentQueryClient();

const isTesting = computed(() => testMutation.isPending.value);
const isBackingUp = computed(() => runBackupMutation.isPending.value);
const isBackingUpSqlite = computed(() => runSqliteBackupMutation.isPending.value);
const isRestoring = computed(() => restoreRemoteMutation.isPending.value);
const isDownloading = computed(() => downloadRemoteMutation.isPending.value);
const isDeleting = computed(() => deleteRemoteMutation.isPending.value);
const isLoadingRemoteFiles = computed(() => remoteFilesQuery.isFetching.value);
const remoteFiles = computed<R2RemoteFile[]>(() => remoteFilesQuery.data.value ?? []);

const testConnection = async (): Promise<void> => {
  if (isTesting.value) return;
  const config = r2Config.value;
  const hasEndpoint = (config.endpoint || '').trim() !== '';
  if (hasEndpoint && !isValidHttpUrlString(config.endpoint)) {
    showToast(t('settings.r2MissingEndpointOrAccount'), 'error');
    return;
  }
  if (!hasEndpoint && !(config.accountId || '').trim()) {
    showToast(t('settings.r2MissingEndpointOrAccount'), 'error');
    return;
  }
  if (!(config.bucket || '').trim()) {
    showToast(t('settings.r2MissingBucket'), 'error');
    return;
  }

  try {
    const result = await testMutation.mutateAsync(config);
    showToast(String(result.message || t('settings.r2TestSuccess')), 'success');
  } catch (error: unknown) {
    showToast(
      t('settings.r2TestFailedWithMessage', {
        message: extractErrorMessage(error, t('settings.r2TestFailed')),
      }),
      'error',
    );
  }
};

const runBackup = async (): Promise<void> => {
  if (isBackingUp.value) return;
  const config = r2Config.value;
  const confirmed = await confirmAction({
    message: t('settings.r2RunBackupConfirm'),
  });
  if (!confirmed) return;

  try {
    const scope = config.backupScope || 'dataOnly';
    const result = await runBackupMutation.mutateAsync({
      scope,
      includeAgentState: Boolean(config.includeAgentState),
      includeSqliteBackup: Boolean(config.includeSqliteBackup),
    });
    updateR2({
      lastBackupAt: result.timestamp ?? null,
      lastBackupStatus: 'success',
      lastBackupMessage: result.message || '',
      lastBackupFile: result.file || '',
    });
    if (remoteFiles.value.length > 0) {
      void remoteFilesQuery.refetch();
    }
    showToast(t('settings.r2BackupSuccess'), 'success');
  } catch (error: unknown) {
    showToast(
      t('settings.r2BackupFailedWithMessage', {
        message: extractErrorMessage(error, t('settings.r2BackupFailed')),
      }),
      'error',
    );
  }
};

const runSqliteBackup = async (): Promise<void> => {
  if (isBackingUpSqlite.value) return;
  const confirmed = await confirmAction({
    message: t('settings.r2SqliteBackupConfirm'),
  });
  if (!confirmed) return;

  try {
    const result = await runSqliteBackupMutation.mutateAsync();
    updateR2({
      lastBackupAt: result.timestamp ?? null,
      lastBackupStatus: 'success',
      lastBackupMessage: result.message || '',
      lastBackupFile: result.file || '',
    });
    if (remoteFiles.value.length > 0) {
      void remoteFilesQuery.refetch();
    }
    showToast(t('settings.r2SqliteBackupSuccess'), 'success');
  } catch (error: unknown) {
    showToast(
      t('settings.r2SqliteBackupFailedWithMessage', {
        message: extractErrorMessage(error, t('settings.r2SqliteBackupFailed')),
      }),
      'error',
    );
  }
};

const loadRemoteFiles = async (): Promise<void> => {
  if (isLoadingRemoteFiles.value) return;
  try {
    const result = await remoteFilesQuery.refetch();
    if (result.isError && result.error) {
      throw result.error;
    }
    const files = result.data || [];
    showToast(t('settings.r2LoadRemoteSuccess', { count: files.length }), 'success');
  } catch (error: unknown) {
    showToast(
      t('settings.r2LoadRemoteFailedWithMessage', {
        message: extractErrorMessage(error, t('settings.r2LoadRemoteFailed')),
      }),
      'error',
    );
  }
};

const restoreRemoteFile = async (file: R2RemoteFile): Promise<void> => {
  if (!file?.path || isRestoring.value) return;
  const confirmed = await confirmAction({
    message: t('settings.r2RestoreRemoteConfirm', { name: file.name || file.path }),
    variant: 'danger',
  });
  if (!confirmed) return;

  try {
    await restoreRemoteMutation.mutateAsync(file.path);
    clearAppDataQueryCache(queryClient);
    showToast(t('settings.r2RestoreRemoteSuccessReload'), 'success');
    setTimeout(() => window.location.reload(), 800);
  } catch (error: unknown) {
    showToast(
      t('settings.r2RestoreRemoteFailedWithMessage', {
        message: extractErrorMessage(error, t('settings.r2RestoreFailed')),
      }),
      'error',
    );
  }
};

const downloadRemoteFile = async (file: R2RemoteFile): Promise<void> => {
  if (!file?.path || isDownloading.value) return;
  try {
    const { blob, filename } = await downloadRemoteMutation.mutateAsync(file.path);
    downloadBlobFile(blob, filename || file.name || 'mihub-backup');
    showToast(t('settings.r2DownloadSuccess'), 'success');
  } catch (error: unknown) {
    showToast(
      t('settings.r2DownloadFailedWithMessage', {
        message: extractErrorMessage(error, t('settings.r2DownloadFailed')),
      }),
      'error',
    );
  }
};

const deleteRemoteFile = async (file: R2RemoteFile): Promise<void> => {
  if (!file?.path || isDeleting.value) return;
  const confirmed = await confirmAction({
    message: t('settings.r2DeleteConfirm', { name: file.name || file.path }),
    variant: 'danger',
  });
  if (!confirmed) return;

  try {
    await deleteRemoteMutation.mutateAsync(file.path);
    showToast(t('settings.r2DeleteSuccess'), 'success');
  } catch (error: unknown) {
    showToast(
      t('settings.r2DeleteFailedWithMessage', {
        message: extractErrorMessage(error, t('settings.r2DeleteFailed')),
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
    ? `${window.location.origin}/cron/backup?target=r2&secret=${encodeURIComponent(secret)}`
    : hasSecret
      ? `${window.location.origin}/cron/backup?target=r2&secret=<YOUR_CRON_SECRET>`
      : `${window.location.origin}/cron/backup?target=r2`;
  const copied = await copyTextToClipboard(text);
  showToast(copied ? t('settings.r2CronCopied') : t('settings.r2CronCopyFailed'), copied ? 'success' : 'error');
};
</script>

<template>
  <div class="space-y-5">
    <div class="setting-switch-card">
      <div class="flex items-center gap-1.5 min-w-0">
        <span class="text-xs font-medium text-fg">
          {{ t('settings.r2Enable') }}
        </span>
        <SettingHelpTip :content="t('settings.r2Desc')" />
      </div>
      <Switch
        :aria-label="t('settings.r2Enable')"
        :model-value="Boolean(r2Config.enabled)"
        class="shrink-0"
        @update:model-value="updateR2({ enabled: Boolean($event) })"
      />
    </div>

    <div v-if="r2Config.enabled" class="space-y-5 animate-fade-in-down">
      <div class="space-y-4">
      <div class="grid grid-cols-1 md:grid-cols-2 gap-4">
        <div>
          <Label class="mb-1.5">{{ t('settings.r2AccountId') }}</Label>
          <Input
            :model-value="r2Config.accountId"
            :placeholder="t('settings.r2AccountIdPlaceholder')"
            @update:model-value="updateR2({ accountId: String($event ?? '') })"
          />
        </div>
        <div>
          <Label class="mb-1.5">{{ t('settings.r2Endpoint') }}</Label>
          <Input
            :model-value="r2Config.endpoint"
            :placeholder="t('settings.r2EndpointPlaceholder')"
            @update:model-value="updateR2({ endpoint: String($event ?? '') })"
          />
        </div>
        <div>
          <Label class="mb-1.5">{{ t('settings.r2Bucket') }}</Label>
          <Input
            :model-value="r2Config.bucket"
            :placeholder="t('settings.r2BucketPlaceholder')"
            @update:model-value="updateR2({ bucket: String($event ?? '') })"
          />
        </div>
        <div>
          <Label class="mb-1.5">{{ t('settings.r2Region') }}</Label>
          <Input
            :model-value="r2Config.region"
            placeholder="auto"
            @update:model-value="updateR2({ region: String($event ?? '') })"
          />
        </div>
        <div>
          <Label class="mb-1.5">{{ t('settings.r2AccessKeyId') }}</Label>
          <Input
            :model-value="r2Config.accessKeyId"
            :placeholder="t('settings.r2AccessKeyIdPlaceholder')"
            @update:model-value="updateR2({ accessKeyId: String($event ?? '') })"
          />
        </div>
        <div>
          <Label class="mb-1.5">{{ t('settings.r2SecretAccessKey') }}</Label>
          <Input
            :model-value="r2Config.secretAccessKey"
            :placeholder="
              r2Config.hasSecretAccessKey ? t('settings.r2SecretSavedPlaceholder') : t('settings.r2SecretAccessKeyPlaceholder')
            "
            type="password"
            @update:model-value="updateR2({ secretAccessKey: String($event ?? '') })"
          />
        </div>
      </div>

      <div class="grid grid-cols-1 md:grid-cols-3 gap-4">
        <div>
          <Label class="mb-1.5">{{ t('settings.r2Prefix') }}</Label>
          <Input
            :model-value="r2Config.prefix"
            :placeholder="t('settings.r2PrefixPlaceholder')"
            @update:model-value="updateR2({ prefix: String($event ?? '') })"
          />
        </div>
        <div>
          <Label class="mb-1.5">{{ t('settings.r2FilenameTemplate') }}</Label>
          <Input
            :model-value="r2Config.filenameTemplate"
            placeholder="mihub-backup-{datetime}.json"
            @update:model-value="updateR2({ filenameTemplate: String($event ?? '') })"
          />
        </div>
        <div>
          <Label class="mb-1.5">{{ t('settings.r2RetentionCount') }}</Label>
          <Input
            :model-value="r2Config.retentionCount"
            max="100"
            min="1"
            type="number"
            @update:model-value="updateR2({ retentionCount: Number($event) || 1 })"
          />
        </div>
      </div>
    </div>

      <div class="space-y-5 pt-5 border-t border-line">
        <div class="space-y-3">
          <div class="flex items-center gap-1.5">
            <h4 class="text-xs font-semibold text-fg">
              {{ t('settings.r2BackupScope') }}
            </h4>
            <SettingHelpTip :content="t('settings.r2SecurityHint')" tone="warning" />
          </div>
          <div class="grid grid-cols-1 md:grid-cols-3 gap-3">
            <div class="setting-switch-card">
              <div class="flex items-center gap-1.5 min-w-0">
                <span class="text-xs font-medium text-fg">
                  {{ t('settings.r2IncludeSettings') }}
                </span>
                <SettingHelpTip :content="t('settings.r2IncludeSettingsDesc')" />
              </div>
              <Switch
                :aria-label="t('settings.r2IncludeSettings')"
                :model-value="r2Config.backupScope === 'dataAndSettings'"
                class="shrink-0"
                @update:model-value="updateR2({ backupScope: $event ? 'dataAndSettings' : 'dataOnly' })"
              />
            </div>
            <div class="setting-switch-card">
              <div class="flex items-center gap-1.5 min-w-0">
                <span class="text-xs font-medium text-fg">
                  {{ t('settings.r2IncludeAgentState') }}
                </span>
                <SettingHelpTip :content="t('settings.r2IncludeAgentStateDesc')" />
              </div>
              <Switch
                :aria-label="t('settings.r2IncludeAgentState')"
                :model-value="Boolean(r2Config.includeAgentState)"
                class="shrink-0"
                @update:model-value="updateR2({ includeAgentState: Boolean($event) })"
              />
            </div>
            <div class="setting-switch-card">
              <div class="flex items-center gap-1.5 min-w-0">
                <span class="text-xs font-medium text-fg">
                  {{ t('settings.r2IncludeSqliteBackup') }}
                </span>
                <SettingHelpTip :content="t('settings.r2IncludeSqliteBackupDesc')" />
              </div>
              <Switch
                :aria-label="t('settings.r2IncludeSqliteBackup')"
                :model-value="Boolean(r2Config.includeSqliteBackup)"
                class="shrink-0"
                @update:model-value="updateR2({ includeSqliteBackup: Boolean($event) })"
              />
            </div>
          </div>
        </div>

        <div class="space-y-3 pt-5 border-t border-line">
          <div class="flex items-center gap-1.5">
            <h4 class="text-xs font-semibold text-fg">
              {{ t('settings.r2RequestAutoBackup') }}
            </h4>
            <SettingHelpTip :content="t('settings.r2AutoBackupHint')" />
          </div>
          <div class="grid grid-cols-1 md:grid-cols-2 gap-3 items-center">
            <div class="setting-switch-card">
              <span class="text-xs font-medium text-fg-muted">
                {{ t('settings.r2EnableAutoBackup') }}
              </span>
              <Switch
                :model-value="Boolean(r2Config.autoBackup)"
                class="shrink-0"
                @update:model-value="updateR2({ autoBackup: Boolean($event) })"
              />
            </div>
            <div>
              <Select
                :disabled="!r2Config.autoBackup"
                :model-value="r2Config.interval"
                @update:model-value="updateR2({ interval: String($event) as R2BackupConfig['interval'] })"
              >
                <SelectTrigger>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="hourly">{{ t('settings.r2IntervalHourly') }}</SelectItem>
                  <SelectItem value="daily">{{ t('settings.r2IntervalDaily') }}</SelectItem>
                  <SelectItem value="weekly">{{ t('settings.r2IntervalWeekly') }}</SelectItem>
                  <SelectItem value="monthly">{{ t('settings.r2IntervalMonthly') }}</SelectItem>
                </SelectContent>
              </Select>
            </div>
          </div>
        </div>
      </div>

      <div class="pt-5 border-t border-line space-y-4 text-xs">
        <div class="flex flex-wrap items-center justify-between gap-3">
          <h4 class="text-xs font-semibold text-fg">
            {{ t('settings.r2RecentStatus') }}
          </h4>
          <div class="flex flex-wrap items-center gap-2">
            <Button :disabled="isBackingUp" size="sm" type="button" variant="primary" @click="runBackup">
              {{ isBackingUp ? t('settings.r2BackingUp') : t('settings.r2RunBackup') }}
            </Button>
            <Button
              :disabled="isBackingUpSqlite"
              size="sm"
              type="button"
              variant="secondary"
              @click="runSqliteBackup"
            >
              {{ isBackingUpSqlite ? t('settings.r2BackingUpSqlite') : t('settings.r2BackupSqliteNow') }}
            </Button>
            <Button
              :disabled="isLoadingRemoteFiles"
              size="sm"
              type="button"
              variant="secondary"
              @click="loadRemoteFiles"
            >
              {{ isLoadingRemoteFiles ? t('settings.r2LoadingRemote') : t('settings.r2LoadRemote') }}
            </Button>
            <span aria-hidden="true" class="hidden sm:block h-4 w-px bg-line mx-0.5" />
            <Button :disabled="isTesting" size="sm" type="button" variant="outline" @click="testConnection">
              {{ isTesting ? t('settings.r2Testing') : t('settings.r2TestConnection') }}
            </Button>
            <Button size="sm" type="button" variant="outline" @click="copyCronHint">
              {{ t('settings.r2CopyCron') }}
            </Button>
          </div>
        </div>

        <div class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-3">
          <div class="rounded-md border border-line bg-inset/40 px-3.5 py-2.5 space-y-1">
            <span class="block text-xs text-fg-muted">{{ t('settings.r2LastChecked') }}</span>
            <span :title="r2Config.lastCheckedAt || ''" class="block font-mono text-xs text-fg truncate">
              {{ formatBackupTimestamp(r2Config.lastCheckedAt) || t('settings.r2NotChecked') }}
            </span>
          </div>
          <div class="rounded-md border border-line bg-inset/40 px-3.5 py-2.5 space-y-1">
            <span class="block text-xs text-fg-muted">{{ t('settings.r2LastBackup') }}</span>
            <span :title="r2Config.lastBackupAt || ''" class="block font-mono text-xs text-fg truncate">
              {{ formatBackupTimestamp(r2Config.lastBackupAt) || t('settings.r2NotBackedUp') }}
            </span>
          </div>
          <div class="rounded-md border border-line bg-inset/40 px-3.5 py-2.5 space-y-1">
            <span class="block text-xs text-fg-muted">{{ t('settings.r2LastResult') }}</span>
            <span class="block font-mono text-xs text-fg truncate">
              {{ r2Config.lastBackupStatus || t('settings.r2None') }}
            </span>
          </div>
          <div class="rounded-md border border-line bg-inset/40 px-3.5 py-2.5 space-y-1">
            <span class="block text-xs text-fg-muted">{{ t('settings.r2LastFile') }}</span>
            <span :title="r2Config.lastBackupFile || t('settings.r2None')" class="block font-mono text-xs text-fg truncate">
              {{ r2Config.lastBackupFile || t('settings.r2None') }}
            </span>
          </div>
        </div>
      </div>

      <div v-if="remoteFiles.length" class="pt-6 border-t border-line">
        <h4 class="text-xs font-semibold text-fg mb-3">
          {{ t('settings.r2RemoteFiles') }}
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
                  {{ isSqliteBackupFile(file) ? t('settings.r2FileTypeSqlite') : t('settings.r2FileTypeJson') }}
                </span>
                <span class="text-xs font-mono text-fg-muted break-all">{{ file.name || file.path }}</span>
              </div>
              <div v-if="file.size || file.lastModified || isSqliteBackupFile(file)" class="text-[11px] text-fg-subtle flex items-center gap-2 mt-0.5 flex-wrap">
                <span v-if="file.size">{{ formatBackupFileSize(file.size) }}</span>
                <span v-if="file.lastModified" :title="file.lastModified" class="font-mono">{{ formatBackupTimestamp(file.lastModified) }}</span>
                <span v-if="isSqliteBackupFile(file)" :title="t('settings.r2SqliteRestoreHint')" class="text-fg-muted">
                  {{ t('settings.r2SqliteRestoreHint') }}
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
                {{ t('settings.r2Restore') }}
              </Button>
              <Button
                :disabled="isDownloading"
                size="xs"
                type="button"
                variant="secondary"
                @click="downloadRemoteFile(file)"
              >
                {{ t('settings.r2Download') }}
              </Button>
              <Button
                :disabled="isDeleting"
                size="xs"
                type="button"
                variant="secondary"
                @click="deleteRemoteFile(file)"
              >
                {{ t('settings.r2Delete') }}
              </Button>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

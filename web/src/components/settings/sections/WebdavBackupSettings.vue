<script setup lang="ts">
import { computed } from 'vue';
import type { WebdavBackupConfig, WebdavRemoteFile } from '@/core/types.js';
import { isValidHttpUrlString } from '@/core/utils/url-validators.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { useI18n } from '@/i18n/index.js';
import { confirmAction } from '@/composables/useConfirm.js';
import { DEFAULT_SETTINGS } from '@/constants/default-settings.js';
import { resolveComponentQueryClient } from '@/lib/query-client.js';
import { clearAppDataQueryCache, type AppSettingsConfig } from '@/queries/useAppDataQueries.js';
import {
  useWebdavDeleteRemoteMutation,
  useWebdavDownloadRemoteMutation,
  useWebdavRemoteFilesQuery,
  useWebdavRestoreRemoteMutation,
  useWebdavRunBackupMutation,
  useWebdavRunSqliteBackupMutation,
  useWebdavTestMutation,
} from '@/queries/useWebdavBackupQueries.js';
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

const webdavConfig = computed<WebdavBackupConfig>(() => ({
  ...DEFAULT_SETTINGS.webdavBackup,
  ...props.settings?.webdavBackup,
}));

function updateWebdav(patch: Partial<WebdavBackupConfig>): void {
  emit('update:settings', {
    ...props.settings,
    webdavBackup: {
      ...webdavConfig.value,
      ...patch,
    },
  });
}

const testMutation = useWebdavTestMutation();
const runBackupMutation = useWebdavRunBackupMutation();
const runSqliteBackupMutation = useWebdavRunSqliteBackupMutation();
const restoreRemoteMutation = useWebdavRestoreRemoteMutation();
const downloadRemoteMutation = useWebdavDownloadRemoteMutation();
const deleteRemoteMutation = useWebdavDeleteRemoteMutation();
const remoteFilesQuery = useWebdavRemoteFilesQuery();
const queryClient = resolveComponentQueryClient();

const isTesting = computed(() => testMutation.isPending.value);
const isBackingUp = computed(() => runBackupMutation.isPending.value);
const isBackingUpSqlite = computed(() => runSqliteBackupMutation.isPending.value);
const isRestoring = computed(() => restoreRemoteMutation.isPending.value);
const isDownloading = computed(() => downloadRemoteMutation.isPending.value);
const isDeleting = computed(() => deleteRemoteMutation.isPending.value);
const isLoadingRemoteFiles = computed(() => remoteFilesQuery.isFetching.value);
const remoteFiles = computed<WebdavRemoteFile[]>(() => remoteFilesQuery.data.value ?? []);

const testConnection = async (): Promise<void> => {
  if (isTesting.value) return;
  const config = webdavConfig.value;
  if (!isValidHttpUrlString(config.endpoint || '')) {
    showToast(t('settings.webdavInvalidEndpoint'), 'error');
    return;
  }

  try {
    const result = await testMutation.mutateAsync(config);
    showToast(String(result.message || t('settings.webdavTestSuccess')), 'success');
  } catch (error: unknown) {
    showToast(
      t('settings.webdavTestFailedWithMessage', {
        message: extractErrorMessage(error, t('settings.webdavTestFailed')),
      }),
      'error',
    );
  }
};

const runBackup = async (): Promise<void> => {
  if (isBackingUp.value) return;
  const config = webdavConfig.value;
  const confirmed = await confirmAction({
    message: t('settings.webdavRunBackupConfirm'),
  });
  if (!confirmed) return;

  try {
    const scope = config.backupScope || 'dataOnly';
    const result = await runBackupMutation.mutateAsync({
      scope,
      includeAgentState: Boolean(config.includeAgentState),
      includeSqliteBackup: Boolean(config.includeSqliteBackup),
    });
    updateWebdav({
      lastBackupAt: result.timestamp ?? null,
      lastBackupStatus: 'success',
      lastBackupMessage: result.message || '',
      lastBackupFile: result.file || '',
    });
    if (remoteFiles.value.length > 0) {
      void remoteFilesQuery.refetch();
    }
    showToast(t('settings.webdavBackupSuccess'), 'success');
  } catch (error: unknown) {
    showToast(
      t('settings.webdavBackupFailedWithMessage', {
        message: extractErrorMessage(error, t('settings.webdavBackupFailed')),
      }),
      'error',
    );
  }
};

const runSqliteBackup = async (): Promise<void> => {
  if (isBackingUpSqlite.value) return;
  const confirmed = await confirmAction({
    message: t('settings.webdavSqliteBackupConfirm'),
  });
  if (!confirmed) return;

  try {
    const result = await runSqliteBackupMutation.mutateAsync();
    updateWebdav({
      lastBackupAt: result.timestamp ?? null,
      lastBackupStatus: 'success',
      lastBackupMessage: result.message || '',
      lastBackupFile: result.file || '',
    });
    if (remoteFiles.value.length > 0) {
      void remoteFilesQuery.refetch();
    }
    showToast(t('settings.webdavSqliteBackupSuccess'), 'success');
  } catch (error: unknown) {
    showToast(
      t('settings.webdavSqliteBackupFailedWithMessage', {
        message: extractErrorMessage(error, t('settings.webdavSqliteBackupFailed')),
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
    showToast(t('settings.webdavLoadRemoteSuccess', { count: files.length }), 'success');
  } catch (error: unknown) {
    showToast(
      t('settings.webdavLoadRemoteFailedWithMessage', {
        message: extractErrorMessage(error, t('settings.webdavLoadRemoteFailed')),
      }),
      'error',
    );
  }
};

const restoreRemoteFile = async (file: WebdavRemoteFile): Promise<void> => {
  if (!file?.path || isRestoring.value) return;
  const confirmed = await confirmAction({
    message: t('settings.webdavRestoreRemoteConfirm', { name: file.name || file.path }),
    variant: 'danger',
  });
  if (!confirmed) return;

  try {
    await restoreRemoteMutation.mutateAsync(file.path);
    clearAppDataQueryCache(queryClient);
    showToast(t('settings.webdavRestoreRemoteSuccessReload'), 'success');
    setTimeout(() => window.location.reload(), 800);
  } catch (error: unknown) {
    showToast(
      t('settings.webdavRestoreRemoteFailedWithMessage', {
        message: extractErrorMessage(error, t('settings.webdavRestoreFailed')),
      }),
      'error',
    );
  }
};

const downloadRemoteFile = async (file: WebdavRemoteFile): Promise<void> => {
  if (!file?.path || isDownloading.value) return;
  try {
    const { blob, filename } = await downloadRemoteMutation.mutateAsync(file.path);
    downloadBlobFile(blob, filename || file.name || 'mihub-backup');
    showToast(t('settings.webdavDownloadSuccess'), 'success');
  } catch (error: unknown) {
    showToast(
      t('settings.webdavDownloadFailedWithMessage', {
        message: extractErrorMessage(error, t('settings.webdavDownloadFailed')),
      }),
      'error',
    );
  }
};

const deleteRemoteFile = async (file: WebdavRemoteFile): Promise<void> => {
  if (!file?.path || isDeleting.value) return;
  const confirmed = await confirmAction({
    message: t('settings.webdavDeleteConfirm', { name: file.name || file.path }),
    variant: 'danger',
  });
  if (!confirmed) return;

  try {
    await deleteRemoteMutation.mutateAsync(file.path);
    showToast(t('settings.webdavDeleteSuccess'), 'success');
  } catch (error: unknown) {
    showToast(
      t('settings.webdavDeleteFailedWithMessage', {
        message: extractErrorMessage(error, t('settings.webdavDeleteFailed')),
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
    ? `${window.location.origin}/cron/backup?target=webdav&secret=${encodeURIComponent(secret)}`
    : hasSecret
      ? `${window.location.origin}/cron/backup?target=webdav&secret=<YOUR_CRON_SECRET>`
      : `${window.location.origin}/cron/backup?target=webdav`;
  const copied = await copyTextToClipboard(text);
  showToast(copied ? t('settings.webdavCronCopied') : t('settings.webdavCronCopyFailed'), copied ? 'success' : 'error');
};
</script>

<template>
  <div class="space-y-5">
    <div class="setting-switch-card">
      <div class="flex items-center gap-1.5 min-w-0">
        <span class="text-xs font-medium text-fg">
          {{ t('settings.webdavEnable') }}
        </span>
        <SettingHelpTip :content="t('settings.webdavDesc')" />
      </div>
      <Switch
        :aria-label="t('settings.webdavEnable')"
        :model-value="Boolean(webdavConfig.enabled)"
        class="shrink-0"
        @update:model-value="updateWebdav({ enabled: Boolean($event) })"
      />
    </div>

    <div v-if="webdavConfig.enabled" class="space-y-5 animate-fade-in-down">
      <div class="grid grid-cols-1 md:grid-cols-2 gap-4">
      <div>
        <Label class="mb-1.5">{{ t('settings.webdavEndpoint') }}</Label>
        <Input
          :model-value="webdavConfig.endpoint"
          placeholder="https://dav.example.com/remote.php/dav/files/user"
          @update:model-value="updateWebdav({ endpoint: String($event ?? '') })"
        />
      </div>
      <div>
        <Label class="mb-1.5">{{ t('settings.webdavRemotePath') }}</Label>
        <Input
          :model-value="webdavConfig.remotePath"
          placeholder="/MiHub"
          @update:model-value="updateWebdav({ remotePath: String($event ?? '') })"
        />
      </div>
      <div>
        <Label class="mb-1.5">{{ t('settings.webdavUsername') }}</Label>
        <Input
          :model-value="webdavConfig.username"
          :placeholder="t('settings.webdavUsernamePlaceholder')"
          @update:model-value="updateWebdav({ username: String($event ?? '') })"
        />
      </div>
      <div>
        <Label class="mb-1.5">{{ t('settings.webdavPassword') }}</Label>
        <Input
          :model-value="webdavConfig.password"
          :placeholder="
            webdavConfig.hasPassword ? t('settings.webdavPasswordSavedPlaceholder') : t('settings.webdavPasswordPlaceholder')
          "
          type="password"
          @update:model-value="updateWebdav({ password: String($event ?? '') })"
        />
      </div>
      <div>
        <Label class="mb-1.5">{{ t('settings.webdavFilenameTemplate') }}</Label>
        <Input
          :model-value="webdavConfig.filenameTemplate"
          placeholder="mihub-backup-{datetime}.json"
          @update:model-value="updateWebdav({ filenameTemplate: String($event ?? '') })"
        />
      </div>
      <div>
        <Label class="mb-1.5">{{ t('settings.webdavRetentionCount') }}</Label>
        <Input
          :model-value="webdavConfig.retentionCount"
          max="100"
          min="1"
          type="number"
          @update:model-value="updateWebdav({ retentionCount: Number($event) || 1 })"
        />
      </div>
    </div>

    <div class="space-y-5 pt-5 border-t border-line">
      <div class="space-y-3">
        <div class="flex items-center gap-1.5">
          <h4 class="text-xs font-semibold text-fg">
            {{ t('settings.webdavBackupScope') }}
          </h4>
          <SettingHelpTip :content="t('settings.webdavSecurityHint')" tone="warning" />
        </div>
        <div class="grid grid-cols-1 md:grid-cols-3 gap-3">
          <div class="setting-switch-card">
            <div class="flex items-center gap-1.5 min-w-0">
              <span class="text-xs font-medium text-fg">
                {{ t('settings.webdavIncludeSettings') }}
              </span>
              <SettingHelpTip :content="t('settings.webdavIncludeSettingsDesc')" />
            </div>
            <Switch
              :aria-label="t('settings.webdavIncludeSettings')"
              :model-value="webdavConfig.backupScope === 'dataAndSettings'"
              class="shrink-0"
              @update:model-value="updateWebdav({ backupScope: $event ? 'dataAndSettings' : 'dataOnly' })"
            />
          </div>
          <div class="setting-switch-card">
            <div class="flex items-center gap-1.5 min-w-0">
              <span class="text-xs font-medium text-fg">
                {{ t('settings.webdavIncludeAgentState') }}
              </span>
              <SettingHelpTip :content="t('settings.webdavIncludeAgentStateDesc')" />
            </div>
            <Switch
              :aria-label="t('settings.webdavIncludeAgentState')"
              :model-value="Boolean(webdavConfig.includeAgentState)"
              class="shrink-0"
              @update:model-value="updateWebdav({ includeAgentState: Boolean($event) })"
            />
          </div>
          <div class="setting-switch-card">
            <div class="flex items-center gap-1.5 min-w-0">
              <span class="text-xs font-medium text-fg">
                {{ t('settings.webdavIncludeSqliteBackup') }}
              </span>
              <SettingHelpTip :content="t('settings.webdavIncludeSqliteBackupDesc')" />
            </div>
            <Switch
              :aria-label="t('settings.webdavIncludeSqliteBackup')"
              :model-value="Boolean(webdavConfig.includeSqliteBackup)"
              class="shrink-0"
              @update:model-value="updateWebdav({ includeSqliteBackup: Boolean($event) })"
            />
          </div>
        </div>
      </div>

      <div class="space-y-3 pt-5 border-t border-line">
        <div class="flex items-center gap-1.5">
          <h4 class="text-xs font-semibold text-fg">
            {{ t('settings.webdavRequestAutoBackup') }}
          </h4>
          <SettingHelpTip :content="t('settings.webdavAutoBackupHint')" />
        </div>
        <div class="grid grid-cols-1 md:grid-cols-2 gap-3 items-center">
          <div class="setting-switch-card">
            <span class="text-xs font-medium text-fg-muted">
              {{ t('settings.webdavEnableAutoBackup') }}
            </span>
            <Switch
              :model-value="Boolean(webdavConfig.autoBackup)"
              class="shrink-0"
              @update:model-value="updateWebdav({ autoBackup: Boolean($event) })"
            />
          </div>
          <div>
            <Select
              :disabled="!webdavConfig.autoBackup"
              :model-value="webdavConfig.interval"
              @update:model-value="
                updateWebdav({ interval: String($event) as WebdavBackupConfig['interval'] })
              "
            >
              <SelectTrigger>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="hourly">{{ t('settings.webdavIntervalHourly') }}</SelectItem>
                <SelectItem value="daily">{{ t('settings.webdavIntervalDaily') }}</SelectItem>
                <SelectItem value="weekly">{{ t('settings.webdavIntervalWeekly') }}</SelectItem>
                <SelectItem value="monthly">{{ t('settings.webdavIntervalMonthly') }}</SelectItem>
              </SelectContent>
            </Select>
          </div>
        </div>
      </div>
    </div>

    <div class="pt-5 border-t border-line space-y-4 text-xs">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <h4 class="text-xs font-semibold text-fg">
          {{ t('settings.webdavRecentStatus') }}
        </h4>
        <div class="flex flex-wrap items-center gap-2">
          <Button :disabled="isBackingUp" size="sm" type="button" variant="primary" @click="runBackup">
            {{ isBackingUp ? t('settings.webdavBackingUp') : t('settings.webdavRunBackup') }}
          </Button>
          <Button
            :disabled="isBackingUpSqlite"
            size="sm"
            type="button"
            variant="secondary"
            @click="runSqliteBackup"
          >
            {{ isBackingUpSqlite ? t('settings.webdavBackingUpSqlite') : t('settings.webdavBackupSqliteNow') }}
          </Button>
          <Button
            :disabled="isLoadingRemoteFiles"
            size="sm"
            type="button"
            variant="secondary"
            @click="loadRemoteFiles"
          >
            {{ isLoadingRemoteFiles ? t('settings.webdavLoadingRemote') : t('settings.webdavLoadRemote') }}
          </Button>
          <span aria-hidden="true" class="hidden sm:block h-4 w-px bg-line mx-0.5" />
          <Button :disabled="isTesting" size="sm" type="button" variant="outline" @click="testConnection">
            {{ isTesting ? t('settings.webdavTesting') : t('settings.webdavTestConnection') }}
          </Button>
          <Button size="sm" type="button" variant="outline" @click="copyCronHint">
            {{ t('settings.webdavCopyCron') }}
          </Button>
        </div>
      </div>

      <div class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-3">
        <div class="rounded-md border border-line bg-inset/40 px-3.5 py-2.5 space-y-1">
          <span class="block text-xs text-fg-muted">{{ t('settings.webdavLastChecked') }}</span>
          <span :title="webdavConfig.lastCheckedAt || ''" class="block font-mono text-xs text-fg truncate">
            {{ formatBackupTimestamp(webdavConfig.lastCheckedAt) || t('settings.webdavNotChecked') }}
          </span>
        </div>
        <div class="rounded-md border border-line bg-inset/40 px-3.5 py-2.5 space-y-1">
          <span class="block text-xs text-fg-muted">{{ t('settings.webdavLastBackup') }}</span>
          <span :title="webdavConfig.lastBackupAt || ''" class="block font-mono text-xs text-fg truncate">
            {{ formatBackupTimestamp(webdavConfig.lastBackupAt) || t('settings.webdavNotBackedUp') }}
          </span>
        </div>
        <div class="rounded-md border border-line bg-inset/40 px-3.5 py-2.5 space-y-1">
          <span class="block text-xs text-fg-muted">{{ t('settings.webdavLastResult') }}</span>
          <span class="block font-mono text-xs text-fg truncate">
            {{ webdavConfig.lastBackupStatus || t('settings.webdavNone') }}
          </span>
        </div>
        <div class="rounded-md border border-line bg-inset/40 px-3.5 py-2.5 space-y-1">
          <span class="block text-xs text-fg-muted">{{ t('settings.webdavLastFile') }}</span>
          <span
            :title="webdavConfig.lastBackupFile || t('settings.webdavNone')"
            class="block font-mono text-xs text-fg truncate"
          >
            {{ webdavConfig.lastBackupFile || t('settings.webdavNone') }}
          </span>
        </div>
      </div>
    </div>

    <div v-if="remoteFiles.length" class="pt-6 border-t border-line">
      <h4 class="text-xs font-semibold text-fg mb-3">
        {{ t('settings.webdavRemoteFiles') }}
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
                {{ isSqliteBackupFile(file) ? t('settings.webdavFileTypeSqlite') : t('settings.webdavFileTypeJson') }}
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
              <span v-if="isSqliteBackupFile(file)" :title="t('settings.webdavSqliteRestoreHint')" class="text-fg-muted">
                {{ t('settings.webdavSqliteRestoreHint') }}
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
              {{ t('settings.webdavRestore') }}
            </Button>
            <Button
              :disabled="isDownloading"
              size="xs"
              type="button"
              variant="secondary"
              @click="downloadRemoteFile(file)"
            >
              {{ t('settings.webdavDownload') }}
            </Button>
            <Button
              :disabled="isDeleting"
              size="xs"
              type="button"
              variant="secondary"
              @click="deleteRemoteFile(file)"
            >
              {{ t('settings.webdavDelete') }}
            </Button>
          </div>
        </div>
      </div>
    </div>
    </div>
  </div>
</template>

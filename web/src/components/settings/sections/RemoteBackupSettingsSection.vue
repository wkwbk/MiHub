<script lang="ts" setup>
import { computed, inject } from 'vue';
import type { UseMutationReturnType, UseQueryReturnType } from '@tanstack/vue-query';
import type { RemoteBackupFile } from '@/core/types.js';
import type { RemoteBackupActionResponse, RemoteRunBackupParams } from '@/lib/api/backup.js';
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
import { reloadAfterBackupRestore } from '@/utils/panel-path.js';

function formatBackupTimestamp(iso?: string | null): string {
  const raw = typeof iso === 'string' ? iso.trim() : '';
  if (!raw) return '';
  const date = new Date(raw);
  if (Number.isNaN(date.getTime())) return raw;
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}`;
}

function formatBackupFileSize(bytes?: number): string {
  if (typeof bytes !== 'number' || Number.isNaN(bytes) || bytes <= 0) return '';
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
}

function isSqliteBackupFile(file: { kind?: string; name?: string; path?: string }): boolean {
  if (file.kind === 'sqlite') return true;
  const candidate = (file.name || file.path || '').toLowerCase();
  return candidate.endsWith('.db.gz');
}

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
  provider: string;
  descKey: string;
  cronTarget: 'webdav' | 'r2';
  validateTest: () => string | null;
  isTesting: boolean;
  runTestConnection: () => Promise<RemoteBackupActionResponse>;
  remoteFilesQuery: UseQueryReturnType<RemoteBackupFile[], Error>;
  runBackupMutation: UseMutationReturnType<RemoteBackupActionResponse, Error, RemoteRunBackupParams, unknown>;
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
    showToast(
      String(result.message || t('settings.remoteBackup.testSuccess', { provider: props.provider })),
      'success',
    );
  } catch (error: unknown) {
    showToast(
      t('settings.remoteBackup.testFailedWithMessage', {
        provider: props.provider,
        message: extractErrorMessage(error, t('settings.remoteBackup.testFailed')),
      }),
      'error',
    );
  }
};

const runBackup = async (): Promise<void> => {
  if (isBackingUp.value) return;
  const confirmed = await confirmAction({
    message: t('settings.remoteBackup.runBackupConfirm', { provider: props.provider }),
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
    showToast(t('settings.remoteBackup.backupSuccess', { provider: props.provider }), 'success');
  } catch (error: unknown) {
    showToast(
      t('settings.remoteBackup.backupFailedWithMessage', {
        provider: props.provider,
        message: extractErrorMessage(error, t('settings.remoteBackup.backupFailed')),
      }),
      'error',
    );
  }
};

const runSqliteBackup = async (): Promise<void> => {
  if (isBackingUpSqlite.value) return;
  const confirmed = await confirmAction({
    message: t('settings.remoteBackup.sqliteBackupConfirm', { provider: props.provider }),
  });
  if (!confirmed) return;

  try {
    const result = await props.runSqliteBackupMutation.mutateAsync();
    applySuccessMetadata(result);
    showToast(t('settings.remoteBackup.sqliteBackupSuccess', { provider: props.provider }), 'success');
  } catch (error: unknown) {
    showToast(
      t('settings.remoteBackup.sqliteBackupFailedWithMessage', {
        provider: props.provider,
        message: extractErrorMessage(error, t('settings.remoteBackup.sqliteBackupFailed')),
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
    showToast(
      t('settings.remoteBackup.loadRemoteSuccess', { count: files.length, provider: props.provider }),
      'success',
    );
  } catch (error: unknown) {
    showToast(
      t('settings.remoteBackup.loadRemoteFailedWithMessage', {
        provider: props.provider,
        message: extractErrorMessage(error, t('settings.remoteBackup.loadRemoteFailed')),
      }),
      'error',
    );
  }
};

const restoreRemoteFile = async (file: RemoteBackupFile): Promise<void> => {
  if (!file?.path || isRestoring.value) return;
  const confirmed = await confirmAction({
    message: t('settings.remoteBackup.restoreRemoteConfirm', {
      name: file.name || file.path,
      provider: props.provider,
    }),
    variant: 'danger',
  });
  if (!confirmed) return;

  try {
    const result = await props.restoreRemoteMutation.mutateAsync(file.path);
    clearAppDataQueryCache(queryClient);
    showToast(t('settings.remoteBackup.restoreRemoteSuccessReload'), 'success');
    setTimeout(() => reloadAfterBackupRestore(result?.panelBasePath), 800);
  } catch (error: unknown) {
    showToast(
      t('settings.remoteBackup.restoreRemoteFailedWithMessage', {
        provider: props.provider,
        message: extractErrorMessage(error, t('settings.remoteBackup.restoreFailed')),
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
    showToast(t('settings.remoteBackup.downloadSuccess', { provider: props.provider }), 'success');
  } catch (error: unknown) {
    showToast(
      t('settings.remoteBackup.downloadFailedWithMessage', {
        provider: props.provider,
        message: extractErrorMessage(error, t('settings.remoteBackup.downloadFailed')),
      }),
      'error',
    );
  }
};

const deleteRemoteFile = async (file: RemoteBackupFile): Promise<void> => {
  if (!file?.path || isDeleting.value) return;
  const confirmed = await confirmAction({
    message: t('settings.remoteBackup.deleteConfirm', { name: file.name || file.path, provider: props.provider }),
    variant: 'danger',
  });
  if (!confirmed) return;

  try {
    await props.deleteRemoteMutation.mutateAsync(file.path);
    showToast(t('settings.remoteBackup.deleteSuccess', { provider: props.provider }), 'success');
  } catch (error: unknown) {
    showToast(
      t('settings.remoteBackup.deleteFailedWithMessage', {
        provider: props.provider,
        message: extractErrorMessage(error, t('settings.remoteBackup.deleteFailed')),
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
  showToast(
    copied
      ? t('settings.remoteBackup.cronCopied', { provider: props.provider })
      : t('settings.remoteBackup.cronCopyFailed'),
    copied ? 'success' : 'error',
  );
};
</script>

<template>
  <div class="space-y-5">
    <div class="setting-switch-card">
      <div class="flex items-center gap-1.5 min-w-0">
        <span class="text-xs font-medium text-fg">
          {{ t('settings.remoteBackup.enable', { provider }) }}
        </span>
        <SettingHelpTip :content="t(descKey)" />
      </div>
      <Switch
        :aria-label="t('settings.remoteBackup.enable', { provider })"
        :model-value="Boolean(config.enabled)"
        class="shrink-0"
        @update:model-value="emit('update-config', { enabled: Boolean($event) })"
      />
    </div>

    <Transition name="setting-reveal">
      <div v-if="config.enabled" class="space-y-5">
        <slot name="credentials" />

        <div class="space-y-5 pt-5 border-t border-line">
          <div class="space-y-3">
            <div class="flex items-center gap-1.5">
              <h4 class="text-xs font-semibold text-fg">
                {{ t('settings.remoteBackup.backupScope') }}
              </h4>
              <SettingHelpTip :content="t('settings.remoteBackup.securityHint')" tone="warning" />
            </div>
            <div class="grid grid-cols-1 md:grid-cols-3 gap-3">
              <div class="setting-switch-card">
                <div class="flex items-center gap-1.5 min-w-0">
                  <span class="text-xs font-medium text-fg">
                    {{ t('settings.remoteBackup.includeSettings') }}
                  </span>
                  <SettingHelpTip :content="t('settings.remoteBackup.includeSettingsDesc')" />
                </div>
                <Switch
                  :aria-label="t('settings.remoteBackup.includeSettings')"
                  :model-value="config.backupScope === 'dataAndSettings'"
                  class="shrink-0"
                  @update:model-value="emit('update-config', { backupScope: $event ? 'dataAndSettings' : 'dataOnly' })"
                />
              </div>
              <div class="setting-switch-card">
                <div class="flex items-center gap-1.5 min-w-0">
                  <span class="text-xs font-medium text-fg">
                    {{ t('settings.remoteBackup.includeAgentState') }}
                  </span>
                  <SettingHelpTip :content="t('settings.remoteBackup.includeAgentStateDesc')" />
                </div>
                <Switch
                  :aria-label="t('settings.remoteBackup.includeAgentState')"
                  :model-value="Boolean(config.includeAgentState)"
                  class="shrink-0"
                  @update:model-value="emit('update-config', { includeAgentState: Boolean($event) })"
                />
              </div>
              <div class="setting-switch-card">
                <div class="flex items-center gap-1.5 min-w-0">
                  <span class="text-xs font-medium text-fg">
                    {{ t('settings.remoteBackup.includeSqliteBackup') }}
                  </span>
                  <SettingHelpTip :content="t('settings.remoteBackup.includeSqliteBackupDesc')" />
                </div>
                <Switch
                  :aria-label="t('settings.remoteBackup.includeSqliteBackup')"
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
                {{ t('settings.remoteBackup.requestAutoBackup') }}
              </h4>
              <SettingHelpTip :content="t('settings.remoteBackup.autoBackupHint', { provider })" />
            </div>
            <div class="grid grid-cols-1 md:grid-cols-2 gap-3 items-center">
              <div class="setting-switch-card">
                <span class="text-xs font-medium text-fg-muted">
                  {{ t('settings.remoteBackup.enableAutoBackup') }}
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
                    <SelectItem value="hourly">{{ t('settings.remoteBackup.intervalHourly') }}</SelectItem>
                    <SelectItem value="daily">{{ t('settings.remoteBackup.intervalDaily') }}</SelectItem>
                    <SelectItem value="weekly">{{ t('settings.remoteBackup.intervalWeekly') }}</SelectItem>
                    <SelectItem value="monthly">{{ t('settings.remoteBackup.intervalMonthly') }}</SelectItem>
                  </SelectContent>
                </Select>
              </div>
            </div>
          </div>
        </div>

        <div class="pt-5 border-t border-line space-y-4 text-xs">
          <div class="flex flex-wrap items-center justify-between gap-3">
            <h4 class="text-xs font-semibold text-fg">
              {{ t('settings.remoteBackup.recentStatus') }}
            </h4>
            <div class="flex flex-wrap items-center gap-2">
              <Button :disabled="isBackingUp" size="sm" type="button" variant="default" @click="runBackup">
                {{ isBackingUp ? t('settings.remoteBackup.backingUp') : t('settings.remoteBackup.runBackup') }}
              </Button>
              <Button
                :disabled="isBackingUpSqlite"
                size="sm"
                type="button"
                variant="secondary"
                @click="runSqliteBackup"
              >
                {{
                  isBackingUpSqlite
                    ? t('settings.remoteBackup.backingUpSqlite')
                    : t('settings.remoteBackup.backupSqliteNow')
                }}
              </Button>
              <Button
                :disabled="isLoadingRemoteFiles"
                size="sm"
                type="button"
                variant="secondary"
                @click="loadRemoteFiles"
              >
                {{
                  isLoadingRemoteFiles
                    ? t('settings.remoteBackup.loadingRemote')
                    : t('settings.remoteBackup.loadRemote')
                }}
              </Button>
              <span aria-hidden="true" class="hidden sm:block h-4 w-px bg-line mx-0.5" />
              <Button :disabled="isTesting" size="sm" type="button" variant="outline" @click="testConnection">
                {{ isTesting ? t('settings.remoteBackup.testing') : t('settings.remoteBackup.testConnection') }}
              </Button>
              <Button size="sm" type="button" variant="outline" @click="copyCronHint">
                {{ t('settings.remoteBackup.copyCron') }}
              </Button>
            </div>
          </div>

          <div class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-3">
            <div class="rounded-md border border-line bg-inset/40 px-3.5 py-2.5 space-y-1">
              <span class="block text-xs text-fg-muted">{{ t('settings.remoteBackup.lastChecked') }}</span>
              <span :title="config.lastCheckedAt || ''" class="block font-mono text-xs text-fg truncate">
                {{ formatBackupTimestamp(config.lastCheckedAt) || t('settings.remoteBackup.notChecked') }}
              </span>
            </div>
            <div class="rounded-md border border-line bg-inset/40 px-3.5 py-2.5 space-y-1">
              <span class="block text-xs text-fg-muted">{{ t('settings.remoteBackup.lastBackup') }}</span>
              <span :title="config.lastBackupAt || ''" class="block font-mono text-xs text-fg truncate">
                {{ formatBackupTimestamp(config.lastBackupAt) || t('settings.remoteBackup.notBackedUp') }}
              </span>
            </div>
            <div class="rounded-md border border-line bg-inset/40 px-3.5 py-2.5 space-y-1">
              <span class="block text-xs text-fg-muted">{{ t('settings.remoteBackup.lastResult') }}</span>
              <span class="block font-mono text-xs text-fg truncate">
                {{ config.lastBackupStatus || t('settings.remoteBackup.none') }}
              </span>
            </div>
            <div class="rounded-md border border-line bg-inset/40 px-3.5 py-2.5 space-y-1">
              <span class="block text-xs text-fg-muted">{{ t('settings.remoteBackup.lastFile') }}</span>
              <span
                :title="config.lastBackupFile || t('settings.remoteBackup.none')"
                class="block font-mono text-xs text-fg truncate"
              >
                {{ config.lastBackupFile || t('settings.remoteBackup.none') }}
              </span>
            </div>
          </div>
        </div>

        <div v-if="remoteFiles.length" class="pt-6 border-t border-line">
          <h4 class="text-xs font-semibold text-fg mb-3">
            {{ t('settings.remoteBackup.remoteFiles') }}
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
                    class="inline-flex items-center rounded-sm border px-1.5 py-0.5 text-[10px] font-medium uppercase tracking-wide shrink-0"
                  >
                    {{
                      isSqliteBackupFile(file)
                        ? t('settings.remoteBackup.fileTypeSqlite')
                        : t('settings.remoteBackup.fileTypeJson')
                    }}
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
                  <span
                    v-if="isSqliteBackupFile(file)"
                    :title="t('settings.remoteBackup.sqliteRestoreHint')"
                    class="text-fg-muted"
                  >
                    {{ t('settings.remoteBackup.sqliteRestoreHint') }}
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
                  {{ t('settings.remoteBackup.restore') }}
                </Button>
                <Button
                  :disabled="isDownloading"
                  size="xs"
                  type="button"
                  variant="secondary"
                  @click="downloadRemoteFile(file)"
                >
                  {{ t('settings.remoteBackup.download') }}
                </Button>
                <Button
                  :disabled="isDeleting"
                  size="xs"
                  type="button"
                  variant="secondary"
                  @click="deleteRemoteFile(file)"
                >
                  {{ t('settings.remoteBackup.delete') }}
                </Button>
              </div>
            </div>
          </div>
        </div>
      </div>
    </Transition>
  </div>
</template>

<script lang="ts" setup>
import { computed } from 'vue';
import type { WebdavBackupConfig } from '@/core/types.js';
import { isValidHttpUrlString } from '@/core/utils/url-validators.js';
import { useI18n } from '@/i18n/index.js';
import { DEFAULT_SETTINGS } from '@/constants/default-settings.js';
import type { AppSettingsConfig } from '@/queries/useAppDataQueries.js';
import {
  useWebdavDeleteRemoteMutation,
  useWebdavDownloadRemoteMutation,
  useWebdavRemoteFilesQuery,
  useWebdavRestoreRemoteMutation,
  useWebdavRunBackupMutation,
  useWebdavRunSqliteBackupMutation,
  useWebdavTestMutation,
} from '@/queries/useRemoteBackupQueries.js';
import { Input } from '@/components/ui/input/index.js';
import { Label } from '@/components/ui/label/index.js';
import SecretInput from '@/components/settings/SecretInput.vue';
import RemoteBackupSettingsSection from '@/components/settings/sections/RemoteBackupSettingsSection.vue';

const props = defineProps<{
  settings: AppSettingsConfig;
}>();

const emit = defineEmits<{
  'update:settings': [value: AppSettingsConfig];
}>();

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

const validateTest = (): string | null => {
  if (!isValidHttpUrlString(webdavConfig.value.endpoint || '')) {
    return t('settings.webdavInvalidEndpoint');
  }
  return null;
};
</script>

<template>
  <RemoteBackupSettingsSection
    :config="webdavConfig"
    :delete-remote-mutation="deleteRemoteMutation"
    :download-remote-mutation="downloadRemoteMutation"
    :is-testing="Boolean(testMutation.isPending.value)"
    :remote-files-query="remoteFilesQuery"
    :restore-remote-mutation="restoreRemoteMutation"
    :run-backup-mutation="runBackupMutation"
    :run-sqlite-backup-mutation="runSqliteBackupMutation"
    :run-test-connection="() => testMutation.mutateAsync(webdavConfig)"
    :settings="settings"
    :validate-test="validateTest"
    cron-target="webdav"
    desc-key="settings.webdavDesc"
    provider="WebDAV"
    @update-config="updateWebdav"
  >
    <template #credentials>
      <div>
        <div class="grid grid-cols-1 md:grid-cols-2 gap-4">
          <div class="md:col-span-2">
            <Label class="mb-1.5">{{ t('settings.webdavEndpoint') }}</Label>
            <Input
              :model-value="webdavConfig.endpoint"
              placeholder="https://dav.example.com/remote.php/dav/files/user"
              @update:model-value="updateWebdav({ endpoint: String($event ?? '') })"
            />
          </div>
          <div>
            <div class="flex min-h-5 items-center mb-1.5">
              <Label>{{ t('settings.webdavUsername') }}</Label>
            </div>
            <Input
              :model-value="webdavConfig.username"
              :placeholder="t('settings.webdavUsernamePlaceholder')"
              @update:model-value="updateWebdav({ username: String($event ?? '') })"
            />
          </div>
          <SecretInput
            :label="t('settings.webdavPassword')"
            :model-value="webdavConfig.password"
            :placeholder="
              webdavConfig.hasPassword
                ? t('settings.webdavPasswordSavedPlaceholder')
                : t('settings.webdavPasswordPlaceholder')
            "
            :saved="Boolean(webdavConfig.hasPassword)"
            @update:model-value="updateWebdav({ password: String($event ?? '') })"
          />
        </div>
      </div>

      <div>
        <div class="grid grid-cols-1 md:grid-cols-3 gap-4">
          <div>
            <Label class="mb-1.5">{{ t('settings.webdavRemotePath') }}</Label>
            <Input
              :model-value="webdavConfig.remotePath"
              placeholder="/MiHub"
              @update:model-value="updateWebdav({ remotePath: String($event ?? '') })"
            />
          </div>
          <div>
            <Label class="mb-1.5">{{ t('settings.remoteBackup.filenameTemplate') }}</Label>
            <Input
              :model-value="webdavConfig.filenameTemplate"
              placeholder="mihub-backup-{datetime}.json"
              @update:model-value="updateWebdav({ filenameTemplate: String($event ?? '') })"
            />
          </div>
          <div>
            <Label class="mb-1.5">{{ t('settings.remoteBackup.retentionCount') }}</Label>
            <Input
              :model-value="webdavConfig.retentionCount"
              max="100"
              min="1"
              type="number"
              @update:model-value="updateWebdav({ retentionCount: Number($event) || 1 })"
            />
          </div>
        </div>
      </div>
    </template>
  </RemoteBackupSettingsSection>
</template>

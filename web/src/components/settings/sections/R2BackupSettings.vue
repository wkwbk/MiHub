<script lang="ts" setup>
import { computed, ref, watch } from 'vue';
import { ChevronDown } from '@lucide/vue';
import type { R2BackupConfig } from '@/core/types.js';
import { isValidHttpUrlString } from '@/core/utils/url-validators.js';
import { useI18n } from '@/i18n/index.js';
import { DEFAULT_SETTINGS } from '@/constants/default-settings.js';
import type { AppSettingsConfig } from '@/queries/useAppDataQueries.js';
import {
  useR2DeleteRemoteMutation,
  useR2DownloadRemoteMutation,
  useR2RemoteFilesQuery,
  useR2RestoreRemoteMutation,
  useR2RunBackupMutation,
  useR2RunSqliteBackupMutation,
  useR2TestMutation,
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

const r2Config = computed<R2BackupConfig>(() => ({
  ...DEFAULT_SETTINGS.r2Backup,
  ...props.settings?.r2Backup,
}));

const hasCustomAdvancedConnection = computed(() => {
  const endpoint = (r2Config.value.endpoint || '').trim();
  const region = (r2Config.value.region || '').trim();
  return Boolean(endpoint) || (Boolean(region) && region !== 'auto');
});

const showAdvancedConnection = ref(hasCustomAdvancedConnection.value);

watch(hasCustomAdvancedConnection, (val) => {
  if (val) showAdvancedConnection.value = true;
});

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

const validateTest = (): string | null => {
  const config = r2Config.value;
  const hasEndpoint = (config.endpoint || '').trim() !== '';
  if (hasEndpoint && !isValidHttpUrlString(config.endpoint)) {
    return t('settings.r2MissingEndpointOrAccount');
  }
  if (!hasEndpoint && !(config.accountId || '').trim()) {
    return t('settings.r2MissingEndpointOrAccount');
  }
  if (!(config.bucket || '').trim()) {
    return t('settings.r2MissingBucket');
  }
  return null;
};
</script>

<template>
  <RemoteBackupSettingsSection
    :config="r2Config"
    :delete-remote-mutation="deleteRemoteMutation"
    :download-remote-mutation="downloadRemoteMutation"
    :is-testing="Boolean(testMutation.isPending.value)"
    :remote-files-query="remoteFilesQuery"
    :restore-remote-mutation="restoreRemoteMutation"
    :run-backup-mutation="runBackupMutation"
    :run-sqlite-backup-mutation="runSqliteBackupMutation"
    :run-test-connection="() => testMutation.mutateAsync(r2Config)"
    :settings="settings"
    :validate-test="validateTest"
    cron-target="r2"
    desc-key="settings.r2Desc"
    provider="Cloudflare R2"
    @update-config="updateR2"
  >
    <template #credentials>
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
            <Label class="mb-1.5">{{ t('settings.r2Bucket') }}</Label>
            <Input
              :model-value="r2Config.bucket"
              :placeholder="t('settings.r2BucketPlaceholder')"
              @update:model-value="updateR2({ bucket: String($event ?? '') })"
            />
          </div>
          <div>
            <div class="flex min-h-5 items-center mb-1.5">
              <Label>{{ t('settings.r2AccessKeyId') }}</Label>
            </div>
            <Input
              :model-value="r2Config.accessKeyId"
              :placeholder="t('settings.r2AccessKeyIdPlaceholder')"
              @update:model-value="updateR2({ accessKeyId: String($event ?? '') })"
            />
          </div>
          <SecretInput
            :label="t('settings.r2SecretAccessKey')"
            :model-value="r2Config.secretAccessKey"
            :placeholder="
              r2Config.hasSecretAccessKey
                ? t('settings.r2SecretSavedPlaceholder')
                : t('settings.r2SecretAccessKeyPlaceholder')
            "
            :saved="Boolean(r2Config.hasSecretAccessKey)"
            @update:model-value="updateR2({ secretAccessKey: String($event ?? '') })"
          />
        </div>

        <div>
          <button
            :aria-expanded="showAdvancedConnection"
            class="inline-flex h-7 items-center gap-1 text-xs font-medium text-fg-muted hover:text-fg transition-colors"
            data-testid="r2-advanced-connection-toggle"
            type="button"
            @click="showAdvancedConnection = !showAdvancedConnection"
          >
            <ChevronDown :class="{ 'rotate-180': showAdvancedConnection }" class="h-3.5 w-3.5 transition-transform" />
            <span>{{ t('settings.r2AdvancedToggle') }}</span>
          </button>

          <Transition name="setting-reveal">
            <div v-if="showAdvancedConnection" class="mt-3 grid grid-cols-1 md:grid-cols-2 gap-4">
              <div>
                <Label class="mb-1.5">{{ t('settings.r2Endpoint') }}</Label>
                <Input
                  :model-value="r2Config.endpoint"
                  :placeholder="t('settings.r2EndpointPlaceholder')"
                  @update:model-value="updateR2({ endpoint: String($event ?? '') })"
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
            </div>
          </Transition>
        </div>
      </div>

      <div>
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
            <Label class="mb-1.5">{{ t('settings.remoteBackup.filenameTemplate') }}</Label>
            <Input
              :model-value="r2Config.filenameTemplate"
              placeholder="mihub-backup-{datetime}.json"
              @update:model-value="updateR2({ filenameTemplate: String($event ?? '') })"
            />
          </div>
          <div>
            <Label class="mb-1.5">{{ t('settings.remoteBackup.retentionCount') }}</Label>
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
    </template>
  </RemoteBackupSettingsSection>
</template>

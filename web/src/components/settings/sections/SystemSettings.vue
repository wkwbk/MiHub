<script setup lang="ts">
import { computed } from 'vue';
import type { ExternalApiConfig, ExternalApiToken } from '@/core/types.js';
import { AlertTriangle, Archive, Lock } from '@lucide/vue';
import { useToastStore } from '@/stores/useToastStore.js';
import { Input } from '@/components/ui/input/index.js';
import { Label } from '@/components/ui/label/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import SettingCard from '@/components/settings/SettingCard.vue';
import AdminPasswordCard from '@/components/settings/sections/AdminPasswordCard.vue';
import TwoFactorSettingsCard from '@/components/settings/sections/TwoFactorSettingsCard.vue';
import { useI18n } from '@/i18n/index.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import type { AppSettingsConfig } from '@/queries/useAppDataQueries.js';

const props = defineProps<{
  settings: AppSettingsConfig;
  exportBackup?: (() => unknown) | undefined;
  importBackup?: (() => unknown) | undefined;
  handleReset?: (() => unknown) | undefined;
}>();

const emit = defineEmits<{
  'update:settings': [value: AppSettingsConfig];
}>();

const onExportBackup = () => props.exportBackup?.();
const onImportBackup = () => props.importBackup?.();
const onHandleReset = () => props.handleReset?.();

const { showToast } = useToastStore();
const { t } = useI18n();

const normalizeExternalApi = (raw?: Partial<ExternalApiConfig> | null): ExternalApiConfig => {
  const tokens: ExternalApiToken[] =
    Array.isArray(raw?.tokens) && raw.tokens.length > 0
      ? raw.tokens.map((item, index) => ({
          name: String(item?.name ?? '').trim() || `token-${index + 1}`,
          token: String(item?.token ?? '').trim(),
        }))
      : [{ name: 'default', token: '' }];

  return {
    enabled: Boolean(raw?.enabled),
    tokens,
  };
};

const externalApi = computed<ExternalApiConfig>(() => normalizeExternalApi(props.settings?.externalApi));
const primaryToken = computed<ExternalApiToken>(() => externalApi.value.tokens[0] || { name: 'default', token: '' });

const updateExternalApi = (patch: Partial<ExternalApiConfig>): void => {
  emit('update:settings', {
    ...props.settings,
    externalApi: {
      ...externalApi.value,
      ...patch,
    },
  });
};

const updatePrimaryToken = (patch: Partial<ExternalApiToken>): void => {
  const nextTokens = [...externalApi.value.tokens];
  nextTokens[0] = {
    ...primaryToken.value,
    ...patch,
  };
  updateExternalApi({ tokens: nextTokens });
};

const buildExternalApiToken = (): string => {
  if (globalThis.crypto?.getRandomValues) {
    const bytes = new Uint8Array(18);
    globalThis.crypto.getRandomValues(bytes);
    return Array.from(bytes, (value) => value.toString(16).padStart(2, '0')).join('');
  }
  return `${Math.random().toString(36).slice(2)}${Math.random().toString(36).slice(2)}`;
};

const handleGenerateExternalApiToken = (): void => {
  updatePrimaryToken({ token: buildExternalApiToken() });
  showToast(t('systemSettings.externalApiTokenGenerated'), 'success');
};

const handleCopyExternalApiToken = async (): Promise<void> => {
  const token = primaryToken.value.token || '';
  if (!token) {
    showToast(t('systemSettings.externalApiTokenEmpty'), 'error');
    return;
  }

  const copied = await copyTextToClipboard(token);
  showToast(
    copied ? t('systemSettings.externalApiTokenCopied') : t('systemSettings.copyFailedManual'),
    copied ? 'success' : 'error',
  );
};
</script>

<template>
  <div class="space-y-4">
    <!-- 修改管理员密码 -->
    <AdminPasswordCard />

    <!-- 两步验证 (2FA TOTP) -->
    <TwoFactorSettingsCard />

    <!-- 外部管理 API -->
    <SettingCard :description="t('systemSettings.externalApiDesc')" :title="t('systemSettings.externalApiTitle')">
      <template #icon>
        <Lock class="h-4 w-4" />
      </template>
      <template #actions>
        <Switch
          :model-value="Boolean(externalApi.enabled)"
          @update:model-value="updateExternalApi({ enabled: Boolean($event) })"
        />
      </template>

      <div class="space-y-5">
        <div class="space-y-1.5">
          <p class="text-xs leading-relaxed text-fg-muted">
            {{ t('systemSettings.externalApiHint') }}
          </p>
          <p class="text-xs font-mono leading-relaxed text-fg-muted">
            {{ t('systemSettings.externalApiPathHint') }}
          </p>
        </div>

        <div class="grid gap-6 md:grid-cols-2">
          <div>
            <Label class="mb-1.5">{{ t('systemSettings.externalApiTokenName') }}</Label>
            <Input
              :model-value="primaryToken.name"
              :placeholder="t('systemSettings.externalApiTokenNamePlaceholder')"
              @update:model-value="updatePrimaryToken({ name: String($event ?? '') })"
            />
          </div>
          <div>
            <Label class="mb-1.5">{{ t('systemSettings.externalApiTokenValue') }}</Label>
            <Input
              :model-value="primaryToken.token"
              :placeholder="t('systemSettings.externalApiTokenValuePlaceholder')"
              @update:model-value="updatePrimaryToken({ token: String($event ?? '') })"
            />
          </div>
        </div>

        <div class="flex flex-wrap gap-2.5">
          <button
            class="px-3.5 py-1.5 text-xs font-semibold text-accent-fg rounded-md bg-accent border border-accent hover:opacity-90 transition-colors"
            @click="handleGenerateExternalApiToken"
          >
            {{ t('systemSettings.externalApiGenerateToken') }}
          </button>
          <button
            class="px-3.5 py-1.5 text-xs font-medium rounded-md border border-line bg-transparent text-fg-muted hover:bg-hover hover:text-fg transition-colors"
            @click="handleCopyExternalApiToken"
          >
            {{ t('systemSettings.externalApiCopyToken') }}
          </button>
        </div>
      </div>
    </SettingCard>

    <!-- 备份与恢复 -->
    <SettingCard
      :description="t('systemSettings.backupRestoreDesc')"
      :title="t('systemSettings.backupRestoreTitle')"
      no-margin
    >
      <template #icon>
        <Archive class="h-4 w-4" />
      </template>
      <template #actions>
        <button
          class="px-4 py-1.5 text-xs font-semibold text-accent-fg rounded-md transition-colors disabled:opacity-50 disabled:cursor-not-allowed bg-accent border border-accent hover:opacity-90"
          @click="onExportBackup"
        >
          {{ t('systemSettings.exportBackup') }}
        </button>
        <button
          class="px-4 py-1.5 text-xs font-medium text-fg-muted rounded-md transition-colors disabled:opacity-50 disabled:cursor-not-allowed bg-transparent border border-line hover:bg-hover hover:text-fg"
          @click="onImportBackup"
        >
          {{ t('systemSettings.importBackup') }}
        </button>
      </template>
    </SettingCard>

    <!-- 危险区域 -->
    <SettingCard :description="t('systemSettings.dangerZoneDesc')" :title="t('systemSettings.dangerZoneTitle')" danger>
      <template #icon>
        <AlertTriangle class="h-4 w-4 text-red-400" />
      </template>

      <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
        <div class="space-y-1">
          <h4 class="text-sm font-medium text-fg">
            {{ t('systemSettings.factoryResetTitle') }}
          </h4>
          <p class="text-xs text-fg-muted leading-relaxed">
            <span v-html="t('systemSettings.factoryResetDesc')"></span>
          </p>
        </div>
        <div class="shrink-0">
          <button
            class="px-4 py-1.5 rounded-md text-red-400 text-xs font-semibold border border-red-900/60 bg-transparent hover:bg-red-950/40 hover:text-red-300 transition-colors"
            @click="onHandleReset"
          >
            {{ t('systemSettings.factoryResetTitle') }}
          </button>
        </div>
      </div>
    </SettingCard>
  </div>
</template>

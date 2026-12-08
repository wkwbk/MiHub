<script lang="ts" setup>
import { computed, ref, watch } from 'vue';
import { CloudDownload } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import TabbedSettingCard, { type TabbedSettingCardTab } from '@/components/settings/TabbedSettingCard.vue';
import WebdavBackupSettings from '@/components/settings/sections/WebdavBackupSettings.vue';
import R2BackupSettings from '@/components/settings/sections/R2BackupSettings.vue';
import type { AppSettingsConfig } from '@/queries/useAppDataQueries.js';

const props = defineProps<{
  settings: AppSettingsConfig;
}>();

const emit = defineEmits<{
  'update:settings': [value: AppSettingsConfig];
}>();

const { t } = useI18n();
const initialTab: 'webdav' | 'r2' =
  !props.settings?.webdavBackup?.enabled && Boolean(props.settings?.r2Backup?.enabled) ? 'r2' : 'webdav';
const activeTab = ref<'webdav' | 'r2'>(initialTab);
const r2Mounted = ref(initialTab === 'r2');
const userSelectedTab = ref(false);

watch(
  () => [Boolean(props.settings?.webdavBackup?.enabled), Boolean(props.settings?.r2Backup?.enabled)],
  ([wdEnabled, r2Enabled]) => {
    if (!userSelectedTab.value && !wdEnabled && r2Enabled) {
      activeTab.value = 'r2';
      r2Mounted.value = true;
    }
  },
);

function handleTabChange(val: string): void {
  userSelectedTab.value = true;
  if (val === 'r2') {
    activeTab.value = 'r2';
    r2Mounted.value = true;
  } else {
    activeTab.value = 'webdav';
  }
}

const settingsModel = computed<AppSettingsConfig>({
  get: () => props.settings,
  set: (value: AppSettingsConfig) => emit('update:settings', value),
});

const backupTabs = computed<TabbedSettingCardTab[]>(() => [
  {
    value: 'webdav',
    label: t('settings.cloudBackupTabWebdav'),
    enabled: Boolean(props.settings?.webdavBackup?.enabled),
    testId: 'cloud-backup-subtab-webdav',
  },
  {
    value: 'r2',
    label: t('settings.cloudBackupTabR2'),
    enabled: Boolean(props.settings?.r2Backup?.enabled),
    testId: 'cloud-backup-subtab-r2',
  },
]);
</script>

<template>
  <TabbedSettingCard
    :description="t('settings.cloudBackupDesc')"
    :model-value="activeTab"
    :tabs="backupTabs"
    :title="t('settings.cloudBackupTitle')"
    tabs-test-id="cloud-backup-tabs"
    @update:model-value="handleTabChange"
  >
    <template #icon>
      <CloudDownload class="h-4 w-4" />
    </template>

    <WebdavBackupSettings v-show="activeTab === 'webdav'" v-model:settings="settingsModel" />
    <R2BackupSettings v-if="r2Mounted" v-show="activeTab === 'r2'" v-model:settings="settingsModel" />
  </TabbedSettingCard>
</template>

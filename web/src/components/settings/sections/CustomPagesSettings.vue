<script setup lang="ts">
import { computed, ref } from 'vue';
import { Code2 } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import TabbedSettingCard, { type TabbedSettingCardTab } from '@/components/settings/TabbedSettingCard.vue';
import CustomPageSettings from '@/components/settings/sections/CustomPageSettings.vue';
import PortalCustomPageSettings from '@/components/settings/sections/PortalCustomPageSettings.vue';
import type { AppSettingsConfig } from '@/queries/useAppDataQueries.js';

const props = withDefaults(
  defineProps<{
    settings: AppSettingsConfig;
    isSaving?: boolean;
    saveDisabled?: boolean;
    isActive?: boolean;
  }>(),
  {
    isSaving: false,
    saveDisabled: false,
    isActive: true,
  },
);

const emit = defineEmits<{
  'update:settings': [value: AppSettingsConfig];
  save: [];
}>();

const { t } = useI18n();
const subTab = ref<'public' | 'portal'>('public');
const portalMounted = ref(false);

function handleSubTabChange(val: string): void {
  if (val === 'portal') {
    subTab.value = 'portal';
    portalMounted.value = true;
  } else {
    subTab.value = 'public';
  }
}

const settingsModel = computed<AppSettingsConfig>({
  get: () => props.settings,
  set: (value: AppSettingsConfig) => emit('update:settings', value),
});

const pageTabs = computed<TabbedSettingCardTab[]>(() => [
  {
    value: 'public',
    label: t('settings.customPagesTabPublic'),
    enabled: Boolean(props.settings?.customPage?.enabled),
    testId: 'custom-page-subtab-public',
  },
  {
    value: 'portal',
    label: t('settings.customPagesTabPortal'),
    enabled: Boolean(props.settings?.portalCustomPage?.enabled),
    testId: 'custom-page-subtab-portal',
  },
]);
</script>

<template>
  <TabbedSettingCard
    :description="t('settings.customPagesDesc')"
    :model-value="subTab"
    :tabs="pageTabs"
    :title="t('settings.customPagesTitle')"
    tabs-test-id="custom-pages-tabs"
    @update:model-value="handleSubTabChange"
  >
    <template #icon>
      <Code2 class="h-4 w-4" />
    </template>

    <CustomPageSettings
      v-show="subTab === 'public'"
      v-model:settings="settingsModel"
      :embedded="true"
      :is-active="isActive && subTab === 'public'"
      :is-saving="isSaving"
      :save-disabled="saveDisabled"
      @save="emit('save')"
    />

    <PortalCustomPageSettings
      v-if="portalMounted"
      v-show="subTab === 'portal'"
      v-model:settings="settingsModel"
      :embedded="true"
      :is-active="isActive && subTab === 'portal'"
      :is-saving="isSaving"
      :save-disabled="saveDisabled"
      @save="emit('save')"
    />
  </TabbedSettingCard>
</template>

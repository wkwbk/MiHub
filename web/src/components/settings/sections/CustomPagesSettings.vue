<script lang="ts" setup>
import { computed, ref } from 'vue';
import { Code2 } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import TabbedSettingCard, { type TabbedSettingCardTab } from '@/components/settings/TabbedSettingCard.vue';
import CustomPageEditorSection from '@/components/settings/sections/custom-page/CustomPageEditorSection.vue';
import {
  PORTAL_CUSTOM_PAGE_EDITOR_CONFIG,
  PUBLIC_CUSTOM_PAGE_EDITOR_CONFIG,
} from '@/components/settings/sections/custom-page/useCustomPageEditor.js';
import type { AppSettingsConfig } from '@/queries/useAppDataQueries.js';

withDefaults(
  defineProps<{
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

const settingsModel = defineModel<AppSettingsConfig>('settings', { required: true });

const emit = defineEmits<{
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

const pageTabs = computed<TabbedSettingCardTab[]>(() => [
  {
    value: 'public',
    label: t('settings.customPagesTabPublic'),
    enabled: Boolean(settingsModel.value?.customPage?.enabled),
    testId: 'custom-page-subtab-public',
  },
  {
    value: 'portal',
    label: t('settings.customPagesTabPortal'),
    enabled: Boolean(settingsModel.value?.portalCustomPage?.enabled),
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

    <CustomPageEditorSection
      v-show="subTab === 'public'"
      v-model:settings="settingsModel"
      :config="PUBLIC_CUSTOM_PAGE_EDITOR_CONFIG"
      :is-active="isActive && subTab === 'public'"
      :is-saving="isSaving"
      :save-disabled="saveDisabled"
      @save="emit('save')"
    />

    <CustomPageEditorSection
      v-if="portalMounted"
      v-show="subTab === 'portal'"
      v-model:settings="settingsModel"
      :config="PORTAL_CUSTOM_PAGE_EDITOR_CONFIG"
      :is-active="isActive && subTab === 'portal'"
      :is-saving="isSaving"
      :save-disabled="saveDisabled"
      @save="emit('save')"
    />
  </TabbedSettingCard>
</template>

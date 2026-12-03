<script setup lang="ts">
import { PORTAL_PAGE_TEMPLATES } from '@/constants/portal-page-templates.js';
import { buildPortalCustomPageAiPrompt } from '@/utils/portal-page-ai-prompt.js';
import type { AppSettingsConfig } from '@/queries/useAppDataQueries.js';
import CustomPageEditorSection from './custom-page/CustomPageEditorSection.vue';
import type { CustomPageEditorConfig } from './custom-page/useCustomPageEditor.js';

withDefaults(
  defineProps<{
    settings: AppSettingsConfig;
    isSaving?: boolean;
    saveDisabled?: boolean;
    isActive?: boolean;
    embedded?: boolean;
  }>(),
  {
    isSaving: false,
    saveDisabled: false,
    isActive: true,
    embedded: false,
  },
);

const emit = defineEmits<{
  'update:settings': [value: AppSettingsConfig];
  save: [];
}>();

const portalEditorConfig: CustomPageEditorConfig = {
  mode: 'portal',
  testIdPrefix: 'portal-custom-page',
  titleKey: 'settings.portalCustomPageTitle',
  descKey: 'settings.portalCustomPageDesc',
  enableLabelKey: 'settings.portalCustomPageEnable',
  fullscreenTitleKey: 'settings.portalCustomPageFullscreenTitle',
  templates: PORTAL_PAGE_TEMPLATES,
  showTemplateThumbnail: false,
  placeholderChips: [
    'overview',
    'quick_import',
    'multi_socks',
    'theme_toggle',
    'title',
    'sub_name',
    'remaining_traffic',
    'expire_time',
    'node_count',
    'version',
  ],
  placeholderDocGroups: [
    {
      titleKey: 'settings.customPageComponentPlaceholders',
      items: [
        { key: 'overview', hintKey: 'settings.portalCustomPageOverviewHint' },
        { key: 'quick_import', hintKey: 'settings.portalCustomPageQuickImportHint' },
        { key: 'multi_socks', hintKey: 'settings.portalCustomPageMultiSocksHint' },
        { key: 'theme_toggle', hintKey: 'settings.portalCustomPageThemeToggleHint' },
      ],
    },
    {
      titleKey: 'settings.customPageDataPlaceholders',
      items: [
        { key: 'title', hintKey: 'settings.portalCustomPageTitleHint' },
        { key: 'sub_name', hintKey: 'settings.portalCustomPageSubNameHint' },
        { key: 'remaining_traffic', hintKey: 'settings.portalCustomPageTrafficHint' },
        { key: 'expire_time', hintKey: 'settings.portalCustomPageExpireHint' },
        { key: 'node_count', hintKey: 'settings.portalCustomPageNodeCountHint' },
      ],
    },
  ],
  buildAiPrompt: buildPortalCustomPageAiPrompt,
};
</script>

<template>
  <CustomPageEditorSection
    :config="portalEditorConfig"
    :embedded="embedded"
    :is-active="isActive"
    :is-saving="isSaving"
    :save-disabled="saveDisabled"
    :settings="settings"
    @save="emit('save')"
    @update:settings="emit('update:settings', $event)"
  />
</template>

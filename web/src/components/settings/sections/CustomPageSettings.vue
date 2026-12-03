<script setup lang="ts">
import { CUSTOM_PAGE_TEMPLATES } from '@/constants/custom-page-templates.js';
import { buildCustomPageAiPrompt } from '@/utils/custom-page-ai-prompt.js';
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

const publicEditorConfig: CustomPageEditorConfig = {
  mode: 'public',
  testIdPrefix: 'custom-page',
  titleKey: 'settings.customPageTitle',
  descKey: 'settings.customPageDesc',
  enableLabelKey: 'settings.customPageEnable',
  fullscreenTitleKey: 'settings.customPageFullscreenTitle',
  templates: CUSTOM_PAGE_TEMPLATES,
  showTemplateThumbnail: true,
  placeholderChips: ['profiles', 'announcements', 'hero', 'guestbook', 'theme_toggle', 'node_count', 'profile_count', 'version'],
  placeholderDocGroups: [
    {
      titleKey: 'settings.customPageComponentPlaceholders',
      items: [
        { key: 'profiles', hintKey: 'settings.customPageProfilesHint' },
        { key: 'announcements', hintKey: 'settings.customPageAnnouncementsHint' },
        { key: 'hero', hintKey: 'settings.customPageHeroHint' },
        { key: 'guestbook', hintKey: 'settings.customPageGuestbookHint' },
      ],
    },
    {
      titleKey: 'settings.customPageDataPlaceholders',
      items: [
        { key: 'version', hintKey: 'settings.customPageVersionHint' },
        { key: 'node_count', hintKey: 'settings.customPageNodeCountHint' },
        { key: 'profile_count', hintKey: 'settings.customPageProfileCountHint' },
        { key: 'title', hintKey: 'settings.customPageTitleHint' },
        { key: 'description', hintKey: 'settings.customPageDescriptionHint' },
      ],
    },
  ],
  buildAiPrompt: buildCustomPageAiPrompt,
};
</script>

<template>
  <CustomPageEditorSection
    :config="publicEditorConfig"
    :embedded="embedded"
    :is-active="isActive"
    :is-saving="isSaving"
    :save-disabled="saveDisabled"
    :settings="settings"
    @save="emit('save')"
    @update:settings="emit('update:settings', $event)"
  />
</template>

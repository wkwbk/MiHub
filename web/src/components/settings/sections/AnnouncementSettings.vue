<script lang="ts" setup>
import { computed } from 'vue';
import type { AnnouncementConfig } from '@/core/types.js';
import { Megaphone } from '@lucide/vue';
import DOMPurify from 'dompurify';
import { Input } from '@/components/ui/input/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Textarea } from '@/components/ui/textarea/index.js';
import SettingCard from '@/components/settings/SettingCard.vue';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import { useI18n } from '@/i18n/index.js';
import type { AppSettingsConfig } from '@/queries/useAppDataQueries.js';

const { t } = useI18n();

const props = defineProps<{
  settings: AppSettingsConfig;
}>();

const emit = defineEmits<{
  'update:settings': [value: AppSettingsConfig];
}>();

const defaultAnnouncement: AnnouncementConfig = {
  enabled: false,
  title: '',
  content: '',
  type: 'info',
  dismissible: true,
  updatedAt: null,
};

const announcement = computed<AnnouncementConfig>(() => ({
  ...defaultAnnouncement,
  ...props.settings?.announcement,
}));

const updateAnnouncement = (patch: Partial<AnnouncementConfig>): void => {
  emit('update:settings', {
    ...props.settings,
    announcement: {
      ...announcement.value,
      ...patch,
      updatedAt: new Date().toISOString(),
    },
  });
};

const allowedContentTags = ['b', 'i', 'em', 'strong', 'a', 'p', 'br', 'ul', 'li'];
const allowedContentAttrs = ['href', 'target', 'rel'];

const sanitizedContent = computed(() => {
  const rawContent = announcement.value.content?.trim()
    ? announcement.value.content
    : t('common.announcementFallbackContent');
  return DOMPurify.sanitize(rawContent, {
    ALLOWED_TAGS: allowedContentTags,
    ALLOWED_ATTR: allowedContentAttrs,
  });
});
</script>

<template>
  <!-- 头部说明 & 开关 -->
  <SettingCard
    :description="t('settings.announcementDesc')"
    :no-margin="!announcement.enabled"
    :title="t('settings.announcementTitle')"
    flush
  >
    <template #icon>
      <Megaphone class="h-4 w-4" />
    </template>
    <template #actions>
      <Switch
        :model-value="Boolean(announcement.enabled)"
        @update:model-value="updateAnnouncement({ enabled: Boolean($event) })"
      />
    </template>

    <!-- 内容编辑 -->
    <Transition name="setting-reveal">
      <div v-if="announcement.enabled" class="bezel-sections">
        <div class="space-y-4">
          <div class="grid grid-cols-1 md:grid-cols-2 gap-4">
            <!-- 标题 -->
            <div>
              <label class="block text-xs font-medium text-fg-muted mb-1.5">{{
                t('settings.announcementFieldTitle')
              }}</label>
              <Input
                :model-value="announcement.title"
                :placeholder="t('settings.announcementTitlePlaceholder')"
                type="text"
                @update:model-value="updateAnnouncement({ title: String($event ?? '') })"
              />
            </div>

            <!-- 类型 -->
            <div>
              <label class="block text-xs font-medium text-fg-muted mb-1.5">{{ t('settings.announcementType') }}</label>
              <Select
                :model-value="announcement.type"
                @update:model-value="updateAnnouncement({ type: String($event) as AnnouncementConfig['type'] })"
              >
                <SelectTrigger>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="info">{{ t('settings.announcementInfo') }}</SelectItem>
                  <SelectItem value="success">{{ t('settings.announcementSuccess') }}</SelectItem>
                  <SelectItem value="warning">{{ t('settings.announcementWarning') }}</SelectItem>
                  <SelectItem value="error">{{ t('settings.announcementError') }}</SelectItem>
                </SelectContent>
              </Select>
            </div>
          </div>

          <!-- 内容 -->
          <div>
            <div class="flex items-center gap-1 mb-1.5">
              <label class="block text-xs font-medium text-fg-muted">{{ t('settings.announcementContent') }}</label>
              <SettingHelpTip :content="t('settings.announcementHtmlHint')" />
            </div>
            <div class="relative">
              <Textarea
                :model-value="announcement.content"
                :placeholder="t('settings.announcementContentPlaceholder')"
                class="px-3 py-2 sm:text-sm text-fg font-mono"
                rows="6"
                @update:model-value="updateAnnouncement({ content: String($event ?? '') })"
              />
              <div class="pointer-events-none absolute bottom-2 right-2 text-xs text-fg-subtle font-mono">
                {{ t('settings.announcementHtmlSupported') }}
              </div>
            </div>
          </div>
        </div>

        <!-- 选项 -->
        <div class="flex items-center justify-between gap-4">
          <span class="text-sm font-medium text-fg">{{ t('settings.announcementDismissible') }}</span>
          <Switch
            :model-value="Boolean(announcement.dismissible)"
            class="shrink-0"
            @update:model-value="updateAnnouncement({ dismissible: Boolean($event) })"
          />
        </div>

        <!-- 预览区域 -->
        <div>
          <h4 class="text-xs font-semibold text-fg-muted uppercase tracking-wider mb-3">
            {{ t('settings.announcementPreview') }}
          </h4>
          <div class="bg-canvas/85 rounded-md border border-line p-4">
            <div class="flex items-start gap-2.5">
              <span
                :class="{
                  'bg-sky-500': announcement.type === 'info',
                  'bg-emerald-500': announcement.type === 'success',
                  'bg-amber-500': announcement.type === 'warning',
                  'bg-red-500': announcement.type === 'error',
                }"
                class="h-1.5 w-1.5 rounded-full shrink-0 mt-1.5"
              ></span>
              <div class="flex-1 min-w-0">
                <h3 class="text-sm font-semibold text-fg truncate">
                  {{ announcement.title?.trim() || t('common.announcementFallbackTitle') }}
                </h3>
                <div
                  class="text-xs text-fg-muted mt-1 prose prose-sm prose-invert max-w-none"
                  v-html="sanitizedContent"
                ></div>
              </div>
            </div>
          </div>
        </div>
      </div>
    </Transition>
  </SettingCard>
</template>

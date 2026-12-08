<script lang="ts" setup>
import { computed, ref, watch } from 'vue';
import DOMPurify from 'dompurify';
import { X } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { readRawPreference, writeRawPreference } from '@/utils/local-preference.js';

export interface AnnouncementData {
  title?: string;
  content?: string;
  type?: string;
  dismissible?: boolean;
  updatedAt?: string | number | null;

  [key: string]: unknown;
}

const { t } = useI18n();
const { showToast } = useToastStore();

const props = defineProps<{
  announcement: AnnouncementData;
}>();

const isVisible = ref(true);

const allowedContentTags = ['b', 'i', 'em', 'strong', 'a', 'p', 'br', 'ul', 'li', 'code', 'pre'];
const allowedContentAttrs = ['href', 'target', 'rel', 'class'];

const sanitizedContent = computed(() => {
  const rawContent = props.announcement?.content?.trim()
    ? props.announcement.content
    : t('common.announcementFallbackContent');
  return DOMPurify.sanitize(rawContent, {
    ALLOWED_TAGS: allowedContentTags,
    ALLOWED_ATTR: allowedContentAttrs,
  });
});

const dismiss = (e: MouseEvent): void => {
  e.stopPropagation();
  isVisible.value = false;
  if (props.announcement.updatedAt) {
    // 写失败时必须告知用户：否则下次刷新公告又会出现，看起来像「忽略没生效」。
    const persisted = writeRawPreference(`announcement_dismissed_${props.announcement.updatedAt}`, 'true');
    if (!persisted) showToast(t('errors.preferenceNotSaved'), 'error');
  }
};

const checkVisibility = (): void => {
  if (props.announcement?.dismissible && props.announcement?.updatedAt) {
    const dismissed = readRawPreference(`announcement_dismissed_${props.announcement.updatedAt}`);
    if (dismissed) {
      isVisible.value = false;
    } else {
      isVisible.value = true;
    }
  } else {
    isVisible.value = true;
  }
};

checkVisibility();

watch(
  () => props.announcement,
  () => {
    checkVisibility();
  },
  { deep: true },
);

const typeConfig = computed(() => {
  const types: Record<string, { dot: string }> = {
    info: {
      dot: 'bg-zinc-400',
    },
    success: {
      dot: 'bg-emerald-500',
    },
    warning: {
      dot: 'bg-amber-500',
    },
    error: {
      dot: 'bg-red-500',
    },
  };
  return types[props.announcement.type || 'info'] || types.info;
});
</script>

<template>
  <Transition name="fade-slide">
    <div
      v-if="isVisible"
      class="group relative overflow-hidden transition-[color,background-color,border-color,box-shadow] duration-200 rounded-md border border-line bg-surface card-shadow"
    >
      <div class="relative p-4 sm:p-5 z-10 flex flex-col gap-2">
        <div class="flex items-center justify-between gap-4">
          <div class="flex items-center gap-2 min-w-0">
            <span :class="typeConfig.dot" class="h-1.5 w-1.5 rounded-full shrink-0"></span>
            <h3 class="text-sm font-semibold text-fg truncate">
              {{ announcement.title || t('common.announcementFallbackTitle') }}
            </h3>
          </div>
          <button
            v-if="announcement.dismissible"
            :aria-label="t('common.dismissAnnouncement')"
            :title="t('common.dismissAnnouncement')"
            class="p-1 rounded-md text-fg-muted hover:text-fg hover:bg-hover transition-colors touch-target"
            @click="dismiss"
          >
            <X class="h-4 w-4" />
          </button>
        </div>

        <div
          class="prose prose-sm max-w-none text-xs text-fg-muted leading-relaxed dark:prose-invert pl-3.5"
          v-html="sanitizedContent"
        ></div>

        <div v-if="announcement.updatedAt" class="pt-1 pl-3.5 text-xs font-mono text-fg-subtle flex items-center gap-2">
          {{
            t('common.updatedAt', {
              time: new Date(announcement.updatedAt).toLocaleString(),
            })
          }}
        </div>
      </div>
    </div>
  </Transition>
</template>

<style scoped>
.fade-slide-enter-active,
.fade-slide-leave-active {
  transition: all 0.5s cubic-bezier(0.16, 1, 0.3, 1);
}

.fade-slide-enter-from,
.fade-slide-leave-to {
  opacity: 0;
  transform: translateY(-20px) scale(0.95);
  filter: blur(10px);
}

:deep(.prose) {
  --tw-prose-body: currentColor;
}

:deep(.prose a) {
  color: var(--color-primary-600);
  text-decoration: underline;
  text-underline-offset: 2px;
  font-weight: 600;
}

:deep(.prose code) {
  background: rgba(0, 0, 0, 0.05);
  padding: 2px 4px;
  border-radius: 4px;
  font-size: 0.9em;
}

.dark :deep(.prose code) {
  background: rgba(255, 255, 255, 0.1);
}
</style>

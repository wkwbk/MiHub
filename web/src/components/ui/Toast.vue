<script lang="ts" setup>
import 'vue-sonner/style.css';
import { computed } from 'vue';
import { getActivePinia } from 'pinia';
import { X } from '@lucide/vue';
import { Toaster } from 'vue-sonner';
import { useI18n } from '@/i18n/index.js';
import { useThemeStore } from '@/stores/useThemeStore.js';
import { TIMING } from '@/constants/timing.js';

withDefaults(
  defineProps<{
    hasBottomNav?: boolean;
  }>(),
  {
    hasBottomNav: false,
  },
);

const toasterOffset = { bottom: '16px', right: '16px' };
const mobileOffset = { bottom: '16px', right: '16px', left: '16px' };

const { t } = useI18n();

const activePinia = getActivePinia();
const themeStore = activePinia ? useThemeStore(activePinia) : null;
const resolvedTheme = computed<'light' | 'dark'>(() => {
  if (themeStore) return themeStore.theme;
  if (typeof document !== 'undefined' && document.documentElement.classList.contains('dark')) {
    return 'dark';
  }
  return 'light';
});

const toastOptions = computed(() => ({
  closeButtonAriaLabel: t('common.toastClose'),
  classes: {
    toast: 'mihub-toast toast-surface',
    title: 'mihub-toast-title select-text',
    description: 'mihub-toast-desc select-text',
    closeButton: 'mihub-toast-close',
    icon: 'mihub-toast-icon',
  },
}));
</script>

<template>
  <Teleport to="body">
    <Toaster
      :close-button="true"
      :duration="TIMING.TOAST_DURATION_MS"
      :gap="10"
      :mobile-offset="mobileOffset"
      :offset="toasterOffset"
      position="bottom-right"
      :style="{ zIndex: 'var(--z-toast)' }"
      :theme="resolvedTheme"
      :toast-options="toastOptions"
      :visible-toasts="TIMING.TOAST_MAX_VISIBLE"
      :class="hasBottomNav ? 'mihub-toaster mihub-toaster-with-bottom-nav' : 'mihub-toaster'"
      close-button-position="top-right"
    >
      <template #close-icon>
        <X class="w-3.5 h-3.5 shrink-0" />
      </template>
    </Toaster>
  </Teleport>
</template>

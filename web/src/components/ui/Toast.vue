<script lang="ts" setup>
import 'vue-sonner/style.css';
import { computed } from 'vue';
import { getActivePinia } from 'pinia';
import { X } from '@lucide/vue';
import { Toaster } from 'vue-sonner';
import { useI18n } from '@/i18n/index.js';
import { useThemeStore } from '@/stores/useThemeStore.js';
import { isDesktopApp } from '@/utils/desktop.js';
import { TIMING } from '@/constants/timing.js';

const props = withDefaults(
  defineProps<{
    hasTopBar?: boolean;
  }>(),
  {
    hasTopBar: true,
  },
);

const isDesktop = computed(() => isDesktopApp());
const toasterPosition = computed(() => (isDesktop.value ? 'bottom-right' : 'top-right'));

const toasterOffset = computed(() => {
  if (isDesktop.value) {
    return { bottom: '16px', right: '16px' };
  }
  return {
    top: props.hasTopBar ? 'var(--toast-offset-top)' : 'calc(1rem + env(safe-area-inset-top, 0px))',
    right: '16px',
  };
});

const mobileOffset = computed(() => {
  if (isDesktop.value) {
    return { bottom: '16px', right: '16px', left: '16px' };
  }
  return {
    top: props.hasTopBar ? 'var(--toast-offset-top)' : '16px',
    right: '16px',
    left: '16px',
  };
});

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
      :position="toasterPosition"
      :style="{ zIndex: 'var(--z-toast)' }"
      :theme="resolvedTheme"
      :toast-options="toastOptions"
      :visible-toasts="TIMING.TOAST_MAX_VISIBLE"
      class="mihub-toaster"
      close-button-position="top-right"
    >
      <template #close-icon>
        <X class="w-3.5 h-3.5 shrink-0" />
      </template>
    </Toaster>
  </Teleport>
</template>

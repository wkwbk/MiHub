<script lang="ts" setup>
import { ref, watch } from 'vue';
import { useI18n } from '@/i18n/index.js';
import { extractErrorMessage } from '@/utils/error-handler.js';

const props = withDefaults(
  defineProps<{
    resetKey?: string | number;
  }>(),
  {
    resetKey: '',
  },
);

const { t } = useI18n();

const hasError = ref(false);
const errorMessage = ref('');

const reset = () => {
  hasError.value = false;
  errorMessage.value = '';
};

watch(
  () => props.resetKey,
  () => {
    reset();
  },
);

const handleReload = () => {
  window.location.reload();
};

const errorCaptured = (error: unknown) => {
  hasError.value = true;
  errorMessage.value = extractErrorMessage(error, t('common.routeRenderFailed'));
  return false;
};

defineExpose({ reset, errorCaptured });
</script>

<template>
  <div v-if="hasError" class="w-full py-12 flex flex-col items-center gap-3 text-sm text-fg-muted">
    <div class="text-base font-semibold text-fg">
      {{ t('common.routeLoadError') }}
    </div>
    <div class="max-w-md text-center text-xs text-fg-subtle">{{ errorMessage }}</div>
    <button
      class="h-9 inline-flex items-center justify-center px-4 text-xs font-medium bg-accent hover:opacity-90 text-accent-fg rounded-md transition-opacity cursor-pointer"
      @click="handleReload"
    >
      {{ t('common.reload') }}
    </button>
  </div>
  <slot v-else />
</template>

<script lang="ts">
export default {
  errorCaptured(err: unknown) {
    return (this.$ as { exposed?: { errorCaptured?: (e: unknown) => boolean } } | null)?.exposed?.errorCaptured?.(err);
  },
};
</script>

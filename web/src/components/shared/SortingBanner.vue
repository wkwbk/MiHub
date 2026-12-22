<script lang="ts" setup>
import { useI18n } from '@/i18n/index.js';

defineProps<{
  hint: string;
  bannerTestId?: string;
  buttonTestId?: string;
}>();

const emit = defineEmits<{
  finish: [];
}>();
const { t } = useI18n();
</script>

<template>
  <div
    :data-testid="bannerTestId"
    class="mb-4 flex items-center justify-between gap-3 rounded-md border border-sky-500/30 bg-sky-500/5 px-4 py-2.5 text-xs text-fg"
  >
    <div class="flex min-w-0 flex-1 items-center gap-2">
      <span class="h-1.5 w-1.5 rounded-full bg-sky-500 shrink-0"></span>
      <span>{{ hint }}</span>
    </div>
    <button
      :data-testid="buttonTestId"
      class="h-7 inline-flex items-center justify-center shrink-0 rounded-md border border-sky-500/40 bg-sky-500/10 px-2.5 text-xs font-medium text-sky-300 transition-colors hover:bg-sky-500/20 hover:text-sky-200 cursor-pointer"
      type="button"
      @click="emit('finish')"
    >
      {{ t('actions.finishSort') }}
    </button>
  </div>
</template>

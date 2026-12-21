<script lang="ts" setup>
import { ref, watch, type ComponentPublicInstance } from 'vue';
import type { PublicProfileItem } from '@/core/types.js';
import { Download, X } from '@lucide/vue';
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '@/components/ui/dialog/index.js';
import { useI18n } from '@/i18n/index.js';

const { t } = useI18n();

const props = withDefaults(
  defineProps<{
    profile: PublicProfileItem;
    isExpanded?: boolean;
  }>(),
  {
    isExpanded: false,
  },
);

const emit = defineEmits<{
  close: [];
  download: [];
  'register-canvas': [id: string, el: Element | ComponentPublicInstance | null];
}>();

const canvasRef = ref<HTMLCanvasElement | null>(null);

watch(
  [canvasRef, () => props.profile.id],
  ([el, profileId], prev) => {
    if (prev && prev[1] && prev[1] !== profileId) {
      emit('register-canvas', prev[1], null);
    }
    emit('register-canvas', profileId, el);
  },
  { flush: 'post' },
);
</script>

<template>
  <Dialog
    :open="isExpanded"
    @update:open="
      (open) => {
        if (!open) emit('close');
      }
    "
  >
    <DialogContent class="max-w-sm p-6">
      <button
        :aria-label="t('common.close')"
        class="absolute top-3 right-3 w-8 h-8 flex items-center justify-center rounded-md border border-transparent text-fg-subtle hover:border-line-strong hover:text-fg hover:bg-hover transition-colors"
        type="button"
        @click="emit('close')"
      >
        <X class="w-4 h-4" />
      </button>

      <div class="flex flex-col items-center pt-2">
        <DialogTitle as-child>
          <h4 class="text-base font-semibold text-fg mb-1">
            {{ profile.name }}
          </h4>
        </DialogTitle>
        <DialogDescription as-child>
          <p class="text-xs text-fg-subtle mb-5">
            {{ t('public.scanToImport') }}
          </p>
        </DialogDescription>

        <div class="bg-white p-3 rounded-md shadow-none border border-line w-64 h-64 flex items-center justify-center">
          <canvas ref="canvasRef" class="max-w-full h-auto rounded-sm"></canvas>
        </div>

        <button
          class="mt-6 w-full flex items-center justify-center gap-2 px-5 py-2.5 text-xs font-medium text-accent-fg bg-accent hover:opacity-90 rounded-md transition-colors shadow-none"
          type="button"
          @click="emit('download')"
        >
          <Download class="w-4 h-4" />
          {{ t('public.downloadQr') }}
        </button>
      </div>
    </DialogContent>
  </Dialog>
</template>

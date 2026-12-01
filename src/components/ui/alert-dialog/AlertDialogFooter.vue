<script setup lang="ts">
import type { HTMLAttributes } from 'vue';
import { cn } from '@/lib/utils.js';

const props = defineProps<{
  class?: HTMLAttributes['class'];
}>();
</script>

<template>
  <div
    data-slot="alert-dialog-footer"
    :class="
      cn('modal-chrome-footer px-4 py-3 sm:px-6 sm:py-3.5 flex justify-end items-center gap-2.5 shrink-0', props.class)
    "
  >
    <slot />
  </div>
</template>

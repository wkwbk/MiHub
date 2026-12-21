<script lang="ts" setup>
import type { HTMLAttributes } from 'vue';
import { cn } from '@/lib/cn.js';

const props = defineProps<{
  class?: HTMLAttributes['class'];
}>();
</script>

<template>
  <div
    :class="cn('modal-chrome-footer px-0 pt-2 pb-0.5 flex justify-end items-center gap-2 shrink-0', props.class)"
    data-slot="alert-dialog-footer"
  >
    <slot />
  </div>
</template>

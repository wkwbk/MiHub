<script lang="ts" setup>
import type { HTMLAttributes } from 'vue';
import { cn } from '@/lib/cn.js';

const props = defineProps<{
  class?: HTMLAttributes['class'];
}>();
</script>

<template>
  <div
    :class="cn('modal-chrome-header px-1.5 pt-1.5 pb-2 sm:px-2 sm:pt-2 sm:pb-2.5 shrink-0 text-left', props.class)"
    data-slot="alert-dialog-header"
  >
    <slot />
  </div>
</template>

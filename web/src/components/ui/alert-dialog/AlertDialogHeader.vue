<script lang="ts" setup>
import type { HTMLAttributes } from 'vue';
import { cn } from '@/lib/cn.js';

const props = defineProps<{
  class?: HTMLAttributes['class'];
}>();
</script>

<template>
  <div :class="cn('modal-chrome-header shrink-0 text-left', props.class)" data-slot="alert-dialog-header">
    <slot />
  </div>
</template>

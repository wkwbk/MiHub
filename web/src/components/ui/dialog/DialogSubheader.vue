<script lang="ts" setup>
import type { HTMLAttributes } from 'vue';
import { cn } from '@/lib/cn.js';

const props = defineProps<{
  class?: HTMLAttributes['class'];
}>();
</script>

<template>
  <div :class="cn('shrink-0 pb-1.5', props.class)" data-slot="dialog-subheader">
    <slot />
  </div>
</template>

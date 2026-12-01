<script setup lang="ts">
import type { HTMLAttributes } from 'vue';
import { Label as RekaLabel, type LabelProps, useForwardProps } from 'reka-ui';
import { cn } from '@/lib/utils.js';

const props = defineProps<LabelProps & { class?: HTMLAttributes['class'] }>();
const delegatedProps = useForwardProps(() => {
  const { class: _class, ...rest } = props;
  return rest;
});
</script>

<template>
  <RekaLabel
    v-bind="delegatedProps"
    :class="
      cn(
        'block text-xs font-medium text-fg-muted leading-none peer-disabled:cursor-not-allowed peer-disabled:opacity-70',
        props.class,
      )
    "
  >
    <slot />
  </RekaLabel>
</template>

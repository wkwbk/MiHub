<script lang="ts" setup>
import type { HTMLAttributes } from 'vue';
import { Label as RekaLabel, type LabelProps, useForwardProps } from 'reka-ui';
import { cn } from '@/lib/cn.js';

const props = defineProps<LabelProps & { class?: HTMLAttributes['class'] }>();
const delegatedProps = useForwardProps(() => {
  const { class: _class, ...rest } = props;
  return rest;
});
</script>

<template>
  <RekaLabel
    :class="
      cn(
        'block text-xs font-medium text-fg-muted leading-none peer-disabled:cursor-not-allowed peer-disabled:opacity-70',
        props.class,
      )
    "
    v-bind="delegatedProps"
  >
    <slot />
  </RekaLabel>
</template>

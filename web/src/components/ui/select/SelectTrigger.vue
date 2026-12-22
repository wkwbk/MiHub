<script lang="ts" setup>
import type { SelectTriggerProps } from 'reka-ui';
import { SelectIcon, SelectTrigger, useForwardProps } from 'reka-ui';
import type { HTMLAttributes } from 'vue';
import { ChevronDown } from '@lucide/vue';
import { reactiveOmit } from '@vueuse/core';
import { cva, type VariantProps } from 'class-variance-authority';
import { cn } from '@/lib/cn.js';

const selectTriggerVariants = cva(
  'group flex w-full items-center justify-between rounded-md border border-line bg-inset text-left text-fg whitespace-nowrap shadow-none transition-colors duration-200 hover:border-line-strong focus-visible:border-line-strong focus-visible:outline-none data-[state=open]:border-line-strong data-placeholder:text-fg-subtle disabled:cursor-not-allowed disabled:opacity-50 *:data-[slot=select-value]:line-clamp-1 *:data-[slot=select-value]:flex *:data-[slot=select-value]:items-center *:data-[slot=select-value]:gap-2',
  {
    variants: {
      size: {
        xs: 'h-7 px-2 text-xs gap-1.5',
        sm: 'h-8 px-2.5 text-xs gap-2',
        default: 'h-9 px-3 text-sm gap-2',
        lg: 'h-10 px-3.5 text-sm gap-2',
      },
    },
    defaultVariants: {
      size: 'default',
    },
  },
);

type SelectTriggerVariants = VariantProps<typeof selectTriggerVariants>;

const props = withDefaults(
  defineProps<
    SelectTriggerProps & {
      class?: HTMLAttributes['class'];
      size?: SelectTriggerVariants['size'];
    }
  >(),
  { size: 'default' },
);

const delegatedProps = reactiveOmit(props, 'class', 'size');
const forwardedProps = useForwardProps(delegatedProps);
</script>

<template>
  <SelectTrigger
    :class="cn(selectTriggerVariants({ size }), props.class)"
    :data-size="size"
    data-corner="control"
    data-slot="select-trigger"
    v-bind="forwardedProps"
  >
    <slot />
    <SelectIcon as-child>
      <ChevronDown
        class="h-3.5 w-3.5 shrink-0 text-fg-muted transition-transform duration-200 group-data-[state=open]:rotate-180 group-data-[state=open]:text-fg"
      />
    </SelectIcon>
  </SelectTrigger>
</template>

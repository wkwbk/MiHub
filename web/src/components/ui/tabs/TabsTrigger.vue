<script lang="ts" setup>
import type { TabsTriggerProps } from 'reka-ui';
import { TabsTrigger, useForwardProps } from 'reka-ui';
import type { HTMLAttributes } from 'vue';
import { reactiveOmit } from '@vueuse/core';
import { cva, type VariantProps } from 'class-variance-authority';
import { cn } from '@/lib/cn.js';

const tabsTriggerVariants = cva(
  'inline-flex shrink-0 whitespace-nowrap items-center justify-center font-medium cursor-pointer focus-visible:outline-none disabled:pointer-events-none disabled:opacity-50',
  {
    variants: {
      variant: {
        default:
          'min-h-8 gap-1.5 rounded-sm border border-transparent px-3 py-1.5 text-xs text-fg-muted hover:bg-hover hover:text-fg data-[state=active]:border-line-strong data-[state=active]:bg-active data-[state=active]:text-fg',
        modal:
          'grow gap-1.5 rounded-md border border-transparent px-2.5 py-1.5 sm:px-3 sm:py-1 text-xs text-fg-muted hover:text-fg data-[state=active]:border-[var(--card-inner-border)] data-[state=active]:bg-[var(--surface-modal-active)] data-[state=active]:shadow-[var(--shadow-card-inner)] data-[state=active]:text-fg data-[state=active]:font-semibold',
        surface:
          'min-w-0 gap-1.5 sm:gap-2 rounded-md border border-transparent px-2 sm:px-3 py-2 text-xs sm:text-sm text-fg-muted hover:bg-hover hover:text-fg data-[state=active]:bg-active data-[state=active]:text-fg data-[state=active]:border-line-strong',
        underline:
          'relative inline-flex min-w-0 items-center gap-1.5 h-7 rounded-md border border-transparent px-2.5 text-xs font-medium text-fg-muted transition-colors duration-150 hover:bg-hover hover:text-fg data-[state=active]:border-[var(--card-inner-border)] data-[state=active]:bg-card-inner data-[state=active]:text-fg data-[state=active]:font-semibold data-[state=active]:shadow-[var(--shadow-card-inner)]',
      },
    },
    defaultVariants: {
      variant: 'default',
    },
  },
);

type TabsTriggerVariants = VariantProps<typeof tabsTriggerVariants>;

const props = withDefaults(
  defineProps<
    TabsTriggerProps & {
      variant?: TabsTriggerVariants['variant'];
      class?: HTMLAttributes['class'];
    }
  >(),
  {
    variant: 'default',
    class: undefined,
  },
);

const delegatedProps = reactiveOmit(props, 'class', 'variant');
const forwardedProps = useForwardProps(delegatedProps);
</script>

<template>
  <TabsTrigger
    :class="cn(tabsTriggerVariants({ variant }), props.class)"
    data-slot="tabs-trigger"
    v-bind="forwardedProps"
  >
    <slot />
  </TabsTrigger>
</template>

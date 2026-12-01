<script setup lang="ts">
import type { TabsTriggerProps } from 'reka-ui';
import type { HTMLAttributes } from 'vue';
import { reactiveOmit } from '@vueuse/core';
import { cva, type VariantProps } from 'class-variance-authority';
import { TabsTrigger, useForwardProps } from 'reka-ui';
import { cn } from '@/lib/utils.js';

const tabsTriggerVariants = cva(
  'inline-flex shrink-0 whitespace-nowrap items-center justify-center font-medium cursor-pointer focus-visible:outline-none disabled:pointer-events-none disabled:opacity-50',
  {
    variants: {
      variant: {
        default:
          'gap-1.5 rounded-sm px-2.5 py-1 text-xs text-fg-muted transition-colors hover:text-fg data-[state=active]:bg-active data-[state=active]:text-fg data-[state=active]:font-semibold',
        modal:
          'gap-1.5 rounded-sm px-2.5 py-1.5 sm:px-3 sm:py-1 text-xs text-fg-muted transition-all hover:text-fg data-[state=active]:bg-[var(--surface-modal-active)] data-[state=active]:shadow-[0_1px_2px_rgba(0,0,0,0.08)] dark:data-[state=active]:shadow-[0_1px_3px_rgba(0,0,0,0.4),inset_0_1px_0_rgba(255,255,255,0.08)] data-[state=active]:text-fg',
        surface:
          'min-w-0 gap-1.5 sm:gap-2 rounded-md border border-transparent px-2 sm:px-3 py-2 text-xs sm:text-sm text-fg-muted transition-colors hover:bg-hover hover:text-fg data-[state=active]:bg-active data-[state=active]:text-fg data-[state=active]:border-line-strong data-[state=active]:font-semibold',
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
    data-slot="tabs-trigger"
    v-bind="forwardedProps"
    :class="cn(tabsTriggerVariants({ variant }), props.class)"
  >
    <slot />
  </TabsTrigger>
</template>

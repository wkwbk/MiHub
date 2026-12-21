<script lang="ts" setup>
import type { TabsListProps } from 'reka-ui';
import { TabsList } from 'reka-ui';
import type { HTMLAttributes } from 'vue';
import { reactiveOmit } from '@vueuse/core';
import { cva, type VariantProps } from 'class-variance-authority';
import { cn } from '@/lib/cn.js';

const tabsListVariants = cva('inline-flex items-center', {
  variants: {
    variant: {
      default: 'max-w-full overflow-x-auto no-scrollbar gap-1 rounded-md border border-line bg-inset p-1',
      modal: 'modal-inset-surface max-w-full flex-nowrap gap-0.5 overflow-x-auto no-scrollbar rounded-md p-1',
      surface: 'gap-1 rounded-[var(--mihub-radius-card-inner)] border border-line bg-card-shell p-1',
      underline: 'max-w-full overflow-x-auto no-scrollbar gap-1 bg-transparent p-0',
    },
  },
  defaultVariants: {
    variant: 'default',
  },
});

type TabsListVariants = VariantProps<typeof tabsListVariants>;

const props = withDefaults(
  defineProps<
    TabsListProps & {
      variant?: TabsListVariants['variant'];
      class?: HTMLAttributes['class'];
    }
  >(),
  {
    variant: 'default',
    class: undefined,
  },
);

const delegatedProps = reactiveOmit(props, 'class', 'variant');
</script>

<template>
  <TabsList :class="cn(tabsListVariants({ variant }), props.class)" data-slot="tabs-list" v-bind="delegatedProps">
    <slot />
  </TabsList>
</template>

<script lang="ts" setup>
import type { HTMLAttributes } from 'vue';
import { cn } from '@/lib/cn.js';

const props = withDefaults(
  defineProps<{
    title?: string;
    as?: 'div' | 'section';
    flush?: boolean;
    class?: HTMLAttributes['class'];
    headerClass?: HTMLAttributes['class'];
    bodyClass?: HTMLAttributes['class'];
  }>(),
  {
    title: undefined,
    as: 'div',
    flush: false,
    class: undefined,
    headerClass: undefined,
    bodyClass: undefined,
  },
);
</script>

<template>
  <component :is="as" :class="cn('bezel-section-raw', props.class)" data-slot="dialog-section">
    <div
      v-if="title || $slots.title || $slots.actions"
      :class="
        cn(
          'flex items-center justify-between gap-2 bg-inset/40 border-b border-line-subtle px-3.5 py-2 sm:px-4',
          headerClass,
        )
      "
      data-slot="dialog-section-header"
    >
      <div class="flex items-center gap-1.5 min-w-0">
        <slot name="title">
          <h4 class="text-xs font-semibold text-fg truncate">{{ title }}</h4>
        </slot>
      </div>
      <div v-if="$slots.actions" class="flex items-center gap-1.5 shrink-0">
        <slot name="actions" />
      </div>
    </div>
    <div v-if="!flush && $slots.default" :class="cn('p-3.5 sm:p-4', bodyClass)" data-slot="dialog-section-body">
      <slot />
    </div>
    <slot v-else />
  </component>
</template>

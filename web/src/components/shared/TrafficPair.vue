<script lang="ts" setup>
import type { HTMLAttributes } from 'vue';
import { ArrowDown, ArrowUp } from '@lucide/vue';
import { cn } from '@/lib/cn.js';

const props = withDefaults(
  defineProps<{
    up: string;
    down: string;
    density?: 'default' | 'compact';
    iconClass?: string;
    valueClass?: string;
    class?: HTMLAttributes['class'];
  }>(),
  {
    density: 'default',
    iconClass: 'text-fg-subtle',
    valueClass: '',
    class: undefined,
  },
);
</script>

<template>
  <span
    :class="
      cn(
        'inline-flex items-center font-mono leading-none tabular-nums',
        props.density === 'compact' ? 'gap-2' : 'gap-3',
        props.class,
      )
    "
  >
    <span class="inline-flex items-center gap-1 whitespace-nowrap">
      <ArrowUp :class="iconClass" aria-hidden="true" class="h-3 w-3 shrink-0" />
      <span :class="valueClass">{{ up }}</span>
    </span>
    <span class="inline-flex items-center gap-1 whitespace-nowrap">
      <ArrowDown :class="iconClass" aria-hidden="true" class="h-3 w-3 shrink-0" />
      <span :class="valueClass">{{ down }}</span>
    </span>
  </span>
</template>

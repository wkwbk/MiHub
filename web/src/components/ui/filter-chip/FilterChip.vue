<script lang="ts" setup>
import type { HTMLAttributes } from 'vue';
import type { FilterChipVariants } from '.';
import { filterChipVariants } from '.';
import { cn } from '@/lib/cn.js';

const props = withDefaults(
  defineProps<{
    variant?: FilterChipVariants['variant'];
    size?: FilterChipVariants['size'];
    active?: boolean;
    disabled?: boolean;
    count?: number | string;
    class?: HTMLAttributes['class'];
  }>(),
  {
    variant: 'default',
    size: 'md',
    active: false,
    disabled: false,
    count: undefined,
    class: undefined,
  },
);
</script>

<template>
  <button
    :aria-pressed="variant === 'ghost' ? undefined : active"
    :class="cn(filterChipVariants({ variant, size, active }), props.class)"
    :data-active="active ? '' : undefined"
    :data-size="size"
    :data-variant="variant"
    :disabled="disabled"
    data-corner="control"
    data-slot="filter-chip"
    type="button"
  >
    <slot />
    <span
      v-if="props.count !== undefined && props.count !== null && props.count !== ''"
      class="font-mono text-xs leading-none tabular-nums text-fg-subtle"
      data-slot="filter-chip-count"
    >
      {{ props.count }}
    </span>
  </button>
</template>

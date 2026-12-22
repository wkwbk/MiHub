<script lang="ts" setup>
import type { HTMLAttributes } from 'vue';
import type { FilterChipVariants } from '.';
import { filterChipVariants } from '.';
import { cn } from '@/lib/cn.js';

const props = withDefaults(
  defineProps<{
    variant?: FilterChipVariants['variant'];
    active?: boolean;
    disabled?: boolean;
    class?: HTMLAttributes['class'];
  }>(),
  {
    variant: 'default',
    active: false,
    disabled: false,
    class: undefined,
  },
);
</script>

<template>
  <button
    :aria-pressed="variant === 'ghost' ? undefined : active"
    :class="cn(filterChipVariants({ variant, active }), props.class)"
    :data-active="active ? '' : undefined"
    :data-variant="variant"
    :disabled="disabled"
    data-corner="control"
    data-slot="filter-chip"
    type="button"
  >
    <slot />
  </button>
</template>

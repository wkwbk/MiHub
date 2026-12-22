<script lang="ts" setup>
import type { PrimitiveProps } from 'reka-ui';
import { Primitive } from 'reka-ui';
import type { HTMLAttributes } from 'vue';
import type { BadgeVariants } from '.';
import { badgeVariants } from '.';
import { cn } from '@/lib/cn.js';

interface Props extends PrimitiveProps {
  variant?: BadgeVariants['variant'];
  size?: BadgeVariants['size'];
  interactive?: boolean;
  class?: HTMLAttributes['class'];
}

const props = withDefaults(defineProps<Props>(), {
  as: 'span',
  variant: 'default',
  size: 'sm',
  interactive: false,
});
</script>

<template>
  <Primitive
    :as="as"
    :as-child="asChild"
    :class="cn(badgeVariants({ variant, size, interactive }), props.class)"
    :data-size="size"
    :data-variant="variant"
    :type="as === 'button' ? 'button' : undefined"
    data-corner="control"
    data-slot="badge"
  >
    <slot />
  </Primitive>
</template>

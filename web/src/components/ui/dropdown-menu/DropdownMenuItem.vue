<script lang="ts" setup>
import type { DropdownMenuItemProps } from 'reka-ui';
import { DropdownMenuItem, useForwardProps } from 'reka-ui';
import type { HTMLAttributes } from 'vue';
import { reactiveOmit } from '@vueuse/core';
import { cn } from '@/lib/cn.js';

const props = withDefaults(
  defineProps<
    DropdownMenuItemProps & {
      class?: HTMLAttributes['class'];
      inset?: boolean;
      variant?: 'default' | 'destructive';
    }
  >(),
  {
    variant: 'default',
  },
);

const delegatedProps = reactiveOmit(props, 'inset', 'variant', 'class');

const forwardedProps = useForwardProps(delegatedProps);
</script>

<template>
  <DropdownMenuItem
    :class="
      cn(
        `relative flex cursor-default items-center gap-2 rounded-popover-item px-2 py-1.5 text-sm outline-hidden select-none hover:bg-popover-hover data-[highlighted]:bg-popover-hover focus:bg-popover-hover hover:text-fg data-[highlighted]:text-fg focus:text-fg data-disabled:pointer-events-none data-disabled:opacity-50 data-inset:pl-8 data-[variant=destructive]:text-destructive data-[variant=destructive]:hover:bg-destructive/10 data-[variant=destructive]:data-[highlighted]:bg-destructive/10 data-[variant=destructive]:focus:bg-destructive/10 data-[variant=destructive]:hover:text-destructive data-[variant=destructive]:data-[highlighted]:text-destructive data-[variant=destructive]:focus:text-destructive dark:data-[variant=destructive]:hover:bg-destructive/20 dark:data-[variant=destructive]:data-[highlighted]:bg-destructive/20 dark:data-[variant=destructive]:focus:bg-destructive/20 [&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg:not([class*='size-'])]:size-4 [&_svg:not([class*='text-'])]:text-muted-foreground data-[variant=destructive]:*:[svg]:text-destructive!`,
        props.class,
      )
    "
    :data-inset="inset ? '' : undefined"
    :data-variant="variant"
    data-corner="surface"
    data-slot="dropdown-menu-item"
    v-bind="forwardedProps"
  >
    <slot />
  </DropdownMenuItem>
</template>

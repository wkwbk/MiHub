<script lang="ts" setup>
import type { DropdownMenuContentEmits, DropdownMenuContentProps } from 'reka-ui';
import { DropdownMenuContent, DropdownMenuPortal, injectDropdownMenuRootContext, useForwardProps } from 'reka-ui';
import type { HTMLAttributes } from 'vue';
import { reactiveOmit } from '@vueuse/core';
import { cn } from '@/lib/cn.js';
import { usePopoverOverlayLayer } from '../overlay-stack.js';

defineOptions({
  inheritAttrs: false,
});

const props = withDefaults(defineProps<DropdownMenuContentProps & { class?: HTMLAttributes['class'] }>(), {
  align: 'end',
  sideOffset: 6,
  collisionPadding: 8,
});
const emits = defineEmits<DropdownMenuContentEmits>();

const rootContext = injectDropdownMenuRootContext(null);
const { guardDismiss, handleCloseAutoFocus, resolvedZIndex } = usePopoverOverlayLayer(rootContext, (event) =>
  emits('closeAutoFocus', event),
);

const delegatedProps = reactiveOmit(props, 'class');

const forwarded = useForwardProps(delegatedProps);
</script>

<template>
  <DropdownMenuPortal>
    <DropdownMenuContent
      :class="
        cn(
          'popover-surface text-fg data-[state=open]:animate-in data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=open]:fade-in-0 data-[state=closed]:zoom-out-95 data-[state=open]:zoom-in-95 data-[side=bottom]:slide-in-from-top-2 data-[side=left]:slide-in-from-right-2 data-[side=right]:slide-in-from-left-2 data-[side=top]:slide-in-from-bottom-2 max-h-(--reka-dropdown-menu-content-available-height) min-w-32 origin-(--reka-dropdown-menu-content-transform-origin) overflow-x-hidden overflow-y-auto rounded-lg p-1 outline-none',
          props.class,
        )
      "
      :style="{ zIndex: resolvedZIndex }"
      data-corner="surface"
      data-slot="dropdown-menu-content"
      v-bind="{ ...$attrs, ...forwarded }"
      @close-auto-focus="handleCloseAutoFocus"
      @escape-key-down="guardDismiss($event, () => emits('escapeKeyDown', $event))"
      @focus-outside="guardDismiss($event, () => emits('focusOutside', $event))"
      @interact-outside="guardDismiss($event, () => emits('interactOutside', $event))"
      @open-auto-focus="emits('openAutoFocus', $event)"
      @pointer-down-outside="guardDismiss($event, () => emits('pointerDownOutside', $event))"
    >
      <slot />
    </DropdownMenuContent>
  </DropdownMenuPortal>
</template>

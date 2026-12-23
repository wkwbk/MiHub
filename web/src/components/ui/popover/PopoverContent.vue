<script lang="ts" setup>
import type { PopoverContentEmits, PopoverContentProps } from 'reka-ui';
import { PopoverContent, PopoverPortal, injectPopoverRootContext, useForwardProps } from 'reka-ui';
import type { HTMLAttributes } from 'vue';
import { reactiveOmit } from '@vueuse/core';
import { cn } from '@/lib/cn.js';
import { usePopoverOverlayLayer } from '../overlay-stack.js';

defineOptions({
  inheritAttrs: false,
});

const props = withDefaults(defineProps<PopoverContentProps & { class?: HTMLAttributes['class'] }>(), {
  align: 'end',
  sideOffset: 8,
  collisionPadding: 12,
});
const emits = defineEmits<PopoverContentEmits>();

const rootContext = injectPopoverRootContext(null);
const { guardDismiss, handleCloseAutoFocus, resolvedZIndex } = usePopoverOverlayLayer(rootContext, (event) =>
  emits('closeAutoFocus', event),
);

const delegatedProps = reactiveOmit(props, 'class');

const forwarded = useForwardProps(delegatedProps);
</script>

<template>
  <PopoverPortal>
    <PopoverContent
      :class="
        cn(
          'popover-surface text-fg data-[state=open]:animate-in data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=open]:fade-in-0 data-[state=closed]:zoom-out-95 data-[state=open]:zoom-in-95 data-[side=bottom]:slide-in-from-top-2 data-[side=left]:slide-in-from-right-2 data-[side=right]:slide-in-from-left-2 data-[side=top]:slide-in-from-bottom-2 rounded-lg p-3.5 text-left origin-(--reka-popover-content-transform-origin) outline-hidden',
          props.class,
        )
      "
      :style="{ zIndex: resolvedZIndex }"
      data-corner="surface"
      data-slot="popover-content"
      v-bind="{ ...$attrs, ...forwarded }"
      @close-auto-focus="handleCloseAutoFocus"
      @escape-key-down="guardDismiss($event, () => emits('escapeKeyDown', $event))"
      @focus-outside="guardDismiss($event, () => emits('focusOutside', $event))"
      @interact-outside="guardDismiss($event, () => emits('interactOutside', $event))"
      @open-auto-focus="emits('openAutoFocus', $event)"
      @pointer-down-outside="guardDismiss($event, () => emits('pointerDownOutside', $event))"
    >
      <slot />
    </PopoverContent>
  </PopoverPortal>
</template>

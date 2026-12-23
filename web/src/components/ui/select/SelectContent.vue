<script lang="ts" setup>
import type { SelectContentEmits, SelectContentProps } from 'reka-ui';
import { SelectContent, SelectPortal, SelectViewport, injectSelectRootContext, useForwardProps } from 'reka-ui';
import type { HTMLAttributes } from 'vue';
import { reactiveOmit } from '@vueuse/core';
import { cn } from '@/lib/cn.js';
import { usePopoverOverlayLayer } from '../overlay-stack.js';
import { SelectScrollDownButton, SelectScrollUpButton } from '.';

defineOptions({
  inheritAttrs: false,
});

const props = withDefaults(defineProps<SelectContentProps & { class?: HTMLAttributes['class'] }>(), {
  position: 'popper',
  sideOffset: 6,
  collisionPadding: 8,
  bodyLock: false,
});
const emits = defineEmits<SelectContentEmits>();

const rootContext = injectSelectRootContext(null);
const { guardDismiss, handleCloseAutoFocus, resolvedZIndex } = usePopoverOverlayLayer(rootContext, (event) =>
  emits('closeAutoFocus', event),
);

const delegatedProps = reactiveOmit(props, 'class');

const forwarded = useForwardProps(delegatedProps);
</script>

<template>
  <SelectPortal>
    <SelectContent
      :class="
        cn(
          'popover-surface text-fg data-[state=open]:animate-in data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=open]:fade-in-0 data-[state=closed]:zoom-out-95 data-[state=open]:zoom-in-95 data-[side=bottom]:slide-in-from-top-2 data-[side=left]:slide-in-from-right-2 data-[side=right]:slide-in-from-left-2 data-[side=top]:slide-in-from-bottom-2 relative max-h-(--reka-select-content-available-height) min-w-(--reka-select-trigger-width) overflow-x-hidden overflow-y-auto rounded-lg',
          position === 'popper' &&
            'data-[side=bottom]:translate-y-1 data-[side=left]:-translate-x-1 data-[side=right]:translate-x-1 data-[side=top]:-translate-y-1',
          props.class,
        )
      "
      :style="{ zIndex: resolvedZIndex }"
      data-corner="surface"
      data-slot="select-content"
      v-bind="{ ...$attrs, ...forwarded }"
      @close-auto-focus="handleCloseAutoFocus"
      @escape-key-down="guardDismiss($event, () => emits('escapeKeyDown', $event))"
      @pointer-down-outside="guardDismiss($event, () => emits('pointerDownOutside', $event))"
    >
      <SelectScrollUpButton />
      <SelectViewport
        :class="
          cn(
            'max-h-60 p-1 space-y-0.5',
            position === 'popper' && 'w-full min-w-(--reka-select-trigger-width) scroll-my-1',
          )
        "
      >
        <slot />
      </SelectViewport>
      <SelectScrollDownButton />
    </SelectContent>
  </SelectPortal>
</template>

<script lang="ts" setup>
import type { DialogContentEmits, DialogContentProps } from 'reka-ui';
import { DialogClose, DialogContent, DialogPortal, injectDialogRootContext, useForwardProps } from 'reka-ui';
import type { HTMLAttributes } from 'vue';
import { inject, ref, watch } from 'vue';
import { X } from '@lucide/vue';
import { reactiveOmit } from '@vueuse/core';
import { cva, type VariantProps } from 'class-variance-authority';
import { cn } from '@/lib/cn.js';
import { DIALOG_LAYER_ID_KEY, getDialogStackDepth, resolveDialogZIndex, useOverlayLayer } from '../overlay-stack.js';
import DialogOverlay from './DialogOverlay.vue';

defineOptions({
  inheritAttrs: false,
});

const dialogContentVariants = cva(
  'modal-surface text-fg data-[state=open]:animate-in data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=open]:fade-in-0 data-[state=closed]:zoom-out-95 data-[state=open]:zoom-in-95 fixed top-[50%] left-[50%] z-(--z-modal) flex w-full max-w-[calc(100%-1.5rem)] max-h-[85vh] lg:max-h-[90vh] translate-x-[-50%] translate-y-[-50%] flex-col gap-0 overflow-hidden rounded-lg p-0 text-left duration-200 focus-visible:outline-none',
  {
    variants: {
      size: {
        sm: 'sm:max-w-sm',
        md: 'sm:max-w-md',
        lg: 'sm:max-w-lg',
        xl: 'sm:max-w-xl',
        '2xl': 'sm:max-w-2xl',
        '3xl': 'sm:max-w-3xl',
        '4xl': 'sm:max-w-4xl',
        '5xl': 'sm:max-w-5xl',
        '6xl': 'sm:max-w-6xl',
        '7xl': 'sm:max-w-7xl',
      },
    },
    defaultVariants: {
      size: 'sm',
    },
  },
);

type DialogContentVariants = VariantProps<typeof dialogContentVariants>;

const props = withDefaults(
  defineProps<
    DialogContentProps & {
      class?: HTMLAttributes['class'];
      size?: DialogContentVariants['size'];
      zIndex?: string | number;
      showCloseButton?: boolean;
    }
  >(),
  {
    class: undefined,
    size: 'sm',
    zIndex: 'var(--z-modal)',
    showCloseButton: false,
  },
);
const emits = defineEmits<DialogContentEmits>();

const rootContext = injectDialogRootContext(null);
const layerId = inject(DIALOG_LAYER_ID_KEY, Symbol('dialog-content-layer'));

const isOpen = () => Boolean(rootContext ? rootContext.open.value : true);
const { guardDismiss } = useOverlayLayer('dialog', isOpen, layerId);

const resolvedZIndex = ref<string | number>(props.zIndex);

watch(
  [() => props.zIndex, () => getDialogStackDepth(layerId), isOpen],
  ([baseZIndex, depth, open]) => {
    if (open) {
      resolvedZIndex.value = resolveDialogZIndex(baseZIndex, depth);
    }
  },
  { immediate: true, flush: 'sync' },
);

const delegatedProps = reactiveOmit(props, 'class', 'size', 'zIndex', 'showCloseButton');

const forwarded = useForwardProps(delegatedProps);
</script>

<template>
  <DialogPortal>
    <DialogOverlay :style="{ zIndex: resolvedZIndex }" />
    <DialogContent
      :class="cn(dialogContentVariants({ size }), props.class)"
      :style="{ zIndex: resolvedZIndex }"
      data-slot="dialog-content"
      v-bind="{ ...$attrs, ...forwarded }"
      @close-auto-focus="emits('closeAutoFocus', $event)"
      @escape-key-down="guardDismiss($event, () => emits('escapeKeyDown', $event))"
      @focus-outside="guardDismiss($event, () => emits('focusOutside', $event))"
      @interact-outside="guardDismiss($event, () => emits('interactOutside', $event))"
      @open-auto-focus="emits('openAutoFocus', $event)"
      @pointer-down-outside="guardDismiss($event, () => emits('pointerDownOutside', $event))"
    >
      <slot />

      <DialogClose
        v-if="showCloseButton"
        class="ring-offset-background focus:ring-ring data-[state=open]:bg-accent data-[state=open]:text-muted-foreground absolute top-4 right-4 rounded-xs opacity-70 transition-opacity hover:opacity-100 focus:ring-2 focus:ring-offset-2 focus:outline-hidden disabled:pointer-events-none [&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg:not([class*='size-'])]:size-4"
        data-slot="dialog-close"
      >
        <X />
        <span class="sr-only">Close</span>
      </DialogClose>
    </DialogContent>
  </DialogPortal>
</template>

<script lang="ts" setup>
import type { AlertDialogContentEmits, AlertDialogContentProps } from 'reka-ui';
import {
  AlertDialogContent,
  AlertDialogOverlay,
  AlertDialogPortal,
  injectDialogRootContext,
  useForwardProps,
} from 'reka-ui';
import type { HTMLAttributes } from 'vue';
import { reactiveOmit } from '@vueuse/core';
import { cn } from '@/lib/cn.js';
import { useOverlayLayer } from '../overlay-stack.js';

defineOptions({
  inheritAttrs: false,
});

const props = defineProps<AlertDialogContentProps & { class?: HTMLAttributes['class'] }>();
const emits = defineEmits<AlertDialogContentEmits>();

const rootContext = injectDialogRootContext(null);
const { guardDismiss } = useOverlayLayer('alert-dialog', () => Boolean(rootContext ? rootContext.open.value : true));

const delegatedProps = reactiveOmit(props, 'class');

const forwarded = useForwardProps(delegatedProps);
</script>

<template>
  <AlertDialogPortal>
    <AlertDialogOverlay
      class="data-[state=open]:animate-in data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=open]:fade-in-0 data-[state=closed]:pointer-events-none! fixed inset-0 z-(--z-confirm) bg-black/50 backdrop-blur-sm"
      data-slot="alert-dialog-overlay"
    />
    <AlertDialogContent
      :class="
        cn(
          'modal-surface text-fg data-[state=open]:animate-in data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=open]:fade-in-0 data-[state=closed]:zoom-out-95 data-[state=open]:zoom-in-95 fixed top-[50%] left-[50%] z-(--z-confirm) flex w-full max-w-[calc(100%-2rem)] max-h-[85vh] translate-x-[-50%] translate-y-[-50%] flex-col gap-0 overflow-hidden rounded-lg p-0 text-left duration-200 focus-visible:outline-none sm:max-w-sm',
          props.class,
        )
      "
      data-slot="alert-dialog-content"
      v-bind="{ ...$attrs, ...forwarded }"
      @close-auto-focus="emits('closeAutoFocus', $event)"
      @escape-key-down="guardDismiss($event, () => emits('escapeKeyDown', $event))"
      @focus-outside="guardDismiss($event, () => emits('focusOutside', $event))"
      @interact-outside="guardDismiss($event, () => emits('interactOutside', $event))"
      @open-auto-focus="emits('openAutoFocus', $event)"
      @pointer-down-outside="guardDismiss($event, () => emits('pointerDownOutside', $event))"
    >
      <slot />
    </AlertDialogContent>
  </AlertDialogPortal>
</template>

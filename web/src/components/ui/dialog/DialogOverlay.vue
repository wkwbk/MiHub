<script lang="ts" setup>
import type { DialogOverlayProps } from 'reka-ui';
import { DialogOverlay } from 'reka-ui';
import type { HTMLAttributes } from 'vue';
import { reactiveOmit } from '@vueuse/core';
import { cn } from '@/lib/cn.js';

const props = defineProps<DialogOverlayProps & { class?: HTMLAttributes['class'] }>();

const delegatedProps = reactiveOmit(props, 'class');
</script>

<template>
  <DialogOverlay
    :class="
      cn(
        'data-[state=open]:animate-in data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=open]:fade-in-0 data-[state=closed]:pointer-events-none! fixed inset-0 z-(--z-modal) bg-black/75 backdrop-blur-sm',
        props.class,
      )
    "
    data-slot="dialog-overlay"
    v-bind="delegatedProps"
  >
    <slot />
  </DialogOverlay>
</template>

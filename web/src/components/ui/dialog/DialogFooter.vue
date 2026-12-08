<script lang="ts" setup>
import type { HTMLAttributes } from 'vue';
import { cn } from '@/lib/cn.js';
import { DialogClose } from 'reka-ui';
import { Button } from '@/components/ui/button/index.js';

const props = withDefaults(
  defineProps<{
    class?: HTMLAttributes['class'];
    showCloseButton?: boolean;
  }>(),
  {
    showCloseButton: false,
  },
);
</script>

<template>
  <div
    :class="
      cn('modal-chrome-footer px-4 py-3 sm:px-6 sm:py-3.5 flex justify-end items-center gap-2.5 shrink-0', props.class)
    "
    data-slot="dialog-footer"
  >
    <slot />
    <DialogClose v-if="showCloseButton" as-child>
      <Button variant="outline"> Close</Button>
    </DialogClose>
  </div>
</template>

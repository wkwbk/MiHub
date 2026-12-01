<script setup lang="ts">
import type { AlertDialogCancelProps } from 'reka-ui';
import type { HTMLAttributes } from 'vue';
import { reactiveOmit } from '@vueuse/core';
import { cn } from '@/lib/utils.js';
import { AlertDialogCancel } from 'reka-ui';
import { buttonVariants } from '@/components/ui/button/index.js';

const props = defineProps<AlertDialogCancelProps & { class?: HTMLAttributes['class'] }>();

const delegatedProps = reactiveOmit(props, 'class');
</script>

<template>
  <AlertDialogCancel
    v-bind="delegatedProps"
    :class="cn(buttonVariants({ variant: 'secondary', size: 'md' }), props.class)"
  >
    <slot />
  </AlertDialogCancel>
</template>

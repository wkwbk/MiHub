<script lang="ts" setup>
import type { AlertDialogCancelProps } from 'reka-ui';
import { AlertDialogCancel } from 'reka-ui';
import type { HTMLAttributes } from 'vue';
import { reactiveOmit } from '@vueuse/core';
import { cn } from '@/lib/cn.js';
import { buttonVariants } from '@/components/ui/button/index.js';

const props = defineProps<AlertDialogCancelProps & { class?: HTMLAttributes['class'] }>();

const delegatedProps = reactiveOmit(props, 'class');
</script>

<template>
  <AlertDialogCancel
    :class="cn(buttonVariants({ variant: 'secondary', size: 'default' }), props.class)"
    v-bind="delegatedProps"
  >
    <slot />
  </AlertDialogCancel>
</template>

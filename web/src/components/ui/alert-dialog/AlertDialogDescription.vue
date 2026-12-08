<script lang="ts" setup>
import type { AlertDialogDescriptionProps } from 'reka-ui';
import { AlertDialogDescription } from 'reka-ui';
import type { HTMLAttributes } from 'vue';
import { reactiveOmit } from '@vueuse/core';
import { cn } from '@/lib/cn.js';

const props = defineProps<AlertDialogDescriptionProps & { class?: HTMLAttributes['class'] }>();

const delegatedProps = reactiveOmit(props, 'class');
</script>

<template>
  <AlertDialogDescription
    :class="cn('text-sm text-fg-muted leading-relaxed', props.class)"
    data-slot="alert-dialog-description"
    v-bind="delegatedProps"
  >
    <slot />
  </AlertDialogDescription>
</template>

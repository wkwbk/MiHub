<script lang="ts" setup>
import type { HTMLAttributes } from 'vue';
import { useVModel } from '@vueuse/core';
import { cn } from '@/lib/cn.js';

const props = defineProps<{
  class?: HTMLAttributes['class'];
  defaultValue?: string | number | null;
  modelValue?: string | number | null;
}>();

const emits = defineEmits<{
  (e: 'update:modelValue', payload: string | number): void;
}>();

const modelValue = useVModel(props, 'modelValue', emits, {
  passive: true,
  defaultValue: props.defaultValue,
});
</script>

<template>
  <textarea
    v-model="modelValue"
    :class="
      cn(
        'flex field-sizing-content min-h-15 w-full rounded-md border border-line bg-inset px-3 py-2 text-sm text-fg placeholder:text-fg-subtle shadow-none transition-colors duration-200 outline-none hover:border-line-strong focus:border-line-strong focus-visible:outline-none disabled:cursor-not-allowed disabled:opacity-50 aria-invalid:ring-destructive/20 dark:aria-invalid:ring-destructive/40 aria-invalid:border-destructive',
        props.class,
      )
    "
    data-corner="control"
    data-slot="textarea"
    spellcheck="false"
  />
</template>

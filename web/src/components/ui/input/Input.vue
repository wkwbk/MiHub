<script lang="ts" setup>
import { type HTMLAttributes, ref } from 'vue';
import { useVModel } from '@vueuse/core';
import { cn } from '@/lib/cn.js';

const inputEl = ref<HTMLInputElement | null>(null);

defineExpose({
  focus: () => inputEl.value?.focus(),
});

const props = defineProps<{
  defaultValue?: string | number | null;
  modelValue?: string | number | null;
  class?: HTMLAttributes['class'];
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
  <input
    ref="inputEl"
    v-model="modelValue"
    :class="
      cn(
        'flex h-9 w-full min-w-0 rounded-md border border-line bg-inset px-3 py-1.5 text-sm text-fg placeholder:text-fg-subtle file:text-fg selection:bg-primary selection:text-primary-foreground shadow-none transition-colors duration-200 outline-none file:inline-flex file:h-7 file:border-0 file:bg-transparent file:text-sm file:font-medium hover:border-line-strong focus:border-line-strong focus-visible:outline-none disabled:pointer-events-none disabled:cursor-not-allowed disabled:opacity-50 aria-invalid:ring-destructive/20 dark:aria-invalid:ring-destructive/40 aria-invalid:border-destructive',
        props.class,
      )
    "
    data-slot="input"
    spellcheck="false"
  />
</template>

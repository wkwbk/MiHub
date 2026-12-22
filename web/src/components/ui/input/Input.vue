<script lang="ts" setup>
import { type HTMLAttributes, ref } from 'vue';
import { useVModel } from '@vueuse/core';
import type { InputVariants } from '.';
import { inputVariants } from '.';
import { cn } from '@/lib/cn.js';

const inputEl = ref<HTMLInputElement | null>(null);

defineExpose({
  focus: () => inputEl.value?.focus(),
});

const props = withDefaults(
  defineProps<{
    defaultValue?: string | number | null;
    modelValue?: string | number | null;
    size?: InputVariants['size'];
    class?: HTMLAttributes['class'];
  }>(),
  {
    size: 'default',
  },
);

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
    :class="cn(inputVariants({ size }), props.class)"
    :data-size="size"
    data-corner="control"
    data-slot="input"
    spellcheck="false"
  />
</template>

<script lang="ts" setup>
import { type HTMLAttributes, ref } from 'vue';
import { Search, X } from '@lucide/vue';
import { cn } from '@/lib/cn.js';

const props = withDefaults(
  defineProps<{
    modelValue?: string;
    placeholder?: string;
    ariaLabel?: string;
    clearLabel?: string;
    disabled?: boolean;
    countText?: string;
    inputTestId?: string;
    clearTestId?: string;
    class?: HTMLAttributes['class'];
  }>(),
  {
    modelValue: '',
    placeholder: '',
    ariaLabel: undefined,
    clearLabel: 'Clear',
    disabled: false,
    countText: undefined,
    inputTestId: undefined,
    clearTestId: undefined,
    class: undefined,
  },
);

const emit = defineEmits<{
  'update:modelValue': [value: string];
  clear: [];
}>();

const inputEl = ref<HTMLInputElement | null>(null);

defineExpose({
  focus: () => inputEl.value?.focus(),
});

function handleInput(event: Event): void {
  const target = event.target as HTMLInputElement | null;
  emit('update:modelValue', target?.value ?? '');
}

function handleClear(): void {
  emit('update:modelValue', '');
  emit('clear');
}
</script>

<template>
  <div :class="cn('bezel-toolbar-bar relative flex h-8 items-center', props.class)" data-corner="surface" data-slot="search-input">
    <Search
      aria-hidden="true"
      class="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-fg-subtle"
    />
    <input
      ref="inputEl"
      :aria-label="ariaLabel || placeholder || undefined"
      :class="countText ? 'pr-24' : 'pr-9'"
      :data-testid="inputTestId"
      :disabled="disabled"
      :placeholder="placeholder"
      :value="modelValue"
      class="w-full h-full rounded-md border-0 bg-transparent pl-9 text-xs text-fg outline-none transition disabled:cursor-not-allowed disabled:opacity-50 placeholder:text-fg-subtle"
      data-corner="control"
      spellcheck="false"
      type="text"
      @input="handleInput"
    />
    <div v-if="modelValue" class="absolute right-2.5 top-1/2 flex -translate-y-1/2 items-center gap-1.5">
      <span v-if="countText" class="pointer-events-none text-xs font-mono text-fg-muted">
        {{ countText }}
      </span>
      <button
        :aria-label="clearLabel"
        :data-testid="clearTestId"
        class="rounded p-0.5 text-fg-muted transition-colors hover:bg-hover hover:text-fg cursor-pointer"
        data-corner="control"
        type="button"
        @click="handleClear"
      >
        <X aria-hidden="true" class="h-3.5 w-3.5" />
      </button>
    </div>
  </div>
</template>

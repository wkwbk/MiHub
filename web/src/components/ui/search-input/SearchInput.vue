<script lang="ts" setup>
import { computed, type HTMLAttributes, ref } from 'vue';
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
    size?: 'xs' | 'sm' | 'md';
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
    size: 'sm',
    inputTestId: undefined,
    clearTestId: undefined,
    class: undefined,
  },
);

const sizeClasses = computed(() => {
  if (props.size === 'xs') {
    return {
      wrapper: 'h-7',
      icon: 'left-2.5 h-3.5 w-3.5',
      input: 'pl-8 text-xs',
    };
  }
  if (props.size === 'md') {
    return {
      wrapper: 'h-9',
      icon: 'left-3 h-4 w-4',
      input: 'pl-9 text-sm',
    };
  }
  return {
    wrapper: 'h-8',
    icon: 'left-3 h-4 w-4',
    input: 'pl-9 text-xs',
  };
});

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
  <div
    :class="cn('bezel-well relative flex items-center', sizeClasses.wrapper, props.class)"
    :data-size="size"
    data-corner="surface"
    data-slot="search-input"
  >
    <Search
      :class="sizeClasses.icon"
      aria-hidden="true"
      class="pointer-events-none absolute top-1/2 -translate-y-1/2 text-fg-subtle"
    />
    <input
      ref="inputEl"
      :aria-label="ariaLabel || placeholder || undefined"
      :class="[sizeClasses.input, modelValue ? (countText ? 'pr-20' : 'pr-8') : 'pr-3']"
      :data-testid="inputTestId"
      :disabled="disabled"
      :placeholder="placeholder"
      :value="modelValue"
      class="w-full h-full rounded-md border-0 bg-transparent text-fg outline-none transition disabled:cursor-not-allowed disabled:opacity-50 placeholder:text-fg-subtle"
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
        class="rounded-sm p-0.5 text-fg-muted transition-colors hover:bg-hover hover:text-fg cursor-pointer"
        data-corner="control"
        type="button"
        @click="handleClear"
      >
        <X aria-hidden="true" class="h-3.5 w-3.5" />
      </button>
    </div>
  </div>
</template>

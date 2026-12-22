<script lang="ts" setup>
import type { HTMLAttributes } from 'vue';
import type { SegmentedControlOption } from './index.js';
import { cn } from '@/lib/cn.js';

const props = withDefaults(
  defineProps<{
    modelValue: string;
    options: ReadonlyArray<SegmentedControlOption>;
    size?: 'sm' | 'md';
    fullWidth?: boolean;
    ariaLabel?: string;
    class?: HTMLAttributes['class'];
    itemClass?: HTMLAttributes['class'];
  }>(),
  {
    size: 'sm',
    fullWidth: false,
    ariaLabel: undefined,
    class: undefined,
    itemClass: undefined,
  },
);

const emit = defineEmits<{
  'update:modelValue': [value: string];
}>();

function selectOption(option: SegmentedControlOption): void {
  if (option.disabled || props.modelValue === option.value) return;
  emit('update:modelValue', option.value);
}
</script>

<template>
  <div
    :aria-label="ariaLabel"
    :class="
      cn(
        'segmented-track items-center',
        size === 'sm' ? 'h-8' : 'min-h-9',
        fullWidth && 'grid auto-cols-fr grid-flow-col',
        props.class,
      )
    "
    data-corner="surface"
    data-slot="segmented-control"
    role="tablist"
  >
    <button
      v-for="option in options"
      :key="option.value"
      :aria-label="
        option.ariaLabel ||
        (option.count !== undefined && option.count !== null && option.count !== ''
          ? `${option.label} ${option.count}`
          : option.label)
      "
      :aria-selected="modelValue === option.value"
      :class="
        cn(
          'segmented-track-item inline-flex items-center justify-center gap-1.5 whitespace-nowrap font-medium disabled:pointer-events-none disabled:opacity-50',
          size === 'sm' ? 'h-full px-2.5 text-xs' : 'h-7 px-3 text-xs',
          modelValue === option.value
            ? 'bg-card-inner text-fg font-semibold border border-[var(--card-inner-border)] shadow-[var(--shadow-card-inner)]'
            : 'border border-transparent text-fg-muted hover:text-fg hover:bg-hover/60',
          props.itemClass,
        )
      "
      :data-active="modelValue === option.value ? '' : undefined"
      :data-testid="option.testId"
      :disabled="option.disabled"
      :title="option.title || option.ariaLabel || undefined"
      data-corner="control"
      data-slot="segmented-control-item"
      role="tab"
      type="button"
      @click="selectOption(option)"
    >
      <slot :active="modelValue === option.value" :option="option" name="option">
        <span>{{ option.label }}</span>
        <span
          v-if="option.count !== undefined && option.count !== null && option.count !== ''"
          class="font-mono text-xs leading-none tabular-nums text-fg-subtle"
          data-slot="segmented-control-count"
        >
          {{ option.count }}
        </span>
      </slot>
    </button>
  </div>
</template>

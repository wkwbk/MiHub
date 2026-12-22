<script lang="ts" setup>
import { ref, watch } from 'vue';
import { Check, ChevronDown } from '@lucide/vue';
import { Popover, PopoverAnchor, PopoverContent, PopoverTrigger } from '@/components/ui/popover/index.js';
import { cn } from '@/lib/cn.js';

const props = withDefaults(
  defineProps<{
    modelValue?: string;
    options: readonly string[];
    id?: string;
    placeholder?: string;
    disabled?: boolean;
    inputTestId?: string;
    triggerTestId?: string;
    size?: 'sm' | 'default';
    class?: string;
  }>(),
  {
    modelValue: '',
    id: undefined,
    placeholder: '',
    disabled: false,
    inputTestId: undefined,
    triggerTestId: undefined,
    size: 'sm',
    class: undefined,
  },
);

const emit = defineEmits<{
  'update:modelValue': [value: string];
  commit: [value: string];
}>();

const open = ref(false);
const draft = ref(props.modelValue || '');
const containerRef = ref<HTMLElement | null>(null);

watch(
  () => props.modelValue,
  (val) => {
    const next = val || '';
    if (next !== draft.value) {
      draft.value = next;
    }
  },
);

function handleInput(event: Event): void {
  const value = (event.target as HTMLInputElement).value;
  draft.value = value;
  emit('update:modelValue', value);
}

function commitDraft(): void {
  const trimmed = draft.value.trim();
  draft.value = trimmed;
  if (trimmed !== (props.modelValue || '').trim()) {
    emit('update:modelValue', trimmed);
  }
  emit('commit', trimmed);
}

function selectOption(option: string): void {
  draft.value = option;
  emit('update:modelValue', option);
  emit('commit', option);
  open.value = false;
}

function handleOutsideInteraction(event: Event): void {
  const originalTarget = ((event as CustomEvent<{ originalEvent?: Event }>).detail?.originalEvent?.target ??
    event.target) as Node | null;
  if (originalTarget && containerRef.value?.contains(originalTarget)) {
    event.preventDefault();
  }
}
</script>

<template>
  <Popover v-model:open="open">
    <PopoverAnchor as-child>
      <div ref="containerRef" :class="cn('relative flex w-full items-center', props.class)">
        <input
          :id="id"
          :class="
            cn(
              'w-full rounded-md border border-line bg-inset/60 pl-2.5 pr-8 font-mono text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none disabled:cursor-not-allowed disabled:opacity-50',
              size === 'sm' ? 'h-8 text-[11px]' : 'h-9 text-xs',
            )
          "
          :data-testid="inputTestId"
          :disabled="disabled"
          :placeholder="placeholder"
          :value="draft"
          type="url"
          @blur="commitDraft"
          @input="handleInput"
          @keydown.enter.prevent="commitDraft"
        />
        <PopoverTrigger as-child>
          <button
            :aria-expanded="open"
            :aria-label="placeholder || id || 'Toggle options'"
            :data-testid="triggerTestId"
            :disabled="disabled"
            aria-haspopup="listbox"
            class="absolute right-1 inset-y-1 flex w-6 items-center justify-center rounded text-fg-subtle transition-colors hover:bg-hover hover:text-fg disabled:cursor-not-allowed disabled:opacity-50"
            type="button"
          >
            <ChevronDown :class="cn('h-3.5 w-3.5 transition-transform', open && 'rotate-180')" />
          </button>
        </PopoverTrigger>
      </div>
    </PopoverAnchor>
    <PopoverContent
      align="start"
      class="max-h-60 w-(--reka-popper-anchor-width) min-w-56 overflow-y-auto p-1"
      role="listbox"
      @close-auto-focus.prevent
      @interact-outside="handleOutsideInteraction"
      @open-auto-focus.prevent
      @pointer-down-outside="handleOutsideInteraction"
    >
      <button
        v-for="opt in options"
        :key="opt"
        :aria-selected="draft.trim() === opt"
        :class="
          cn(
            'flex w-full items-center justify-between gap-2 rounded-popover-item px-2.5 py-1.5 text-left font-mono text-xs transition-colors cursor-pointer',
            draft.trim() === opt ? 'bg-active text-fg font-medium' : 'text-fg-muted hover:bg-hover hover:text-fg',
          )
        "
        :data-option-value="opt"
        data-corner="surface"
        role="option"
        type="button"
        @click="selectOption(opt)"
        @mousedown.prevent
      >
        <span class="truncate">{{ opt }}</span>
        <Check v-if="draft.trim() === opt" class="h-3.5 w-3.5 shrink-0 text-accent" />
      </button>
    </PopoverContent>
  </Popover>
</template>

<script lang="ts" setup>
import { computed, ref } from 'vue';
import { Check, ChevronDown, Plus, Tag, X } from '@lucide/vue';
import { t } from '@/i18n/index.js';
import { Popover, PopoverAnchor, PopoverContent } from '@/components/ui/popover/index.js';
import { normalizeTagList, normalizeTagName } from '@/utils/tags.js';

const props = withDefaults(
  defineProps<{
    modelValue?: unknown[] | null;
    suggestions?: unknown[];
    placeholder?: string;
    size?: 'default' | 'sm';
  }>(),
  {
    modelValue: () => [],
    suggestions: () => [],
    placeholder: () => t('tags.placeholder'),
    size: 'default',
  },
);

const emit = defineEmits<{
  'update:modelValue': [value: string[]];
}>();

const isOpen = ref(false);
const inputText = ref('');
const inputRef = ref<HTMLInputElement | null>(null);
const containerRef = ref<HTMLDivElement | null>(null);
const highlightedIndex = ref(-1);

const selectedTags = computed(() => normalizeTagList(props.modelValue));
const selectedTagSet = computed(() => new Set(selectedTags.value));

const availableSuggestions = computed(() => {
  const all = normalizeTagList(props.suggestions);
  const query = inputText.value.trim().toLowerCase();
  if (!query) return all;
  return all.filter((tag) => tag.toLowerCase().includes(query));
});

const typedNormalized = computed(() => normalizeTagName(inputText.value));
const showCreateOption = computed(() => {
  const candidate = typedNormalized.value;
  if (!candidate) return false;
  const lower = candidate.toLowerCase();
  return (
    !selectedTags.value.some((tag) => tag.toLowerCase() === lower) &&
    !availableSuggestions.value.some((tag) => tag.toLowerCase() === lower)
  );
});

const dropdownItems = computed(() => {
  const items: Array<{ type: 'existing' | 'create'; value: string }> = availableSuggestions.value.map((tag) => ({
    type: 'existing',
    value: tag,
  }));
  if (showCreateOption.value) {
    items.push({
      type: 'create',
      value: typedNormalized.value,
    });
  }
  return items;
});

const isDropdownVisible = computed(() => isOpen.value && dropdownItems.value.length > 0);

const updateTags = (nextList: unknown) => {
  emit('update:modelValue', normalizeTagList(nextList));
};

const addTag = (rawTag: unknown) => {
  const normalized = normalizeTagName(rawTag);
  if (!normalized) return;
  if (!selectedTagSet.value.has(normalized)) {
    updateTags([...selectedTags.value, normalized]);
  }
  inputText.value = '';
  highlightedIndex.value = -1;
};

const toggleTag = (tag: string) => {
  const normalized = normalizeTagName(tag);
  if (!normalized) return;
  if (selectedTagSet.value.has(normalized)) {
    updateTags(selectedTags.value.filter((item) => item !== normalized));
  } else {
    updateTags([...selectedTags.value, normalized]);
  }
  inputText.value = '';
};

const removeTag = (tag: string) => {
  updateTags(selectedTags.value.filter((item) => item !== tag));
};

const open = () => {
  if (isOpen.value) return;
  isOpen.value = true;
  highlightedIndex.value = -1;
};

const close = () => {
  if (!isOpen.value) return;
  isOpen.value = false;
  highlightedIndex.value = -1;
};

const focusInput = () => {
  inputRef.value?.focus();
  open();
};

const handleInput = (e: Event) => {
  const val = (e.target as HTMLInputElement).value;
  if (val.includes(',') || val.includes('，')) {
    const parts = val.split(/[,，]/);
    const trailing = parts.pop() || '';
    const toAdd = normalizeTagList(parts);
    if (toAdd.length > 0) {
      updateTags([...selectedTags.value, ...toAdd]);
    }
    inputText.value = trailing;
  } else {
    inputText.value = val;
  }
  highlightedIndex.value = -1;
  if (!isOpen.value) {
    open();
  }
};

const handleBlur = () => {
  // 失焦时若输入框有未提交的文本，延迟自动收拢为标签（避开下拉点击）
  setTimeout(() => {
    if (!isOpen.value && typedNormalized.value) {
      addTag(typedNormalized.value);
    }
  }, 120);
};

const handleKeydown = (event: KeyboardEvent) => {
  if (event.key === 'Escape' && isOpen.value) {
    event.preventDefault();
    event.stopPropagation();
    close();
    return;
  }

  if (event.key === 'Backspace' && !inputText.value && selectedTags.value.length > 0) {
    event.preventDefault();
    const next = selectedTags.value.slice(0, -1);
    updateTags(next);
    return;
  }

  if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
    if (!isOpen.value) {
      event.preventDefault();
      open();
      return;
    }
    const len = dropdownItems.value.length;
    if (!len) return;
    event.preventDefault();
    const step = event.key === 'ArrowDown' ? 1 : -1;
    highlightedIndex.value =
      highlightedIndex.value < 0 ? (step > 0 ? 0 : len - 1) : (highlightedIndex.value + step + len) % len;
    return;
  }

  if (event.key === 'Enter') {
    if (isOpen.value && highlightedIndex.value >= 0 && dropdownItems.value[highlightedIndex.value]) {
      event.preventDefault();
      event.stopPropagation();
      const item = dropdownItems.value[highlightedIndex.value];
      if (item.type === 'create') {
        addTag(item.value);
      } else {
        toggleTag(item.value);
      }
      return;
    }
    if (typedNormalized.value) {
      event.preventDefault();
      event.stopPropagation();
      addTag(typedNormalized.value);
    }
  }
};

const toggleDropdown = () => {
  if (isOpen.value) {
    close();
  } else {
    inputRef.value?.focus();
    open();
  }
};

const handleInteractOutside = (event: Event) => {
  const target = ((event as CustomEvent<{ originalEvent?: Event }>).detail?.originalEvent?.target ??
    event.target) as Node | null;
  if (target && containerRef.value?.contains(target)) {
    event.preventDefault();
    return;
  }
  if (typedNormalized.value) {
    addTag(typedNormalized.value);
  }
  close();
};

const handlePopoverOpenChange = (nextOpen: boolean) => {
  if (!nextOpen) {
    close();
  }
};
</script>

<template>
  <Popover :open="isDropdownVisible" @update:open="handlePopoverOpenChange">
    <div class="relative w-full">
      <PopoverAnchor as-child>
        <div
          ref="containerRef"
          :class="[
            isOpen ? 'border-line-strong' : 'border-line hover:border-line-strong',
            size === 'sm' ? 'min-h-8 pl-8 pr-7.5 py-1 text-xs' : 'min-h-9 pl-8.5 pr-8 py-1.5 text-sm',
          ]"
          class="flex w-full flex-wrap items-center gap-1.5 rounded-md border bg-inset transition-colors duration-200 cursor-text"
          @click="focusInput"
        >
          <div
            :class="size === 'sm' ? 'left-2.5 h-8' : 'left-2.5 h-9'"
            class="pointer-events-none absolute top-0 flex items-center text-fg-subtle"
            data-testid="tag-input-icon"
          >
            <slot name="icon">
              <Tag :class="size === 'sm' ? 'h-3.5 w-3.5' : 'h-4 w-4'" class="translate-y-px" />
            </slot>
          </div>

          <span
            v-for="tag in selectedTags"
            :key="tag"
            class="inline-flex max-w-45 items-center gap-1 rounded-sm border border-line bg-active px-2 py-0.5 text-xs font-medium text-fg"
            data-testid="tag-input-chip"
          >
            <span class="truncate">{{ tag }}</span>
            <button
              :aria-label="`${t('actions.delete')} ${tag}`"
              class="rounded-sm text-fg-subtle hover:text-fg cursor-pointer"
              type="button"
              @click.stop="removeTag(tag)"
              @mousedown.prevent
            >
              <X class="h-3 w-3" />
            </button>
          </span>

          <input
            ref="inputRef"
            :aria-expanded="isDropdownVisible"
            :aria-label="placeholder"
            :placeholder="selectedTags.length === 0 ? placeholder : ''"
            :value="inputText"
            aria-haspopup="listbox"
            class="min-w-20 flex-1 rounded-none bg-transparent text-xs text-fg placeholder:text-fg-subtle focus:outline-none py-0.5"
            role="combobox"
            spellcheck="false"
            type="text"
            @blur="handleBlur"
            @focus="open"
            @input="handleInput"
            @keydown="handleKeydown"
          />

          <button
            :aria-expanded="isDropdownVisible"
            :aria-label="placeholder"
            :class="size === 'sm' ? 'right-1.5 h-8' : 'right-1.5 h-9'"
            class="absolute top-0 flex w-6 items-center justify-center rounded-sm text-fg-subtle hover:text-fg transition-colors cursor-pointer"
            data-testid="tag-input-toggle"
            tabindex="-1"
            type="button"
            @click.stop="toggleDropdown"
            @mousedown.prevent
          >
            <ChevronDown
              :class="[size === 'sm' ? 'h-3.5 w-3.5' : 'h-4 w-4', { 'rotate-180': isDropdownVisible }]"
              class="transition-transform duration-200"
            />
          </button>
        </div>
      </PopoverAnchor>

      <PopoverContent
        :collision-padding="8"
        :side-offset="6"
        align="start"
        class="max-h-56 w-(--reka-popper-anchor-width) overflow-y-auto p-1"
        data-testid="tag-input-dropdown"
        role="listbox"
        @close-auto-focus.prevent
        @interact-outside="handleInteractOutside"
        @open-auto-focus.prevent
      >
        <button
          v-for="(item, index) in dropdownItems"
          :key="`${item.type}:${item.value}`"
          :aria-selected="selectedTagSet.has(item.value)"
          :class="highlightedIndex === index ? 'bg-active text-fg' : 'text-fg-muted hover:bg-hover hover:text-fg'"
          class="flex w-full items-center justify-between gap-2 rounded-md px-2.5 py-1.5 text-left text-xs transition-colors cursor-pointer"
          data-corner="surface"
          role="option"
          type="button"
          @mousedown.prevent="item.type === 'create' ? addTag(item.value) : toggleTag(item.value)"
        >
          <span v-if="item.type === 'create'" class="flex min-w-0 items-center gap-1.5 font-medium">
            <Plus class="h-3.5 w-3.5 shrink-0 text-emerald-500" />
            <span class="truncate">{{ t('tags.createOption', { name: item.value }) }}</span>
          </span>
          <span v-else class="truncate">{{ item.value }}</span>

          <Check
            v-if="item.type === 'existing' && selectedTagSet.has(item.value)"
            class="h-3.5 w-3.5 shrink-0 text-fg"
          />
        </button>
      </PopoverContent>
    </div>
  </Popover>
</template>

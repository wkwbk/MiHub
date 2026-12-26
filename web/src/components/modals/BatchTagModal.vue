<script lang="ts" setup>
import { computed, ref, watch } from 'vue';
import { Tag } from '@lucide/vue';
import {
  Dialog,
  DialogBody,
  DialogCloseButton,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import TagInput from '@/components/ui/TagInput.vue';
import { useI18n } from '@/i18n/index.js';
import type { TagBatchMode } from '@/composables/useManualNodes.js';

const props = withDefaults(
  defineProps<{
    show?: boolean;
    tags?: string[];
  }>(),
  {
    show: false,
    tags: () => [],
  },
);

const emit = defineEmits<{
  'update:show': [value: boolean];
  confirm: [payload: { mode: TagBatchMode; tags: string[] }];
}>();
const { t } = useI18n();

const mode = ref<TagBatchMode>('append');
const selectedTags = ref<string[]>([]);

const modes = computed<Array<{ key: TagBatchMode; label: string }>>(() => [
  { key: 'append', label: t('tags.batchModeAppend') },
  { key: 'replace', label: t('tags.batchModeReplace') },
  { key: 'remove', label: t('tags.batchModeRemove') },
  { key: 'clear', label: t('tags.batchModeClear') },
]);

const modeDescription = computed(() => {
  switch (mode.value) {
    case 'replace':
      return t('tags.batchReplaceDesc');
    case 'remove':
      return t('tags.batchRemoveDesc');
    case 'clear':
      return t('tags.batchClearDesc');
    case 'append':
    default:
      return t('tags.batchAppendDesc');
  }
});

watch(
  () => props.show,
  (visible) => {
    if (visible) {
      mode.value = 'append';
      selectedTags.value = [];
    }
  },
  { immediate: true },
);

const handleConfirm = () => {
  emit('confirm', {
    mode: mode.value,
    tags: mode.value === 'clear' ? [] : selectedTags.value,
  });
  emit('update:show', false);
};
</script>

<template>
  <Dialog :open="show" @update:open="emit('update:show', $event)">
    <DialogContent :aria-describedby="undefined" size="lg">
      <DialogHeader>
        <div class="flex items-center justify-between gap-3">
          <div class="flex items-center gap-2 min-w-0">
            <Tag class="h-4 w-4 text-fg-subtle shrink-0" />
            <DialogTitle class="truncate">
              {{ t('tags.batchTitle') }}
            </DialogTitle>
          </div>
          <DialogCloseButton @click="emit('update:show', false)" />
        </div>
      </DialogHeader>

      <DialogBody>
        <div class="space-y-4 py-2">
          <div class="grid grid-cols-2 sm:grid-cols-4 gap-1.5">
            <button
              v-for="item in modes"
              :key="item.key"
              :class="
                mode === item.key
                  ? 'bg-active text-fg border-line-strong font-semibold'
                  : 'bg-transparent text-fg-muted border-line hover:bg-hover'
              "
              class="h-8 inline-flex items-center justify-center px-2.5 text-xs font-medium rounded-md border transition-colors cursor-pointer whitespace-nowrap"
              type="button"
              @click="mode = item.key"
            >
              {{ item.label }}
            </button>
          </div>

          <p class="text-xs text-fg-subtle">
            {{ modeDescription }}
          </p>

          <div v-if="mode !== 'clear'" class="flex flex-col">
            <label class="text-xs font-medium text-fg-muted mb-1.5">
              {{ t('tags.label') }}
            </label>
            <TagInput v-model="selectedTags" :placeholder="t('tags.placeholder')" :suggestions="tags" />
          </div>
        </div>
      </DialogBody>

      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)">
          {{ t('actions.cancel') }}
        </Button>
        <Button
          :disabled="mode !== 'clear' && selectedTags.length === 0"
          type="button"
          variant="default"
          @click="handleConfirm"
        >
          {{ t('actions.confirm') }}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>

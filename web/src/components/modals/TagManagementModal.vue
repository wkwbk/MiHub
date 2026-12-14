<script lang="ts" setup>
import { computed, defineAsyncComponent, ref, watch } from 'vue';
import { Check, GripVertical, Pencil, Tag, Trash2, X } from '@lucide/vue';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { useI18n } from '@/i18n/index.js';
import { confirmAction } from '@/composables/useConfirm.js';
import { normalizeTagName } from '@/utils/tags.js';

const draggable = defineAsyncComponent(() => import('vuedraggable'));

interface TagEntry {
  name: string;
}

const { t } = useI18n();

const props = withDefaults(
  defineProps<{
    show?: boolean;
    tags?: string[];
    allowReorder?: boolean;
  }>(),
  {
    show: false,
    tags: () => [],
    allowReorder: true,
  },
);

const emit = defineEmits<{
  close: [];
  rename: [oldName: string, newName: string];
  delete: [tagName: string];
  reorder: [newOrder: string[]];
  'update:show': [value: boolean];
}>();

const localTags = ref<TagEntry[]>([]);
const editingIndex = ref<number | null>(null);
const editingName = ref('');

const syncTags = () => {
  localTags.value = (props.tags || []).map((name) => ({ name }));
};

watch(
  () => [props.show, props.tags],
  ([visible]) => {
    if (visible) {
      syncTags();
    }
  },
  { deep: true, immediate: true },
);

const handleClose = () => {
  editingIndex.value = null;
  editingName.value = '';
  emit('update:show', false);
  emit('close');
};

const startEdit = (index: number) => {
  editingIndex.value = index;
  editingName.value = localTags.value[index].name;
};

const cancelEdit = () => {
  editingIndex.value = null;
  editingName.value = '';
};

const confirmEdit = () => {
  const newName = normalizeTagName(editingName.value);
  if (!newName || editingIndex.value === null) {
    cancelEdit();
    return;
  }

  const oldName = localTags.value[editingIndex.value]?.name;
  if (oldName && newName !== oldName) {
    emit('rename', oldName, newName);
    const merged: TagEntry[] = [];
    const seen = new Set<string>();
    for (const item of localTags.value) {
      const target = item.name === oldName ? newName : item.name;
      if (!seen.has(target)) {
        seen.add(target);
        merged.push({ name: target });
      }
    }
    localTags.value = merged;
  }

  cancelEdit();
};

const handleDelete = async (tagName: string) => {
  const confirmed = await confirmAction({
    message: t('tags.deleteTagConfirm', { name: tagName }),
    variant: 'danger',
  });
  if (!confirmed) return;

  emit('delete', tagName);
  localTags.value = localTags.value.filter((item) => item.name !== tagName);
};

const handleDragEnd = () => {
  const newOrder = localTags.value.map((item) => item.name);
  emit('reorder', newOrder);
};

const isDraggable = computed(() => props.allowReorder && localTags.value.length > 1);
</script>

<template>
  <Dialog :open="show" @update:open="(val) => !val && handleClose()">
    <DialogContent :aria-describedby="undefined" size="2xl">
      <DialogHeader>
        <div class="flex items-center gap-2">
          <Tag class="h-4 w-4 text-fg-subtle" />
          <DialogTitle>{{ t('tags.manage') }}</DialogTitle>
        </div>
      </DialogHeader>

      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
        <div class="space-y-3">
          <div v-if="localTags.length === 0" class="text-center py-8 text-fg-subtle">
            <Tag class="h-8 w-8 mx-auto mb-2 text-fg-subtle" />
            <p class="text-sm">{{ t('tags.noTags') }}</p>
          </div>

          <draggable
            v-else
            v-model="localTags"
            :disabled="!isDraggable"
            animation="200"
            class="space-y-2"
            handle=".drag-handle"
            item-key="name"
            @end="handleDragEnd"
          >
            <template #item="{ element, index }">
              <div
                :class="editingIndex === index ? 'border-line-strong' : 'hover:border-line-strong'"
                class="flex items-center gap-3 p-3 rounded-md border border-line bg-inset transition-colors"
              >
                <button
                  v-if="isDraggable"
                  :aria-label="t('common.dragToSort')"
                  :title="t('common.dragToSort')"
                  class="drag-handle cursor-move text-fg-muted hover:text-fg"
                  type="button"
                >
                  <GripVertical class="h-4 w-4" />
                </button>

                <div class="flex-1 min-w-0">
                  <input
                    v-if="editingIndex === index"
                    v-model="editingName"
                    :aria-label="t('tags.renameTag')"
                    autofocus
                    class="w-full px-3 py-1.5 text-sm border border-line-strong rounded-md focus-visible:outline-none bg-surface text-fg"
                    type="text"
                    @keyup.enter="confirmEdit"
                    @keyup.esc="cancelEdit"
                  />
                  <div v-else class="flex items-center gap-2 min-w-0">
                    <span class="truncate text-sm font-medium text-fg">{{ element.name }}</span>
                  </div>
                </div>

                <div class="flex items-center gap-1 shrink-0">
                  <template v-if="editingIndex === index">
                    <button
                      :aria-label="t('actions.confirm')"
                      :title="t('actions.confirm')"
                      class="p-1.5 text-emerald-500 hover:bg-hover rounded-md transition-colors touch-target cursor-pointer"
                      type="button"
                      @click="confirmEdit"
                    >
                      <Check class="h-4 w-4" />
                    </button>
                    <button
                      :aria-label="t('actions.cancel')"
                      :title="t('actions.cancel')"
                      class="p-1.5 text-fg-subtle hover:bg-hover rounded-md transition-colors touch-target cursor-pointer"
                      type="button"
                      @click="cancelEdit"
                    >
                      <X class="h-4 w-4" />
                    </button>
                  </template>
                  <template v-else>
                    <button
                      :aria-label="t('tags.renameTag')"
                      :title="t('tags.renameTag')"
                      class="p-1.5 text-fg-subtle hover:text-fg hover:bg-hover rounded-md transition-colors touch-target cursor-pointer"
                      type="button"
                      @click="startEdit(index)"
                    >
                      <Pencil class="h-4 w-4" />
                    </button>
                    <button
                      :aria-label="t('actions.delete')"
                      :title="t('actions.delete')"
                      class="p-1.5 text-fg-subtle hover:text-red-500 hover:bg-hover rounded-md transition-colors touch-target cursor-pointer"
                      type="button"
                      @click="handleDelete(element.name)"
                    >
                      <Trash2 class="h-4 w-4" />
                    </button>
                  </template>
                </div>
              </div>
            </template>
          </draggable>
        </div>
      </div>

      <DialogFooter>
        <div class="flex justify-end w-full">
          <Button size="sm" type="button" variant="primary" @click="handleClose">
            {{ t('actions.confirm') }}
          </Button>
        </div>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>

<script lang="ts" setup>
import { CheckSquare, Download, PencilLine, Square, Tag, Trash2 } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';

const { t } = useI18n();
withDefaults(
  defineProps<{
    isSelectionMode?: boolean;
    isAllSelected?: boolean;
    selectedCount?: number;
  }>(),
  {
    isSelectionMode: false,
    isAllSelected: false,
    selectedCount: 0,
  },
);

const emit = defineEmits<{
  'toggle-select-all': [];
  'batch-tag': [];
  'batch-rename': [];
  'batch-export': [];
  'batch-delete': [];
  exit: [];
}>();
</script>

<template>
  <Transition name="slide-fade-sm">
    <div
      v-if="isSelectionMode"
      class="bezel-card fixed bottom-20 md:bottom-6 left-1/2 -translate-x-1/2 w-[95%] sm:w-auto max-w-[calc(100vw-2rem)] z-50"
    >
      <div
        class="bezel-card-inner px-3 py-2 sm:px-3.5 sm:py-2 flex flex-col sm:flex-row items-center justify-between sm:justify-center gap-2.5 sm:gap-2"
      >
        <div class="flex items-center justify-between sm:justify-start w-full sm:w-auto gap-2 shrink-0">
          <button
            :class="
              isAllSelected
                ? 'border-line-strong bg-active text-fg'
                : 'border-line bg-transparent text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg'
            "
            class="inline-flex items-center justify-center gap-1.5 text-xs font-medium px-3 py-1.5 rounded-md border whitespace-nowrap transition-colors cursor-pointer"
            data-testid="bulk-toggle-select-all-btn"
            type="button"
            @click="emit('toggle-select-all')"
          >
            <CheckSquare v-if="isAllSelected" class="h-3.5 w-3.5 shrink-0" />
            <Square v-else class="h-3.5 w-3.5 shrink-0" />
            {{ isAllSelected ? t('actions.deselectAll') : t('actions.selectAllPage') }}
          </button>
          <span
            :class="selectedCount > 0 ? 'text-fg' : 'text-fg-subtle'"
            class="bezel-well inline-flex items-center px-2.5 py-1.5 text-xs font-mono font-medium tabular-nums whitespace-nowrap"
            data-testid="bulk-selected-count"
          >
            {{ t('manualNodes.selectedCount', { count: selectedCount }) }}
          </span>
        </div>

        <div class="h-px w-full sm:w-px sm:h-5 bg-line shrink-0 hidden sm:block"></div>

        <div class="grid grid-cols-2 sm:flex sm:items-center w-full sm:w-auto gap-2">
          <div
            class="col-span-2 sm:col-span-1 flex flex-wrap sm:flex-nowrap items-center gap-2 w-full sm:w-auto shrink-0"
          >
            <button
              :disabled="selectedCount === 0"
              class="flex-1 sm:flex-none inline-flex items-center justify-center gap-1.5 text-xs font-medium px-3 py-1.5 rounded-md border border-line bg-transparent text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg disabled:opacity-50 disabled:cursor-not-allowed transition-colors whitespace-nowrap cursor-pointer"
              data-testid="bulk-tag-btn"
              type="button"
              @click="emit('batch-tag')"
            >
              <Tag class="h-3.5 w-3.5 shrink-0" />
              {{ t('manualNodes.batchTag') }}
            </button>
            <button
              :disabled="selectedCount === 0"
              class="flex-1 sm:flex-none inline-flex items-center justify-center gap-1.5 text-xs font-medium px-3 py-1.5 rounded-md border border-line bg-transparent text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg disabled:opacity-50 disabled:cursor-not-allowed transition-colors whitespace-nowrap cursor-pointer"
              data-testid="bulk-rename-nodes-btn"
              type="button"
              @click="emit('batch-rename')"
            >
              <PencilLine class="h-3.5 w-3.5 shrink-0" />
              {{ t('actions.rename') }}
            </button>
            <button
              :disabled="selectedCount === 0"
              class="flex-1 sm:flex-none inline-flex items-center justify-center gap-1.5 text-xs font-medium px-3 py-1.5 rounded-md border border-line bg-transparent text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg disabled:opacity-50 disabled:cursor-not-allowed transition-colors whitespace-nowrap cursor-pointer"
              data-testid="bulk-export-nodes-btn"
              type="button"
              @click="emit('batch-export')"
            >
              <Download class="h-3.5 w-3.5 shrink-0" />
              {{ t('actions.export') }}
            </button>
          </div>

          <div
            class="col-span-2 sm:col-span-1 flex items-center justify-center w-full sm:w-auto gap-2 shrink-0 sm:pl-2 sm:border-l border-line pt-2 sm:pt-0 border-t sm:border-t-0"
          >
            <button
              :disabled="selectedCount === 0"
              class="flex-1 sm:flex-none inline-flex items-center justify-center gap-1.5 text-xs font-medium px-3 py-1.5 rounded-md border border-line bg-transparent text-status-danger hover:border-status-danger-border hover:bg-status-danger-bg hover:text-status-danger disabled:opacity-50 disabled:cursor-not-allowed transition-colors whitespace-nowrap cursor-pointer"
              data-testid="bulk-delete-btn"
              type="button"
              @click="emit('batch-delete')"
            >
              <Trash2 class="h-3.5 w-3.5 shrink-0" />
              {{ t('actions.delete') }}
            </button>
            <button
              class="flex-1 sm:flex-none inline-flex items-center justify-center text-xs font-medium px-3 py-1.5 rounded-md border border-line bg-transparent text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors whitespace-nowrap cursor-pointer"
              type="button"
              @click="emit('exit')"
            >
              {{ t('actions.exit') }}
            </button>
          </div>
        </div>
      </div>
    </div>
  </Transition>
</template>

<style scoped>
.slide-fade-sm-enter-active,
.slide-fade-sm-leave-active {
  transition: all 0.2s ease-out;
}

.slide-fade-sm-enter-from,
.slide-fade-sm-leave-to {
  transform: translateY(-10px);
  opacity: 0;
}
</style>

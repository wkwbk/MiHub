<script lang="ts" setup>
import { computed } from 'vue';
import BaseBatchRenameModal, {
  type BatchRenameBuildContext,
  type BatchRenameTestIds,
} from '@/components/modals/BaseBatchRenameModal.vue';
import { useI18n } from '@/i18n/index.js';
import type { ResourceRenameUpdate } from '@/stores/data-store/types.js';
import { resolveScopedResources, type ResourceScope } from '@/composables/common/batch-rename-core.js';
import {
  buildResourceBatchRenamePlan,
  extractResourceRenameUpdates,
  type RenameableResource,
  RESOURCE_RENAME_TEMPLATE_PRESETS,
  RESOURCE_RENAME_TEMPLATE_VARS,
  type ResourceBatchRenamePlan,
} from '@/composables/common/resource-batch-rename.js';

const props = withDefaults(
  defineProps<{
    show?: boolean;
    kind: 'subscription' | 'profile';
    items?: RenameableResource[];
    filteredItems?: RenameableResource[];
    selectedIds?: Set<string>;
    initialScope?: ResourceScope;
    hasActiveFilters?: boolean;
  }>(),
  {
    show: false,
    items: () => [],
    filteredItems: () => [],
    selectedIds: () => new Set<string>(),
    initialScope: 'selected',
    hasActiveFilters: false,
  },
);

const emit = defineEmits<{
  'update:show': [value: boolean];
  confirm: [updates: ResourceRenameUpdate[]];
}>();

const { t } = useI18n();

const modalTitle = computed(() =>
  props.kind === 'subscription' ? t('resourceBatchRename.subscriptionTitle') : t('resourceBatchRename.profileTitle'),
);

const selectedCount = computed(() => {
  const idSet = props.selectedIds;
  if (!idSet || idSet.size === 0) return 0;
  return props.items.filter((item) => idSet.has(item.id)).length;
});

const testIds: BatchRenameTestIds = {
  modeTabs: 'resource-batch-rename-modes',
  scopes: 'resource-batch-rename-scopes',
  findInput: 'resource-rename-find-input',
  replaceInput: 'resource-rename-replace-input',
  prefixInput: 'resource-rename-prefix-input',
  suffixInput: 'resource-rename-suffix-input',
  templateInput: 'resource-rename-template-input',
  linesTextarea: 'resource-rename-lines-textarea',
  linesTextareaAttr: 'textarea-test-id',
  previewList: 'resource-rename-preview-list',
  applyBtn: 'resource-rename-apply-btn',
};

function getScopedItems(scope: ResourceScope): RenameableResource[] {
  return resolveScopedResources(props.items, {
    scope,
    filteredItems: props.filteredItems,
    selectedIds: props.selectedIds,
    onlyEnabled: false,
  });
}

function getLineNames(scope: ResourceScope): string[] {
  return getScopedItems(scope).map((item) => item.name || '');
}

function buildPlan(ctx: BatchRenameBuildContext): ResourceBatchRenamePlan {
  return buildResourceBatchRenamePlan(getScopedItems(ctx.scope), {
    mode: ctx.mode,
    rules: ctx.rules,
    template: ctx.template,
    linesText: ctx.linesText,
  });
}

function handleConfirm(plan: unknown): void {
  const updates = extractResourceRenameUpdates(plan as ResourceBatchRenamePlan);
  if (updates.length === 0) return;
  emit('confirm', updates);
}
</script>

<template>
  <BaseBatchRenameModal
    :build-plan="buildPlan"
    :copy="{
      title: modalTitle,
      subtitle: t('resourceBatchRename.subtitle'),
      closeLabel: t('actions.close'),
      presetI18nPrefix: 'resourceBatchRename.presets',
      linesHint: t('resourceBatchRename.linesHint'),
      lineCountMismatchText: (m) => t('resourceBatchRename.lineCountMismatch', m),
      previewTitle: (c) => t('resourceBatchRename.previewTitle', c),
      noChangesPreviewText: t('resourceBatchRename.noChangesPreview'),
    }"
    :filtered-count="filteredItems.length"
    :get-line-names="getLineNames"
    :has-active-filters="hasActiveFilters"
    :initial-scope="initialScope"
    :options="{
      dialogSize: '2xl',
      syncLinesMode: 'when-in-lines',
      skipEmptyLinesCopy: true,
      trimLinesForNames: true,
    }"
    :selected-count="selectedCount"
    :show="show"
    :template-config="{
      defaultTemplate: '{name}-{index:2}',
      vars: RESOURCE_RENAME_TEMPLATE_VARS,
      presets: RESOURCE_RENAME_TEMPLATE_PRESETS,
      inlineIndexStart: true,
    }"
    :test-ids="testIds"
    :total-count="items.length"
    @confirm="handleConfirm"
    @update:show="emit('update:show', $event)"
  />
</template>

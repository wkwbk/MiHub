<script lang="ts" setup>
import { computed } from 'vue';
import BaseBatchRenameModal, {
  type BatchRenameBuildContext,
  type BatchRenameTestIds,
} from '@/components/modals/BaseBatchRenameModal.vue';
import { useI18n } from '@/i18n/index.js';
import type { ResourceRenameUpdate } from '@/stores/useDataStore.js';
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
    isApplying?: boolean;
  }>(),
  {
    show: false,
    items: () => [],
    filteredItems: () => [],
    selectedIds: () => new Set<string>(),
    initialScope: 'selected',
    hasActiveFilters: false,
    isApplying: false,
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
    :close-label="t('actions.close')"
    :filtered-count="filteredItems.length"
    :get-line-names="getLineNames"
    :has-active-filters="hasActiveFilters"
    :initial-scope="initialScope"
    :is-applying="isApplying"
    :line-count-mismatch-text="(m) => t('resourceBatchRename.lineCountMismatch', m)"
    :lines-hint="t('resourceBatchRename.linesHint')"
    :no-changes-preview-text="t('resourceBatchRename.noChangesPreview')"
    :preview-title="(c) => t('resourceBatchRename.previewTitle', c)"
    :selected-count="selectedCount"
    :show="show"
    :subtitle="t('resourceBatchRename.subtitle')"
    :template-presets="RESOURCE_RENAME_TEMPLATE_PRESETS"
    :template-vars="RESOURCE_RENAME_TEMPLATE_VARS"
    :test-ids="testIds"
    :title="modalTitle"
    :total-count="items.length"
    default-template="{name}-{index:2}"
    dialog-size="2xl"
    inline-index-start
    preset-i18n-prefix="resourceBatchRename.presets"
    skip-empty-lines-copy
    sync-lines-mode="when-in-lines"
    trim-lines-for-names
    @confirm="handleConfirm"
    @update:show="emit('update:show', $event)"
  />
</template>

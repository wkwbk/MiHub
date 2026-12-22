<script lang="ts" setup>
import { computed, ref } from 'vue';
import type { ManualNodeItem } from '@/core/types.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import BaseBatchRenameModal, {
  type BatchRenameBuildContext,
  type BatchRenameTestIds,
} from '@/components/modals/BaseBatchRenameModal.vue';
import { useI18n } from '@/i18n/index.js';
import type { NodeRenameUpdate } from '@/stores/data-store/types.js';
import type { NodeInspectMap } from '@/composables/manual-nodes/filters.js';
import { type NodeExportScope, resolveExportNodes } from '@/composables/manual-nodes/export.js';
import {
  BATCH_RENAME_TEMPLATE_PRESETS,
  BATCH_RENAME_TEMPLATE_VARS,
  type BatchRenameIndexScope,
  type BatchRenamePlan,
  buildBatchRenamePlan,
  extractRenameUpdates,
} from '@/composables/manual-nodes/batch-rename.js';

const props = withDefaults(
  defineProps<{
    show?: boolean;
    manualNodes?: ManualNodeItem[];
    filteredNodes?: ManualNodeItem[];
    selectedNodeIds?: Set<string>;
    initialScope?: NodeExportScope;
    hasActiveFilters?: boolean;
    nodeInspectMap?: NodeInspectMap;
  }>(),
  {
    show: false,
    manualNodes: () => [],
    filteredNodes: () => [],
    selectedNodeIds: () => new Set<string>(),
    initialScope: 'all',
    hasActiveFilters: false,
    nodeInspectMap: () => ({}),
  },
);

const emit = defineEmits<{
  'update:show': [value: boolean];
  confirm: [updates: NodeRenameUpdate[]];
}>();

const { t } = useI18n();

const indexScope = ref<BatchRenameIndexScope>('regionProtocol');
const enableEmoji = ref(true);

const selectedCount = computed(() => {
  const idSet = props.selectedNodeIds;
  if (!idSet || idSet.size === 0) return 0;
  return props.manualNodes.filter((n) => idSet.has(n.id)).length;
});

const indexScopeOptions = computed<Array<{ value: BatchRenameIndexScope; label: string }>>(() => [
  { value: 'regionProtocol', label: t('batchRename.indexScopeRegionProtocol') },
  { value: 'region', label: t('batchRename.indexScopeRegion') },
  { value: 'protocol', label: t('batchRename.indexScopeProtocol') },
  { value: 'global', label: t('batchRename.indexScopeGlobal') },
]);

const testIds: BatchRenameTestIds = {
  modeTabs: 'batch-rename-mode-tabs',
  scopes: 'batch-rename-scopes',
  findInput: 'batch-rename-find-input',
  replaceInput: 'batch-rename-replace-input',
  prefixInput: 'batch-rename-prefix-input',
  suffixInput: 'batch-rename-suffix-input',
  templateInput: 'batch-rename-template-input',
  linesTextarea: 'batch-rename-lines-textarea',
  linesTextareaAttr: 'data-testid',
  error: 'batch-rename-error',
  previewList: 'batch-rename-preview-list',
  applyBtn: 'batch-rename-apply-btn',
};

function getScopedNodes(scope: NodeExportScope): ManualNodeItem[] {
  return resolveExportNodes(props.manualNodes, {
    scope,
    filteredNodes: props.filteredNodes,
    selectedIds: props.selectedNodeIds,
    onlyEnabled: false,
  });
}

function getLineNames(scope: NodeExportScope): string[] {
  return getScopedNodes(scope).map((n) => n.name || '');
}

function buildPlan(ctx: BatchRenameBuildContext): BatchRenamePlan {
  return buildBatchRenamePlan(getScopedNodes(ctx.scope), {
    mode: ctx.mode,
    rules: ctx.rules,
    template: {
      template: ctx.template.template,
      indexStart: Number(ctx.template.indexStart) || 1,
      indexScope: indexScope.value,
      enableEmoji: enableEmoji.value,
    },
    linesText: ctx.linesText,
    inspectMap: props.nodeInspectMap,
  });
}

function handleConfirm(plan: unknown): void {
  const updates = extractRenameUpdates(plan as BatchRenamePlan);
  if (updates.length === 0) return;
  emit('confirm', updates);
}
</script>

<template>
  <BaseBatchRenameModal
    :build-plan="buildPlan"
    :copy="{
      title: t('batchRename.title'),
      subtitle: t('batchRename.subtitle'),
      closeLabel: t('nodeDetail.close'),
      presetI18nPrefix: 'batchRename.presets',
      linesHint: t('batchRename.linesHint'),
      lineCountMismatchText: (m) => t('batchRename.lineCountMismatch', m),
      previewTitle: (c) => t('batchRename.previewTitle', c),
      noChangesPreviewText: t('batchRename.noChangesPreview'),
      moreItemsText: (count) => t('manualNodes.moreNodes', { count }),
      unnamedLabel: t('manualNodes.unnamed'),
    }"
    :filtered-count="filteredNodes.length"
    :get-line-names="getLineNames"
    :has-active-filters="hasActiveFilters"
    :initial-scope="initialScope"
    :options="{
      dialogSize: '4xl',
      preferFilteredWhenIdle: true,
      syncLinesMode: 'always-on-scope',
      showCopyFailedToast: true,
      showCountBadge: true,
      showIndexColumn: true,
      previewLimit: 100,
      triggerClass: 'px-3 py-1.5',
    }"
    :selected-count="selectedCount"
    :show="show"
    :template-config="{
      defaultTemplate: '{emoji}{region}-{PROTOCOL}-{index:2}',
      placeholder: '{emoji}{region}-{PROTOCOL}-{index:2}',
      vars: BATCH_RENAME_TEMPLATE_VARS,
      presets: BATCH_RENAME_TEMPLATE_PRESETS,
    }"
    :test-ids="testIds"
    :total-count="manualNodes.length"
    @confirm="handleConfirm"
    @update:show="emit('update:show', $event)"
  >
    <template #template-extra="{ indexStart, updateIndexStart }">
      <div class="grid grid-cols-1 gap-2 border-t border-line pt-3.5 sm:grid-cols-3">
        <div class="flex h-10 items-center gap-3 rounded-md border border-line bg-surface/80 px-3">
          <span class="shrink-0 text-xs font-medium text-fg whitespace-nowrap">
            {{ t('batchRename.indexStartLabel') }}
          </span>
          <input
            :value="indexStart"
            class="h-7 min-w-0 flex-1 rounded-md border border-line bg-inset px-2.5 font-mono text-xs text-fg outline-none focus:border-line-strong"
            min="0"
            type="number"
            @input="updateIndexStart(Number(($event.target as HTMLInputElement).value))"
          />
        </div>
        <div class="flex h-10 items-center gap-3 rounded-md border border-line bg-surface/80 px-3">
          <span class="shrink-0 text-xs font-medium text-fg whitespace-nowrap">
            {{ t('batchRename.indexScopeLabel') }}
          </span>
          <div class="min-w-0 flex-1">
            <Select v-model="indexScope">
              <SelectTrigger size="xs">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem v-for="opt in indexScopeOptions" :key="opt.value" :value="opt.value">
                  {{ opt.label }}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>
        </div>
        <div class="flex h-10 items-center justify-between gap-2 rounded-md border border-line bg-surface/80 px-3">
          <span class="truncate text-xs font-medium text-fg">{{ t('batchRename.enableEmoji') }}</span>
          <Switch v-model="enableEmoji" />
        </div>
      </div>
    </template>
  </BaseBatchRenameModal>
</template>

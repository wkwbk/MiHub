<script lang="ts" setup>
import { computed, ref, watch } from 'vue';
import type { ManualNodeItem } from '@/core/types.js';
import { Info } from '@lucide/vue';
import { Switch } from '@/components/ui/switch/index.js';
import BaseExportModal, { type BaseExportTestIds } from '@/components/modals/BaseExportModal.vue';
import { useI18n } from '@/i18n/index.js';
import { resolveInitialResourceScope } from '@/composables/common/export-utils.js';
import {
  buildExportFilename,
  buildNodesExportPayload,
  type NodeExportFormat,
  type NodeExportResult,
  type NodeExportScope,
  resolveExportNodes,
} from '@/composables/manual-nodes/export.js';

const props = withDefaults(
  defineProps<{
    show?: boolean;
    manualNodes?: ManualNodeItem[];
    filteredNodes?: ManualNodeItem[];
    selectedNodeIds?: Set<string>;
    initialScope?: NodeExportScope;
    hasActiveFilters?: boolean;
  }>(),
  {
    show: false,
    manualNodes: () => [],
    filteredNodes: () => [],
    selectedNodeIds: () => new Set<string>(),
    initialScope: 'all',
    hasActiveFilters: false,
  },
);

const emit = defineEmits<{
  'update:show': [value: boolean];
}>();

const { t } = useI18n();

const selectedCount = computed(() => {
  const idSet = props.selectedNodeIds;
  if (!idSet || idSet.size === 0) return 0;
  return props.manualNodes.filter((n) => idSet.has(n.id)).length;
});

const scope = ref<NodeExportScope>(
  resolveInitialResourceScope({
    initialScope: props.initialScope,
    selectedCount: selectedCount.value,
    hasActiveFilters: props.hasActiveFilters,
    preferFilteredWhenIdle: true,
  }),
);
const format = ref<NodeExportFormat>('uri');
const onlyEnabled = ref(false);
const syncNodeName = ref(true);
const readableFragment = ref(false);
const isBuilding = ref(false);
const exportResult = ref<NodeExportResult>({
  format: 'uri',
  content: '',
  previewContent: '',
  isTruncated: false,
  exportedCount: 0,
  skippedCount: 0,
  skippedNames: [],
  byteSize: 0,
  mimeType: 'text/plain;charset=utf-8',
  extension: 'txt',
});

let buildSeq = 0;

const scopeNodesWithoutEnabledFilter = computed(() =>
  resolveExportNodes(props.manualNodes, {
    scope: scope.value,
    filteredNodes: props.filteredNodes,
    selectedIds: props.selectedNodeIds,
    onlyEnabled: false,
  }),
);

const hasDisabledInScope = computed(() => scopeNodesWithoutEnabledFilter.value.some((node) => node.enabled === false));

const scopedNodes = computed(() =>
  resolveExportNodes(props.manualNodes, {
    scope: scope.value,
    filteredNodes: props.filteredNodes,
    selectedIds: props.selectedNodeIds,
    onlyEnabled: onlyEnabled.value,
  }),
);

const formatTabs = computed<Array<{ key: NodeExportFormat; label: string }>>(() => [
  { key: 'uri', label: t('nodeExport.formatUri') },
  { key: 'base64', label: t('nodeExport.formatBase64') },
  { key: 'clash', label: t('nodeExport.formatClash') },
  { key: 'json', label: t('nodeExport.formatJson') },
]);

const exportSwitchGridClass = computed(() => {
  const count = 1 + (format.value === 'uri' ? 1 : 0) + (hasDisabledInScope.value ? 1 : 0);
  return count >= 3 ? 'sm:grid-cols-3' : 'sm:grid-cols-2';
});

const testIds: BaseExportTestIds = {
  formatTabs: 'node-export-format-tabs',
  scopes: 'node-export-scopes',
  preview: 'node-export-preview',
  downloadBtn: 'node-export-download-btn',
  copyBtn: 'node-export-copy-btn',
};

const refreshPreview = async (): Promise<void> => {
  const seq = ++buildSeq;
  if (!props.show) return;
  isBuilding.value = true;
  try {
    const result = await buildNodesExportPayload(scopedNodes.value, {
      format: format.value,
      syncNodeName: syncNodeName.value,
      readableFragment: format.value === 'uri' && readableFragment.value,
    });
    if (seq === buildSeq) {
      exportResult.value = result;
    }
  } finally {
    if (seq === buildSeq) {
      isBuilding.value = false;
    }
  }
};

watch(
  [
    () => props.show,
    scope,
    format,
    onlyEnabled,
    syncNodeName,
    readableFragment,
    () => props.manualNodes,
    () => props.filteredNodes,
  ],
  ([visible]) => {
    if (visible) {
      void refreshPreview();
    }
  },
  { immediate: true },
);
</script>

<template>
  <BaseExportModal
    :build-filename="() => buildExportFilename(scope, format)"
    :close-label="t('nodeDetail.close')"
    :copied-reset-ms="1500"
    :copied-success-text="t('nodeExport.copiedSuccess', { count: exportResult.exportedCount })"
    :count-badge-text="t('nodeExport.countBadge', { count: exportResult.exportedCount })"
    :downloaded-success-text="t('nodeExport.downloadedSuccess', { count: exportResult.exportedCount })"
    :empty-notice-text="t('nodeExport.emptyNotice')"
    :filtered-count="filteredNodes.length"
    :format="format"
    :format-tabs="formatTabs"
    :has-active-filters="hasActiveFilters"
    :initial-scope="initialScope"
    :is-building="isBuilding"
    :preview-truncated-text="t('nodeExport.previewTruncated')"
    :result="exportResult"
    :scope="scope"
    :selected-count="selectedCount"
    :show="show"
    :subtitle="t('nodeExport.subtitle')"
    :test-ids="testIds"
    :title="t('nodeExport.title')"
    :total-count="manualNodes.length"
    :truncated-badge-text="t('nodeExport.truncatedBadge')"
    :wrap-preview="format === 'base64'"
    dialog-size="4xl"
    prefer-filtered-when-idle
    trigger-class="px-3 py-1.5"
    @update:format="
      (val) => {
        format = val as NodeExportFormat;
      }
    "
    @update:scope="
      (val) => {
        scope = val;
      }
    "
    @update:show="emit('update:show', $event)"
  >
    <template #options>
      <div :class="exportSwitchGridClass" class="grid grid-cols-1 gap-2">
        <div class="flex h-10 items-center justify-between gap-3 rounded-md border border-line bg-surface/80 px-3">
          <span class="truncate text-xs font-medium text-fg">{{ t('nodeExport.syncNodeName') }}</span>
          <Switch v-model="syncNodeName" />
        </div>
        <div
          v-if="format === 'uri'"
          :title="t('nodeExport.readableFragmentDesc')"
          class="flex h-10 items-center justify-between gap-3 rounded-md border border-line bg-surface/80 px-3"
        >
          <span class="truncate text-xs font-medium text-fg">{{ t('nodeExport.readableFragment') }}</span>
          <Switch v-model="readableFragment" />
        </div>
        <div
          v-if="hasDisabledInScope"
          class="flex h-10 items-center justify-between gap-3 rounded-md border border-line bg-surface/80 px-3"
        >
          <span class="truncate text-xs font-medium text-fg">{{ t('nodeExport.onlyEnabled') }}</span>
          <Switch v-model="onlyEnabled" />
        </div>
      </div>
    </template>

    <template #warning>
      <div
        v-if="exportResult.skippedCount > 0"
        class="rounded-md border border-amber-500/30 bg-amber-500/10 px-3.5 py-2 text-xs text-status-warning"
      >
        {{
          t('nodeExport.clashSkippedWarning', {
            count: exportResult.skippedCount,
            names: exportResult.skippedNames.slice(0, 3).join(', '),
          })
        }}
      </div>
    </template>

    <template #footer-notice>
      <div
        class="flex items-start gap-2 rounded-md border border-line/70 bg-inset/40 px-3.5 py-2.5 text-xs text-fg-muted"
      >
        <Info class="mt-0.5 h-3.5 w-3.5 shrink-0 text-fg-subtle" />
        <span class="leading-relaxed">{{ t('nodeExport.reimportRenameTip') }}</span>
      </div>
    </template>
  </BaseExportModal>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import type { ManualNodeItem } from '@/core/types.js';
import { formatBytes } from '@/core/utils/format-utils.js';
import { Check, Copy, Download, Info, Loader2, X } from '@lucide/vue';
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import { useI18n } from '@/i18n/index.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import { downloadTextFile } from '@/utils/import-file.js';
import {
  buildExportFilename,
  buildNodesExportPayload,
  resolveExportNodes,
  type NodeExportFormat,
  type NodeExportResult,
  type NodeExportScope,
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
const { showToast } = useToastStore();

const scope = ref<NodeExportScope>('all');
const format = ref<NodeExportFormat>('uri');
const onlyEnabled = ref(false);
const syncNodeName = ref(true);
const readableFragment = ref(false);
const isBuilding = ref(false);
const copied = ref(false);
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

const selectedCount = computed(() => {
  const idSet = props.selectedNodeIds;
  if (!idSet || idSet.size === 0) return 0;
  return props.manualNodes.filter((n) => idSet.has(n.id)).length;
});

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

const scopeOptions = computed(() => {
  const items: Array<{ key: NodeExportScope; label: string; count: number }> = [];
  if (selectedCount.value > 0) {
    items.push({
      key: 'selected',
      label: t('nodeExport.scopeSelected', { count: selectedCount.value }),
      count: selectedCount.value,
    });
  }
  if (props.hasActiveFilters) {
    items.push({
      key: 'filtered',
      label: t('nodeExport.scopeFiltered', { count: props.filteredNodes.length }),
      count: props.filteredNodes.length,
    });
  }
  items.push({
    key: 'all',
    label: t('nodeExport.scopeAll', { count: props.manualNodes.length }),
    count: props.manualNodes.length,
  });
  return items;
});

const formatTabs = computed<Array<{ key: NodeExportFormat; label: string }>>(() => [
  { key: 'uri', label: t('nodeExport.formatUri') },
  { key: 'base64', label: t('nodeExport.formatBase64') },
  { key: 'clash', label: t('nodeExport.formatClash') },
  { key: 'json', label: t('nodeExport.formatJson') },
]);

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
  () => props.show,
  (visible) => {
    if (visible) {
      copied.value = false;
      if (props.initialScope === 'selected' && selectedCount.value > 0) {
        scope.value = 'selected';
      } else if (props.initialScope === 'filtered' && props.hasActiveFilters) {
        scope.value = 'filtered';
      } else if (props.hasActiveFilters && props.initialScope !== 'all') {
        scope.value = 'filtered';
      } else {
        scope.value = 'all';
      }
      void refreshPreview();
    }
  },
  { immediate: true },
);

watch(
  [scope, format, onlyEnabled, syncNodeName, readableFragment, () => props.manualNodes, () => props.filteredNodes],
  () => {
    if (props.show) {
      copied.value = false;
      void refreshPreview();
    }
  },
);

const formattedSize = computed(() => formatBytes(exportResult.value.byteSize));

const exportSwitchGridClass = computed(() => {
  const count = 1 + (format.value === 'uri' ? 1 : 0) + (hasDisabledInScope.value ? 1 : 0);
  return count >= 3 ? 'sm:grid-cols-3' : 'sm:grid-cols-2';
});

const canExport = computed(
  () => !isBuilding.value && exportResult.value.exportedCount > 0 && Boolean(exportResult.value.content),
);

const handleCopy = async (): Promise<void> => {
  if (!canExport.value) return;
  const ok = await copyTextToClipboard(exportResult.value.content);
  if (ok) {
    copied.value = true;
    showToast(t('nodeExport.copiedSuccess', { count: exportResult.value.exportedCount }), 'success');
    setTimeout(() => {
      copied.value = false;
    }, 1500);
  } else {
    showToast(t('notices.copyFailed'), 'error');
  }
};

const handleDownload = (): void => {
  if (!canExport.value) return;
  const filename = buildExportFilename(scope.value, format.value);
  downloadTextFile(exportResult.value.content, filename, exportResult.value.mimeType);
  showToast(t('nodeExport.downloadedSuccess', { count: exportResult.value.exportedCount }), 'success');
};
</script>

<template>
  <Dialog :open="show" @update:open="emit('update:show', $event)">
    <DialogContent :aria-describedby="undefined" size="4xl">
      <DialogHeader>
        <div class="flex items-start justify-between gap-3">
          <div class="min-w-0 flex-1">
            <DialogTitle>
              {{ t('nodeExport.title') }}
            </DialogTitle>
            <p class="mt-0.5 text-xs text-fg-muted">
              {{ t('nodeExport.subtitle') }}
            </p>
          </div>
          <button
            :aria-label="t('nodeDetail.close')"
            class="flex h-8 w-8 shrink-0 items-center justify-center rounded-md border border-transparent text-fg-muted transition-colors hover:border-line hover:bg-hover hover:text-fg"
            type="button"
            @click="emit('update:show', false)"
          >
            <X class="h-4 w-4" />
          </button>
        </div>
      </DialogHeader>

      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
      <div class="space-y-4">
        <!-- 顶部统一工具栏：左侧导出格式 Tabs，右侧导出范围胶囊 -->
        <div class="flex flex-wrap items-center justify-between gap-2.5">
          <Tabs v-model="format">
            <TabsList variant="modal" data-testid="node-export-format-tabs">
              <TabsTrigger v-for="tab in formatTabs" :key="tab.key" :value="tab.key" variant="modal" class="px-3 py-1.5">
                {{ tab.label }}
              </TabsTrigger>
            </TabsList>
          </Tabs>

          <div class="flex flex-wrap items-center gap-1.5" data-testid="node-export-scopes">
            <button
              v-for="item in scopeOptions"
              :key="item.key"
              :class="
                scope === item.key
                  ? 'border-line-strong bg-active text-fg font-semibold'
                  : 'border-line bg-transparent text-fg-muted hover:bg-hover hover:text-fg'
              "
              class="rounded-md border px-2.5 py-1.5 text-xs transition-colors whitespace-nowrap cursor-pointer"
              type="button"
              @click="scope = item.key"
            >
              {{ item.label }}
            </button>
          </div>
        </div>

        <!-- 导出选项卡片开关组 -->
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

        <!-- 警告提示（Clash 不兼容协议） -->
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

        <!-- 统一预览卡片 -->
        <div class="overflow-hidden rounded-md border border-line bg-inset/50">
          <div
            class="flex min-h-10 flex-wrap items-center justify-between gap-2 border-b border-line bg-surface/40 px-3.5 py-2 text-xs"
          >
            <div class="flex items-center gap-2">
              <span class="font-semibold text-fg-muted">{{ t('nodeExport.previewLabel') }}</span>
              <span
                class="rounded border border-line bg-inset px-1.5 py-0.5 font-mono text-[11px] uppercase text-fg-subtle"
              >
                .{{ exportResult.extension }}
              </span>
              <span
                v-if="exportResult.isTruncated"
                class="rounded border border-amber-500/30 bg-amber-500/10 px-1.5 py-0.5 text-[11px] text-status-warning"
              >
                {{ t('nodeExport.truncatedBadge') }}
              </span>
            </div>
            <div class="flex items-center gap-2 font-mono text-fg-subtle">
              <Loader2 v-if="isBuilding" class="h-3 w-3 animate-spin" />
              <span>{{ t('nodeExport.countBadge', { count: exportResult.exportedCount }) }}</span>
              <span aria-hidden="true">·</span>
              <span>{{ formattedSize }}</span>
            </div>
          </div>

          <div
            v-if="exportResult.exportedCount === 0 && !isBuilding"
            class="px-4 py-10 text-center text-xs text-fg-subtle"
          >
            {{ t('nodeExport.emptyNotice') }}
          </div>

          <template v-else>
            <pre
              :class="format === 'base64' ? 'whitespace-pre-wrap break-all' : 'whitespace-pre overflow-x-auto'"
              class="modal-scrollbar max-h-72 overflow-y-auto px-4 py-3 font-mono text-xs leading-6 text-fg"
              data-testid="node-export-preview"
              >{{ exportResult.previewContent }}</pre>
            <div
              v-if="exportResult.isTruncated"
              class="border-t border-line bg-surface/30 px-3.5 py-2 text-xs text-fg-subtle"
            >
              {{ t('nodeExport.previewTruncated') }}
            </div>
          </template>
        </div>

        <!-- 原地改名提示 -->
        <div
          class="flex items-start gap-2 rounded-md border border-line/70 bg-inset/40 px-3.5 py-2.5 text-xs text-fg-muted"
        >
          <Info class="mt-0.5 h-3.5 w-3.5 shrink-0 text-fg-subtle" />
          <span class="leading-relaxed">{{ t('nodeExport.reimportRenameTip') }}</span>
        </div>
      </div>
      </div>

      <DialogFooter>
        <Button
          :disabled="!canExport"
          data-testid="node-export-download-btn"
          size="sm"
          type="button"
          variant="secondary"
          @click="handleDownload"
        >
          <Download class="h-3.5 w-3.5 shrink-0" />
          <span>{{ t('actions.downloadFile') }}</span>
        </Button>
        <Button
          :disabled="!canExport"
          data-testid="node-export-copy-btn"
          size="sm"
          type="button"
          variant="primary"
          @click="handleCopy"
        >
          <Check v-if="copied" class="h-3.5 w-3.5 shrink-0 text-emerald-500" />
          <Copy v-else class="h-3.5 w-3.5 shrink-0" />
          <span>{{ t('actions.copyAll') }}</span>
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>

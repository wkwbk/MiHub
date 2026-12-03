<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import type { ManualNodeItem } from '@/core/types.js';
import { ArrowRight, Check, Copy, RotateCcw, X } from '@lucide/vue';
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import LineNumberTextarea from '@/components/ui/LineNumberTextarea.vue';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import { useI18n } from '@/i18n/index.js';
import { useToastStore } from '@/stores/useToastStore.js';
import type { NodeRenameUpdate } from '@/stores/useDataStore.js';
import type { NodeInspectMap } from '@/composables/manual-nodes/filters.js';
import { resolveExportNodes, type NodeExportScope } from '@/composables/manual-nodes/export.js';
import {
  BATCH_RENAME_TEMPLATE_PRESETS,
  BATCH_RENAME_TEMPLATE_VARS,
  buildBatchRenamePlan,
  extractRenameUpdates,
  type BatchRenameIndexScope,
  type BatchRenameMode,
} from '@/composables/manual-nodes/batch-rename.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';

const props = withDefaults(
  defineProps<{
    show?: boolean;
    manualNodes?: ManualNodeItem[];
    filteredNodes?: ManualNodeItem[];
    selectedNodeIds?: Set<string>;
    initialScope?: NodeExportScope;
    hasActiveFilters?: boolean;
    nodeInspectMap?: NodeInspectMap;
    isApplying?: boolean;
  }>(),
  {
    show: false,
    manualNodes: () => [],
    filteredNodes: () => [],
    selectedNodeIds: () => new Set<string>(),
    initialScope: 'all',
    hasActiveFilters: false,
    nodeInspectMap: () => ({}),
    isApplying: false,
  },
);

const emit = defineEmits<{
  'update:show': [value: boolean];
  confirm: [updates: NodeRenameUpdate[]];
}>();

const { t } = useI18n();
const { showToast } = useToastStore();

const scope = ref<NodeExportScope>('all');
const mode = ref<BatchRenameMode>('rules');

// Rules mode state
const findText = ref('');
const replaceText = ref('');
const useRegex = ref(false);
const caseSensitive = ref(false);
const stripEmoji = ref(false);
const prefixText = ref('');
const suffixText = ref('');

// Template mode state
const templateStr = ref('{emoji}{region}-{PROTOCOL}-{index:2}');
const indexStart = ref(1);
const indexScope = ref<BatchRenameIndexScope>('regionProtocol');
const enableEmoji = ref(true);

// Lines mode state
const linesText = ref('');
const copiedLines = ref(false);

// Preview toggle
const onlyChanged = ref(false);

const selectedCount = computed(() => {
  const idSet = props.selectedNodeIds;
  if (!idSet || idSet.size === 0) return 0;
  return props.manualNodes.filter((n) => idSet.has(n.id)).length;
});

const scopedNodes = computed(() =>
  resolveExportNodes(props.manualNodes, {
    scope: scope.value,
    filteredNodes: props.filteredNodes,
    selectedIds: props.selectedNodeIds,
    onlyEnabled: false,
  }),
);

const scopeOptions = computed(() => {
  const items: Array<{ key: NodeExportScope; label: string }> = [];
  if (selectedCount.value > 0) {
    items.push({
      key: 'selected',
      label: t('nodeExport.scopeSelected', { count: selectedCount.value }),
    });
  }
  if (props.hasActiveFilters) {
    items.push({
      key: 'filtered',
      label: t('nodeExport.scopeFiltered', { count: props.filteredNodes.length }),
    });
  }
  items.push({
    key: 'all',
    label: t('nodeExport.scopeAll', { count: props.manualNodes.length }),
  });
  return items;
});

const modeTabs = computed<Array<{ key: BatchRenameMode; label: string }>>(() => [
  { key: 'rules', label: t('batchRename.modeRules') },
  { key: 'template', label: t('batchRename.modeTemplate') },
  { key: 'lines', label: t('batchRename.modeLines') },
]);

const indexScopeOptions = computed<Array<{ value: BatchRenameIndexScope; label: string }>>(() => [
  { value: 'regionProtocol', label: t('batchRename.indexScopeRegionProtocol') },
  { value: 'region', label: t('batchRename.indexScopeRegion') },
  { value: 'protocol', label: t('batchRename.indexScopeProtocol') },
  { value: 'global', label: t('batchRename.indexScopeGlobal') },
]);

const resetLinesFromScope = (): void => {
  linesText.value = scopedNodes.value.map((n) => n.name || '').join('\n');
};

watch(
  () => props.show,
  (visible) => {
    if (visible) {
      if (props.initialScope === 'selected' && selectedCount.value > 0) {
        scope.value = 'selected';
      } else if (props.initialScope === 'filtered' && props.hasActiveFilters) {
        scope.value = 'filtered';
      } else if (props.hasActiveFilters && props.initialScope !== 'all') {
        scope.value = 'filtered';
      } else {
        scope.value = 'all';
      }
      resetLinesFromScope();
    }
  },
  { immediate: true },
);

watch(scope, () => {
  if (props.show) {
    resetLinesFromScope();
  }
});

const plan = computed(() =>
  buildBatchRenamePlan(scopedNodes.value, {
    mode: mode.value,
    rules: {
      find: findText.value,
      replace: replaceText.value,
      useRegex: useRegex.value,
      caseSensitive: caseSensitive.value,
      stripEmoji: stripEmoji.value,
      prefix: prefixText.value,
      suffix: suffixText.value,
    },
    template: {
      template: templateStr.value,
      indexStart: Number(indexStart.value) || 1,
      indexScope: indexScope.value,
      enableEmoji: enableEmoji.value,
    },
    linesText: linesText.value,
    inspectMap: props.nodeInspectMap,
  }),
);

const planErrorText = computed(() => {
  if (plan.value.error === 'UNSAFE_REGEX') return t('batchRename.unsafeRegexError');
  if (plan.value.error === 'INVALID_REGEX') return t('batchRename.invalidRegexError');
  return '';
});

const previewItems = computed(() => {
  const base = onlyChanged.value ? plan.value.items.filter((item) => item.changed) : plan.value.items;
  return base.slice(0, 100);
});

const overflowPreviewCount = computed(() => {
  const total = onlyChanged.value ? plan.value.changedCount : plan.value.totalCount;
  return Math.max(0, total - previewItems.value.length);
});

const canApply = computed(() => !props.isApplying && !plan.value.error && plan.value.changedCount > 0);

const copyAllNames = async (): Promise<void> => {
  const content = scopedNodes.value.map((n) => n.name || '').join('\n');
  const ok = await copyTextToClipboard(content);
  if (ok) {
    copiedLines.value = true;
    showToast(t('notices.copied'), 'success');
    setTimeout(() => {
      copiedLines.value = false;
    }, 1500);
  } else {
    showToast(t('notices.copyFailed'), 'error');
  }
};

const handleApply = (): void => {
  if (!canApply.value) return;
  const updates = extractRenameUpdates(plan.value);
  if (updates.length === 0) return;
  emit('confirm', updates);
};
</script>

<template>
  <Dialog :open="show" @update:open="emit('update:show', $event)">
    <DialogContent :aria-describedby="undefined" size="4xl">
      <DialogHeader>
        <div class="flex items-start justify-between gap-3">
          <div class="min-w-0 flex-1">
            <DialogTitle>
              {{ t('batchRename.title') }}
            </DialogTitle>
            <p class="mt-0.5 text-xs text-fg-muted">
              {{ t('batchRename.subtitle') }}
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
        <!-- 顶部统一工具栏：左侧重命名模式 Tabs，右侧目标范围胶囊 -->
        <div class="flex flex-wrap items-center justify-between gap-2.5">
          <Tabs v-model="mode">
            <TabsList variant="modal" data-testid="batch-rename-mode-tabs">
              <TabsTrigger v-for="tab in modeTabs" :key="tab.key" :value="tab.key" variant="modal" class="px-3 py-1.5">
                {{ tab.label }}
              </TabsTrigger>
            </TabsList>
          </Tabs>

          <div class="flex flex-wrap items-center gap-1.5" data-testid="batch-rename-scopes">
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

        <!-- 模式 1: 查找替换 / 前后缀 -->
        <div v-if="mode === 'rules'" class="space-y-3.5 rounded-md border border-line bg-inset/30 p-3.5 sm:p-4">
          <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div>
              <label class="mb-1.5 block text-xs font-medium text-fg-muted">{{ t('batchRename.findLabel') }}</label>
              <input
                v-model="findText"
                :placeholder="t('batchRename.findPlaceholder')"
                class="h-9 w-full rounded-md border border-line bg-inset px-3 font-mono text-xs text-fg outline-none transition-colors focus:border-line-strong placeholder:text-fg-subtle"
                data-testid="batch-rename-find-input"
                type="text"
              />
            </div>
            <div>
              <label class="mb-1.5 block text-xs font-medium text-fg-muted">{{ t('batchRename.replaceLabel') }}</label>
              <input
                v-model="replaceText"
                :placeholder="t('batchRename.replacePlaceholder')"
                class="h-9 w-full rounded-md border border-line bg-inset px-3 font-mono text-xs text-fg outline-none transition-colors focus:border-line-strong placeholder:text-fg-subtle"
                data-testid="batch-rename-replace-input"
                type="text"
              />
            </div>
            <div>
              <label class="mb-1.5 block text-xs font-medium text-fg-muted">{{ t('batchRename.prefixLabel') }}</label>
              <input
                v-model="prefixText"
                :placeholder="t('batchRename.prefixPlaceholder')"
                class="h-9 w-full rounded-md border border-line bg-inset px-3 font-mono text-xs text-fg outline-none transition-colors focus:border-line-strong placeholder:text-fg-subtle"
                data-testid="batch-rename-prefix-input"
                type="text"
              />
            </div>
            <div>
              <label class="mb-1.5 block text-xs font-medium text-fg-muted">{{ t('batchRename.suffixLabel') }}</label>
              <input
                v-model="suffixText"
                :placeholder="t('batchRename.suffixPlaceholder')"
                class="h-9 w-full rounded-md border border-line bg-inset px-3 font-mono text-xs text-fg outline-none transition-colors focus:border-line-strong placeholder:text-fg-subtle"
                data-testid="batch-rename-suffix-input"
                type="text"
              />
            </div>
          </div>

          <div class="grid grid-cols-1 gap-2 border-t border-line pt-3 sm:grid-cols-3">
            <div class="flex h-10 items-center justify-between gap-3 rounded-md border border-line bg-surface/80 px-3">
              <span class="truncate text-xs font-medium text-fg">{{ t('batchRename.useRegex') }}</span>
              <Switch v-model="useRegex" />
            </div>
            <div class="flex h-10 items-center justify-between gap-3 rounded-md border border-line bg-surface/80 px-3">
              <span class="truncate text-xs font-medium text-fg">{{ t('batchRename.caseSensitive') }}</span>
              <Switch v-model="caseSensitive" />
            </div>
            <div class="flex h-10 items-center justify-between gap-3 rounded-md border border-line bg-surface/80 px-3">
              <span class="truncate text-xs font-medium text-fg">{{ t('batchRename.stripEmoji') }}</span>
              <Switch v-model="stripEmoji" />
            </div>
          </div>
        </div>

        <!-- 模式 2: 模板重命名 -->
        <div v-else-if="mode === 'template'" class="space-y-3.5 rounded-md border border-line bg-inset/30 p-3.5 sm:p-4">
          <div>
            <label class="mb-1.5 block text-xs font-medium text-fg-muted">{{ t('batchRename.templateLabel') }}</label>
            <input
              v-model="templateStr"
              class="h-9 w-full rounded-md border border-line bg-inset px-3 font-mono text-xs text-fg outline-none transition-colors focus:border-line-strong placeholder:text-fg-subtle"
              data-testid="batch-rename-template-input"
              placeholder="{emoji}{region}-{PROTOCOL}-{index:2}"
              type="text"
            />
          </div>

          <div class="space-y-2.5">
            <div class="grid grid-cols-1 gap-1.5 sm:grid-cols-[3.75rem_minmax(0,1fr)] sm:items-start sm:gap-1.5">
              <span class="pt-1 text-xs font-medium text-fg-subtle whitespace-nowrap">
                {{ t('batchRename.varsLabel') }}
              </span>
              <div class="flex flex-wrap gap-1.5">
                <button
                  v-for="tag in BATCH_RENAME_TEMPLATE_VARS"
                  :key="tag"
                  class="rounded border border-line bg-inset/80 px-2 py-0.5 font-mono text-xs text-fg-muted transition-colors hover:border-line-strong hover:bg-hover hover:text-fg cursor-pointer"
                  type="button"
                  @click="templateStr = `${templateStr}${tag}`"
                >
                  {{ tag }}
                </button>
              </div>
            </div>

            <div class="grid grid-cols-1 gap-1.5 sm:grid-cols-[3.75rem_minmax(0,1fr)] sm:items-start sm:gap-1.5">
              <span class="pt-1 text-xs font-medium text-fg-subtle whitespace-nowrap">
                {{ t('batchRename.presetsLabel') }}
              </span>
              <div class="flex flex-wrap gap-1.5">
                <button
                  v-for="preset in BATCH_RENAME_TEMPLATE_PRESETS"
                  :key="preset.key"
                  :class="
                    templateStr === preset.template
                      ? 'border-line-strong bg-active font-medium text-fg'
                      : 'border-line bg-surface/70 text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg'
                  "
                  :title="preset.template"
                  class="rounded-md border px-2.5 py-1 text-xs transition-colors cursor-pointer"
                  type="button"
                  @click="templateStr = preset.template"
                >
                  {{ t(`batchRename.presets.${preset.key}`) }}
                </button>
              </div>
            </div>
          </div>

          <div class="grid grid-cols-1 gap-2 border-t border-line pt-3.5 sm:grid-cols-3">
            <div class="flex h-10 items-center gap-3 rounded-md border border-line bg-surface/80 px-3">
              <span class="shrink-0 text-xs font-medium text-fg whitespace-nowrap">{{
                t('batchRename.indexStartLabel')
              }}</span>
              <input
                v-model.number="indexStart"
                class="h-7 min-w-0 flex-1 rounded border border-line bg-inset px-2.5 font-mono text-xs text-fg outline-none focus:border-line-strong"
                min="0"
                type="number"
              />
            </div>
            <div class="flex h-10 items-center gap-3 rounded-md border border-line bg-surface/80 px-3">
              <span class="shrink-0 text-xs font-medium text-fg whitespace-nowrap">{{
                t('batchRename.indexScopeLabel')
              }}</span>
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
        </div>

        <!-- 模式 3: 逐行名称编辑 -->
        <div v-else class="space-y-3 rounded-md border border-line bg-inset/30 p-3.5 sm:p-4">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <span class="text-xs text-fg-muted">{{ t('batchRename.linesHint') }}</span>
            <div class="flex items-center gap-2">
              <button
                class="inline-flex items-center gap-1.5 rounded-md border border-line px-2.5 py-1 text-xs text-fg-muted transition-colors hover:border-line-strong hover:bg-hover hover:text-fg cursor-pointer"
                type="button"
                @click="copyAllNames"
              >
                <Check v-if="copiedLines" class="h-3.5 w-3.5 text-status-success" />
                <Copy v-else class="h-3.5 w-3.5" />
                {{ t('batchRename.copyNames') }}
              </button>
              <button
                class="inline-flex items-center gap-1.5 rounded-md border border-line px-2.5 py-1 text-xs text-fg-muted transition-colors hover:border-line-strong hover:bg-hover hover:text-fg cursor-pointer"
                type="button"
                @click="resetLinesFromScope"
              >
                <RotateCcw class="h-3.5 w-3.5" />
                {{ t('batchRename.resetLines') }}
              </button>
            </div>
          </div>

          <LineNumberTextarea
            v-model="linesText"
            :placeholder="t('batchRename.linesPlaceholder')"
            :rows="7"
            data-testid="batch-rename-lines-textarea"
          />

          <div
            v-if="plan.lineCountMismatch"
            class="rounded-md border border-amber-500/30 bg-amber-500/10 px-3.5 py-2 text-xs text-status-warning"
          >
            {{
              t('batchRename.lineCountMismatch', {
                actual: plan.lineCountMismatch.actual,
                expected: plan.lineCountMismatch.expected,
              })
            }}
          </div>
        </div>

        <!-- 正则错误提示 -->
        <div
          v-if="planErrorText"
          class="rounded-md border border-red-500/30 bg-red-500/10 px-3.5 py-2 text-xs text-status-danger"
          data-testid="batch-rename-error"
        >
          {{ planErrorText }}
        </div>

        <!-- 实时变更对比卡片 -->
        <div class="overflow-hidden rounded-md border border-line bg-inset/50">
          <div
            class="flex min-h-10 flex-wrap items-center justify-between gap-2 border-b border-line bg-surface/40 px-3.5 py-2"
          >
            <div class="flex items-center gap-2 text-xs">
              <span class="font-semibold text-fg-muted">
                {{ t('batchRename.previewTitle', { changed: plan.changedCount, total: plan.totalCount }) }}
              </span>
              <span
                :class="
                  plan.changedCount > 0
                    ? 'border-emerald-500/30 bg-emerald-500/10 text-status-success'
                    : 'border-line bg-inset text-fg-subtle'
                "
                class="rounded border px-1.5 py-0.5 font-mono text-[11px]"
              >
                {{ plan.changedCount }}/{{ plan.totalCount }}
              </span>
            </div>
            <div class="inline-flex items-center gap-2">
              <span class="text-xs font-medium text-fg-muted whitespace-nowrap">{{
                t('batchRename.onlyChanged')
              }}</span>
              <Switch v-model="onlyChanged" />
            </div>
          </div>

          <div v-if="previewItems.length === 0" class="px-4 py-8 text-center text-xs text-fg-subtle">
            {{ t('batchRename.noChangesPreview') }}
          </div>

          <template v-else>
            <div
              class="grid grid-cols-[2.25rem_minmax(0,1fr)_1.25rem_minmax(0,1fr)] items-center gap-2 border-b border-line bg-surface/20 px-3 py-1.5 text-[11px] font-medium text-fg-subtle"
            >
              <span class="text-center font-mono">#</span>
              <span>{{ t('batchRename.colOldName') }}</span>
              <span></span>
              <span>{{ t('batchRename.colNewName') }}</span>
            </div>
            <div
              class="modal-scrollbar max-h-60 overflow-y-auto divide-y divide-line-subtle"
              data-testid="batch-rename-preview-list"
            >
              <div
                v-for="(item, idx) in previewItems"
                :key="item.id"
                :class="item.changed ? 'bg-emerald-500/[0.04]' : ''"
                class="grid grid-cols-[2.25rem_minmax(0,1fr)_1.25rem_minmax(0,1fr)] items-center gap-2 px-3 py-2 text-xs transition-colors"
              >
                <span class="text-center font-mono text-[11px] text-fg-subtle">
                  {{ String(idx + 1).padStart(2, '0') }}
                </span>
                <span :title="item.oldName || t('manualNodes.unnamed')" class="truncate text-fg-muted">
                  {{ item.oldName || t('manualNodes.unnamed') }}
                </span>
                <ArrowRight
                  :class="item.changed ? 'text-status-success' : 'text-fg-subtle/60'"
                  class="h-3.5 w-3.5 justify-self-center shrink-0"
                />
                <span
                  :class="item.changed ? 'font-medium text-status-success' : 'text-fg-subtle'"
                  :title="item.newName || t('manualNodes.unnamed')"
                  class="truncate"
                >
                  {{ item.newName || t('manualNodes.unnamed') }}
                </span>
              </div>
              <div v-if="overflowPreviewCount > 0" class="px-3 py-2 text-center font-mono text-xs text-fg-subtle">
                {{ t('manualNodes.moreNodes', { count: overflowPreviewCount }) }}
              </div>
            </div>
          </template>
        </div>
      </div>
      </div>

      <DialogFooter>
        <Button size="sm" type="button" variant="secondary" @click="emit('update:show', false)">
          {{ t('actions.cancel') }}
        </Button>
        <Button
          :disabled="!canApply"
          data-testid="batch-rename-apply-btn"
          size="sm"
          type="button"
          variant="primary"
          @click="handleApply"
        >
          {{ t('batchRename.applyButton', { count: plan.changedCount }) }}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>

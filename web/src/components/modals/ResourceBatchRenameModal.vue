<script setup lang="ts">
import { computed, ref, watch } from 'vue';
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
import { Switch } from '@/components/ui/switch/index.js';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import { useI18n } from '@/i18n/index.js';
import { useToastStore } from '@/stores/useToastStore.js';
import type { ResourceRenameUpdate } from '@/stores/useDataStore.js';
import {
  RESOURCE_RENAME_TEMPLATE_PRESETS,
  RESOURCE_RENAME_TEMPLATE_VARS,
  buildResourceBatchRenamePlan,
  extractResourceRenameUpdates,
  resolveScopedResources,
  type RenameableResource,
  type ResourceBatchRenameMode,
  type ResourceScope,
} from '@/composables/common/resource-batch-rename.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';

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
const { showToast } = useToastStore();

const scope = ref<ResourceScope>('selected');
const mode = ref<ResourceBatchRenameMode>('rules');

// Rules mode state
const findText = ref('');
const replaceText = ref('');
const useRegex = ref(false);
const caseSensitive = ref(false);
const stripEmoji = ref(false);
const prefixText = ref('');
const suffixText = ref('');

// Template mode state
const templateStr = ref('{name}-{index:2}');
const indexStart = ref(1);

// Lines mode state
const linesText = ref('');
const copiedLines = ref(false);

// Preview toggle
const onlyChanged = ref(false);

const modalTitle = computed(() =>
  props.kind === 'subscription' ? t('resourceBatchRename.subscriptionTitle') : t('resourceBatchRename.profileTitle'),
);

const selectedCount = computed(() => {
  const idSet = props.selectedIds;
  if (!idSet || idSet.size === 0) return 0;
  return props.items.filter((item) => idSet.has(item.id)).length;
});

const scopedItems = computed(() =>
  resolveScopedResources(props.items, {
    scope: scope.value,
    filteredItems: props.filteredItems,
    selectedIds: props.selectedIds,
    onlyEnabled: false,
  }),
);

const scopeOptions = computed(() => {
  const result: Array<{ key: ResourceScope; label: string }> = [];
  if (selectedCount.value > 0) {
    result.push({
      key: 'selected',
      label: t('nodeExport.scopeSelected', { count: selectedCount.value }),
    });
  }
  if (props.hasActiveFilters) {
    result.push({
      key: 'filtered',
      label: t('nodeExport.scopeFiltered', { count: props.filteredItems.length }),
    });
  }
  result.push({
    key: 'all',
    label: t('nodeExport.scopeAll', { count: props.items.length }),
  });
  return result;
});

const modeTabs = computed<Array<{ key: ResourceBatchRenameMode; label: string }>>(() => [
  { key: 'rules', label: t('batchRename.modeRules') },
  { key: 'template', label: t('batchRename.modeTemplate') },
  { key: 'lines', label: t('batchRename.modeLines') },
]);

function syncLinesFromScoped() {
  linesText.value = scopedItems.value.map((item) => String(item.name || '').trim()).join('\n');
}

watch(
  () => props.show,
  (visible) => {
    if (!visible) return;
    if (props.initialScope === 'selected' && selectedCount.value > 0) {
      scope.value = 'selected';
    } else if (props.initialScope === 'filtered' && props.hasActiveFilters) {
      scope.value = 'filtered';
    } else if (selectedCount.value > 0) {
      scope.value = 'selected';
    } else {
      scope.value = 'all';
    }
    syncLinesFromScoped();
  },
  { immediate: true },
);

watch(
  () => [scope.value, mode.value] as const,
  ([, currentMode], [prevScope, prevMode]) => {
    if (currentMode === 'lines' && (prevMode !== 'lines' || prevScope !== scope.value)) {
      syncLinesFromScoped();
    }
  },
);

const plan = computed(() =>
  buildResourceBatchRenamePlan(scopedItems.value, {
    mode: mode.value,
    rules: {
      find: findText.value,
      replace: replaceText.value,
      useRegex: useRegex.value,
      caseSensitive: caseSensitive.value,
      prefix: prefixText.value,
      suffix: suffixText.value,
      stripEmoji: stripEmoji.value,
    },
    template: {
      template: templateStr.value,
      indexStart: indexStart.value,
    },
    linesText: linesText.value,
  }),
);

const visiblePreviewItems = computed(() =>
  onlyChanged.value ? plan.value.items.filter((item) => item.changed) : plan.value.items,
);

const errorMessage = computed(() => {
  if (plan.value.error === 'UNSAFE_REGEX') return t('batchRename.unsafeRegexError');
  if (plan.value.error === 'INVALID_REGEX') return t('batchRename.invalidRegexError');
  return '';
});

const canApply = computed(() => !props.isApplying && !plan.value.error && plan.value.changedCount > 0);

function insertTemplateVar(token: string) {
  templateStr.value = `${templateStr.value}${token}`;
}

function applyPreset(presetTemplate: string) {
  templateStr.value = presetTemplate;
}

async function handleCopyLines() {
  const text = scopedItems.value.map((item) => String(item.name || '').trim()).join('\n');
  if (!text) return;
  const ok = await copyTextToClipboard(text);
  if (ok) {
    copiedLines.value = true;
    showToast(t('notices.copied'), 'success');
    setTimeout(() => {
      copiedLines.value = false;
    }, 1800);
  }
}

function handleApply() {
  if (!canApply.value) return;
  const updates = extractResourceRenameUpdates(plan.value);
  if (updates.length === 0) return;
  emit('confirm', updates);
}
</script>

<template>
  <Dialog :open="show" @update:open="emit('update:show', $event)">
    <DialogContent :aria-describedby="undefined" size="2xl">
      <DialogHeader>
        <div class="flex items-start justify-between gap-4">
          <div class="min-w-0">
            <DialogTitle class="tracking-tight">
              {{ modalTitle }}
            </DialogTitle>
            <p class="mt-0.5 text-xs text-fg-muted">
              {{ t('resourceBatchRename.subtitle') }}
            </p>
          </div>
          <button
            :aria-label="t('actions.close')"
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
        <!-- 顶部工具栏：重命名模式 Tabs + 范围胶囊 -->
        <div class="flex flex-wrap items-center justify-between gap-2.5">
          <Tabs :model-value="mode" @update:model-value="(val) => { mode = val as ResourceBatchRenameMode; }">
            <TabsList data-testid="resource-batch-rename-modes" variant="modal">
              <TabsTrigger v-for="tab in modeTabs" :key="tab.key" :value="tab.key" variant="modal">
                {{ tab.label }}
              </TabsTrigger>
            </TabsList>
          </Tabs>

          <div class="flex flex-wrap items-center gap-1.5" data-testid="resource-batch-rename-scopes">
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
        <div v-if="mode === 'rules'" class="space-y-3 rounded-md border border-line bg-inset/40 p-4">
          <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div>
              <label class="mb-1.5 block text-xs font-medium text-fg-muted">{{ t('batchRename.findLabel') }}</label>
              <input
                v-model="findText"
                :placeholder="t('batchRename.findPlaceholder')"
                class="h-9 w-full rounded-md border border-line bg-surface px-3 text-xs text-fg outline-none transition-colors placeholder:text-fg-subtle focus:border-line-strong"
                data-testid="resource-rename-find-input"
                type="text"
              />
            </div>
            <div>
              <label class="mb-1.5 block text-xs font-medium text-fg-muted">{{ t('batchRename.replaceLabel') }}</label>
              <input
                v-model="replaceText"
                :placeholder="t('batchRename.replacePlaceholder')"
                class="h-9 w-full rounded-md border border-line bg-surface px-3 text-xs text-fg outline-none transition-colors placeholder:text-fg-subtle focus:border-line-strong"
                data-testid="resource-rename-replace-input"
                type="text"
              />
            </div>
            <div>
              <label class="mb-1.5 block text-xs font-medium text-fg-muted">{{ t('batchRename.prefixLabel') }}</label>
              <input
                v-model="prefixText"
                :placeholder="t('batchRename.prefixPlaceholder')"
                class="h-9 w-full rounded-md border border-line bg-surface px-3 text-xs text-fg outline-none transition-colors placeholder:text-fg-subtle focus:border-line-strong"
                data-testid="resource-rename-prefix-input"
                type="text"
              />
            </div>
            <div>
              <label class="mb-1.5 block text-xs font-medium text-fg-muted">{{ t('batchRename.suffixLabel') }}</label>
              <input
                v-model="suffixText"
                :placeholder="t('batchRename.suffixPlaceholder')"
                class="h-9 w-full rounded-md border border-line bg-surface px-3 text-xs text-fg outline-none transition-colors placeholder:text-fg-subtle focus:border-line-strong"
                data-testid="resource-rename-suffix-input"
                type="text"
              />
            </div>
          </div>

          <div class="grid grid-cols-1 gap-2 sm:grid-cols-3">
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
        <div v-else-if="mode === 'template'" class="space-y-3 rounded-md border border-line bg-inset/40 p-4">
          <div class="grid grid-cols-1 gap-3 sm:grid-cols-4">
            <div class="sm:col-span-3">
              <label class="mb-1.5 block text-xs font-medium text-fg-muted">{{ t('batchRename.templateLabel') }}</label>
              <input
                v-model="templateStr"
                class="h-9 w-full rounded-md border border-line bg-surface px-3 font-mono text-xs text-fg outline-none transition-colors focus:border-line-strong"
                data-testid="resource-rename-template-input"
                type="text"
              />
            </div>
            <div>
              <label class="mb-1.5 block text-xs font-medium text-fg-muted">{{ t('batchRename.indexStartLabel') }}</label>
              <input
                v-model.number="indexStart"
                class="h-9 w-full rounded-md border border-line bg-surface px-3 font-mono text-xs text-fg outline-none transition-colors focus:border-line-strong"
                min="0"
                type="number"
              />
            </div>
          </div>

          <div class="space-y-2">
            <div class="flex flex-wrap items-center gap-1.5">
              <span class="mr-0.5 text-[11px] font-medium text-fg-subtle whitespace-nowrap">
                {{ t('batchRename.varsLabel') }}
              </span>
              <button
                v-for="tag in RESOURCE_RENAME_TEMPLATE_VARS"
                :key="tag"
                class="rounded border border-line bg-surface px-2 py-0.5 font-mono text-[11px] text-fg-muted transition-colors hover:border-line-strong hover:bg-hover hover:text-fg cursor-pointer"
                type="button"
                @click="insertTemplateVar(tag)"
              >
                {{ tag }}
              </button>
            </div>

            <div class="flex flex-wrap items-center gap-1.5">
              <span class="mr-0.5 text-[11px] font-medium text-fg-subtle whitespace-nowrap">
                {{ t('batchRename.presetsLabel') }}
              </span>
              <button
                v-for="preset in RESOURCE_RENAME_TEMPLATE_PRESETS"
                :key="preset.key"
                :class="
                  templateStr === preset.template
                    ? 'border-line-strong bg-active text-fg font-medium'
                    : 'border-line bg-surface text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg'
                "
                class="rounded-md border px-2.5 py-1 text-[11px] transition-colors cursor-pointer"
                type="button"
                @click="applyPreset(preset.template)"
              >
                {{ t(`resourceBatchRename.presets.${preset.key}`) }}
              </button>
            </div>
          </div>
        </div>

        <!-- 模式 3: 逐行编辑 -->
        <div v-else class="space-y-2.5 rounded-md border border-line bg-inset/40 p-4">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <span class="text-xs text-fg-muted">{{ t('resourceBatchRename.linesHint') }}</span>
            <div class="flex items-center gap-1.5">
              <button
                class="inline-flex items-center gap-1 rounded-md border border-line bg-surface px-2.5 py-1 text-xs text-fg-muted transition-colors hover:border-line-strong hover:bg-hover hover:text-fg cursor-pointer"
                type="button"
                @click="handleCopyLines"
              >
                <Check v-if="copiedLines" class="h-3 w-3 text-emerald-500" />
                <Copy v-else class="h-3 w-3" />
                {{ t('batchRename.copyNames') }}
              </button>
              <button
                class="inline-flex items-center gap-1 rounded-md border border-line bg-surface px-2.5 py-1 text-xs text-fg-muted transition-colors hover:border-line-strong hover:bg-hover hover:text-fg cursor-pointer"
                type="button"
                @click="syncLinesFromScoped"
              >
                <RotateCcw class="h-3 w-3" />
                {{ t('batchRename.resetLines') }}
              </button>
            </div>
          </div>

          <LineNumberTextarea
            v-model="linesText"
            :placeholder="t('batchRename.linesPlaceholder')"
            :rows="7"
            max-height="12rem"
            textarea-test-id="resource-rename-lines-textarea"
          />

          <div
            v-if="plan.lineCountMismatch"
            class="rounded-md border border-amber-500/30 bg-amber-500/10 px-3 py-1.5 text-xs text-status-warning"
          >
            {{
              t('resourceBatchRename.lineCountMismatch', {
                actual: plan.lineCountMismatch.actual,
                expected: plan.lineCountMismatch.expected,
              })
            }}
          </div>
        </div>

        <!-- 错误提示 -->
        <div
          v-if="errorMessage"
          class="rounded-md border border-red-500/30 bg-red-500/10 px-3.5 py-2 text-xs text-status-danger"
        >
          {{ errorMessage }}
        </div>

        <!-- 实时预览区 -->
        <div class="overflow-hidden rounded-md border border-line bg-inset/50">
          <div
            class="flex min-h-10 flex-wrap items-center justify-between gap-2 border-b border-line bg-surface/40 px-3.5 py-2 text-xs"
          >
            <div class="flex items-center gap-2">
              <span class="font-semibold text-fg-muted">
                {{ t('resourceBatchRename.previewTitle', { changed: plan.changedCount, total: plan.totalCount }) }}
              </span>
            </div>
            <label
              class="inline-flex cursor-pointer items-center gap-2 text-xs text-fg-muted transition-colors hover:text-fg"
            >
              <span>{{ t('batchRename.onlyChanged') }}</span>
              <Switch v-model="onlyChanged" />
            </label>
          </div>

          <div v-if="visiblePreviewItems.length === 0" class="px-4 py-8 text-center text-xs text-fg-subtle">
            {{ t('resourceBatchRename.noChangesPreview') }}
          </div>

          <div v-else class="modal-scrollbar max-h-56 overflow-y-auto" data-testid="resource-rename-preview-list">
            <div
              class="sticky top-0 z-10 grid grid-cols-[minmax(0,1fr)_20px_minmax(0,1fr)] items-center gap-2 border-b border-line bg-surface px-3.5 py-1.5 text-[11px] font-medium text-fg-subtle"
            >
              <span>{{ t('batchRename.colOldName') }}</span>
              <span></span>
              <span>{{ t('batchRename.colNewName') }}</span>
            </div>
            <div class="divide-y divide-line/60">
              <div
                v-for="item in visiblePreviewItems"
                :key="item.id"
                :class="item.changed ? 'bg-surface/40' : ''"
                class="grid grid-cols-[minmax(0,1fr)_20px_minmax(0,1fr)] items-center gap-2 px-3.5 py-2 text-xs"
              >
                <span :title="item.oldName" class="truncate text-fg-muted">{{ item.oldName }}</span>
                <ArrowRight
                  :class="item.changed ? 'text-fg' : 'text-fg-subtle/40'"
                  class="mx-auto h-3.5 w-3.5 shrink-0"
                />
                <span
                  :class="item.changed ? 'font-medium text-fg' : 'text-fg-subtle'"
                  :title="item.newName"
                  class="truncate"
                >
                  {{ item.newName }}
                </span>
              </div>
            </div>
          </div>
        </div>
      </div>
      </div>

      <DialogFooter>
        <Button size="sm" type="button" variant="secondary" @click="emit('update:show', false)">
          {{ t('actions.cancel') }}
        </Button>
        <Button
          :disabled="!canApply"
          data-testid="resource-rename-apply-btn"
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

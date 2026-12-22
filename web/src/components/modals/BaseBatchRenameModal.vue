<script lang="ts" setup>
import { computed, ref, watch } from 'vue';
import { ArrowRight, Check, Copy, RotateCcw, X } from '@lucide/vue';
import { Dialog, DialogBody, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog/index.js';
import { ScrollArea } from '@/components/ui/scroll-area/index.js';
import { Button } from '@/components/ui/button/index.js';
import LineNumberTextarea from '@/components/ui/LineNumberTextarea.vue';
import { Switch } from '@/components/ui/switch/index.js';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import { useI18n } from '@/i18n/index.js';
import { useToastStore } from '@/stores/useToastStore.js';
import type {
  BatchRenameMode,
  BatchRenamePlanBase,
  BatchRenamePreviewBase,
  BatchRenameRulesConfig,
  ResourceScope,
} from '@/composables/common/batch-rename-core.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';

export interface BatchRenamePresetOption {
  key: string;
  template: string;
}

export interface BatchRenameTestIds {
  modeTabs: string;
  scopes: string;
  findInput: string;
  replaceInput: string;
  prefixInput: string;
  suffixInput: string;
  templateInput: string;
  linesTextarea: string;
  linesTextareaAttr?: string;
  error?: string;
  previewList: string;
  applyBtn: string;
}

export interface BatchRenameBuildContext {
  scope: ResourceScope;
  mode: BatchRenameMode;
  rules: BatchRenameRulesConfig;
  template: {
    template: string;
    indexStart: number;
  };
  linesText: string;
}

export interface BatchRenameCopyConfig {
  title: string;
  subtitle: string;
  closeLabel: string;
  presetI18nPrefix: string;
  linesHint: string;
  lineCountMismatchText: (mismatch: { expected: number; actual: number }) => string;
  previewTitle: (counts: { changed: number; total: number }) => string;
  noChangesPreviewText: string;
  moreItemsText?: (count: number) => string;
  unnamedLabel?: string;
}

export interface BatchRenameTemplateConfig {
  defaultTemplate: string;
  placeholder?: string;
  vars: readonly string[];
  presets: readonly BatchRenamePresetOption[];
  inlineIndexStart?: boolean;
}

export interface BatchRenameModalOptions {
  dialogSize?: '2xl' | '4xl';
  preferFilteredWhenIdle?: boolean;
  syncLinesMode?: 'always-on-scope' | 'when-in-lines';
  showIndexColumn?: boolean;
  showCountBadge?: boolean;
  previewLimit?: number;
  trimLinesForNames?: boolean;
  skipEmptyLinesCopy?: boolean;
  showCopyFailedToast?: boolean;
  triggerClass?: string;
}

const props = withDefaults(
  defineProps<{
    show?: boolean;
    totalCount: number;
    filteredCount: number;
    selectedCount: number;
    hasActiveFilters?: boolean;
    initialScope?: ResourceScope;
    copy: BatchRenameCopyConfig;
    templateConfig: BatchRenameTemplateConfig;
    options?: BatchRenameModalOptions;
    testIds: BatchRenameTestIds;
    getLineNames: (scope: ResourceScope) => string[];
    buildPlan: (ctx: BatchRenameBuildContext) => BatchRenamePlanBase<BatchRenamePreviewBase>;
  }>(),
  {
    show: false,
    hasActiveFilters: false,
    initialScope: 'selected',
    options: () => ({}),
  },
);

const emit = defineEmits<{
  'update:show': [value: boolean];
  confirm: [plan: BatchRenamePlanBase<BatchRenamePreviewBase>];
}>();

const { t } = useI18n();
const { showToast } = useToastStore();

const scope = ref<ResourceScope>(props.initialScope);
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
const templateStr = ref(props.templateConfig.defaultTemplate);
const indexStart = ref(1);

// Lines mode state
const linesText = ref('');
const copiedLines = ref(false);

// Preview toggle
const onlyChanged = ref(false);

const scopeOptions = computed(() => {
  const items: Array<{ key: ResourceScope; label: string }> = [];
  if (props.selectedCount > 0) {
    items.push({
      key: 'selected',
      label: t('nodeExport.scopeSelected', { count: props.selectedCount }),
    });
  }
  if (props.hasActiveFilters) {
    items.push({
      key: 'filtered',
      label: t('nodeExport.scopeFiltered', { count: props.filteredCount }),
    });
  }
  items.push({
    key: 'all',
    label: t('nodeExport.scopeAll', { count: props.totalCount }),
  });
  return items;
});

const modeTabs = computed<Array<{ key: BatchRenameMode; label: string }>>(() => [
  { key: 'rules', label: t('batchRename.modeRules') },
  { key: 'template', label: t('batchRename.modeTemplate') },
  { key: 'lines', label: t('batchRename.modeLines') },
]);

function getLinesContent(): string {
  const names = props.getLineNames(scope.value);
  return (props.options?.trimLinesForNames ? names.map((name) => String(name || '').trim()) : names).join('\n');
}

function resetLinesFromScope(): void {
  linesText.value = getLinesContent();
}

function resolveInitialScope(): ResourceScope {
  if (props.initialScope === 'selected' && props.selectedCount > 0) {
    return 'selected';
  }
  if (props.initialScope === 'filtered' && props.hasActiveFilters) {
    return 'filtered';
  }
  if (props.options?.preferFilteredWhenIdle) {
    if (props.hasActiveFilters && props.initialScope !== 'all') {
      return 'filtered';
    }
    return 'all';
  }
  if (props.selectedCount > 0) {
    return 'selected';
  }
  return 'all';
}

watch(
  () => props.show,
  (visible) => {
    if (!visible) return;
    scope.value = resolveInitialScope();
    resetLinesFromScope();
  },
  { immediate: true },
);

watch(
  () => [scope.value, mode.value] as const,
  ([currentScope, currentMode], [prevScope, prevMode]) => {
    if ((props.options?.syncLinesMode ?? 'when-in-lines') === 'always-on-scope') {
      if (props.show && currentScope !== prevScope) {
        resetLinesFromScope();
      }
      return;
    }
    if (currentMode === 'lines' && (prevMode !== 'lines' || prevScope !== currentScope)) {
      resetLinesFromScope();
    }
  },
);

const plan = computed(() =>
  props.buildPlan({
    scope: scope.value,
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
      indexStart: Number(indexStart.value) || (props.templateConfig.inlineIndexStart ? Number(indexStart.value) : 1),
    },
    linesText: linesText.value,
  }),
);

const previewItems = computed(() => {
  const limit = props.options?.previewLimit ?? 0;
  const base = onlyChanged.value ? plan.value.items.filter((item) => item.changed) : plan.value.items;
  return limit > 0 ? base.slice(0, limit) : base;
});

const overflowPreviewCount = computed(() => {
  const limit = props.options?.previewLimit ?? 0;
  if (limit <= 0) return 0;
  const total = onlyChanged.value ? plan.value.changedCount : plan.value.totalCount;
  return Math.max(0, total - previewItems.value.length);
});

const errorMessage = computed(() => {
  if (plan.value.error === 'UNSAFE_REGEX') return t('batchRename.unsafeRegexError');
  if (plan.value.error === 'INVALID_REGEX') return t('batchRename.invalidRegexError');
  return '';
});

const canApply = computed(() => !plan.value.error && plan.value.changedCount > 0);

const linesTextareaAttrs = computed(() => {
  const attr = props.testIds.linesTextareaAttr || 'data-testid';
  return { [attr]: props.testIds.linesTextarea };
});

async function handleCopyLines(): Promise<void> {
  const content = getLinesContent();
  if (props.options?.skipEmptyLinesCopy && !content) return;
  const ok = await copyTextToClipboard(content);
  if (ok) {
    copiedLines.value = true;
    showToast(t('notices.copied'), 'success');
    setTimeout(
      () => {
        copiedLines.value = false;
      },
      props.options?.showCopyFailedToast ? 1500 : 1800,
    );
  } else if (props.options?.showCopyFailedToast) {
    showToast(t('notices.copyFailed'), 'error');
  }
}

function handleApply(): void {
  if (!canApply.value) return;
  emit('confirm', plan.value);
}

function updateIndexStart(val: number): void {
  indexStart.value = val;
}
</script>

<template>
  <Dialog :open="show" @update:open="emit('update:show', $event)">
    <DialogContent :aria-describedby="undefined" :size="options?.dialogSize ?? '2xl'">
      <DialogHeader>
        <div class="flex items-start justify-between gap-3">
          <div class="min-w-0 flex-1">
            <DialogTitle class="tracking-tight">
              {{ copy.title }}
            </DialogTitle>
            <p class="mt-0.5 text-xs text-fg-muted">
              {{ copy.subtitle }}
            </p>
          </div>
          <button
            :aria-label="copy.closeLabel"
            class="flex h-8 w-8 shrink-0 items-center justify-center rounded-md border border-transparent text-fg-muted transition-colors hover:border-line hover:bg-hover hover:text-fg"
            type="button"
            @click="emit('update:show', false)"
          >
            <X class="h-4 w-4" />
          </button>
        </div>
      </DialogHeader>

      <DialogBody>
        <div class="space-y-4">
          <!-- 顶部统一工具栏：左侧重命名模式 Tabs，右侧目标范围胶囊 -->
          <div class="flex flex-wrap items-center justify-between gap-2.5">
            <Tabs
              :model-value="mode"
              @update:model-value="
                (val) => {
                  mode = val as BatchRenameMode;
                }
              "
            >
              <TabsList :data-testid="testIds.modeTabs" variant="modal">
                <TabsTrigger
                  v-for="tab in modeTabs"
                  :key="tab.key"
                  :class="options?.triggerClass ?? ''"
                  :value="tab.key"
                  variant="modal"
                >
                  {{ tab.label }}
                </TabsTrigger>
              </TabsList>
            </Tabs>

            <div :data-testid="testIds.scopes" class="flex flex-wrap items-center gap-1.5">
              <button
                v-for="item in scopeOptions"
                :key="item.key"
                :class="
                  scope === item.key
                    ? 'border-line-strong bg-active text-fg font-semibold'
                    : 'border-line bg-transparent text-fg-muted hover:bg-hover hover:text-fg'
                "
                class="h-8 inline-flex items-center justify-center rounded-md border px-2.5 text-xs transition-colors whitespace-nowrap cursor-pointer"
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
                  :data-testid="testIds.findInput"
                  :placeholder="t('batchRename.findPlaceholder')"
                  class="h-9 w-full rounded-md border border-line bg-inset px-3 font-mono text-xs text-fg outline-none transition-colors focus:border-line-strong placeholder:text-fg-subtle"
                  type="text"
                />
              </div>
              <div>
                <label class="mb-1.5 block text-xs font-medium text-fg-muted">{{
                  t('batchRename.replaceLabel')
                }}</label>
                <input
                  v-model="replaceText"
                  :data-testid="testIds.replaceInput"
                  :placeholder="t('batchRename.replacePlaceholder')"
                  class="h-9 w-full rounded-md border border-line bg-inset px-3 font-mono text-xs text-fg outline-none transition-colors focus:border-line-strong placeholder:text-fg-subtle"
                  type="text"
                />
              </div>
              <div>
                <label class="mb-1.5 block text-xs font-medium text-fg-muted">{{ t('batchRename.prefixLabel') }}</label>
                <input
                  v-model="prefixText"
                  :data-testid="testIds.prefixInput"
                  :placeholder="t('batchRename.prefixPlaceholder')"
                  class="h-9 w-full rounded-md border border-line bg-inset px-3 font-mono text-xs text-fg outline-none transition-colors focus:border-line-strong placeholder:text-fg-subtle"
                  type="text"
                />
              </div>
              <div>
                <label class="mb-1.5 block text-xs font-medium text-fg-muted">{{ t('batchRename.suffixLabel') }}</label>
                <input
                  v-model="suffixText"
                  :data-testid="testIds.suffixInput"
                  :placeholder="t('batchRename.suffixPlaceholder')"
                  class="h-9 w-full rounded-md border border-line bg-inset px-3 font-mono text-xs text-fg outline-none transition-colors focus:border-line-strong placeholder:text-fg-subtle"
                  type="text"
                />
              </div>
            </div>

            <div class="grid grid-cols-1 gap-2 border-t border-line pt-3 sm:grid-cols-3">
              <div
                class="flex h-10 items-center justify-between gap-3 rounded-md border border-line bg-surface/80 px-3"
              >
                <span class="truncate text-xs font-medium text-fg">{{ t('batchRename.useRegex') }}</span>
                <Switch v-model="useRegex" />
              </div>
              <div
                class="flex h-10 items-center justify-between gap-3 rounded-md border border-line bg-surface/80 px-3"
              >
                <span class="truncate text-xs font-medium text-fg">{{ t('batchRename.caseSensitive') }}</span>
                <Switch v-model="caseSensitive" />
              </div>
              <div
                class="flex h-10 items-center justify-between gap-3 rounded-md border border-line bg-surface/80 px-3"
              >
                <span class="truncate text-xs font-medium text-fg">{{ t('batchRename.stripEmoji') }}</span>
                <Switch v-model="stripEmoji" />
              </div>
            </div>
          </div>

          <!-- 模式 2: 模板重命名 -->
          <div
            v-else-if="mode === 'template'"
            class="space-y-3.5 rounded-md border border-line bg-inset/30 p-3.5 sm:p-4"
          >
            <div v-if="templateConfig.inlineIndexStart" class="grid grid-cols-1 gap-3 sm:grid-cols-4">
              <div class="sm:col-span-3">
                <label class="mb-1.5 block text-xs font-medium text-fg-muted">{{
                  t('batchRename.templateLabel')
                }}</label>
                <input
                  v-model="templateStr"
                  :data-testid="testIds.templateInput"
                  :placeholder="templateConfig.placeholder ?? ''"
                  class="h-9 w-full rounded-md border border-line bg-surface px-3 font-mono text-xs text-fg outline-none transition-colors focus:border-line-strong"
                  type="text"
                />
              </div>
              <div>
                <label class="mb-1.5 block text-xs font-medium text-fg-muted">{{
                  t('batchRename.indexStartLabel')
                }}</label>
                <input
                  v-model.number="indexStart"
                  class="h-9 w-full rounded-md border border-line bg-surface px-3 font-mono text-xs text-fg outline-none transition-colors focus:border-line-strong"
                  min="0"
                  type="number"
                />
              </div>
            </div>
            <div v-else>
              <label class="mb-1.5 block text-xs font-medium text-fg-muted">{{ t('batchRename.templateLabel') }}</label>
              <input
                v-model="templateStr"
                :data-testid="testIds.templateInput"
                :placeholder="templateConfig.placeholder ?? ''"
                class="h-9 w-full rounded-md border border-line bg-inset px-3 font-mono text-xs text-fg outline-none transition-colors focus:border-line-strong placeholder:text-fg-subtle"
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
                    v-for="tag in templateConfig.vars"
                    :key="tag"
                    class="h-6 inline-flex items-center justify-center rounded-sm border border-line bg-inset/80 px-2 font-mono text-xs text-fg-muted transition-colors hover:border-line-strong hover:bg-hover hover:text-fg cursor-pointer"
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
                    v-for="preset in templateConfig.presets"
                    :key="preset.key"
                    :class="
                      templateStr === preset.template
                        ? 'border-line-strong bg-active font-medium text-fg'
                        : 'border-line bg-surface/70 text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg'
                    "
                    :title="preset.template"
                    class="h-7 inline-flex items-center justify-center rounded-md border px-2.5 text-xs transition-colors cursor-pointer"
                    type="button"
                    @click="templateStr = preset.template"
                  >
                    {{ t(`${copy.presetI18nPrefix}.${preset.key}`) }}
                  </button>
                </div>
              </div>
            </div>

            <slot :index-start="indexStart" :update-index-start="updateIndexStart" name="template-extra" />
          </div>

          <!-- 模式 3: 逐行编辑 -->
          <div v-else class="space-y-3 rounded-md border border-line bg-inset/30 p-3.5 sm:p-4">
            <div class="flex flex-wrap items-center justify-between gap-2">
              <div class="flex items-center gap-1.5">
                <span class="text-xs font-medium text-fg-muted">{{ t('batchRename.modeLines') }}</span>
                <SettingHelpTip v-if="copy.linesHint" :content="copy.linesHint" />
              </div>
              <div class="flex items-center gap-2">
                <button
                  class="h-7 inline-flex items-center gap-1.5 rounded-md border border-line px-2.5 text-xs text-fg-muted transition-colors hover:border-line-strong hover:bg-hover hover:text-fg cursor-pointer"
                  type="button"
                  @click="handleCopyLines"
                >
                  <Check v-if="copiedLines" class="h-3.5 w-3.5 text-status-success" />
                  <Copy v-else class="h-3.5 w-3.5" />
                  {{ t('batchRename.copyNames') }}
                </button>
                <button
                  class="h-7 inline-flex items-center gap-1.5 rounded-md border border-line px-2.5 text-xs text-fg-muted transition-colors hover:border-line-strong hover:bg-hover hover:text-fg cursor-pointer"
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
              v-bind="linesTextareaAttrs"
            />

            <div
              v-if="plan.lineCountMismatch"
              class="rounded-md border border-amber-500/30 bg-amber-500/10 px-3.5 py-2 text-xs text-status-warning"
            >
              {{ copy.lineCountMismatchText(plan.lineCountMismatch) }}
            </div>
          </div>

          <!-- 正则错误提示 -->
          <div
            v-if="errorMessage"
            :data-testid="testIds.error"
            class="rounded-md border border-red-500/30 bg-red-500/10 px-3.5 py-2 text-xs text-status-danger"
          >
            {{ errorMessage }}
          </div>

          <!-- 实时变更对比卡片 -->
          <div class="overflow-hidden rounded-md border border-line bg-inset/50">
            <div
              class="flex min-h-10 flex-wrap items-center justify-between gap-2 border-b border-line bg-surface/40 px-3.5 py-2"
            >
              <div class="flex items-center gap-2 text-xs">
                <span class="font-semibold text-fg-muted">
                  {{ copy.previewTitle({ changed: plan.changedCount, total: plan.totalCount }) }}
                </span>
                <span
                  v-if="options?.showCountBadge"
                  :class="
                    plan.changedCount > 0
                      ? 'border-emerald-500/30 bg-emerald-500/10 text-status-success'
                      : 'border-line bg-inset text-fg-subtle'
                  "
                  class="rounded-sm border px-1.5 py-0.5 font-mono text-[11px]"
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
              {{ copy.noChangesPreviewText }}
            </div>

            <template v-else>
              <div
                :class="
                  options?.showIndexColumn
                    ? 'grid-cols-[2.25rem_minmax(0,1fr)_1.25rem_minmax(0,1fr)] px-3'
                    : 'grid-cols-[minmax(0,1fr)_20px_minmax(0,1fr)] px-3.5'
                "
                class="grid items-center gap-2 border-b border-line bg-surface/20 py-1.5 text-[11px] font-medium text-fg-subtle"
              >
                <span v-if="options?.showIndexColumn" class="text-center font-mono">#</span>
                <span>{{ t('batchRename.colOldName') }}</span>
                <span></span>
                <span>{{ t('batchRename.colNewName') }}</span>
              </div>
              <ScrollArea
                :viewport-test-id="testIds.previewList"
                class="max-h-60"
                content-class="divide-y divide-line-subtle"
              >
                <div
                  v-for="(item, idx) in previewItems"
                  :key="item.id"
                  :class="[
                    item.changed ? 'bg-emerald-500/4' : '',
                    options?.showIndexColumn
                      ? 'grid-cols-[2.25rem_minmax(0,1fr)_1.25rem_minmax(0,1fr)] px-3'
                      : 'grid-cols-[minmax(0,1fr)_20px_minmax(0,1fr)] px-3.5',
                  ]"
                  class="grid items-center gap-2 py-2 text-xs transition-colors"
                >
                  <span v-if="options?.showIndexColumn" class="text-center font-mono text-[11px] text-fg-subtle">
                    {{ String(idx + 1).padStart(2, '0') }}
                  </span>
                  <span :title="item.oldName || copy.unnamedLabel || ''" class="truncate text-fg-muted">
                    {{ item.oldName || copy.unnamedLabel || '' }}
                  </span>
                  <ArrowRight
                    :class="item.changed ? 'text-status-success' : 'text-fg-subtle/60'"
                    class="h-3.5 w-3.5 justify-self-center shrink-0"
                  />
                  <span
                    :class="item.changed ? 'font-medium text-status-success' : 'text-fg-subtle'"
                    :title="item.newName || copy.unnamedLabel || ''"
                    class="truncate"
                  >
                    {{ item.newName || copy.unnamedLabel || '' }}
                  </span>
                </div>
                <div
                  v-if="overflowPreviewCount > 0 && copy.moreItemsText"
                  class="px-3 py-2 text-center font-mono text-xs text-fg-subtle"
                >
                  {{ copy.moreItemsText(overflowPreviewCount) }}
                </div>
              </ScrollArea>
            </template>
          </div>
        </div>
      </DialogBody>

      <DialogFooter>
        <Button size="sm" type="button" variant="secondary" @click="emit('update:show', false)">
          {{ t('actions.cancel') }}
        </Button>
        <Button
          :data-testid="testIds.applyBtn"
          :disabled="!canApply"
          size="sm"
          type="button"
          variant="default"
          @click="handleApply"
        >
          {{ t('batchRename.applyButton', { count: plan.changedCount }) }}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>

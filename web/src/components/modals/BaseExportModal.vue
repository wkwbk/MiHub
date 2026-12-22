<script lang="ts" setup>
import { computed, ref, watch } from 'vue';
import { formatBytes } from '@/core/utils/format-utils.js';
import { Check, Copy, Download, Loader2, X } from '@lucide/vue';
import { Dialog, DialogBody, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog/index.js';
import { ScrollArea } from '@/components/ui/scroll-area/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import { useI18n } from '@/i18n/index.js';
import { useToastStore } from '@/stores/useToastStore.js';
import type { ResourceScope } from '@/composables/common/batch-rename-core.js';
import { resolveInitialResourceScope } from '@/composables/common/export-utils.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import { downloadTextFile } from '@/utils/import-file.js';

export interface BaseExportPreviewResult {
  content: string;
  previewContent: string;
  isTruncated: boolean;
  exportedCount: number;
  byteSize: number;
  mimeType: string;
  extension: string;
}

export interface BaseExportTestIds {
  formatTabs: string;
  scopes: string;
  preview: string;
  downloadBtn: string;
  copyBtn: string;
}

const props = withDefaults(
  defineProps<{
    show?: boolean;
    title: string;
    subtitle: string;
    closeLabel: string;
    dialogSize?: '2xl' | '4xl';
    format: string;
    formatTabs: Array<{ key: string; label: string }>;
    triggerClass?: string;
    scope: ResourceScope;
    totalCount: number;
    filteredCount: number;
    selectedCount: number;
    hasActiveFilters?: boolean;
    initialScope?: ResourceScope;
    preferFilteredWhenIdle?: boolean;
    result: BaseExportPreviewResult;
    isBuilding?: boolean;
    wrapPreview?: boolean;
    truncatedBadgeText: string;
    countBadgeText: string;
    emptyNoticeText: string;
    previewTruncatedText: string;
    copiedSuccessText: string;
    downloadedSuccessText: string;
    buildFilename: () => string;
    copiedResetMs?: number;
    testIds: BaseExportTestIds;
  }>(),
  {
    show: false,
    dialogSize: '2xl',
    triggerClass: '',
    hasActiveFilters: false,
    initialScope: 'selected',
    preferFilteredWhenIdle: false,
    isBuilding: false,
    wrapPreview: false,
    copiedResetMs: 1800,
  },
);

const emit = defineEmits<{
  'update:show': [value: boolean];
  'update:format': [value: string];
  'update:scope': [value: ResourceScope];
}>();

const { t } = useI18n();
const { showToast } = useToastStore();

const copied = ref(false);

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

const formattedSize = computed(() => formatBytes(props.result.byteSize));
const canExport = computed(() => !props.isBuilding && props.result.exportedCount > 0 && Boolean(props.result.content));

watch(
  () => props.show,
  (visible) => {
    if (!visible) return;
    copied.value = false;
    emit(
      'update:scope',
      resolveInitialResourceScope({
        initialScope: props.initialScope,
        selectedCount: props.selectedCount,
        hasActiveFilters: props.hasActiveFilters,
        preferFilteredWhenIdle: props.preferFilteredWhenIdle,
      }),
    );
  },
  { immediate: true },
);

watch([() => props.format, () => props.scope], () => {
  if (props.show) {
    copied.value = false;
  }
});

async function handleCopy(): Promise<void> {
  if (!canExport.value) return;
  const ok = await copyTextToClipboard(props.result.content);
  if (ok) {
    copied.value = true;
    showToast(props.copiedSuccessText, 'success');
    setTimeout(() => {
      copied.value = false;
    }, props.copiedResetMs);
  } else {
    showToast(t('notices.copyFailed'), 'error');
  }
}

function handleDownload(): void {
  if (!canExport.value) return;
  const filename = props.buildFilename();
  downloadTextFile(props.result.content, filename, props.result.mimeType);
  showToast(props.downloadedSuccessText, 'success');
}
</script>

<template>
  <Dialog :open="show" @update:open="emit('update:show', $event)">
    <DialogContent :aria-describedby="undefined" :size="dialogSize">
      <DialogHeader>
        <div class="flex items-start justify-between gap-3">
          <div class="min-w-0 flex-1">
            <DialogTitle class="tracking-tight">
              {{ title }}
            </DialogTitle>
            <p class="mt-0.5 text-xs text-fg-muted">
              {{ subtitle }}
            </p>
          </div>
          <button
            :aria-label="closeLabel"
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
          <!-- 顶部统一工具栏：左侧导出格式 Tabs，右侧导出范围胶囊 -->
          <div class="flex flex-wrap items-center justify-between gap-2.5">
            <Tabs :model-value="format" @update:model-value="(val) => emit('update:format', String(val))">
              <TabsList :data-testid="testIds.formatTabs" variant="modal">
                <TabsTrigger
                  v-for="tab in formatTabs"
                  :key="tab.key"
                  :class="triggerClass"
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
                @click="emit('update:scope', item.key)"
              >
                {{ item.label }}
              </button>
            </div>
          </div>

          <slot name="options" />
          <slot name="warning" />

          <!-- 统一预览卡片 -->
          <div class="overflow-hidden rounded-md border border-line bg-inset/50">
            <div
              class="flex min-h-10 flex-wrap items-center justify-between gap-2 border-b border-line bg-surface/40 px-3.5 py-2 text-xs"
            >
              <div class="flex items-center gap-2">
                <span class="font-semibold text-fg-muted">{{ t('nodeExport.previewLabel') }}</span>
                <span
                  class="rounded-sm border border-line bg-inset px-1.5 py-0.5 font-mono text-[11px] uppercase text-fg-subtle"
                >
                  .{{ result.extension }}
                </span>
                <span
                  v-if="result.isTruncated"
                  class="rounded-sm border border-amber-500/30 bg-amber-500/10 px-1.5 py-0.5 text-[11px] text-status-warning"
                >
                  {{ truncatedBadgeText }}
                </span>
              </div>
              <div class="flex items-center gap-2 font-mono text-fg-subtle">
                <Loader2 v-if="isBuilding" class="h-3 w-3 animate-spin" />
                <span>{{ countBadgeText }}</span>
                <span aria-hidden="true">·</span>
                <span>{{ formattedSize }}</span>
              </div>
            </div>

            <div v-if="result.exportedCount === 0 && !isBuilding" class="px-4 py-10 text-center text-xs text-fg-subtle">
              {{ emptyNoticeText }}
            </div>

            <template v-else>
              <ScrollArea :horizontal="!wrapPreview" class="max-h-72">
                <pre
                  :class="wrapPreview ? 'whitespace-pre-wrap break-all' : 'whitespace-pre'"
                  :data-testid="testIds.preview"
                  class="px-4 py-3 font-mono text-xs leading-6 text-fg"
                  >{{ result.previewContent }}</pre
                >
              </ScrollArea>
              <div
                v-if="result.isTruncated"
                class="border-t border-line bg-surface/30 px-3.5 py-2 text-xs text-fg-subtle"
              >
                {{ previewTruncatedText }}
              </div>
            </template>
          </div>

          <slot name="footer-notice" />
        </div>
      </DialogBody>

      <DialogFooter>
        <Button
          :data-testid="testIds.downloadBtn"
          :disabled="!canExport"
          size="sm"
          type="button"
          variant="secondary"
          @click="handleDownload"
        >
          <Download class="h-3.5 w-3.5 shrink-0" />
          <span>{{ t('actions.downloadFile') }}</span>
        </Button>
        <Button
          :data-testid="testIds.copyBtn"
          :disabled="!canExport"
          size="sm"
          type="button"
          variant="default"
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

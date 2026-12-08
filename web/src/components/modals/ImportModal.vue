<script lang="ts" setup>
import { computed, ref, watch } from 'vue';
import type { ManualNodeItem } from '@/core/types.js';
import { getActivePinia } from 'pinia';
import { Layers } from '@lucide/vue';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import TagInput from '@/components/ui/TagInput.vue';
import LineNumberTextarea from '@/components/ui/LineNumberTextarea.vue';
import FormatDetector from '@/components/modals/ImportModal/FormatDetector.vue';
import ImportForm from '@/components/modals/ImportModal/ImportForm.vue';
import FileImport from '@/components/modals/ImportModal/FileImport.vue';
import ParseResult from '@/components/modals/ImportModal/ParseResult.vue';
import { useManualNodes } from '@/composables/useManualNodes.js';
import { extractSubscriptionTagNames } from '@/composables/useSubscriptionBulkImport.js';
import { isManualNodeEntry } from '@/composables/manual-nodes/filters.js';
import { hasExplicitNodeName, reconcileImportedManualNodes } from '@/composables/manual-nodes/node-identity.js';
import { type NodeRenameUpdate, useDataStore } from '@/stores/useDataStore.js';
import { type ToastType, useToastStore } from '@/stores/useToastStore.js';
import { useI18n } from '@/i18n/index.js';
import { fetchExternalSubscriptionUrl, isApiError, parseSubscriptionContent } from '@/lib/api.js';
import { extractErrorMessage, handleError } from '@/utils/error-handler.js';
import { isValidHttpUrlString as isValidHttpUrl } from '@/core/utils/url-validators.js';
import { generateNodeId } from '@/core/utils/id.js';
import { readFilesAsText } from '@/utils/import-file.js';
import { buildAutoTagName } from '@/utils/auto-tag-name.js';
import { applyItemTags, normalizeTagList } from '@/utils/tags.js';
import { cleanNodeUrl } from '@/lib/utils.js';

const { t } = useI18n();
const isDev = import.meta.env.DEV;

const activePinia = getActivePinia();
const dataStore = activePinia ? useDataStore() : null;
const toastStore = activePinia ? useToastStore() : null;
const { manualNodeTags } = dataStore ? useManualNodes() : { manualNodeTags: computed<string[]>(() => []) };

const props = withDefaults(
  defineProps<{
    show?: boolean;
    mode?: 'bulk' | 'nodes' | 'subscriptions';
    addNodesFromBulk?: ((nodes: ManualNodeItem[], tags?: string[]) => unknown | Promise<unknown>) | null;
    batchRenameNodes?:
      ((updates: NodeRenameUpdate[], options?: { silent?: boolean }) => unknown | Promise<unknown>) | null;
    tags?: string[] | null;
    initialTab?: string;
  }>(),
  {
    show: false,
    mode: 'bulk',
    addNodesFromBulk: null,
    batchRenameNodes: null,
    tags: null,
    initialTab: '',
  },
);

const emit = defineEmits<{
  'update:show': [value: boolean];
  import: [text: string, tags: string[]];
  'files-imported': [nodes: ManualNodeItem[], tags: string[]];
}>();

const resolveDefaultTab = () => {
  if (props.initialTab) return props.initialTab;
  if (props.mode === 'nodes') return 'url';
  return 'text';
};

const activeTab = ref(resolveDefaultTab());
const importText = ref('');
const subscriptionUrl = ref('');
const selectedTags = ref<string[]>([]);

const isProcessing = ref(false);
const parseStatus = ref('');
const errorMessage = ref('');
const successMessage = ref('');

const isNodesMode = computed(() => props.mode === 'nodes');
const isSubscriptionsMode = computed(() => props.mode === 'subscriptions');

const subscriptionTagNames = computed<string[]>(() => extractSubscriptionTagNames(dataStore?.subscriptions || []));

const tagSuggestions = computed<string[]>(() => {
  if (Array.isArray(props.tags)) return props.tags;
  if (isSubscriptionsMode.value) return subscriptionTagNames.value;
  return manualNodeTags.value || [];
});

const modalTitle = computed(() => {
  if (isNodesMode.value) return t('importNodes.title');
  if (isSubscriptionsMode.value) return t('subscriptionBulkImport.title');
  return t('bulkImport.title');
});

const modalDescription = computed(() => {
  if (isSubscriptionsMode.value) return t('subscriptionBulkImport.description');
  if (props.mode === 'bulk') return t('bulkImport.description');
  return '';
});

const tagsLabel = computed(() => {
  if (isNodesMode.value) return t('importNodes.targetTags');
  if (isSubscriptionsMode.value) return t('subscriptionBulkImport.tagsLabel');
  return t('bulkImport.tagsLabel');
});

const tagsPlaceholder = computed(() => {
  if (isNodesMode.value) return t('importNodes.targetTagsPlaceholder');
  if (isSubscriptionsMode.value) return t('subscriptionBulkImport.tagsPlaceholder');
  return t('manualNodes.tagsPlaceholder');
});

const textPlaceholder = computed(() =>
  isSubscriptionsMode.value
    ? 'https://example.com/api/v1/client/subscribe?token=...\nhttp://sub.example.com/link/...'
    : 'http://...\nhttps://...\nvmess://...\nvless://...\ntrojan://...',
);

const resetState = () => {
  importText.value = '';
  subscriptionUrl.value = '';
  selectedTags.value = [];
  activeTab.value = resolveDefaultTab();
  isProcessing.value = false;
  parseStatus.value = '';
  errorMessage.value = '';
  successMessage.value = '';
};

watch(
  () => props.show,
  (visible) => {
    if (!visible) {
      resetState();
    } else {
      activeTab.value = resolveDefaultTab();
    }
  },
);

watch(
  () => props.mode,
  () => {
    activeTab.value = resolveDefaultTab();
  },
);

const showToast = (msg: string, type: ToastType = 'info') => {
  toastStore?.showToast?.(msg, type);
};

interface ParsedNodePayload {
  name?: string;
  url: string;
  protocol?: string;
}

interface ParseSubscriptionApiResponse {
  success?: boolean;
  error?: string;
  data?: {
    nodes?: ParsedNodePayload[];
  };
}

interface FetchExternalApiResponse {
  success?: boolean;
  error?: string;
  content?: string;
}

const normalizeAndDedupeParsedNodes = (
  backendNodes: Array<{ name?: string; url: string; protocol?: string }>,
  targetTags: string[],
  applyTagsDirectly = false,
): { uniqueNodes: ManualNodeItem[]; duplicateCount: number } => {
  const mapped: ManualNodeItem[] = (backendNodes || []).map((node) => {
    const base: ManualNodeItem = {
      id: generateNodeId(),
      name: node.name || t('common.unknown'),
      url: cleanNodeUrl(node.url),
      enabled: true,
      tags: [],
      protocol: node.protocol || 'unknown',
      source: 'import',
    };
    return applyTagsDirectly ? applyItemTags(base, targetTags) : base;
  });

  const uniqueNodes = mapped.filter((node, index, self) => index === self.findIndex((n) => n.url === node.url));
  return {
    uniqueNodes,
    duplicateCount: mapped.length - uniqueNodes.length,
  };
};

const commitParsedNodes = async (
  backendNodes: Array<{ name?: string; url: string; protocol?: string }>,
  targetTags: unknown,
  sourceLabel: string,
  { applyTagsDirectly = false } = {},
): Promise<boolean> => {
  const normalizedTags = normalizeTagList(targetTags);
  const { uniqueNodes, duplicateCount: intraBatchDuplicates } = normalizeAndDedupeParsedNodes(
    backendNodes,
    normalizedTags,
    applyTagsDirectly,
  );
  if (uniqueNodes.length === 0) return false;

  const existingManualNodes = (dataStore?.subscriptions || []).filter(isManualNodeEntry);
  const unknownLabel = t('common.unknown');
  const {
    newItems,
    renameUpdates,
    duplicateCount: existingDuplicates,
  } = reconcileImportedManualNodes(
    existingManualNodes,
    uniqueNodes.map((node) => ({
      url: node.url,
      name: node.name && node.name !== unknownLabel ? node.name : undefined,
      hasExplicitName: Boolean(node.name && node.name !== unknownLabel) || hasExplicitNodeName(node.url),
      item: node,
    })),
  );
  const duplicateCount = intraBatchDuplicates + existingDuplicates;

  if (newItems.length > 0) {
    if (typeof props.addNodesFromBulk === 'function') {
      const outcome = await props.addNodesFromBulk(newItems, normalizedTags);
      if (
        outcome === false ||
        (outcome && typeof outcome === 'object' && 'ok' in outcome && !(outcome as { ok?: boolean }).ok)
      ) {
        return false;
      }
    }
    emit('files-imported', newItems, normalizedTags);
  }

  if (renameUpdates.length > 0) {
    const renamePayload: NodeRenameUpdate[] = renameUpdates.map(({ id, name, url }) => ({ id, name, url }));
    const renameFn =
      typeof props.batchRenameNodes === 'function' ? props.batchRenameNodes : dataStore?.batchRenameNodesRecord;
    if (typeof renameFn === 'function') {
      const outcome = await renameFn(renamePayload, { silent: true });
      if (
        outcome === false ||
        (outcome && typeof outcome === 'object' && 'ok' in outcome && !(outcome as { ok?: boolean }).ok)
      ) {
        return false;
      }
    }
  }

  let successMsg = '';
  let toastType: ToastType = 'success';
  if (newItems.length > 0) {
    successMsg =
      t('importNodes.addedNodes', { count: newItems.length }) +
      (normalizedTags.length > 0 ? t('importNodes.addedWithTags', { tags: normalizedTags.join(', ') }) : '') +
      (renameUpdates.length > 0 ? `，${t('importNodes.renamedNodesSuffix', { count: renameUpdates.length })}` : '') +
      (duplicateCount > 0 ? t('importNodes.dedupedSuffix', { count: duplicateCount }) : '');
  } else if (renameUpdates.length > 0) {
    successMsg =
      t('importNodes.renamedOnly', { count: renameUpdates.length }) +
      (duplicateCount > 0 ? t('importNodes.dedupedSuffix', { count: duplicateCount }) : '');
  } else if (duplicateCount > 0) {
    successMsg = t('bulkImport.allDuplicates', { count: duplicateCount });
    toastType = 'info';
  }

  if (!successMsg) return false;

  successMessage.value = successMsg;
  showToast(successMsg, toastType);
  if (isDev) {
    console.debug(
      `[Import] ${sourceLabel}: ${newItems.length} new nodes, ${renameUpdates.length} renamed, ${duplicateCount} duplicates`,
    );
  }

  setTimeout(() => {
    emit('update:show', false);
  }, 2000);
  return true;
};

const handleTextConfirm = () => {
  if (isProcessing.value || activeTab.value !== 'text' || !importText.value.trim()) return;
  let tags = normalizeTagList(selectedTags.value);
  if (!isSubscriptionsMode.value && tags.length === 0) {
    const autoTag = buildAutoTagName();
    tags = autoTag ? [autoTag] : [];
  }
  selectedTags.value = tags;
  emit('import', importText.value, tags);
  if (isSubscriptionsMode.value) {
    importText.value = '';
    selectedTags.value = [];
    emit('update:show', false);
  }
};

const handleFiles = async (fileList: FileList | File[]) => {
  if (isProcessing.value) return;
  isProcessing.value = true;
  errorMessage.value = '';
  successMessage.value = '';
  parseStatus.value = t('importNodes.readingFile');

  try {
    let targetTags = normalizeTagList(selectedTags.value);
    if (targetTags.length === 0 && fileList?.length) {
      const autoTag = buildAutoTagName({ fileName: fileList[0].name });
      targetTags = autoTag ? [autoTag] : [];
      selectedTags.value = targetTags;
    }

    const { text, fileCount } = await readFilesAsText(Array.from(fileList));
    if (!text.trim()) {
      throw new Error(t('importNodes.emptyFile'));
    }

    parseStatus.value = t('importNodes.parsingFiles', { count: fileCount });
    const parseResult = await parseSubscriptionContent(text);

    if (!parseResult?.success) {
      throw new Error(String(parseResult?.error || t('importNodes.parseFileFailed')));
    }

    const backendNodes = parseResult.data?.nodes || [];
    if (backendNodes.length === 0) {
      parseStatus.value = '';
      throw new Error(t('importNodes.noValidNodesFromFile'));
    }

    parseStatus.value = '';
    await commitParsedNodes(backendNodes, targetTags, 'File upload', {
      applyTagsDirectly: !isNodesMode.value,
    });
  } catch (error: unknown) {
    console.error('批量文件导入失败:', error);
    if (isNodesMode.value) {
      handleError(error, 'File Import Error', { parseStatus: parseStatus.value });
    }
    parseStatus.value = '';
    const msg = extractErrorMessage(error, t('importNodes.failed'));
    errorMessage.value = msg;
    showToast(t('importNodes.failedWithMessage', { message: msg }), 'error');
  } finally {
    isProcessing.value = false;
  }
};

const importSubscriptionUrl = async () => {
  if (isProcessing.value) return;
  const targetTags = [...selectedTags.value];

  if (!isValidHttpUrl(subscriptionUrl.value)) {
    errorMessage.value = t('importNodes.invalidUrl');
    return;
  }

  isProcessing.value = true;
  errorMessage.value = '';
  successMessage.value = '';
  parseStatus.value = t('importNodes.fetchingSubscription');

  try {
    const controller = new AbortController();
    const timeoutId = setTimeout(() => controller.abort(), 20000);

    let responseData: FetchExternalApiResponse;
    try {
      responseData = await fetchExternalSubscriptionUrl(subscriptionUrl.value, 15000, {
        signal: controller.signal,
      });
    } catch (error: unknown) {
      if (isApiError(error)) {
        const errData = error.data;
        const errText =
          (typeof errData?.error === 'string' && errData.error) ||
          (typeof errData?.message === 'string' && errData.message) ||
          error.message ||
          `HTTP ${error.status}`;
        if (error.status === 408 || errText.includes('timeout')) {
          throw new Error(t('importNodes.requestTimeout'));
        } else if (error.status === 413 || errText.includes('too large')) {
          throw new Error(t('importNodes.contentTooLarge'));
        } else if (errText.includes('DNS')) {
          throw new Error(t('importNodes.dnsFailed'));
        } else if (error.status >= 500) {
          throw new Error(t('importNodes.serverError'));
        }
        throw new Error(errText);
      }
      throw error;
    } finally {
      clearTimeout(timeoutId);
    }

    if (!responseData.success) {
      throw new Error(String(responseData.error || t('importNodes.fetchFailed')));
    }

    parseStatus.value = t('importNodes.parsingSubscription');
    const parseResult = await parseSubscriptionContent(responseData.content || '');

    if (!parseResult?.success) {
      throw new Error(String(parseResult?.error || t('importNodes.parseSubscriptionFailed')));
    }

    const backendNodes = parseResult.data?.nodes || [];
    if (backendNodes.length > 0) {
      await commitParsedNodes(backendNodes, targetTags, 'URL import');
    } else {
      parseStatus.value = '';
      throw new Error(t('importNodes.noValidNodesFromSubscription'));
    }
  } catch (error: unknown) {
    console.error('导入订阅失败:', error);
    handleError(error, 'Subscription Import Error', {
      url: subscriptionUrl.value,
      parseStatus: parseStatus.value,
    });
    const msg = extractErrorMessage(error, t('importNodes.failed'));
    errorMessage.value = msg;
    showToast(t('importNodes.failedWithMessage', { message: msg }), 'error');
  } finally {
    isProcessing.value = false;
  }
};

const handleModalConfirm = () => {
  if (activeTab.value === 'url') {
    importSubscriptionUrl();
  } else if (activeTab.value === 'text') {
    handleTextConfirm();
  }
};
</script>

<template>
  <Dialog :open="show" @update:open="emit('update:show', $event)">
    <DialogContent :aria-describedby="undefined" :size="isNodesMode ? 'sm' : '2xl'">
      <DialogHeader>
        <DialogTitle v-if="isNodesMode">
          {{ modalTitle }}
        </DialogTitle>
        <div v-else class="flex items-center gap-3">
          <Layers class="h-5 w-5 text-fg-muted shrink-0" />
          <div>
            <DialogTitle>
              {{ modalTitle }}
            </DialogTitle>
            <p v-if="modalDescription" class="mt-0.5 text-xs text-fg-muted">
              {{ modalDescription }}
            </p>
          </div>
        </div>
      </DialogHeader>

      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
        <div :class="isNodesMode ? 'space-y-4' : 'space-y-5'">
          <!-- 来源 Tab 切换（subscriptions 仅文本批量模式无需切换） -->
          <div v-if="!isSubscriptionsMode" class="grid grid-cols-2 gap-1 border border-line rounded-md p-1 bg-inset">
            <button
              v-if="isNodesMode"
              :class="
                activeTab === 'url'
                  ? 'border-line-strong bg-active font-semibold text-fg'
                  : 'border-transparent text-fg-muted hover:bg-hover hover:text-fg'
              "
              class="px-2 py-1.5 rounded border text-xs font-medium whitespace-nowrap truncate transition-colors"
              type="button"
              @click="activeTab = 'url'"
            >
              {{ t('importNodes.subscriptionUrl') }}
            </button>
            <button
              v-else
              :class="
                activeTab === 'text'
                  ? 'border-line-strong bg-active font-semibold text-fg'
                  : 'border-transparent text-fg-muted hover:bg-hover hover:text-fg'
              "
              class="px-2 py-1.5 rounded border text-xs font-medium whitespace-nowrap truncate transition-colors"
              type="button"
              @click="activeTab = 'text'"
            >
              {{ t('importNodes.tabPaste') }}
            </button>
            <button
              :class="
                activeTab === 'file'
                  ? 'border-line-strong bg-active font-semibold text-fg'
                  : 'border-transparent text-fg-muted hover:bg-hover hover:text-fg'
              "
              class="px-2 py-1.5 rounded border text-xs font-medium whitespace-nowrap truncate transition-colors"
              type="button"
              @click="activeTab = 'file'"
            >
              {{ t('importNodes.tabFile') }}
            </button>
          </div>

          <div class="relative">
            <div class="flex flex-col gap-1.5">
              <label class="text-xs font-semibold text-fg-muted mb-1 block">
                {{ tagsLabel }}
              </label>
              <TagInput
                v-model="selectedTags"
                :placeholder="tagsPlaceholder"
                :suggestions="tagSuggestions"
                class="w-full"
              />
            </div>
          </div>

          <template v-if="activeTab === 'url'">
            <FormatDetector />
            <ImportForm
              :is-loading="isProcessing"
              :subscription-url="subscriptionUrl"
              @submit="importSubscriptionUrl"
              @update:subscription-url="subscriptionUrl = $event"
            />
            <ParseResult
              :error-message="errorMessage"
              :is-loading="isProcessing"
              :parse-status="parseStatus"
              :success-message="successMessage"
            />
          </template>

          <div v-else-if="activeTab === 'text'" class="relative group space-y-1.5">
            <LineNumberTextarea v-model="importText" :placeholder="textPlaceholder" :rows="8" />
            <p class="text-xs text-fg-subtle">
              {{ isSubscriptionsMode ? t('subscriptionBulkImport.helper') : t('bulkImport.helper') }}
            </p>
          </div>

          <FileImport
            v-else
            :error-message="errorMessage"
            :is-processing="isProcessing"
            :parse-status="parseStatus"
            :success-message="successMessage"
            @files="handleFiles"
          />
        </div>
      </div>

      <DialogFooter>
        <Button size="sm" type="button" variant="secondary" @click="emit('update:show', false)">
          {{ t('actions.cancel') }}
        </Button>
        <Button
          v-if="activeTab === 'url'"
          :disabled="isProcessing || !subscriptionUrl.trim()"
          size="sm"
          type="button"
          variant="primary"
          @click="importSubscriptionUrl"
        >
          {{ t('actions.import') }}
        </Button>
        <Button
          v-else-if="activeTab === 'text'"
          :disabled="isProcessing || (isSubscriptionsMode && !importText.trim())"
          size="sm"
          type="button"
          variant="primary"
          @click="handleTextConfirm"
        >
          {{ t('actions.confirm') }}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>

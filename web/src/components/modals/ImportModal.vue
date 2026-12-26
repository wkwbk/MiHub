<script lang="ts" setup>
import { computed, ref, watch } from 'vue';
import type { ManualNodeItem } from '@/core/types.js';
import { getActivePinia } from 'pinia';
import { Layers } from '@lucide/vue';
import {
  Dialog,
  DialogBody,
  DialogCloseButton,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogSubheader,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Label } from '@/components/ui/label/index.js';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import TagInput from '@/components/ui/TagInput.vue';
import LineNumberTextarea from '@/components/ui/LineNumberTextarea.vue';
import FileImport from '@/components/modals/ImportModal/FileImport.vue';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import { useManualNodes } from '@/composables/useManualNodes.js';
import { extractSubscriptionTagNames } from '@/composables/useSubscriptionBulkImport.js';
import { isManualNodeEntry } from '@/composables/manual-nodes/filters.js';
import {
  hasExplicitNodeName,
  normalizeManualNodeIdentity,
  reconcileImportedManualNodes,
} from '@/composables/manual-nodes/node-identity.js';
import type { NodeRenameUpdate } from '@/stores/data-store/types.js';
import { useDataStore } from '@/stores/useDataStore.js';
import { type ToastType, useToastStore } from '@/stores/useToastStore.js';
import { useI18n } from '@/i18n/index.js';
import { isApiError } from '@/lib/api/shared.js';
import { fetchExternalSubscriptionUrl, parseSubscriptionContent } from '@/lib/api/resources.js';
import { extractErrorMessage, handleError } from '@/utils/error-handler.js';
import { isValidHttpUrlString as isValidHttpUrl } from '@/core/utils/url-validators.js';
import { generateNodeId } from '@/core/utils/id.js';
import { readFilesAsText } from '@/utils/import-file.js';
import { buildAutoTagName } from '@/utils/auto-tag-name.js';
import { applyItemTags, normalizeTagList } from '@/utils/tags.js';
import { cleanNodeUrl } from '@/core/node/node-cleaner.js';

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
  }>(),
  {
    show: false,
    mode: 'bulk',
    addNodesFromBulk: null,
    batchRenameNodes: null,
    tags: null,
  },
);

const emit = defineEmits<{
  'update:show': [value: boolean];
  import: [text: string, tags: string[]];
  'files-imported': [nodes: ManualNodeItem[], tags: string[]];
}>();

const resolveDefaultTab = () => {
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

interface FetchExternalApiResponse {
  success?: boolean;
  error?: string;
  content?: string;
}

const normalizeAndDedupeParsedNodes = (
  backendNodes: Array<{
    name?: string;
    url?: string;
    protocol?: string;
    server?: string;
    port?: number;
    rawFormat?: string;
    rawConfig?: Record<string, unknown>;
    dialerProxy?: string;
  }>,
  targetTags: string[],
  applyTagsDirectly = false,
): { uniqueNodes: ManualNodeItem[]; duplicateCount: number } => {
  const mapped: ManualNodeItem[] = (backendNodes || []).map((node) => {
    const cleanedUrl = node.url ? cleanNodeUrl(node.url) : '';
    const isRaw = Boolean(node.rawFormat && node.rawConfig && Object.keys(node.rawConfig).length > 0);
    const base: ManualNodeItem = {
      id: generateNodeId(),
      name: node.name || t('common.unknown'),
      url: cleanedUrl,
      enabled: true,
      tags: [],
      protocol: node.protocol || 'unknown',
      source: 'import',
      ...(node.server ? { server: node.server } : {}),
      ...(node.port ? { port: node.port } : {}),
      ...(node.dialerProxy ? { dialerProxy: node.dialerProxy } : {}),
      ...(isRaw
        ? {
            rawFormat: node.rawFormat as ManualNodeItem['rawFormat'],
            rawConfig: node.rawConfig,
            isManualNode: true,
          }
        : {}),
    };
    return applyTagsDirectly ? applyItemTags(base, targetTags) : base;
  });

  const seenIdentities = new Set<string>();
  const uniqueNodes: ManualNodeItem[] = [];
  for (const node of mapped) {
    const idKey = normalizeManualNodeIdentity({
      url: node.url,
      rawFormat: typeof node.rawFormat === 'string' ? node.rawFormat : undefined,
      rawConfig: node.rawConfig,
    });
    if (!idKey || seenIdentities.has(idKey)) continue;
    seenIdentities.add(idKey);
    uniqueNodes.push(node);
  }
  return {
    uniqueNodes,
    duplicateCount: mapped.length - uniqueNodes.length,
  };
};

const commitParsedNodes = async (
  backendNodes: Array<{
    name?: string;
    url?: string;
    protocol?: string;
    server?: string;
    port?: number;
    rawFormat?: string;
    rawConfig?: Record<string, unknown>;
    dialerProxy?: string;
  }>,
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
      hasExplicitName:
        Boolean(node.name && node.name !== unknownLabel) || (node.url ? hasExplicitNodeName(node.url) : false),
      rawFormat: typeof node.rawFormat === 'string' ? node.rawFormat : undefined,
      rawConfig: node.rawConfig,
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
</script>

<template>
  <Dialog :open="show" @update:open="emit('update:show', $event)">
    <DialogContent :aria-describedby="undefined" :size="isNodesMode ? 'sm' : '2xl'">
      <DialogHeader>
        <div v-if="isNodesMode" class="flex items-center justify-between gap-3">
          <DialogTitle class="truncate">
            {{ modalTitle }}
          </DialogTitle>
          <DialogCloseButton @click="emit('update:show', false)" />
        </div>
        <div v-else class="flex items-start justify-between gap-3">
          <div class="flex items-center gap-3 min-w-0">
            <Layers class="h-5 w-5 text-fg-muted shrink-0" />
            <div class="min-w-0">
              <DialogTitle class="truncate">
                {{ modalTitle }}
              </DialogTitle>
              <p v-if="modalDescription" class="mt-0.5 text-xs text-fg-muted">
                {{ modalDescription }}
              </p>
            </div>
          </div>
          <DialogCloseButton @click="emit('update:show', false)" />
        </div>
      </DialogHeader>

      <!-- 来源 Tab 切换（subscriptions 仅文本批量模式无需切换） -->
      <DialogSubheader v-if="!isSubscriptionsMode">
        <Tabs
          :model-value="activeTab"
          @update:model-value="activeTab = String($event ?? (isNodesMode ? 'url' : 'text'))"
        >
          <TabsList class="flex w-full" variant="modal">
            <TabsTrigger v-if="isNodesMode" class="truncate" value="url" variant="modal">
              {{ t('importNodes.subscriptionUrl') }}
            </TabsTrigger>
            <TabsTrigger v-else class="truncate" value="text" variant="modal">
              {{ t('importNodes.tabPaste') }}
            </TabsTrigger>
            <TabsTrigger class="truncate" value="file" variant="modal">
              {{ t('importNodes.tabFile') }}
            </TabsTrigger>
          </TabsList>
        </Tabs>
      </DialogSubheader>

      <DialogBody>
        <div :class="isNodesMode ? 'space-y-4' : 'space-y-5'">
          <div class="relative">
            <div class="flex flex-col gap-1.5">
              <Label class="mb-1">
                {{ tagsLabel }}
              </Label>
              <TagInput
                v-model="selectedTags"
                :placeholder="tagsPlaceholder"
                :suggestions="tagSuggestions"
                class="w-full"
              />
            </div>
          </div>

          <template v-if="activeTab === 'url'">
            <div>
              <div class="flex items-center gap-1.5 mb-2">
                <label class="block text-xs font-medium text-fg-muted" for="subscription-url">
                  {{ t('importNodes.subscriptionUrl') }}
                </label>
                <SettingHelpTip content-class="w-80" test-id="import-url-formats-tip">
                  <div class="space-y-2">
                    <p class="font-medium text-fg">{{ t('formatDetector.heading') }}</p>
                    <ul class="space-y-1 text-fg-muted">
                      <li>
                        • <strong class="font-mono text-fg">{{ t('formatDetector.base64') }}</strong>：{{
                          t('formatDetector.base64Desc')
                        }}
                      </li>
                      <li>
                        • <strong class="font-mono text-fg">{{ t('formatDetector.clash') }}</strong>：{{
                          t('formatDetector.clashDesc')
                        }}
                      </li>
                      <li>
                        • <strong class="font-mono text-fg">{{ t('formatDetector.singbox') }}</strong>：{{
                          t('formatDetector.singboxDesc')
                        }}
                      </li>
                      <li>
                        • <strong class="font-mono text-fg">{{ t('formatDetector.surge') }}</strong>：{{
                          t('formatDetector.surgeDesc')
                        }}
                      </li>
                      <li>
                        • <strong class="font-mono text-fg">{{ t('formatDetector.quantumultx') }}</strong>：{{
                          t('formatDetector.quantumultxDesc')
                        }}
                      </li>
                      <li>
                        • <strong class="font-mono text-fg">{{ t('formatDetector.plainText') }}</strong>：{{
                          t('formatDetector.plainTextDesc')
                        }}
                      </li>
                      <li>
                        • <strong class="text-fg">{{ t('formatDetector.protocols') }}</strong>：<span class="font-mono"
                          >VMess、VLESS、Trojan、Shadowsocks、ShadowsocksR、Hysteria、TUIC、SOCKS5、HTTP</span
                        >
                      </li>
                    </ul>
                    <p class="border-t border-line pt-1.5 text-fg-subtle">{{ t('importNodes.importHint') }}</p>
                  </div>
                </SettingHelpTip>
              </div>
              <input
                id="subscription-url"
                v-model="subscriptionUrl"
                :disabled="isProcessing"
                class="w-full h-9 px-3 text-sm font-mono border border-line rounded-md bg-inset text-fg focus-visible:outline-hidden focus:border-line-strong disabled:opacity-50"
                placeholder="https://example.com/subscription-link"
                type="url"
                @keyup.enter="importSubscriptionUrl"
              />
            </div>

            <div v-if="isProcessing || parseStatus || errorMessage || successMessage" class="space-y-2">
              <div v-if="isProcessing" class="flex items-center space-x-2 text-xs text-fg-muted">
                <div class="animate-spin rounded-full h-3.5 w-3.5 border-b-2 border-line-strong"></div>
                <span>{{ parseStatus || t('importNodes.processing') }}</span>
              </div>
              <div v-if="successMessage" class="flex items-center space-x-2 text-xs text-fg-muted">
                <span class="h-1.5 w-1.5 rounded-full bg-emerald-500 shrink-0"></span>
                <span>{{ successMessage }}</span>
              </div>
              <div v-if="errorMessage" class="flex items-center space-x-2 text-xs text-red-500">
                <span class="h-1.5 w-1.5 rounded-full bg-red-500 shrink-0"></span>
                <span>{{ errorMessage }}</span>
              </div>
            </div>
          </template>

          <div v-else-if="activeTab === 'text'" class="relative group space-y-1.5">
            <div class="flex items-center gap-1.5">
              <span class="text-xs font-medium text-fg-muted">{{ t('importNodes.tabPaste') }}</span>
              <SettingHelpTip
                :content="isSubscriptionsMode ? t('subscriptionBulkImport.helper') : t('bulkImport.helper')"
                test-id="import-text-helper-tip"
              />
            </div>
            <LineNumberTextarea v-model="importText" :placeholder="textPlaceholder" :rows="8" />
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
      </DialogBody>

      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)">
          {{ t('actions.cancel') }}
        </Button>
        <Button
          v-if="activeTab === 'url'"
          :disabled="isProcessing || !subscriptionUrl.trim()"
          type="button"
          variant="default"
          @click="importSubscriptionUrl"
        >
          {{ t('actions.import') }}
        </Button>
        <Button
          v-else-if="activeTab === 'text'"
          :disabled="isProcessing || (isSubscriptionsMode && !importText.trim())"
          type="button"
          variant="default"
          @click="handleTextConfirm"
        >
          {{ t('actions.confirm') }}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>

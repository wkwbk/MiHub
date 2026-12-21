<script lang="ts" setup>
import { Input } from '@/components/ui/input/index.js';
import { Label } from '@/components/ui/label/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import LineNumberTextarea from '@/components/ui/LineNumberTextarea.vue';
import TagInput from '@/components/ui/TagInput.vue';
import { computed, onUnmounted, ref, watch } from 'vue';
import { FileUp, Loader2, Zap } from '@lucide/vue';
import { fetchNodeCount, parseSubscriptionContent } from '@/lib/api/resources.js';
import { useDataStore } from '@/stores/useDataStore.js';
import { extractSubscriptionTagNames } from '@/composables/useSubscriptionBulkImport.js';
import { getItemTags, normalizeTagList } from '@/utils/tags.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { useI18n } from '@/i18n/index.js';
import { extractErrorMessage } from '@/utils/error-handler.js';
import { IMPORT_FILE_ACCEPT, pickLocalFile, readFilesAsText } from '@/utils/import-file.js';
import type { SubscriptionItem } from '@/core/types.js';
import type { StoreResourceItem } from '@/queries/useAppDataQueries.js';
import type { EditableSubscriptionForm } from '@/composables/useSubscriptionForms.js';

type EditableSub = EditableSubscriptionForm | StoreResourceItem | SubscriptionItem;

const props = defineProps<{
  editingSubscription: EditableSub;
}>();

const emit = defineEmits<{
  'update:editingSubscription': [value: EditableSub];
}>();

const updateField = (patch: Partial<EditableSub>) => {
  emit('update:editingSubscription', {
    ...props.editingSubscription,
    ...patch,
  } as EditableSub);
};

const { showToast } = useToastStore();
const dataStore = useDataStore();
const { t } = useI18n();

const subscriptionTagNames = computed(() => extractSubscriptionTagNames(dataStore.subscriptions || []));

const selectedTags = computed<string[]>({
  get: () => getItemTags(props.editingSubscription),
  set: (val: string[]) => {
    if (!props.editingSubscription) return;
    updateField({ tags: normalizeTagList(val) });
  },
});

const useFetchProxy = ref(false);
const isTestingProxy = ref(false);
const isLocalSource = computed(() => props.editingSubscription?.sourceType === 'local');
const isReadingLocalFile = ref(false);
const localFileHint = ref('');
const isParsingLocalPreview = ref(false);
const localPreviewFormat = ref('');
const localPreviewCount = ref<number | null>(null);
const localPreviewProtocols = ref<Record<string, number>>({});
const localPreviewError = ref('');
let localPreviewSeq = 0;
let localPreviewTimer: ReturnType<typeof setTimeout> | null = null;

const setSourceType = (nextType: 'remote' | 'local') => {
  if (props.editingSubscription.sourceType === nextType) return;
  if (nextType === 'local') {
    updateField({ sourceType: 'local', autoUpdate: false });
  } else {
    updateField({ sourceType: 'remote' });
  }
};

const localProtocolSummary = computed(() =>
  Object.entries(localPreviewProtocols.value)
    .sort((a, b) => b[1] - a[1])
    .map(([proto, count]) => `${proto.toUpperCase()} ×${count}`)
    .join(' · '),
);

const runLocalPreview = async (rawContent: string) => {
  const trimmed = rawContent.trim();
  const seq = ++localPreviewSeq;
  if (!trimmed) {
    isParsingLocalPreview.value = false;
    localPreviewFormat.value = '';
    localPreviewCount.value = null;
    localPreviewProtocols.value = {};
    localPreviewError.value = '';
    return;
  }
  isParsingLocalPreview.value = true;
  localPreviewError.value = '';
  try {
    const res = await parseSubscriptionContent(trimmed);
    if (seq !== localPreviewSeq) return;
    if (res?.success && res.data && Array.isArray(res.data.nodes)) {
      localPreviewFormat.value = res.data.detectedFormat || '';
      localPreviewCount.value = res.data.nodes.length;
      const counts: Record<string, number> = {};
      if (res.data.stats?.protocols && Object.keys(res.data.stats.protocols).length > 0) {
        Object.assign(counts, res.data.stats.protocols);
      } else {
        for (const n of res.data.nodes) {
          const p = String(n.protocol || 'unknown').toLowerCase();
          counts[p] = (counts[p] || 0) + 1;
        }
      }
      localPreviewProtocols.value = counts;
    } else {
      localPreviewFormat.value = '';
      localPreviewCount.value = 0;
      localPreviewProtocols.value = {};
      localPreviewError.value = String(res?.error || '');
    }
  } catch (err: unknown) {
    if (seq !== localPreviewSeq) return;
    localPreviewFormat.value = '';
    localPreviewCount.value = null;
    localPreviewProtocols.value = {};
    localPreviewError.value = extractErrorMessage(err);
  } finally {
    if (seq === localPreviewSeq) {
      isParsingLocalPreview.value = false;
    }
  }
};

watch(
  [isLocalSource, () => String(props.editingSubscription?.content || '')],
  ([local, content]) => {
    if (localPreviewTimer) {
      clearTimeout(localPreviewTimer);
      localPreviewTimer = null;
    }
    if (!local) {
      localPreviewSeq++;
      isParsingLocalPreview.value = false;
      localPreviewFormat.value = '';
      localPreviewCount.value = null;
      localPreviewProtocols.value = {};
      localPreviewError.value = '';
      return;
    }
    if (!content.trim()) {
      localPreviewSeq++;
      isParsingLocalPreview.value = false;
      localPreviewFormat.value = '';
      localPreviewCount.value = null;
      localPreviewProtocols.value = {};
      localPreviewError.value = '';
      return;
    }
    localPreviewTimer = setTimeout(() => {
      void runLocalPreview(content);
    }, 300);
  },
  { immediate: true },
);

onUnmounted(() => {
  if (localPreviewTimer) {
    clearTimeout(localPreviewTimer);
    localPreviewTimer = null;
  }
});

const openLocalFilePicker = async () => {
  const files = await pickLocalFile({ accept: IMPORT_FILE_ACCEPT, multiple: false });
  if (!files.length) return;
  isReadingLocalFile.value = true;
  try {
    const { text } = await readFilesAsText(files);
    if (!text.trim()) {
      localFileHint.value = t('manualNodes.fileImportEmpty');
      return;
    }
    localFileHint.value = files[0].name;
    const patch: Partial<EditableSub> = { content: text };
    if (!String(props.editingSubscription.name || '').trim()) {
      patch.name = files[0].name.replace(/\.[^.]+$/, '');
    }
    updateField(patch);
    if (localPreviewTimer) {
      clearTimeout(localPreviewTimer);
      localPreviewTimer = null;
    }
    void runLocalPreview(text);
  } catch (err: unknown) {
    localFileHint.value = extractErrorMessage(err, t('manualNodes.fileImportFailed'));
  } finally {
    isReadingLocalFile.value = false;
  }
};

watch(
  [
    () => props.editingSubscription?.id,
    () => props.editingSubscription?.configVersion,
    () => Boolean(props.editingSubscription?.fetchProxy),
    () =>
      Boolean(
        props.editingSubscription &&
        !props.editingSubscription.id &&
        !props.editingSubscription.name &&
        !props.editingSubscription.url &&
        !props.editingSubscription.fetchProxy,
      ),
  ],
  ([id, ver, hasProxy, isFreshEmpty], prev) => {
    const recordChanged = !prev || id !== prev[0] || ver !== prev[1];
    const resetEmptyDraft = Boolean(isFreshEmpty && prev && !prev[3]);
    if (recordChanged || hasProxy || resetEmptyDraft) {
      useFetchProxy.value = hasProxy;
    }
  },
  { immediate: true },
);

watch(useFetchProxy, (val) => {
  if (!val && props.editingSubscription?.fetchProxy) {
    updateField({ fetchProxy: '' });
  }
});

const testProxyConnectivity = async (): Promise<void> => {
  if (!props.editingSubscription.fetchProxy || !props.editingSubscription.url) {
    showToast(t('subscriptions.proxyRequired'), 'warning');
    return;
  }
  isTestingProxy.value = true;
  try {
    const res = await fetchNodeCount(
      props.editingSubscription.url,
      props.editingSubscription.fetchProxy,
      props.editingSubscription.plusAsSpace,
      props.editingSubscription.customUserAgent,
      {
        subscriptionId: props.editingSubscription.id,
        persist: false,
        ...(props.editingSubscription.customHeaders && Object.keys(props.editingSubscription.customHeaders).length > 0
          ? { customHeaders: props.editingSubscription.customHeaders }
          : {}),
      },
    );
    if (res.success) {
      showToast(t('subscriptions.proxyTestSuccess', { count: res.data.nodeCount }), 'success');
    } else {
      showToast(t('subscriptions.proxyTestFailed', { message: res.error }), 'error');
    }
  } catch (err: unknown) {
    const message = extractErrorMessage(err);
    showToast(t('subscriptions.proxyTestError', { message }), 'error');
  } finally {
    isTestingProxy.value = false;
  }
};
</script>

<template>
  <!-- 来源类型 -->
  <div>
    <Label class="mb-1.5">{{ t('subscriptions.sourceType') }}</Label>
    <div class="grid grid-cols-2 gap-1 rounded-md border border-line bg-inset p-1">
      <button
        :class="
          !isLocalSource
            ? 'bg-surface text-fg border-line shadow-xs'
            : 'border-transparent text-fg-muted hover:text-fg'
        "
        class="h-8 rounded-sm border text-xs font-medium transition-colors cursor-pointer"
        data-testid="subscription-source-remote"
        type="button"
        @click="setSourceType('remote')"
      >
        {{ t('subscriptions.sourceRemote') }}
      </button>
      <button
        :class="
          isLocalSource
            ? 'bg-surface text-fg border-line shadow-xs'
            : 'border-transparent text-fg-muted hover:text-fg'
        "
        class="h-8 rounded-sm border text-xs font-medium transition-colors cursor-pointer"
        data-testid="subscription-source-local"
        type="button"
        @click="setSourceType('local')"
      >
        {{ t('subscriptions.sourceLocal') }}
      </button>
    </div>
  </div>

  <!-- 订阅名称 -->
  <div>
    <Label class="mb-1.5" for="sub-edit-name">{{ t('subscriptions.nameLabel') }}</Label>
    <Input
      id="sub-edit-name"
      :model-value="editingSubscription.name"
      :placeholder="t('subscriptions.nameAutoPlaceholder')"
      @update:model-value="updateField({ name: String($event ?? '') })"
    />
  </div>

  <!-- 远程订阅链接 -->
  <div v-if="!isLocalSource">
    <Label class="mb-1.5" for="sub-edit-url">{{ t('subscriptions.urlLabel') }}</Label>
    <Input
      id="sub-edit-url"
      :model-value="editingSubscription.url"
      class="font-mono"
      placeholder="https://..."
      @update:model-value="updateField({ url: String($event ?? '') })"
    />
  </div>

  <!-- 本地配置内容 -->
  <div v-else class="space-y-2">
    <div class="flex items-center justify-between gap-2">
      <Label for="sub-edit-local-content">{{ t('subscriptions.localContentLabel') }}</Label>
      <div class="flex items-center gap-2 min-w-0">
        <span v-if="localFileHint" class="truncate text-xs text-fg-subtle font-mono max-w-44">{{ localFileHint }}</span>
        <button
          :disabled="isReadingLocalFile"
          class="inline-flex h-7 items-center gap-1.5 rounded-md border border-line bg-inset px-2.5 text-xs font-medium text-fg-muted transition-colors hover:border-line-strong hover:bg-hover hover:text-fg disabled:opacity-50 cursor-pointer shrink-0"
          data-testid="subscription-local-file-pick"
          type="button"
          @click="openLocalFilePicker"
        >
          <Loader2 v-if="isReadingLocalFile" class="h-3.5 w-3.5 animate-spin" />
          <FileUp v-else class="h-3.5 w-3.5" />
          <span>{{ t('subscriptions.localFilePick') }}</span>
        </button>
      </div>
    </div>

    <LineNumberTextarea
      id="sub-edit-local-content"
      :model-value="String(editingSubscription.content || '')"
      :placeholder="t('subscriptions.localContentPlaceholder')"
      :rows="9"
      textarea-class="font-mono text-xs"
      @update:model-value="updateField({ content: String($event ?? '') })"
    />

    <div
      v-if="isParsingLocalPreview || localPreviewCount !== null || localPreviewError"
      class="flex flex-wrap items-center justify-between gap-2 rounded-md border border-line bg-inset/70 px-3 py-2 text-xs"
      data-testid="subscription-local-preview-summary"
    >
      <div v-if="isParsingLocalPreview" class="flex items-center gap-1.5 text-fg-muted">
        <Loader2 class="h-3.5 w-3.5 animate-spin" />
        <span>{{ t('manualNodes.serverPreviewLoading') }}</span>
      </div>
      <template v-else-if="localPreviewError">
        <span class="text-status-danger">{{ localPreviewError }}</span>
      </template>
      <template v-else>
        <div class="flex flex-wrap items-center gap-2">
          <span
            v-if="localPreviewFormat"
            class="inline-flex items-center rounded border border-line bg-surface px-1.5 py-0.5 font-mono text-[11px] uppercase text-fg-muted"
          >
            {{ localPreviewFormat }}
          </span>
          <span class="font-medium text-fg">
            {{ t('subscriptions.localPreviewSummary', { count: localPreviewCount || 0 }) }}
          </span>
        </div>
        <span v-if="localProtocolSummary" class="font-mono text-fg-muted">
          {{ localProtocolSummary }}
        </span>
      </template>
    </div>
  </div>

  <!-- 订阅标签 (可选) -->
  <div>
    <label class="block text-sm font-medium text-fg mb-1.5">
      {{ t('subscriptionBulkImport.tagsLabel') }}
    </label>
    <TagInput
      v-model="selectedTags"
      :placeholder="t('subscriptionBulkImport.tagsPlaceholder')"
      :suggestions="subscriptionTagNames"
    />
  </div>

  <!-- 专属拉取代理 -->
  <div v-if="!isLocalSource" class="pt-3 border-t border-line">
    <div class="flex items-center justify-between mb-2">
      <div>
        <span class="text-sm font-medium text-fg">{{ t('subscriptions.fetchProxyTitle') }}</span>
        <p class="text-xs text-fg-subtle mt-0.5">{{ t('subscriptions.fetchProxyDesc') }}</p>
      </div>
      <Switch v-model="useFetchProxy" />
    </div>

    <div v-if="useFetchProxy" class="mt-3 space-y-2 animate-fade-in">
      <div class="flex gap-2">
        <Input
          id="sub-edit-proxy"
          :model-value="editingSubscription.fetchProxy"
          :placeholder="t('subscriptions.proxyPlaceholder')"
          class="font-mono text-sm flex-1"
          @update:model-value="updateField({ fetchProxy: String($event ?? '') })"
        />
        <button
          :disabled="isTestingProxy || !editingSubscription.fetchProxy || !editingSubscription.url"
          class="h-9.5 px-3.5 bg-transparent border border-line text-fg-muted rounded-md text-xs font-medium hover:bg-hover hover:text-fg disabled:opacity-50 transition-colors shrink-0 flex items-center justify-center whitespace-nowrap"
          type="button"
          @click="testProxyConnectivity"
        >
          <Loader2 v-if="isTestingProxy" class="animate-spin -ml-1 mr-1.5 h-3.5 w-3.5 text-fg-muted" />
          <Zap v-else class="w-3.5 h-3.5 mr-1.5" />
          {{ isTestingProxy ? t('subscriptions.testing') : t('subscriptions.testProxy') }}
        </button>
      </div>
      <p class="text-xs text-fg-subtle">
        {{ t('subscriptions.fetchProxyHint') }}
      </p>
    </div>
  </div>
</template>

<style scoped>
.animate-fade-in {
  animation: fadeIn 0.2s ease-out;
}

@keyframes fadeIn {
  from {
    opacity: 0;
    transform: translateY(-3px);
  }
  to {
    opacity: 1;
    transform: translateY(0);
  }
}
</style>

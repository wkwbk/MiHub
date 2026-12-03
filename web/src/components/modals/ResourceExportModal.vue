<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { formatBytes } from '@/core/utils/format-utils.js';
import { Check, Copy, Download, X } from '@lucide/vue';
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
import type { StoreResourceItem, StoreProfileConfig } from '@/queries/useAppDataQueries.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import { downloadTextFile } from '@/utils/import-file.js';
import { resolveScopedResources, type ResourceScope } from '@/composables/common/resource-batch-rename.js';
import {
  buildProfilesExportPayload,
  buildResourceExportFilename,
  buildSubscriptionsExportPayload,
  type ResourceExportFormat,
  type ResourceExportKind,
} from '@/composables/common/resource-export.js';

const props = withDefaults(
  defineProps<{
    show?: boolean;
    kind: ResourceExportKind;
    subscriptions?: StoreResourceItem[];
    filteredSubscriptions?: StoreResourceItem[];
    profiles?: StoreProfileConfig[];
    filteredProfiles?: StoreProfileConfig[];
    selectedIds?: Set<string>;
    initialScope?: ResourceScope;
    hasActiveFilters?: boolean;
    profileToken?: string;
  }>(),
  {
    show: false,
    subscriptions: () => [],
    filteredSubscriptions: () => [],
    profiles: () => [],
    filteredProfiles: () => [],
    selectedIds: () => new Set<string>(),
    initialScope: 'selected',
    hasActiveFilters: false,
    profileToken: 'sub',
  },
);

const emit = defineEmits<{
  'update:show': [value: boolean];
}>();

const { t } = useI18n();
const { showToast } = useToastStore();

const scope = ref<ResourceScope>('selected');
const format = ref<ResourceExportFormat>('urls');
const onlyEnabled = ref(false);
const preferShortLink = ref(false);
const copied = ref(false);

const modalTitle = computed(() =>
  props.kind === 'subscription' ? t('resourceExport.subscriptionTitle') : t('resourceExport.profileTitle'),
);
const modalSubtitle = computed(() =>
  props.kind === 'subscription' ? t('resourceExport.subscriptionSubtitle') : t('resourceExport.profileSubtitle'),
);

const allCount = computed(() => (props.kind === 'subscription' ? props.subscriptions.length : props.profiles.length));
const filteredCount = computed(() =>
  props.kind === 'subscription' ? props.filteredSubscriptions.length : props.filteredProfiles.length,
);

const selectedCount = computed(() => {
  const idSet = props.selectedIds;
  if (!idSet || idSet.size === 0) return 0;
  const list = props.kind === 'subscription' ? props.subscriptions : props.profiles;
  return list.filter((item) => idSet.has(item.id)).length;
});

const scopeOptions = computed(() => {
  const items: Array<{ key: ResourceScope; label: string }> = [];
  if (selectedCount.value > 0) {
    items.push({
      key: 'selected',
      label: t('nodeExport.scopeSelected', { count: selectedCount.value }),
    });
  }
  if (props.hasActiveFilters) {
    items.push({
      key: 'filtered',
      label: t('nodeExport.scopeFiltered', { count: filteredCount.value }),
    });
  }
  items.push({
    key: 'all',
    label: t('nodeExport.scopeAll', { count: allCount.value }),
  });
  return items;
});

const formatTabs = computed<Array<{ key: ResourceExportFormat; label: string }>>(() => [
  { key: 'urls', label: t('resourceExport.formatUrls') },
  { key: 'named', label: t('resourceExport.formatNamed') },
  { key: 'csv', label: t('resourceExport.formatCsv') },
  { key: 'json', label: t('resourceExport.formatJson') },
]);

const scopedSubscriptionsAll = computed(() =>
  props.kind === 'subscription'
    ? resolveScopedResources(props.subscriptions, {
        scope: scope.value,
        filteredItems: props.filteredSubscriptions,
        selectedIds: props.selectedIds,
        onlyEnabled: false,
      })
    : [],
);

const scopedProfilesAll = computed(() =>
  props.kind === 'profile'
    ? resolveScopedResources(props.profiles, {
        scope: scope.value,
        filteredItems: props.filteredProfiles,
        selectedIds: props.selectedIds,
        onlyEnabled: false,
      })
    : [],
);

const hasDisabledInScope = computed(() => {
  if (props.kind === 'subscription') {
    return scopedSubscriptionsAll.value.some((item) => item.enabled === false);
  }
  return scopedProfilesAll.value.some((item) => item.enabled === false);
});

const hasShortLinkInScope = computed(
  () =>
    props.kind === 'profile' &&
    (format.value === 'urls' || format.value === 'named') &&
    scopedProfilesAll.value.some((item) => Boolean(item.shortLink && item.shortLink.trim())),
);

const exportResult = computed(() => {
  if (props.kind === 'subscription') {
    const items = onlyEnabled.value
      ? scopedSubscriptionsAll.value.filter((item) => item.enabled !== false)
      : scopedSubscriptionsAll.value;
    return buildSubscriptionsExportPayload(items, { format: format.value });
  }
  const items = onlyEnabled.value
    ? scopedProfilesAll.value.filter((item) => item.enabled !== false)
    : scopedProfilesAll.value;
  return buildProfilesExportPayload(items, {
    format: format.value,
    origin: typeof window !== 'undefined' ? window.location.origin : '',
    profileToken: props.profileToken,
    preferShortLink: preferShortLink.value,
  });
});

const formattedSize = computed(() => formatBytes(exportResult.value.byteSize));
const canExport = computed(() => exportResult.value.exportedCount > 0 && exportResult.value.content.length > 0);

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
    copied.value = false;
  },
  { immediate: true },
);

async function handleCopy() {
  if (!canExport.value) return;
  const ok = await copyTextToClipboard(exportResult.value.content);
  if (ok) {
    copied.value = true;
    showToast(t('resourceExport.copiedSuccess', { count: exportResult.value.exportedCount }), 'success');
    setTimeout(() => {
      copied.value = false;
    }, 1800);
  } else {
    showToast(t('notices.copyFailed'), 'error');
  }
}

function handleDownload() {
  if (!canExport.value) return;
  const filename = buildResourceExportFilename(props.kind, format.value);
  downloadTextFile(exportResult.value.content, filename, exportResult.value.mimeType);
  showToast(t('resourceExport.downloadedSuccess', { count: exportResult.value.exportedCount }), 'success');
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
              {{ modalSubtitle }}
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
        <!-- 顶部工具栏：导出格式 Tabs + 导出范围胶囊 -->
        <div class="flex flex-wrap items-center justify-between gap-2.5">
          <Tabs :model-value="format" @update:model-value="(val) => { format = val as ResourceExportFormat; }">
            <TabsList data-testid="resource-export-format-tabs" variant="modal">
              <TabsTrigger v-for="tab in formatTabs" :key="tab.key" :value="tab.key" variant="modal">
                {{ tab.label }}
              </TabsTrigger>
            </TabsList>
          </Tabs>

          <div class="flex flex-wrap items-center gap-1.5" data-testid="resource-export-scopes">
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

        <!-- 导出选项 -->
        <div
          v-if="hasDisabledInScope || hasShortLinkInScope"
          class="grid grid-cols-1 gap-2 sm:grid-cols-2"
        >
          <div
            v-if="hasDisabledInScope"
            class="flex h-10 items-center justify-between gap-3 rounded-md border border-line bg-surface/80 px-3"
          >
            <span class="truncate text-xs font-medium text-fg">{{ t('resourceExport.onlyEnabled') }}</span>
            <Switch v-model="onlyEnabled" />
          </div>
          <div
            v-if="hasShortLinkInScope"
            class="flex h-10 items-center justify-between gap-3 rounded-md border border-line bg-surface/80 px-3"
          >
            <span class="truncate text-xs font-medium text-fg">{{ t('resourceExport.preferShortLink') }}</span>
            <Switch v-model="preferShortLink" />
          </div>
        </div>

        <!-- 预览卡片 -->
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
                {{ t('resourceExport.truncatedBadge') }}
              </span>
            </div>
            <div class="flex items-center gap-2 font-mono text-fg-subtle">
              <span>{{ t('resourceExport.countBadge', { count: exportResult.exportedCount }) }}</span>
              <span aria-hidden="true">·</span>
              <span>{{ formattedSize }}</span>
            </div>
          </div>

          <div v-if="exportResult.exportedCount === 0" class="px-4 py-10 text-center text-xs text-fg-subtle">
            {{ t('resourceExport.emptyNotice') }}
          </div>

          <template v-else>
            <pre
              class="modal-scrollbar max-h-72 overflow-x-auto overflow-y-auto whitespace-pre px-4 py-3 font-mono text-xs leading-6 text-fg"
              data-testid="resource-export-preview"
              >{{ exportResult.previewContent }}</pre>
            <div
              v-if="exportResult.isTruncated"
              class="border-t border-line bg-surface/30 px-3.5 py-2 text-xs text-fg-subtle"
            >
              {{ t('resourceExport.previewTruncated') }}
            </div>
          </template>
        </div>
      </div>
      </div>

      <DialogFooter>
        <Button
          :disabled="!canExport"
          data-testid="resource-export-download-btn"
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
          data-testid="resource-export-copy-btn"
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

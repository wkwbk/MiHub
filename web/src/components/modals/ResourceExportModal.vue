<script lang="ts" setup>
import { computed, ref } from 'vue';
import { Switch } from '@/components/ui/switch/index.js';
import BaseExportModal, { type BaseExportTestIds } from '@/components/modals/BaseExportModal.vue';
import { useI18n } from '@/i18n/index.js';
import type { StoreProfileConfig, StoreResourceItem } from '@/queries/useAppDataQueries.js';
import { resolveScopedResources, type ResourceScope } from '@/composables/common/batch-rename-core.js';
import { resolveInitialResourceScope } from '@/composables/common/export-utils.js';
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

const selectedCount = computed(() => {
  const idSet = props.selectedIds;
  if (!idSet || idSet.size === 0) return 0;
  const list = props.kind === 'subscription' ? props.subscriptions : props.profiles;
  return list.filter((item) => idSet.has(item.id)).length;
});

const scope = ref<ResourceScope>(
  resolveInitialResourceScope({
    initialScope: props.initialScope,
    selectedCount: selectedCount.value,
    hasActiveFilters: props.hasActiveFilters,
  }),
);
const format = ref<ResourceExportFormat>('urls');
const onlyEnabled = ref(false);
const preferShortLink = ref(false);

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

const formatTabs = computed<Array<{ key: ResourceExportFormat; label: string }>>(() => [
  { key: 'urls', label: t('resourceExport.formatUrls') },
  { key: 'named', label: t('resourceExport.formatNamed') },
  { key: 'csv', label: t('resourceExport.formatCsv') },
  { key: 'json', label: t('resourceExport.formatJson') },
]);

const testIds: BaseExportTestIds = {
  formatTabs: 'resource-export-format-tabs',
  scopes: 'resource-export-scopes',
  preview: 'resource-export-preview',
  downloadBtn: 'resource-export-download-btn',
  copyBtn: 'resource-export-copy-btn',
};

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
    scopedProfilesAll.value.some((item) => typeof item.shortLink === 'string' && item.shortLink.trim()),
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
</script>

<template>
  <BaseExportModal
    :build-filename="() => buildResourceExportFilename(kind, format)"
    :close-label="t('actions.close')"
    :copied-success-text="t('resourceExport.copiedSuccess', { count: exportResult.exportedCount })"
    :count-badge-text="t('resourceExport.countBadge', { count: exportResult.exportedCount })"
    :downloaded-success-text="t('resourceExport.downloadedSuccess', { count: exportResult.exportedCount })"
    :empty-notice-text="t('resourceExport.emptyNotice')"
    :filtered-count="filteredCount"
    :format="format"
    :format-tabs="formatTabs"
    :has-active-filters="hasActiveFilters"
    :initial-scope="initialScope"
    :preview-truncated-text="t('resourceExport.previewTruncated')"
    :result="exportResult"
    :scope="scope"
    :selected-count="selectedCount"
    :show="show"
    :subtitle="modalSubtitle"
    :test-ids="testIds"
    :title="modalTitle"
    :total-count="allCount"
    :truncated-badge-text="t('resourceExport.truncatedBadge')"
    dialog-size="2xl"
    @update:format="
      (val) => {
        format = val as ResourceExportFormat;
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
      <div v-if="hasDisabledInScope || hasShortLinkInScope" class="grid grid-cols-1 gap-2 sm:grid-cols-2">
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
    </template>
  </BaseExportModal>
</template>

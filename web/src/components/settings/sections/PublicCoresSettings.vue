<script lang="ts" setup>
import { computed } from 'vue';
import { Cpu } from '@lucide/vue';
import { API_ENDPOINTS } from '@/constants/api-endpoints.js';
import { useI18n } from '@/i18n/index.js';
import { Input } from '@/components/ui/input/index.js';
import { Textarea } from '@/components/ui/textarea/index.js';
import ResourceCollectionCard from '@/components/settings/ResourceCollectionCard.vue';
import { normalizeWebsiteUrl } from '@/utils/url-origin.js';
import { isValidHttpUrlString as isValidHttpUrl } from '@/core/utils/url-validators.js';
import {
  normalizeCoreTags,
  normalizePublicCoresConfig,
  PUBLIC_CORE_CATEGORIES,
  resolvePublicCoreIcon,
} from '@/core/domain/default-public-cores.js';

interface CollectionCoreItem {
  id: string;
  name?: string;
  category?: string;
  tags?: string[];
  _tagsInput?: string;
  description?: string;
  url?: string;
  icon?: string;
  enabled?: boolean;
}

const { t } = useI18n();

withDefaults(
  defineProps<{
    embedded?: boolean;
  }>(),
  {
    embedded: false,
  },
);

const emit = defineEmits<{
  'update:enabled': [value: boolean];
}>();

const categoryTabs = computed(() => [
  { value: 'all', label: t('publicProfiles.allCategories') },
  ...PUBLIC_CORE_CATEGORIES.map((cat) => ({
    value: cat.value,
    label: t(cat.labelKey),
  })),
]);

const labels = computed(() => ({
  resetBtn: t('publicCores.resetDefault'),
  addBtn: t('publicCores.addCore'),
  emptyText: t('publicCores.emptyCategory'),
  addModalTitle: t('publicCores.addModalTitle'),
  editModalTitle: t('publicCores.editModalTitle'),
  resetConfirmQuestion: t('publicCores.resetConfirmQuestion'),
  resetConfirmDesc: t('publicCores.resetConfirmDesc'),
  deleteConfirmQuestion: t('publicCores.deleteConfirmQuestion'),
}));

const getCategoryLabel = (category: unknown): string => {
  const catValue = typeof category === 'string' ? category : '';
  const found = PUBLIC_CORE_CATEGORIES.find((c) => c.value === catValue);
  return found ? t(found.labelKey) : catValue || t('publicCores.categories.other');
};

const filterItem = (item: CollectionCoreItem, activeTab: string): boolean => item.category === activeTab;

const createNewItem = (activeTab: string): CollectionCoreItem => ({
  id: '',
  name: '',
  category: activeTab === 'all' ? 'multipurpose' : activeTab,
  tags: [],
  _tagsInput: '',
  description: '',
  url: '',
  icon: '',
  enabled: true,
});

const prepareEditItem = (core: CollectionCoreItem): CollectionCoreItem => ({
  ...core,
  category: core.category || 'other',
  _tagsInput: normalizeCoreTags(core.tags).join(', '),
});

const validateAndBuildItem = (
  editingCore: CollectionCoreItem,
): { item: CollectionCoreItem; error?: undefined } | { error: string; item?: undefined } => {
  const name = String(editingCore.name || '').trim();
  if (!name) return { error: t('publicCores.nameRequired') };

  const normalizedUrl = normalizeWebsiteUrl(editingCore.url);
  if (!normalizedUrl) return { error: t('publicCores.urlRequired') };

  if (!isValidHttpUrl(normalizedUrl)) {
    return { error: t('publicCores.invalidUrl') };
  }

  const { _tagsInput, ...rest } = editingCore;
  return {
    item: {
      ...rest,
      id: editingCore.id || `core-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`,
      name,
      category: editingCore.category || 'other',
      tags: normalizeCoreTags(_tagsInput),
      description: String(editingCore.description || '').trim(),
      url: normalizedUrl,
      icon: String(editingCore.icon || '').trim(),
      enabled: editingCore.enabled !== false,
    },
  };
};
</script>

<template>
  <ResourceCollectionCard
    :create-new-item="createNewItem"
    :description="t('publicCores.managerDesc')"
    :embedded="embedded"
    :endpoint="API_ENDPOINTS.PUBLIC_CORES"
    :filter-item="filterItem"
    :get-category-badge="(item) => getCategoryLabel(item.category)"
    :icon-placeholder="t('publicCores.iconPlaceholder')"
    :labels="labels"
    :normalize-config="normalizePublicCoresConfig"
    :prepare-edit-item="prepareEditItem"
    :resolve-icon="resolvePublicCoreIcon"
    :tabs="categoryTabs"
    :title="t('publicCores.managerTitle')"
    :validate-and-build-item="validateAndBuildItem"
    fallback-emoji="⚙️"
    @update:enabled="emit('update:enabled', $event)"
  >
    <template #icon>
      <Cpu class="h-4 w-4" />
    </template>

    <template #badges="{ item }">
      <div v-if="item.tags && item.tags.length > 0" class="flex flex-wrap gap-1 mt-1">
        <span
          v-for="tag in item.tags"
          :key="tag"
          class="px-1.5 py-0.5 text-[11px] leading-tight rounded-sm border border-line bg-elevated-card text-fg-muted font-mono"
        >
          {{ tag }}
        </span>
      </div>
    </template>

    <template #form="{ editingItem }">
      <div>
        <label class="block text-xs font-medium text-fg-muted">
          {{ t('publicCores.nameLabel') }}
          <span class="text-status-danger">*</span>
        </label>
        <Input
          v-model="editingItem.name"
          :placeholder="t('publicCores.namePlaceholder')"
          class="mt-1 font-medium"
          type="text"
        />
      </div>

      <div>
        <label class="block text-xs font-medium text-fg-muted mb-2">
          {{ t('publicCores.categoryLabel') }}
        </label>
        <div class="grid grid-cols-2 sm:grid-cols-4 gap-2">
          <button
            v-for="cat in PUBLIC_CORE_CATEGORIES"
            :key="cat.value"
            :class="
              editingItem.category === cat.value
                ? 'bg-elevated-card border-line-strong text-fg'
                : 'bg-transparent border-line text-fg-subtle hover:bg-hover hover:text-fg-muted'
            "
            class="p-2 rounded-md border text-xs font-medium transition-colors text-center"
            type="button"
            @click="editingItem.category = cat.value"
          >
            {{ t(cat.labelKey) }}
          </button>
        </div>
      </div>

      <div>
        <label class="block text-xs font-medium text-fg-muted">
          {{ t('publicCores.tagsLabel') }}
        </label>
        <Input
          v-model="editingItem._tagsInput"
          :placeholder="t('publicCores.tagsPlaceholder')"
          class="mt-1 font-mono sm:text-xs"
          type="text"
        />
      </div>

      <div>
        <label class="block text-xs font-medium text-fg-muted">
          {{ t('publicCores.urlLabel') }}
          <span class="text-status-danger">*</span>
        </label>
        <div class="mt-1 flex rounded-md shadow-none">
          <span
            class="inline-flex items-center px-2.5 rounded-l-md border border-r-0 border-line bg-elevated-card text-fg-subtle font-mono text-xs"
            >URL</span
          >
          <Input
            v-model="editingItem.url"
            :placeholder="t('publicCores.urlPlaceholder')"
            class="flex-1 rounded-none rounded-r-md font-mono sm:text-xs"
            type="text"
          />
        </div>
      </div>

      <div>
        <label class="block text-xs font-medium text-fg-muted">
          {{ t('publicCores.descriptionLabel') }}
        </label>
        <Textarea
          v-model="editingItem.description"
          :placeholder="t('publicCores.descriptionPlaceholder')"
          class="mt-1 sm:text-sm px-3 py-2 resize-none"
          rows="3"
        />
      </div>
    </template>
  </ResourceCollectionCard>
</template>

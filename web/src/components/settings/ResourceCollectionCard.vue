<script lang="ts">
interface CollectionItemBase {
  id: string;
  name?: string;
  description?: string;
  url?: string;
  icon?: string;
  enabled?: boolean;
}

interface CollectionConfig<Item extends CollectionItemBase = CollectionItemBase> {
  enabled: boolean;
  items: Item[];
}

interface CollectionTab {
  value: string;
  label: string;
}

interface CollectionLabels {
  resetBtn: string;
  addBtn: string;
  emptyText: string;
  addModalTitle: string;
  editModalTitle: string;
  resetConfirmQuestion: string;
  resetConfirmDesc: string;
  deleteConfirmQuestion: string;
  fetchErrorText?: string;
  saveErrorText?: string;
  saveErrorFormatter?: (message: string) => string;
}
</script>

<script generic="TItem extends CollectionItemBase = CollectionItemBase" lang="ts" setup>
import { computed, onMounted, ref, watch } from 'vue';
import { createReusableTemplate } from '@vueuse/core';
import { ChevronDown, ChevronUp, ExternalLink, Loader2, SquarePen, Trash2, Upload } from '@lucide/vue';
import { confirmAction } from '@/composables/useConfirm.js';
import { useHorizontalScrollFade } from '@/composables/useHorizontalScrollFade.js';
import { useI18n } from '@/i18n/index.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { Dialog, DialogBody, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import SettingCard from '@/components/settings/SettingCard.vue';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import { fetchPublicResource, initPublicResource, savePublicResource } from '@/lib/api/resources.js';
import { handleHorizontalWheelScroll } from '@/utils/desktop.js';
import { extractErrorMessage } from '@/utils/error-handler.js';
import { pickLocalFile, readFileAsDataUrl } from '@/utils/import-file.js';
import { bindElementRef } from '@/utils/template-ref.js';

const props = withDefaults(
  defineProps<{
    title: string;
    description?: string;
    endpoint: string;
    normalizeConfig: (raw: unknown) => CollectionConfig<TItem>;
    tabs?: CollectionTab[];
    filterItem: (item: TItem, tab: string) => boolean;
    resolveIcon: (item: TItem) => string;
    fallbackEmoji?: string;
    iconPlaceholder?: string;
    getCategoryBadge?: ((item: TItem) => string) | null;
    createNewItem: (tab: string) => TItem;
    prepareEditItem?: (item: TItem) => TItem;
    validateAndBuildItem: (item: TItem) => { item: TItem; error?: undefined } | { error: string; item?: undefined };
    labels: CollectionLabels;
    embedded?: boolean;
  }>(),
  {
    description: '',
    tabs: () => [],
    fallbackEmoji: '🌐',
    iconPlaceholder: '',
    getCategoryBadge: null,
    prepareEditItem: (item: TItem) => item,
    embedded: false,
  },
);

const emit = defineEmits<{
  'update:enabled': [value: boolean];
}>();

const { t } = useI18n();
const { showToast } = useToastStore();
const [DefineToggleSwitch, ReuseToggleSwitch] = createReusableTemplate();
const [DefineActionButtons, ReuseActionButtons] = createReusableTemplate();
const [DefineCollectionBody, ReuseCollectionBody] = createReusableTemplate();

const config = ref<CollectionConfig<TItem>>(props.normalizeConfig({ enabled: false, items: [] }));

watch(
  () => Boolean(config.value.enabled),
  (val) => {
    emit('update:enabled', val);
  },
  { immediate: true },
);
const hasLoaded = ref(false);
const loading = ref(false);
const activeTab = ref('all');
const showEditModal = ref(false);
const isNew = ref(false);
const saving = ref(false);
const ordering = ref(false);
const uploadingIcon = ref(false);
const editingItem = ref<TItem>(props.createNewItem('all'));

const {
  scrollRef: filterScrollRef,
  scrollFadeClass: filterScrollFadeClass,
  updateScrollFade: updateFilterScrollFade,
} = useHorizontalScrollFade({
  deps: () => [props.tabs.length, hasLoaded.value, config.value.enabled],
});
const setFilterScrollRef = bindElementRef(filterScrollRef);

const isDataIcon = computed(() => {
  const icon = editingItem.value?.icon;
  return typeof icon === 'string' && icon.startsWith('data:');
});

const iconInputValue = computed({
  get() {
    const icon = editingItem.value?.icon;
    if (!icon || (typeof icon === 'string' && icon.startsWith('data:'))) return '';
    return icon;
  },
  set(value: string) {
    editingItem.value = {
      ...editingItem.value,
      icon: value,
    };
  },
});

const filteredItems = computed(() => {
  const items = (config.value.items || []) as TItem[];
  if (activeTab.value === 'all') return items;
  return items.filter((item) => props.filterItem(item, activeTab.value));
});

const isImageIcon = (item: TItem) => {
  const resolved = props.resolveIcon(item);
  return Boolean(resolved && (resolved.includes('/') || resolved.startsWith('data:') || resolved.startsWith('http')));
};

const getHostname = (rawUrl?: string) => {
  try {
    return new URL(rawUrl || '').hostname.replace(/^www\./, '');
  } catch {
    return rawUrl || '';
  }
};

const fetchItems = async () => {
  if (loading.value) return false;
  loading.value = true;
  try {
    const data = await fetchPublicResource(props.endpoint);
    if (data?.success && data.data) {
      config.value = props.normalizeConfig(data.data);
      hasLoaded.value = true;
      return true;
    }
    if (data?.success === false) {
      showToast(props.labels.fetchErrorText || data.message || t('settings.loadFailed'), 'error');
    }
    return false;
  } catch {
    showToast(t('settings.networkError'), 'error');
    return false;
  } finally {
    loading.value = false;
  }
};

const persistConfig = async (nextConfig = config.value) => {
  try {
    const res = await savePublicResource(props.endpoint, nextConfig);
    if (res?.success === false) {
      showToast(res.message || props.labels.saveErrorText || t('settings.saveFailed'), 'error');
      return false;
    }
    if (res?.data) {
      config.value = props.normalizeConfig(res.data);
    }
    return true;
  } catch (error: unknown) {
    const extracted = extractErrorMessage(error);
    const msg = props.labels.saveErrorFormatter
      ? props.labels.saveErrorFormatter(extracted)
      : extracted || t('settings.saveFailed');
    showToast(msg, 'error');
    return false;
  }
};

const handleEnabledToggle = async () => {
  await persistConfig();
};

onMounted(() => {
  void fetchItems();
});

const triggerIconFileSelect = async () => {
  const [file] = await pickLocalFile({
    accept: 'image/svg+xml,image/png,image/jpeg,image/gif,image/webp,image/x-icon',
    multiple: false,
  });
  if (!file) return;

  const allowedTypes = [
    'image/svg+xml',
    'image/png',
    'image/jpeg',
    'image/gif',
    'image/webp',
    'image/x-icon',
    'image/vnd.microsoft.icon',
  ];
  if (!allowedTypes.includes(file.type)) {
    showToast(t('settings.clientIconInvalidType'), 'error');
    return;
  }

  if (file.size > 200 * 1024) {
    showToast(t('settings.clientIconTooLarge'), 'error');
    return;
  }

  uploadingIcon.value = true;
  try {
    const dataUrl = await readFileAsDataUrl(file);
    if (dataUrl) {
      editingItem.value = {
        ...editingItem.value,
        icon: dataUrl,
      };
    }
  } catch {
    showToast(t('settings.clientIconReadFailed'), 'error');
  } finally {
    uploadingIcon.value = false;
  }
};

const clearIcon = () => {
  editingItem.value = {
    ...editingItem.value,
    icon: '',
  };
};

const handleAdd = () => {
  isNew.value = true;
  editingItem.value = props.createNewItem(activeTab.value);
  showEditModal.value = true;
};

const handleEdit = (item: TItem) => {
  isNew.value = false;
  editingItem.value = props.prepareEditItem(JSON.parse(JSON.stringify(item)) as TItem);
  showEditModal.value = true;
};

const moveItem = async (itemId: string, direction: number) => {
  const fullList = [...((config.value.items || []) as TItem[])];
  const currentVisList = filteredItems.value;
  const visIdx = currentVisList.findIndex((item) => item.id === itemId);
  const targetVisIdx = visIdx + direction;
  if (visIdx === -1 || targetVisIdx < 0 || targetVisIdx >= currentVisList.length) return;

  const itemA = currentVisList[visIdx];
  const itemB = currentVisList[targetVisIdx];
  const fullIdxA = fullList.findIndex((item) => item.id === itemA.id);
  const fullIdxB = fullList.findIndex((item) => item.id === itemB.id);
  if (fullIdxA === -1 || fullIdxB === -1) return;

  const temp = fullList[fullIdxA];
  fullList[fullIdxA] = fullList[fullIdxB];
  fullList[fullIdxB] = temp;

  config.value = {
    ...config.value,
    items: fullList,
  };
  ordering.value = true;
  try {
    const saved = await persistConfig();
    if (saved) {
      showToast(t('settings.clientOrderSaved'), 'success');
    }
  } finally {
    ordering.value = false;
  }
};

const handleSave = async () => {
  const result = props.validateAndBuildItem(editingItem.value as TItem);
  if (result?.error) {
    showToast(result.error, 'error');
    return;
  }
  const nextItem = result.item;
  if (!nextItem) return;

  saving.value = true;
  try {
    const list = [...((config.value.items || []) as TItem[])];
    const existingIdx = list.findIndex((item) => item.id === nextItem.id);
    if (existingIdx !== -1) {
      list[existingIdx] = nextItem;
    } else {
      list.push(nextItem);
    }

    config.value = {
      ...config.value,
      items: list,
    };

    const saved = await persistConfig();
    if (!saved) return;
    showEditModal.value = false;
    showToast(t('settings.clientSaveSuccess'), 'success');
  } finally {
    saving.value = false;
  }
};

const handleDelete = async (id: string) => {
  const confirmed = await confirmAction({
    title: t('settings.clientDeleteConfirmTitle'),
    message: `${t('settings.clientDangerWarning')}\n\n${props.labels.deleteConfirmQuestion}`,
    confirmText: t('settings.clientDeleteConfirmAction'),
    cancelText: t('actions.cancel'),
    variant: 'danger',
  });
  if (!confirmed) return;

  const nextItems = ((config.value.items || []) as TItem[]).filter((item) => item.id !== id);
  config.value = {
    ...config.value,
    items: nextItems,
  };
  const saved = await persistConfig();
  if (!saved) return;
  showToast(t('settings.clientDeleted'), 'success');
};

const handleReset = async () => {
  const confirmed = await confirmAction({
    title: t('settings.clientResetConfirmTitle'),
    message: `${t('settings.clientDangerWarning')}\n\n${props.labels.resetConfirmQuestion}\n${props.labels.resetConfirmDesc}`,
    confirmText: t('settings.clientResetConfirmAction'),
    cancelText: t('actions.cancel'),
    variant: 'danger',
  });
  if (!confirmed) return;

  loading.value = true;
  try {
    const res = await initPublicResource(props.endpoint);
    if (res?.success && res.data) {
      config.value = props.normalizeConfig(res.data);
      showToast(t('settings.clientResetSuccess'), 'success');
    } else {
      showToast(res?.message || t('settings.clientResetFailed'), 'error');
    }
  } catch (error: unknown) {
    showToast(extractErrorMessage(error, t('settings.clientResetFailed')), 'error');
  } finally {
    loading.value = false;
  }
};
</script>

<template>
  <div>
    <DefineToggleSwitch>
      <Switch
        :aria-label="title"
        :disabled="loading && !hasLoaded"
        :model-value="Boolean(config.enabled)"
        @update:model-value="
          (val) => {
            config.enabled = Boolean(val);
            handleEnabledToggle();
          }
        "
      />
    </DefineToggleSwitch>

    <DefineActionButtons>
      <div class="flex flex-wrap items-center gap-2 shrink-0">
        <button
          class="whitespace-nowrap h-7 px-2.5 text-xs font-medium text-fg-muted bg-card-inner hover:bg-hover hover:text-fg rounded-md border border-[var(--card-inner-border)] transition-colors"
          type="button"
          @click="handleReset"
        >
          {{ labels.resetBtn }}
        </button>
        <button
          class="whitespace-nowrap h-7 px-2.5 text-xs font-semibold text-accent-fg bg-accent hover:opacity-90 rounded-md border border-accent shadow-none transition-opacity"
          type="button"
          @click="handleAdd"
        >
          {{ labels.addBtn }}
        </button>
      </div>
    </DefineActionButtons>

    <DefineCollectionBody>
      <Transition name="setting-reveal">
        <div v-if="hasLoaded && config.enabled" class="space-y-3">
          <div v-if="tabs.length > 0 || !embedded" class="flex flex-wrap items-center justify-between gap-2.5">
            <Tabs
              v-if="tabs.length > 0"
              :model-value="activeTab"
              class="min-w-0 max-w-full flex-1 items-start"
              @update:model-value="activeTab = String($event ?? 'all')"
            >
              <TabsList
                :ref="setFilterScrollRef"
                :class="[filterScrollFadeClass, 'w-full rounded-none border-0 bg-transparent p-0 gap-1.5 flex-nowrap justify-start']"
                @scroll.passive="updateFilterScrollFade"
                @wheel="handleHorizontalWheelScroll"
              >
                <TabsTrigger
                  v-for="tab in tabs"
                  :key="tab.value"
                  :value="tab.value"
                  class="min-h-7 rounded-md border border-line bg-transparent px-2.5 py-1 text-xs font-medium text-fg-muted hover:bg-hover hover:text-fg data-[state=active]:border-line-strong data-[state=active]:bg-active data-[state=active]:text-fg"
                >
                  {{ tab.label }}
                </TabsTrigger>
              </TabsList>
            </Tabs>
            <span
              v-else
              class="px-2 py-0.5 rounded-sm border border-[var(--card-inner-border)] bg-card-inner font-mono text-xs text-fg-muted"
            >
              {{ filteredItems.length }}
            </span>

            <ReuseActionButtons v-if="!embedded" />
          </div>

          <div v-if="loading" class="flex items-center justify-center gap-2 py-8 text-xs text-fg-muted">
            <Loader2 class="w-4 h-4 animate-spin" />
            <span>{{ t('common.loading') }}</span>
          </div>

          <div
            v-else-if="filteredItems.length === 0"
            class="py-8 text-center text-xs text-fg-muted border border-dashed border-line rounded-md"
          >
            {{ labels.emptyText }}
          </div>

          <div
            v-else
            class="rounded-lg border border-line bg-card-well/40 divide-y divide-line-subtle overflow-hidden"
            data-testid="resource-collection-list"
          >
            <div
              v-for="(item, index) in filteredItems"
              :key="item.id"
              class="flex flex-col sm:flex-row sm:items-center gap-2 sm:gap-3 px-3 py-2.5 transition-colors hover:bg-hover/40"
              data-testid="resource-collection-row"
            >
              <div class="flex items-start gap-2.5 min-w-0 flex-1">
                <div
                  class="bezel-well h-9 w-9 flex items-center justify-center text-base shrink-0 text-fg-muted overflow-hidden"
                >
                  <img
                    v-if="isImageIcon(item)"
                    :alt="item.name"
                    :src="resolveIcon(item)"
                    class="w-full h-full object-contain rounded-md p-1"
                    decoding="async"
                    height="36"
                    loading="lazy"
                    width="36"
                  />
                  <span v-else>{{ item.icon || item.name?.slice(0, 1) || fallbackEmoji }}</span>
                </div>

                <div class="min-w-0 flex-1 space-y-0.5">
                  <div class="flex flex-wrap items-center gap-x-2 gap-y-0.5">
                    <h4 class="text-sm font-semibold text-fg truncate">
                      {{ item.name }}
                    </h4>
                    <span
                      v-if="getCategoryBadge"
                      class="px-1.5 py-0.5 text-[11px] leading-none rounded border border-line text-fg-muted font-mono shrink-0"
                    >
                      {{ getCategoryBadge(item) }}
                    </span>
                    <a
                      v-if="item.url"
                      :href="item.url"
                      class="inline-flex items-center gap-1 text-xs font-mono text-fg-subtle hover:text-fg-muted truncate max-w-full"
                      rel="noopener noreferrer"
                      target="_blank"
                    >
                      <span class="truncate">{{ getHostname(item.url) }}</span>
                      <ExternalLink class="w-3 h-3 shrink-0" />
                    </a>
                  </div>
                  <p v-if="item.description" class="text-xs text-fg-muted truncate">
                    {{ item.description }}
                  </p>
                  <slot :item="item" name="badges" />
                </div>
              </div>

              <div class="flex items-center justify-end gap-1 shrink-0 pl-11 sm:pl-0">
                <button
                  :aria-label="t('actions.moveUp')"
                  :disabled="ordering || index === 0"
                  :title="t('actions.moveUp')"
                  class="h-7 w-7 inline-flex items-center justify-center rounded-md border border-transparent text-fg-muted hover:border-line hover:bg-card-inner hover:text-fg transition-colors disabled:opacity-35"
                  type="button"
                  @click.stop="moveItem(item.id, -1)"
                >
                  <ChevronUp class="w-3.5 h-3.5" />
                  <span class="sr-only">{{ t('actions.moveUp') }}</span>
                </button>
                <button
                  :aria-label="t('actions.moveDown')"
                  :disabled="ordering || index === filteredItems.length - 1"
                  :title="t('actions.moveDown')"
                  class="h-7 w-7 inline-flex items-center justify-center rounded-md border border-transparent text-fg-muted hover:border-line hover:bg-card-inner hover:text-fg transition-colors disabled:opacity-35"
                  type="button"
                  @click.stop="moveItem(item.id, 1)"
                >
                  <ChevronDown class="w-3.5 h-3.5" />
                  <span class="sr-only">{{ t('actions.moveDown') }}</span>
                </button>
                <button
                  :aria-label="t('actions.edit')"
                  :title="t('actions.edit')"
                  class="h-7 w-7 inline-flex items-center justify-center rounded-md border border-transparent text-fg-muted hover:border-line hover:bg-card-inner hover:text-fg transition-colors"
                  type="button"
                  @click.stop="handleEdit(item)"
                >
                  <SquarePen class="w-3.5 h-3.5" />
                  <span class="sr-only">{{ t('actions.edit') }}</span>
                </button>
                <button
                  :aria-label="t('actions.delete')"
                  :title="t('actions.delete')"
                  class="h-7 w-7 inline-flex items-center justify-center rounded-md border border-transparent text-fg-muted hover:text-status-danger hover:border-status-danger-border hover:bg-status-danger-bg transition-colors"
                  type="button"
                  @click.stop="handleDelete(item.id)"
                >
                  <Trash2 class="w-3.5 h-3.5" />
                  <span class="sr-only">{{ t('actions.delete') }}</span>
                </button>
              </div>
            </div>
          </div>
        </div>
      </Transition>
    </DefineCollectionBody>

    <SettingCard
      v-if="!embedded"
      :description="description"
      :no-margin="!hasLoaded || !config.enabled"
      :title="title"
    >
      <template #icon>
        <slot name="icon" />
      </template>
      <template #actions>
        <ReuseToggleSwitch />
      </template>
      <ReuseCollectionBody />
    </SettingCard>

    <div v-else class="space-y-3">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div class="flex items-center gap-2 min-w-0">
          <ReuseToggleSwitch />
          <span class="text-xs font-medium text-fg-muted">
            {{ config.enabled ? t('common.enabled') : t('common.disabled') }}
          </span>
          <span v-if="hasLoaded && config.enabled" class="font-mono text-xs text-fg-subtle">
            ({{ config.items.length }})
          </span>
          <SettingHelpTip v-if="description" :content="description" />
        </div>
        <ReuseActionButtons v-if="hasLoaded && config.enabled" />
      </div>
      <ReuseCollectionBody />
    </div>

    <Dialog v-model:open="showEditModal">
      <DialogContent :aria-describedby="undefined" size="4xl">
        <DialogHeader>
          <DialogTitle>
            {{ isNew ? labels.addModalTitle : labels.editModalTitle }}
          </DialogTitle>
        </DialogHeader>
        <DialogBody>
          <div class="grid grid-cols-1 md:grid-cols-12 gap-8">
            <div class="md:col-span-5 lg:col-span-4">
              <div class="bg-transparent rounded-md p-6 flex flex-col items-center gap-6 h-full border border-line">
                <div class="text-center space-y-3 w-full">
                  <label class="block text-xs font-medium text-fg-muted">{{ t('settings.clientIconPreview') }}</label>
                  <div
                    class="aspect-square w-full max-w-35 mx-auto rounded-md flex items-center justify-center text-5xl bg-inset text-fg-muted border border-line overflow-hidden shadow-none"
                  >
                    <img
                      v-if="isImageIcon(editingItem as TItem)"
                      :alt="editingItem.name"
                      :src="resolveIcon(editingItem as TItem)"
                      class="w-full h-full object-contain rounded-md p-3"
                    />
                    <span v-else>{{ editingItem.icon || editingItem.name?.slice(0, 1) || fallbackEmoji }}</span>
                  </div>
                </div>

                <div class="w-full space-y-4">
                  <div class="space-y-2">
                    <label class="block text-xs font-medium text-fg-muted">{{ t('settings.clientLocalIcon') }}</label>
                    <div class="flex gap-2 justify-center">
                      <button
                        :disabled="uploadingIcon"
                        class="flex items-center gap-1.5 px-3 py-1.5 text-xs text-fg-muted bg-transparent border border-line rounded-md hover:bg-hover hover:text-fg transition-colors"
                        type="button"
                        @click="triggerIconFileSelect"
                      >
                        <Upload v-if="!uploadingIcon" class="w-3.5 h-3.5" />
                        <Loader2 v-else class="w-3.5 h-3.5 animate-spin" />
                        <span>{{
                          uploadingIcon ? t('settings.clientUploading') : t('settings.clientUploadImage')
                        }}</span>
                      </button>
                      <button
                        v-if="editingItem.icon"
                        class="flex items-center gap-1.5 px-3 py-1.5 text-xs text-status-danger bg-transparent border border-line rounded-md hover:border-status-danger-border hover:bg-status-danger-bg transition-colors"
                        type="button"
                        @click="clearIcon"
                      >
                        <Trash2 class="w-3.5 h-3.5" />
                        <span>{{ t('actions.clearAll') }}</span>
                      </button>
                    </div>
                    <p v-if="isDataIcon" class="text-xs text-center text-fg-muted">
                      {{ t('settings.clientUsingLocalIcon') }}
                    </p>
                  </div>

                  <div class="space-y-2">
                    <label class="block text-xs font-medium text-fg-muted">{{
                      t('settings.clientIconUrlOrEmoji')
                    }}</label>
                    <input
                      v-model="iconInputValue"
                      :placeholder="iconPlaceholder"
                      class="block w-full px-3 py-2 rounded-md border border-line bg-inset text-fg font-mono focus:border-line-strong focus-visible:ring-1 focus-visible:ring-line-strong sm:text-xs"
                      type="text"
                    />
                  </div>
                </div>
              </div>
            </div>

            <div class="md:col-span-7 lg:col-span-8 flex flex-col gap-5">
              <slot :editing-item="editingItem as TItem" :is-new="isNew" name="form" />
            </div>
          </div>
        </DialogBody>
        <DialogFooter>
          <div class="flex justify-end gap-2">
            <Button size="sm" type="button" variant="secondary" @click="showEditModal = false">
              {{ t('actions.cancel') }}
            </Button>
            <Button :disabled="saving" size="sm" type="button" variant="primary" @click="handleSave">
              {{ saving ? t('settings.saving') : t('actions.save') }}
            </Button>
          </div>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  </div>
</template>

<script lang="ts" setup>
import { computed, defineAsyncComponent, nextTick, onMounted, onUnmounted, ref } from 'vue';
import type { ProfileConfig } from '@/core/types.js';
import { Loader2, Plus, Search, X } from '@lucide/vue';
import ProfileCard from '@/components/profiles/ProfileCard.vue';
import BulkOperations from '@/components/nodes/ManualNodePanel/BulkOperations.vue';
import MoreActionsMenu from '@/components/shared/MoreActionsMenu.vue';
import PanelPagination from '@/components/shared/PanelPagination.vue';
import SortingBanner from '@/components/shared/SortingBanner.vue';
import TagFilterBar from '@/components/shared/TagFilterBar.vue';
import EmptyState from '@/components/ui/EmptyState.vue';
import { useLazyModals } from '@/composables/useLazyModal.js';
import { scheduleIdlePrefetch } from '@/utils/prefetch.js';
import { DEFAULT_LIST_PAGE_SIZE } from '@/constants/pagination.js';
import { useI18n } from '@/i18n/index.js';
import { type ResourceRenameUpdate, useDataStore } from '@/stores/useDataStore.js';
import { useToastStore } from '@/stores/useToastStore.js';
import type { ResourceScope } from '@/composables/common/batch-rename-core.js';
import { collectTags, normalizeActiveTagFilters, toggleTagFilterValue } from '@/utils/tags.js';
import { scrollToPaginationStart } from '@/utils/scroll.js';

const loadResourceBatchRenameModal = () => import('@/components/modals/ResourceBatchRenameModal.vue');
const loadResourceExportModal = () => import('@/components/modals/ResourceExportModal.vue');

const ResourceBatchRenameModal = defineAsyncComponent(loadResourceBatchRenameModal);
const ResourceExportModal = defineAsyncComponent(loadResourceExportModal);
const draggable = defineAsyncComponent(() => import('vuedraggable'));

const { t } = useI18n();
const dataStore = useDataStore();
const { showToast } = useToastStore();

const handleRefreshData = async () => {
  const ok = await dataStore.fetchData(true);
  if (ok) {
    showToast(t('store.dataRefreshed'), 'success');
  }
};

const props = withDefaults(
  defineProps<{
    profiles?: ProfileConfig[];
    filteredProfiles?: ProfileConfig[];
    paginatedProfiles?: ProfileConfig[];
    tags?: string[];
    activeTagFilters?: string[];
    currentPage?: number;
    totalPages?: number;
    itemsPerPage?: number;
    isSorting?: boolean;
    searchable?: boolean;
    searchQuery?: string;
    filteredCount?: number;
    highlightedProfileId?: string;
  }>(),
  {
    profiles: () => [],
    filteredProfiles: undefined,
    paginatedProfiles: () => [],
    tags: undefined,
    activeTagFilters: undefined,
    currentPage: undefined,
    totalPages: undefined,
    itemsPerPage: DEFAULT_LIST_PAGE_SIZE,
    isSorting: false,
    searchable: false,
    searchQuery: '',
    filteredCount: undefined,
    highlightedProfileId: '',
  },
);

const emit = defineEmits<{
  add: [];
  edit: [profileId: string];
  delete: [profileId: string];
  deleteAll: [];
  toggle: [profile: ProfileConfig];
  openCopy: [profileId: string];
  manageShares: [profileId: string];
  preview: [profileId: string];
  simulate: [profileId: string];
  reorder: [profiles: ProfileConfig[]];
  changePage: [page: number];
  viewLogs: [profileId: string];
  qrcode: [profileId: string];
  'toggle-sort': [];
  updateSearch: [query: string];
  'set-tag-filters': [filters: string[]];
  'manage-tags': [];
  'open-batch-tag-modal': [ids: string[]];
  'batch-rename-profiles': [updates: ResourceRenameUpdate[]];
  'batch-delete-profiles': [ids: string[]];
  'update:itemsPerPage': [itemsPerPage: number];
}>();

const isSelectionMode = ref(false);
const selectedProfileIds = ref(new Set<string>());

const toggleSelectionMode = () => {
  isSelectionMode.value = !isSelectionMode.value;
  selectedProfileIds.value.clear();
};

const toggleProfileSelection = (profileId: string) => {
  if (selectedProfileIds.value.has(profileId)) {
    selectedProfileIds.value.delete(profileId);
  } else {
    selectedProfileIds.value.add(profileId);
  }
};

const selectedCount = computed(() => selectedProfileIds.value.size);

const handleBatchTag = () => {
  if (selectedProfileIds.value.size === 0) return;
  emit('open-batch-tag-modal', Array.from(selectedProfileIds.value));
};

const handleBatchDelete = () => {
  if (selectedProfileIds.value.size === 0) return;
  emit('batch-delete-profiles', Array.from(selectedProfileIds.value));
  selectedProfileIds.value.clear();
  isSelectionMode.value = false;
};

const showBatchRenameModal = ref(false);
const batchRenameInitialScope = ref<ResourceScope>('selected');
const showExportModal = ref(false);
const exportInitialScope = ref<ResourceScope>('selected');
const lazyModals = useLazyModals({
  batchRename: showBatchRenameModal,
  export: showExportModal,
});

let cancelModalPrefetch: () => void = () => {};
onMounted(() => {
  cancelModalPrefetch = scheduleIdlePrefetch([loadResourceBatchRenameModal, loadResourceExportModal]);
});
onUnmounted(() => {
  cancelModalPrefetch();
});

const hasActiveFilters = computed(
  () => Boolean(String(props.searchQuery || '').trim()) || currentTagFilters.value.length > 0,
);

const effectiveFilteredProfiles = computed(() =>
  Array.isArray(props.filteredProfiles) ? props.filteredProfiles : props.profiles,
);

const profileToken = computed(() => (dataStore.settings?.profileToken || '').trim() || 'sub');

const resolveInitialModalScope = (preferredScope?: ResourceScope): ResourceScope => {
  if (preferredScope) return preferredScope;
  if (selectedProfileIds.value.size > 0) return 'selected';
  if (hasActiveFilters.value) return 'filtered';
  return 'all';
};

const openBatchRenameModal = (preferredScope?: ResourceScope) => {
  batchRenameInitialScope.value = resolveInitialModalScope(preferredScope);
  showBatchRenameModal.value = true;
};

const openExportModal = (preferredScope?: ResourceScope) => {
  exportInitialScope.value = resolveInitialModalScope(preferredScope);
  showExportModal.value = true;
};

const handleConfirmBatchRename = (updates: ResourceRenameUpdate[]) => {
  emit('batch-rename-profiles', updates);
  showBatchRenameModal.value = false;
};

const searchModel = computed({
  get: () => props.searchQuery,
  set: (value: string) => emit('updateSearch', value),
});

const localTagFilters = ref<string[]>([]);
const currentTagFilters = computed(() =>
  props.activeTagFilters !== undefined ? normalizeActiveTagFilters(props.activeTagFilters) : localTagFilters.value,
);

const availableTags = computed(() => (Array.isArray(props.tags) ? props.tags : collectTags(props.profiles)));

const setTagFilters = (filters: unknown) => {
  const next = normalizeActiveTagFilters(filters);
  localTagFilters.value = next;
  emit('set-tag-filters', next);
};

const toggleTag = (tag: string) => {
  setTagFilters(toggleTagFilterValue(currentTagFilters.value, tag));
};

const visibleCount = computed(() => props.filteredCount ?? props.profiles.length);

const displayProfiles = computed(() => {
  if (props.isSorting) {
    return props.profiles || [];
  }

  if (props.paginatedProfiles && props.paginatedProfiles.length > 0) {
    return props.paginatedProfiles;
  }

  if (props.totalPages !== undefined) {
    return props.paginatedProfiles || [];
  }
  return props.profiles || [];
});

const isAllSelected = computed(() => {
  if (displayProfiles.value.length === 0) return false;
  return displayProfiles.value.every((profile) => selectedProfileIds.value.has(profile.id));
});

const toggleSelectAll = () => {
  if (isAllSelected.value) {
    displayProfiles.value.forEach((profile) => selectedProfileIds.value.delete(profile.id));
  } else {
    displayProfiles.value.forEach((profile) => selectedProfileIds.value.add(profile.id));
  }
};

const listStartRef = ref<HTMLElement | null>(null);

const handleEdit = (profileId: string) => emit('edit', profileId);
const handleDelete = (profileId: string) => emit('delete', profileId);
const handleToggle = (profile: ProfileConfig) => emit('toggle', profile);
const handleOpenCopy = (profileId: string) => emit('openCopy', profileId);
const handlePreview = (profileId: string) => emit('preview', profileId);
const handleAdd = () => emit('add');
const handleChangePage = (page: number) => {
  if (page === props.currentPage) return;
  emit('changePage', page);
  nextTick(() => {
    scrollToPaginationStart(listStartRef.value);
  });
};
const handleDeleteAll = () => emit('deleteAll');
const handleToggleSort = () => emit('toggle-sort');
const handleQRCode = (profileId: string) => emit('qrcode', profileId);

const draggableProfiles = computed({
  get: () => [...(props.profiles || [])],
  set: (val: ProfileConfig[]) => emit('reorder', val),
});
</script>

<template>
  <div>
    <div class="list-item-animation mb-4" style="--delay-index: 0">
      <div class="min-w-0 rounded-md border border-line bg-surface card-shadow p-4">
        <div class="flex min-w-0 flex-col gap-4 lg:flex-row lg:items-center lg:justify-between">
          <div class="min-w-0 flex-1">
            <div class="flex items-center gap-3 shrink-0">
              <h2 class="text-lg font-semibold text-fg">
                {{ t('profiles.title') }}
              </h2>
              <span
                class="rounded-md border border-line bg-transparent px-2 py-0.5 text-xs font-mono font-medium text-fg-muted"
                >{{ profiles.length }}</span
              >
            </div>
            <p :title="t('profiles.subtitle')" class="mt-1 truncate text-xs text-fg-muted">
              {{ t('profiles.subtitle') }}
            </p>
          </div>
          <div class="flex items-center justify-end gap-2 sm:w-auto shrink-0">
            <button
              class="inline-flex h-8 px-3 items-center justify-center gap-1.5 whitespace-nowrap shrink-0 rounded-md border border-transparent bg-accent text-xs font-semibold text-accent-fg transition-opacity hover:opacity-90 shadow-none cursor-pointer"
              @click="handleAdd"
            >
              <Plus class="h-3.5 w-3.5 shrink-0" stroke-width="2" />
              {{ t('actions.add') }}
            </button>
            <MoreActionsMenu :teleport-to-body="true" menu-width-class="w-44">
              <template #menu="{ close }">
                <button
                  :class="isSelectionMode ? 'font-semibold' : ''"
                  class="more-menu-item"
                  data-testid="profile-bulk-actions-toggle"
                  type="button"
                  @click="
                    toggleSelectionMode();
                    close();
                  "
                >
                  {{ isSelectionMode ? t('actions.exitBatch') : t('actions.bulkActions') }}
                </button>
                <button
                  :disabled="profiles.length === 0"
                  class="more-menu-item"
                  data-testid="export-profiles-btn"
                  type="button"
                  @click="
                    openExportModal();
                    close();
                  "
                >
                  {{ t('resourceExport.profileTitle') }}
                </button>
                <button
                  :disabled="profiles.length === 0"
                  class="more-menu-item"
                  data-testid="batch-rename-profiles-btn"
                  type="button"
                  @click="
                    openBatchRenameModal();
                    close();
                  "
                >
                  {{ t('actions.batchRename') }}
                </button>
                <div class="more-menu-separator"></div>
                <button
                  class="more-menu-item"
                  @click="
                    handleToggleSort();
                    close();
                  "
                >
                  {{ isSorting ? t('actions.finishSort') : t('actions.manualSort') }}
                </button>
                <button
                  v-if="availableTags.length > 0"
                  class="more-menu-item"
                  data-testid="manage-profile-tags"
                  type="button"
                  @click="
                    emit('manage-tags');
                    close();
                  "
                >
                  {{ t('actions.manageTags') }}
                </button>
                <button
                  :disabled="dataStore.isRefreshing"
                  class="more-menu-item"
                  data-testid="sync-profiles-btn"
                  type="button"
                  @click="
                    handleRefreshData();
                    close();
                  "
                >
                  {{ t('actions.syncData') }}
                </button>
                <div class="more-menu-separator"></div>
                <button
                  class="more-menu-item more-menu-item-destructive"
                  @click="
                    handleDeleteAll();
                    close();
                  "
                >
                  {{ t('actions.clearAll') }}
                </button>
              </template>
            </MoreActionsMenu>
          </div>
        </div>
        <div v-if="searchable" class="relative mt-4">
          <Search
            aria-hidden="true"
            class="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-fg-subtle"
          />
          <input
            v-model="searchModel"
            :aria-label="t('profiles.searchPlaceholder')"
            :disabled="isSorting"
            :placeholder="t('profiles.listSearchPlaceholder')"
            class="w-full rounded-md border border-line bg-transparent py-2 pl-9 pr-24 text-xs text-fg outline-none transition focus:border-line-strong disabled:cursor-not-allowed disabled:opacity-50 placeholder:text-fg-subtle"
            data-testid="profile-search"
            type="text"
          />
          <div v-if="searchQuery" class="absolute right-2.5 top-1/2 flex -translate-y-1/2 items-center gap-1.5">
            <span class="pointer-events-none text-xs font-mono text-fg-muted">
              {{ visibleCount }}/{{ profiles.length }}
            </span>
            <button
              :aria-label="t('actions.clearSearch')"
              class="rounded p-0.5 text-fg-muted transition-colors hover:bg-hover hover:text-fg cursor-pointer"
              type="button"
              @click="searchModel = ''"
            >
              <X class="h-3.5 w-3.5" />
            </button>
          </div>
        </div>

        <div v-if="availableTags.length > 0 || currentTagFilters.length > 0" class="mt-3">
          <TagFilterBar
            :active-filters="currentTagFilters"
            :tags="availableTags"
            test-id-prefix="profile-tag"
            @update:active-filters="setTagFilters"
          />
        </div>
      </div>
    </div>
    <BulkOperations
      :is-all-selected="isAllSelected"
      :is-selection-mode="isSelectionMode"
      :selected-count="selectedCount"
      @exit="
        () => {
          selectedProfileIds.clear();
          isSelectionMode = false;
        }
      "
      @toggle-select-all="toggleSelectAll"
      @batch-tag="handleBatchTag"
      @batch-rename="openBatchRenameModal('selected')"
      @batch-export="openExportModal('selected')"
      @batch-delete="handleBatchDelete"
    />
    <div v-if="profiles.length > 0" ref="listStartRef" :class="{ 'pb-48': isSelectionMode }">
      <SortingBanner
        v-if="isSorting"
        :hint="t('profiles.sortingHint')"
        banner-test-id="profile-sorting-banner"
        button-test-id="profile-finish-sort"
        @finish="handleToggleSort"
      />
      <div v-if="isSorting" class="grid grid-cols-1 md:grid-cols-2 gap-4">
        <draggable
          v-model="draggableProfiles"
          animation="300"
          class="contents"
          ghost-class="opacity-50"
          item-key="id"
          tag="div"
        >
          <template #item="{ element: profile }">
            <div class="cursor-move rounded-md border border-dashed border-sky-500/40 p-0.5">
              <ProfileCard :is-sorting="isSorting" :profile="profile" class="pointer-events-none select-none" />
            </div>
          </template>
        </draggable>
      </div>
      <div v-else class="grid grid-cols-1 md:grid-cols-2 gap-4">
        <div
          v-for="(profile, index) in displayProfiles"
          :key="profile.id"
          :style="{ '--delay-index': index + 1 }"
          class="list-item-animation"
        >
          <ProfileCard
            :is-highlighted="highlightedProfileId === profile.id"
            :is-selected="selectedProfileIds.has(profile.id)"
            :is-selection-mode="isSelectionMode"
            :is-sorting="isSorting"
            :profile="profile"
            @change="handleToggle($event)"
            @delete="handleDelete(profile.id)"
            @edit="handleEdit(profile.id)"
            @preview="handlePreview(profile.id)"
            @simulate="emit('simulate', profile.id)"
            @qrcode="handleQRCode(profile.id)"
            @toggle-select="toggleProfileSelection(profile.id)"
            @view-logs="emit('viewLogs', profile.id)"
            @open-copy="handleOpenCopy(profile.id)"
            @manage-shares="emit('manageShares', profile.id)"
            @filter-tag="toggleTag"
          />
        </div>
      </div>
      <div
        v-if="!isSorting && displayProfiles.length === 0"
        class="rounded-md border border-line bg-surface card-shadow px-6 py-12 text-center"
      >
        <p class="text-sm font-medium text-fg">
          {{ t('profiles.noSearchResults') }}
        </p>
        <div class="mt-3 flex items-center justify-center gap-2">
          <button
            v-if="searchQuery"
            class="inline-flex items-center justify-center rounded-md border border-line-strong bg-elevated-card px-3 py-1.5 text-xs font-medium text-fg transition-colors hover:border-line-strong hover:bg-hover hover:text-fg cursor-pointer"
            type="button"
            @click="searchModel = ''"
          >
            {{ t('actions.clearSearch') }}
          </button>
          <button
            v-if="currentTagFilters.length > 0"
            class="inline-flex items-center justify-center rounded-md border border-line-strong bg-elevated-card px-3 py-1.5 text-xs font-medium text-fg transition-colors hover:border-line-strong hover:bg-hover hover:text-fg cursor-pointer"
            type="button"
            @click="setTagFilters([])"
          >
            {{ t('tags.clearFilter') }}
          </button>
        </div>
      </div>
      <PanelPagination
        v-if="!isSorting && displayProfiles.length > 0"
        :current-page="currentPage"
        :items-per-page="itemsPerPage"
        :show-items-per-page="true"
        :show-total-items="true"
        :total-items="visibleCount"
        :total-pages="totalPages"
        variant="panel"
        @change-page="handleChangePage"
        @update:items-per-page="emit('update:itemsPerPage', $event)"
      />
    </div>
    <div
      v-else-if="dataStore.isLoading"
      class="rounded-md border border-line bg-surface card-shadow px-6 py-12 text-center text-xs text-fg-muted"
      data-testid="profile-panel-initial-loading"
    >
      <Loader2 class="mx-auto mb-2 h-5 w-5 animate-spin text-fg-muted" />
      <span>{{ t('common.loading') }}</span>
    </div>
    <div v-else class="rounded-md border border-line bg-surface card-shadow py-2">
      <EmptyState
        :description="t('profiles.emptyDesc')"
        :primary-action-label="t('profiles.createFirst')"
        :title="t('profiles.empty')"
        :total-count="0"
        icon="folder"
        @primary-action="handleAdd"
        @refresh="dataStore.fetchData(true)"
      />
    </div>

    <ResourceBatchRenameModal
      v-if="lazyModals.batchRename"
      v-model:show="showBatchRenameModal"
      :filtered-items="effectiveFilteredProfiles"
      :has-active-filters="hasActiveFilters"
      :initial-scope="batchRenameInitialScope"
      :items="profiles"
      :selected-ids="selectedProfileIds"
      kind="profile"
      @confirm="handleConfirmBatchRename"
    />

    <ResourceExportModal
      v-if="lazyModals.export"
      v-model:show="showExportModal"
      :filtered-profiles="effectiveFilteredProfiles"
      :has-active-filters="hasActiveFilters"
      :initial-scope="exportInitialScope"
      :profile-token="profileToken"
      :profiles="profiles"
      :selected-ids="selectedProfileIds"
      kind="profile"
    />
  </div>
</template>

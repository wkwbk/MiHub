<script lang="ts" setup>
import { defineAsyncComponent, nextTick, onMounted, onUnmounted, ref, watch } from 'vue';
import type { ProfileConfig } from '@/core/types.js';
import { useRoute } from 'vue-router';
import { useDataStore } from '@/stores/useDataStore.js';
import { useProfiles } from '@/composables/useProfiles.js';
import { useSortingMode } from '@/composables/useSortingMode.js';
import ProfilePanel from '@/components/profiles/ProfilePanel.vue';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { storeToRefs } from 'pinia';
import { type TagBatchMode, useManualNodes } from '@/composables/useManualNodes.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { useI18n } from '@/i18n/index.js';
import { resolveProfileFocus } from '@/utils/dashboard-deeplink.js';
import { getProfileLinkId } from '@/core/domain/profile-link.js';
import { scheduleIdlePrefetch } from '@/utils/prefetch.js';
import { useLazyModals } from '@/composables/useLazyModal.js';

const loadTagManagementModal = () => import('@/components/modals/TagManagementModal.vue');
const loadNodePreviewModal = () => import('@/components/modals/NodePreview/NodePreviewModal.vue');
const loadProfileModal = () => import('@/components/modals/ProfileModal.vue');
const loadLogModal = () => import('@/components/modals/LogModal.vue');
const loadCopyLinkModal = () => import('@/components/modals/CopyLinkModal.vue');
const loadProfileSharesModal = () => import('@/components/modals/ProfileSharesModal.vue');
const loadQRCodeModal = () => import('@/components/modals/QRCodeModal.vue');
const loadSubscriptionSimulateModal = () => import('@/components/modals/SubscriptionSimulateModal.vue');
const loadBatchTagModal = () => import('@/components/modals/BatchTagModal.vue');

const TagManagementModal = defineAsyncComponent(loadTagManagementModal);
const BatchTagModal = defineAsyncComponent(loadBatchTagModal);

const { t } = useI18n();
const route = useRoute();

const dataStore = useDataStore();
const { showToast } = useToastStore();
const isProfileSorting = useSortingMode();

const profilesSectionRef = ref<HTMLDivElement | null>(null);
const showTagManagementModal = ref(false);
const showBatchTagModal = ref(false);
const batchTagIds = ref<string[]>([]);
const showBatchDeleteModal = ref(false);
const batchDeleteIds = ref<string[]>([]);

function applyFocusFromQuery() {
  if (!resolveProfileFocus(route.query?.focus)) return;
  nextTick(() => {
    profilesSectionRef.value?.scrollIntoView({ behavior: 'smooth', block: 'start' });
  });
}

let cancelModalPrefetch = () => {};

onMounted(() => {
  applyFocusFromQuery();
  cancelModalPrefetch = scheduleIdlePrefetch([
    loadProfileModal,
    loadCopyLinkModal,
    loadProfileSharesModal,
    loadQRCodeModal,
    loadSubscriptionSimulateModal,
    loadLogModal,
    loadTagManagementModal,
    loadNodePreviewModal,
    loadBatchTagModal,
  ]);
});

onUnmounted(() => {
  cancelModalPrefetch();
});
watch(() => route.query.focus, applyFocusFromQuery);

const {
  profiles,
  profileTags,
  activeTagFilters,
  setTagFilters,
  renameProfileTag,
  deleteProfileTag,
  reorderProfileTags,
  editingProfile,
  isNewProfile,
  isSavingProfile,
  profileConflict,
  showProfileModal,
  showDeleteProfilesModal,
  handleProfileToggle,
  handleAddProfile,
  handleEditProfile,
  handleSaveProfile,
  reloadProfileFromConflict,
  handleForceSaveProfile,
  handleDeleteProfile,
  handleDeleteAllProfiles,
  batchUpdateProfileTags,
  batchRenameProfiles,
  batchDeleteProfiles,
  reorderProfiles,
  filteredProfiles,
  searchQuery: profileSearchQuery,
  profilesCurrentPage,
  profilesPerPage,
  profilesTotalPages,
  paginatedProfiles,
  changeProfilesPage,
} = useProfiles();

const { subscriptions } = storeToRefs(dataStore);
const { manualNodes } = useManualNodes();

const toggleProfileSorting = () => {
  isProfileSorting.value = !isProfileSorting.value;
};

const handleTagRename = async (oldName: string, newName: string) => {
  const ok = await renameProfileTag(oldName, newName);
  if (ok) {
    showToast(t('tags.tagRenamed', { oldName, newName }), 'success');
  }
};

const handleTagDelete = async (tagName: string) => {
  const ok = await deleteProfileTag(tagName);
  if (ok) {
    showToast(t('tags.tagDeleted', { name: tagName }), 'success');
  }
};

const handleTagReorder = (newOrder: string[]) => {
  reorderProfileTags(newOrder);
};

const handleOpenBatchTagModal = (ids: string[]) => {
  batchTagIds.value = ids;
  showBatchTagModal.value = true;
};

const handleBatchTagConfirm = (payload: { tags: string[]; mode: TagBatchMode }) => {
  batchUpdateProfileTags(batchTagIds.value, payload);
  batchTagIds.value = [];
};

const handleBatchDeleteRequest = (ids: string[]) => {
  if (ids && ids.length > 0) {
    batchDeleteIds.value = ids;
    showBatchDeleteModal.value = true;
  }
};

const confirmBatchDelete = () => {
  batchDeleteProfiles(batchDeleteIds.value);
  batchDeleteIds.value = [];
  showBatchDeleteModal.value = false;
};

const NodePreviewModal = defineAsyncComponent(loadNodePreviewModal);
const showNodePreviewModal = ref(false);
const previewProfileId = ref<string | null>(null);
const previewProfileName = ref('');

const handlePreviewProfile = (profileId: string) => {
  const profile = profiles.value.find((p) => p.id === profileId);
  if (profile) {
    previewProfileId.value = profileId;
    previewProfileName.value = profile.name;
    showNodePreviewModal.value = true;
  }
};

const ProfileModal = defineAsyncComponent(loadProfileModal);
const LogModal = defineAsyncComponent(loadLogModal);
const CopyLinkModal = defineAsyncComponent(loadCopyLinkModal);
const ProfileSharesModal = defineAsyncComponent(loadProfileSharesModal);
const SubscriptionSimulateModal = defineAsyncComponent(loadSubscriptionSimulateModal);

const showLogModal = ref(false);
const logProfileName = ref('');
const logProfileId = ref('');

const showCopyModal = ref(false);
const showCopyModalProfile = ref<ProfileConfig | null>(null);

const showSharesModal = ref(false);
const sharesModalProfile = ref<ProfileConfig | null>(null);

const showSimulateModal = ref(false);
const simulateModalProfile = ref<ProfileConfig | null>(null);

const handleSimulateProfile = (profileId: string) => {
  const profile = profiles.value.find((p) => p.id === profileId);
  if (profile) {
    simulateModalProfile.value = profile;
    showSimulateModal.value = true;
  }
};

const handleOpenCopy = (profileId: string) => {
  const profile = profiles.value.find((p) => p.id === profileId);
  if (profile) {
    showCopyModalProfile.value = profile;
    showCopyModal.value = true;
  }
};

const handleManageShares = (profileId: string) => {
  const profile = profiles.value.find((p) => p.id === profileId);
  if (profile) {
    sharesModalProfile.value = profile;
    showSharesModal.value = true;
  }
};

const handleOpenSharesFromCopyModal = () => {
  const target = showCopyModalProfile.value;
  showCopyModal.value = false;
  if (target) {
    sharesModalProfile.value = target;
    showSharesModal.value = true;
  }
};

const handleOpenShareQRCode = (payload: { title: string; url: string }) => {
  qrCodeTitle.value = payload.title || t('profiles.qrCodeTitle');
  qrCodeUrl.value = payload.url;
  showQRCodeModal.value = true;
};

const handleViewLogs = (profileId: string) => {
  const profile = profiles.value.find((p) => p.id === profileId);
  if (profile) {
    logProfileId.value = profile.id;
    logProfileName.value = profile.name;
    showLogModal.value = true;
  }
};

const QRCodeModal = defineAsyncComponent(loadQRCodeModal);
const showQRCodeModal = ref(false);
const qrCodeUrl = ref('');
const qrCodeTitle = ref('');
const { settings } = storeToRefs(dataStore);

const handleQRCode = (profileId: string) => {
  const profile = profiles.value.find((p) => p.id === profileId);
  if (profile) {
    const token = (settings.value.profileToken || '').trim().replace(/^\/+|\/+$/g, '') || 'sub';
    const baseUrl = window.location.origin;
    const idToUse = getProfileLinkId(profile);
    qrCodeUrl.value = `${baseUrl}/${token}/${idToUse}`;
    qrCodeTitle.value = profile.name || t('profiles.qrCodeTitle');
    showQRCodeModal.value = true;
  }
};

const lazyModals = useLazyModals({
  tagManagement: showTagManagementModal,
  log: showLogModal,
  profile: showProfileModal,
  nodePreview: showNodePreviewModal,
  qr: showQRCodeModal,
  batchTag: showBatchTagModal,
  copyLink: () => showCopyModal.value && Boolean(showCopyModalProfile.value),
  profileShares: () => showSharesModal.value && Boolean(sharesModalProfile.value),
  simulate: () => showSimulateModal.value && Boolean(simulateModalProfile.value),
});
</script>

<template>
  <div class="w-full">
    <div ref="profilesSectionRef" data-testid="profiles-section">
      <ProfilePanel
        :active-tag-filters="activeTagFilters"
        :current-page="profilesCurrentPage"
        :filtered-count="filteredProfiles.length"
        :filtered-profiles="filteredProfiles"
        :is-sorting="isProfileSorting"
        :items-per-page="profilesPerPage"
        :paginated-profiles="paginatedProfiles"
        :profiles="profiles"
        :search-query="profileSearchQuery"
        :tags="profileTags"
        :total-pages="profilesTotalPages"
        searchable
        @add="handleAddProfile"
        @delete="handleDeleteProfile"
        @deleteAll="showDeleteProfilesModal = true"
        @edit="handleEditProfile"
        @manageShares="handleManageShares"
        @openCopy="handleOpenCopy"
        @preview="handlePreviewProfile"
        @simulate="handleSimulateProfile"
        @qrcode="handleQRCode"
        @reorder="reorderProfiles"
        @toggle="handleProfileToggle"
        @viewLogs="handleViewLogs"
        @toggle-sort="toggleProfileSorting"
        @change-page="changeProfilesPage"
        @update:items-per-page="(val) => (profilesPerPage = val)"
        @update-search="profileSearchQuery = $event"
        @set-tag-filters="setTagFilters"
        @manage-tags="showTagManagementModal = true"
        @open-batch-tag-modal="handleOpenBatchTagModal"
        @batch-rename-profiles="batchRenameProfiles"
        @batch-delete-profiles="handleBatchDeleteRequest"
      />
    </div>

    <BatchTagModal
      v-if="lazyModals.batchTag"
      v-model:show="showBatchTagModal"
      :tags="profileTags"
      @confirm="handleBatchTagConfirm"
    />

    <Dialog v-model:open="showBatchDeleteModal">
      <DialogContent :aria-describedby="undefined" size="sm">
        <DialogHeader>
          <DialogTitle class="text-lg font-bold text-red-500">
            {{ t('profiles.batchDeleteConfirmTitle') }}
          </DialogTitle>
        </DialogHeader>
        <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
          <p class="text-sm text-fg-muted">
            {{ t('profiles.batchDeleteConfirmBody', { count: batchDeleteIds.length }) }}
          </p>
        </div>
        <DialogFooter>
          <Button type="button" variant="secondary" @click="showBatchDeleteModal = false">
            {{ t('actions.cancel') }}
          </Button>
          <Button
            type="button"
            variant="primary"
            @click="
              async () => {
                await confirmBatchDelete();
                showBatchDeleteModal = false;
              }
            "
          >
            {{ t('actions.confirm') }}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>

    <TagManagementModal
      v-if="lazyModals.tagManagement"
      v-model:show="showTagManagementModal"
      :tags="profileTags"
      @delete="handleTagDelete"
      @rename="handleTagRename"
      @reorder="handleTagReorder"
    />

    <LogModal
      v-if="lazyModals.log"
      :filter-profile-id="logProfileId"
      :filter-profile-name="logProfileName"
      :show="showLogModal"
      @update:show="showLogModal = $event"
    />

    <ProfileModal
      v-if="lazyModals.profile"
      v-model:show="showProfileModal"
      :all-manual-nodes="manualNodes"
      :all-subscriptions="subscriptions"
      :conflict="profileConflict"
      :is-new="isNewProfile"
      :is-saving="isSavingProfile"
      :profile="editingProfile"
      @save="handleSaveProfile"
      @force-save-conflict="handleForceSaveProfile"
      @reload-conflict="reloadProfileFromConflict"
    />

    <Dialog v-model:open="showDeleteProfilesModal">
      <DialogContent :aria-describedby="undefined" size="sm">
        <DialogHeader>
          <DialogTitle class="text-lg font-bold text-red-500">
            {{ t('profiles.deleteAllConfirmTitle') }}
          </DialogTitle>
        </DialogHeader>
        <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
          <p class="text-sm text-fg-subtle">
            {{ t('profiles.deleteAllConfirmBody') }}
          </p>
        </div>
        <DialogFooter>
          <Button type="button" variant="secondary" @click="showDeleteProfilesModal = false">
            {{ t('actions.cancel') }}
          </Button>
          <Button
            type="button"
            variant="primary"
            @click="
              async () => {
                await handleDeleteAllProfiles();
                showDeleteProfilesModal = false;
              }
            "
          >
            {{ t('actions.confirm') }}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>

    <NodePreviewModal
      v-if="lazyModals.nodePreview"
      :profile-id="previewProfileId"
      :profile-name="previewProfileName"
      :show="showNodePreviewModal"
      :subscription-id="null"
      :subscription-name="''"
      :subscription-url="''"
      @update:show="showNodePreviewModal = $event"
    />

    <QRCodeModal
      v-if="lazyModals.qr"
      v-model:show="showQRCodeModal"
      :subscription="true"
      :title="qrCodeTitle"
      :url="qrCodeUrl"
    />

    <CopyLinkModal
      v-if="lazyModals.copyLink && showCopyModalProfile"
      v-model:show="showCopyModal"
      :profile="showCopyModalProfile"
      :token="settings?.profileToken"
      @open-shares="handleOpenSharesFromCopyModal"
    />

    <ProfileSharesModal
      v-if="lazyModals.profileShares && sharesModalProfile"
      v-model:show="showSharesModal"
      :profile="sharesModalProfile"
      :profile-token="settings?.profileToken"
      @open-qrcode="handleOpenShareQRCode"
    />

    <SubscriptionSimulateModal
      v-if="lazyModals.simulate"
      v-model:show="showSimulateModal"
      :profile="simulateModalProfile"
    />
  </div>
</template>

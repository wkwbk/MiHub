import { computed, ref } from 'vue';
import { storeToRefs } from 'pinia';
import type { MutationResult, ResourceRenameUpdate } from '@/stores/data-store/types.js';
import { useDataStore } from '@/stores/useDataStore.js';
import { useToastStore } from '@/stores/useToastStore.js';
import type { ProfileSelfHostedSource } from '@/core/types.js';
import type { StoreProfileConfig } from '@/queries/useAppDataQueries.js';
import { useResourceTags } from '@/composables/useResourceTags.js';
import { type RecordConflictState, useRecordConflict } from '@/composables/useRecordConflict.js';
import { generateProfileId } from '@/core/utils/id.js';
import { normalizeOptionalListenOverride, parseOptionalInteger } from '@/core/domain/multi-socks.js';
import { useListPagination } from '@/composables/useListPagination.js';
import { getItemTags, matchesTagFilter, normalizeTagList } from '@/utils/tags.js';
import { confirmAction } from '@/composables/useConfirm.js';
import { t } from '@/i18n/index.js';

export interface EditableProfile {
  id?: string;
  name?: string;
  description?: string;
  enabled?: boolean;
  subscriptions?: StoreProfileConfig['subscriptions'];
  manualNodes?: string[];
  subProfiles?: string[];
  selfHostedSource?: ProfileSelfHostedSource | null;
  userCount?: number;
  selfHostedNodeCount?: number;
  tags?: string[];
  transformMode?: StoreProfileConfig['transformMode'] | null;
  smartPreset?: StoreProfileConfig['smartPreset'] | null;
  customVisualRules?: StoreProfileConfig['customVisualRules'] | null;
  templateConfig?: string | null;
  enableUdp?: boolean | null;
  skipCertVerify?: boolean | null;
  enableRelay?: boolean | null;
  target?: string;
  prefixSettings?: {
    enableManualNodes?: boolean | null;
    enableSubscriptions?: boolean | null;
    manualNodePrefix?: string;
    subscriptionPrefix?: string;
    prependTagName?: boolean | null;
    [key: string]: unknown;
  };
  operators?: StoreProfileConfig['operators'];
  multiSocksEnabled?: boolean | null;
  multiSocksLite?: boolean | null;
  multiSocksStartPort?: number | string | null;
  multiSocksListen?: '' | '127.0.0.1' | '0.0.0.0' | null;
  multiSocksUsername?: string;
  multiSocksPassword?: string;
  multiSocksMaxPorts?: number | string | null;
  sortIndex?: number;
  configVersion?: number;
  createdAt?: string | null;
  updatedAt?: string | null;

  [key: string]: unknown;
}

export type ProfileConflictState = RecordConflictState<StoreProfileConfig>;

export function useProfiles() {
  const { showToast } = useToastStore();
  const dataStore = useDataStore();
  const { profiles } = storeToRefs(dataStore);

  const isNewProfile = ref(false);
  const editingProfile = ref<EditableProfile | null>(null);
  const showProfileModal = ref(false);
  const showDeleteProfilesModal = ref(false);

  const {
    conflictState: profileConflict,
    clearConflict: clearProfileConflict,
    handleConflict: handleProfileConflict,
    consumeConflictRecord: consumeProfileConflictRecord,
  } = useRecordConflict<StoreProfileConfig>({
    showModal: showProfileModal,
    syncFromServer: (record) => dataStore.syncProfileFromServer(record),
  });

  const searchQuery = ref('');
  const {
    activeTagFilters,
    tags: profileTags,
    setTagFilters,
    toggleTagFilter,
    renameTag: renameProfileTag,
    deleteTag: deleteProfileTag,
    reorderTags: reorderProfileTags,
    batchUpdateTags: batchUpdateProfileTags,
  } = useResourceTags({
    items: profiles,
    tagOrderKey: 'profileTagOrder',
    batchUpdateTagsRecord: (updates) => dataStore.batchUpdateProfileTagsRecord(updates),
    batchTagsUpdatedKey: 'profiles.batchTagsUpdated',
  });

  const filteredProfiles = computed<StoreProfileConfig[]>(() => {
    const tagMatched = profiles.value.filter((profile) => matchesTagFilter(profile, activeTagFilters.value));

    const query = searchQuery.value.trim().toLowerCase();
    if (!query) return tagMatched;

    return tagMatched.filter((profile) =>
      [profile.name, profile.description, ...getItemTags(profile)].some((value) =>
        String(value || '')
          .toLowerCase()
          .includes(query),
      ),
    );
  });

  const {
    currentPage: profilesCurrentPage,
    itemsPerPage: profilesPerPage,
    totalPages: profilesTotalPages,
    paginatedItems: paginatedProfiles,
    changePage: changeProfilesPage,
  } = useListPagination(filteredProfiles, {
    storageKey: 'profilesPPS',
    resetDeps: [searchQuery, activeTagFilters],
  });

  const isSavingProfile = ref(false);

  const handleProfileToggle = async (updatedProfile: Partial<StoreProfileConfig> & { id: string }): Promise<void> => {
    const patch: Partial<StoreProfileConfig> = {
      enabled: Boolean(updatedProfile.enabled),
    };
    await dataStore.patchProfile(updatedProfile.id, patch);
  };

  const handleAddProfile = (): void => {
    clearProfileConflict();
    isNewProfile.value = true;
    editingProfile.value = {
      name: '',
      enabled: true,
      subscriptions: [],
      manualNodes: [],
      tags: [],
      transformMode: undefined,
      smartPreset: undefined,
      templateConfig: '',
      enableUdp: undefined,
      skipCertVerify: undefined,
      enableRelay: undefined,
      operators: [],
    };
    showProfileModal.value = true;
  };

  const cloneProfileForEdit = (profile: StoreProfileConfig): EditableProfile => {
    const cloned = JSON.parse(JSON.stringify(profile)) as EditableProfile;
    cloned.tags = getItemTags(cloned);
    if (!Array.isArray(cloned.operators)) {
      cloned.operators = [];
    }
    return cloned;
  };

  const handleEditProfile = (profileId: string): void => {
    const profile = profiles.value.find((p) => p.id === profileId);
    if (profile) {
      clearProfileConflict();
      isNewProfile.value = false;
      editingProfile.value = cloneProfileForEdit(profile);
      showProfileModal.value = true;
    }
  };

  const handleSaveProfile = async (
    profileData: EditableProfile | null | undefined,
    options: { force?: boolean } = {},
  ): Promise<boolean> => {
    if (isSavingProfile.value) return false;

    if (!profileData || !profileData.name) {
      showToast(t('profiles.nameRequired'), 'error');
      return false;
    }
    const existingProfile = profileData.id ? profiles.value.find((p) => p.id === profileData.id) : null;
    const expectedConfigVersion = Math.max(1, Number(profileData.configVersion ?? existingProfile?.configVersion) || 1);

    const normalizedProfile = {
      ...(profileData as Partial<StoreProfileConfig>),
      tags: normalizeTagList(profileData.tags),
      prefixSettings: profileData.prefixSettings as StoreProfileConfig['prefixSettings'],
      multiSocksStartPort:
        profileData.multiSocksStartPort === undefined
          ? undefined
          : parseOptionalInteger(profileData.multiSocksStartPort),
      multiSocksMaxPorts:
        profileData.multiSocksMaxPorts === undefined ? undefined : parseOptionalInteger(profileData.multiSocksMaxPorts),
      multiSocksListen:
        profileData.multiSocksListen === undefined
          ? undefined
          : normalizeOptionalListenOverride(profileData.multiSocksListen),
    } as StoreProfileConfig;

    const editableFields: Partial<StoreProfileConfig> = { ...normalizedProfile };

    isSavingProfile.value = true;
    try {
      let result: MutationResult<StoreProfileConfig>;
      if (isNewProfile.value) {
        result = await dataStore.createProfile({
          ...editableFields,
          id: generateProfileId(),
          subProfiles: normalizedProfile.subProfiles ?? [],
        });
      } else {
        result = await dataStore.updateProfileRecord(
          normalizedProfile.id!,
          editableFields,
          options.force
            ? { force: true }
            : {
                expectedConfigVersion,
                suppressConflictToast: true,
              },
        );
        if (!result.ok && result.conflict) {
          handleProfileConflict(result.conflict, expectedConfigVersion);
          return false;
        }
      }

      if (result.ok) {
        clearProfileConflict();
        showProfileModal.value = false;
        return true;
      }
      return false;
    } finally {
      isSavingProfile.value = false;
    }
  };

  const reloadProfileFromConflict = (): void => {
    const serverCurrent = consumeProfileConflictRecord();
    if (!serverCurrent) return;
    editingProfile.value = cloneProfileForEdit(serverCurrent);
  };

  const handleForceSaveProfile = async (profileData: EditableProfile | null | undefined): Promise<boolean> => {
    return await handleSaveProfile(profileData, { force: true });
  };

  const handleDeleteProfile = async (profileId: string): Promise<void> => {
    const target = profiles.value.find((p) => p.id === profileId);
    const displayName = target?.name?.trim() || profileId;
    const confirmed = await confirmAction({
      title: t('profiles.deleteConfirmTitle'),
      message: t('profiles.deleteConfirmBody', { name: displayName }),
      confirmText: t('actions.delete'),
      variant: 'danger',
    });
    if (!confirmed) return;
    await dataStore.deleteProfileRecord(profileId);
  };

  const batchRenameProfiles = async (
    updates: ResourceRenameUpdate[],
    options: { silent?: boolean } = {},
  ): Promise<MutationResult<StoreProfileConfig[]>> => {
    if (!Array.isArray(updates) || updates.length === 0) {
      return { ok: true, data: [] };
    }
    const res = await dataStore.batchRenameProfilesRecord(updates, options);
    if (res.ok && !options.silent) {
      showToast(t('profiles.batchRenamed', { count: updates.length }), 'success');
    }
    return res;
  };

  const batchDeleteProfiles = async (profileIds: string[]): Promise<void> => {
    if (!profileIds || profileIds.length === 0) return;

    const res = await dataStore.batchDeleteProfilesRecord({ ids: profileIds });
    if (res.ok) {
      showToast(t('profiles.deletedCount', { count: profileIds.length }), 'success');
    }
  };

  const handleDeleteAllProfiles = async (): Promise<void> => {
    const res = await dataStore.batchDeleteProfilesRecord({ all: true });
    if (res.ok) {
      showDeleteProfilesModal.value = false;
    }
  };

  const reorderProfiles = async (newOrder: StoreProfileConfig[]): Promise<void> => {
    if (!Array.isArray(newOrder)) return;
    await dataStore.reorderProfilesRecord(
      newOrder.map((p) => p.id),
      newOrder,
    );
  };

  return {
    profiles,
    profileTags,
    activeTagFilters,
    setTagFilters,
    toggleTagFilter,
    renameProfileTag,
    deleteProfileTag,
    reorderProfileTags,
    filteredProfiles,
    searchQuery,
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
    profilesCurrentPage,
    profilesPerPage,
    profilesTotalPages,
    paginatedProfiles,
    changeProfilesPage,
  };
}

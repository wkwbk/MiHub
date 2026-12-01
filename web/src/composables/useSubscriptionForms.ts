import { getActivePinia } from 'pinia';
import { ref, watch } from 'vue';
import { isValidRemoteSubscriptionUrl } from '@/core/utils/url-validators.js';
import { sanitizeCustomHeaders, sanitizeCustomUserAgent } from '@/core/utils/custom-headers.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { useDataStore, type MutationResult, type RecordConflictBannerModel, type RecordPatchOptions } from '@/stores/useDataStore.js';
import type { StoreResourceItem } from '@/queries/useAppDataQueries.js';
import { applyItemTags, getItemTags } from '@/utils/tags.js';
import { generateSubscriptionId } from '@/core/utils/id.js';
import { appendResourcesToProfiles } from '@/utils/profile-assignment.js';
import { t } from '@/i18n/index.js';

export interface UseSubscriptionFormsOptions {
  addSubscription: (
    sub: StoreResourceItem,
    options?: { skipInitialFetch?: boolean },
  ) => Promise<MutationResult<StoreResourceItem>>;
  updateSubscription: (
    sub: StoreResourceItem,
    options?: RecordPatchOptions & { skipInitialFetch?: boolean },
  ) => Promise<MutationResult<StoreResourceItem>>;
}

export interface SubscriptionConflictState extends RecordConflictBannerModel {
  current?: StoreResourceItem;
}

export type EditableSubscriptionForm = Partial<StoreResourceItem> & {
  name: string;
  url: string;
  enabled: boolean;
  tags: string[];
  skipInitialFetch?: boolean;
  targetProfileIds?: string[];
};

const isDev = import.meta.env.DEV;

export function useSubscriptionForms({ addSubscription, updateSubscription }: UseSubscriptionFormsOptions) {
  const { showToast } = useToastStore();
  const dataStore = getActivePinia() ? useDataStore() : null;
  const showModal = ref(false);
  const isNew = ref(false);
  const isSaving = ref(false);
  const editingSubscription = ref<EditableSubscriptionForm | null>(null);
  const conflictState = ref<SubscriptionConflictState | null>(null);

  watch(showModal, (visible) => {
    if (!visible) {
      conflictState.value = null;
    }
  });

  const openAdd = (): void => {
    conflictState.value = null;
    isNew.value = true;
    editingSubscription.value = {
      name: '',
      url: '',
      enabled: true,
      autoUpdate: true,
      disabledNodes: [],
      exclude: '',
      customUserAgent: '',
      customHeaders: {},
      fetchProxy: '',
      enableNodeCache: false,
      skipInitialFetch: false,
      plusAsSpace: false,
      excludeTraffic: false,
      website: '',
      notes: '',
      tags: [],
      targetProfileIds: [],
    };
    showModal.value = true;
  };

  const openEdit = (sub: StoreResourceItem | null | undefined): void => {
    if (!sub) {
      console.error('UseSubscriptionForms: openEdit called with null/undefined');
      return;
    }
    if (isDev) {
      console.debug('UseSubscriptionForms: openEdit called with', sub);
    }
    conflictState.value = null;
    isNew.value = false;
    try {
      const cloned = JSON.parse(JSON.stringify(sub)) as EditableSubscriptionForm;
      cloned.autoUpdate = cloned.autoUpdate !== false;
      cloned.disabledNodes = Array.isArray(cloned.disabledNodes) ? cloned.disabledNodes : [];
      cloned.customHeaders = sanitizeCustomHeaders(cloned.customHeaders);
      cloned.skipInitialFetch = false;
      cloned.tags = getItemTags(cloned);
      editingSubscription.value = cloned;
      showModal.value = true;
    } catch (e: unknown) {
      console.error('UseSubscriptionForms: Failed to clone subscription', e);
      showToast(t('subscriptions.openEditFailed'), 'error');
    }
  };

  const handleSave = async (options: { force?: boolean } = {}): Promise<boolean> => {
    if (isSaving.value) return false;

    if (!editingSubscription.value || !editingSubscription.value.url) {
      showToast(t('subscriptions.urlRequired'), 'error');
      return false;
    }
    if (!isValidRemoteSubscriptionUrl(editingSubscription.value.url)) {
      showToast(t('subscriptions.invalidUrl'), 'error');
      return false;
    }

    const expectedConfigVersion =
      editingSubscription.value.configVersion !== undefined
        ? Math.max(1, Number(editingSubscription.value.configVersion) || 1)
        : 1;

    // 剥离 sortIndex、运行态字段与版本元数据，避免与并发拖拽重排或刷新互相覆盖
    const {
      sortIndex: _omitSortIndex,
      configVersion: _omitConfigVersion,
      version: _omitVersion,
      createdAt: _omitCreatedAt,
      updatedAt: _omitUpdatedAt,
      isUpdating: _omitUpdating,
      nodeCount: _omitNodeCount,
      lastGoodNodeCount: _omitLastGood,
      userInfo: _omitUserInfo,
      detectedName: _omitDetectedName,
      lastError: _omitLastError,
      lastUpdate: _omitLastUpdate,
      latency: _omitLatency,
      status: _omitStatus,
      latencyMode: _omitLatencyMode,
      lastTestedAt: _omitLastTestedAt,
      skipInitialFetch,
      targetProfileIds,
      ...editableFields
    } = editingSubscription.value;

    const selectedProfileIds = Array.isArray(targetProfileIds)
      ? targetProfileIds.filter((id): id is string => typeof id === 'string' && Boolean(id.trim()))
      : [];

    const payload = applyItemTags(editableFields as EditableSubscriptionForm, editingSubscription.value.tags);
    if (typeof payload.customUserAgent === 'string') {
      payload.customUserAgent = sanitizeCustomUserAgent(payload.customUserAgent);
    }
    if (payload.customHeaders !== undefined) {
      payload.customHeaders = sanitizeCustomHeaders(payload.customHeaders);
    }

    isSaving.value = true;
    try {
      let result: MutationResult<StoreResourceItem>;
      const saveOptions = { skipInitialFetch: Boolean(skipInitialFetch) };
      if (isNew.value) {
        result = await addSubscription({ ...payload, id: generateSubscriptionId() } as StoreResourceItem, saveOptions);
      } else if (payload.id) {
        result = await updateSubscription(
          payload as StoreResourceItem,
          options.force
            ? { force: true, ...saveOptions }
            : {
                expectedConfigVersion,
                suppressConflictToast: true,
                ...saveOptions,
              },
        );
        if (!result.ok && result.conflict) {
          if (result.conflict.current && dataStore) {
            dataStore.syncSubscriptionFromServer(result.conflict.current);
          }
          const serverVer = Math.max(
            expectedConfigVersion + 1,
            Number(result.conflict.current?.configVersion) || expectedConfigVersion + 1,
          );
          conflictState.value = {
            current: result.conflict.current,
            localVersion: expectedConfigVersion,
            serverVersion: serverVer,
            message: result.conflict.message,
          };
          showToast(t('store.recordConflictTitle'), 'warning');
          return false;
        }
      } else {
        return false;
      }

      if (result.ok) {
        const createdId = result.data?.id;
        if (isNew.value && createdId && selectedProfileIds.length > 0 && dataStore) {
          const assignRes = await appendResourcesToProfiles(
            dataStore,
            selectedProfileIds,
            'subscriptions',
            [createdId],
          );
          if (assignRes.failedCount > 0) {
            showToast(t('subscriptions.assignProfilesPartialFailed'), 'warning');
          }
        }
        conflictState.value = null;
        showModal.value = false;
        return true;
      }
      return false;
    } finally {
      isSaving.value = false;
    }
  };

  const reloadFromConflict = (): void => {
    const serverCurrent = conflictState.value?.current;
    if (!serverCurrent) {
      conflictState.value = null;
      return;
    }
    const cloned = JSON.parse(JSON.stringify(serverCurrent)) as EditableSubscriptionForm;
    cloned.autoUpdate = cloned.autoUpdate !== false;
    cloned.disabledNodes = Array.isArray(cloned.disabledNodes) ? cloned.disabledNodes : [];
    cloned.customHeaders = sanitizeCustomHeaders(cloned.customHeaders);
    cloned.skipInitialFetch = false;
    cloned.tags = getItemTags(cloned);
    editingSubscription.value = cloned;
    conflictState.value = null;
    showToast(t('store.reloadedLatestRecord'), 'info');
  };

  const forceSaveFromConflict = async (): Promise<boolean> => {
    return await handleSave({ force: true });
  };

  return {
    showModal,
    isNew,
    isSaving,
    editingSubscription,
    conflictState,
    openAdd,
    openEdit,
    handleSave,
    reloadFromConflict,
    forceSaveFromConflict,
  };
}

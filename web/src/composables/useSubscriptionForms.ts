import { getActivePinia } from 'pinia';
import { ref } from 'vue';
import { isLocalSubscriptionItem, isValidRemoteSubscriptionUrl } from '@/core/utils/url-validators.js';
import { sanitizeCustomHeaders, sanitizeCustomUserAgent } from '@/core/utils/custom-headers.js';
import { useToastStore } from '@/stores/useToastStore.js';
import type { MutationResult, RecordPatchOptions } from '@/stores/data-store/types.js';
import { useDataStore } from '@/stores/useDataStore.js';
import { type RecordConflictState, useRecordConflict } from '@/composables/useRecordConflict.js';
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

export type SubscriptionConflictState = RecordConflictState<StoreResourceItem>;

export type EditableSubscriptionForm = Partial<StoreResourceItem> & {
  name: string;
  url: string;
  sourceType?: 'remote' | 'local';
  content?: string;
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
  const { conflictState, clearConflict, handleConflict, consumeConflictRecord } = useRecordConflict<StoreResourceItem>({
    showModal,
    syncFromServer: (record) => dataStore?.syncSubscriptionFromServer(record),
  });

  const openAdd = (): void => {
    clearConflict();
    isNew.value = true;
    editingSubscription.value = {
      name: '',
      url: '',
      sourceType: 'remote',
      content: '',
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
      clashProxyProvider: false,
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
    clearConflict();
    isNew.value = false;
    try {
      const cloned = JSON.parse(JSON.stringify(sub)) as EditableSubscriptionForm;
      cloned.sourceType = isLocalSubscriptionItem(cloned) ? 'local' : 'remote';
      cloned.content = typeof cloned.content === 'string' ? cloned.content : '';
      cloned.autoUpdate = cloned.sourceType === 'local' ? false : cloned.autoUpdate !== false;
      cloned.clashProxyProvider = cloned.sourceType === 'local' ? false : Boolean(cloned.clashProxyProvider);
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
    if (!editingSubscription.value) return false;

    const isLocal = editingSubscription.value.sourceType === 'local';
    if (isLocal) {
      if (!String(editingSubscription.value.content || '').trim()) {
        showToast(t('subscriptions.localContentRequired'), 'error');
        return false;
      }
    } else {
      if (!editingSubscription.value.url) {
        showToast(t('subscriptions.urlRequired'), 'error');
        return false;
      }
      if (!isValidRemoteSubscriptionUrl(editingSubscription.value.url)) {
        showToast(t('subscriptions.invalidUrl'), 'error');
        return false;
      }
    }

    const expectedConfigVersion =
      editingSubscription.value.configVersion !== undefined
        ? Math.max(1, Number(editingSubscription.value.configVersion) || 1)
        : 1;

    const { skipInitialFetch, targetProfileIds, ...editableFields } = editingSubscription.value;

    const selectedProfileIds = Array.isArray(targetProfileIds)
      ? targetProfileIds.filter((id): id is string => typeof id === 'string' && Boolean(id.trim()))
      : [];

    const payload = applyItemTags(editableFields as EditableSubscriptionForm, editingSubscription.value.tags);
    if (isLocal) {
      payload.sourceType = 'local';
      payload.url = '';
      payload.autoUpdate = false;
      payload.clashProxyProvider = false;
      payload.content = String(editingSubscription.value.content || '');
    } else {
      payload.sourceType = 'remote';
      payload.clashProxyProvider = Boolean(editingSubscription.value.clashProxyProvider);
      if (typeof payload.customUserAgent === 'string') {
        payload.customUserAgent = sanitizeCustomUserAgent(payload.customUserAgent);
      }
      if (payload.customHeaders !== undefined) {
        payload.customHeaders = sanitizeCustomHeaders(payload.customHeaders);
      }
    }

    isSaving.value = true;
    try {
      let result: MutationResult<StoreResourceItem>;
      const saveOptions = { skipInitialFetch: isLocal ? true : Boolean(skipInitialFetch) };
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
          handleConflict(result.conflict, expectedConfigVersion);
          return false;
        }
      } else {
        return false;
      }

      if (result.ok) {
        const createdId = result.data?.id;
        if (isNew.value && createdId && selectedProfileIds.length > 0 && dataStore) {
          const assignRes = await appendResourcesToProfiles(dataStore, selectedProfileIds, 'subscriptions', [
            createdId,
          ]);
          if (assignRes.failedCount > 0) {
            showToast(t('subscriptions.assignProfilesPartialFailed'), 'warning');
          }
        }
        clearConflict();
        showModal.value = false;
        return true;
      }
      return false;
    } finally {
      isSaving.value = false;
    }
  };

  const reloadFromConflict = (): void => {
    const serverCurrent = consumeConflictRecord();
    if (!serverCurrent) return;
    const cloned = JSON.parse(JSON.stringify(serverCurrent)) as EditableSubscriptionForm;
    cloned.sourceType = isLocalSubscriptionItem(cloned) ? 'local' : 'remote';
    cloned.autoUpdate = cloned.sourceType === 'local' ? false : cloned.autoUpdate !== false;
    cloned.clashProxyProvider = cloned.sourceType === 'local' ? false : Boolean(cloned.clashProxyProvider);
    cloned.disabledNodes = Array.isArray(cloned.disabledNodes) ? cloned.disabledNodes : [];
    cloned.customHeaders = sanitizeCustomHeaders(cloned.customHeaders);
    cloned.skipInitialFetch = false;
    cloned.tags = getItemTags(cloned);
    editingSubscription.value = cloned;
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

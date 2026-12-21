import { getActivePinia } from 'pinia';
import { ref } from 'vue';
import { useToastStore } from '@/stores/useToastStore.js';
import type { MutationResult, RecordPatchOptions } from '@/stores/data-store/types.js';
import { useDataStore } from '@/stores/useDataStore.js';
import { type RecordConflictState, useRecordConflict } from '@/composables/useRecordConflict.js';
import type { StoreResourceItem } from '@/queries/useAppDataQueries.js';
import { cleanNodeUrl } from '@/core/node/node-cleaner.js';
import { extractNodeName } from '@/core/node/node-name.js';
import { isRawConfigManualNode } from '@/core/utils/url-validators.js';
import { generateNodeId } from '@/core/utils/id.js';
import { getItemTags, normalizeTagList } from '@/utils/tags.js';
import { appendResourcesToProfiles } from '@/utils/profile-assignment.js';
import { t } from '@/i18n/index.js';

export interface UseNodeFormsOptions {
  addNode: (node: StoreResourceItem) => Promise<MutationResult<StoreResourceItem>>;
  updateNode: (node: StoreResourceItem, options?: RecordPatchOptions) => Promise<MutationResult<StoreResourceItem>>;
}

export type NodeConflictState = RecordConflictState<StoreResourceItem>;

const isDev = import.meta.env.DEV;

export function useNodeForms({ addNode, updateNode }: UseNodeFormsOptions) {
  const { showToast } = useToastStore();
  const dataStore = getActivePinia() ? useDataStore() : null;
  const showModal = ref(false);
  const isNew = ref(false);
  const isSaving = ref(false);
  const editingNode = ref<StoreResourceItem | null>(null);
  const { conflictState, clearConflict, handleConflict, consumeConflictRecord } = useRecordConflict<StoreResourceItem>({
    showModal,
    syncFromServer: (record) => dataStore?.syncSubscriptionFromServer(record),
  });

  const openAdd = (): void => {
    clearConflict();
    isNew.value = true;
    editingNode.value = {
      id: generateNodeId(),
      name: '',
      url: '',
      enabled: true,
      tags: [],
      colorTag: null,
      targetProfileIds: [],
    };
    showModal.value = true;
  };

  const openEdit = (node: StoreResourceItem | null | undefined): void => {
    if (!node) {
      console.error('UseNodeForms: openEdit called with null');
      return;
    }
    if (isDev) {
      console.debug('UseNodeForms: openEdit called with', node);
    }
    clearConflict();
    isNew.value = false;
    const cloned = JSON.parse(JSON.stringify(node)) as StoreResourceItem;
    cloned.tags = getItemTags(cloned);
    editingNode.value = cloned;
    showModal.value = true;
  };

  const handleUrlInput = (event: Event): void => {
    if (!editingNode.value) return;
    const target = event.target as HTMLInputElement | null;
    const newUrl = target?.value || '';
    if (newUrl && !editingNode.value.name) {
      editingNode.value.name = extractNodeName(newUrl);
    }
  };

  const handleSave = async (options: { force?: boolean } = {}): Promise<boolean> => {
    if (isSaving.value) return false;

    const isRawNode = isRawConfigManualNode(editingNode.value);
    if (!editingNode.value || (!editingNode.value.url && !isRawNode)) {
      showToast(t('manualNodes.urlRequired'), 'error');
      return false;
    }

    const cleanedUrl = editingNode.value.url ? cleanNodeUrl(editingNode.value.url) : '';
    const normalizedTags = normalizeTagList(editingNode.value.tags);
    editingNode.value.url = cleanedUrl;
    editingNode.value.tags = normalizedTags;

    const expectedConfigVersion =
      editingNode.value.configVersion !== undefined ? Math.max(1, Number(editingNode.value.configVersion) || 1) : 1;

    const { targetProfileIds, ...editableNodeFields } = editingNode.value;

    const selectedProfileIds = Array.isArray(targetProfileIds)
      ? targetProfileIds.filter((id): id is string => typeof id === 'string' && Boolean(id.trim()))
      : [];

    const nodePayload: StoreResourceItem = {
      ...editableNodeFields,
      url: cleanedUrl,
      tags: normalizedTags,
    } as StoreResourceItem;

    isSaving.value = true;
    try {
      let result: MutationResult<StoreResourceItem>;
      if (isNew.value) {
        result = await addNode(nodePayload);
      } else {
        result = await updateNode(
          nodePayload,
          options.force
            ? { force: true }
            : {
                expectedConfigVersion,
                suppressConflictToast: true,
              },
        );
        if (!result.ok && result.conflict) {
          handleConflict(result.conflict, expectedConfigVersion);
          return false;
        }
      }

      if (result.ok) {
        const createdId = result.data?.id || nodePayload.id;
        if (isNew.value && createdId && selectedProfileIds.length > 0 && dataStore) {
          const assignRes = await appendResourcesToProfiles(dataStore, selectedProfileIds, 'manualNodes', [createdId]);
          if (assignRes.failedCount > 0) {
            showToast(t('manualNodes.assignProfilesPartialFailed'), 'warning');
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
    editingNode.value = {
      ...JSON.parse(JSON.stringify(serverCurrent)),
      tags: getItemTags(serverCurrent),
    };
  };

  const forceSaveFromConflict = async (): Promise<boolean> => {
    return await handleSave({ force: true });
  };

  return {
    showModal,
    isNew,
    isSaving,
    editingNode,
    conflictState,
    openAdd,
    openEdit,
    handleUrlInput,
    handleSave,
    reloadFromConflict,
    forceSaveFromConflict,
  };
}

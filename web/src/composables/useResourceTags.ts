import { computed, ref, type Ref } from 'vue';
import { isRecord } from '@/core/utils/guards.js';
import type { MutationResult } from '@/stores/useDataStore.js';
import { useDataStore } from '@/stores/useDataStore.js';
import { useSettingsStore } from '@/stores/useSettingsStore.js';
import { useToastStore } from '@/stores/useToastStore.js';
import {
  collectTags,
  computeBatchUpdatedTags,
  getItemTags,
  normalizeActiveTagFilters,
  normalizeTagList,
  normalizeTagName,
  removeTagFromList,
  renameTagInList,
  toggleTagFilterValue,
} from '@/utils/tags.js';
import { t } from '@/i18n/index.js';

export type TagOrderSettingKey = 'manualNodeTagOrder' | 'subscriptionTagOrder' | 'profileTagOrder';
export type TagBatchMode = 'append' | 'add' | 'replace' | 'remove' | 'clear';

export type TagBatchUpdatePayload =
  | string
  | string[]
  | {
      mode?: TagBatchMode;
      tags?: string | string[];
    };

export interface UseResourceTagsOptions<T extends { id: string; tags?: string[] }> {
  items: Ref<T[]>;
  tagOrderKey: TagOrderSettingKey;
  batchUpdateTagsRecord: (updates: Array<{ id: string; tags: string[] }>) => Promise<MutationResult<T[]>>;
  batchTagsUpdatedKey: string;
}

export function useResourceTags<T extends { id: string; tags?: string[] }>(options: UseResourceTagsOptions<T>) {
  const { items, tagOrderKey, batchUpdateTagsRecord, batchTagsUpdatedKey } = options;
  const { showToast } = useToastStore();
  const dataStore = useDataStore();
  const settingsStore = useSettingsStore();

  const activeTagFilters = ref<string[]>([]);

  const getStoredTagOrder = (): string[] => {
    const raw = settingsStore.config[tagOrderKey];
    return Array.isArray(raw) ? raw : [];
  };

  const persistTagOrder = (nextOrder: string[]): void => {
    settingsStore.updateConfig({ [tagOrderKey]: nextOrder });
    if (typeof dataStore.saveSettings === 'function') {
      dataStore.saveSettings({ [tagOrderKey]: nextOrder }, { silent: true, preferencesOnly: true }).catch(() => {});
    }
  };

  const tags = computed<string[]>(() => collectTags(items.value, getStoredTagOrder()));

  function setTagFilters(filters: unknown): void {
    activeTagFilters.value = normalizeActiveTagFilters(filters);
  }

  function toggleTagFilter(tag: string | null | undefined): void {
    activeTagFilters.value = toggleTagFilterValue(activeTagFilters.value, tag);
  }

  async function renameTag(oldName: string, newName: string): Promise<boolean> {
    const normalizedOld = normalizeTagName(oldName);
    const normalizedNew = normalizeTagName(newName);
    if (!normalizedOld || !normalizedNew || normalizedOld === normalizedNew) {
      return false;
    }

    const updates: Array<{ id: string; tags: string[] }> = [];
    items.value.forEach((item) => {
      const { nextTags, changed } = renameTagInList(getItemTags(item), normalizedOld, normalizedNew);
      if (changed) updates.push({ id: item.id, tags: nextTags });
    });

    if (updates.length > 0) {
      const res = await batchUpdateTagsRecord(updates);
      if (!res.ok) return false;
    }

    const customOrder = getStoredTagOrder();
    if (customOrder.includes(normalizedOld)) {
      persistTagOrder(normalizeTagList(customOrder.map((tag) => (tag === normalizedOld ? normalizedNew : tag))));
    }

    if (activeTagFilters.value.includes(normalizedOld)) {
      activeTagFilters.value = normalizeTagList(
        activeTagFilters.value.map((tag) => (tag === normalizedOld ? normalizedNew : tag)),
      );
    }
    return true;
  }

  async function deleteTag(tagName: string): Promise<boolean> {
    const normalized = normalizeTagName(tagName);
    if (!normalized) return false;

    const updates: Array<{ id: string; tags: string[] }> = [];
    items.value.forEach((item) => {
      const { nextTags, changed } = removeTagFromList(getItemTags(item), normalized);
      if (changed) updates.push({ id: item.id, tags: nextTags });
    });

    if (updates.length > 0) {
      const res = await batchUpdateTagsRecord(updates);
      if (!res.ok) return false;
    }

    const customOrder = getStoredTagOrder();
    const nextOrder = customOrder.filter((tag) => tag !== normalized);
    if (nextOrder.length !== customOrder.length) {
      persistTagOrder(nextOrder);
    }

    if (activeTagFilters.value.includes(normalized)) {
      activeTagFilters.value = activeTagFilters.value.filter((tag) => tag !== normalized);
    }
    return true;
  }

  function reorderTags(newOrder: string[]): void {
    persistTagOrder(normalizeTagList(newOrder));
  }

  async function batchUpdateTags(ids: string[], payload: TagBatchUpdatePayload): Promise<MutationResult<T[]>> {
    if (!ids || ids.length === 0) {
      return { ok: true, data: [] };
    }

    let mode: TagBatchMode = 'replace';
    let inputTags: unknown = payload;
    if (isRecord(payload)) {
      mode = (payload.mode as TagBatchMode | undefined) || 'append';
      inputTags = payload.tags;
    }

    const idsSet = new Set(ids);
    const updates = items.value
      .filter((item) => idsSet.has(item.id))
      .map((item) => {
        const { nextTags, changed } = computeBatchUpdatedTags(getItemTags(item), inputTags, mode);
        return changed ? { id: item.id, tags: nextTags } : null;
      })
      .filter((entry): entry is { id: string; tags: string[] } => entry !== null);

    if (updates.length === 0) {
      return { ok: true, data: [] };
    }

    const res = await batchUpdateTagsRecord(updates);
    if (res.ok) {
      showToast(t(batchTagsUpdatedKey, { count: updates.length }), 'success');
    }
    return res;
  }

  return {
    activeTagFilters,
    tags,
    setTagFilters,
    toggleTagFilter,
    renameTag,
    deleteTag,
    reorderTags,
    batchUpdateTags,
  };
}

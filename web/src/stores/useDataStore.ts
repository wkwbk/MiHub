import { defineStore } from 'pinia';
import { computed, ref, shallowRef, type Ref } from 'vue';
import { isRemoteSubscriptionItem } from '@/core/utils/url-validators.js';
import { isRecord } from '@/core/utils/guards.js';
import type { NodeNetworkRuntime, NodeProbeRuntime } from '@/core/types.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { useSettingsStore } from '@/stores/useSettingsStore.js';
import { api } from '@/lib/http.js';
import { API_ENDPOINTS } from '@/constants/api-endpoints.js';
import { TIMING } from '@/constants/timing.js';
import { QUERY_KEYS, resolvePiniaQueryClient } from '@/lib/query-client.js';
import { runCacheResetHooks } from '@/lib/cache-reset.js';
import { clearRememberedWorkspaceTabs } from '@/utils/workspace-tab-memory.js';
import {
  type AppDataSnapshot,
  type AppSettingsConfig,
  clearAppDataQueryCache,
  fetchAppDataWithQueryClient,
  fetchRuleTemplatesWithQueryClient,
  hydrateAppDataInQueryClient,
  type RawAppDataPayload,
  type RuleTemplateItem,
  type SaveSettingsResponse,
  saveRuleTemplatesWithQueryClient,
  saveSettingsWithQueryClient,
  type StoreProfileConfig,
  type StoreResourceItem,
  syncAppDataSnapshotToCache,
  syncSettingsSnapshotToCache,
} from '@/queries/useAppDataQueries.js';
import {
  pruneInvalidProfileReferences,
  removeManualNodeRefsFromProfiles,
  removeProfileRefsFromProfiles,
  removeSubscriptionRefsFromProfiles,
} from '@/utils/profile-reference-pruner.js';
import { t } from '@/i18n/index.js';
import { extractErrorMessage } from '@/utils/error-handler.js';
import { notifyShortLinkSync } from '@/utils/shortlink-sync.js';
import { normalizeTagList } from '@/utils/tags.js';
import type {
  BatchDeleteResultPayload,
  DeleteRecordPayload,
  EditableResourceKind,
  MutationResult,
  NodeRenameUpdate,
  RecordPatchOptions,
  ResourceEndpointGroup,
  ResourceKind,
  ResourceRenameUpdate,
  SubscriptionRuntimePatch,
} from './data-store/types.js';
import {
  buildPatchRequestBody,
  extractVersionConflict,
  normalizeProfileItem,
  normalizeResourceItem,
  RESOURCE_ENDPOINTS,
  restoreOrderFromBaseline,
  serializeProfilePayload,
  serializeResourcePayload,
  unwrapApiData,
  upsertItemInList,
} from './data-store/serialization.js';

interface CollectionAdapter<T extends { id: string; tags?: string[] }> {
  kind: ResourceKind;
  listRef: Ref<T[]>;
  endpoints: ResourceEndpointGroup;
  normalize: (item: T) => T;
  serialize: (item: Partial<T>, forPatch?: boolean) => Record<string, unknown>;
  findDeleteTarget: (id: string) => { index: number; item: T | null };
  resolveBatchDeleteIds: (payload: { ids?: string[]; all?: boolean }) => string[];
  optimisticRemove: (ids: string[]) => void;
  withTags: (item: T, tags: string[] | undefined) => T;
}

export const useDataStore = defineStore('data', () => {
  const { showToast } = useToastStore();
  const settingsStore = useSettingsStore();

  const subscriptions = shallowRef<StoreResourceItem[]>([]);
  const profiles = shallowRef<StoreProfileConfig[]>([]);
  const ruleTemplates = ref<RuleTemplateItem[]>([]);
  const settings = computed(() => settingsStore.config);

  const isLoading = ref(false);
  const isRefreshing = ref(false);
  const lastUpdated = ref<Date | null>(null);
  const lastFetchedAt = ref(0);
  const manualDirty = ref(false);
  const staleVersion = ref(0);
  const syncedStaleVersion = ref(0);
  const hasDataLoaded = computed(() => !!lastUpdated.value);
  const isStale = computed(() => manualDirty.value || staleVersion.value !== syncedStaleVersion.value);
  let backgroundRefreshPromise: Promise<boolean> | null = null;
  const hasLoadedRuleTemplates = ref(false);
  const isLoadingRuleTemplates = ref(false);
  let ruleTemplatesLoadingCount = 0;
  const pendingMutations = ref(0);
  const isMutating = computed(() => pendingMutations.value > 0);

  // 实例级并发控制状态：按资源键串行排队、保留首次基线快照并在响应乱序/失败时精确收敛
  const mutationChains = new Map<string, Promise<unknown>>();
  const mutationSeq = new Map<string, number>();
  const baselineFieldsByKey = new Map<string, Record<string, unknown>>();
  const baselineOrderByKey = new Map<string, string[]>();
  const inFlightDeletes = new Set<string>();
  const inFlightDeletePromises = new Map<string, Promise<MutationResult<DeleteRecordPayload>>>();

  function enqueueKeyedMutation<T>(key: string, runner: (isLatest: () => boolean) => Promise<T>): Promise<T> {
    const seq = (mutationSeq.get(key) || 0) + 1;
    mutationSeq.set(key, seq);
    const isLatest = () => mutationSeq.get(key) === seq;
    const prev = mutationChains.get(key) ?? Promise.resolve();
    const next = prev.then(
      () => runner(isLatest),
      () => runner(isLatest),
    );
    const settled = next.then(
      () => undefined,
      () => undefined,
    );
    mutationChains.set(key, settled);
    void settled.then(() => {
      if (mutationChains.get(key) === settled && isLatest()) {
        mutationChains.delete(key);
      }
    });
    return next;
  }

  function syncCache(): void {
    syncAppDataSnapshotToCache(resolvePiniaQueryClient(), {
      resources: subscriptions.value,
      profiles: profiles.value,
      config: settingsStore.config,
    });
  }

  function markStale(): void {
    manualDirty.value = true;
  }

  function markDataStale(): void {
    staleVersion.value += 1;
  }

  function invalidateManualNodesCache(): void {
    void resolvePiniaQueryClient().invalidateQueries({ queryKey: QUERY_KEYS.manualNodesRoot, refetchType: 'none' });
  }

  function applyNormalizedSnapshot(
    snapshot: AppDataSnapshot | null | undefined,
    staleVersionAtStart = staleVersion.value,
  ): boolean {
    if (!snapshot) return false;
    subscriptions.value = snapshot.resources;
    profiles.value = snapshot.profiles;
    if (snapshot.ruleTemplates.length > 0) {
      ruleTemplates.value = snapshot.ruleTemplates;
      hasLoadedRuleTemplates.value = true;
    }
    settingsStore.setConfig(snapshot.config);
    lastUpdated.value = new Date();
    lastFetchedAt.value = Date.now();
    manualDirty.value = false;
    syncedStaleVersion.value = staleVersionAtStart;
    invalidateManualNodesCache();
    return true;
  }

  function hydrateFromData(data: RawAppDataPayload | null | undefined): boolean {
    if (!data) return false;
    try {
      const staleVersionAtStart = staleVersion.value;
      const snapshot = hydrateAppDataInQueryClient(resolvePiniaQueryClient(), data, settingsStore.config);
      return applyNormalizedSnapshot(snapshot, staleVersionAtStart);
    } catch (error: unknown) {
      console.error('hydrateFromData failed:', error);
      return false;
    }
  }

  async function fetchData(
    forceRefresh = false,
    options: { silent?: boolean; background?: boolean } = {},
  ): Promise<boolean> {
    if (hasDataLoaded.value && !forceRefresh) return true;
    if (options.silent && isMutating.value) return false;

    const isBackground = Boolean(options.background) || (forceRefresh && hasDataLoaded.value);
    if (isBackground && backgroundRefreshPromise) {
      return await backgroundRefreshPromise;
    }

    const runFetch = async (): Promise<boolean> => {
      const staleVersionAtStart = staleVersion.value;
      if (isBackground) {
        isRefreshing.value = true;
      } else {
        isLoading.value = true;
      }
      try {
        const queryClient = resolvePiniaQueryClient();
        const { data: snapshot, fromCache } = await fetchAppDataWithQueryClient(queryClient, { forceRefresh });
        if (options.silent && isMutating.value) {
          return false;
        }
        applyNormalizedSnapshot(snapshot, staleVersionAtStart);
        if (!fromCache) {
          pruneInvalidReferences();
        }
        return true;
      } catch (error: unknown) {
        const status = (error as { status?: unknown } | null)?.status;
        if (!options.silent && status !== 401) {
          console.error('Failed to fetch data:', error);
          showToast(t('store.fetchDataFailed', { message: extractErrorMessage(error) }), 'error');
        } else {
          console.warn('Background data refresh skipped/failed:', error);
        }
        return false;
      } finally {
        if (isBackground) {
          isRefreshing.value = false;
        } else {
          isLoading.value = false;
        }
      }
    };

    if (isBackground) {
      const promise = runFetch().finally(() => {
        if (backgroundRefreshPromise === promise) {
          backgroundRefreshPromise = null;
        }
      });
      backgroundRefreshPromise = promise;
      return await promise;
    }

    return await runFetch();
  }

  async function refreshIfStale(options: { maxAgeMs?: number; force?: boolean } = {}): Promise<boolean> {
    if (!hasDataLoaded.value || isMutating.value || isLoading.value || isRefreshing.value) {
      return false;
    }
    const maxAge = options.maxAgeMs ?? TIMING.APP_DATA_SWR_MS;
    const ageMs = lastFetchedAt.value > 0 ? Date.now() - lastFetchedAt.value : Infinity;
    if (!options.force && !isStale.value && ageMs < maxAge) {
      return false;
    }
    return await fetchData(true, { silent: true, background: true });
  }

  async function runMutation<T>(
    executor: () => Promise<T>,
    options: { silent?: boolean; suppressConflictToast?: boolean; onRollback?: () => void } = {},
  ): Promise<MutationResult<T>> {
    pendingMutations.value += 1;
    try {
      const data = await executor();
      lastUpdated.value = new Date();
      syncCache();
      return { ok: true, data };
    } catch (error: unknown) {
      if (options.onRollback) {
        options.onRollback();
        syncCache();
      }
      const conflict = extractVersionConflict<T>(error);
      if (conflict) {
        if (!options.silent && !options.suppressConflictToast) {
          showToast(t('store.dataConflict'), 'warning');
        }
        return { ok: false, conflict, error: conflict.message };
      }
      const message = extractErrorMessage(error);
      console.error('[Store] Mutation failed:', error);
      if (!options.silent) {
        showToast(t('store.saveDataFailed', { message }), 'error');
      }
      return { ok: false, error: message };
    } finally {
      pendingMutations.value = Math.max(0, pendingMutations.value - 1);
    }
  }

  function mergeUpdatedProfiles(updatedProfiles: StoreProfileConfig[] | undefined): void {
    if (!Array.isArray(updatedProfiles) || updatedProfiles.length === 0) return;
    const byId = new Map(updatedProfiles.map((profile) => [profile.id, normalizeProfileItem(profile)]));
    profiles.value = profiles.value.map((existing) => byId.get(existing.id) || existing);
  }

  function syncSubscriptionFromServer(item: StoreResourceItem | null | undefined): void {
    if (!item?.id) return;
    subscriptions.value = upsertItemInList(subscriptions.value, normalizeResourceItem(item));
    syncCache();
  }

  function syncProfileFromServer(profile: StoreProfileConfig | null | undefined): void {
    if (!profile?.id) return;
    profiles.value = upsertItemInList(profiles.value, normalizeProfileItem(profile));
    syncCache();
  }

  const SUBSCRIPTION_RUNTIME_KEYS: ReadonlyArray<keyof SubscriptionRuntimePatch> = [
    'nodeCount',
    'lastGoodNodeCount',
    'userInfo',
    'detectedName',
    'lastError',
    'lastUpdate',
    'nodeCacheUpdatedAt',
    'nodeCacheCount',
    'isUpdating',
  ];

  function mergeSubscriptionRuntimeItem(
    current: StoreResourceItem,
    runtimePatch: SubscriptionRuntimePatch,
  ): StoreResourceItem {
    const next: StoreResourceItem = { ...current };
    for (const key of SUBSCRIPTION_RUNTIME_KEYS) {
      if (Object.prototype.hasOwnProperty.call(runtimePatch, key)) {
        (next as Record<string, unknown>)[key] = runtimePatch[key];
      }
    }
    return next;
  }

  function applySubscriptionRuntimeUpdate(id: string, runtimePatch: SubscriptionRuntimePatch): void {
    const index = subscriptions.value.findIndex((s) => s.id === id);
    if (index === -1) return;
    const next = [...subscriptions.value];
    next[index] = mergeSubscriptionRuntimeItem(next[index], runtimePatch);
    subscriptions.value = next;
    syncCache();
  }

  function applySubscriptionRuntimeUpdatesBatch(patches: Record<string, SubscriptionRuntimePatch>): void {
    if (!patches || typeof patches !== 'object') return;
    const keys = Object.keys(patches);
    if (keys.length === 0) return;
    let changed = false;
    const nextList = subscriptions.value.map((item) => {
      const runtimePatch = patches[item.id];
      if (!runtimePatch) return item;
      changed = true;
      return mergeSubscriptionRuntimeItem(item, runtimePatch);
    });
    if (changed) {
      subscriptions.value = nextList;
      syncCache();
    }
  }

  // --- Shared Field/Delete/Reorder Rollback Helpers ---

  function recordFieldBaseline<T extends Record<string, unknown>>(
    key: string,
    currentRecord: T | undefined,
    patch: Record<string, unknown>,
  ): void {
    if (!currentRecord) return;
    const existing = baselineFieldsByKey.get(key) || {};
    for (const patchKey of Object.keys(patch)) {
      if (!Object.prototype.hasOwnProperty.call(existing, patchKey)) {
        existing[patchKey] = currentRecord[patchKey];
      }
    }
    baselineFieldsByKey.set(key, existing);
  }

  function advanceFieldBaseline<T extends Record<string, unknown>>(
    key: string,
    committedPatch: Record<string, unknown>,
    committedRecord: T,
  ): void {
    const existing = baselineFieldsByKey.get(key);
    if (!existing) return;
    for (const patchKey of Object.keys(committedPatch)) {
      existing[patchKey] = Object.prototype.hasOwnProperty.call(committedRecord, patchKey)
        ? committedRecord[patchKey]
        : committedPatch[patchKey];
    }
  }

  function rollbackFieldBaseline<T extends { id: string }>(listRef: Ref<T[]>, id: string, key: string): void {
    const baseline = baselineFieldsByKey.get(key);
    baselineFieldsByKey.delete(key);
    if (!baseline) return;
    const idx = listRef.value.findIndex((entry) => entry.id === id);
    if (idx !== -1) {
      const next = [...listRef.value];
      next[idx] = { ...next[idx], ...baseline };
      listRef.value = next;
    }
  }

  type SavedProfileRefs = Partial<Pick<StoreProfileConfig, 'subscriptions' | 'manualNodes' | 'subProfiles'>>;

  function captureAffectedProfileRefs(): Map<string, SavedProfileRefs> {
    return new Map(
      profiles.value.map((p) => {
        const refs: SavedProfileRefs = {};
        if (Array.isArray(p.subscriptions)) refs.subscriptions = [...p.subscriptions];
        if (Array.isArray(p.manualNodes)) refs.manualNodes = [...p.manualNodes];
        if (Array.isArray(p.subProfiles)) refs.subProfiles = [...p.subProfiles];
        return [p.id, refs];
      }),
    );
  }

  function restoreAffectedProfileRefs(snapshot: Map<string, SavedProfileRefs>): void {
    profiles.value = profiles.value.map((p) => {
      const savedRefs = snapshot.get(p.id);
      return savedRefs ? { ...p, ...savedRefs } : p;
    });
  }

  // --- Collection Adapters & Unified CRUD Helpers (Subscriptions / Nodes / Profiles) ---

  const getResourceAdapter = (kind: EditableResourceKind): CollectionAdapter<StoreResourceItem> => ({
    kind,
    listRef: subscriptions,
    endpoints: RESOURCE_ENDPOINTS[kind],
    normalize: normalizeResourceItem,
    serialize: serializeResourcePayload,
    findDeleteTarget: (id) => {
      const index = subscriptions.value.findIndex((s) => s.id === id);
      return { index, item: index !== -1 ? subscriptions.value[index] : null };
    },
    resolveBatchDeleteIds: (payload) =>
      payload.all
        ? subscriptions.value
            .filter((item) =>
              kind === 'subscription' ? isRemoteSubscriptionItem(item) : !isRemoteSubscriptionItem(item),
            )
            .map((item) => item.id)
        : Array.isArray(payload.ids)
          ? payload.ids
          : [],
    optimisticRemove: (ids) => {
      const idSet = new Set(ids);
      subscriptions.value = subscriptions.value.filter((item) => !idSet.has(item.id));
      (kind === 'subscription' ? removeSubscriptionFromProfiles : removeManualNodeFromProfiles)(ids);
    },
    withTags: (item, tags) => normalizeResourceItem({ ...item, tags: tags ?? [] }),
  });

  const profileAdapter: CollectionAdapter<StoreProfileConfig> = {
    kind: 'profile',
    listRef: profiles,
    endpoints: RESOURCE_ENDPOINTS.profile,
    normalize: normalizeProfileItem,
    serialize: serializeProfilePayload,
    findDeleteTarget: (id) => {
      const index = profiles.value.findIndex((p) => p.id === id);
      return { index, item: index !== -1 ? profiles.value[index] : null };
    },
    resolveBatchDeleteIds: (payload) =>
      payload.all ? profiles.value.map((p) => p.id) : Array.isArray(payload.ids) ? payload.ids : [],
    optimisticRemove: (ids) => ids.forEach((id) => removeProfile(id)),
    withTags: (item, tags) => normalizeProfileItem({ ...item, tags }),
  };

  async function createRecord<T extends { id: string; tags?: string[] }>(
    adapter: CollectionAdapter<T>,
    item: Partial<T>,
    options: { silent?: boolean } = {},
  ): Promise<MutationResult<T>> {
    return await runMutation(async () => {
      const response = await api.post(adapter.endpoints.base, adapter.serialize(item));
      const created = unwrapApiData<T>(response);
      const normalized = adapter.normalize(created);
      adapter.listRef.value = upsertItemInList(adapter.listRef.value, normalized, true);
      if (adapter.kind === 'node') invalidateManualNodesCache();
      return normalized;
    }, options);
  }

  async function createResourcesBatch(
    kind: EditableResourceKind,
    items: Array<Partial<StoreResourceItem>>,
    options: { silent?: boolean } = {},
  ): Promise<MutationResult<StoreResourceItem[]>> {
    if (!Array.isArray(items) || items.length === 0) {
      return { ok: true, data: [] };
    }
    return await runMutation(async () => {
      const endpoint = RESOURCE_ENDPOINTS[kind].batch || RESOURCE_ENDPOINTS[kind].base;
      const response = await api.post(endpoint, {
        items: items.map((entry) => serializeResourcePayload(entry)),
      });
      const createdList = unwrapApiData<StoreResourceItem[]>(response) || [];
      const normalized = createdList.map(normalizeResourceItem);
      const createdIds = new Set(normalized.map((item) => item.id));
      subscriptions.value = [...normalized, ...subscriptions.value.filter((item) => !createdIds.has(item.id))];
      if (kind === 'node') invalidateManualNodesCache();
      return normalized;
    }, options);
  }

  async function patchRecord<T extends { id: string; tags?: string[] }>(
    adapter: CollectionAdapter<T>,
    id: string,
    patch: Partial<T>,
    options: RecordPatchOptions & { optimistic?: boolean } = {},
  ): Promise<MutationResult<T>> {
    const cleanPatch = adapter.serialize(patch, true);
    const body = buildPatchRequestBody(cleanPatch, options);
    const key = `item:${adapter.kind}:${id}`;

    if (options.optimistic) {
      const currentIdx = adapter.listRef.value.findIndex((entry) => entry.id === id);
      if (currentIdx !== -1) {
        const current = adapter.listRef.value[currentIdx];
        recordFieldBaseline(key, current as Record<string, unknown>, cleanPatch);
        const next = [...adapter.listRef.value];
        next[currentIdx] = { ...current, ...cleanPatch } as T;
        adapter.listRef.value = next;
      }
    }

    return await enqueueKeyedMutation(key, async (isLatest) => {
      return await runMutation(
        async () => {
          const endpoint = `${adapter.endpoints.base}/${encodeURIComponent(id)}`;
          const response = await api.patch(endpoint, body);
          notifyShortLinkSync(response, showToast, Boolean(options.silent));
          const updated = unwrapApiData<T>(response);
          const normalized = adapter.normalize(updated);
          const isDeleted = inFlightDeletes.has(key) || !adapter.listRef.value.some((entry) => entry.id === id);
          if (isDeleted) {
            baselineFieldsByKey.delete(key);
            return normalized;
          }
          if (!isLatest()) {
            advanceFieldBaseline(key, cleanPatch, normalized as Record<string, unknown>);
            return normalized;
          }
          if (options.optimistic) {
            baselineFieldsByKey.delete(key);
          }
          adapter.listRef.value = upsertItemInList(adapter.listRef.value, normalized);
          if (adapter.kind === 'node') invalidateManualNodesCache();
          return normalized;
        },
        {
          silent: options.silent,
          suppressConflictToast: options.suppressConflictToast,
          onRollback: () => {
            if (options.optimistic && isLatest()) {
              rollbackFieldBaseline(adapter.listRef, id, key);
            }
          },
        },
      );
    });
  }

  async function deleteRecord<T extends { id: string; tags?: string[] }>(
    adapter: CollectionAdapter<T>,
    id: string,
    options: { silent?: boolean } = {},
  ): Promise<MutationResult<DeleteRecordPayload>> {
    const { index: removedIndex, item: removedItem } = adapter.findDeleteTarget(id);
    const targetId = removedItem?.id ?? id;
    const key = `item:${adapter.kind}:${targetId}`;
    const existingFlight = inFlightDeletePromises.get(key);
    if (existingFlight) return await existingFlight;

    inFlightDeletes.add(key);
    baselineFieldsByKey.delete(key);
    const profileRefsSnapshot = captureAffectedProfileRefs();
    adapter.optimisticRemove([targetId]);

    const promise = enqueueKeyedMutation(key, async () => {
      return await runMutation(
        async () => {
          const endpoint = `${adapter.endpoints.base}/${encodeURIComponent(id)}`;
          const response = await api.del(endpoint);
          notifyShortLinkSync(response, showToast, Boolean(options.silent));
          const result = unwrapApiData<DeleteRecordPayload>(response) || { id: targetId };
          mergeUpdatedProfiles(result.updatedProfiles);
          if (adapter.kind === 'node') invalidateManualNodesCache();
          return result;
        },
        {
          silent: options.silent,
          onRollback: () => {
            if (removedItem && !adapter.listRef.value.some((entry) => entry.id === removedItem.id)) {
              const insertAt = Math.max(0, Math.min(removedIndex, adapter.listRef.value.length));
              const next = [...adapter.listRef.value];
              next.splice(insertAt, 0, removedItem);
              adapter.listRef.value = next;
            }
            restoreAffectedProfileRefs(profileRefsSnapshot);
          },
        },
      );
    }).finally(() => {
      if (inFlightDeletePromises.get(key) === promise) {
        inFlightDeletePromises.delete(key);
      }
      inFlightDeletes.delete(key);
    });

    inFlightDeletePromises.set(key, promise);
    return await promise;
  }

  async function batchDeleteRecords<T extends { id: string; tags?: string[] }>(
    adapter: CollectionAdapter<T>,
    payload: { ids?: string[]; all?: boolean },
    options: { silent?: boolean } = {},
  ): Promise<MutationResult<BatchDeleteResultPayload>> {
    const prevList = [...adapter.listRef.value];
    const profileRefsSnapshot = adapter.kind !== 'profile' ? captureAffectedProfileRefs() : null;
    const targetIds = adapter.resolveBatchDeleteIds(payload);

    if (targetIds.length === 0 && !payload.all) {
      return { ok: true, data: { deletedIds: [], updatedProfiles: [] } };
    }

    const deleteKeys = targetIds.map((targetId) => `item:${adapter.kind}:${targetId}`);
    for (const deleteKey of deleteKeys) {
      inFlightDeletes.add(deleteKey);
      baselineFieldsByKey.delete(deleteKey);
    }

    adapter.optimisticRemove(targetIds);

    try {
      return await runMutation(
        async () => {
          const response = await api.post(adapter.endpoints.batchDelete, payload);
          notifyShortLinkSync(response, showToast, Boolean(options.silent));
          const result = unwrapApiData<BatchDeleteResultPayload>(response) || { deletedIds: targetIds };
          const confirmedDeleted = new Set(result.deletedIds || targetIds);
          adapter.listRef.value = adapter.listRef.value.filter((item) => !confirmedDeleted.has(item.id));
          mergeUpdatedProfiles(result.updatedProfiles);
          if (adapter.kind === 'node') invalidateManualNodesCache();
          return result;
        },
        {
          silent: options.silent,
          onRollback: () => {
            adapter.listRef.value = prevList;
            if (profileRefsSnapshot) {
              restoreAffectedProfileRefs(profileRefsSnapshot);
            }
          },
        },
      );
    } finally {
      for (const deleteKey of deleteKeys) {
        inFlightDeletes.delete(deleteKey);
      }
    }
  }

  async function batchUpdateRecordTags<T extends { id: string; tags?: string[] }>(
    adapter: CollectionAdapter<T>,
    updates: Array<{ id: string; tags: string[] }>,
    options: { silent?: boolean } = {},
  ): Promise<MutationResult<T[]>> {
    if (!Array.isArray(updates) || updates.length === 0) {
      return { ok: true, data: [] };
    }
    const prevTagMap = new Map(adapter.listRef.value.map((item) => [item.id, item.tags]));
    const updateMap = new Map(updates.map((u) => [u.id, normalizeTagList(u.tags)]));

    adapter.listRef.value = adapter.listRef.value.map((item) => {
      const nextTags = updateMap.get(item.id);
      return nextTags ? adapter.withTags(item, nextTags) : item;
    });

    return await runMutation(
      async () => {
        const response = await api.post(adapter.endpoints.batchTags, { updates });
        const updatedList = (unwrapApiData<T[]>(response) || []).map(adapter.normalize);
        const updatedById = new Map(updatedList.map((item) => [item.id, item]));
        adapter.listRef.value = adapter.listRef.value.map((item) => updatedById.get(item.id) || item);
        if (adapter.kind === 'node') invalidateManualNodesCache();
        return updatedList;
      },
      {
        silent: options.silent,
        onRollback: () => {
          adapter.listRef.value = adapter.listRef.value.map((item) =>
            updateMap.has(item.id) ? adapter.withTags(item, prevTagMap.get(item.id)) : item,
          );
        },
      },
    );
  }

  async function batchRenameRecords<T extends { id: string; name?: string; tags?: string[] }, U extends { id: string }>(
    adapter: CollectionAdapter<T>,
    endpoint: string,
    updates: U[],
    capturePrev: (item: T) => Partial<T>,
    applyUpdate: (item: T, update: U) => T,
    options: { silent?: boolean } = {},
  ): Promise<MutationResult<T[]>> {
    if (!Array.isArray(updates) || updates.length === 0) {
      return { ok: true, data: [] };
    }
    const prevMap = new Map(adapter.listRef.value.map((item) => [item.id, capturePrev(item)]));
    const updateMap = new Map(updates.map((u) => [u.id, u]));

    adapter.listRef.value = adapter.listRef.value.map((item) => {
      const next = updateMap.get(item.id);
      return next ? adapter.normalize(applyUpdate(item, next)) : item;
    });

    return await runMutation(
      async () => {
        const response = await api.post(endpoint, { updates });
        const updatedList = (unwrapApiData<T[]>(response) || []).map(adapter.normalize);
        const updatedById = new Map(updatedList.map((item) => [item.id, item]));
        adapter.listRef.value = adapter.listRef.value.map((item) => updatedById.get(item.id) || item);
        if (adapter.kind === 'node') invalidateManualNodesCache();
        return updatedList;
      },
      {
        silent: options.silent,
        onRollback: () => {
          adapter.listRef.value = adapter.listRef.value.map((item) => {
            if (!updateMap.has(item.id)) return item;
            const prev = prevMap.get(item.id);
            return prev ? adapter.normalize({ ...item, ...prev }) : item;
          });
        },
      },
    );
  }

  const batchRenameNodesRecord = (updates: NodeRenameUpdate[], options?: { silent?: boolean }) =>
    batchRenameRecords(
      getResourceAdapter('node'),
      API_ENDPOINTS.NODES_BATCH_RENAME,
      updates,
      (item) => ({ name: item.name, url: item.url }),
      (item, u) => ({ ...item, name: u.name, url: u.url }),
      options,
    );

  const batchRenameSubscriptionsRecord = (updates: ResourceRenameUpdate[], options?: { silent?: boolean }) =>
    batchRenameRecords(
      getResourceAdapter('subscription'),
      API_ENDPOINTS.SUBSCRIPTIONS_BATCH_RENAME,
      updates,
      (item) => ({ name: item.name }),
      (item, u) => ({ ...item, name: u.name }),
      options,
    );

  const batchRenameProfilesRecord = (updates: ResourceRenameUpdate[], options?: { silent?: boolean }) =>
    batchRenameRecords(
      profileAdapter,
      API_ENDPOINTS.PROFILES_BATCH_RENAME,
      updates,
      (item) => ({ name: item.name }),
      (item, u) => ({ ...item, name: u.name }),
      options,
    );

  async function reorderRecords<T extends { id: string; tags?: string[] }>(
    adapter: CollectionAdapter<T>,
    orderedIds: string[],
    optimisticList?: T[],
    options: { silent?: boolean } = {},
  ): Promise<MutationResult<T[]>> {
    const key = `reorder:${adapter.kind}`;
    if (!baselineOrderByKey.has(key)) {
      baselineOrderByKey.set(
        key,
        adapter.listRef.value.map((item) => item.id),
      );
    }
    if (Array.isArray(optimisticList)) {
      adapter.listRef.value = optimisticList;
    }

    return await enqueueKeyedMutation(key, async (isLatest) => {
      return await runMutation(
        async () => {
          const response = await api.post(adapter.endpoints.reorder, { orderedIds });
          const reordered = (unwrapApiData<T[]>(response) || []).map(adapter.normalize);
          if (isLatest()) {
            baselineOrderByKey.delete(key);
            if (reordered.length > 0) {
              const reorderedIds = new Set(reordered.map((item) => item.id));
              const others = adapter.listRef.value.filter((item) => !reorderedIds.has(item.id));
              adapter.listRef.value = [...reordered, ...others];
            }
          } else if (reordered.length > 0) {
            baselineOrderByKey.set(
              key,
              reordered.map((item) => item.id),
            );
          }
          if (adapter.kind === 'node') invalidateManualNodesCache();
          return reordered;
        },
        {
          silent: options.silent,
          onRollback: () => {
            if (isLatest()) {
              const baselineIds = baselineOrderByKey.get(key) || [];
              baselineOrderByKey.delete(key);
              adapter.listRef.value = restoreOrderFromBaseline(adapter.listRef.value, baselineIds);
            }
          },
        },
      );
    });
  }

  function buildResourceActions<T extends { id: string; tags?: string[] }>(adapter: CollectionAdapter<T>) {
    return {
      create: (item: Partial<T>, options?: { silent?: boolean }) => createRecord(adapter, item, options),
      updateRecord: (id: string, patch: Partial<T>, options: RecordPatchOptions = {}) =>
        patchRecord(adapter, id, patch, { ...options, optimistic: false }),
      patch: (id: string, patch: Partial<T>, options: RecordPatchOptions = {}) =>
        patchRecord(adapter, id, patch, { ...options, optimistic: true }),
      deleteRecord: (id: string, options?: { silent?: boolean }) => deleteRecord(adapter, id, options),
      batchDelete: (payload: { ids?: string[]; all?: boolean }, options?: { silent?: boolean }) =>
        batchDeleteRecords(adapter, payload, options),
      batchUpdateTags: (updates: Array<{ id: string; tags: string[] }>, options?: { silent?: boolean }) =>
        batchUpdateRecordTags(adapter, updates, options),
      reorder: (orderedIds: string[], optimisticList?: T[], options?: { silent?: boolean }) =>
        reorderRecords(adapter, orderedIds, optimisticList, options),
    };
  }

  const activeSubscriptions = computed(() => subscriptions.value.filter((sub) => sub.enabled));
  const activeProfiles = computed(() => profiles.value.filter((profile) => profile.enabled));

  const subActions = buildResourceActions(getResourceAdapter('subscription'));
  const nodeActions = buildResourceActions(getResourceAdapter('node'));
  const profileActions = buildResourceActions(profileAdapter);

  // --- Settings & Rule Templates ---

  function applySettingsSnapshot(patch: Partial<AppSettingsConfig>): void {
    settingsStore.updateConfig(patch);
    syncSettingsSnapshotToCache(resolvePiniaQueryClient(), patch);
  }

  async function saveSettings(
    newSettings: Partial<AppSettingsConfig>,
    options: { silent?: boolean; preferencesOnly?: boolean; force?: boolean } = {},
  ): Promise<SaveSettingsResponse> {
    const { silent = false, preferencesOnly = false, force = false } = options;
    try {
      const res = await saveSettingsWithQueryClient(resolvePiniaQueryClient(), newSettings, {
        preferencesOnly,
        currentConfig: settingsStore.config,
        force,
      });
      const updatedPatch: Partial<AppSettingsConfig> = {
        ...newSettings,
        ...(isRecord(res.data) ? (res.data as Partial<AppSettingsConfig>) : {}),
        ...(typeof res.configVersion === 'number' ? { configVersion: res.configVersion } : {}),
      };
      settingsStore.updateConfig(updatedPatch);
      if (!silent) showToast(t('store.settingsUpdated'), 'success');
      return res;
    } catch (error: unknown) {
      const errRec = isRecord(error) ? error : null;
      const errData = errRec && isRecord(errRec.data) ? errRec.data : null;
      if (errRec?.status === 409 || errData?.code === 'VERSION_CONFLICT') {
        if (errData && isRecord(errData.data)) {
          settingsStore.updateConfig(errData.data as Partial<AppSettingsConfig>);
        } else {
          markDataStale();
        }
      }
      console.error('Failed to save settings:', error);
      if (!silent) {
        showToast(t('store.saveSettingsFailedWithMessage', { message: extractErrorMessage(error) }), 'error');
      }
      throw error;
    }
  }

  async function fetchRuleTemplates(options: { force?: boolean } = {}): Promise<RuleTemplateItem[]> {
    ruleTemplatesLoadingCount += 1;
    isLoadingRuleTemplates.value = true;
    try {
      const list = await fetchRuleTemplatesWithQueryClient(resolvePiniaQueryClient(), options);
      ruleTemplates.value = list;
      hasLoadedRuleTemplates.value = true;
      return list;
    } finally {
      ruleTemplatesLoadingCount = Math.max(0, ruleTemplatesLoadingCount - 1);
      isLoadingRuleTemplates.value = ruleTemplatesLoadingCount > 0;
    }
  }

  async function ensureRuleTemplatesLoaded(options: { force?: boolean } = {}): Promise<RuleTemplateItem[]> {
    if (!options.force && (hasLoadedRuleTemplates.value || ruleTemplates.value.length > 0)) {
      return ruleTemplates.value;
    }
    if (!options.force && !hasDataLoaded.value) {
      return ruleTemplates.value;
    }
    try {
      return await fetchRuleTemplates(options);
    } catch (error: unknown) {
      console.warn('[Store] Failed to lazy-load rule templates:', error);
      return ruleTemplates.value;
    }
  }

  async function saveRuleTemplates(items: RuleTemplateItem[] = ruleTemplates.value): Promise<RuleTemplateItem[]> {
    try {
      const savedList = await saveRuleTemplatesWithQueryClient(resolvePiniaQueryClient(), items);
      ruleTemplates.value = savedList;
      hasLoadedRuleTemplates.value = true;
      showToast(t('store.ruleTemplatesSaved'), 'success');
      return savedList;
    } catch (error: unknown) {
      console.error('Failed to save rule templates:', error);
      showToast(t('store.saveRuleTemplatesFailedWithMessage', { message: extractErrorMessage(error) }), 'error');
      throw error;
    }
  }

  function clearCachedData(): void {
    subscriptions.value = [];
    profiles.value = [];
    ruleTemplates.value = [];
    hasLoadedRuleTemplates.value = false;
    ruleTemplatesLoadingCount = 0;
    isLoadingRuleTemplates.value = false;
    isRefreshing.value = false;
    lastUpdated.value = null;
    lastFetchedAt.value = 0;
    manualDirty.value = false;
    syncedStaleVersion.value = staleVersion.value;
    backgroundRefreshPromise = null;
    settingsStore.setConfig(null);
    mutationChains.clear();
    mutationSeq.clear();
    baselineFieldsByKey.clear();
    baselineOrderByKey.clear();
    inFlightDeletes.clear();
    inFlightDeletePromises.clear();
    clearAppDataQueryCache(resolvePiniaQueryClient());
    clearRememberedWorkspaceTabs();
    runCacheResetHooks();
  }

  // --- Local Helpers (kept for synchronous cache seeding and internal optimistic updates) ---

  const addSubscription = (subscription: StoreResourceItem): void => {
    subscriptions.value = [subscription, ...subscriptions.value];
  };
  const overwriteSubscriptions = (items: StoreResourceItem[]): void => {
    subscriptions.value = items;
  };
  const overwriteProfiles = (items: StoreProfileConfig[]): void => {
    profiles.value = items;
  };
  const updateProfile = (id: string, updates: Partial<StoreProfileConfig>): void => {
    const index = profiles.value.findIndex((p) => p.id === id);
    if (index === -1) return;
    const next = [...profiles.value];
    next[index] = { ...next[index], ...updates };
    profiles.value = next;
  };
  const removeProfile = (id: string): void => {
    const index = profiles.value.findIndex((p) => p.id === id);
    if (index === -1) return;
    const removed = profiles.value[index];
    profiles.value = profiles.value.filter((_, idx) => idx !== index);
    if (removed?.id) {
      removeProfileFromProfiles([removed.id]);
    }
  };

  function applyProfilePrune(result: { profiles: StoreProfileConfig[]; modified: boolean }): void {
    if (result.modified) {
      profiles.value = result.profiles;
      syncCache();
    }
  }

  const removeProfileFromProfiles = (profileIds: string | string[]): void =>
    applyProfilePrune(removeProfileRefsFromProfiles(profiles.value, profileIds));
  const removeManualNodeFromProfiles = (nodeIds: string | string[]): void =>
    applyProfilePrune(removeManualNodeRefsFromProfiles(profiles.value, nodeIds));
  const removeSubscriptionFromProfiles = (subIds: string | string[]): void =>
    applyProfilePrune(removeSubscriptionRefsFromProfiles(profiles.value, subIds));
  const pruneInvalidReferences = (): void =>
    applyProfilePrune(pruneInvalidProfileReferences(profiles.value, subscriptions.value));

  const patchNodesRuntime = (
    patches: Record<string, { probe?: NodeProbeRuntime | null; network?: NodeNetworkRuntime | null }>,
  ): void => {
    if (!patches || typeof patches !== 'object') return;
    const keys = Object.keys(patches);
    if (keys.length === 0) return;

    let changed = false;
    const nextList = subscriptions.value.map((item) => {
      const patch = patches[item.id];
      if (!patch) return item;
      changed = true;
      return {
        ...item,
        ...(patch.probe !== undefined ? { probe: patch.probe } : {}),
        ...(patch.network !== undefined ? { network: patch.network } : {}),
      };
    });
    if (changed) {
      subscriptions.value = nextList;
      syncCache();
    }
  };

  return {
    subscriptions,
    profiles,
    ruleTemplates,
    settings,
    isLoading,
    isRefreshing,
    isMutating,
    lastUpdated,
    hasDataLoaded,
    isStale,
    hasLoadedRuleTemplates,
    isLoadingRuleTemplates,

    activeSubscriptions,
    activeProfiles,

    fetchData,
    markStale,
    markDataStale,
    refreshIfStale,
    applySettingsSnapshot,
    saveSettings,
    fetchRuleTemplates,
    ensureRuleTemplatesLoaded,
    saveRuleTemplates,
    hydrateFromData,
    clearCachedData,

    // 细粒度资源持久化 Actions
    createSubscription: subActions.create,
    createSubscriptionsBatch: (items: Array<Partial<StoreResourceItem>>, options?: { silent?: boolean }) =>
      createResourcesBatch('subscription', items, options),
    updateSubscriptionRecord: subActions.updateRecord,
    patchSubscription: subActions.patch,
    deleteSubscriptionRecord: subActions.deleteRecord,
    batchDeleteSubscriptionsRecord: subActions.batchDelete,
    batchUpdateSubscriptionTagsRecord: subActions.batchUpdateTags,
    batchRenameSubscriptionsRecord,
    reorderSubscriptionsRecord: subActions.reorder,
    applySubscriptionRuntimeUpdate,
    applySubscriptionRuntimeUpdatesBatch,
    syncSubscriptionFromServer,

    createNode: nodeActions.create,
    createNodesBatch: (items: Array<Partial<StoreResourceItem>>, options?: { silent?: boolean }) =>
      createResourcesBatch('node', items, options),
    updateNodeRecord: nodeActions.updateRecord,
    deleteNodeRecord: nodeActions.deleteRecord,
    batchDeleteNodesRecord: nodeActions.batchDelete,
    batchUpdateNodeTagsRecord: nodeActions.batchUpdateTags,
    batchRenameNodesRecord,
    reorderNodesRecord: nodeActions.reorder,
    patchNodesRuntime,

    createProfile: profileActions.create,
    updateProfileRecord: profileActions.updateRecord,
    patchProfile: profileActions.patch,
    deleteProfileRecord: profileActions.deleteRecord,
    batchDeleteProfilesRecord: profileActions.batchDelete,
    batchUpdateProfileTagsRecord: profileActions.batchUpdateTags,
    batchRenameProfilesRecord,
    reorderProfilesRecord: profileActions.reorder,
    syncProfileFromServer,

    // 纯本地状态同步辅助方法
    addSubscription,
    overwriteSubscriptions,
    overwriteProfiles,
    updateProfile,
  };
});

import { isRecord } from '@/core/utils/guards.js';
import { API_ENDPOINTS } from '@/constants/api-endpoints.js';
import type { StoreProfileConfig, StoreResourceItem } from '@/queries/useAppDataQueries.js';
import { t } from '@/i18n/index.js';
import { getItemTags, hydrateItemTags, normalizeTagList } from '@/utils/tags.js';
import type {
  MutationConflict,
  RecordPatchOptions,
  ResourceEndpointGroup,
  ResourceKind,
  SubscriptionRuntimePatch,
} from './types.js';

export const RESOURCE_ENDPOINTS: Record<ResourceKind, ResourceEndpointGroup> = {
  subscription: {
    base: API_ENDPOINTS.SUBSCRIPTIONS,
    batch: API_ENDPOINTS.SUBSCRIPTIONS_BATCH,
    batchDelete: API_ENDPOINTS.SUBSCRIPTIONS_BATCH_DELETE,
    batchTags: API_ENDPOINTS.SUBSCRIPTIONS_BATCH_TAGS,
    reorder: API_ENDPOINTS.SUBSCRIPTIONS_REORDER,
  },
  node: {
    base: API_ENDPOINTS.NODES,
    batch: API_ENDPOINTS.NODES_BATCH,
    batchDelete: API_ENDPOINTS.NODES_BATCH_DELETE,
    batchTags: API_ENDPOINTS.NODES_BATCH_TAGS,
    reorder: API_ENDPOINTS.NODES_REORDER,
  },
  profile: {
    base: API_ENDPOINTS.PROFILES,
    batchDelete: API_ENDPOINTS.PROFILES_BATCH_DELETE,
    batchTags: API_ENDPOINTS.PROFILES_BATCH_TAGS,
    reorder: API_ENDPOINTS.PROFILES_REORDER,
  },
};

const COMMON_NON_PATCH_KEYS = ['id', 'sortIndex', 'configVersion', 'createdAt', 'updatedAt', 'downloadCount'] as const;

const RESOURCE_EPHEMERAL_KEYS = [
  'isUpdating',
  'nodeCacheUpdatedAt',
  'nodeCacheCount',
  'skipInitialFetch',
  'targetProfileIds',
] as const;

const RESOURCE_NON_PATCH_KEYS = [
  ...COMMON_NON_PATCH_KEYS,
  ...RESOURCE_EPHEMERAL_KEYS,
  'nodeCount',
  'lastGoodNodeCount',
  'userInfo',
  'detectedName',
  'lastError',
  'lastUpdate',
  'probe',
  'network',
] as const;

const PROFILE_NON_PATCH_KEYS = [...COMMON_NON_PATCH_KEYS, 'shareCount'] as const;

function resolveNormalizedConfigVersion(entity: { configVersion?: unknown }): number {
  const candidate = Number(entity.configVersion);
  return Number.isInteger(candidate) && candidate >= 1 ? candidate : 1;
}

export function normalizeResourceItem(item: StoreResourceItem): StoreResourceItem {
  return hydrateItemTags({
    ...item,
    configVersion: resolveNormalizedConfigVersion(item),
    isUpdating: false,
  });
}

export function normalizeProfileItem(profile: StoreProfileConfig): StoreProfileConfig {
  return {
    ...profile,
    configVersion: resolveNormalizedConfigVersion(profile),
    tags: getItemTags(profile),
  };
}

function stripDisallowedKeys(obj: Record<string, unknown>, keys: readonly string[]): Record<string, unknown> {
  const next = { ...obj };
  for (const key of keys) {
    delete next[key];
  }
  return next;
}

export function serializeResourcePayload(item: Partial<StoreResourceItem>, forPatch = false): Record<string, unknown> {
  const serialized: Record<string, unknown> = hydrateItemTags(item);
  return stripDisallowedKeys(serialized, forPatch ? RESOURCE_NON_PATCH_KEYS : RESOURCE_EPHEMERAL_KEYS);
}

export function serializeProfilePayload(
  profile: Partial<StoreProfileConfig>,
  forPatch = false,
): Record<string, unknown> {
  const serialized: Record<string, unknown> = { ...profile };
  if (profile.tags !== undefined || Array.isArray(profile.tags)) {
    serialized.tags = normalizeTagList(getItemTags(profile));
  }
  return forPatch ? stripDisallowedKeys(serialized, PROFILE_NON_PATCH_KEYS) : serialized;
}

export function buildPatchRequestBody(
  serialized: Record<string, unknown>,
  options: RecordPatchOptions,
): Record<string, unknown> {
  const body = { ...serialized };
  if (options.expectedConfigVersion !== undefined) {
    body.configVersion = options.expectedConfigVersion;
  }
  if (options.force) {
    body.force = true;
  }
  return body;
}

export function extractVersionConflict<T>(error: unknown): MutationConflict<T> | null {
  if (!error || typeof error !== 'object') return null;
  const errObj = error as { status?: unknown; data?: unknown; message?: unknown };
  if (errObj.status !== 409 || !isRecord(errObj.data)) return null;
  const code = typeof errObj.data.code === 'string' ? errObj.data.code : undefined;
  if (code !== 'VERSION_CONFLICT') return null;
  const message =
    typeof errObj.data.error === 'string' && errObj.data.error ? errObj.data.error : t('store.dataConflict');
  return {
    current: errObj.data.current as T | undefined,
    message,
    code,
  };
}

export function unwrapApiData<T>(response: unknown): T {
  if (isRecord(response) && 'success' in response) {
    if (response.success === false) {
      throw new Error(typeof response.error === 'string' ? response.error : t('store.saveFailed'));
    }
    return response.data as T;
  }
  return response as T;
}

export function upsertItemInList<T extends { id: string }>(list: T[], item: T, prepend = false): T[] {
  const index = list.findIndex((entry) => entry.id === item.id);
  if (index !== -1) {
    const next = [...list];
    next[index] = item;
    return next;
  }
  return prepend ? [item, ...list] : [...list, item];
}

export function restoreOrderFromBaseline<T extends { id: string }>(currentList: T[], baselineIds: string[]): T[] {
  const byId = new Map(currentList.map((item) => [item.id, item]));
  const baselineSet = new Set(baselineIds);
  const ordered = baselineIds.map((id) => byId.get(id)).filter((item): item is T => Boolean(item));
  const additions = currentList.filter((item) => !baselineSet.has(item.id));
  return [...ordered, ...additions];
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

export function mergeSubscriptionRuntimeItem(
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

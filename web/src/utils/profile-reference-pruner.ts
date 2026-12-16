import type { ProfileConfig, ResourceItem } from '@/core/types.js';
import { getProfileSubscriptionId } from '@/core/domain/profile-subscription-ref.js';

export interface PruneProfilesResult<T extends Partial<ProfileConfig> = ProfileConfig> {
  profiles: T[];
  modified: boolean;
}

function removeRefsFromProfileField<
  T extends Partial<ProfileConfig>,
  K extends 'subProfiles' | 'manualNodes' | 'subscriptions',
>(
  profiles: T[],
  ids: string | string[],
  field: K,
  getEntryId: (entry: NonNullable<T[K]>[number]) => string,
): PruneProfilesResult<T> {
  const idsToRemove = Array.isArray(ids) ? new Set(ids) : new Set([ids]);
  if (idsToRemove.size === 0 || !Array.isArray(profiles) || profiles.length === 0) {
    return { profiles, modified: false };
  }

  let modified = false;
  const nextProfiles = profiles.map((profile) => {
    const list = profile?.[field];
    if (!Array.isArray(list) || list.length === 0) return profile;
    const filtered = list.filter((entry) => !idsToRemove.has(getEntryId(entry)));
    if (filtered.length === list.length) return profile;
    modified = true;
    return { ...profile, [field]: filtered };
  });

  return { profiles: modified ? nextProfiles : profiles, modified };
}

export const removeProfileRefsFromProfiles = <T extends Partial<ProfileConfig> = ProfileConfig>(
  profiles: T[] = [],
  profileIds: string | string[] = [],
): PruneProfilesResult<T> => removeRefsFromProfileField(profiles, profileIds, 'subProfiles', (id) => id);

export const removeManualNodeRefsFromProfiles = <T extends Partial<ProfileConfig> = ProfileConfig>(
  profiles: T[] = [],
  nodeIds: string | string[] = [],
): PruneProfilesResult<T> => removeRefsFromProfileField(profiles, nodeIds, 'manualNodes', (id) => id);

export const removeSubscriptionRefsFromProfiles = <T extends Partial<ProfileConfig> = ProfileConfig>(
  profiles: T[] = [],
  subIds: string | string[] = [],
): PruneProfilesResult<T> =>
  removeRefsFromProfileField(profiles, subIds, 'subscriptions', (entry) => getProfileSubscriptionId(entry));

function dedupValidEntries<TItem>(
  list: TItem[] | undefined,
  validIds: Set<string>,
  getId: (entry: TItem) => string,
): { next: TItem[]; changed: boolean } {
  if (!Array.isArray(list) || list.length === 0) {
    return { next: list as TItem[], changed: false };
  }
  const seenIds = new Set<string>();
  const filtered = list.filter((entry) => {
    const id = getId(entry);
    if (id && validIds.has(id) && !seenIds.has(id)) {
      seenIds.add(id);
      return true;
    }
    return false;
  });
  return { next: filtered, changed: filtered.length !== list.length };
}

/**
 * 订阅组引用自愈：清理已不存在的订阅源/手动节点 ID 及重复引用（保留对象格式覆盖项）
 */
export function pruneInvalidProfileReferences<T extends Partial<ProfileConfig> = ProfileConfig>(
  profiles: T[] = [],
  subscriptions: Array<Partial<ResourceItem>> = [],
): PruneProfilesResult<T> {
  if (!Array.isArray(profiles) || profiles.length === 0) {
    return { profiles, modified: false };
  }

  const validIds = new Set(
    (Array.isArray(subscriptions) ? subscriptions : [])
      .map((item) => item?.id)
      .filter((id): id is string => Boolean(id)),
  );
  let modified = false;

  const nextProfiles = profiles.map((profile) => {
    let nextProfile = profile;
    const nodeRes = dedupValidEntries(profile?.manualNodes, validIds, (id) => id);
    if (nodeRes.changed) {
      modified = true;
      nextProfile = { ...nextProfile, manualNodes: nodeRes.next };
    }
    const subRes = dedupValidEntries(profile?.subscriptions, validIds, (entry) => getProfileSubscriptionId(entry));
    if (subRes.changed) {
      modified = true;
      nextProfile = { ...nextProfile, subscriptions: subRes.next };
    }
    return nextProfile;
  });

  return { profiles: modified ? nextProfiles : profiles, modified };
}

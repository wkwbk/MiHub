import type { MutationResult, RecordPatchOptions } from '@/stores/useDataStore.js';
import type { StoreProfileConfig } from '@/queries/useAppDataQueries.js';

export type ProfileAssignmentField = 'subscriptions' | 'manualNodes';

export interface ProfileAssignmentStoreLike {
  profiles: StoreProfileConfig[];
  updateProfileRecord: (
    id: string,
    patch: Partial<StoreProfileConfig>,
    options?: RecordPatchOptions,
  ) => Promise<MutationResult<StoreProfileConfig>>;
}

function extractRefId(entry: unknown): string {
  if (typeof entry === 'string') return entry.trim();
  if (entry && typeof entry === 'object' && 'id' in entry) {
    const rawId = (entry as { id?: unknown }).id;
    return typeof rawId === 'string' ? rawId.trim() : '';
  }
  return '';
}

export async function appendResourcesToProfiles(
  dataStore: ProfileAssignmentStoreLike | null | undefined,
  profileIds: unknown,
  field: ProfileAssignmentField,
  resourceIds: unknown,
): Promise<{ updatedCount: number; failedCount: number }> {
  if (!dataStore || !Array.isArray(dataStore.profiles)) {
    return { updatedCount: 0, failedCount: 0 };
  }

  const uniqueProfileIds = Array.from(
    new Set(
      (Array.isArray(profileIds) ? profileIds : [])
        .map((id) => (typeof id === 'string' ? id.trim() : ''))
        .filter(Boolean),
    ),
  );
  const uniqueResourceIds = Array.from(
    new Set(
      (Array.isArray(resourceIds) ? resourceIds : [])
        .map((id) => (typeof id === 'string' ? id.trim() : ''))
        .filter(Boolean),
    ),
  );

  if (uniqueProfileIds.length === 0 || uniqueResourceIds.length === 0) {
    return { updatedCount: 0, failedCount: 0 };
  }

  const tasks: Array<Promise<MutationResult<StoreProfileConfig>>> = [];

  for (const profileId of uniqueProfileIds) {
    const profile = dataStore.profiles.find((p) => p.id === profileId);
    if (!profile) continue;

    const currentList = Array.isArray(profile[field]) ? [...profile[field]] : [];
    const existingIdSet = new Set(currentList.map(extractRefId).filter(Boolean));
    const toAdd = uniqueResourceIds.filter((id) => !existingIdSet.has(id));
    if (toAdd.length === 0) continue;

    const nextList = [...currentList, ...toAdd];
    const expectedConfigVersion = Math.max(1, Number(profile.configVersion) || 1);
    tasks.push(
      dataStore.updateProfileRecord(
        profile.id,
        { [field]: nextList } as Partial<StoreProfileConfig>,
        { expectedConfigVersion, silent: true },
      ),
    );
  }

  if (tasks.length === 0) {
    return { updatedCount: 0, failedCount: 0 };
  }

  const settled = await Promise.allSettled(tasks);
  let updatedCount = 0;
  let failedCount = 0;
  for (const item of settled) {
    if (item.status === 'fulfilled' && item.value?.ok) {
      updatedCount++;
    } else {
      failedCount++;
    }
  }
  return { updatedCount, failedCount };
}

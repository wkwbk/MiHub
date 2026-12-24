import { computed, type MaybeRefOrGetter, toValue } from 'vue';
import { type QueryClient, useMutation, useQuery } from '@tanstack/vue-query';
import { getActivePinia } from 'pinia';
import type { ProfileShareItem, ProfileSharePayload } from '@/core/types.js';
import {
  createProfileShare,
  deleteProfileShare,
  listProfileShares,
  resetProfileShareUsage,
  rotateProfileShareToken,
  updateProfileShare,
} from '@/lib/api/shares.js';
import { QUERY_KEYS, resolveComponentQueryClient } from '@/lib/query-client.js';
import { useDataStore } from '@/stores/useDataStore.js';

export interface UseProfileSharesQueryOptions {
  enabled?: MaybeRefOrGetter<boolean>;
  queryClient?: QueryClient;
}

function syncProfileShareCountLocal(profileId: string, count: number): void {
  if (!profileId || !getActivePinia()) return;
  try {
    const dataStore = useDataStore();
    dataStore.updateProfile(profileId, { shareCount: count });
  } catch {
    // store might not be mounted in isolated tests
  }
}

function markAppDataStaleLocal(): void {
  if (!getActivePinia()) return;
  try {
    useDataStore().markDataStale();
  } catch {
    // store might not be mounted in isolated tests
  }
}

export function useProfileSharesQuery(
  profileIdSource: MaybeRefOrGetter<string>,
  options: UseProfileSharesQueryOptions = {},
) {
  const queryClient = options.queryClient || resolveComponentQueryClient();
  const profileId = computed(() => String(toValue(profileIdSource) || '').trim());
  const queryKey = computed(() => QUERY_KEYS.profileShares(profileId.value));
  const enabled = computed(() => {
    const baseEnabled = options.enabled !== undefined ? Boolean(toValue(options.enabled)) : true;
    return baseEnabled && Boolean(profileId.value);
  });

  const sharesQuery = useQuery(
    {
      queryKey,
      enabled,
      queryFn: async (): Promise<ProfileShareItem[]> => {
        const pid = profileId.value;
        if (!pid) return [];
        const items = await listProfileShares(pid);
        syncProfileShareCountLocal(pid, items.length);
        return items;
      },
    },
    queryClient,
  );

  const syncAfterChange = async (pid: string, updater?: (prev: ProfileShareItem[]) => ProfileShareItem[]) => {
    if (!pid) return;
    if (updater) {
      const prev = queryClient.getQueryData<ProfileShareItem[]>(QUERY_KEYS.profileShares(pid)) || [];
      const next = updater(prev);
      queryClient.setQueryData(QUERY_KEYS.profileShares(pid), next);
      syncProfileShareCountLocal(pid, next.length);
    } else {
      await queryClient.invalidateQueries({ queryKey: QUERY_KEYS.profileShares(pid) });
    }
    markAppDataStaleLocal();
    await queryClient.invalidateQueries({ queryKey: QUERY_KEYS.appData });
  };

  const createMutation = useMutation(
    {
      mutationFn: ({ pid, payload }: { pid: string; payload: ProfileSharePayload }) => createProfileShare(pid, payload),
      onSuccess: (created, vars) => {
        void syncAfterChange(vars.pid, (prev) => [created, ...prev]);
      },
    },
    queryClient,
  );

  const updateMutation = useMutation(
    {
      mutationFn: ({ pid, shareId, payload }: { pid: string; shareId: string; payload: ProfileSharePayload }) =>
        updateProfileShare(pid, shareId, payload),
      onSuccess: (updated, vars) => {
        void syncAfterChange(vars.pid, (prev) => prev.map((item) => (item.id === updated.id ? updated : item)));
      },
    },
    queryClient,
  );

  const rotateTokenMutation = useMutation(
    {
      mutationFn: ({ pid, shareId }: { pid: string; shareId: string }) => rotateProfileShareToken(pid, shareId),
      onSuccess: (updated, vars) => {
        void syncAfterChange(vars.pid, (prev) => prev.map((item) => (item.id === updated.id ? updated : item)));
      },
    },
    queryClient,
  );

  const resetUsageMutation = useMutation(
    {
      mutationFn: ({ pid, shareId }: { pid: string; shareId: string }) => resetProfileShareUsage(pid, shareId),
      onSuccess: (updated, vars) => {
        void syncAfterChange(vars.pid, (prev) => prev.map((item) => (item.id === updated.id ? updated : item)));
      },
    },
    queryClient,
  );

  const deleteMutation = useMutation(
    {
      mutationFn: ({ pid, shareId }: { pid: string; shareId: string }) => deleteProfileShare(pid, shareId),
      onSuccess: (_, vars) => {
        void syncAfterChange(vars.pid, (prev) => prev.filter((item) => item.id !== vars.shareId));
      },
    },
    queryClient,
  );

  return {
    sharesQuery,
    createMutation,
    updateMutation,
    rotateTokenMutation,
    resetUsageMutation,
    deleteMutation,
  };
}

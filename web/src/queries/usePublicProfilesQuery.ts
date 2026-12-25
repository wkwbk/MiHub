import type { MaybeRefOrGetter } from 'vue';
import { type QueryClient, useQuery } from '@tanstack/vue-query';
import type { PublicProfileItem } from '@/core/types.js';
import { api } from '@/lib/http.js';
import { API_ENDPOINTS } from '@/constants/api-endpoints.js';
import { QUERY_KEYS, resolveComponentQueryClient } from '@/lib/query-client.js';

interface PublicProfileSummary extends PublicProfileItem {
  description: string;
  tags: string[];
  linkId: string;
  shortLink: string;
  subscriptionCount: number;
  manualNodeCount: number;
}

export interface PublicProfilesResponse {
  success: boolean;
  data?: PublicProfileSummary[];
  config?: {
    profileToken?: string;
    announcement?: Record<string, unknown>;
    hero?: Record<string, unknown>;
    guestbook?: Record<string, unknown>;
    customPage?: Record<string, unknown>;
    defaultLocale?: string;
    [key: string]: unknown;
  };
  error?: string;
  message?: string;

  [key: string]: unknown;
}

export interface UsePublicProfilesQueryOptions {
  enabled?: MaybeRefOrGetter<boolean>;
  staleTime?: number;
  gcTime?: number;
  retry?: boolean | number;
  refetchOnWindowFocus?: boolean;
  initialData?: PublicProfilesResponse;
  initialDataUpdatedAt?: number;
  queryClient?: QueryClient;
}

export function usePublicProfilesQuery(options: UsePublicProfilesQueryOptions = {}) {
  const queryClient = options.queryClient || resolveComponentQueryClient();
  return useQuery(
    {
      queryKey: QUERY_KEYS.publicProfiles,
      queryFn: () => api.get(API_ENDPOINTS.PUBLIC_PROFILES) as Promise<PublicProfilesResponse>,
      ...options,
    },
    queryClient,
  );
}

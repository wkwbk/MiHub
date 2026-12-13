import { computed, type MaybeRefOrGetter, toValue } from 'vue';
import { keepPreviousData, type QueryClient, useQuery } from '@tanstack/vue-query';
import { api } from '@/lib/http.js';
import { API_ENDPOINTS } from '@/constants/api-endpoints.js';
import { type AnalyticsFilter, QUERY_KEYS, resolveComponentQueryClient } from '@/lib/query-client.js';

export type AnalyticsRange = '1h' | '24h' | '7d' | '30d';

export interface AnalyticsOverview {
  totalVisits: number;
  uniqueVisitors: number;
  realtimeVisits5m: number;
  realtimeVisits1h: number;
  allowedVisits: number;
  blockedVisits: number;
  errorVisits: number;
  blockRate: number;
  avgDurationMs: number;
  topCountryCode: string;
  topCountry: string;
  topCountryVisits: number;
}

export interface AnalyticsTimeseriesPoint {
  tsMs: number;
  totalVisits: number;
  allowedVisits: number;
  blockedVisits: number;
  uniqueVisitors: number;
}

export interface AnalyticsDimItem {
  key: string;
  label: string;
  extra?: string;
  count: number;
  visitors: number;
}

export interface AnalyticsBreakdowns {
  countries: AnalyticsDimItem[];
  cities: AnalyticsDimItem[];
  clients: AnalyticsDimItem[];
  browsers: AnalyticsDimItem[];
  browserTypes: AnalyticsDimItem[];
  oses: AnalyticsDimItem[];
  devices: AnalyticsDimItem[];
  deviceTypes: AnalyticsDimItem[];
  referers: AnalyticsDimItem[];
  languages: AnalyticsDimItem[];
  timezones: AnalyticsDimItem[];
  rejectReasons: AnalyticsDimItem[];
  profiles: AnalyticsDimItem[];
}

export interface AnalyticsSummary {
  range: AnalyticsRange;
  fromMs: number;
  toMs: number;
  overview: AnalyticsOverview;
  timeseries: AnalyticsTimeseriesPoint[];
  breakdowns: AnalyticsBreakdowns;
}

export interface GeoCountryPoint {
  code: string;
  name: string;
  visits: number;
  visitors: number;
  blocked: number;
}

export interface GeoCityPoint {
  city: string;
  countryCode: string;
  country: string;
  lat: number;
  lon: number;
  visits: number;
  visitors: number;
}

export interface AnalyticsGeoResult {
  countries: GeoCountryPoint[];
  cities: GeoCityPoint[];
}

export interface AnalyticsEvent {
  id: string;
  tsMs: number;
  profileId: string;
  profileName: string;
  shareId?: string;
  shareRemark?: string;
  accessType: string;
  outcome: 'allowed' | 'blocked' | 'error' | string;
  rejectReason?: string;
  httpStatus: number;
  visitorHash: string;
  clientIp: string;
  countryCode: string;
  country: string;
  region?: string;
  city?: string;
  lat?: number;
  lon?: number;
  timezone?: string;
  isp?: string;
  asn?: string;
  clientKind: string;
  clientName: string;
  browser?: string;
  browserType?: string;
  os: string;
  device: string;
  deviceType: string;
  refererHost?: string;
  language?: string;
  targetFormat?: string;
  userAgent?: string;
  domain?: string;
  durationMs: number;
  nodeCount: number;
}

export interface UseAnalyticsQueryOptions {
  enabled?: MaybeRefOrGetter<boolean>;
  refetchInterval?: MaybeRefOrGetter<number | false>;
  queryClient?: QueryClient;
}

function buildAnalyticsQueryString(filter: AnalyticsFilter = {}, extra: Record<string, string | number> = {}): string {
  const params = new URLSearchParams();
  if (filter.profileId) params.set('profileId', filter.profileId);
  if (filter.shareId) params.set('shareId', filter.shareId);
  if (filter.range) params.set('range', filter.range);
  if (filter.outcome && filter.outcome !== 'all') params.set('outcome', filter.outcome);
  if (filter.clientKind && filter.clientKind !== 'all') params.set('clientKind', filter.clientKind);
  for (const [k, v] of Object.entries(extra)) {
    if (v !== '' && v !== undefined && v !== null) {
      params.set(k, String(v));
    }
  }
  const qs = params.toString();
  return qs ? `?${qs}` : '';
}

export async function clearAnalyticsWithQuery(queryClient: QueryClient, profileId = ''): Promise<unknown> {
  const qs = profileId ? `?profileId=${encodeURIComponent(profileId)}` : '';
  const res: unknown = await api.del(`${API_ENDPOINTS.ANALYTICS}${qs}`);
  await queryClient.invalidateQueries({ queryKey: QUERY_KEYS.analyticsRoot });
  return res;
}

export function useAnalyticsSummaryQuery(
  filterSource: MaybeRefOrGetter<AnalyticsFilter> = {},
  options: UseAnalyticsQueryOptions = {},
) {
  const queryClient = options.queryClient || resolveComponentQueryClient();
  const queryKey = computed(() => QUERY_KEYS.analyticsSummary(toValue(filterSource)));
  return useQuery(
    {
      queryKey,
      queryFn: async (): Promise<AnalyticsSummary> => {
        const qs = buildAnalyticsQueryString(toValue(filterSource));
        const res = (await api.get(`${API_ENDPOINTS.ANALYTICS_SUMMARY}${qs}`)) as { data?: AnalyticsSummary };
        return res?.data as AnalyticsSummary;
      },
      staleTime: 5_000,
      placeholderData: keepPreviousData,
      retry: false,
      enabled: options.enabled,
      refetchInterval: options.refetchInterval,
    },
    queryClient,
  );
}

export function useAnalyticsGeoQuery(
  filterSource: MaybeRefOrGetter<AnalyticsFilter> = {},
  options: UseAnalyticsQueryOptions = {},
) {
  const queryClient = options.queryClient || resolveComponentQueryClient();
  const queryKey = computed(() => QUERY_KEYS.analyticsGeo(toValue(filterSource)));
  return useQuery(
    {
      queryKey,
      queryFn: async (): Promise<AnalyticsGeoResult> => {
        const qs = buildAnalyticsQueryString(toValue(filterSource));
        const res = (await api.get(`${API_ENDPOINTS.ANALYTICS_GEO}${qs}`)) as { data?: AnalyticsGeoResult };
        return res?.data || { countries: [], cities: [] };
      },
      staleTime: 5_000,
      placeholderData: keepPreviousData,
      retry: false,
      enabled: options.enabled,
      refetchInterval: options.refetchInterval,
    },
    queryClient,
  );
}

export function useAnalyticsRecentQuery(
  filterSource: MaybeRefOrGetter<AnalyticsFilter> = {},
  limit = 50,
  options: UseAnalyticsQueryOptions = {},
) {
  const queryClient = options.queryClient || resolveComponentQueryClient();
  const queryKey = computed(() => QUERY_KEYS.analyticsRecent(toValue(filterSource), limit));
  return useQuery(
    {
      queryKey,
      queryFn: async (): Promise<AnalyticsEvent[]> => {
        const qs = buildAnalyticsQueryString(toValue(filterSource), { limit });
        const res = (await api.get(`${API_ENDPOINTS.ANALYTICS_RECENT}${qs}`)) as { data?: AnalyticsEvent[] };
        return Array.isArray(res?.data) ? res.data : [];
      },
      staleTime: 5_000,
      placeholderData: keepPreviousData,
      retry: false,
      enabled: options.enabled,
      refetchInterval: options.refetchInterval,
    },
    queryClient,
  );
}

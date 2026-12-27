import { computed, type MaybeRefOrGetter, toValue } from 'vue';
import { keepPreviousData, type QueryClient, useQuery } from '@tanstack/vue-query';
import { api } from '@/lib/http.js';
import { API_ENDPOINTS } from '@/constants/api-endpoints.js';
import {
  type AnalyticsEventsFilter,
  type AnalyticsFilter,
  QUERY_KEYS,
  resolveComponentQueryClient,
} from '@/lib/query-client.js';

export type AnalyticsRange = '1h' | '24h' | '7d' | '30d' | 'all';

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
  sourceCount?: number;
  successCount?: number;
  failCount?: number;
}

export interface AnalyticsEventsPage {
  items: AnalyticsEvent[];
  total: number;
  page: number;
  pageSize: number;
  totalPages: number;
}

export interface ClearAnalyticsOptions {
  profileId?: string;
  profileName?: string;
  resetCounts?: boolean;
}

export interface UseAnalyticsQueryOptions {
  enabled?: MaybeRefOrGetter<boolean>;
  refetchInterval?: MaybeRefOrGetter<number | false>;
  queryClient?: QueryClient;
}

function buildAnalyticsQueryString(
  filter: AnalyticsEventsFilter = {},
  extra: Record<string, string | number> = {},
): string {
  const params = new URLSearchParams();
  if (filter.profileId) params.set('profileId', filter.profileId);
  if (filter.profileName) params.set('profileName', filter.profileName);
  if (filter.shareId) params.set('shareId', filter.shareId);
  if (filter.shareMode) params.set('shareMode', filter.shareMode);
  if (filter.range) params.set('range', filter.range);
  if (filter.outcome && filter.outcome !== 'all') params.set('outcome', filter.outcome);
  if (filter.clientKind && filter.clientKind !== 'all') params.set('clientKind', filter.clientKind);
  if (filter.rejectReason) params.set('rejectReason', filter.rejectReason);
  if (filter.q) params.set('q', filter.q);
  if (filter.page && filter.page > 0) params.set('page', String(filter.page));
  if (filter.pageSize && filter.pageSize > 0) params.set('pageSize', String(filter.pageSize));
  for (const [k, v] of Object.entries(extra)) {
    if (v !== '' && v !== undefined && v !== null) {
      params.set(k, String(v));
    }
  }
  const qs = params.toString();
  return qs ? `?${qs}` : '';
}

export async function clearAnalyticsWithQuery(
  queryClient: QueryClient,
  profileIdOrOptions: string | ClearAnalyticsOptions = '',
): Promise<unknown> {
  const opts: ClearAnalyticsOptions =
    typeof profileIdOrOptions === 'string' ? { profileId: profileIdOrOptions } : profileIdOrOptions || {};
  const params = new URLSearchParams();
  if (opts.profileId) params.set('profileId', opts.profileId);
  if (opts.profileName) params.set('profileName', opts.profileName);
  if (opts.resetCounts === false) params.set('resetCounts', 'false');
  const qs = params.toString();
  const res: unknown = await api.del(qs ? `${API_ENDPOINTS.ANALYTICS}?${qs}` : API_ENDPOINTS.ANALYTICS);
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
      refetchIntervalInBackground: false,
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
      refetchIntervalInBackground: false,
    },
    queryClient,
  );
}

export function useAnalyticsEventsQuery(
  filterSource: MaybeRefOrGetter<AnalyticsEventsFilter> = {},
  options: UseAnalyticsQueryOptions = {},
) {
  const queryClient = options.queryClient || resolveComponentQueryClient();
  const queryKey = computed(() => QUERY_KEYS.analyticsEvents(toValue(filterSource)));
  return useQuery(
    {
      queryKey,
      queryFn: async (): Promise<AnalyticsEventsPage> => {
        const filter = toValue(filterSource);
        const page = filter.page && filter.page > 0 ? filter.page : 1;
        const pageSize = filter.pageSize && filter.pageSize > 0 ? filter.pageSize : 50;
        const qs = buildAnalyticsQueryString(filter);
        const res = (await api.get(`${API_ENDPOINTS.ANALYTICS_EVENTS}${qs}`)) as {
          data?: Partial<AnalyticsEventsPage> | AnalyticsEvent[];
        };
        const raw = res?.data;
        if (Array.isArray(raw)) {
          return {
            items: raw,
            total: raw.length,
            page: 1,
            pageSize,
            totalPages: Math.max(1, Math.ceil(raw.length / pageSize)),
          };
        }
        const items = Array.isArray(raw?.items) ? raw.items : [];
        const total = typeof raw?.total === 'number' ? raw.total : items.length;
        const resolvedPage = typeof raw?.page === 'number' && raw.page > 0 ? raw.page : page;
        const resolvedSize = typeof raw?.pageSize === 'number' && raw.pageSize > 0 ? raw.pageSize : pageSize;
        const totalPages =
          typeof raw?.totalPages === 'number' && raw.totalPages > 0
            ? raw.totalPages
            : Math.max(1, Math.ceil(total / resolvedSize));
        return {
          items,
          total,
          page: resolvedPage,
          pageSize: resolvedSize,
          totalPages,
        };
      },
      staleTime: 5_000,
      placeholderData: keepPreviousData,
      retry: false,
      enabled: options.enabled,
      refetchInterval: options.refetchInterval,
      refetchIntervalInBackground: false,
    },
    queryClient,
  );
}

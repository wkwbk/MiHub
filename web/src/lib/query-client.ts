import { QueryClient, useQueryClient } from '@tanstack/vue-query';
import type { Pinia } from 'pinia';
import { getActivePinia } from 'pinia';
import type { App } from 'vue';
import { getCurrentInstance } from 'vue';
import { TIMING } from '@/constants/timing.js';

export interface AnalyticsFilter {
  profileId?: string;
  shareId?: string;
  range?: string;
  outcome?: string;
  clientKind?: string;
}

export interface AnalyticsEventsFilter extends AnalyticsFilter {
  profileName?: string;
  shareMode?: string;
  rejectReason?: string;
  q?: string;
  page?: number;
  pageSize?: number;
}

export interface ManualNodesPageQueryKeyParams {
  page?: number;
  pageSize?: number;
  q?: string;
  tags?: string[];
  protocol?: string;
  country?: string;
  network?: string;
}

export const QUERY_KEYS = {
  appData: ['app', 'data'] as const,
  settings: ['app', 'settings'] as const,
  ruleTemplates: ['app', 'ruleTemplates'] as const,
  publicProfiles: ['public', 'profiles'] as const,
  profileShares: (profileId: string) => ['app', 'profileShares', profileId] as const,
  manualNodesRoot: ['app', 'manualNodes'] as const,
  manualNodesPage: (params: ManualNodesPageQueryKeyParams = {}) =>
    [
      'app',
      'manualNodes',
      params.page ?? 1,
      params.pageSize ?? 24,
      (params.q || '').trim(),
      [...(params.tags || [])].join(','),
      (params.protocol || '').trim().toLowerCase(),
      (params.country || '').trim().toUpperCase(),
      (params.network || '').trim().toLowerCase(),
    ] as const,
  members: ['app', 'members'] as const,
  logsRoot: ['app', 'logs'] as const,
  logsSystem: ['app', 'logs', 'system'] as const,
  logsWorkers: ['app', 'logs', 'workers'] as const,
  logsWorkerDetail: (workerId: string) => ['app', 'logs', 'worker', workerId] as const,
  logsAudit: ['app', 'logs', 'audit'] as const,
  logsErrors: ['app', 'logs', 'errors'] as const,
  analyticsRoot: ['app', 'analytics'] as const,
  analyticsSummary: (filter: AnalyticsFilter = {}) =>
    [
      'app',
      'analytics',
      'summary',
      filter?.profileId || '',
      filter?.shareId || '',
      filter?.range || '24h',
      filter?.outcome || '',
      filter?.clientKind || '',
    ] as const,
  analyticsGeo: (filter: AnalyticsFilter = {}) =>
    [
      'app',
      'analytics',
      'geo',
      filter?.profileId || '',
      filter?.shareId || '',
      filter?.range || '24h',
      filter?.outcome || '',
      filter?.clientKind || '',
    ] as const,
  analyticsEvents: (filter: AnalyticsEventsFilter = {}) =>
    [
      'app',
      'analytics',
      'events',
      filter?.profileId || '',
      filter?.profileName || '',
      filter?.shareId || '',
      filter?.shareMode || '',
      filter?.range || '24h',
      filter?.outcome || '',
      filter?.clientKind || '',
      filter?.rejectReason || '',
      filter?.q || '',
      filter?.page ?? 1,
      filter?.pageSize ?? 50,
    ] as const,
  githubRelease: (repo: string) => ['github', 'release', repo] as const,
  webdavRemoteFiles: ['app', 'webdav', 'remoteFiles'] as const,
  r2RemoteFiles: ['app', 'r2', 'remoteFiles'] as const,
  agentConfig: ['app', 'agent', 'config'] as const,
  agentProbeCores: ['app', 'agent', 'probeCores'] as const,
  agentDomainsCerts: ['app', 'agent', 'domainsCerts'] as const,
};

export function createAppQueryClient(): QueryClient {
  return new QueryClient({
    defaultOptions: {
      queries: {
        staleTime: TIMING.CACHE_TTL_MS,
        gcTime: TIMING.CACHE_TTL_MS * 2,
        retry: false,
        refetchOnWindowFocus: false,
      },
      mutations: {
        retry: false,
      },
    },
  });
}

export const appQueryClient = createAppQueryClient();

const piniaQueryClients = new WeakMap<Pinia, QueryClient>();
const appInstanceQueryClients = new WeakMap<App, QueryClient>();

export function bindPiniaQueryClient(pinia: Pinia | null | undefined, queryClient: QueryClient): QueryClient {
  if (pinia && queryClient) {
    piniaQueryClients.set(pinia, queryClient);
  }
  return queryClient;
}

export function resolvePiniaQueryClient(pinia: Pinia | undefined = getActivePinia()): QueryClient {
  if (!pinia) {
    return appQueryClient;
  }
  let client = piniaQueryClients.get(pinia);
  if (!client) {
    client = createAppQueryClient();
    piniaQueryClients.set(pinia, client);
  }
  return client;
}

export function resolveComponentQueryClient(): QueryClient {
  const instance = getCurrentInstance();
  const instanceProvides = (instance as { provides?: Record<PropertyKey, unknown> } | null)?.provides;
  const hasInjectedClient = Boolean(
    instanceProvides?.VUE_QUERY_CLIENT || instance?.appContext?.provides?.VUE_QUERY_CLIENT,
  );
  if (hasInjectedClient) {
    try {
      const injected = useQueryClient();
      if (injected) return injected;
    } catch {}
  }

  const vueApp = instance?.appContext?.app;
  if (vueApp) {
    let appClient = appInstanceQueryClients.get(vueApp);
    if (!appClient) {
      appClient = resolvePiniaQueryClient();
      appInstanceQueryClients.set(vueApp, appClient);
    }
    return appClient;
  }

  return resolvePiniaQueryClient();
}

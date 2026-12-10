import {
  type QueryClient,
  useMutation,
  type UseMutationOptions,
  useQuery,
  type UseQueryOptions,
} from '@tanstack/vue-query';
import type {
  AdvancedBaseConfig,
  CustomVisualRulesConfig,
  ExternalBackendConfig,
  NotificationsConfig,
  SettingsConfig,
  SmartPreset,
  StoreProfileConfig,
  StoreResourceItem,
  TelegramPushConfig,
  TransformMode,
} from '@/core/types.js';
import { api } from '@/lib/http.js';
import { type ApiResult, fetchSettings } from '@/lib/api.js';
import { QUERY_KEYS, resolveComponentQueryClient } from '@/lib/query-client.js';
import { TIMING } from '@/constants/timing.js';
import { API_ENDPOINTS } from '@/constants/api-endpoints.js';
import { DEFAULT_SETTINGS } from '@/constants/default-settings.js';
import { getItemTags, hydrateItemTags } from '@/utils/tags.js';

export type { StoreProfileConfig, StoreResourceItem };

export interface RuleTemplateItem {
  id?: string;
  name?: string;
  description?: string;
  enabled?: boolean;
  content?: string;

  [key: string]: unknown;
}

type KnownKeys<T> = {
  [K in keyof T as string extends K ? never : number extends K ? never : K]: T[K];
};

type DefaultSettingsShape = Omit<
  typeof DEFAULT_SETTINGS,
  | 'mergeExpireStrategy'
  | 'subFetchLimitMode'
  | 'subPortalMode'
  | 'dnsMode'
  | 'defaultMultiSocksListen'
  | 'transformMode'
  | 'smartPreset'
  | 'customVisualRules'
  | 'advancedBaseConfig'
  | 'externalBackend'
  | 'tokenAutoRotate'
  | 'disguise'
  | 'defaultPrefixSettings'
  | 'announcement'
  | 'guestbook'
  | 'webdavBackup'
  | 'r2Backup'
  | 'externalApi'
  | 'shortLink'
  | 'github'
  | 'turnstile'
  | 'notifications'
  | 'telegramPushConfig'
  | 'customPage'
  | 'portalCustomPage'
  | 'regionOverrides'
  | 'defaultOperators'
>;

export type AppSettingsConfig = Omit<
  KnownKeys<SettingsConfig>,
  | 'notifications'
  | 'telegramPushConfig'
  | 'mergeExpireStrategy'
  | 'subFetchLimitMode'
  | 'subPortalMode'
  | 'dnsMode'
  | 'defaultMultiSocksListen'
  | 'transformMode'
  | 'smartPreset'
  | 'customVisualRules'
  | 'advancedBaseConfig'
  | 'externalBackend'
> &
  DefaultSettingsShape & {
    mergeExpireStrategy?: 'max' | 'min';
    subFetchLimitMode?: 'cache' | 'strict';
    subPortalMode?: 'portal' | 'redirect' | 'raw';
    dnsMode?: 'clean' | 'polluted';
    defaultMultiSocksListen?: '127.0.0.1' | '0.0.0.0';
    transformMode?: TransformMode;
    smartPreset?: SmartPreset;
    customVisualRules?: CustomVisualRulesConfig;
    advancedBaseConfig?: AdvancedBaseConfig;
    externalBackend?: ExternalBackendConfig;
    panelBasePath?: string;
    prefixConfig?: unknown;
    prependSubName?: unknown;
    publicLinks?: unknown;
    publicCores?: unknown;
    notifications?: NotificationsConfig;
    telegramPushConfig?: TelegramPushConfig;
    configVersion?: number;
    [key: string]: unknown;
  };

export interface AppDataSnapshot {
  resources: StoreResourceItem[];
  profiles: StoreProfileConfig[];
  ruleTemplates: RuleTemplateItem[];
  config: AppSettingsConfig;
}

export interface RawAppDataPayload {
  resources?: StoreResourceItem[];
  profiles?: StoreProfileConfig[];
  ruleTemplates?: RuleTemplateItem[];
  config?: Partial<AppSettingsConfig> | null;
  error?: string;

  [key: string]: unknown;
}

export interface SaveSettingsResponse {
  success?: boolean;
  status?: number;
  message?: string;
  error?: string;
  code?: string;
  configVersion?: number;
  data?: Partial<AppSettingsConfig>;
}

export interface UseAppDataQueryOptions extends Omit<
  UseQueryOptions<AppDataSnapshot | null, Error, AppDataSnapshot | null, typeof QUERY_KEYS.appData>,
  'queryKey' | 'queryFn'
> {
  queryClient?: QueryClient;
}

export interface SaveSettingsMutationVariables {
  settings: Partial<AppSettingsConfig>;
  preferencesOnly?: boolean;
  currentConfig?: Partial<AppSettingsConfig>;
}

export interface UseSaveSettingsMutationOptions extends Omit<
  UseMutationOptions<SaveSettingsResponse, Error, SaveSettingsMutationVariables>,
  'mutationFn'
> {
  queryClient?: QueryClient;
}

function isPlainRecord(value: unknown): value is Record<string, unknown> {
  return Boolean(value) && typeof value === 'object' && !Array.isArray(value);
}

function normalizeAppDataSnapshot(
  rawData: RawAppDataPayload | null | undefined,
  fallbackConfig: Partial<AppSettingsConfig> | null = null,
): AppDataSnapshot | null {
  if (!isPlainRecord(rawData)) return null;

  const rawResources = Array.isArray(rawData.resources) ? rawData.resources : [];
  const rawProfiles = Array.isArray(rawData.profiles) ? rawData.profiles : [];
  const resources = rawResources.map((sub) => hydrateItemTags({ ...sub, isUpdating: false }));
  const profiles = rawProfiles.map((profile) => ({
    ...profile,
    tags: getItemTags(profile),
  }));
  const ruleTemplates = Array.isArray(rawData.ruleTemplates) ? rawData.ruleTemplates : [];
  const config = (
    isPlainRecord(rawData.config)
      ? { ...DEFAULT_SETTINGS, ...rawData.config }
      : isPlainRecord(fallbackConfig)
        ? { ...DEFAULT_SETTINGS, ...fallbackConfig }
        : { ...DEFAULT_SETTINGS }
  ) as AppSettingsConfig;

  return {
    resources,
    profiles,
    ruleTemplates,
    config,
  };
}

async function fetchNormalizedAppData(): Promise<AppDataSnapshot | null> {
  const rawData = await fetchAppDataPayload();
  return normalizeAppDataSnapshot(rawData);
}

async function fetchAppDataPayload(): Promise<RawAppDataPayload> {
  const data: unknown = await api.get(API_ENDPOINTS.DATA);
  if (isPlainRecord(data) && data.authenticated === false) {
    if (typeof window !== 'undefined' && typeof window.dispatchEvent === 'function') {
      window.dispatchEvent(new CustomEvent('mihub:unauthorized', { detail: { url: API_ENDPOINTS.DATA } }));
    }
    const authError = new Error(
      typeof data.message === 'string' && data.message ? data.message : 'Not logged in',
    ) as Error & { status?: number };
    authError.status = 401;
    throw authError;
  }
  if (isPlainRecord(data) && typeof data.error === 'string' && data.error) {
    throw new Error(data.error);
  }
  return (isPlainRecord(data) ? data : {}) as RawAppDataPayload;
}

export function hydrateAppDataInQueryClient(
  queryClient: QueryClient | null | undefined,
  rawData: RawAppDataPayload | null | undefined,
  fallbackConfig: Partial<AppSettingsConfig> | null = null,
): AppDataSnapshot | null {
  const normalized = normalizeAppDataSnapshot(rawData, fallbackConfig);
  if (!normalized) return null;
  if (queryClient) {
    queryClient.setQueryData(QUERY_KEYS.appData, normalized);
  }
  return normalized;
}

/**
 * 将细粒度资源变更后的最新列表同步回 Vue Query 缓存。
 */
export function syncAppDataSnapshotToCache(
  queryClient: QueryClient | null | undefined,
  patch: {
    resources?: StoreResourceItem[];
    profiles?: StoreProfileConfig[];
    config?: Partial<AppSettingsConfig>;
  },
): void {
  const current = queryClient?.getQueryData<AppDataSnapshot>(QUERY_KEYS.appData);

  const nextSnapshot: AppDataSnapshot = {
    resources: patch.resources
      ? patch.resources.map((sub) => hydrateItemTags({ ...sub, isUpdating: false }))
      : (current?.resources ?? []),
    profiles: patch.profiles
      ? patch.profiles.map((profile) => ({ ...profile, tags: getItemTags(profile) }))
      : (current?.profiles ?? []),
    ruleTemplates: current?.ruleTemplates ?? [],
    config: (patch.config
      ? { ...DEFAULT_SETTINGS, ...current?.config, ...patch.config }
      : current?.config || { ...DEFAULT_SETTINGS }) as AppSettingsConfig,
  };

  if (queryClient) {
    queryClient.setQueryData(QUERY_KEYS.appData, nextSnapshot);
  }
}

export async function fetchAppDataWithQueryClient(
  queryClient: QueryClient,
  { forceRefresh = false }: { forceRefresh?: boolean } = {},
): Promise<{ data: AppDataSnapshot | null; fromCache: boolean }> {
  let fetched = false;
  const normalized = await queryClient.fetchQuery({
    queryKey: QUERY_KEYS.appData,
    staleTime: forceRefresh ? 0 : TIMING.CACHE_TTL_MS,
    queryFn: async () => {
      fetched = true;
      return fetchNormalizedAppData();
    },
  });

  return { data: normalized, fromCache: !fetched };
}

export async function saveSettingsWithQueryClient(
  queryClient: QueryClient,
  newSettings: Partial<AppSettingsConfig>,
  {
    preferencesOnly = false,
    currentConfig,
    force = false,
  }: { preferencesOnly?: boolean; currentConfig?: Partial<AppSettingsConfig>; force?: boolean } = {},
): Promise<SaveSettingsResponse> {
  await queryClient.cancelQueries({ queryKey: QUERY_KEYS.appData });
  await queryClient.cancelQueries({ queryKey: QUERY_KEYS.settings });
  const previousSnapshot = queryClient.getQueryData<AppDataSnapshot>(QUERY_KEYS.appData);
  const cachedSettings = queryClient.getQueryData<Record<string, unknown>>(QUERY_KEYS.settings);

  const payload: Partial<AppSettingsConfig> & { force?: boolean } = { ...newSettings };
  if (!preferencesOnly && !force && payload.configVersion === undefined) {
    const knownVersion =
      typeof currentConfig?.configVersion === 'number'
        ? currentConfig.configVersion
        : typeof cachedSettings?.configVersion === 'number'
          ? cachedSettings.configVersion
          : undefined;
    if (typeof knownVersion === 'number' && Number.isInteger(knownVersion) && knownVersion > 0) {
      payload.configVersion = knownVersion;
    }
  }
  if (force) {
    payload.force = true;
  }

  if (previousSnapshot) {
    queryClient.setQueryData(QUERY_KEYS.appData, {
      ...previousSnapshot,
      config: { ...previousSnapshot.config, ...newSettings } as AppSettingsConfig,
    });
  }

  try {
    const rawResult: unknown = await api.patch(
      API_ENDPOINTS.SETTINGS,
      payload,
      preferencesOnly ? { headers: { 'X-MiHub-Save-Scope': 'preferences' } } : {},
    );
    const result = (isPlainRecord(rawResult) ? rawResult : {}) as SaveSettingsResponse;
    if (!result.success) {
      throw new Error(result.message || 'Failed to save settings');
    }
    const mergedPatch: Partial<AppSettingsConfig> = {
      ...newSettings,
      ...(isPlainRecord(result.data) ? (result.data as Partial<AppSettingsConfig>) : {}),
      ...(typeof result.configVersion === 'number' ? { configVersion: result.configVersion } : {}),
    };
    const latestSettings = queryClient.getQueryData<Record<string, unknown>>(QUERY_KEYS.settings) ?? cachedSettings;
    if (latestSettings) {
      queryClient.setQueryData(QUERY_KEYS.settings, { ...latestSettings, ...mergedPatch });
    }
    const latestSnapshot = queryClient.getQueryData<AppDataSnapshot>(QUERY_KEYS.appData) ?? previousSnapshot;
    if (latestSnapshot) {
      queryClient.setQueryData(QUERY_KEYS.appData, {
        ...latestSnapshot,
        config: { ...latestSnapshot.config, ...mergedPatch } as AppSettingsConfig,
      });
    }
    return result;
  } catch (error: unknown) {
    if (previousSnapshot !== undefined) {
      const latestSnapshot = queryClient.getQueryData<AppDataSnapshot>(QUERY_KEYS.appData);
      if (latestSnapshot) {
        queryClient.setQueryData(QUERY_KEYS.appData, {
          ...latestSnapshot,
          config: previousSnapshot.config,
        });
      } else {
        queryClient.setQueryData(QUERY_KEYS.appData, previousSnapshot);
      }
    }
    const errRecord = isPlainRecord(error) ? error : null;
    const errPayload = errRecord && isPlainRecord(errRecord.data) ? errRecord.data : null;
    const isConflict =
      errRecord?.status === 409 || errPayload?.code === 'VERSION_CONFLICT' || errRecord?.code === 'VERSION_CONFLICT';
    if (isConflict) {
      if (errPayload && isPlainRecord(errPayload.data)) {
        syncSettingsSnapshotToCache(queryClient, errPayload.data as Partial<AppSettingsConfig>);
      }
      void queryClient.invalidateQueries({ queryKey: QUERY_KEYS.settings });
      void queryClient.invalidateQueries({ queryKey: QUERY_KEYS.appData });
    }
    throw error;
  }
}

export async function fetchSettingsWithQueryClient(
  queryClient: QueryClient,
  options: { force?: boolean } = {},
): Promise<ApiResult<Record<string, unknown>>> {
  const { force = false } = options;
  if (force) {
    await queryClient.invalidateQueries({ queryKey: QUERY_KEYS.settings });
  }
  try {
    const data = await queryClient.fetchQuery({
      queryKey: QUERY_KEYS.settings,
      staleTime: force ? 0 : TIMING.CACHE_TTL_MS,
      queryFn: async (): Promise<Record<string, unknown>> => {
        const result = await fetchSettings();
        if (!result.success) {
          throw result;
        }
        return result.data;
      },
    });
    return { success: true, data };
  } catch (error: unknown) {
    if (isPlainRecord(error) && error.success === false && typeof error.error === 'string') {
      return {
        success: false,
        error: error.error,
        errorType: typeof error.errorType === 'string' ? error.errorType : 'unknown',
        ...(typeof error.message === 'string' ? { message: error.message } : {}),
        ...(typeof error.status === 'number' || error.status === null ? { status: error.status } : {}),
        ...(typeof error.code === 'string' ? { code: error.code } : {}),
        ...('data' in error ? { data: error.data } : {}),
      };
    }
    return {
      success: false,
      error: error instanceof Error ? error.message : 'Failed to fetch settings',
      errorType: 'unknown',
    };
  }
}

export function syncSettingsSnapshotToCache(
  queryClient: QueryClient | null | undefined,
  savedSettings: Partial<AppSettingsConfig>,
): void {
  if (queryClient) {
    const existingSettings = queryClient.getQueryData<Record<string, unknown>>(QUERY_KEYS.settings);
    queryClient.setQueryData(QUERY_KEYS.settings, {
      ...existingSettings,
      ...savedSettings,
    });

    const currentAppData = queryClient.getQueryData<AppDataSnapshot>(QUERY_KEYS.appData);
    if (currentAppData) {
      queryClient.setQueryData(QUERY_KEYS.appData, {
        ...currentAppData,
        config: { ...currentAppData.config, ...savedSettings } as AppSettingsConfig,
      });
    }
  }
}

export async function fetchRuleTemplatesWithQueryClient(
  queryClient: QueryClient,
  options: { force?: boolean } = {},
): Promise<RuleTemplateItem[]> {
  const { force = false } = options;
  if (force) {
    await queryClient.invalidateQueries({ queryKey: QUERY_KEYS.ruleTemplates });
  }
  const result = await queryClient.fetchQuery({
    queryKey: QUERY_KEYS.ruleTemplates,
    staleTime: force ? 0 : TIMING.CACHE_TTL_MS,
    queryFn: async (): Promise<RuleTemplateItem[]> => {
      const response: unknown = await api.get(API_ENDPOINTS.RULE_TEMPLATES);
      const data = isPlainRecord(response) ? response.data : undefined;
      return Array.isArray(data) ? (data as RuleTemplateItem[]) : [];
    },
  });
  const currentAppData = queryClient.getQueryData<AppDataSnapshot>(QUERY_KEYS.appData);
  if (currentAppData) {
    queryClient.setQueryData(QUERY_KEYS.appData, {
      ...currentAppData,
      ruleTemplates: result,
    });
  }
  return result;
}

export async function saveRuleTemplatesWithQueryClient(
  queryClient: QueryClient,
  templates: RuleTemplateItem[],
): Promise<RuleTemplateItem[]> {
  const rawResult: unknown = await api.post(API_ENDPOINTS.RULE_TEMPLATES, { templates });
  const result = isPlainRecord(rawResult) ? rawResult : {};
  if (!result.success) {
    throw new Error(typeof result.message === 'string' ? result.message : 'Failed to save rule templates');
  }
  const savedList = Array.isArray(result.data) ? (result.data as RuleTemplateItem[]) : [];
  queryClient.setQueryData(QUERY_KEYS.ruleTemplates, savedList);
  const currentAppData = queryClient.getQueryData<AppDataSnapshot>(QUERY_KEYS.appData);
  if (currentAppData) {
    queryClient.setQueryData(QUERY_KEYS.appData, {
      ...currentAppData,
      ruleTemplates: savedList,
    });
  }
  return savedList;
}

export function clearAppDataQueryCache(queryClient?: QueryClient | null): void {
  if (queryClient) {
    queryClient.clear();
  }
}

/**
 * 声明式 TanStack Vue Query Hooks（供视图或组件直接使用）
 */
export function useAppDataQuery(options: UseAppDataQueryOptions = {}) {
  const queryClient = options.queryClient || resolveComponentQueryClient();
  return useQuery(
    {
      queryKey: QUERY_KEYS.appData,
      queryFn: fetchNormalizedAppData,
      ...options,
    },
    queryClient,
  );
}

export function useSaveSettingsMutation(options: UseSaveSettingsMutationOptions = {}) {
  const queryClient = options.queryClient || resolveComponentQueryClient();
  return useMutation(
    {
      mutationFn: ({ settings, preferencesOnly = false, currentConfig = {} }: SaveSettingsMutationVariables) =>
        saveSettingsWithQueryClient(queryClient, settings, { preferencesOnly, currentConfig }),
      ...options,
    },
    queryClient,
  );
}

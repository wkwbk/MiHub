import type {
  OperatorTraceResult,
  ParseSubscriptionResponse,
  ProfileConfig,
  ProfileSelfHostedSource,
  ProfileShareIPItem,
  ProfileShareItem,
  ProfileSharePayload,
  R2BackupConfig,
  RemoteBackupFile,
  SelfHostedSourcePreviewResult,
  SubscriptionItem,
  SubscriptionUserInfo,
  WebdavBackupConfig,
} from '@/core/types.js';
import type { UserSpec } from '@/components/agents/types.js';
import {
  API_ENDPOINTS,
  MEMBERS_PATHS,
  PROFILE_MEMBERS_PATHS,
  PROFILE_SHARES_PATHS,
} from '@/constants/api-endpoints.js';
import { api, APIError, downloadProtectedFile } from '@/lib/http.js';
import { t } from '@/i18n/index.js';
import { extractErrorMessage } from '@/utils/error-handler.js';

export type ApiErrorType = 'auth' | 'server' | 'timeout' | 'network' | 'validation' | 'unknown';

export interface ApiFailureResult {
  success: false;
  error: string;
  errorType: ApiErrorType | string;
  status?: number | null;
  code?: string;
  data?: unknown;
}

export interface ApiSuccessResult<T = Record<string, unknown>> {
  success: true;
  data: T;
}

export type ApiResult<T = Record<string, unknown>> = ApiSuccessResult<T> | ApiFailureResult;

export interface NodeCountPayload {
  nodeCount?: number;
  userInfo?: SubscriptionUserInfo;

  [key: string]: unknown;
}

export interface CreateShortLinkParams {
  url: string;
  slug?: string;
  profileId?: string;
  shareId?: string;
  saveToProfile?: boolean;
}

export interface ShortLinkResult {
  success?: boolean;
  shortUrl?: string;
  savedToProfile?: boolean;
  profile?: ProfileConfig;
  message?: string;
  error?: string;

  [key: string]: unknown;
}

export interface ConnectionTestResult {
  success?: boolean;
  available?: boolean;
  message?: string;
  error?: string;
  endpoint?: string;
  elapsedMs?: number;

  [key: string]: unknown;
}

export interface RemoteBackupActionResponse {
  success?: boolean;
  message?: string;
  error?: string;
  timestamp?: string;
  file?: string;
  size?: number;
  sqliteFile?: string;
  sqliteSize?: number;
  kind?: 'json' | 'sqlite';
  configVersion?: number;
  panelBasePath?: string;
  sessionRefreshed?: boolean;
}

export interface RemoteRunBackupParams {
  scope?: string;
  includeAgentState?: boolean;
  includeSqliteBackup?: boolean;
}

export interface RemoteBackupListResponse {
  success?: boolean;
  data?: RemoteBackupFile[];
  message?: string;
  error?: string;
}

export interface LocalBackupExportParams {
  scope?: string;
  encrypted?: boolean;
  password?: string;
  includeAccessLogs?: boolean;
  includeAgentState?: boolean;
}

export interface BackupExportResponse {
  success?: boolean;
  encrypted?: boolean;
  message?: string;
  error?: string;
  exportData?: {
    scope?: string;
    encrypted?: boolean;
    [key: string]: unknown;
  };
}

export interface BackupRestoreResponse {
  success?: boolean;
  message?: string;
  error?: string;
  panelBasePath?: string;
  sessionRefreshed?: boolean;
}

export interface TelegramActionApiResponse {
  success?: boolean;
  mode?: 'polling' | 'webhook';
  message?: string;
  error?: string;
  detail?: unknown;
  webhook?: {
    skipped?: boolean;
    [key: string]: unknown;
  };

  [key: string]: unknown;
}

export interface RotateTokenResponse {
  success?: boolean;
  message?: string;
  data?: {
    myToken?: string;
    rotatedAt?: string;
    notifyQueued?: boolean;
    configVersion?: number;
  };
}

export interface GuestbookManageItem {
  id: string;
  status: string;
  reply?: string;
  replyAt?: string | null;
  nickname?: string;
  content?: string;
  type?: string;
  isVisible?: boolean;
  createdAt?: string;

  [key: string]: unknown;
}

export interface GuestbookListResponse {
  success?: boolean;
  data?: GuestbookManageItem[];
  message?: string;
}

export interface GuestbookActionResponse {
  success?: boolean;
  data?: GuestbookManageItem;
  message?: string;
}

export interface FetchExternalApiResponse {
  success?: boolean;
  error?: string;
  content?: string;
}

export interface ReleaseMetaResponse {
  tag_name?: string;
  published_at?: string;
  html_url?: string;
  name?: string;
  rate_limited?: boolean;
  not_found?: boolean;

  [key: string]: unknown;
}

export interface AppStoreBatchQuery {
  id: string;
  country?: string;
}

export interface ReleasesBatchPayload {
  repos?: string[];
  appStoreIds?: AppStoreBatchQuery[];
}

export interface ReleasesBatchResponse {
  github?: Record<string, ReleaseMetaResponse>;
  appstore?: Record<string, ReleaseMetaResponse>;
}

function isApiErrorInstance(error: unknown): error is APIError {
  return typeof APIError === 'function' && error instanceof APIError;
}

/**
 * 统一的 API 错误处理辅助函数
 * @param error - 错误对象
 * @param context - 错误上下文
 * @returns 标准错误响应
 */
function handleApiError(error: unknown, context = ''): ApiFailureResult {
  console.error(`[API Error - ${context}]`, error);

  let errorType: ApiErrorType = 'unknown';
  let errorMessage = t('subscriptions.unknownError');
  let status: number | null = null;
  let code: string | undefined;
  let data: unknown;

  if (isApiErrorInstance(error)) {
    status = error.status;
    if (error.data && typeof error.data === 'object') {
      data = error.data;
      if (typeof error.data.code === 'string' && error.data.code) {
        code = error.data.code;
      }
    }
    if (error.status === 401) {
      errorType = 'auth';
      errorMessage = t('settings.authFailedRelogin');
    } else {
      errorType = 'server';
      const message = error.message || `HTTP ${error.status}`;
      errorMessage = formatHttpErrorMessage(error.status, message);
    }
  } else if (error instanceof Error) {
    if (error.name === 'AbortError') {
      errorType = 'timeout';
      errorMessage = t('settings.requestTimeout');
    } else if (error.name === 'TypeError' && error.message.includes('fetch')) {
      errorType = 'network';
      errorMessage = t('settings.networkFailedGeneric');
    } else if (error.message.includes('HTTP')) {
      errorType = 'server';
      errorMessage = error.message;
    } else if (error.name === 'SyntaxError') {
      errorType = 'server';
      errorMessage = t('settings.serverResponseInvalid');
    } else {
      errorMessage = error.message || t('settings.operationFailed');
    }
  } else if (typeof error === 'string' && error) {
    errorMessage = error;
  } else {
    errorMessage = t('settings.operationFailed');
  }

  return {
    success: false,
    error: errorMessage,
    errorType,
    status,
    ...(code !== undefined ? { code } : {}),
    ...(data !== undefined ? { data } : {}),
  };
}

function extractHttpStatus(message = ''): number | null {
  const match = String(message).match(/HTTP\s+(\d{3})/i);
  return match ? Number(match[1]) : null;
}

function formatHttpErrorMessage(status: number | null | undefined, message = ''): string {
  const normalizedMessage = String(message || '').trim();
  if (!status) return normalizedMessage;
  if (new RegExp(`^HTTP\\s+${status}\\b`, 'i').test(normalizedMessage)) {
    return normalizedMessage;
  }
  return `HTTP ${status}: ${normalizedMessage || `HTTP ${status}`}`;
}

function normalizeApiFailure(
  data: Record<string, unknown> | null | undefined,
  fallbackMessage = t('settings.operationFailed'),
): ApiFailureResult {
  const rawError = data?.error;
  const error = (typeof rawError === 'string' && rawError) || fallbackMessage;
  const rawStatus = data?.status;
  const status = typeof rawStatus === 'number' ? rawStatus : extractHttpStatus(error);
  const rawErrorType = data?.errorType;
  const errorType = typeof rawErrorType === 'string' && rawErrorType ? rawErrorType : status ? 'server' : 'unknown';

  return {
    success: false,
    error,
    errorType,
    status,
    data,
  };
}

export async function fetchInitialData(): Promise<ApiResult<Record<string, unknown>>> {
  try {
    const data = await api.get<Record<string, unknown>>(API_ENDPOINTS.DATA, { timeoutMs: 8000 });

    // 检查新的认证状态响应 (200 OK with authenticated: false)
    if (data && data.authenticated === false) {
      return { success: false, error: t('settings.authFailedRelogin'), errorType: 'auth' };
    }

    return { success: true, data };
  } catch (error) {
    return handleApiError(error, 'fetchInitialData');
  }
}

export async function login(
  password: string,
  turnstileToken = '',
  totpCode = '',
  preAuthToken = '',
): Promise<ApiResult<Record<string, unknown>>> {
  try {
    const payload: {
      password?: string;
      turnstileToken?: string;
      totpCode?: string;
      preAuthToken?: string;
    } = {};
    if (preAuthToken) {
      payload.preAuthToken = preAuthToken;
    } else {
      payload.password = password;
    }
    if (turnstileToken) {
      payload.turnstileToken = turnstileToken;
    }
    if (totpCode) {
      payload.totpCode = totpCode;
    }
    const data = await api.post<Record<string, unknown>>(API_ENDPOINTS.LOGIN, payload);
    return { success: true, data };
  } catch (error) {
    if (isApiErrorInstance(error) && (error.status === 401 || error.status === 400)) {
      return {
        success: false,
        error: (typeof error.data?.error === 'string' && error.data.error) || t('settings.loginFailed'),
        errorType: error.status === 401 ? 'auth' : 'validation',
        code: typeof error.data?.code === 'string' ? error.data.code : undefined,
        data: error.data,
      };
    }
    return handleApiError(error, 'login');
  }
}

export async function logoutSession(): Promise<void> {
  await api.post(API_ENDPOINTS.LOGOUT);
}

export async function fetchNodeCount(
  subUrl: string,
  fetchProxy = '',
  plusAsSpace = false,
  userAgent = '',
  options: {
    subscriptionId?: string;
    persist?: boolean;
    customHeaders?: Record<string, string>;
    signal?: AbortSignal;
    timeoutMs?: number;
  } = {},
): Promise<ApiResult<NodeCountPayload>> {
  try {
    const payload: {
      url: string;
      fetchProxy?: string;
      plusAsSpace?: boolean;
      customUserAgent?: string;
      customHeaders?: Record<string, string>;
      subscriptionId?: string;
      persist?: boolean;
    } = { url: subUrl };
    if (options.subscriptionId) {
      payload.subscriptionId = options.subscriptionId;
    }
    if (typeof options.persist === 'boolean') {
      payload.persist = options.persist;
    }
    if (fetchProxy) {
      payload.fetchProxy = fetchProxy;
    }
    if (plusAsSpace) {
      payload.plusAsSpace = true;
    }
    if (userAgent) {
      payload.customUserAgent = userAgent;
    }
    if (options.customHeaders && Object.keys(options.customHeaders).length > 0) {
      payload.customHeaders = options.customHeaders;
    }

    const data = await api.post<Record<string, unknown>>(API_ENDPOINTS.NODE_COUNT, payload, {
      timeoutMs: options.timeoutMs ?? 60000,
      ...(options.signal ? { signal: options.signal } : {}),
    });

    if (data?.success === false) {
      return normalizeApiFailure(data, t('settings.updateNodeInfoFailed'));
    }

    return { success: true, data: data.data as NodeCountPayload }; // data 包含 { nodeCount, userInfo }
  } catch (error) {
    return handleApiError(error, 'fetchNodeCount');
  }
}

export async function fetchSettings(): Promise<ApiResult<Record<string, unknown>>> {
  try {
    const data = await api.get<Record<string, unknown>>(API_ENDPOINTS.SETTINGS);
    return { success: true, data };
  } catch (error) {
    return handleApiError(error, 'fetchSettings');
  }
}

export async function fetchPublicConfig(): Promise<ApiResult<Record<string, unknown>>> {
  try {
    const headers =
      typeof window !== 'undefined' && window.location?.pathname
        ? { 'X-MiHub-Path': window.location.pathname }
        : undefined;
    const data = await api.get<Record<string, unknown>>(API_ENDPOINTS.PUBLIC_CONFIG, {
      timeoutMs: 8000,
      headers,
    });
    return { success: true, data };
  } catch (error) {
    return handleApiError(error, 'fetchPublicConfig');
  }
}

/**
 * 恢复出厂设置（仅限设置项，不删除节点和订阅组）
 * @returns 重置结果
 */
export async function resetSettings(): Promise<Record<string, unknown> | ApiFailureResult> {
  try {
    return await api.post<Record<string, unknown>>(API_ENDPOINTS.SETTINGS_RESET, undefined);
  } catch (error) {
    return handleApiError(error, 'resetSettings');
  }
}

export async function rotateMyToken(): Promise<RotateTokenResponse> {
  return await api.post<RotateTokenResponse>(API_ENDPOINTS.SETTINGS_ROTATE_TOKEN, {});
}

/**
 * 批量更新订阅的节点信息
 * @param subscriptionIds - 要更新的订阅ID数组
 * @param subscriptions - 可选的订阅元数据（支持未保存或刚修改的订阅）
 * @returns 更新结果
 */
export async function batchUpdateNodes(
  subscriptionIds: string[],
  subscriptions: SubscriptionItem[] | Record<string, unknown>[] | null = null,
): Promise<Record<string, unknown> | ApiFailureResult> {
  try {
    const payload: {
      subscriptionIds: string[];
      subscriptions?: SubscriptionItem[] | Record<string, unknown>[];
    } = { subscriptionIds };
    if (Array.isArray(subscriptions) && subscriptions.length > 0) {
      payload.subscriptions = subscriptions;
    }

    const result = await api.post<Record<string, unknown>>(API_ENDPOINTS.BATCH_UPDATE, payload, {
      timeoutMs: 120000,
    });

    if (result?.success === false) {
      return normalizeApiFailure(result, t('settings.batchUpdateFailed'));
    }

    return result;
  } catch (error) {
    return handleApiError(error, 'batchUpdateNodes');
  }
}

export async function fetchGithubLatestRelease(
  repo: string,
  options?: { force?: boolean },
): Promise<ReleaseMetaResponse | ApiFailureResult> {
  try {
    const force = options?.force === true;
    const query = force ? `?repo=${encodeURIComponent(repo)}&refresh=1` : `?repo=${encodeURIComponent(repo)}`;
    return await api.get<ReleaseMetaResponse>(
      `${API_ENDPOINTS.GITHUB_RELEASE}${query}`,
      force ? { cache: 'no-store' } : {},
    );
  } catch (error) {
    return handleApiError(error, 'fetchGithubLatestRelease');
  }
}

export async function fetchReleasesBatch(
  payload: ReleasesBatchPayload,
): Promise<ReleasesBatchResponse | ApiFailureResult> {
  try {
    return await api.post<ReleasesBatchResponse>(API_ENDPOINTS.RELEASES_BATCH, payload);
  } catch (error) {
    return handleApiError(error, 'fetchReleasesBatch');
  }
}

export async function testSubconverterBackend(
  backend: string,
  target = 'clash',
): Promise<ConnectionTestResult | ApiFailureResult> {
  try {
    const data = await api.post<ConnectionTestResult>(
      API_ENDPOINTS.SUBCONVERTER_TEST,
      { backend, target },
      { timeoutMs: 30000 },
    );
    return data;
  } catch (error) {
    return handleApiError(error, 'testSubconverterBackend');
  }
}

export async function testShortLinkConnection(
  shortLink: Record<string, unknown>,
): Promise<ShortLinkResult | ApiFailureResult> {
  try {
    const data = await api.post<ShortLinkResult>(API_ENDPOINTS.SHORTLINK_TEST, { shortLink }, { timeoutMs: 12000 });
    return data;
  } catch (error) {
    return handleApiError(error, 'testShortLinkConnection');
  }
}

export async function createShortLink({
  url,
  slug = '',
  profileId = '',
  shareId = '',
  saveToProfile = false,
}: CreateShortLinkParams): Promise<ShortLinkResult | ApiFailureResult> {
  try {
    const data = await api.post<ShortLinkResult>(
      API_ENDPOINTS.SHORTLINK_CREATE,
      { url, slug, profileId, ...(shareId ? { shareId } : {}), saveToProfile },
      { timeoutMs: 12000 },
    );
    return data;
  } catch (error) {
    return handleApiError(error, 'createShortLink');
  }
}

interface RemoteBackupEndpoints {
  test: string;
  run: string;
  sqlite: string;
  list: string;
  download: string;
  restore: string;
  del: string;
}

function createRemoteBackupApi<TConfig>(configKey: 'webdavBackup' | 'r2Backup', endpoints: RemoteBackupEndpoints) {
  return {
    async testConnection(config: Partial<TConfig>): Promise<RemoteBackupActionResponse> {
      return await api.post<RemoteBackupActionResponse>(endpoints.test, { [configKey]: config });
    },
    async runBackup(params: RemoteRunBackupParams): Promise<RemoteBackupActionResponse> {
      return await api.post<RemoteBackupActionResponse>(endpoints.run, params);
    },
    async runSqliteBackup(): Promise<RemoteBackupActionResponse> {
      return await api.post<RemoteBackupActionResponse>(endpoints.sqlite, {});
    },
    async listBackups(): Promise<RemoteBackupListResponse> {
      return await api.get<RemoteBackupListResponse>(endpoints.list);
    },
    async downloadBackup(file: string): Promise<{ blob: Blob; filename: string }> {
      const url = `${endpoints.download}?file=${encodeURIComponent(file)}`;
      const fallbackName = file.split('/').pop() || 'mihub-backup';
      return await downloadProtectedFile(url, fallbackName);
    },
    async restoreBackup(file: string): Promise<RemoteBackupActionResponse> {
      return await api.post<RemoteBackupActionResponse>(endpoints.restore, { file });
    },
    async deleteBackup(file: string): Promise<RemoteBackupActionResponse> {
      return await api.post<RemoteBackupActionResponse>(endpoints.del, { file });
    },
  };
}

const webdavApi = createRemoteBackupApi<WebdavBackupConfig>('webdavBackup', {
  test: API_ENDPOINTS.BACKUP_WEBDAV_TEST,
  run: API_ENDPOINTS.BACKUP_WEBDAV_RUN,
  sqlite: API_ENDPOINTS.BACKUP_WEBDAV_SQLITE,
  list: API_ENDPOINTS.BACKUP_WEBDAV_LIST,
  download: API_ENDPOINTS.BACKUP_WEBDAV_DOWNLOAD,
  restore: API_ENDPOINTS.BACKUP_WEBDAV_RESTORE,
  del: API_ENDPOINTS.BACKUP_WEBDAV_DELETE,
});

const r2Api = createRemoteBackupApi<R2BackupConfig>('r2Backup', {
  test: API_ENDPOINTS.BACKUP_R2_TEST,
  run: API_ENDPOINTS.BACKUP_R2_RUN,
  sqlite: API_ENDPOINTS.BACKUP_R2_SQLITE,
  list: API_ENDPOINTS.BACKUP_R2_LIST,
  download: API_ENDPOINTS.BACKUP_R2_DOWNLOAD,
  restore: API_ENDPOINTS.BACKUP_R2_RESTORE,
  del: API_ENDPOINTS.BACKUP_R2_DELETE,
});

export const {
  testConnection: testWebdavConnection,
  runBackup: runWebdavBackup,
  runSqliteBackup: runWebdavSqliteBackup,
  listBackups: listWebdavBackups,
  downloadBackup: downloadWebdavBackup,
  restoreBackup: restoreWebdavBackup,
  deleteBackup: deleteWebdavBackup,
} = webdavApi;

export const {
  testConnection: testR2Connection,
  runBackup: runR2Backup,
  runSqliteBackup: runR2SqliteBackup,
  listBackups: listR2Backups,
  downloadBackup: downloadR2Backup,
  restoreBackup: restoreR2Backup,
  deleteBackup: deleteR2Backup,
} = r2Api;

export async function exportLocalBackup(
  params: LocalBackupExportParams = { scope: 'full' },
): Promise<BackupExportResponse | null> {
  return await api.post<BackupExportResponse | null>(API_ENDPOINTS.BACKUP_EXPORT, params);
}

export async function downloadLocalSqliteBackup(): Promise<{ blob: Blob; filename: string }> {
  return await downloadProtectedFile(API_ENDPOINTS.BACKUP_SQLITE, 'mihub-backup.db.gz');
}

export async function restoreLocalBackup(
  payload: unknown,
  options: { scope?: string; password?: string; dryRun?: boolean } = {},
): Promise<BackupRestoreResponse | null> {
  const opts = options || {};
  return await api.post<BackupRestoreResponse | null>(API_ENDPOINTS.BACKUP_RESTORE, {
    payload,
    ...(opts.scope ? { scope: opts.scope } : {}),
    ...(opts.password ? { password: opts.password } : {}),
    ...(opts.dryRun ? { dryRun: true } : {}),
  });
}

export async function testNotificationChannel(payload: {
  channel?: 'telegram' | 'webhook' | 'all';
  botToken?: string;
  chatId?: string;
  webhookUrl?: string;
  webhookSecret?: string;
  skipSavedSecret?: boolean;
}): Promise<TelegramActionApiResponse> {
  try {
    return await api.post<TelegramActionApiResponse>(API_ENDPOINTS.TEST_NOTIFICATION, payload);
  } catch (error) {
    if (isApiErrorInstance(error)) {
      return {
        success: false,
        error: extractErrorMessage(error, t('settings.telegramTestFailed')),
        detail: error.data?.detail ?? error.data,
      };
    }
    throw error;
  }
}

export async function setupTelegramPushBot(payload: {
  useSharedBot?: boolean;
  botToken?: string;
  webhookSecret: string;
  pollingMode?: boolean;
}): Promise<TelegramActionApiResponse> {
  try {
    return await api.post<TelegramActionApiResponse>(API_ENDPOINTS.TELEGRAM_SETUP, payload);
  } catch (error) {
    if (isApiErrorInstance(error)) {
      return {
        success: false,
        error: extractErrorMessage(error, t('settings.telegramSyncFailed')),
        detail: error.data ?? undefined,
      };
    }
    throw error;
  }
}

export async function submitPublicGuestbook(payload: {
  nickname: string;
  content: string;
  type: string;
  turnstileToken?: string;
}): Promise<{ success?: boolean; message?: string }> {
  return await api.post<{ success?: boolean; message?: string }>(API_ENDPOINTS.PUBLIC_GUESTBOOK, payload);
}

export async function fetchGuestbookMessages(): Promise<GuestbookListResponse> {
  return await api.get<GuestbookListResponse>(API_ENDPOINTS.GUESTBOOK_MANAGE);
}

export async function manageGuestbookMessage(payload: {
  action: string;
  id: string;
  replyContent?: string;
}): Promise<GuestbookActionResponse> {
  return await api.post<GuestbookActionResponse>(API_ENDPOINTS.GUESTBOOK_MANAGE, payload);
}

export async function parseSubscriptionContent(content: string): Promise<ParseSubscriptionResponse | null> {
  return await api.post<ParseSubscriptionResponse | null>(API_ENDPOINTS.PARSE_SUBSCRIPTION, { content });
}

export async function fetchExternalSubscriptionUrl(
  url: string,
  timeout = 15000,
  options: RequestInit = {},
): Promise<FetchExternalApiResponse> {
  return await api.post<FetchExternalApiResponse>(API_ENDPOINTS.FETCH_EXTERNAL, { url, timeout }, options);
}

export async function detectAirportName(
  url: string,
): Promise<{ name?: string; rootDomain?: string; [key: string]: unknown }> {
  return await api.post<{ name?: string; rootDomain?: string; [key: string]: unknown }>(
    API_ENDPOINTS.DETECT_AIRPORT_NAME,
    { url },
  );
}

export async function fetchPublicResource<T = unknown>(
  endpoint: string,
): Promise<{
  success?: boolean;
  data?: T;
  message?: string;
}> {
  return await api.get<{ success?: boolean; data?: T; message?: string }>(endpoint);
}

export async function savePublicResource<T = unknown>(
  endpoint: string,
  payload: unknown,
): Promise<{
  success?: boolean;
  data?: T;
  message?: string;
}> {
  return await api.post<{ success?: boolean; data?: T; message?: string }>(endpoint, payload);
}

export async function initPublicResource<T = unknown>(
  endpoint: string,
): Promise<{
  success?: boolean;
  data?: T;
  message?: string;
}> {
  return await api.post<{ success?: boolean; data?: T; message?: string }>(`${endpoint}/init`);
}

export async function fetchNodePreview<T = Record<string, unknown>>(endpoint: string, payload: object): Promise<T> {
  return await api.post<T>(endpoint, payload);
}

export async function listProfileShares(profileId: string): Promise<ProfileShareItem[]> {
  const res = await api.get<{ success?: boolean; data?: ProfileShareItem[] }>(PROFILE_SHARES_PATHS.list(profileId));
  return Array.isArray(res?.data) ? res.data : [];
}

function unwrapProfileShareResponse(
  res: { success?: boolean; data?: ProfileShareItem } | null | undefined,
): ProfileShareItem {
  if (!res?.data) {
    throw new Error('Empty profile share response');
  }
  return res.data;
}

export async function createProfileShare(profileId: string, payload: ProfileSharePayload): Promise<ProfileShareItem> {
  const res = await api.post<{ success?: boolean; data?: ProfileShareItem }>(
    PROFILE_SHARES_PATHS.list(profileId),
    payload,
  );
  return unwrapProfileShareResponse(res);
}

export async function updateProfileShare(
  profileId: string,
  shareId: string,
  payload: ProfileSharePayload,
): Promise<ProfileShareItem> {
  const res = await api.patch<{ success?: boolean; data?: ProfileShareItem }>(
    PROFILE_SHARES_PATHS.item(profileId, shareId),
    payload,
  );
  return unwrapProfileShareResponse(res);
}

export async function rotateProfileShareToken(profileId: string, shareId: string): Promise<ProfileShareItem> {
  const res = await api.post<{ success?: boolean; data?: ProfileShareItem }>(
    PROFILE_SHARES_PATHS.rotateToken(profileId, shareId),
  );
  return unwrapProfileShareResponse(res);
}

export async function resetProfileShareUsage(profileId: string, shareId: string): Promise<ProfileShareItem> {
  const res = await api.post<{ success?: boolean; data?: ProfileShareItem }>(
    PROFILE_SHARES_PATHS.resetUsage(profileId, shareId),
  );
  return unwrapProfileShareResponse(res);
}

export async function deleteProfileShare(profileId: string, shareId: string): Promise<void> {
  await api.del(PROFILE_SHARES_PATHS.item(profileId, shareId));
}

export async function batchProfileShares(
  profileId: string,
  payload: { action: 'disable' | 'delete' | 'clean_expired'; ids?: string[] },
): Promise<{ success: boolean; action: string; count: number; affectedIds: string[] }> {
  return await api.post<{ success: boolean; action: string; count: number; affectedIds: string[] }>(
    PROFILE_SHARES_PATHS.batch(profileId),
    payload,
  );
}

export async function fetchProfileShareIPs(profileId: string, shareId: string): Promise<ProfileShareIPItem[]> {
  const res = await api.get<{ success?: boolean; data?: ProfileShareIPItem[] }>(
    PROFILE_SHARES_PATHS.ips(profileId, shareId),
  );
  return Array.isArray(res.data) ? res.data : [];
}

export async function kickProfileShareIP(profileId: string, shareId: string, ipKey: string): Promise<void> {
  await api.post(PROFILE_SHARES_PATHS.kickIp(profileId, shareId), { ipKey });
}

export async function checkAdminSession(): Promise<void> {
  await api.get(API_ENDPOINTS.DATA);
}

export interface ProfileMemberItem {
  profileId: string;
  memberId: string;
  primaryShareId: string;
  boundAt: number;
  member: UserSpec;
  primaryShare: ProfileShareItem | null;
}

export interface GlobalMemberBoundProfile {
  profileId: string;
  profileName: string;
  primaryShareId: string;
  boundAt: number;
  shareToken?: string;
  shareStatus?: string;
}

export interface GlobalMemberItem {
  member: UserSpec;
  profiles: GlobalMemberBoundProfile[];
}

export interface MemberTrafficHistoryBucket {
  memberId: string;
  workerId: string;
  inboundId: string;
  hour: string;
  up: number;
  down: number;
}

export interface MemberTrafficHistoryResponse {
  success: boolean;
  memberId: string;
  sinceHour: string;
  totalUp: number;
  totalDown: number;
  buckets: MemberTrafficHistoryBucket[];
  byWorker: Array<{ id: string; up: number; down: number }>;
  byInbound: Array<{ id: string; up: number; down: number }>;
}

export interface UpsertMemberPayload {
  memberId?: string;
  email?: string;
  note?: string;
  uuid?: string;
  password?: string;
  flow?: string;
  enable?: boolean;
  expiryTime?: number;
  totalGB?: number;
  resetDay?: number;
  maxOnlineIps?: number;
  maxIpAction?: string;
  profileIds?: string[];
  remark?: string;
  shareRemark?: string;
}

export async function previewSelfHostedSource(
  selfHostedSource: ProfileSelfHostedSource,
): Promise<SelfHostedSourcePreviewResult> {
  const res = await api.post<{ success?: boolean; data?: SelfHostedSourcePreviewResult }>(
    API_ENDPOINTS.PROFILES_PREVIEW_SELF_HOSTED_SOURCE,
    { selfHostedSource },
  );
  return (
    res.data ?? {
      matchedWorkers: [],
      matchedInbounds: [],
      summary: {
        totalWorkers: 0,
        onlineWorkers: 0,
        offlineWorkers: 0,
        totalInbounds: 0,
        activeInbounds: 0,
        skippedOfflineInbounds: 0,
        totalVariants: 0,
        estimatedNodeCount: 0,
      },
    }
  );
}

export async function fetchProfileMembers(profileId: string): Promise<ProfileMemberItem[]> {
  const res = await api.get<{ success?: boolean; data?: ProfileMemberItem[] }>(PROFILE_MEMBERS_PATHS.list(profileId));
  return Array.isArray(res.data) ? res.data : [];
}

export async function addProfileMember(profileId: string, payload: UpsertMemberPayload): Promise<ProfileMemberItem> {
  const res = await api.post<{ success?: boolean; data?: ProfileMemberItem }>(
    PROFILE_MEMBERS_PATHS.list(profileId),
    payload,
  );
  if (!res.data) throw new Error('添加用户失败');
  return res.data;
}

export async function updateProfileMember(
  profileId: string,
  memberId: string,
  payload: UpsertMemberPayload,
): Promise<UserSpec> {
  const res = await api.patch<{ success?: boolean; data?: UserSpec }>(
    PROFILE_MEMBERS_PATHS.item(profileId, memberId),
    payload,
  );
  if (!res.data) throw new Error('更新用户失败');
  return res.data;
}

export async function removeProfileMember(
  profileId: string,
  memberId: string,
  options?: { deleteUser?: boolean },
): Promise<{ success: boolean; userDeleted?: boolean }> {
  const base = PROFILE_MEMBERS_PATHS.item(profileId, memberId);
  const url = options?.deleteUser ? `${base}?deleteUser=true` : base;
  return await api.del<{ success: boolean; userDeleted?: boolean }>(url);
}

export async function fetchMembers(): Promise<GlobalMemberItem[]> {
  const res = await api.get<{ success?: boolean; data?: GlobalMemberItem[] }>(MEMBERS_PATHS.list());
  return Array.isArray(res.data) ? res.data : [];
}

export async function createMember(payload: UpsertMemberPayload): Promise<GlobalMemberItem> {
  const res = await api.post<{ success?: boolean; data?: GlobalMemberItem }>(API_ENDPOINTS.MEMBERS, payload);
  if (!res.data) throw new Error('创建用户失败');
  return res.data;
}

export async function updateMember(memberId: string, payload: UpsertMemberPayload): Promise<UserSpec> {
  const res = await api.patch<{ success?: boolean; data?: UserSpec }>(MEMBERS_PATHS.item(memberId), payload);
  if (!res.data) throw new Error('更新用户失败');
  return res.data;
}

export async function deleteMember(memberId: string): Promise<{ success: boolean }> {
  return await api.del<{ success: boolean }>(MEMBERS_PATHS.item(memberId));
}

export async function resetMemberTraffic(memberId: string): Promise<{ success: boolean; data?: UserSpec }> {
  return await api.post<{ success: boolean; data?: UserSpec }>(MEMBERS_PATHS.resetTraffic(memberId), {});
}

export async function kickMember(
  memberId: string,
  options?: { disable?: boolean },
): Promise<{ success: boolean; kickedWorkers?: number; disabled?: boolean }> {
  return await api.post<{ success: boolean; kickedWorkers?: number; disabled?: boolean }>(
    MEMBERS_PATHS.kick(memberId),
    { disable: Boolean(options?.disable) },
  );
}

export async function fetchMemberTrafficHistory(memberId: string, hours = 24): Promise<MemberTrafficHistoryResponse> {
  return await api.get<MemberTrafficHistoryResponse>(MEMBERS_PATHS.trafficHistory(memberId, hours));
}

export interface SubscriptionSimulatePayload {
  profileId?: string;
  shareId?: string;
  memberId?: string;
  userAgent?: string;
  target?: string;
  accept?: string;
  queryParams?: Record<string, string>;
  maxPreviewBytes?: number;
}

export interface SubscriptionSimulateResponse {
  success: boolean;
  profileName?: string;
  resolvedIdentity?: {
    memberId: string;
    displayName: string;
    anonymous: boolean;
    isMemberShare: boolean;
    shareKind?: string;
  } | null;
  skippedAuthSelfHostedCount?: number;
  selfHostedSkippedReason?: string;
  detectedTarget: string;
  isMetaCore: boolean;
  singboxVersion?: { Major: number; Minor: number } | null;
  isPortalCandidate: boolean;
  sharePolicy?: {
    isShare: boolean;
    status: string;
    allowed: boolean;
    reason?: string;
    lockedTarget?: string;
    allowedClients?: string[];
    clientPolicy?: string;
    remainingUses?: number | null;
  } | null;
  headers: Record<string, string>;
  compatibility: {
    target: string;
    totalNodes: number;
    supportedNodes: number;
    droppedNodes: number;
    proxyProviders?: string[];
    dropped?: Array<{ name: string; protocol: string; reason: string }>;
    warnings?: string[];
  };
  nodeCount: number;
  proxyProviderCount?: number;
  totalBytes: number;
  truncated: boolean;
  preview: string;
}

export async function simulateSubscription(
  payload: SubscriptionSimulatePayload,
): Promise<SubscriptionSimulateResponse> {
  return await api.post<SubscriptionSimulateResponse>(API_ENDPOINTS.TOOLS_SUBSCRIPTION_SIMULATE, payload);
}

export interface ParsedNodeDetailPayload {
  parsed: boolean;
  name?: string;
  protocol?: string;
  server?: string;
  port?: string | number;
  rawFormat?: string;
  proxy?: Record<string, unknown> | null;
  yaml?: string;
}

export async function parseNodeDetailApi(payload: {
  url?: string;
  name?: string;
  rawFormat?: string;
  rawConfig?: Record<string, unknown>;
}): Promise<ParsedNodeDetailPayload | null> {
  const res = await api.post<{ success?: boolean; data?: ParsedNodeDetailPayload }>(
    API_ENDPOINTS.TOOLS_PARSE_NODE,
    payload,
  );
  return res?.data ?? null;
}

export interface ExportClashResultPayload {
  yaml: string;
  exportedCount: number;
  skippedCount: number;
  skippedNames: string[];
}

export async function exportNodesClashApi(payload: {
  nodes: Array<{ name?: string; url?: string; rawFormat?: string; rawConfig?: Record<string, unknown> }>;
  syncNodeName?: boolean;
}): Promise<ExportClashResultPayload> {
  const res = await api.post<{ success?: boolean; data?: ExportClashResultPayload }>(
    API_ENDPOINTS.TOOLS_EXPORT_CLASH,
    payload,
  );
  return (
    res?.data ?? {
      yaml: '',
      exportedCount: 0,
      skippedCount: 0,
      skippedNames: [],
    }
  );
}

export interface OperatorsPreviewPayload {
  profileId?: string;
  profile?: Record<string, unknown>;
  subscriptionId?: string;
  operators: Array<Record<string, unknown>>;
  target?: string;
}

export async function previewOperators(payload: OperatorsPreviewPayload): Promise<OperatorTraceResult | null> {
  const res = await api.post<{ success?: boolean; trace?: OperatorTraceResult }>(
    API_ENDPOINTS.OPERATORS_PREVIEW,
    payload,
    { timeoutMs: 45000 },
  );
  return res?.trace ?? null;
}

export function isApiError(error: unknown): error is APIError {
  return isApiErrorInstance(error);
}

export function isUnauthorizedApiError(error: unknown): boolean {
  return isApiErrorInstance(error) && error.status === 401;
}

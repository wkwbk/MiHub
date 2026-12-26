import type {
  OperatorTraceResult,
  ParseSubscriptionResponse,
  ProfileConfig,
  ProfileSelfHostedSource,
  SelfHostedSourcePreviewResult,
  SubscriptionItem,
  SubscriptionUserInfo,
} from '@/core/types.js';
import type { StoreResourceItem } from '@/queries/useAppDataQueries.js';
import { API_ENDPOINTS } from '@/constants/api-endpoints.js';
import { api, request } from '@/lib/http.js';
import { t } from '@/i18n/index.js';
import { type ApiFailureResult, type ApiResult, handleApiError, normalizeApiFailure } from './shared.js';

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

export interface ExportClashResultPayload {
  yaml: string;
  exportedCount: number;
  skippedCount: number;
  skippedNames: string[];
}

export interface OperatorsPreviewPayload {
  profileId?: string;
  profile?: Record<string, unknown>;
  subscriptionId?: string;
  operators: Array<Record<string, unknown>>;
  target?: string;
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

export interface UploadedPublicIcon {
  hash: string;
  url: string;
  mime: string;
  size: number;
}

export async function uploadPublicIcon(blob: Blob): Promise<{
  success?: boolean;
  data?: UploadedPublicIcon;
  message?: string;
}> {
  return await request<{ success?: boolean; data?: UploadedPublicIcon; message?: string }>(API_ENDPOINTS.PUBLIC_ICONS, {
    method: 'POST',
    body: blob,
    headers: {
      'Content-Type': blob.type || 'application/octet-stream',
    },
  });
}

export async function fetchNodePreview<T = Record<string, unknown>>(endpoint: string, payload: object): Promise<T> {
  return await api.post<T>(endpoint, payload);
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

export async function simulateSubscription(
  payload: SubscriptionSimulatePayload,
): Promise<SubscriptionSimulateResponse> {
  return await api.post<SubscriptionSimulateResponse>(API_ENDPOINTS.TOOLS_SUBSCRIPTION_SIMULATE, payload);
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

export async function previewOperators(payload: OperatorsPreviewPayload): Promise<OperatorTraceResult | null> {
  const res = await api.post<{ success?: boolean; trace?: OperatorTraceResult }>(
    API_ENDPOINTS.OPERATORS_PREVIEW,
    payload,
    { timeoutMs: 45000 },
  );
  return res?.trace ?? null;
}

export interface ManualNodesPageParams {
  page: number;
  pageSize: number;
  q?: string;
  tags?: string[];
  protocol?: string;
  country?: string;
  network?: string;
}

export interface ManualNodesPageFacets {
  protocols: Array<{ value: string; label: string; count: number }>;
  networks: Array<{ value: string; count: number }>;
  countries: Array<{ value: string; count: number }>;
}

export interface ManualNodesPageData {
  items: StoreResourceItem[];
  total: number;
  filteredTotal: number;
  page: number;
  pageSize: number;
  totalPages: number;
  tags: string[];
  facets: ManualNodesPageFacets;
}

export async function fetchManualNodesPage(params: ManualNodesPageParams): Promise<ApiResult<ManualNodesPageData>> {
  try {
    const query = new URLSearchParams();
    query.set('page', String(params.page));
    query.set('pageSize', String(params.pageSize));
    if (params.q && params.q.trim()) {
      query.set('q', params.q.trim());
    }
    if (Array.isArray(params.tags) && params.tags.length > 0) {
      query.set('tags', params.tags.join(','));
    }
    if (params.protocol && params.protocol.trim()) {
      query.set('protocol', params.protocol.trim());
    }
    if (params.country && params.country.trim()) {
      query.set('country', params.country.trim());
    }
    if (params.network && params.network.trim()) {
      query.set('network', params.network.trim());
    }
    const res = await api.get<{ success?: boolean; data?: ManualNodesPageData; error?: string }>(
      `${API_ENDPOINTS.NODES}?${query.toString()}`,
    );
    if (res?.success && res.data) {
      return { success: true, data: res.data };
    }
    return normalizeApiFailure(res as Record<string, unknown> | undefined, t('settings.operationFailed'));
  } catch (error: unknown) {
    return handleApiError(error, 'fetchManualNodesPage');
  }
}

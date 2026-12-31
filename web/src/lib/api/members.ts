import type {
  SubUserKind,
  UserSubClientPolicy,
  UserSubExpireMode,
  UserSubFailAction,
  UserSubStatus,
} from '@/core/types.js';
import { API_ENDPOINTS, SUB_USERS_PATHS } from '@/constants/api-endpoints.js';
import { api, APIError } from '@/lib/http.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { notifyShortLinkSync } from '@/utils/shortlink-sync.js';

function maybeNotifyShortLinkSync(res: unknown): void {
  try {
    notifyShortLinkSync(res, useToastStore().showToast);
  } catch {
    // Pinia may not be active in isolated API tests
  }
}

export interface SubUser {
  id: string;
  name: string;
  description: string;
  kind: SubUserKind;
  enabled: boolean;
  planId: string;
  token: string;
  tags: string[];
  burnAfterRead: boolean;
  maxUses: number;
  usedCount: number;
  graceSeconds: number;
  expireMode: UserSubExpireMode;
  expireDurationSec: number;
  expiresAt: number | null;
  firstUsedAt: number | null;
  passcode: string;
  hasPasscode?: boolean;
  lockedTarget: string;
  hideTrafficInfo: boolean;
  clientPolicy: UserSubClientPolicy;
  allowedClients: string[];
  maxUniqueIps: number;
  ipWindowHours: number;
  failAction: UserSubFailAction;
  shortLink: string;
  notifyOnAccess: boolean;
  fetchMinInterval: number | null;
  fetchLimitMode: 'cache' | 'strict' | '';
  portalMode: 'inherit' | 'portal' | 'redirect' | 'raw';
  portalRedirectUrl: string;
  portalNotice: string;
  lastUsedAt: number | null;
  lastUsedIp: string;
  lastUsedUa: string;
  createdAt: number;
  updatedAt: number;
  activeIpCount: number;
  status: UserSubStatus;
}

export interface GlobalMemberBoundPlan {
  planId: string;
  planName: string;
  enabled: boolean;
}

export interface UserShortLinkRecord {
  userId: string;
  apiUrl: string;
  slug: string;
  shortUrl: string;
  targetUrl: string;
  createdAt: number;
  updatedAt: number;
}

export interface UserSubIPItem {
  userId: string;
  ipKey: string;
  firstSeenAt: number;
  lastSeenAt: number;
  hitCount: number;
}

export interface SubUserOutletItem {
  user: SubUser;
  plan: GlobalMemberBoundPlan | null;
  shortLinks: UserShortLinkRecord[];
}

export interface UpsertSubUserPayload {
  kind?: SubUserKind;
  name?: string;
  description?: string;
  enabled?: boolean;
  planId?: string;
  token?: string;
  tags?: string[];
  burnAfterRead?: boolean;
  maxUses?: number;
  graceSeconds?: number;
  expireMode?: UserSubExpireMode;
  expireDurationSec?: number;
  expiresAt?: number | null;
  passcode?: string;
  lockedTarget?: string;
  hideTrafficInfo?: boolean;
  clientPolicy?: UserSubClientPolicy;
  allowedClients?: string[];
  maxUniqueIps?: number;
  ipWindowHours?: number;
  failAction?: UserSubFailAction;
  shortLink?: string;
  notifyOnAccess?: boolean;
  fetchMinInterval?: number | null;
  fetchLimitMode?: 'cache' | 'strict' | '';
  portalMode?: 'inherit' | 'portal' | 'redirect' | 'raw';
  portalRedirectUrl?: string;
  portalNotice?: string;
}

export async function fetchSubUsers(kind?: SubUserKind | 'all'): Promise<SubUserOutletItem[]> {
  const res = await api.get<{ success?: boolean; data?: SubUserOutletItem[] }>(SUB_USERS_PATHS.list(kind));
  return Array.isArray(res.data) ? res.data : [];
}

export async function createSubUser(payload: UpsertSubUserPayload): Promise<SubUserOutletItem> {
  const res = await api.post<{ success?: boolean; data?: SubUserOutletItem }>(API_ENDPOINTS.SUB_USERS, payload);
  if (!res.data) throw new APIError('Failed to create subscription user', 500, { code: 'INVALID_RESPONSE' });
  return res.data;
}

export async function updateSubUser(userId: string, payload: UpsertSubUserPayload): Promise<SubUserOutletItem> {
  const res = await api.patch<{ success?: boolean; data?: SubUserOutletItem }>(SUB_USERS_PATHS.item(userId), payload);
  maybeNotifyShortLinkSync(res);
  if (!res.data) throw new APIError('Failed to update subscription user', 500, { code: 'INVALID_RESPONSE' });
  return res.data;
}

export async function deleteSubUser(userId: string): Promise<{ success: boolean }> {
  const res = await api.del<{ success: boolean }>(SUB_USERS_PATHS.item(userId));
  maybeNotifyShortLinkSync(res);
  return res;
}

export async function rotateSubUserToken(userId: string): Promise<SubUserOutletItem> {
  const res = await api.post<{ success?: boolean; data?: SubUserOutletItem }>(SUB_USERS_PATHS.rotateToken(userId), {});
  maybeNotifyShortLinkSync(res);
  if (!res.data) throw new APIError('Failed to rotate subscription user token', 500, { code: 'INVALID_RESPONSE' });
  return res.data;
}

export async function resetSubUserUsage(userId: string): Promise<SubUserOutletItem> {
  const res = await api.post<{ success?: boolean; data?: SubUserOutletItem }>(SUB_USERS_PATHS.resetUsage(userId), {});
  if (!res.data) throw new APIError('Failed to reset subscription user usage', 500, { code: 'INVALID_RESPONSE' });
  return res.data;
}

export async function fetchSubUserIPs(userId: string): Promise<UserSubIPItem[]> {
  const res = await api.get<{ success?: boolean; data?: UserSubIPItem[] | { items?: UserSubIPItem[] } }>(
    SUB_USERS_PATHS.subIps(userId),
  );
  if (Array.isArray(res.data)) return res.data;
  if (res.data && Array.isArray(res.data.items)) return res.data.items;
  return [];
}

export async function kickSubUserIP(userId: string, ipKey: string): Promise<{ success: boolean; removed?: boolean }> {
  return await api.post<{ success: boolean; removed?: boolean }>(SUB_USERS_PATHS.kickSubIp(userId), { ipKey });
}

export async function createUserShortLink(payload: {
  url: string;
  slug?: string;
  userId?: string;
  saveToUser?: boolean;
}): Promise<{
  success: boolean;
  shortUrl: string;
  slug: string;
  url: string;
  userId?: string;
  savedToUser?: boolean;
  error?: string;
}> {
  return await api.post(API_ENDPOINTS.SHORTLINK_CREATE, payload);
}

export async function deleteUserShortLink(payload: { slug: string; userId?: string; apiUrl?: string }): Promise<{
  success: boolean;
  slug?: string;
  shortLink?: string;
  error?: string;
}> {
  return await api.post(API_ENDPOINTS.SHORTLINK_DELETE, payload);
}

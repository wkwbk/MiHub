import type { UserSubClientPolicy, UserSubExpireMode, UserSubFailAction, UserSubStatus } from '@/core/types.js';
import type { UserKind, UserSpec } from '@/core/agent-types.js';
import { API_ENDPOINTS, MEMBERS_PATHS } from '@/constants/api-endpoints.js';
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

export interface UserSubscription {
  userId: string;
  planId: string;
  token: string;
  displayName: string;
  description: string;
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
  fetchLimitMode: 'cache' | 'strict';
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

export interface GlobalMemberItem {
  member: UserSpec;
  subscription: UserSubscription | null;
  plan: GlobalMemberBoundPlan | null;
  shortLinks: UserShortLinkRecord[];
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
  kind?: UserKind;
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
  planId?: string;
  token?: string;
  displayName?: string;
  description?: string;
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
  fetchLimitMode?: 'cache' | 'strict';
  portalMode?: 'inherit' | 'portal' | 'redirect' | 'raw';
  portalRedirectUrl?: string;
  portalNotice?: string;
}

export async function fetchMembers(kind?: UserKind | 'all'): Promise<GlobalMemberItem[]> {
  const res = await api.get<{ success?: boolean; data?: GlobalMemberItem[] }>(MEMBERS_PATHS.list(kind));
  return Array.isArray(res.data) ? res.data : [];
}

export async function createMember(payload: UpsertMemberPayload): Promise<GlobalMemberItem> {
  const res = await api.post<{ success?: boolean; data?: GlobalMemberItem }>(API_ENDPOINTS.MEMBERS, payload);
  if (!res.data) throw new APIError('Failed to create member', 500, { code: 'INVALID_RESPONSE' });
  return res.data;
}

export async function updateMember(memberId: string, payload: UpsertMemberPayload): Promise<GlobalMemberItem> {
  const res = await api.patch<{ success?: boolean; data?: GlobalMemberItem }>(MEMBERS_PATHS.item(memberId), payload);
  maybeNotifyShortLinkSync(res);
  if (!res.data) throw new APIError('Failed to update member', 500, { code: 'INVALID_RESPONSE' });
  return res.data;
}

export async function deleteMember(memberId: string): Promise<{ success: boolean }> {
  const res = await api.del<{ success: boolean }>(MEMBERS_PATHS.item(memberId));
  maybeNotifyShortLinkSync(res);
  return res;
}

export async function rotateMemberToken(memberId: string): Promise<GlobalMemberItem> {
  const res = await api.post<{ success?: boolean; data?: GlobalMemberItem }>(MEMBERS_PATHS.rotateToken(memberId), {});
  maybeNotifyShortLinkSync(res);
  if (!res.data) throw new APIError('Failed to rotate member token', 500, { code: 'INVALID_RESPONSE' });
  return res.data;
}

export async function resetMemberUsage(memberId: string): Promise<GlobalMemberItem> {
  const res = await api.post<{ success?: boolean; data?: GlobalMemberItem }>(MEMBERS_PATHS.resetUsage(memberId), {});
  if (!res.data) throw new APIError('Failed to reset member usage', 500, { code: 'INVALID_RESPONSE' });
  return res.data;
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

export async function fetchMemberSubIPs(memberId: string): Promise<UserSubIPItem[]> {
  const res = await api.get<{ success?: boolean; data?: UserSubIPItem[] }>(MEMBERS_PATHS.subIps(memberId));
  return Array.isArray(res.data) ? res.data : [];
}

export async function kickMemberSubIP(
  memberId: string,
  ipKey: string,
): Promise<{ success: boolean; removed?: boolean }> {
  return await api.post<{ success: boolean; removed?: boolean }>(MEMBERS_PATHS.kickSubIp(memberId), { ipKey });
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

export async function deleteUserShortLink(payload: {
  slug: string;
  userId?: string;
  apiUrl?: string;
}): Promise<{
  success: boolean;
  slug?: string;
  shortLink?: string;
  error?: string;
}> {
  return await api.post(API_ENDPOINTS.SHORTLINK_DELETE, payload);
}

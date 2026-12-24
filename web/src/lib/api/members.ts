import type { ProfileShareItem } from '@/core/types.js';
import type { UserSpec } from '@/core/agent-types.js';
import { API_ENDPOINTS, MEMBERS_PATHS, PROFILE_MEMBERS_PATHS } from '@/constants/api-endpoints.js';
import { api, APIError } from '@/lib/http.js';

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

export async function fetchProfileMembers(profileId: string): Promise<ProfileMemberItem[]> {
  const res = await api.get<{ success?: boolean; data?: ProfileMemberItem[] }>(PROFILE_MEMBERS_PATHS.list(profileId));
  return Array.isArray(res.data) ? res.data : [];
}

export async function addProfileMember(profileId: string, payload: UpsertMemberPayload): Promise<ProfileMemberItem> {
  const res = await api.post<{ success?: boolean; data?: ProfileMemberItem }>(
    PROFILE_MEMBERS_PATHS.list(profileId),
    payload,
  );
  if (!res.data) throw new APIError('Failed to add profile member', 500, { code: 'INVALID_RESPONSE' });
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
  if (!res.data) throw new APIError('Failed to update profile member', 500, { code: 'INVALID_RESPONSE' });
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
  if (!res.data) throw new APIError('Failed to create member', 500, { code: 'INVALID_RESPONSE' });
  return res.data;
}

export async function updateMember(memberId: string, payload: UpsertMemberPayload): Promise<UserSpec> {
  const res = await api.patch<{ success?: boolean; data?: UserSpec }>(MEMBERS_PATHS.item(memberId), payload);
  if (!res.data) throw new APIError('Failed to update member', 500, { code: 'INVALID_RESPONSE' });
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

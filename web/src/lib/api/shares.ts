import type { ProfileShareIPItem, ProfileShareItem, ProfileSharePayload } from '@/core/types.js';
import { PROFILE_SHARES_PATHS } from '@/constants/api-endpoints.js';
import { api } from '@/lib/http.js';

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

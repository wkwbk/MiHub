/**
 * 订阅组唯一公开链接标识（linkId）规范化、生成与校验工具。
 */

import type { ProfileConfig } from '../types.js';
import { isReservedPathRoot } from './reserved-paths.js';

const LINK_ID_PREFIX = 'p_';
export const PROFILE_LINK_ID_MAX_LENGTH = 64;
const PROFILE_LINK_ID_PATTERN = /^[A-Za-z0-9_-]+$/;
const EXTRA_RESERVED_ALIASES = new Set(['sub', 'profile', 'profiles', 'token', 'default', 'all']);

export type LinkIdCandidate = Partial<Pick<ProfileConfig, 'id' | 'linkId'>>;

export interface LinkIdValidationResult {
  valid: boolean;
  code?: string;
  linkId: string;
  message?: string;
}

/**
 * 规范化标识符字符串
 */
export function normalizeProfileIdentifier(value: unknown): string {
  return typeof value === 'string' ? value.trim() : '';
}

/**
 * 生成 12 位随机 Hex 的短随机 linkId（如 `p_1a2b3c4d5e6f`）
 */
export function generateProfileLinkId(): string {
  if (typeof crypto !== 'undefined') {
    if (typeof crypto.randomUUID === 'function') {
      return `${LINK_ID_PREFIX}${crypto.randomUUID().replace(/-/g, '').slice(0, 12)}`;
    }
    if (typeof crypto.getRandomValues === 'function') {
      const bytes = new Uint8Array(6);
      crypto.getRandomValues(bytes);
      const hex = Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('');
      return `${LINK_ID_PREFIX}${hex}`;
    }
  }
  const fallback = `${Date.now().toString(16)}${Math.random().toString(16).slice(2, 10)}`.slice(0, 12);
  return `${LINK_ID_PREFIX}${fallback.padEnd(12, '0')}`;
}

/**
 * 确保订阅组拥有 linkId（已有则规范化保留，缺失则生成且保证与 id 不同）
 */
export function ensureProfileLinkId<T extends Partial<ProfileConfig>>(profile: T): T {
  if (!profile || typeof profile !== 'object') return profile;
  const existingLinkId = normalizeProfileIdentifier(profile.linkId);
  if (existingLinkId) {
    return profile.linkId === existingLinkId ? profile : { ...profile, linkId: existingLinkId };
  }
  const internalId = normalizeProfileIdentifier(profile.id);
  let nextLinkId = generateProfileLinkId();
  while (internalId && nextLinkId.toLowerCase() === internalId.toLowerCase()) {
    nextLinkId = generateProfileLinkId();
  }
  return {
    ...profile,
    linkId: nextLinkId,
  };
}

/**
 * 轮换订阅组 linkId，使旧公开链接立即失效
 */
export function rotateProfileLinkId(profile?: Partial<ProfileConfig> | null): Partial<ProfileConfig> {
  const prevLinkId = normalizeProfileIdentifier(profile?.linkId).toLowerCase();
  const internalId = normalizeProfileIdentifier(profile?.id).toLowerCase();
  let nextLinkId = generateProfileLinkId();
  while (nextLinkId.toLowerCase() === prevLinkId || nextLinkId.toLowerCase() === internalId) {
    nextLinkId = generateProfileLinkId();
  }
  return {
    ...(profile && typeof profile === 'object' ? profile : {}),
    linkId: nextLinkId,
  };
}

/**
 * 获取订阅组唯一对外展示和拼接链接的标识：linkId
 */
export function getProfileLinkId(profile: LinkIdCandidate | null | undefined): string {
  return normalizeProfileIdentifier(profile?.linkId);
}

function isReservedProfileLinkId(linkId: string): boolean {
  const normalized = normalizeProfileIdentifier(linkId).toLowerCase();
  if (!normalized) return false;
  return EXTRA_RESERVED_ALIASES.has(normalized) || isReservedPathRoot(normalized);
}

/**
 * 校验订阅组 linkId（空值允许并由提交时自动回退/生成；非空检查长度、字符、保留词与唯一性）
 */
export function validateProfileLinkId(
  rawLinkId: string,
  {
    currentProfileId = '',
    profiles = [],
  }: {
    currentProfileId?: string;
    profiles?: LinkIdCandidate[];
  } = {},
): LinkIdValidationResult {
  const linkId = normalizeProfileIdentifier(rawLinkId);
  if (!linkId) {
    return { valid: true, linkId: '' };
  }

  const linkIdLower = linkId.toLowerCase();
  const safeList = Array.isArray(profiles) ? profiles : [];

  for (const other of safeList) {
    if (!other || (currentProfileId && other.id === currentProfileId)) continue;
    const otherLinkId = normalizeProfileIdentifier(other.linkId).toLowerCase();
    if (otherLinkId && linkIdLower === otherLinkId) {
      return {
        valid: false,
        code: 'duplicate',
        linkId,
        message: `订阅链接标识 "${linkId}" 已被其他订阅组占用`,
      };
    }
  }

  if (linkId.length > PROFILE_LINK_ID_MAX_LENGTH) {
    return {
      valid: false,
      code: 'too_long',
      linkId,
      message: `订阅链接标识长度不能超过 ${PROFILE_LINK_ID_MAX_LENGTH} 个字符`,
    };
  }
  if (!PROFILE_LINK_ID_PATTERN.test(linkId)) {
    return {
      valid: false,
      code: 'invalid_chars',
      linkId,
      message: '订阅链接标识仅允许字母、数字、下划线(_)和连字符(-)',
    };
  }
  if (isReservedProfileLinkId(linkId)) {
    return {
      valid: false,
      code: 'reserved',
      linkId,
      message: `"${linkId}" 是系统保留名称，请使用其他标识`,
    };
  }

  return { valid: true, linkId };
}

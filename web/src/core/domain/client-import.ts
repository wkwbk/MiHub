import { utf8ToBase64 } from '@/core/utils/base64.js';

export type DevicePlatform = 'ios' | 'android' | 'windows' | 'macos' | 'linux' | 'HarmonyOS';

export type AllowedClientGroup =
  | 'clash'
  | 'singbox'
  | 'shadowrocket'
  | 'surge'
  | 'loon'
  | 'quanx'
  | 'egern'
  | 'v2ray';

export interface ClientImportDefinition {
  id: string;
  name: string;
  group: AllowedClientGroup;
  platforms: DevicePlatform[];
  scheme: string;
}

export const CLIENT_IMPORT_CATALOG: ClientImportDefinition[] = [
  {
    id: 'clash-verge-rev',
    name: 'Clash Verge Rev',
    group: 'clash',
    platforms: ['windows', 'macos', 'linux'],
    scheme: 'clash://install-config?url={url_clash}&name={name}',
  },
  {
    id: 'clash-party',
    name: 'Clash Party',
    group: 'clash',
    platforms: ['windows', 'macos', 'linux'],
    scheme: 'mihomo://install-config?url={url_clash}&name={name}',
  },
  {
    id: 'flclash',
    name: 'FlClash',
    group: 'clash',
    platforms: ['android', 'windows', 'macos', 'linux'],
    scheme: 'clash://install-config?url={url_clash}&name={name}',
  },
  {
    id: 'flyclash',
    name: 'FlyClash',
    group: 'clash',
    platforms: ['android', 'windows'],
    scheme: 'clash://install-config?url={url_clash}&name={name}',
  },
  {
    id: 'clashmi',
    name: 'ClashMi',
    group: 'clash',
    platforms: ['ios', 'macos', 'android', 'windows', 'linux', 'HarmonyOS'],
    scheme: 'clash://install-config?url={url_clash}&name={name}',
  },
  {
    id: 'clashbox',
    name: 'ClashBox',
    group: 'clash',
    platforms: ['HarmonyOS'],
    scheme: 'clash://install-config?url={url_clash}&name={name}',
  },
  {
    id: 'stash',
    name: 'Stash',
    group: 'clash',
    platforms: ['ios', 'macos'],
    scheme: 'stash://install-config?url={url_clash}&name={name}',
  },
  {
    id: 'shadowrocket',
    name: 'Shadowrocket',
    group: 'shadowrocket',
    platforms: ['ios'],
    scheme: 'shadowrocket://add/sub://{url_base64}?remark={name}',
  },
  {
    id: 'surge',
    name: 'Surge',
    group: 'surge',
    platforms: ['ios', 'macos'],
    scheme: 'surge:///install-config?url={url}',
  },
  {
    id: 'loon',
    name: 'Loon',
    group: 'loon',
    platforms: ['ios'],
    scheme: 'loon://import?sub={url}&name={name}',
  },
  {
    id: 'egern',
    name: 'Egern',
    group: 'egern',
    platforms: ['ios'],
    scheme: 'egern:/profiles/new?name={name}&url={url}',
  },
  {
    id: 'quantumultx',
    name: 'Quantumult X',
    group: 'quanx',
    platforms: ['ios'],
    scheme: 'quantumult-x:///add-resource?remote-resource={url_encoded}',
  },
  {
    id: 'sing-box',
    name: 'sing-box',
    group: 'singbox',
    platforms: ['ios', 'android', 'macos', 'windows', 'linux'],
    scheme: 'sing-box://import-remote-profile?url={url_singbox}#{name}',
  },
  {
    id: 'hiddify',
    name: 'Hiddify',
    group: 'singbox',
    platforms: ['ios', 'android', 'windows', 'macos', 'linux'],
    scheme: 'hiddify://import/{url}',
  },
  {
    id: 'karing',
    name: 'Karing',
    group: 'clash',
    platforms: ['ios', 'android', 'windows', 'macos', 'linux'],
    scheme: 'karing://install-config?url={url}&name={name}',
  },
  {
    id: 'nekobox',
    name: 'NekoBox',
    group: 'clash',
    platforms: ['android', 'windows', 'linux'],
    scheme: 'nekobox://install-config?name={name}&type=SUBSCRIPTION&url={url}',
  },
  {
    id: 'v2rayn',
    name: 'v2rayN',
    group: 'v2ray',
    platforms: ['windows', 'macos', 'linux'],
    scheme: 'v2rayng://install-config?url={url}',
  },
  {
    id: 'v2rayng',
    name: 'v2rayNG',
    group: 'v2ray',
    platforms: ['android'],
    scheme: 'v2rayng://install-config?url={url}',
  },
];

export const URL_SCHEME_MAP: Record<string, string> = Object.fromEntries(
  CLIENT_IMPORT_CATALOG.map((c) => [c.id, c.scheme]),
);

export function detectDevicePlatform(userAgent?: string): DevicePlatform | null {
  const ua = userAgent ?? (typeof navigator !== 'undefined' ? navigator.userAgent : '');
  if (!ua) return null;
  if (/HarmonyOS|OpenHarmony/.test(ua)) return 'HarmonyOS';
  if (/iPhone|iPad|iPod/.test(ua)) return 'ios';
  if (/Android/.test(ua)) return 'android';
  if (/Mac/.test(ua) && !/iPhone|iPad|iPod/.test(ua)) return 'macos';
  if (/Windows/.test(ua)) return 'windows';
  if (/Linux/.test(ua) && !/Android/.test(ua)) return 'linux';
  return null;
}

export function getPlatformLabel(platform: DevicePlatform | string): string {
  const map: Record<string, string> = {
    ios: 'iOS',
    android: 'Android',
    windows: 'Windows',
    macos: 'macOS',
    linux: 'Linux',
    HarmonyOS: 'HarmonyOS',
  };
  return map[platform] || platform;
}

export function withUrlQueryParam(rawUrl: string, key: string, value: string): string {
  try {
    const parsed = new URL(rawUrl);
    if (!parsed.searchParams.has(key)) {
      parsed.searchParams.set(key, value);
    }
    return parsed.toString();
  } catch {
    const separator = rawUrl.includes('?') ? '&' : '?';
    return `${rawUrl}${separator}${encodeURIComponent(key)}=${encodeURIComponent(value)}`;
  }
}

export function buildClientDeepLink(
  clientId: string,
  subUrl: string,
  profileName: string,
  fallbackName = 'MiHub',
): string | null {
  const scheme = URL_SCHEME_MAP[clientId];
  if (!scheme || !subUrl) return null;
  const clashSubUrl = withUrlQueryParam(subUrl, 'target', 'clash');
  const singboxSubUrl = withUrlQueryParam(subUrl, 'target', 'singbox');
  return scheme
    .replace('{url_clash}', encodeURIComponent(clashSubUrl))
    .replace('{url_singbox}', encodeURIComponent(singboxSubUrl))
    .replace('{url}', encodeURIComponent(subUrl))
    .replace('{name}', encodeURIComponent(profileName || fallbackName))
    .replace('{url_base64}', utf8ToBase64(subUrl))
    .replace('{url_encoded}', encodeURIComponent(subUrl));
}

export function normalizeAllowedClientGroup(val: string): AllowedClientGroup | '' {
  const norm = String(val || '').trim().toLowerCase();
  if (!norm) return '';
  if (norm === 'sing-box' || norm === 'singbox') return 'singbox';
  if (norm === 'quantumult' || norm === 'quantumultx' || norm === 'quanx' || norm === 'qx') return 'quanx';
  if (norm === 'clash' || norm === 'mihomo') return 'clash';
  if (norm === 'surge' || norm.startsWith('surge&ver=')) return 'surge';
  if (norm === 'loon' || norm === 'egern' || norm === 'shadowrocket' || norm === 'v2ray') {
    return norm;
  }
  return '';
}

export function isClientAllowedByShare(
  client: Pick<ClientImportDefinition, 'id' | 'group'>,
  allowedClients?: string[],
  lockedTarget?: string,
): boolean {
  const lockedGroup = lockedTarget ? normalizeAllowedClientGroup(lockedTarget) : '';
  if (lockedGroup && client.group !== lockedGroup) {
    return false;
  }
  if (!Array.isArray(allowedClients) || allowedClients.length === 0) {
    return true;
  }
  const allowedGroups = new Set(allowedClients.map(normalizeAllowedClientGroup).filter(Boolean));
  if (allowedGroups.size === 0) {
    return true;
  }
  return allowedGroups.has(client.group);
}

import { isRecord } from '../utils/guards.js';

export const CLIENT_PLATFORMS = [
  { value: 'windows', label: 'Windows' },
  { value: 'macos', label: 'macOS' },
  { value: 'linux', label: 'Linux' },
  { value: 'android', label: 'Android' },
  { value: 'ios', label: 'iOS' },
  { value: 'HarmonyOS', label: 'HarmonyOS' },
];

export const CLIENT_PLATFORM_ORDER = CLIENT_PLATFORMS.map((p) => p.value);

export interface PublicClientItem {
  id: string;
  name: string;
  icon: string;
  description: string;
  platforms: string[];
  url: string;
  repo: string | null;
  version: string | null;
  enabled: boolean;
}

export interface PublicClientsConfig {
  enabled: boolean;
  items: PublicClientItem[];
}

export function resolvePublicClientIcon(client: Partial<PublicClientItem> | null | undefined): string {
  const rawIcon = String(client?.icon || '').trim();
  if (rawIcon) return rawIcon;
  try {
    const hostname = new URL(client?.url || '').hostname;
    if (hostname) {
      return `https://www.google.com/s2/favicons?domain=${encodeURIComponent(hostname)}&sz=128`;
    }
  } catch {}
  return '';
}

export function normalizePublicClientsConfig(value: unknown): PublicClientsConfig {
  const raw = isRecord(value) ? value : {};
  const rawItems = Array.isArray(raw.items) ? raw.items : [];

  const items: PublicClientItem[] = rawItems
    .filter((item): item is Record<string, unknown> => isRecord(item) && Boolean(String(item.name || '').trim()))
    .map((item, index) => ({
      id: String(item.id || `client-${index + 1}`).trim(),
      name: String(item.name || '').trim(),
      icon: String(item.icon || '').trim(),
      description: String(item.description || '').trim(),
      platforms: Array.isArray(item.platforms)
        ? item.platforms.map((p) => String(p || '').trim()).filter(Boolean)
        : [],
      url: String(item.url || '').trim(),
      repo: item.repo ? String(item.repo).trim() : null,
      version: typeof item.version === 'string' && item.version ? item.version : null,
      enabled: item.enabled !== false,
    }));

  return {
    enabled: raw.enabled !== false,
    items,
  };
}

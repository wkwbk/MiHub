import { isRecord } from '../utils/guards.js';

export const PUBLIC_LINK_CATEGORIES = [
  { value: 'speedtest', labelKey: 'publicLinks.categories.speedtest' },
  { value: 'ip', labelKey: 'publicLinks.categories.ip' },
  { value: 'provider', labelKey: 'publicLinks.categories.provider' },
  { value: 'other', labelKey: 'publicLinks.categories.other' },
];

export interface PublicLinkItem {
  id: string;
  name: string;
  category: string;
  description: string;
  url: string;
  icon: string;
  enabled: boolean;
}

export interface PublicLinksConfig {
  enabled: boolean;
  items: PublicLinkItem[];
}

export function resolvePublicLinkIcon(link: Partial<PublicLinkItem> | null | undefined): string {
  const rawIcon = String(link?.icon || '').trim();
  if (rawIcon) return rawIcon;
  try {
    const hostname = new URL(link?.url || '').hostname;
    if (hostname) {
      return `https://www.google.com/s2/favicons?domain=${encodeURIComponent(hostname)}&sz=128`;
    }
  } catch {}
  return '';
}

export function normalizePublicLinksConfig(value: unknown): PublicLinksConfig {
  const raw = isRecord(value) ? value : {};
  const rawItems = Array.isArray(raw.items) ? raw.items : [];

  const items: PublicLinkItem[] = rawItems
    .filter((item): item is Record<string, unknown> => isRecord(item) && Boolean(String(item.name || '').trim()))
    .map((item, index) => ({
      id: String(item.id || `link-${index + 1}`).trim(),
      name: String(item.name || '').trim(),
      category: String(item.category || 'other').trim() || 'other',
      description: String(item.description || '').trim(),
      url: String(item.url || '').trim(),
      icon: String(item.icon || '').trim(),
      enabled: item.enabled !== false,
    }));

  return {
    enabled: raw.enabled !== false,
    items,
  };
}

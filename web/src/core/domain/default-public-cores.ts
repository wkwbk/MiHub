import { isRecord } from '../utils/guards.js';

export const PUBLIC_CORE_CATEGORIES = [
  { value: 'multipurpose', labelKey: 'publicCores.categories.multipurpose' },
  { value: 'rule', labelKey: 'publicCores.categories.rule' },
  { value: 'transport', labelKey: 'publicCores.categories.transport' },
  { value: 'other', labelKey: 'publicCores.categories.other' },
];

export interface PublicCoreItem {
  id: string;
  name: string;
  category: string;
  tags: string[];
  description: string;
  url: string;
  icon: string;
  enabled: boolean;
}

export interface PublicCoresConfig {
  enabled: boolean;
  items: PublicCoreItem[];
}

export function normalizeCoreTags(tags: unknown): string[] {
  if (Array.isArray(tags)) {
    return tags.map((tag) => String(tag || '').trim()).filter(Boolean);
  }
  if (typeof tags === 'string') {
    return tags
      .split(/[,，]/)
      .map((tag) => tag.trim())
      .filter(Boolean);
  }
  return [];
}

export function resolvePublicCoreIcon(core: Partial<PublicCoreItem> | null | undefined): string {
  const rawIcon = String(core?.icon || '').trim();
  if (rawIcon) return rawIcon;
  try {
    const hostname = new URL(core?.url || '').hostname;
    if (hostname) {
      return `https://www.google.com/s2/favicons?domain=${encodeURIComponent(hostname)}&sz=128`;
    }
  } catch {}
  return '';
}

export function normalizePublicCoresConfig(value: unknown): PublicCoresConfig {
  const raw = isRecord(value) ? value : {};
  const rawItems = Array.isArray(raw.items) ? raw.items : [];

  const items: PublicCoreItem[] = rawItems
    .filter((item): item is Record<string, unknown> => isRecord(item) && Boolean(String(item.name || '').trim()))
    .map((item, index) => ({
      id: String(item.id || `core-${index + 1}`).trim(),
      name: String(item.name || '').trim(),
      category: String(item.category || 'other').trim() || 'other',
      tags: normalizeCoreTags(item.tags),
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

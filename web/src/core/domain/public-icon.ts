export const PUBLIC_ICON_URL_PREFIX = '/api/public/icons/';

export interface PublicIconSource {
  icon?: string | null;
  url?: string | null;
}

/**
 * Determine whether a resolved icon string represents an image URL/path rather than an emoji/initial.
 */
export function isPublicImageIcon(resolvedIcon: string | null | undefined): boolean {
  const icon = String(resolvedIcon || '').trim();
  if (!icon) return false;
  return (icon.startsWith('/') && !icon.startsWith('//')) || /^https?:\/\//i.test(icon);
}

/**
 * Determine whether an icon value points to a backend-hosted uploaded public icon.
 */
export function isUploadedPublicIcon(icon: string | null | undefined): boolean {
  return typeof icon === 'string' && icon.startsWith(PUBLIC_ICON_URL_PREFIX);
}

/**
 * Validate a collection icon string against the positive allowlist:
 * empty, safe relative path (/...), valid http(s) URL, or short emoji/glyph text (<= 16 runes).
 */
export function isValidPublicIconValue(raw: string | null | undefined): boolean {
  const icon = String(raw || '').trim();
  if (!icon) return true;
  if (/[\r\n\t]/.test(icon)) return false;

  if (icon.startsWith('/')) {
    return !icon.startsWith('//') && !icon.includes('..') && !icon.includes(' ') && icon.length <= 512;
  }

  if (/^https?:\/\//i.test(icon)) {
    if (icon.length > 2048) return false;
    try {
      const parsed = new URL(icon);
      return Boolean(parsed.hostname);
    } catch {
      return false;
    }
  }

  return !icon.includes(':') && !icon.includes('/') && Array.from(icon).length <= 16;
}

/**
 * Resolve explicit icon URL or fall back to Google S2 favicon lookup from the item's URL host.
 */
export function resolvePublicItemIcon(item: PublicIconSource | null | undefined): string {
  const rawIcon = String(item?.icon || '').trim();
  if (rawIcon) return rawIcon;
  try {
    const hostname = new URL(item?.url || '').hostname;
    if (hostname) {
      return `https://www.google.com/s2/favicons?domain=${encodeURIComponent(hostname)}&sz=128`;
    }
  } catch {
    // Ignore malformed URLs and return empty fallback
  }
  return '';
}

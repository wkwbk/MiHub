export interface PublicIconSource {
  icon?: string | null;
  url?: string | null;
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

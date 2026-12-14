const FLAG_CODE_ALIASES: Record<string, string> = {
  UK: 'GB',
  TW: 'CN',
};

const REGIONAL_INDICATOR_START = 0x1f1e6;
const REGIONAL_INDICATOR_END = 0x1f1ff;

function decodeFlagEmojiToCode(raw: string): string {
  const cps = Array.from(raw, (ch) => ch.codePointAt(0) ?? 0);
  if (
    cps.length === 2 &&
    cps[0] >= REGIONAL_INDICATOR_START &&
    cps[0] <= REGIONAL_INDICATOR_END &&
    cps[1] >= REGIONAL_INDICATOR_START &&
    cps[1] <= REGIONAL_INDICATOR_END
  ) {
    return String.fromCharCode(cps[0] - REGIONAL_INDICATOR_START + 65, cps[1] - REGIONAL_INDICATOR_START + 65);
  }
  return '';
}

/**
 * Convert an ISO 3166-1 alpha-2 code or regional-indicator flag emoji
 * (with `UK` -> `GB` and `TW` -> `CN` normalization) into a canonical flag emoji,
 * returning `fallback` for invalid/`XX` codes.
 */
export function countryCodeToFlagEmoji(code?: string | null, fallback = ''): string {
  const trimmed = String(code || '').trim();
  if (!trimmed) {
    return fallback;
  }
  const decoded = decodeFlagEmojiToCode(trimmed) || trimmed;
  const upper = decoded.toUpperCase();
  const normalized = FLAG_CODE_ALIASES[upper] || upper;
  if (!/^[A-Z]{2}$/.test(normalized) || normalized === 'XX') {
    return fallback;
  }
  const offset = REGIONAL_INDICATOR_START - 65;
  return String.fromCodePoint(normalized.charCodeAt(0) + offset, normalized.charCodeAt(1) + offset);
}

export function countryCodeToFlag(code?: string): string {
  const norm = (code || '').trim().toUpperCase();
  if (!/^[A-Z]{2}$/.test(norm)) return '';
  return String.fromCodePoint(0x1f1e6 + (norm.charCodeAt(0) - 65), 0x1f1e6 + (norm.charCodeAt(1) - 65));
}

const displayNamesCache = new Map<string, Intl.DisplayNames>();

export function getCountryDisplayName(code?: string, fallbackName?: string, locale = 'zh-CN'): string {
  const norm = (code || '').trim().toUpperCase();
  if (/^[A-Z]{2}$/.test(norm) && typeof Intl !== 'undefined' && typeof Intl.DisplayNames === 'function') {
    try {
      let formatter = displayNamesCache.get(locale);
      if (!formatter) {
        formatter = new Intl.DisplayNames([locale], { type: 'region' });
        displayNamesCache.set(locale, formatter);
      }
      const localized = formatter.of(norm);
      if (localized) return localized;
    } catch {
      // Fallback below
    }
  }
  return fallbackName || norm || 'Unknown';
}

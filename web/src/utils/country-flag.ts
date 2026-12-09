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

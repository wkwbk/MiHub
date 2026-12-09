import { COUNTRY_CODE_TO_ZH, countryCodeToFlagEmoji } from '@/core/node/country-catalog.js';

export { COUNTRY_CODE_TO_ZH, countryCodeToFlagEmoji };

export interface InspectCountryInput {
  countryCode?: string;
  country?: string;
  flag?: string;
}

let zhRegionDisplayNames: Intl.DisplayNames | null | undefined;

function resolveIntlZhRegionName(code: string): string {
  const normalized = code === 'UK' ? 'GB' : code;
  if (!/^[A-Z]{2}$/.test(normalized)) return '';
  if (zhRegionDisplayNames === undefined) {
    try {
      zhRegionDisplayNames =
        typeof Intl !== 'undefined' && typeof Intl.DisplayNames === 'function'
          ? new Intl.DisplayNames(['zh-CN'], { type: 'region' })
          : null;
    } catch {
      zhRegionDisplayNames = null;
    }
  }
  if (!zhRegionDisplayNames) return '';
  try {
    const resolved = zhRegionDisplayNames.of(normalized);
    return resolved && resolved !== normalized ? resolved : '';
  } catch {
    return '';
  }
}

export function formatInspectCountryDisplay(info: InspectCountryInput | null | undefined): {
  code: string;
  flag: string;
  name: string;
  text: string;
} {
  const code = String(info?.countryCode || '')
    .trim()
    .toUpperCase();
  const rawFlag = typeof info?.flag === 'string' ? info.flag.trim() : '';
  const flag = countryCodeToFlagEmoji(code) || countryCodeToFlagEmoji(rawFlag) || rawFlag.replace(/🇹🇼/g, '🇨🇳');
  const rawCountry = typeof info?.country === 'string' ? info.country.trim() : '';
  const name =
    COUNTRY_CODE_TO_ZH[code] ||
    resolveIntlZhRegionName(code) ||
    (rawCountry && rawCountry !== code ? rawCountry : code);
  const text = flag && name && name !== code ? `${flag} ${name}` : flag ? `${flag} ${code}` : name || code;
  return { code, flag, name, text };
}

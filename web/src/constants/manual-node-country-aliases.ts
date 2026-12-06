import { COUNTRY_SEARCH_ALIAS_MAP } from '@/core/node/country-catalog.js';

const ALIAS_KEY_REDIRECTS: Record<string, string> = {
  uk: 'gb',
  usa: 'us',
};

export function getCountrySearchAliases(term: string): string[] {
  const normalized = String(term || '')
    .trim()
    .toLowerCase();
  if (!normalized) return [];
  const resolvedKey = ALIAS_KEY_REDIRECTS[normalized] || normalized;
  return COUNTRY_SEARCH_ALIAS_MAP[resolvedKey] || [];
}

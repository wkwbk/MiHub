import { COUNTRY_SEARCH_ALIAS_MAP } from '@/core/node/country-catalog.js';

export { COUNTRY_SEARCH_ALIAS_MAP };

export const MANUAL_NODE_COUNTRY_ALIAS_MAP = COUNTRY_SEARCH_ALIAS_MAP;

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

import { REGION_EMOJI } from './region-emoji.js';
import { countryCodeToFlagEmoji } from '@/utils/country-flag.js';
import generatedGeoCatalog from './geo-catalog.generated.json';

export interface CountryCatalogEntry {
  code: string;
  zh: string;
  displayZh?: string;
  altCodes?: readonly string[];
  templateCode?: string;
  searchAliases?: readonly string[];
  searchCodes?: readonly string[];
  includeInSearchMap?: boolean;
}

export const COUNTRY_CATALOG: readonly CountryCatalogEntry[] =
  generatedGeoCatalog.countries as readonly CountryCatalogEntry[];

const countryCodeToZh: Record<string, string> = {};
const regionZhToCode: Record<string, string> = {
  其他: 'OTHER',
};
const countrySearchAliasMap: Record<string, string[]> = {};

for (const entry of COUNTRY_CATALOG) {
  const displayName = entry.displayZh || entry.zh;
  countryCodeToZh[entry.code] = displayName;
  if (entry.altCodes) {
    for (const alt of entry.altCodes) {
      countryCodeToZh[alt] = displayName;
    }
  }

  regionZhToCode[entry.zh] = entry.templateCode || entry.code;
  if (entry.displayZh && entry.displayZh !== entry.zh) {
    regionZhToCode[entry.displayZh] = entry.templateCode || entry.code;
  }

  if (entry.includeInSearchMap) {
    const flag = REGION_EMOJI[entry.zh] || countryCodeToFlagEmoji(entry.code);
    const aliases = new Set<string>();
    if (flag) aliases.add(flag);
    aliases.add(displayName);
    if (entry.zh !== displayName) aliases.add(entry.zh);
    if (entry.searchAliases) {
      for (const alias of entry.searchAliases) {
        if (alias) aliases.add(alias);
      }
    }
    aliases.add(entry.code.toLowerCase());
    if (entry.searchCodes) {
      for (const extra of entry.searchCodes) {
        if (extra) aliases.add(extra.toLowerCase());
      }
    }
    countrySearchAliasMap[entry.code.toLowerCase()] = [...aliases];
  }
}

export const COUNTRY_CODE_TO_ZH: Record<string, string> = countryCodeToZh;
export const REGION_ZH_TO_CODE: Record<string, string> = regionZhToCode;
export const COUNTRY_SEARCH_ALIAS_MAP: Record<string, string[]> = countrySearchAliasMap;

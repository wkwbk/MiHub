import { REGION_EMOJI } from './region-emoji.js';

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

export const COUNTRY_CATALOG: readonly CountryCatalogEntry[] = [
  { code: 'HK', zh: '香港', searchAliases: ['HK'], includeInSearchMap: true },
  { code: 'TW', zh: '台湾', searchAliases: ['臺灣'], includeInSearchMap: true },
  { code: 'MO', zh: '澳门' },
  { code: 'SG', zh: '新加坡', searchAliases: ['狮城'], includeInSearchMap: true },
  { code: 'JP', zh: '日本', includeInSearchMap: true },
  { code: 'US', zh: '美国', searchAliases: ['美國'], searchCodes: ['usa'], includeInSearchMap: true },
  { code: 'KR', zh: '韩国', searchAliases: ['韓國'], includeInSearchMap: true },
  {
    code: 'GB',
    zh: '英国',
    altCodes: ['UK'],
    templateCode: 'UK',
    searchAliases: ['英國'],
    searchCodes: ['uk'],
    includeInSearchMap: true,
  },
  { code: 'DE', zh: '德国', searchAliases: ['德國'], includeInSearchMap: true },
  { code: 'FR', zh: '法国', searchAliases: ['法國'], includeInSearchMap: true },
  { code: 'CA', zh: '加拿大', includeInSearchMap: true },
  { code: 'AU', zh: '澳大利亚', searchAliases: ['澳洲', '澳大利亞'], includeInSearchMap: true },
  { code: 'CN', zh: '中国', searchAliases: ['大陸', '内地'], includeInSearchMap: true },
  { code: 'MY', zh: '马来西亚', searchAliases: ['馬來西亞'], includeInSearchMap: true },
  { code: 'TH', zh: '泰国', searchAliases: ['泰國'], includeInSearchMap: true },
  { code: 'VN', zh: '越南', includeInSearchMap: true },
  { code: 'PH', zh: '菲律宾', searchAliases: ['菲律賓'], includeInSearchMap: true },
  { code: 'ID', zh: '印尼', searchAliases: ['印度尼西亚'], includeInSearchMap: true },
  { code: 'IN', zh: '印度', includeInSearchMap: true },
  { code: 'PK', zh: '巴基斯坦', includeInSearchMap: true },
  { code: 'BD', zh: '孟加拉', displayZh: '孟加拉国', searchAliases: ['孟加拉國'], includeInSearchMap: true },
  { code: 'AE', zh: '阿联酋', searchAliases: ['阿聯酋'], includeInSearchMap: true },
  { code: 'SA', zh: '沙特', displayZh: '沙特阿拉伯', includeInSearchMap: true },
  { code: 'TR', zh: '土耳其', includeInSearchMap: true },
  { code: 'RU', zh: '俄罗斯', searchAliases: ['俄羅斯'], includeInSearchMap: true },
  { code: 'BR', zh: '巴西', includeInSearchMap: true },
  { code: 'MX', zh: '墨西哥', includeInSearchMap: true },
  { code: 'AR', zh: '阿根廷', includeInSearchMap: true },
  { code: 'CL', zh: '智利', includeInSearchMap: true },
  { code: 'ZA', zh: '南非', includeInSearchMap: true },
  { code: 'EG', zh: '埃及', includeInSearchMap: true },
  { code: 'NG', zh: '尼日利亚', searchAliases: ['尼日利亞'], includeInSearchMap: true },
  { code: 'KE', zh: '肯尼亚', searchAliases: ['肯尼亞'], includeInSearchMap: true },
  { code: 'IL', zh: '以色列', includeInSearchMap: true },
  { code: 'IR', zh: '伊朗', includeInSearchMap: true },
  { code: 'IQ', zh: '伊拉克', includeInSearchMap: true },
  { code: 'UA', zh: '乌克兰', searchAliases: ['烏克蘭'], includeInSearchMap: true },
  { code: 'PL', zh: '波兰', searchAliases: ['波蘭'], includeInSearchMap: true },
  { code: 'CZ', zh: '捷克', includeInSearchMap: true },
  { code: 'HU', zh: '匈牙利', includeInSearchMap: true },
  { code: 'RO', zh: '罗马尼亚', searchAliases: ['羅馬尼亞'], includeInSearchMap: true },
  { code: 'GR', zh: '希腊', searchAliases: ['希臘'], includeInSearchMap: true },
  { code: 'PT', zh: '葡萄牙', includeInSearchMap: true },
  { code: 'ES', zh: '西班牙', includeInSearchMap: true },
  { code: 'IT', zh: '意大利', includeInSearchMap: true },
  { code: 'NL', zh: '荷兰', searchAliases: ['荷蘭'], includeInSearchMap: true },
  { code: 'BE', zh: '比利时', searchAliases: ['比利時'], includeInSearchMap: true },
  { code: 'SE', zh: '瑞典', includeInSearchMap: true },
  { code: 'NO', zh: '挪威', includeInSearchMap: true },
  { code: 'DK', zh: '丹麦', searchAliases: ['丹麥'], includeInSearchMap: true },
  { code: 'FI', zh: '芬兰', searchAliases: ['芬蘭'], includeInSearchMap: true },
  { code: 'CH', zh: '瑞士', includeInSearchMap: true },
  { code: 'AT', zh: '奥地利', searchAliases: ['奧地利'], includeInSearchMap: true },
  { code: 'IE', zh: '爱尔兰', searchAliases: ['愛爾蘭'], includeInSearchMap: true },
  { code: 'NZ', zh: '新西兰', searchAliases: ['紐西蘭'], includeInSearchMap: true },
  { code: 'LU', zh: '卢森堡' },
  { code: 'IS', zh: '冰岛' },
  { code: 'EE', zh: '爱沙尼亚' },
  { code: 'LV', zh: '拉脱维亚' },
  { code: 'LT', zh: '立陶宛' },
  { code: 'MD', zh: '摩尔多瓦' },
  { code: 'KZ', zh: '哈萨克斯坦' },
  { code: 'CO', zh: '哥伦比亚' },
  { code: 'PE', zh: '秘鲁' },
  { code: 'KH', zh: '柬埔寨' },
  { code: 'MM', zh: '缅甸' },
  { code: 'LA', zh: '老挝' },
  { code: 'MN', zh: '蒙古' },
  { code: 'NP', zh: '尼泊尔' },
  { code: 'RS', zh: '塞尔维亚' },
  { code: 'HR', zh: '克罗地亚' },
  { code: 'SK', zh: '斯洛伐克' },
  { code: 'SI', zh: '斯洛文尼亚' },
  { code: 'CY', zh: '塞浦路斯' },
  { code: 'MT', zh: '马耳他' },
] as const;

export function countryCodeToFlagEmoji(code?: string | null): string {
  const raw = String(code || '')
    .trim()
    .toUpperCase();
  const normalized = raw === 'UK' ? 'GB' : raw;
  if (!/^[A-Z]{2}$/.test(normalized)) return '';
  const offset = 0x1f1e6 - 65;
  return String.fromCodePoint(normalized.charCodeAt(0) + offset, normalized.charCodeAt(1) + offset);
}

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

export const COUNTRY_CODE_TO_ZH: Record<string, string> = {
  HK: '香港',
  TW: '台湾',
  MO: '澳门',
  JP: '日本',
  SG: '新加坡',
  US: '美国',
  KR: '韩国',
  GB: '英国',
  UK: '英国',
  DE: '德国',
  FR: '法国',
  CA: '加拿大',
  AU: '澳大利亚',
  NL: '荷兰',
  RU: '俄罗斯',
  IN: '印度',
  TR: '土耳其',
  MY: '马来西亚',
  TH: '泰国',
  VN: '越南',
  PH: '菲律宾',
  ID: '印尼',
  CN: '中国',
  IE: '爱尔兰',
  IT: '意大利',
  ES: '西班牙',
  SE: '瑞典',
  CH: '瑞士',
  PL: '波兰',
  BR: '巴西',
  AE: '阿联酋',
  UA: '乌克兰',
  FI: '芬兰',
  NO: '挪威',
  AT: '奥地利',
  BE: '比利时',
  CZ: '捷克',
  RO: '罗马尼亚',
  BG: '保加利亚',
  GR: '希腊',
  PT: '葡萄牙',
  NZ: '新西兰',
  ZA: '南非',
  MX: '墨西哥',
  AR: '阿根廷',
  CL: '智利',
  IL: '以色列',
  SA: '沙特阿拉伯',
  DK: '丹麦',
  HU: '匈牙利',
  LU: '卢森堡',
  IS: '冰岛',
  EE: '爱沙尼亚',
  LV: '拉脱维亚',
  LT: '立陶宛',
  MD: '摩尔多瓦',
  KZ: '哈萨克斯坦',
  CO: '哥伦比亚',
  PE: '秘鲁',
  EG: '埃及',
  NG: '尼日利亚',
  PK: '巴基斯坦',
  BD: '孟加拉国',
  KH: '柬埔寨',
  MM: '缅甸',
  LA: '老挝',
  MN: '蒙古',
  NP: '尼泊尔',
  RS: '塞尔维亚',
  HR: '克罗地亚',
  SK: '斯洛伐克',
  SI: '斯洛文尼亚',
  CY: '塞浦路斯',
  MT: '马耳他',
};

export function countryCodeToFlagEmoji(code?: string | null): string {
  const raw = String(code || '')
    .trim()
    .toUpperCase();
  const normalized = raw === 'UK' ? 'GB' : raw;
  if (!/^[A-Z]{2}$/.test(normalized)) return '';
  const offset = 0x1f1e6 - 65;
  return String.fromCodePoint(normalized.charCodeAt(0) + offset, normalized.charCodeAt(1) + offset);
}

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
  const flag = (typeof info?.flag === 'string' && info.flag.trim()) || countryCodeToFlagEmoji(code);
  const rawCountry = typeof info?.country === 'string' ? info.country.trim() : '';
  const name =
    COUNTRY_CODE_TO_ZH[code] ||
    resolveIntlZhRegionName(code) ||
    (rawCountry && rawCountry !== code ? rawCountry : code);
  const text = flag && name && name !== code ? `${flag} ${name}` : flag ? `${flag} ${code}` : name || code;
  return { code, flag, name, text };
}

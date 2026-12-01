import { applyManualNodeName } from '@/core/node/node-cleaner.js';
import { extractNodeRegion, getRegionEmoji } from '@/core/node/geo-utils.js';
import { extractNodeMetadata } from '@/core/node/metadata-extractor.js';
import { isSafeUserRegexPattern } from '@/core/utils/regex-safety.js';
import type { StoreResourceItem } from '@/queries/useAppDataQueries.js';
import type { NodeRenameUpdate } from '@/stores/useDataStore.js';
import { extractHostAndPort } from '@/lib/utils.js';
import { getItemTags } from '@/utils/tags.js';
import { getManualNodeProtocol, type NodeInspectMap } from './filters.js';

export type BatchRenameMode = 'rules' | 'template' | 'lines';
export type BatchRenameIndexScope = 'global' | 'region' | 'protocol' | 'regionProtocol';

export interface BatchRenameRulesConfig {
  find?: string;
  replace?: string;
  useRegex?: boolean;
  caseSensitive?: boolean;
  prefix?: string;
  suffix?: string;
  stripEmoji?: boolean;
  trimWhitespace?: boolean;
}

export interface BatchRenameTemplateConfig {
  template: string;
  indexStart?: number;
  indexPad?: number;
  indexScope?: BatchRenameIndexScope;
  enableEmoji?: boolean;
}

export interface BatchRenamePreviewItem {
  id: string;
  oldName: string;
  newName: string;
  oldUrl: string;
  newUrl: string;
  changed: boolean;
}

export interface BatchRenamePlan {
  items: BatchRenamePreviewItem[];
  totalCount: number;
  changedCount: number;
  error: string | null;
  lineCountMismatch: { expected: number; actual: number } | null;
}

export const BATCH_RENAME_TEMPLATE_VARS = [
  '{emoji}',
  '{regionZh}',
  '{region}',
  '{protocol}',
  '{PROTOCOL}',
  '{name}',
  '{cleanName}',
  '{tag}',
  '{server}',
  '{port}',
  '{index}',
  '{index:2}',
] as const;

export const BATCH_RENAME_TEMPLATE_PRESETS = [
  { key: 'regionProtocolIndex', template: '{emoji}{region}-{PROTOCOL}-{index:2}' },
  { key: 'regionZhIndex', template: '{emoji}{regionZh} {index:2}' },
  { key: 'tagName', template: '[{tag}] {cleanName}' },
  { key: 'protocolServer', template: '{PROTOCOL} | {server}:{port}' },
] as const;

const REGION_ZH_TO_CODE: Record<string, string> = {
  香港: 'HK',
  台湾: 'TW',
  日本: 'JP',
  新加坡: 'SG',
  美国: 'US',
  韩国: 'KR',
  英国: 'UK',
  德国: 'DE',
  法国: 'FR',
  加拿大: 'CA',
  澳大利亚: 'AU',
  荷兰: 'NL',
  俄罗斯: 'RU',
  印度: 'IN',
  土耳其: 'TR',
  马来西亚: 'MY',
  泰国: 'TH',
  越南: 'VN',
  菲律宾: 'PH',
  印尼: 'ID',
  中国: 'CN',
  其他: 'OTHER',
};

const CODE_TO_REGION_ZH: Record<string, string> = {
  HK: '香港',
  TW: '台湾',
  JP: '日本',
  SG: '新加坡',
  US: '美国',
  KR: '韩国',
  UK: '英国',
  GB: '英国',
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
};

function countryCodeToFlagEmoji(code: string): string {
  const raw = String(code || '')
    .trim()
    .toUpperCase();
  const normalized = raw === 'UK' ? 'GB' : raw;
  if (!/^[A-Z]{2}$/.test(normalized)) return '';
  const offset = 0x1f1e6 - 65;
  return String.fromCodePoint(normalized.charCodeAt(0) + offset, normalized.charCodeAt(1) + offset);
}

const EMOJI_FLAG_STRIP_REGEX =
  /[\u{1F1E6}-\u{1F1FF}]{2}|\u{1F3F4}[\u{E0061}-\u{E007A}]{2,}\u{E007F}|[\u{1F3F1}\u{1F3F3}\u{1F3F4}\u{1F6A9}\u{1F3C1}\u{1F38C}]/gu;

function stripEmojiFromName(name: string): string {
  return String(name || '')
    .replace(EMOJI_FLAG_STRIP_REGEX, '')
    .replace(/\s{2,}/g, ' ')
    .trim();
}

function getScopeKey(region: string, protocol: string, scope: BatchRenameIndexScope): string {
  switch (scope) {
    case 'region':
      return `r:${region}`;
    case 'protocol':
      return `p:${protocol}`;
    case 'regionProtocol':
      return `rp:${region}|${protocol}`;
    default:
      return 'global';
  }
}

function renderBatchTemplate(template: string, vars: Record<string, string | number>, indexNum: number): string {
  return String(template || '')
    .replace(/\{([a-zA-Z0-9_]+)(?::(\d+))?\}/g, (_match, key: string, padWidth?: string) => {
      if (key === 'index') {
        const width = padWidth ? Number.parseInt(padWidth, 10) : 0;
        return width > 0 ? String(indexNum).padStart(width, '0') : String(indexNum);
      }
      const val = vars[key];
      return val === undefined || val === null ? '' : String(val);
    })
    .replace(/\s{2,}/g, ' ')
    .trim();
}

function buildErrorPlan(nodes: StoreResourceItem[], error: string): BatchRenamePlan {
  const items = nodes.map((node) => {
    const oldName = String(node.name || '').trim();
    return {
      id: node.id,
      oldName,
      newName: oldName,
      oldUrl: node.url,
      newUrl: node.url,
      changed: false,
    };
  });
  return {
    items,
    totalCount: items.length,
    changedCount: 0,
    error,
    lineCountMismatch: null,
  };
}

export function buildBatchRenamePlan(
  nodes: StoreResourceItem[],
  config: {
    mode: BatchRenameMode;
    rules?: BatchRenameRulesConfig;
    template?: BatchRenameTemplateConfig;
    linesText?: string;
    inspectMap?: NodeInspectMap;
  },
): BatchRenamePlan {
  const list = Array.isArray(nodes) ? nodes : [];
  if (list.length === 0) {
    return { items: [], totalCount: 0, changedCount: 0, error: null, lineCountMismatch: null };
  }

  if (config.mode === 'rules') {
    const rules = config.rules || {};
    const find = rules.find ?? '';
    const replace = rules.replace ?? '';
    const prefix = rules.prefix ?? '';
    const suffix = rules.suffix ?? '';
    const stripEmoji = Boolean(rules.stripEmoji);
    const trimWhitespace = rules.trimWhitespace !== false;

    let findRegex: RegExp | null = null;
    if (find && rules.useRegex) {
      try {
        findRegex = new RegExp(find, rules.caseSensitive ? 'g' : 'gi');
      } catch {
        return buildErrorPlan(list, 'INVALID_REGEX');
      }
      if (!isSafeUserRegexPattern(find, 512)) {
        return buildErrorPlan(list, 'UNSAFE_REGEX');
      }
    }

    const items: BatchRenamePreviewItem[] = list.map((node) => {
      const oldName = String(node.name || '');
      let next = oldName;

      if (stripEmoji) {
        next = stripEmojiFromName(next);
      }

      if (find) {
        if (findRegex) {
          findRegex.lastIndex = 0;
          next = next.replace(findRegex, replace);
        } else if (rules.caseSensitive) {
          next = next.split(find).join(replace);
        } else {
          const escaped = find.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
          next = next.replace(new RegExp(escaped, 'gi'), replace);
        }
      }

      if (prefix || suffix) {
        next = `${prefix}${next}${suffix}`;
      }
      if (trimWhitespace) {
        next = next.trim();
      }

      const finalName = next || oldName;
      const changed = finalName !== oldName && finalName.trim().length > 0;
      const newUrl = changed ? applyManualNodeName(node.url, finalName) : node.url;
      return {
        id: node.id,
        oldName,
        newName: finalName,
        oldUrl: node.url,
        newUrl,
        changed,
      };
    });

    return {
      items,
      totalCount: items.length,
      changedCount: items.filter((item) => item.changed).length,
      error: null,
      lineCountMismatch: null,
    };
  }

  if (config.mode === 'template') {
    const tpl = config.template || { template: '{emoji}{region}-{PROTOCOL}-{index:2}' };
    const templateStr = String(tpl.template || '');
    const indexStart = typeof tpl.indexStart === 'number' && Number.isFinite(tpl.indexStart) ? tpl.indexStart : 1;
    const indexScope: BatchRenameIndexScope = tpl.indexScope || 'regionProtocol';
    const enableEmoji = tpl.enableEmoji !== false;
    const counters = new Map<string, number>();

    const items: BatchRenamePreviewItem[] = list.map((node) => {
      const oldName = String(node.name || '').trim();
      const metadata = extractNodeMetadata(oldName);
      const inspectInfo = node.id ? config.inspectMap?.[node.id] : undefined;
      const protocolLower = getManualNodeProtocol(node.url);
      const protocolUpper = protocolLower.toUpperCase();
      const hostPort = extractHostAndPort(node.url);
      const tags = getItemTags(node);

      let regionZh = '';
      let regionCode = '';
      let emojiRaw = '';

      if (inspectInfo?.countryCode && !inspectInfo.isRelay) {
        regionCode = String(inspectInfo.countryCode).trim().toUpperCase();
        regionZh =
          CODE_TO_REGION_ZH[regionCode] ||
          (typeof inspectInfo.country === 'string' && inspectInfo.country.trim()
            ? inspectInfo.country.trim()
            : regionCode);
        emojiRaw =
          (typeof inspectInfo.flag === 'string' && inspectInfo.flag.trim()) ||
          getRegionEmoji(regionZh) ||
          countryCodeToFlagEmoji(regionCode);
      } else {
        regionZh = extractNodeRegion(oldName);
        regionCode = REGION_ZH_TO_CODE[regionZh] || 'OTHER';
        emojiRaw = (regionZh !== '其他' ? getRegionEmoji(regionZh) : '') || metadata.flag || '';
      }

      const emojiText = enableEmoji ? (emojiRaw ? `${emojiRaw} ` : '') : '';

      const scopeKey = getScopeKey(regionCode, protocolLower, indexScope);
      const currentIdx = counters.get(scopeKey) ?? indexStart;
      counters.set(scopeKey, currentIdx + 1);

      const vars = {
        emoji: emojiText ? `${emojiText} ` : '',
        regionZh,
        region: regionCode,
        protocol: protocolLower,
        PROTOCOL: protocolUpper,
        name: oldName,
        cleanName: metadata.cleanName || oldName,
        tag: tags[0] || '',
        server: hostPort.host || '',
        port: hostPort.port || '',
      };

      const rendered = templateStr.trim() ? renderBatchTemplate(templateStr, vars, currentIdx) : oldName;
      const finalName = rendered || oldName;
      const changed = finalName !== oldName && finalName.trim().length > 0;
      const newUrl = changed ? applyManualNodeName(node.url, finalName) : node.url;
      return {
        id: node.id,
        oldName,
        newName: finalName,
        oldUrl: node.url,
        newUrl,
        changed,
      };
    });

    return {
      items,
      totalCount: items.length,
      changedCount: items.filter((item) => item.changed).length,
      error: null,
      lineCountMismatch: null,
    };
  }

  // lines mode
  const rawText = String(config.linesText ?? '');
  const rawLines = rawText.split(/\r?\n/);
  // Trim single trailing empty line added by common editors/copying
  if (rawLines.length > list.length && rawLines[rawLines.length - 1] === '') {
    rawLines.pop();
  }
  const hasAnyNonEmpty = rawLines.some((line) => line.trim().length > 0);
  const lineCountMismatch =
    hasAnyNonEmpty && rawLines.length !== list.length ? { expected: list.length, actual: rawLines.length } : null;

  const items: BatchRenamePreviewItem[] = list.map((node, index) => {
    const oldName = String(node.name || '').trim();
    const candidate = index < rawLines.length ? rawLines[index].trim() : '';
    const finalName = candidate || oldName;
    const changed = Boolean(candidate) && finalName !== oldName;
    const newUrl = changed ? applyManualNodeName(node.url, finalName) : node.url;
    return {
      id: node.id,
      oldName,
      newName: finalName,
      oldUrl: node.url,
      newUrl,
      changed,
    };
  });

  return {
    items,
    totalCount: items.length,
    changedCount: items.filter((item) => item.changed).length,
    error: null,
    lineCountMismatch,
  };
}

export function extractRenameUpdates(plan: BatchRenamePlan): NodeRenameUpdate[] {
  if (!plan || plan.error) return [];
  return plan.items
    .filter((item) => item.changed && item.newName.trim().length > 0)
    .map((item) => ({
      id: item.id,
      name: item.newName.trim(),
      url: item.newUrl,
    }));
}

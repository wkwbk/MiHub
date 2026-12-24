import type {
  OperatorDedupParams,
  OperatorFilterParams,
  OperatorResolveDomainParams,
  OperatorRule,
  OperatorSetPropertyParams,
  OperatorSortParams,
} from '@/core/types.js';

interface RenameSummaryParams {
  regex?: { enabled?: boolean; rules?: unknown };
  template?: { enabled?: boolean; template?: string };
}

export interface OperatorSummaryToken {
  prefix?: string;
  text: string;
  mono?: boolean;
}

type TranslateFn = (key: string, params?: Record<string, unknown>) => string;

const REGION_EN_LABELS: Record<string, string> = {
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
};

const formatRegion = (name: string, locale: string): string =>
  locale === 'en-US' ? REGION_EN_LABELS[name] || name : name;

const countRules = (rules: unknown): number => {
  if (Array.isArray(rules)) {
    return rules.filter((r) => {
      if (typeof r === 'string') return r.trim().length > 0;
      if (r && typeof r === 'object' && 'pattern' in r) {
        return String((r as { pattern?: unknown }).pattern ?? '').trim().length > 0;
      }
      return false;
    }).length;
  }
  if (typeof rules === 'string') {
    return rules
      .split(/\r?\n/)
      .map((s) => s.trim())
      .filter(Boolean).length;
  }
  return 0;
};

const summarizeFilterTokens = (
  params: OperatorFilterParams,
  t: TranslateFn,
  locale: string,
): OperatorSummaryToken[] => {
  const tokens: OperatorSummaryToken[] = [];
  if (params.useless?.enabled) {
    tokens.push({ text: t('operators.summaryUseless') });
  }
  if (params.protocols?.enabled && Array.isArray(params.protocols.values) && params.protocols.values.length > 0) {
    const shown = params.protocols.values
      .slice(0, 3)
      .map((v) => v.toUpperCase())
      .join(' / ');
    const extra = params.protocols.values.length > 3 ? ` +${params.protocols.values.length - 3}` : '';
    tokens.push({ text: `${shown}${extra}`, mono: true });
  }
  if (params.regions?.enabled && Array.isArray(params.regions.values) && params.regions.values.length > 0) {
    const shown = params.regions.values
      .slice(0, 3)
      .map((v) => formatRegion(v, locale))
      .join(' / ');
    const extra = params.regions.values.length > 3 ? ` +${params.regions.values.length - 3}` : '';
    tokens.push({ text: `${shown}${extra}` });
  }
  if (params.include?.enabled) {
    const n = countRules(params.include.rules);
    if (n > 0) tokens.push({ text: t('operators.summaryIncludeCount', { count: n }) });
  }
  if (params.exclude?.enabled) {
    const n = countRules(params.exclude.rules);
    if (n > 0) tokens.push({ text: t('operators.summaryExcludeCount', { count: n }) });
  }
  return tokens;
};

const summarizeRenameTokens = (params: RenameSummaryParams, t: TranslateFn): OperatorSummaryToken[] => {
  const tokens: OperatorSummaryToken[] = [];
  if (params.regex?.enabled) {
    const n = countRules(params.regex.rules);
    if (n > 0) tokens.push({ text: t('operators.summaryRegexCount', { count: n }) });
  }
  if (params.template?.enabled && typeof params.template.template === 'string' && params.template.template.trim()) {
    tokens.push({ text: params.template.template.trim(), mono: true });
  }
  return tokens;
};

const SORT_KEY_LABEL_KEYS: Record<string, string> = {
  region: 'operators.sortKeyRegion',
  protocol: 'operators.sortKeyProtocol',
  name: 'operators.sortKeyName',
  regex: 'operators.sortKeyRegex',
  tag: 'operators.sortKeyTag',
  server: 'operators.sortKeyServer',
  port: 'operators.sortKeyPort',
};

const summarizeSortTokens = (
  params: OperatorSortParams,
  t: TranslateFn,
  locale: string,
): OperatorSummaryToken[] => {
  const keys = Array.isArray(params.keys) ? params.keys : [];
  if (keys.length === 0) return [];
  const tokens: OperatorSummaryToken[] = [];
  for (const k of keys.slice(0, 2)) {
    const label = t(SORT_KEY_LABEL_KEYS[k.key] || k.key);
    if (k.key === 'region' && Array.isArray(k.customOrder) && k.customOrder.length > 0) {
      const preview = k.customOrder
        .slice(0, 3)
        .map((r) => formatRegion(r, locale))
        .join(' / ');
      tokens.push({ prefix: label, text: `${preview}${k.customOrder.length > 3 ? '…' : ''}` });
      continue;
    }
    if (k.key === 'protocol' && Array.isArray(k.customOrder) && k.customOrder.length > 0) {
      const preview = k.customOrder
        .slice(0, 3)
        .map((p) => p.toUpperCase())
        .join(' / ');
      tokens.push({ prefix: label, text: `${preview}${k.customOrder.length > 3 ? '…' : ''}`, mono: true });
      continue;
    }
    if (k.key === 'regex' && Array.isArray(k.customOrder) && k.customOrder.length > 0) {
      tokens.push({ text: `${label} ${k.customOrder.length}` });
      continue;
    }
    tokens.push({ text: `${label} ${k.order === 'desc' ? '↓' : '↑'}` });
  }
  if (keys.length > 2) {
    tokens.push({ text: `+${keys.length - 2}`, mono: true });
  }
  return tokens;
};

const summarizeDedupTokens = (params: OperatorDedupParams, t: TranslateFn): OperatorSummaryToken[] => {
  const modeKey = params.mode === 'url' ? 'operators.dedupFullUrl' : 'operators.dedupServerPort';
  const tokens: OperatorSummaryToken[] = [{ text: t(modeKey) }];
  const order = params.prefer?.protocolOrder;
  if (Array.isArray(order) && order.length > 0) {
    tokens.push({
      text: order
        .slice(0, 3)
        .map((p) => p.toUpperCase())
        .join(' / '),
      mono: true,
    });
  }
  return tokens;
};

const summarizeSetPropertyTokens = (params: OperatorSetPropertyParams, t: TranslateFn): OperatorSummaryToken[] => {
  const tokens: OperatorSummaryToken[] = [];
  if (params.udp === true || params.udp === 'true') tokens.push({ text: 'UDP ON', mono: true });
  else if (params.udp === false || params.udp === 'false') tokens.push({ text: 'UDP OFF', mono: true });
  if (params.tfo === true || params.tfo === 'true') tokens.push({ text: 'TFO ON', mono: true });
  else if (params.tfo === false || params.tfo === 'false') tokens.push({ text: 'TFO OFF', mono: true });
  if (params.skipCertVerify === true || params.skipCertVerify === 'true') {
    tokens.push({ text: 'Insecure ON', mono: true });
  } else if (params.skipCertVerify === false || params.skipCertVerify === 'false') {
    tokens.push({ text: 'Insecure OFF', mono: true });
  }
  if (params.clearDialerProxy) {
    tokens.push({ text: t('operators.summaryClearDialer') });
  } else if (typeof params.dialerProxy === 'string' && params.dialerProxy.trim()) {
    tokens.push({ text: `dialer: ${params.dialerProxy.trim()}`, mono: true });
  }
  if (typeof params.interfaceName === 'string' && params.interfaceName.trim()) {
    tokens.push({ text: `iface: ${params.interfaceName.trim()}`, mono: true });
  }
  if (typeof params.ipVersion === 'string' && params.ipVersion.trim()) {
    tokens.push({ text: params.ipVersion.trim(), mono: true });
  }
  if (params.match?.enabled) {
    tokens.push({ text: t('operators.summaryScopeLimited') });
  }
  return tokens;
};

const PROVIDER_LABELS: Record<string, string> = {
  cloudflare: 'Cloudflare',
  alidns: 'AliDNS',
  dnspod: 'DNSPod',
  google: 'Google',
};

const summarizeResolveDomainTokens = (params: OperatorResolveDomainParams, t: TranslateFn): OperatorSummaryToken[] => {
  const provKey = String(params.provider || 'auto');
  const provider =
    provKey === 'auto'
      ? t('operators.resolveProviderAuto')
      : provKey === 'system'
        ? t('operators.resolveProviderSystem')
        : PROVIDER_LABELS[provKey] || provKey;
  const tokens: OperatorSummaryToken[] = [
    { text: provider },
    { text: String(params.ipType || 'IPv4'), mono: true },
  ];
  if (params.removeUnresolved) {
    tokens.push({ text: t('operators.summaryRemoveUnresolved') });
  }
  return tokens;
};

export function summarizeOperatorTokens(op: OperatorRule, t: TranslateFn, locale = 'zh-CN'): OperatorSummaryToken[] {
  const params = (op?.params || {}) as Record<string, unknown>;
  switch (op?.type) {
    case 'filter':
      return summarizeFilterTokens(params as OperatorFilterParams, t, locale);
    case 'rename':
      return summarizeRenameTokens(params as RenameSummaryParams, t);
    case 'sort':
      return summarizeSortTokens(params as unknown as OperatorSortParams, t, locale);
    case 'dedup':
      return summarizeDedupTokens(params as OperatorDedupParams, t);
    case 'set-property':
      return summarizeSetPropertyTokens(params as OperatorSetPropertyParams, t);
    case 'resolve-domain':
      return summarizeResolveDomainTokens(params as OperatorResolveDomainParams, t);
    default:
      return [];
  }
}

export function formatOperatorSummary(tokens: OperatorSummaryToken[], t: TranslateFn): string {
  return tokens.length > 0
    ? tokens.map((tok) => (tok.prefix ? `${tok.prefix}: ${tok.text}` : tok.text)).join(' · ')
    : t('operators.summaryEmpty');
}

export function summarizeOperator(op: OperatorRule, t: TranslateFn, locale = 'zh-CN'): string {
  return formatOperatorSummary(summarizeOperatorTokens(op, t, locale), t);
}

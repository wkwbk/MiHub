import { detectNodeProtocol, NODE_PROTOCOL_REGEX } from '@/core/protocols/constants.js';
import { isManualNodeItem, isRawConfigManualNode } from '@/core/utils/url-validators.js';
import { parseNodeInfo } from '@/core/node/geo-utils.js';
import { getCountrySearchAliases } from '@/constants/manual-node-country-aliases.js';
import { formatInspectCountryDisplay } from '@/composables/manual-nodes/country-display.js';
import type { StoreResourceItem } from '@/queries/useAppDataQueries.js';
import { getItemTags, matchesTagFilter } from '@/utils/tags.js';

export type NodeNetworkType = 'direct' | 'cdn' | 'relay' | 'unknown';
export type NodeRelayReason = 'cn_entry' | 'country_mismatch' | 'asn_mismatch' | 'subnet_mismatch' | 'verified_direct';

export interface EffectiveCountryInfo {
  countryCode: string;
  country?: string;
  flag?: string;
  isExit: boolean;
}

export function normalizeCountryCode(code?: string): string {
  if (typeof code !== 'string') return '';
  return code.trim().toUpperCase();
}

export function normalizeIp(ip?: string): string {
  if (typeof ip !== 'string') return '';
  return ip
    .trim()
    .replace(/^\[|\]$/g, '')
    .toLowerCase();
}

export function getIpFamily(ip?: string): 4 | 6 | 0 {
  const clean = normalizeIp(ip);
  if (!clean) return 0;
  if (clean.includes(':')) return 6;
  if (/^\d{1,3}(?:\.\d{1,3}){3}$/.test(clean)) return 4;
  return 0;
}

export function isDualStackDirectInspect(info: NodeInspectInfo | null | undefined, fallbackEntryIp = ''): boolean {
  if (!info) return false;
  const isRelay = Boolean(info.isRelay || info.networkType === 'relay');
  if (isRelay || info.networkType !== 'direct') return false;
  const entryIp = (typeof info.ip === 'string' ? info.ip.trim() : '') || fallbackEntryIp.trim();
  const exitIp = typeof info.exitIp === 'string' ? info.exitIp.trim() : '';
  if (!entryIp || !exitIp || normalizeIp(exitIp) === normalizeIp(entryIp)) {
    return false;
  }
  const entryFamily = getIpFamily(entryIp);
  const exitFamily = getIpFamily(exitIp);
  return entryFamily !== 0 && exitFamily !== 0 && entryFamily !== exitFamily;
}

export function getEffectiveCountryInfo(info: NodeInspectInfo | null | undefined): EffectiveCountryInfo | null {
  if (!info) return null;
  const exitCode = normalizeCountryCode(typeof info.exitCountryCode === 'string' ? info.exitCountryCode : '');
  if (exitCode) {
    return {
      countryCode: exitCode,
      ...(typeof info.exitCountry === 'string' && info.exitCountry ? { country: info.exitCountry } : {}),
      ...(typeof info.exitFlag === 'string' && info.exitFlag ? { flag: info.exitFlag } : {}),
      isExit: true,
    };
  }
  const entryCode = normalizeCountryCode(typeof info.countryCode === 'string' ? info.countryCode : '');
  if (entryCode && !info.isRelay) {
    return {
      countryCode: entryCode,
      ...(typeof info.country === 'string' && info.country ? { country: info.country } : {}),
      ...(typeof info.flag === 'string' && info.flag ? { flag: info.flag } : {}),
      isExit: false,
    };
  }
  return null;
}

export interface NodeInspectInfo {
  id?: string;
  __url?: string;
  ip?: string;
  isDomain?: boolean;
  country?: string;
  countryCode?: string;
  flag?: string;
  asn?: string;
  org?: string;
  cdnProvider?: string;
  exitIp?: string;
  exitCountryCode?: string;
  exitCountry?: string;
  exitFlag?: string;
  exitAsn?: string;
  exitOrg?: string;
  exitProbedAt?: string | number;
  networkType?: NodeNetworkType | string;
  isRelay?: boolean;
  relayReason?: NodeRelayReason | string;
  effectiveCountryCode?: string;
  updatedAt?: string;

  [key: string]: unknown;
}

export type NodeInspectMap = Record<string, NodeInspectInfo>;

export interface NodeAttributeFilters {
  protocol?: string;
  country?: string;
  network?: string;
}

export interface NodeAttributeOptions {
  protocols: Array<{ value: string; label: string; count: number }>;
  countries: Array<{ value: string; label: string; count: number }>;
  networks: Array<{ value: string; count: number }>;
}

export function isManualNodeEntry(item: Partial<StoreResourceItem> | null | undefined): boolean {
  if (!item) return false;
  if (isRawConfigManualNode(item)) return true;
  if (!item.url || typeof item.url !== 'string') return false;
  const trimmedUrl = item.url.trim();
  if (!trimmedUrl) return false;
  if (!/^https?:\/\//i.test(trimmedUrl)) return NODE_PROTOCOL_REGEX.test(trimmedUrl);
  return isManualNodeItem(item);
}

const PROTOCOL_LABELS: Record<string, string> = {
  anytls: 'AnyTLS',
  vless: 'VLESS',
  hysteria2: 'HY2',
  hysteria: 'Hysteria',
  tuic: 'TUIC',
  trojan: 'TROJAN',
  ssr: 'SSR',
  ss: 'SS',
  vmess: 'VMESS',
  wireguard: 'WG',
  masque: 'MASQUE',
  openvpn: 'OpenVPN',
  tailscale: 'Tailscale',
  juicity: 'Juicity',
  mieru: 'Mieru',
  ssh: 'SSH',
  socks5: 'SOCKS5',
  http: 'HTTP',
  snell: 'SNELL',
  naive: 'NAIVE',
  ssd: 'SSD',
};

export function getManualNodeProtocol(url: string | null | undefined, fallbackProtocol?: string | null): string {
  const detected = detectNodeProtocol(url || '');
  if (detected !== 'unknown') {
    const normalized = detected === 'mierus' ? 'mieru' : detected === 'https' ? 'http' : detected;
    return Object.prototype.hasOwnProperty.call(PROTOCOL_LABELS, normalized) ? normalized : normalized;
  }
  const fb = String(fallbackProtocol || '')
    .trim()
    .toLowerCase();
  if (!fb) return 'unknown';
  if (fb === 'mierus') return 'mieru';
  if (fb === 'https') return 'http';
  if (fb === 'hy2') return 'hysteria2';
  if (fb === 'hy') return 'hysteria';
  if (fb === 'wg') return 'wireguard';
  if (fb === 'socks') return 'socks5';
  return fb;
}

function getManualNodeProtocolLabel(protocol: string): string {
  return PROTOCOL_LABELS[protocol] || String(protocol || 'LINK').toUpperCase();
}

export interface FilterableManualNode {
  id?: string;
  name?: string | null;
  url?: string | null;
  protocol?: string | null;
  server?: string | null;
  port?: number | string | null;
  tags?: unknown;
}

export function matchesNodeAttributeFilters(
  node: FilterableManualNode | StoreResourceItem | null | undefined,
  attrFilters: NodeAttributeFilters | null = null,
  inspectMap: NodeInspectMap | null = null,
): boolean {
  if (!attrFilters || typeof attrFilters !== 'object') return true;
  const protocolFilter = String(attrFilters.protocol || '')
    .trim()
    .toLowerCase();
  const countryFilter = String(attrFilters.country || '')
    .trim()
    .toUpperCase();
  const networkFilter = String(attrFilters.network || '')
    .trim()
    .toLowerCase();

  if (protocolFilter && getManualNodeProtocol(node?.url, node?.protocol) !== protocolFilter) {
    return false;
  }

  if (countryFilter || networkFilter) {
    const info = node?.id ? inspectMap?.[node.id] : undefined;
    if (!info) return false;
    if (countryFilter) {
      const effectiveCountry = getEffectiveCountryInfo(info);
      if (!effectiveCountry || effectiveCountry.countryCode !== countryFilter) {
        return false;
      }
    }
    if (networkFilter) {
      const nodeNetwork = info.isRelay ? 'relay' : String(info.networkType || '').toLowerCase();
      if (nodeNetwork !== networkFilter) {
        return false;
      }
    }
  }

  return true;
}

export function collectNodeAttributeOptions(
  nodes: readonly FilterableManualNode[],
  inspectMap: NodeInspectMap = {},
): NodeAttributeOptions {
  const list = Array.isArray(nodes) ? nodes : [];
  const protocolCounts = new Map<string, number>();
  const countryCounts = new Map<string, { value: string; label: string; count: number }>();
  const networkCounts = new Map<string, number>();

  for (const node of list) {
    const proto = getManualNodeProtocol(node?.url, node?.protocol);
    if (proto && proto !== 'unknown') {
      protocolCounts.set(proto, (protocolCounts.get(proto) || 0) + 1);
    }

    const info = node?.id ? inspectMap?.[node.id] : undefined;
    if (!info) continue;

    const effectiveCountry = getEffectiveCountryInfo(info);
    if (effectiveCountry?.countryCode) {
      const code = effectiveCountry.countryCode;
      const existing = countryCounts.get(code);
      if (existing) {
        existing.count += 1;
      } else {
        const { name } = formatInspectCountryDisplay(effectiveCountry);
        countryCounts.set(code, {
          value: code,
          label: name || code,
          count: 1,
        });
      }
    }

    const net = info.isRelay ? 'relay' : String(info.networkType || '').toLowerCase();
    if (net === 'direct' || net === 'cdn' || net === 'relay') {
      networkCounts.set(net, (networkCounts.get(net) || 0) + 1);
    }
  }

  const protocols = Array.from(protocolCounts.entries())
    .map(([value, count]) => ({ value, label: getManualNodeProtocolLabel(value), count }))
    .sort((a, b) => b.count - a.count || a.label.localeCompare(b.label));

  const countries = Array.from(countryCounts.values()).sort(
    (a, b) => b.count - a.count || a.value.localeCompare(b.value),
  );

  const networkOrder = ['direct', 'cdn', 'relay'];
  const networks = networkOrder
    .filter((key) => (networkCounts.get(key) || 0) > 0)
    .map((value) => ({ value, count: networkCounts.get(value) || 0 }));

  return { protocols, countries, networks };
}

export function extractManualNodeServerHostPort(url?: string): { server: string; port: string } {
  if (!url || typeof url !== 'string') return { server: '', port: '' };
  const trimmed = url.trim();
  if (!trimmed) return { server: '', port: '' };
  const info = parseNodeInfo(trimmed);
  const server = String(info?.server || '')
    .trim()
    .replace(/^\[|\]$/g, '')
    .toLowerCase();
  const port = String(info?.port || '').trim();
  return { server, port };
}

export function filterManualNodes<T extends FilterableManualNode = StoreResourceItem>(
  nodes: readonly T[],
  searchTerm: string,
  activeTagFilters: string[] = [],
  attrFilters: NodeAttributeFilters | null = null,
  inspectMap: NodeInspectMap | null = null,
): T[] {
  let filtered = Array.isArray(nodes) ? [...nodes] : [];

  filtered = filtered.filter(
    (node) => matchesTagFilter(node, activeTagFilters) && matchesNodeAttributeFilters(node, attrFilters, inspectMap),
  );

  if (!searchTerm) {
    return filtered;
  }

  const searchQuery = searchTerm.toLowerCase().trim();
  if (!searchQuery) {
    return filtered;
  }
  const alternativeTerms = getCountrySearchAliases(searchQuery);

  return filtered.filter((node) => {
    const nodeName = String(node.name || '').toLowerCase();
    if (nodeName && nodeName.includes(searchQuery)) return true;
    for (const altTerm of alternativeTerms) {
      if (nodeName && nodeName.includes(altTerm.toLowerCase())) return true;
    }
    const tags = getItemTags(node);
    if (tags.some((tag) => tag.toLowerCase().includes(searchQuery))) return true;

    const info = node?.id ? inspectMap?.[node.id] : undefined;
    if (info) {
      if (info.ip && String(info.ip).toLowerCase().includes(searchQuery)) return true;
      if (info.country && String(info.country).toLowerCase().includes(searchQuery)) return true;
      if (info.countryCode && String(info.countryCode).toLowerCase() === searchQuery) return true;
      if (info.exitIp && String(info.exitIp).toLowerCase().includes(searchQuery)) return true;
      if (info.exitCountry && String(info.exitCountry).toLowerCase().includes(searchQuery)) return true;
      if (info.exitCountryCode && String(info.exitCountryCode).toLowerCase() === searchQuery) return true;
      if (info.exitAsn && String(info.exitAsn).toLowerCase().includes(searchQuery)) return true;
      if (info.exitOrg && String(info.exitOrg).toLowerCase().includes(searchQuery)) return true;
    }

    const parsedHp = extractManualNodeServerHostPort(node.url || undefined);
    const serverHost =
      parsedHp.server ||
      String(node.server || '')
        .trim()
        .replace(/^\[|\]$/g, '')
        .toLowerCase();
    const serverPort = parsedHp.port || (node.port ? String(node.port).trim() : '');
    const normalizedHostQuery = searchQuery.replace(/^\[|\]$/g, '');
    if (serverHost) {
      if (serverHost.includes(searchQuery) || (normalizedHostQuery && serverHost.includes(normalizedHostQuery))) {
        return true;
      }
      if (serverPort) {
        const hostPort = serverHost.includes(':') ? `[${serverHost}]:${serverPort}` : `${serverHost}:${serverPort}`;
        const bareHostPort = `${serverHost}:${serverPort}`;
        if (hostPort.includes(searchQuery) || bareHostPort.includes(searchQuery)) {
          return true;
        }
      }
    }

    return false;
  });
}

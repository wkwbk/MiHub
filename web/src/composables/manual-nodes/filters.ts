import { detectNodeProtocol, NODE_PROTOCOL_REGEX } from '@/core/protocols/constants.js';
import { isManualNodeItem } from '@/core/utils/url-validators.js';
import { parseNodeInfo } from '@/core/node/geo-utils.js';
import { getCountrySearchAliases } from '@/constants/manual-node-country-aliases.js';
import { formatInspectCountryDisplay } from '@/composables/manual-nodes/country-display.js';
import type { StoreResourceItem } from '@/queries/useAppDataQueries.js';
import { getItemTags, matchesTagFilter } from '@/utils/tags.js';

export interface NodeInspectInfo {
  id?: string;
  __url?: string;
  ip?: string;
  country?: string;
  countryCode?: string;
  flag?: string;
  networkType?: string;
  isRelay?: boolean;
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
  if (!item?.url || typeof item.url !== 'string') return false;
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
  juicity: 'Juicity',
  mieru: 'Mieru',
  ssh: 'SSH',
  socks5: 'SOCKS5',
  http: 'HTTP',
  snell: 'SNELL',
  naive: 'NAIVE',
};

export function getManualNodeProtocol(url: string | null | undefined): string {
  const detected = detectNodeProtocol(url || '');
  if (detected === 'unknown') return 'unknown';
  const normalized = detected === 'mierus' ? 'mieru' : detected === 'https' ? 'http' : detected;
  return Object.prototype.hasOwnProperty.call(PROTOCOL_LABELS, normalized) ? normalized : 'unknown';
}

function getManualNodeProtocolLabel(protocol: string): string {
  return PROTOCOL_LABELS[protocol] || String(protocol || 'LINK').toUpperCase();
}

export interface FilterableManualNode {
  id?: string;
  name?: string | null;
  url?: string | null;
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

  if (protocolFilter && getManualNodeProtocol(node?.url) !== protocolFilter) {
    return false;
  }

  if (countryFilter || networkFilter) {
    const info = node?.id ? inspectMap?.[node.id] : undefined;
    if (!info) return false;
    if (countryFilter) {
      if (info.isRelay || String(info.countryCode || '').toUpperCase() !== countryFilter) {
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
    const proto = getManualNodeProtocol(node?.url);
    if (proto && proto !== 'unknown') {
      protocolCounts.set(proto, (protocolCounts.get(proto) || 0) + 1);
    }

    const info = node?.id ? inspectMap?.[node.id] : undefined;
    if (!info) continue;

    if (!info.isRelay && info.countryCode) {
      const code = String(info.countryCode).toUpperCase();
      const existing = countryCounts.get(code);
      if (existing) {
        existing.count += 1;
      } else {
        const { text } = formatInspectCountryDisplay(info);
        countryCounts.set(code, {
          value: code,
          label: text,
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
    }

    const { server: serverHost, port: serverPort } = extractManualNodeServerHostPort(node.url || undefined);
    const normalizedHostQuery = searchQuery.replace(/^\[|\]$/g, '');
    if (serverHost) {
      if (
        serverHost.includes(searchQuery) ||
        (normalizedHostQuery && serverHost.includes(normalizedHostQuery))
      ) {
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

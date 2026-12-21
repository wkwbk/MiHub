import type { ClashProxy } from '@/core/types.js';
import { detectNodeProtocol } from '@/core/protocols/constants.js';
import { parseNodeDetailApi } from '@/lib/api/resources.js';
import { extractHostAndPort } from '@/lib/utils.js';

import { isRecord } from '@/core/utils/guards.js';

type NodeDetailItemKind = 'boolean' | 'array' | 'json' | 'string';

interface NodeDetailItem {
  key: string;
  label: string;
  value: boolean | string;
  display: string;
  kind: NodeDetailItemKind;
  copyable: boolean;
}

interface NodeDetailSection {
  id: string;
  items: NodeDetailItem[];
}

export interface NodeDetailResult {
  parsed: boolean;
  name: string;
  protocol: string;
  server: string;
  port: string | number;
  proxy: Omit<ClashProxy, 'metadata'> | null;
  sections: NodeDetailSection[];
  rawUrl: string;
  formattedYaml: string;
  formattedJson: string;
}

const BASIC_KEYS = new Set([
  'name',
  'type',
  'server',
  'port',
  'udp',
  'tfo',
  'dialer-proxy',
  'ip-version',
  'interface-name',
  'routing-mark',
  'mtu',
  'version',
  'profile',
  'multiplexing',
]);

const AUTH_KEYS = new Set([
  'uuid',
  'password',
  'cipher',
  'alterId',
  'flow',
  'encryption',
  'username',
  'auth',
  'token',
  'psk',
  'private-key',
  'public-key',
  'pre-shared-key',
  'reserved',
  'ip',
  'ipv6',
  'protocol',
  'protocol-param',
  'obfs',
  'obfs-param',
  'obfs-password',
  'up',
  'down',
  'congestion-controller',
  'udp-relay-mode',
  'reduce-rtt',
  'fast-open',
  'heartbeat-interval',
  'request-timeout',
  'max-open-streams',
  'idle-session-check-interval',
  'idle-session-timeout',
  'min-idle-session',
  'plugin',
  'plugin-opts',
]);

const TRANSPORT_KEYS = new Set([
  'network',
  'ws-opts',
  'grpc-opts',
  'h2-opts',
  'http-opts',
  'xhttp-opts',
  'transport',
  'handshake-mode',
]);

const SECURITY_KEYS = new Set([
  'tls',
  'sni',
  'servername',
  'alpn',
  'skip-cert-verify',
  'client-fingerprint',
  'fingerprint',
  'reality-opts',
  'disable-sni',
  'smux',
  'ech-opts',
  'packet-encoding',
  'xudp',
  'global-padding',
  'authenticated-length',
]);

const COPYABLE_KEYS = new Set([
  'server',
  'uuid',
  'password',
  'token',
  'psk',
  'private-key',
  'public-key',
  'pre-shared-key',
  'sni',
  'servername',
  'reality-opts.public-key',
  'reality-opts.short-id',
  'ws-opts.path',
  'ws-opts.headers.Host',
  'grpc-opts.grpc-service-name',
]);

const FIELD_LABELS: Record<string, string> = {
  name: 'Name',
  type: 'Protocol',
  server: 'Server',
  port: 'Port',
  udp: 'UDP',
  tfo: 'TCP Fast Open',
  'dialer-proxy': 'Dialer Proxy',
  'ip-version': 'IP Version',
  uuid: 'UUID',
  password: 'Password',
  cipher: 'Cipher',
  alterId: 'AlterId',
  flow: 'Flow',
  encryption: 'Encryption',
  username: 'Username',
  token: 'Token',
  psk: 'PSK',
  'private-key': 'Private Key',
  'public-key': 'Public Key',
  'pre-shared-key': 'Pre-Shared Key',
  reserved: 'Reserved',
  obfs: 'Obfs',
  'obfs-param': 'Obfs Param',
  'obfs-password': 'Obfs Password',
  plugin: 'Plugin',
  network: 'Network',
  transport: 'Transport',
  tls: 'TLS',
  sni: 'SNI',
  servername: 'Server Name',
  alpn: 'ALPN',
  'skip-cert-verify': 'Skip Cert Verify',
  'client-fingerprint': 'Client Fingerprint',
  fingerprint: 'Fingerprint',
  'disable-sni': 'Disable SNI',
  'packet-encoding': 'Packet Encoding',
  'ws-opts.path': 'WS Path',
  'ws-opts.headers.Host': 'WS Host',
  'ws-opts.max-early-data': 'WS Max Early Data',
  'ws-opts.early-data-header-name': 'WS Early Data Header',
  'grpc-opts.grpc-service-name': 'gRPC Service Name',
  'h2-opts.host': 'H2 Host',
  'h2-opts.path': 'H2 Path',
  'http-opts.method': 'HTTP Method',
  'http-opts.path': 'HTTP Path',
  'xhttp-opts.path': 'xHTTP Path',
  'xhttp-opts.host': 'xHTTP Host',
  'xhttp-opts.mode': 'xHTTP Mode',
  'reality-opts.public-key': 'Reality Public Key',
  'reality-opts.short-id': 'Reality Short ID',
  'reality-opts.support-x25519mlkem768': 'Reality X25519MLKEM768',
};

function resolveDetailProtocol(url: unknown): string {
  if (!url || typeof url !== 'string') return 'unknown';
  const detected = detectNodeProtocol(url);
  if (detected === 'naive') {
    const match = url.trim().match(/^([a-z0-9+.-]+):\/\//i);
    return match ? match[1].toLowerCase() : 'naive';
  }
  return detected;
}

function formatLeafValue(val: unknown): {
  value: boolean | string;
  display: string;
  kind: NodeDetailItemKind;
} {
  if (typeof val === 'boolean') {
    return { value: val, display: val ? 'true' : 'false', kind: 'boolean' };
  }
  if (Array.isArray(val)) {
    const allPrimitive = val.every((item) => !isRecord(item) && !Array.isArray(item));
    const text = allPrimitive ? val.join(', ') : JSON.stringify(val);
    return { value: text, display: text, kind: allPrimitive ? 'array' : 'json' };
  }
  if (isRecord(val)) {
    const text = JSON.stringify(val);
    return { value: text, display: text, kind: 'json' };
  }
  const text = String(val);
  return { value: text, display: text, kind: 'string' };
}

function flattenEntries(prefix: string, value: unknown, target: NodeDetailItem[]): void {
  if (value === undefined || value === null || value === '') return;

  if (isRecord(value)) {
    const entries = Object.entries(value);
    if (entries.length === 0) return;
    for (const [childKey, childVal] of entries) {
      const fullKey = prefix ? `${prefix}.${childKey}` : childKey;
      if (isRecord(childVal)) {
        flattenEntries(fullKey, childVal, target);
      } else if (childVal !== undefined && childVal !== null && childVal !== '') {
        const formatted = formatLeafValue(childVal);
        target.push({
          key: fullKey,
          label: FIELD_LABELS[fullKey] || fullKey,
          ...formatted,
          copyable: COPYABLE_KEYS.has(fullKey) || formatted.display.length >= 24,
        });
      }
    }
    return;
  }

  const formatted = formatLeafValue(value);
  target.push({
    key: prefix,
    label: FIELD_LABELS[prefix] || prefix,
    ...formatted,
    copyable: COPYABLE_KEYS.has(prefix) || formatted.display.length >= 24,
  });
}

export interface NodeDetailTarget {
  url?: string;
  name?: string;
  rawFormat?: string;
  rawConfig?: Record<string, unknown>;
  protocol?: string;
  server?: string;
  port?: number | string;
}

export function buildFallbackNodeDetail(
  node: NodeDetailTarget | string | null | undefined,
): NodeDetailResult {
  const rawUrl = typeof node === 'string' ? node.trim() : String(node?.url || '').trim();
  const fallbackName = typeof node === 'object' && node ? String(node.name || '').trim() : '';
  const hostAndPort = rawUrl
    ? extractHostAndPort(rawUrl)
    : {
        host: typeof node === 'object' && node ? String(node.server || '').trim() : '',
        port: typeof node === 'object' && node && node.port ? String(node.port) : '',
      };
  const rawProtocol = typeof node === 'object' && node && node.protocol ? String(node.protocol).trim() : '';
  const protocol = rawUrl ? resolveDetailProtocol(rawUrl) : rawProtocol || 'unknown';
  const basicItems: NodeDetailItem[] = [];
  if (fallbackName) {
    flattenEntries('name', fallbackName, basicItems);
  }
  if (protocol && protocol !== 'unknown') {
    flattenEntries('type', protocol, basicItems);
  }
  if (hostAndPort.host) {
    flattenEntries('server', hostAndPort.host, basicItems);
  }
  if (hostAndPort.port) {
    flattenEntries('port', hostAndPort.port, basicItems);
  }

  const rawCfg = typeof node === 'object' && node && isRecord(node.rawConfig) ? node.rawConfig : null;

  return {
    parsed: false,
    name: fallbackName,
    protocol: protocol.toUpperCase(),
    server: hostAndPort.host || '',
    port: hostAndPort.port || '',
    proxy: null,
    sections: basicItems.length > 0 ? [{ id: 'basic', items: basicItems }] : [],
    rawUrl,
    formattedYaml: '',
    formattedJson: rawCfg ? JSON.stringify(rawCfg, null, 2) : '',
  };
}

export function buildNodeDetailFromProxy(
  node: NodeDetailTarget | string | null | undefined,
  parsedProxy: ClashProxy | Record<string, unknown> | null | undefined,
  formattedYaml = '',
): NodeDetailResult {
  const rawUrl = typeof node === 'string' ? node.trim() : String(node?.url || '').trim();
  const fallbackName = typeof node === 'object' && node ? String(node.name || '').trim() : '';

  if (parsedProxy && isRecord(parsedProxy)) {
    const { metadata: _metadata, ...cleanProxy } = parsedProxy as ClashProxy;
    const basicItems: NodeDetailItem[] = [];
    const authItems: NodeDetailItem[] = [];
    const transportItems: NodeDetailItem[] = [];
    const securityItems: NodeDetailItem[] = [];
    const extraItems: NodeDetailItem[] = [];

    for (const [key, value] of Object.entries(cleanProxy)) {
      if (BASIC_KEYS.has(key)) {
        flattenEntries(key, value, basicItems);
      } else if (AUTH_KEYS.has(key)) {
        flattenEntries(key, value, authItems);
      } else if (TRANSPORT_KEYS.has(key)) {
        flattenEntries(key, value, transportItems);
      } else if (SECURITY_KEYS.has(key)) {
        flattenEntries(key, value, securityItems);
      } else {
        flattenEntries(key, value, extraItems);
      }
    }

    const sections: NodeDetailSection[] = [
      { id: 'basic', items: basicItems },
      { id: 'auth', items: authItems },
      { id: 'transport', items: transportItems },
      { id: 'security', items: securityItems },
      { id: 'extra', items: extraItems },
    ].filter((section) => section.items.length > 0);

    return {
      parsed: true,
      name: fallbackName || String(cleanProxy.name || ''),
      protocol: String(cleanProxy.type || resolveDetailProtocol(rawUrl)).toUpperCase(),
      server: String(cleanProxy.server || ''),
      port: (cleanProxy.port as string | number | undefined) ?? '',
      proxy: cleanProxy,
      sections,
      rawUrl,
      formattedYaml: formattedYaml.trim(),
      formattedJson: JSON.stringify(cleanProxy, null, 2),
    };
  }

  return buildFallbackNodeDetail(node);
}

/**
 * 调用后端 SSOT 接口解析节点详情及规范 Clash YAML
 */
export async function fetchNodeDetail(
  node: NodeDetailTarget | string | null | undefined,
): Promise<NodeDetailResult> {
  const rawUrl = typeof node === 'string' ? node.trim() : String(node?.url || '').trim();
  const name = typeof node === 'object' && node ? String(node.name || '').trim() : '';
  const rawFormat = typeof node === 'object' && node ? String(node.rawFormat || '').trim() : '';
  const rawConfig = typeof node === 'object' && node && isRecord(node.rawConfig) ? node.rawConfig : undefined;
  const hasRaw = Boolean(rawFormat && rawConfig && Object.keys(rawConfig).length > 0);
  if (!rawUrl && !hasRaw) {
    return buildFallbackNodeDetail(node);
  }
  try {
    const res = await parseNodeDetailApi({
      ...(rawUrl ? { url: rawUrl } : {}),
      ...(name ? { name } : {}),
      ...(hasRaw ? { rawFormat, rawConfig } : {}),
    });
    if (res?.parsed && res.proxy) {
      return buildNodeDetailFromProxy(node, res.proxy, res.yaml || '');
    }
  } catch {
    // 解析请求失败或网络异常时优雅降级到基础 URI 信息
  }
  return buildFallbackNodeDetail(node);
}

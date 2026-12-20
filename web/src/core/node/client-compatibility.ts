/**
 * 节点客户端兼容性分析器
 * 根据节点链接中的协议、传输层、TLS/Reality、加密方式、插件等特征，
 * 推断常见代理客户端/内核（Xray、Sing-box、Mihomo、Surge、Loon、QuanX、Egern、Shadowrocket）的支持情况。
 */

import { detectNodeProtocol } from '../protocols/constants.js';

export interface NodeFeatures {
  protocol: string;
  transport: string;
  security: string;
  flow: string;
  encryption: string;
  cipher: string;
  isSS2022: boolean;
  plugin: string;
}

export interface CompatibilityDecision {
  supported: boolean;
  reasonKey: string | null;
  reasonParams: Record<string, string>;
}

export interface ClientCompatibilityItem extends CompatibilityDecision {
  id: string;
  label: string;
}

export interface NodeClientCompatibilityResult {
  features: NodeFeatures;
  clients: ClientCompatibilityItem[];
  supportedCount: number;
  totalCount: number;
}

const CLIENT_DEFINITIONS = [
  { id: 'xray', label: 'Xray' },
  { id: 'singbox', label: 'Sing-box' },
  { id: 'mihomo', label: 'Mihomo' },
  { id: 'surge', label: 'Surge' },
  { id: 'loon', label: 'Loon' },
  { id: 'quanx', label: 'QuanX' },
  { id: 'egern', label: 'Egern' },
  { id: 'shadowrocket', label: 'Shadowrocket' },
];

function decodeBase64Safe(input: string): string {
  if (!input || typeof input !== 'string') return '';
  try {
    let normalized = input.trim().replace(/-/g, '+').replace(/_/g, '/');
    const pad = normalized.length % 4;
    if (pad) {
      normalized += '='.repeat(4 - pad);
    }
    const binary = atob(normalized);
    const bytes = new Uint8Array(binary.length);
    for (let i = 0; i < binary.length; i++) {
      bytes[i] = binary.charCodeAt(i);
    }
    return new TextDecoder('utf-8').decode(bytes);
  } catch {
    return '';
  }
}

function normalizeTransport(raw: unknown): string {
  const t = String(raw || '')
    .trim()
    .toLowerCase();
  if (!t || t === 'tcp' || t === 'raw' || t === 'none') return 'tcp';
  if (t === 'ws' || t === 'websocket') return 'ws';
  if (t === 'grpc') return 'grpc';
  if (t === 'h2' || t === 'http' || t === 'http2') return 'h2';
  if (t === 'httpupgrade') return 'httpupgrade';
  if (t === 'xhttp' || t === 'splithttp') return 'xhttp';
  if (t === 'xdrive') return 'xdrive';
  if (t === 'kcp' || t === 'mkcp') return 'kcp';
  if (t === 'quic') return 'quic';
  return t;
}

const SUPPORTED_COMPAT_PROTOCOLS = new Set([
  'anytls',
  'hysteria2',
  'hysteria',
  'ssr',
  'tuic',
  'ss',
  'vmess',
  'vless',
  'trojan',
  'socks5',
  'snell',
  'wireguard',
  'naive',
  'mierus',
  'http',
]);

function detectCompatProtocol(url: string): string {
  const detected = detectNodeProtocol(url);
  let normalized = detected === 'https' ? 'http' : detected;
  if (normalized === 'mieru') normalized = 'mierus';
  return SUPPORTED_COMPAT_PROTOCOLS.has(normalized) ? normalized : 'unknown';
}

function parseQueryParams(rawUrl: string): URLSearchParams {
  try {
    const parsed = new URL(rawUrl);
    return parsed.searchParams;
  } catch {
    const noHash = String(rawUrl || '').split('#')[0];
    const queryIdx = noHash.indexOf('?');
    if (queryIdx === -1) return new URLSearchParams();
    return new URLSearchParams(noHash.slice(queryIdx + 1));
  }
}

function parseSSFeatures(rawUrl: string): { cipher: string; isSS2022: boolean; plugin: string } {
  let cipher = '';
  let plugin = '';
  const params = parseQueryParams(rawUrl);
  const pluginParam = params.get('plugin') || '';
  if (pluginParam) {
    plugin = pluginParam.split(';')[0].trim().toLowerCase();
  }

  const body = rawUrl.trim().slice('ss://'.length).split('#')[0].split('?')[0];
  if (body.includes('@')) {
    const userInfo = body.slice(0, body.indexOf('@'));
    let decoded = userInfo;
    if (!userInfo.includes(':')) {
      decoded = decodeBase64Safe(decodeURIComponent(userInfo)) || userInfo;
    }
    const colonIdx = decoded.indexOf(':');
    if (colonIdx !== -1) {
      cipher = decoded.slice(0, colonIdx).trim().toLowerCase();
    }
  } else {
    const decoded = decodeBase64Safe(body);
    const atIdx = decoded.lastIndexOf('@');
    if (atIdx !== -1) {
      const userInfo = decoded.slice(0, atIdx);
      const colonIdx = userInfo.indexOf(':');
      if (colonIdx !== -1) {
        cipher = userInfo.slice(0, colonIdx).trim().toLowerCase();
      }
    }
  }

  return {
    cipher,
    isSS2022: cipher.startsWith('2022-'),
    plugin,
  };
}

function parseVMessFeatures(rawUrl: string): { transport: string; security: string } {
  const body = rawUrl.trim().slice('vmess://'.length).split('#')[0];
  if (body.includes('@')) {
    const params = parseQueryParams(rawUrl);
    const transport = normalizeTransport(params.get('type') || params.get('net') || 'tcp');
    const security = (params.get('security') || params.get('tls') || 'none').toLowerCase();
    return {
      transport,
      security: security === 'tls' || security === '1' || security === 'true' ? 'tls' : 'none',
    };
  }

  const decoded = decodeBase64Safe(body);
  if (decoded) {
    try {
      const config = JSON.parse(decoded);
      const transport = normalizeTransport(config.net || 'tcp');
      const tlsVal = String(config.tls || '')
        .trim()
        .toLowerCase();
      const security = tlsVal === 'tls' || tlsVal === '1' || tlsVal === 'true' ? 'tls' : 'none';
      return { transport, security };
    } catch {}
  }

  return { transport: 'tcp', security: 'none' };
}

/**
 * 解析节点链接特征
 */
export function parseNodeFeatures(url: string): NodeFeatures {
  const raw = typeof url === 'string' ? url.trim() : '';
  const protocol = detectCompatProtocol(raw);

  const features: NodeFeatures = {
    protocol,
    transport: '',
    security: '',
    flow: '',
    encryption: '',
    cipher: '',
    isSS2022: false,
    plugin: '',
  };

  if (protocol === 'unknown') {
    return features;
  }

  if (protocol === 'vless') {
    const params = parseQueryParams(raw);
    features.transport = normalizeTransport(params.get('type') || 'tcp');
    const sec = (params.get('security') || '').toLowerCase();
    if (sec === 'reality' || params.get('pbk')) {
      features.security = 'reality';
    } else if (sec === 'tls' || sec === 'xtls') {
      features.security = 'tls';
    } else {
      features.security = 'none';
    }
    features.flow = (params.get('flow') || '').trim().toLowerCase();
    const enc = (params.get('encryption') || 'none').trim();
    features.encryption = enc && enc.toLowerCase() !== 'none' ? enc : 'none';
    return features;
  }

  if (protocol === 'vmess') {
    const vmess = parseVMessFeatures(raw);
    features.transport = vmess.transport;
    features.security = vmess.security;
    return features;
  }

  if (protocol === 'trojan') {
    const params = parseQueryParams(raw);
    features.transport = normalizeTransport(params.get('type') || 'tcp');
    const sec = (params.get('security') || 'tls').toLowerCase();
    features.security = sec === 'reality' || params.get('pbk') ? 'reality' : sec || 'tls';
    return features;
  }

  if (protocol === 'ss') {
    const ss = parseSSFeatures(raw);
    features.cipher = ss.cipher;
    features.isSS2022 = ss.isSS2022;
    features.plugin = ss.plugin;
    return features;
  }

  return features;
}

function unsupported(reasonKey: string, reasonParams: Record<string, string> = {}): CompatibilityDecision {
  return { supported: false, reasonKey, reasonParams };
}

const SUPPORTED: CompatibilityDecision = { supported: true, reasonKey: null, reasonParams: {} };

function evaluateXray(f: NodeFeatures): CompatibilityDecision {
  switch (f.protocol) {
    case 'vless':
    case 'vmess':
    case 'trojan':
    case 'socks5':
    case 'http':
    case 'wireguard':
      return SUPPORTED;
    case 'ss':
      if (f.plugin === 'shadow-tls') {
        return unsupported('clientCompat.reasons.unsupportedPlugin', { plugin: f.plugin });
      }
      return SUPPORTED;
    default:
      return unsupported('clientCompat.reasons.unsupportedProtocol', {
        protocol: f.protocol.toUpperCase(),
      });
  }
}

function evaluateSingbox(f: NodeFeatures): CompatibilityDecision {
  switch (f.protocol) {
    case 'vless':
      if (f.encryption && f.encryption !== 'none') {
        return unsupported('clientCompat.reasons.unsupportedVlessEncryption');
      }
      if (f.transport === 'xhttp' || f.transport === 'xdrive' || f.transport === 'kcp') {
        return unsupported('clientCompat.reasons.unsupportedTransport', {
          transport: f.transport,
        });
      }
      return SUPPORTED;
    case 'vmess':
      if (f.transport === 'xhttp' || f.transport === 'kcp') {
        return unsupported('clientCompat.reasons.unsupportedTransport', {
          transport: f.transport,
        });
      }
      return SUPPORTED;
    case 'trojan':
      if (f.transport === 'xhttp' || f.transport === 'kcp') {
        return unsupported('clientCompat.reasons.unsupportedTransport', {
          transport: f.transport,
        });
      }
      return SUPPORTED;
    case 'ss':
    case 'hysteria2':
    case 'tuic':
    case 'anytls':
    case 'wireguard':
    case 'socks5':
    case 'http':
      return SUPPORTED;
    default:
      return unsupported('clientCompat.reasons.unsupportedProtocol', {
        protocol: f.protocol.toUpperCase(),
      });
  }
}

function evaluateMihomo(f: NodeFeatures): CompatibilityDecision {
  switch (f.protocol) {
    case 'vless':
    case 'vmess':
    case 'trojan':
      if (f.transport === 'kcp' || f.transport === 'xdrive') {
        return unsupported('clientCompat.reasons.unsupportedTransport', {
          transport: f.transport,
        });
      }
      return SUPPORTED;
    case 'ss':
    case 'ssr':
    case 'hysteria2':
    case 'hysteria':
    case 'tuic':
    case 'anytls':
    case 'snell':
    case 'wireguard':
    case 'socks5':
    case 'http':
    case 'mierus':
      return SUPPORTED;
    default:
      return unsupported('clientCompat.reasons.unsupportedProtocol', {
        protocol: f.protocol.toUpperCase(),
      });
  }
}

function evaluateSurge(f: NodeFeatures): CompatibilityDecision {
  switch (f.protocol) {
    case 'vless':
      if (f.transport && !['tcp', 'ws', 'httpupgrade', 'grpc', 'xhttp'].includes(f.transport)) {
        return unsupported('clientCompat.reasons.unsupportedTransport', {
          transport: f.transport,
        });
      }
      if (f.transport === 'grpc' && f.security === 'none') {
        return unsupported('clientCompat.reasons.unsupportedTransport', {
          transport: f.transport,
        });
      }
      return SUPPORTED;
    case 'vmess':
      if (f.transport && f.transport !== 'tcp' && f.transport !== 'ws') {
        return unsupported('clientCompat.reasons.unsupportedTransport', {
          transport: f.transport,
        });
      }
      return SUPPORTED;
    case 'trojan':
      if (f.security === 'reality') {
        return unsupported('clientCompat.reasons.unsupportedReality');
      }
      if (f.transport && f.transport !== 'tcp' && f.transport !== 'ws') {
        return unsupported('clientCompat.reasons.unsupportedTransport', {
          transport: f.transport,
        });
      }
      return SUPPORTED;
    case 'ss':
    case 'hysteria2':
    case 'tuic':
    case 'snell':
    case 'anytls':
    case 'wireguard':
    case 'socks5':
    case 'http':
      return SUPPORTED;
    default:
      return unsupported('clientCompat.reasons.unsupportedProtocol', {
        protocol: f.protocol.toUpperCase(),
      });
  }
}

function evaluateLoon(f: NodeFeatures): CompatibilityDecision {
  switch (f.protocol) {
    case 'vless':
      if (f.encryption && f.encryption !== 'none') {
        return unsupported('clientCompat.reasons.unsupportedVlessEncryption');
      }
      if (f.transport === 'kcp' || f.transport === 'quic') {
        return unsupported('clientCompat.reasons.unsupportedTransport', {
          transport: f.transport,
        });
      }
      return SUPPORTED;
    case 'vmess':
    case 'trojan':
      if (f.transport && f.transport !== 'tcp' && f.transport !== 'ws') {
        return unsupported('clientCompat.reasons.unsupportedTransport', {
          transport: f.transport,
        });
      }
      return SUPPORTED;
    case 'ss':
    case 'hysteria2':
    case 'tuic':
    case 'snell':
    case 'anytls':
    case 'wireguard':
      return SUPPORTED;
    default:
      return unsupported('clientCompat.reasons.unsupportedProtocol', {
        protocol: f.protocol.toUpperCase(),
      });
  }
}

function evaluateQuanX(f: NodeFeatures): CompatibilityDecision {
  switch (f.protocol) {
    case 'vless':
      if (f.encryption && f.encryption !== 'none') {
        return unsupported('clientCompat.reasons.unsupportedVlessEncryption');
      }
      if (f.transport && f.transport !== 'tcp' && f.transport !== 'ws') {
        return unsupported('clientCompat.reasons.unsupportedTransport', {
          transport: f.transport,
        });
      }
      return SUPPORTED;
    case 'vmess':
      if (f.transport && f.transport !== 'tcp' && f.transport !== 'ws') {
        return unsupported('clientCompat.reasons.unsupportedTransport', {
          transport: f.transport,
        });
      }
      return SUPPORTED;
    case 'trojan':
      if (f.security === 'reality') {
        return unsupported('clientCompat.reasons.unsupportedReality');
      }
      if (f.transport && f.transport !== 'tcp' && f.transport !== 'ws') {
        return unsupported('clientCompat.reasons.unsupportedTransport', {
          transport: f.transport,
        });
      }
      return SUPPORTED;
    case 'ss':
      if (f.isSS2022) {
        return unsupported('clientCompat.reasons.unsupportedSS2022');
      }
      return SUPPORTED;
    case 'tuic':
    case 'anytls':
    case 'http':
      return SUPPORTED;
    default:
      return unsupported('clientCompat.reasons.unsupportedProtocol', {
        protocol: f.protocol.toUpperCase(),
      });
  }
}

function evaluateEgern(f: NodeFeatures): CompatibilityDecision {
  switch (f.protocol) {
    case 'vless':
    case 'vmess':
    case 'trojan':
      if (f.transport === 'kcp' || f.transport === 'xdrive') {
        return unsupported('clientCompat.reasons.unsupportedTransport', {
          transport: f.transport,
        });
      }
      return SUPPORTED;
    case 'ss':
    case 'hysteria2':
    case 'tuic':
    case 'anytls':
    case 'wireguard':
      return SUPPORTED;
    default:
      return unsupported('clientCompat.reasons.unsupportedProtocol', {
        protocol: f.protocol.toUpperCase(),
      });
  }
}

function evaluateShadowrocket(f: NodeFeatures): CompatibilityDecision {
  switch (f.protocol) {
    case 'vless':
    case 'vmess':
    case 'trojan':
      if (f.transport === 'kcp' || f.transport === 'xdrive') {
        return unsupported('clientCompat.reasons.unsupportedTransport', {
          transport: f.transport,
        });
      }
      return SUPPORTED;
    case 'ss':
    case 'ssr':
    case 'hysteria2':
    case 'tuic':
    case 'anytls':
    case 'http':
    case 'socks5':
    case 'wireguard':
      return SUPPORTED;
    default:
      return unsupported('clientCompat.reasons.unsupportedProtocol', {
        protocol: f.protocol.toUpperCase(),
      });
  }
}

const CLIENT_EVALUATORS: Record<string, (f: NodeFeatures) => CompatibilityDecision> = {
  xray: evaluateXray,
  singbox: evaluateSingbox,
  mihomo: evaluateMihomo,
  surge: evaluateSurge,
  loon: evaluateLoon,
  quanx: evaluateQuanX,
  egern: evaluateEgern,
  shadowrocket: evaluateShadowrocket,
};

export interface NodeCompatibilityExtra {
  protocol?: string;
  rawFormat?: string;
  rawConfig?: Record<string, unknown>;
}

/**
 * 计算单个节点在各主流客户端/内核下的兼容性
 */
export function getNodeClientCompatibility(
  url: string,
  extra?: NodeCompatibilityExtra,
): NodeClientCompatibilityResult {
  const rawFormat = String(extra?.rawFormat || '')
    .trim()
    .toLowerCase();
  const rawConfig = extra?.rawConfig;
  const fallbackProto = String(extra?.protocol || '')
    .trim()
    .toLowerCase();

  let features = parseNodeFeatures(url);
  if (features.protocol === 'unknown' && (rawFormat || fallbackProto)) {
    features = {
      ...features,
      protocol: fallbackProto || String(rawConfig?.type || 'unknown').toLowerCase(),
    };
  }

  // 原生 Clash / Sing-Box 配置节点精确判定兼容内核
  if (rawFormat === 'clash' || rawFormat === 'singbox-outbound' || rawFormat === 'singbox-endpoint') {
    const isClashRaw = rawFormat === 'clash';
    const isSingboxRaw = rawFormat.startsWith('singbox-');
    const proto = features.protocol;
    const hasAmneziaWG = proto === 'wireguard' && Boolean(rawConfig && rawConfig['amnezia-wg-option']);

    if (proto === 'openvpn' || hasAmneziaWG || (isClashRaw && proto === 'masque')) {
      const clients: ClientCompatibilityItem[] = CLIENT_DEFINITIONS.map((client) => {
        const supported = client.id === 'mihomo';
        return {
          id: client.id,
          label: client.label,
          supported,
          reasonKey: supported ? null : 'clientCompat.reasons.unsupportedProtocol',
          reasonParams: (supported ? {} : { protocol: hasAmneziaWG ? 'AMNEZIA-WG' : proto.toUpperCase() }) as Record<
            string,
            string
          >,
        };
      });
      return {
        features,
        clients,
        supportedCount: clients.filter((c) => c.supported).length,
        totalCount: clients.length,
      };
    }

    if (isSingboxRaw && (proto === 'masque' || proto === 'tailscale' || !SUPPORTED_COMPAT_PROTOCOLS.has(proto))) {
      const clients: ClientCompatibilityItem[] = CLIENT_DEFINITIONS.map((client) => {
        const supported = client.id === 'singbox';
        return {
          id: client.id,
          label: client.label,
          supported,
          reasonKey: supported ? null : 'clientCompat.reasons.unsupportedProtocol',
          reasonParams: (supported ? {} : { protocol: proto.toUpperCase() }) as Record<string, string>,
        };
      });
      return {
        features,
        clients,
        supportedCount: clients.filter((c) => c.supported).length,
        totalCount: clients.length,
      };
    }

    if (isClashRaw && !SUPPORTED_COMPAT_PROTOCOLS.has(proto)) {
      const clients: ClientCompatibilityItem[] = CLIENT_DEFINITIONS.map((client) => {
        const supported = client.id === 'mihomo';
        return {
          id: client.id,
          label: client.label,
          supported,
          reasonKey: supported ? null : 'clientCompat.reasons.unsupportedProtocol',
          reasonParams: (supported ? {} : { protocol: proto.toUpperCase() }) as Record<string, string>,
        };
      });
      return {
        features,
        clients,
        supportedCount: clients.filter((c) => c.supported).length,
        totalCount: clients.length,
      };
    }
  }

  if (features.protocol === 'unknown') {
    return {
      features,
      clients: [],
      supportedCount: 0,
      totalCount: CLIENT_DEFINITIONS.length,
    };
  }

  const clients = CLIENT_DEFINITIONS.map((client) => {
    const evaluator = CLIENT_EVALUATORS[client.id];
    const result = evaluator ? evaluator(features) : SUPPORTED;
    return {
      id: client.id,
      label: client.label,
      supported: result.supported,
      reasonKey: result.reasonKey,
      reasonParams: result.reasonParams,
    };
  });

  const supportedCount = clients.filter((c) => c.supported).length;
  return {
    features,
    clients,
    supportedCount,
    totalCount: clients.length,
  };
}

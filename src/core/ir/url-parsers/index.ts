import type { NodeIR } from '../../types.js';
import { parseHttpsUrlToNodeIR, parseSocks5UrlToNodeIR } from './basic.js';
import {
  parseAnytlsUrlToNodeIR,
  parseHysteria2UrlToNodeIR,
  parseHysteriaV1UrlToNodeIR,
  parseMierusUrlToNodeIR,
  parseNaiveUrlToNodeIR,
  parseSnellUrlToNodeIR,
  parseTuicUrlToNodeIR,
  parseWireguardUrlToNodeIR,
} from './modern.js';
import { parseSsdUrlToNodeIR, parseSsrUrlToNodeIR, parseSsUrlToNodeIR } from './shadowsocks.js';
import { parseTrojanUrlToNodeIR, parseVlessUrlToNodeIR, parseVmessUrlToNodeIR } from './v2ray.js';
import { parseV2raynUrlToNodeIR } from './v2rayn.js';

export * from './common.js';

/**
 * 将任意节点分享 URL 直接解析为标准 NodeIR（不经过 ClashProxy 中转）
 */
export function parseUrlToNodeIRRaw(url: string): NodeIR | null {
  if (!url || typeof url !== 'string') return null;
  const trimmed = url.trim();
  if (!trimmed) return null;

  const lower = trimmed.toLowerCase();

  if (lower.startsWith('v2rayn://')) return parseV2raynUrlToNodeIR(trimmed);
  if (lower.startsWith('mierus://') || lower.startsWith('mieru://')) return parseMierusUrlToNodeIR(trimmed);
  if (lower.startsWith('vless://')) return parseVlessUrlToNodeIR(trimmed);
  if (lower.startsWith('trojan://')) return parseTrojanUrlToNodeIR(trimmed);
  if (lower.startsWith('vmess://')) return parseVmessUrlToNodeIR(trimmed);
  if (lower.startsWith('ssr://')) return parseSsrUrlToNodeIR(trimmed);
  if (lower.startsWith('ssd://')) return parseSsdUrlToNodeIR(trimmed);
  if (lower.startsWith('ss://')) return parseSsUrlToNodeIR(trimmed);
  if (lower.startsWith('hysteria2://') || lower.startsWith('hy2://')) return parseHysteria2UrlToNodeIR(trimmed);
  if (lower.startsWith('hysteria://') || lower.startsWith('hy://')) return parseHysteriaV1UrlToNodeIR(trimmed);
  if (lower.startsWith('tuic://')) return parseTuicUrlToNodeIR(trimmed);
  if (lower.startsWith('snell://')) return parseSnellUrlToNodeIR(trimmed);
  if (lower.startsWith('wireguard://') || lower.startsWith('wg://')) return parseWireguardUrlToNodeIR(trimmed);
  if (lower.startsWith('anytls://')) return parseAnytlsUrlToNodeIR(trimmed);
  if (lower.startsWith('https://')) return parseHttpsUrlToNodeIR(trimmed, true);
  if (lower.startsWith('http://')) return parseHttpsUrlToNodeIR(trimmed, false);
  if (lower.startsWith('socks5://') || lower.startsWith('socks://') || lower.startsWith('socks5-tls://')) {
    return parseSocks5UrlToNodeIR(trimmed);
  }
  if (lower.startsWith('naive+https://')) return parseNaiveUrlToNodeIR(trimmed, 'naive+https');
  if (lower.startsWith('naive+quic://')) return parseNaiveUrlToNodeIR(trimmed, 'naive+quic');
  if (lower.startsWith('naive+http://')) return parseNaiveUrlToNodeIR(trimmed, 'naive+http');

  return null;
}

export {
  parseHttpsUrlToNodeIR,
  parseSocks5UrlToNodeIR,
  parseAnytlsUrlToNodeIR,
  parseHysteria2UrlToNodeIR,
  parseHysteriaV1UrlToNodeIR,
  parseMierusUrlToNodeIR,
  parseNaiveUrlToNodeIR,
  parseSnellUrlToNodeIR,
  parseTuicUrlToNodeIR,
  parseWireguardUrlToNodeIR,
  parseSsdUrlToNodeIR,
  parseSsrUrlToNodeIR,
  parseSsUrlToNodeIR,
  parseTrojanUrlToNodeIR,
  parseVlessUrlToNodeIR,
  parseVmessUrlToNodeIR,
  parseV2raynUrlToNodeIR,
};

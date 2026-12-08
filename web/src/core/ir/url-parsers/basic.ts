/**
 * HTTP(S) / SOCKS5 URL 直接解析为标准 NodeIR
 */
import type { NodeIR, NodeIRTls } from '../../types.js';
import { extractName, parseHostPort, parseQueryParams } from './common.js';

function safeDecode(value: string): string {
  try {
    return decodeURIComponent(value || '');
  } catch {
    return value || '';
  }
}

function decodeSocksBase64UserPass(raw: string): { username: string; password: string } | null {
  const trimmed = (raw || '').trim();
  if (!trimmed || trimmed.includes(':')) return null;
  try {
    const normalized = trimmed.replace(/-/g, '+').replace(/_/g, '/');
    const padLen = (4 - (normalized.length % 4)) % 4;
    const padded = normalized + '='.repeat(padLen);
    const bin = atob(padded);
    if (!bin) return null;
    const bytes = new Uint8Array(bin.length);
    for (let i = 0; i < bin.length; i++) {
      bytes[i] = bin.charCodeAt(i);
    }
    const decoded = new TextDecoder('utf-8', { fatal: true }).decode(bytes);
    const colon = decoded.indexOf(':');
    if (colon <= 0) return null;
    for (let i = 0; i < decoded.length; i++) {
      const code = decoded.charCodeAt(i);
      if (code < 0x20 || code === 0x7f) return null;
    }
    return {
      username: decoded.slice(0, colon),
      password: decoded.slice(colon + 1),
    };
  } catch {
    return null;
  }
}

function parseProxyUserPass(userInfo: string): { username: string; password: string } {
  const colonIndex = userInfo.indexOf(':');
  if (colonIndex !== -1) {
    return {
      username: safeDecode(userInfo.substring(0, colonIndex)),
      password: safeDecode(userInfo.substring(colonIndex + 1)),
    };
  }
  const decodedUser = safeDecode(userInfo);
  return decodeSocksBase64UserPass(decodedUser) ?? { username: decodedUser, password: '' };
}

/**
 * 将 HTTP / HTTPS URL 解析为标准 NodeIR
 */
export function parseHttpsUrlToNodeIR(url: string, isTls = true): NodeIR | null {
  try {
    const body = url.substring(isTls ? 8 : 7);
    const hashIndex = body.indexOf('#');
    const bodyNoHash = hashIndex !== -1 ? body.substring(0, hashIndex) : body;
    const queryIndex = bodyNoHash.indexOf('?');
    const mainPart = queryIndex !== -1 ? bodyNoHash.substring(0, queryIndex) : bodyNoHash;

    const atIndex = mainPart.lastIndexOf('@');
    const userInfo = atIndex !== -1 ? mainPart.substring(0, atIndex) : '';
    const serverPart = atIndex !== -1 ? mainPart.substring(atIndex + 1) : mainPart;

    const defaultPort = isTls ? 443 : 80;
    const slashIndex = serverPart.indexOf('/');
    const authority = slashIndex !== -1 ? serverPart.substring(0, slashIndex) : serverPart;
    const hasExplicitPort = authority.startsWith('[') ? /\]:\d+$/.test(authority) : /:\d+$/.test(authority);
    const parsedHostPort = parseHostPort(serverPart);
    const server = parsedHostPort.server;
    const port = hasExplicitPort ? parsedHostPort.port : defaultPort;
    if (!server || !Number.isInteger(port) || port < 1 || port > 65535) return null;

    const params = parseQueryParams(url);
    const name = extractName(url) || `HTTPS-${server}`;

    const { username, password } = parseProxyUserPass(userInfo);

    const tls: NodeIRTls = {
      enabled: isTls,
      security: isTls ? 'tls' : 'none',
    };
    const sni = params.get('sni') || params.get('peer');
    if (sni) tls.sni = sni;
    if (params.get('allowInsecure') === '1' || params.get('insecure') === '1') {
      tls.skipCertVerify = true;
    }

    return {
      name,
      protocol: isTls ? 'https' : 'http',
      server,
      port,
      udp: false,
      auth: { username, password },
      transport: { type: 'tcp' },
      tls,
    };
  } catch (e) {
    console.error('解析 HTTPS URL 失败:', e);
    return null;
  }
}

/**
 * 将 SOCKS5 URL 解析为标准 NodeIR
 */
export function parseSocks5UrlToNodeIR(url: string): NodeIR | null {
  try {
    const schemeIdx = url.indexOf('://');
    if (schemeIdx === -1) return null;
    const scheme = url.slice(0, schemeIdx).toLowerCase();
    const body = url.slice(schemeIdx + 3);
    const hashIdx = body.indexOf('#');
    const bodyNoHash = hashIdx !== -1 ? body.substring(0, hashIdx) : body;
    const queryIdx = bodyNoHash.indexOf('?');
    const mainPart = queryIdx !== -1 ? bodyNoHash.substring(0, queryIdx) : bodyNoHash;

    const atIndex = mainPart.lastIndexOf('@');
    const userInfo = atIndex !== -1 ? mainPart.substring(0, atIndex) : '';
    const serverPart = atIndex !== -1 ? mainPart.substring(atIndex + 1) : mainPart;

    const { server, port } = parseHostPort(serverPart);
    if (!server || !Number.isInteger(port) || port < 1 || port > 65535) return null;

    const params = parseQueryParams(url);
    const name = extractName(url) || `SOCKS5-${server}`;

    const { username, password } = parseProxyUserPass(userInfo);

    const useTls =
      scheme === 'socks5-tls' ||
      params.get('tls') === '1' ||
      params.get('tls') === 'true' ||
      params.get('secure') === '1';
    const tls: NodeIRTls = {
      enabled: useTls,
      security: useTls ? 'tls' : 'none',
    };
    const sni = params.get('sni') || params.get('peer');
    if (sni) tls.sni = sni;
    if (params.get('allowInsecure') === '1' || params.get('insecure') === '1') {
      tls.skipCertVerify = true;
    }

    return {
      name,
      protocol: 'socks5',
      server,
      port,
      udp: false,
      auth: { username, password },
      transport: { type: 'tcp' },
      tls,
      ...(useTls ? { protocolParams: { socksTls: true } } : {}),
    };
  } catch (e) {
    console.error('解析 SOCKS5 URL 失败:', e);
    return null;
  }
}

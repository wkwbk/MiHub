/**
 * Shadowsocks / SSR / SSD URL 直接解析为标准 NodeIR
 */
import type { NodeIR, NodeIRTls } from '../../types.js';
import { base64Decode, extractName, parseHostPort, parseQueryParams } from './common.js';

function normalizeSsPluginOption(key: string, value: string | boolean) {
  if (key === 'mux') {
    if (value === '1' || value === 'true') return true;
    if (value === '0' || value === 'false') return false;
  }
  return value;
}

function parseSsPlugin(pluginStr: string) {
  if (!pluginStr) return null;
  const parts = pluginStr.split(';');
  const name = parts[0];
  const opts: Record<string, unknown> = {};
  for (let i = 1; i < parts.length; i++) {
    const item = parts[i];
    if (!item) continue;
    const eqIndex = item.indexOf('=');
    if (eqIndex === -1) {
      opts[item] = true;
    } else {
      const key = item.substring(0, eqIndex);
      let val: string | boolean = item.substring(eqIndex + 1);
      val = val.replace(/\\=/g, '=').replace(/\\;/g, ';').replace(/\\\?/g, '?').replace(/\\:/g, ':');
      if (val === 'true') val = true;
      if (val === 'false') val = false;
      opts[key] = normalizeSsPluginOption(key, val);
    }
  }
  return { name, opts };
}

/**
 * 将 Shadowsocks URL 解析为标准 NodeIR
 */
export function parseSsUrlToNodeIR(url: string): NodeIR | null {
  try {
    let body = url.substring(5);
    const name = extractName(url);
    const params = parseQueryParams(url);

    const hashIndex = body.indexOf('#');
    if (hashIndex !== -1) body = body.substring(0, hashIndex);

    const queryIndex = body.indexOf('?');
    if (queryIndex !== -1) body = body.substring(0, queryIndex);

    let method = '';
    let password = '';
    let server = '';
    let port = 0;

    const atIndex = body.lastIndexOf('@');
    if (atIndex !== -1) {
      const userInfo = body.substring(0, atIndex);
      const serverPart = body.substring(atIndex + 1);

      let decoded: string;
      try {
        let normalized = userInfo.replace(/-/g, '+').replace(/_/g, '/');
        while (normalized.length % 4) normalized += '=';
        decoded = atob(normalized);
      } catch {
        decoded = userInfo;
      }

      const colonIndex = decoded.indexOf(':');
      if (colonIndex !== -1) {
        method = decoded.substring(0, colonIndex);
        password = decoded.substring(colonIndex + 1);
      }

      const parsed = parseHostPort(serverPart);
      server = parsed.server;
      port = parsed.port;
    } else {
      let normalized = body.replace(/-/g, '+').replace(/_/g, '/');
      while (normalized.length % 4) normalized += '=';
      const decoded = atob(normalized);

      const atIdx = decoded.lastIndexOf('@');
      if (atIdx !== -1) {
        const userPart = decoded.substring(0, atIdx);
        const serverPart = decoded.substring(atIdx + 1);

        const colonIndex = userPart.indexOf(':');
        if (colonIndex !== -1) {
          method = userPart.substring(0, colonIndex);
          password = userPart.substring(colonIndex + 1);
        }

        const parsed = parseHostPort(serverPart);
        server = parsed.server;
        port = parsed.port;
      }
    }

    if (!method || !password || !server || !Number.isInteger(port) || port < 1 || port > 65535) {
      return null;
    }

    const tls: NodeIRTls = { enabled: false, security: 'none' };
    const protocolParams: Record<string, unknown> = {};

    const pluginStr = params.get('plugin');
    if (pluginStr) {
      const pluginDetails = parseSsPlugin(pluginStr);
      if (pluginDetails) {
        const pluginOpts: Record<string, unknown> = pluginDetails.opts;
        protocolParams.plugin = pluginDetails.name;
        protocolParams.pluginOpts = pluginOpts;

        const obfsMode = params.get('obfs');
        const obfsHost = params.get('obfs-host');
        if (obfsMode) pluginOpts.mode = obfsMode;
        if (obfsHost) pluginOpts.host = obfsHost;

        if (
          pluginOpts.tls ||
          (typeof pluginOpts.mode === 'string' && pluginOpts.mode.includes('tls')) ||
          pluginOpts.security === 'tls'
        ) {
          tls.enabled = true;
          tls.security = 'tls';
        }
        if (typeof pluginOpts.host === 'string' && pluginOpts.host) {
          tls.sni = pluginOpts.host;
        }
      }
    }

    return {
      name: name || `SS-${server}`,
      protocol: 'ss',
      server,
      port,
      auth: {
        cipher: method,
        password,
      },
      transport: { type: 'tcp' },
      tls,
      ...(Object.keys(protocolParams).length > 0 ? { protocolParams } : {}),
    };
  } catch (e) {
    console.error('解析 SS URL 失败:', e);
    return null;
  }
}

/**
 * 将 SSR URL 解析为标准 NodeIR
 */
export function parseSsrUrlToNodeIR(url: string): NodeIR | null {
  try {
    const b64 = url.substring(6);
    const decoded = base64Decode(b64);

    const mainParts = decoded.split(':');
    if (mainParts.length < 6) return null;

    const server = mainParts[0];
    const port = parseInt(mainParts[1], 10);
    if (!server || !Number.isInteger(port) || port < 1 || port > 65535) return null;

    const ssrProtocol = mainParts[2];
    const cipher = mainParts[3];
    const obfs = mainParts[4];

    const passwordPart = mainParts[5];
    const passwordEndIndex = passwordPart.indexOf('/');
    const passwordBase64 = passwordEndIndex !== -1 ? passwordPart.substring(0, passwordEndIndex) : passwordPart;
    const password = base64Decode(passwordBase64);

    let name = `SSR-${server}`;
    const protocolParams: Record<string, unknown> = {
      ssrProtocol,
      obfs,
    };

    if (passwordEndIndex !== -1) {
      const paramsStr = passwordPart.substring(passwordEndIndex + 2);
      const params = new URLSearchParams(paramsStr);

      const obfsparam = params.get('obfsparam');
      if (obfsparam) protocolParams.obfsParam = base64Decode(obfsparam);
      const protoparam = params.get('protoparam');
      if (protoparam) protocolParams.protocolParam = base64Decode(protoparam);
      const remarks = params.get('remarks');
      if (remarks) name = base64Decode(remarks) || name;
      const group = params.get('group');
      if (group) protocolParams.group = base64Decode(group);
      const udpport = params.get('udpport');
      if (udpport) protocolParams.udpport = udpport;
    }

    return {
      name,
      protocol: 'ssr',
      server,
      port,
      udp: true,
      auth: {
        cipher,
        password,
      },
      transport: { type: 'tcp' },
      tls: { enabled: false, security: 'none' },
      protocolParams,
    };
  } catch (e) {
    console.error('解析 SSR URL 失败:', e);
    return null;
  }
}

/**
 * 将 SSD URL 解析为标准 NodeIR
 */
export function parseSsdUrlToNodeIR(url: string): NodeIR | null {
  try {
    const b64 = url.substring(6);
    const decoded = base64Decode(b64);
    const rawConfig: unknown = JSON.parse(decoded);
    if (!rawConfig || typeof rawConfig !== 'object' || Array.isArray(rawConfig)) return null;
    const config = rawConfig as Record<string, unknown>;

    const servers = config.servers;
    if (!Array.isArray(servers) || servers.length === 0) return null;

    const first = servers[0];
    if (!first || typeof first !== 'object' || Array.isArray(first)) return null;
    const s = first as Record<string, unknown>;
    const server = typeof s.server === 'string' ? s.server : '';
    const port = Number(s.port);
    if (!server || !Number.isInteger(port) || port < 1 || port > 65535) return null;

    const protocolParams: Record<string, unknown> = {};
    if (typeof s.plugin === 'string' && s.plugin) protocolParams.plugin = s.plugin;
    if (s.plugin_options) protocolParams.pluginOpts = { host: s.plugin_options };

    return {
      name: typeof s.remarks === 'string' && s.remarks ? s.remarks : `SSD-${server}`,
      protocol: 'ss',
      server,
      port,
      auth: {
        cipher:
          (typeof config.encryption === 'string' && config.encryption) ||
          (typeof s.encryption === 'string' && s.encryption) ||
          'aes-256-gcm',
        password:
          (typeof config.password === 'string' && config.password) ||
          (typeof s.password === 'string' && s.password) ||
          '',
      },
      transport: { type: 'tcp' },
      tls: { enabled: false, security: 'none' },
      ...(Object.keys(protocolParams).length > 0 ? { protocolParams } : {}),
    };
  } catch (e) {
    console.error('解析 SSD URL 失败:', e);
    return null;
  }
}

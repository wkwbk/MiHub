/**
 * VLESS / Trojan / VMess URL 直接解析为标准 NodeIR
 */
import type { NodeIR, NodeIRReality, NodeIRTls, NodeIRTransport, NodeIRTransportType } from '../../types.js';
import { applyDownloadInheritanceGuard, parseXhttpExtra } from '../../protocols/xhttp-extra.js';
import { buildEchConfig, extractName, parseHostPort, parseQueryParams } from './common.js';

function parseRealityOpts(params: URLSearchParams): NodeIRReality | undefined {
  const reality: NodeIRReality = {};
  const pbk = params.get('pbk');
  const sid = params.get('sid');
  const spx = params.get('spx');
  if (pbk) reality.publicKey = pbk;
  if (sid) reality.shortId = sid;
  if (spx) reality.spiderX = spx;

  const sxm = params.get('support-x25519mlkem768') || params.get('support_x25519mlkem768') || params.get('sxm');
  if (sxm === '1' || sxm === 'true') {
    reality.supportX25519mlkem768 = true;
  }

  return Object.keys(reality).length > 0 ? reality : undefined;
}

/**
 * 将 VLESS URL 解析为标准 NodeIR
 */
export function parseVlessUrlToNodeIR(url: string): NodeIR | null {
  try {
    const body = url.substring(8);
    const atIndex = body.indexOf('@');
    if (atIndex === -1) return null;

    const uuid = body.substring(0, atIndex);

    let serverPart = body.substring(atIndex + 1);
    const queryIndex = serverPart.indexOf('?');
    const hashIndex = serverPart.indexOf('#');

    if (queryIndex !== -1) {
      serverPart = serverPart.substring(0, queryIndex);
    } else if (hashIndex !== -1) {
      serverPart = serverPart.substring(0, hashIndex);
    }

    if (/^[0-9a-f:]+$/i.test(serverPart) && serverPart.split(':').length > 2) {
      const lastColon = serverPart.lastIndexOf(':');
      serverPart = `[${serverPart.slice(0, lastColon)}]:${serverPart.slice(lastColon + 1)}`;
    }

    const { server, port } = parseHostPort(serverPart);
    if (!server || !Number.isInteger(port) || port < 1 || port > 65535) return null;

    const params = parseQueryParams(url);
    const name = extractName(url) || `VLESS-${server}`;

    const rawType = (params.get('type') || 'tcp').toLowerCase();
    const rawNetwork = rawType === 'splithttp' ? 'xhttp' : rawType;
    const transport: NodeIRTransport = { type: rawNetwork as NodeIRTransportType };

    if (rawNetwork === 'ws') {
      const path = params.get('path');
      const host = params.get('host');
      if (path) transport.path = path;
      if (host) {
        transport.host = host;
        transport.headers = { Host: host };
      }
    } else if (rawNetwork === 'xhttp') {
      const xhttpOpts: Record<string, unknown> = {};
      const path = params.get('xhttp-path') || params.get('path');
      const host = params.get('xhttp-host') || params.get('host') || params.get('sni');
      if (path) {
        xhttpOpts.path = path;
        transport.path = path;
      }
      const headers: Record<string, string> = {};
      if (host) {
        xhttpOpts.host = host;
        transport.host = host;
        headers.Host = host;
        xhttpOpts.headers = headers;
      }
      const modeParam = params.get('mode');
      if (modeParam) {
        xhttpOpts.mode = modeParam;
        transport.mode = modeParam;
      }
      const extraParam = params.get('extra');
      if (extraParam) {
        try {
          const extraFields = parseXhttpExtra(JSON.parse(extraParam));
          const { headers: extraHeaders, ...rest } = extraFields;
          Object.assign(xhttpOpts, rest);
          if (extraHeaders && typeof extraHeaders === 'object' && !Array.isArray(extraHeaders)) {
            const mergedHeaders: Record<string, string> = { ...(extraHeaders as Record<string, string>) };
            if (headers.Host) {
              for (const key of Object.keys(mergedHeaders)) {
                if (key.toLowerCase() === 'host') delete mergedHeaders[key];
              }
            }
            const existingHeaders =
              xhttpOpts.headers && typeof xhttpOpts.headers === 'object' && !Array.isArray(xhttpOpts.headers)
                ? (xhttpOpts.headers as Record<string, string>)
                : {};
            xhttpOpts.headers = { ...mergedHeaders, ...existingHeaders };
          }
        } catch (e) {
          console.warn('[MiHub] XHTTP extra 参数解析失败:', e);
        }
      }

      if (Object.keys(xhttpOpts).length > 0) {
        const realityParam = params.get('security') === 'reality' && Boolean(params.get('pbk'));
        applyDownloadInheritanceGuard(xhttpOpts, { upstreamReality: realityParam });
        if (xhttpOpts.headers && typeof xhttpOpts.headers === 'object' && !Array.isArray(xhttpOpts.headers)) {
          transport.headers = { ...(xhttpOpts.headers as Record<string, string>) };
        }
        transport.xhttpOpts = xhttpOpts;
      }
    } else if (rawNetwork === 'grpc') {
      const serviceName = params.get('serviceName');
      const mode = params.get('mode');
      const authority = params.get('authority');
      if (serviceName) transport.serviceName = serviceName;
      if (mode) transport.mode = mode;
      if (authority) (transport as Record<string, unknown>).authority = authority;
    } else if (rawNetwork === 'httpupgrade') {
      const path = params.get('path');
      const host = params.get('host');
      if (path) transport.path = path;
      if (host) transport.host = host;
    } else if (rawNetwork === 'xdrive') {
      const xdriveOpts: Record<string, unknown> = {};
      const service = params.get('service');
      const path = params.get('path');
      const secrets = params.get('secrets');
      const extra = params.get('extra');
      if (service) xdriveOpts.service = service;
      if (path) {
        transport.path = path;
        xdriveOpts.path = path;
      }
      if (secrets) xdriveOpts.secrets = secrets;
      if (extra) xdriveOpts.extra = extra;
      if (Object.keys(xdriveOpts).length > 0) {
        transport.xdriveOpts = xdriveOpts;
      }
    }

    const securityParam = params.get('security') || 'none';
    const ech = buildEchConfig(params.get('ech'));
    const reality = securityParam === 'reality' ? parseRealityOpts(params) : undefined;
    const isReality = securityParam === 'reality';
    const enabled = isReality || securityParam === 'tls' || Boolean(ech);
    const tls: NodeIRTls = {
      enabled,
      security: isReality ? 'reality' : enabled ? 'tls' : 'none',
    };

    if (params.get('allowInsecure') === '1' || params.get('insecure') === '1') {
      tls.skipCertVerify = true;
    }
    const sniParam = params.get('sni') || params.get('peer');
    if (sniParam) tls.sni = sniParam;
    const fpParam = params.get('fp');
    if (fpParam) tls.clientFingerprint = fpParam;
    const alpn = params.get('alpn');
    if (alpn) tls.alpn = alpn.split(',');
    if (reality) tls.reality = reality;
    if (ech) tls.ech = ech;

    const flowParam = params.get('flow');
    const dpParam = params.get('dp');
    const encryptionParam = (params.get('encryption') || '').trim();
    const hasEncryption = Boolean(encryptionParam && encryptionParam.toLowerCase() !== 'none');

    return {
      name,
      protocol: 'vless',
      server,
      port,
      ...(dpParam ? { dialerProxy: dpParam } : {}),
      auth: {
        uuid,
        ...(flowParam ? { flow: flowParam } : {}),
        ...(hasEncryption ? { encryption: encryptionParam } : {}),
      },
      transport,
      tls,
    };
  } catch (e) {
    console.error('解析 VLESS URL 失败:', e);
    return null;
  }
}

/**
 * 将 Trojan URL 解析为标准 NodeIR
 */
export function parseTrojanUrlToNodeIR(url: string): NodeIR | null {
  try {
    const body = url.substring(9);
    const atIndex = body.indexOf('@');
    if (atIndex === -1) return null;

    let password = body.substring(0, atIndex);
    try {
      password = decodeURIComponent(password);
    } catch {}

    let serverPart = body.substring(atIndex + 1);
    const queryIndex = serverPart.indexOf('?');
    const hashIndex = serverPart.indexOf('#');

    if (queryIndex !== -1) {
      serverPart = serverPart.substring(0, queryIndex);
    } else if (hashIndex !== -1) {
      serverPart = serverPart.substring(0, hashIndex);
    }

    const { server, port } = parseHostPort(serverPart);
    if (!server || !Number.isInteger(port) || port < 1 || port > 65535) return null;

    const params = parseQueryParams(url);
    const name = extractName(url) || `Trojan-${server}`;

    const rawType = (params.get('type') || 'tcp').toLowerCase();
    const rawNetwork = rawType === 'splithttp' ? 'xhttp' : rawType;
    const transport: NodeIRTransport = { type: rawNetwork as NodeIRTransportType };
    if (rawNetwork === 'ws') {
      const path = params.get('path');
      const host = params.get('host');
      if (path) transport.path = path;
      if (host) {
        transport.host = host;
        transport.headers = { Host: host };
      }
    } else if (rawNetwork === 'grpc') {
      const serviceName = params.get('serviceName');
      const mode = params.get('mode');
      if (serviceName) transport.serviceName = serviceName;
      if (mode) transport.mode = mode;
    }

    const security = params.get('security');
    const isReality = security === 'reality';
    const reality = isReality ? parseRealityOpts(params) : undefined;
    const ech = buildEchConfig(params.get('ech'));

    const tls: NodeIRTls = {
      enabled: true,
      security: isReality ? 'reality' : 'tls',
    };
    const sniParam = params.get('sni') || params.get('peer');
    if (sniParam) tls.sni = sniParam;
    if (params.get('fp')) tls.clientFingerprint = params.get('fp') || undefined;
    if (params.get('allowInsecure') === '1' || params.get('insecure') === '1') {
      tls.skipCertVerify = true;
    }
    if (reality) tls.reality = reality;
    if (ech) tls.ech = ech;

    const dpParam = params.get('dp');

    return {
      name,
      protocol: 'trojan',
      server,
      port,
      ...(dpParam ? { dialerProxy: dpParam } : {}),
      auth: { password },
      transport,
      tls,
    };
  } catch (e) {
    console.error('解析 Trojan URL 失败:', e);
    return null;
  }
}

/**
 * 将 VMess URL 解析为标准 NodeIR
 */
export function parseVmessUrlToNodeIR(url: string): NodeIR | null {
  try {
    const base64Part = url.substring(8);
    let normalized = base64Part.replace(/-/g, '+').replace(/_/g, '/');
    while (normalized.length % 4) normalized += '=';

    const binaryString = atob(normalized);
    const bytes = new Uint8Array(binaryString.length);
    for (let i = 0; i < binaryString.length; i++) {
      bytes[i] = binaryString.charCodeAt(i);
    }
    const jsonStr = new TextDecoder('utf-8').decode(bytes);
    const config = JSON.parse(jsonStr);

    const server = String(config.add || config.host || config.sni || '').trim();
    const port = parseInt(config.port, 10);
    if (!server || !Number.isInteger(port) || port < 1 || port > 65535) return null;

    const rawNetwork = String(config.net || 'tcp').toLowerCase();
    const transport: NodeIRTransport = { type: rawNetwork as NodeIRTransportType };

    if (rawNetwork === 'ws') {
      if (config.path) transport.path = String(config.path);
      if (config.host) {
        transport.host = String(config.host);
        transport.headers = { Host: String(config.host) };
      }
    } else if (rawNetwork === 'grpc') {
      if (config.path) transport.serviceName = String(config.path);
      else if (config.host) transport.serviceName = String(config.host);
    } else if (rawNetwork === 'h2') {
      if (config.path) transport.path = String(config.path);
      if (config.host) {
        transport.host = String(config.host)
          .split(',')
          .map((h: string) => h.trim());
      }
    } else if (rawNetwork === 'http') {
      transport.path = config.path ? String(config.path) : '/';
      const hosts = config.host
        ? String(config.host)
            .split(',')
            .map((h: string) => h.trim())
        : [];
      transport.host = hosts;
      transport.headers = { Host: hosts };
    } else if (rawNetwork === 'quic') {
      if (config.type) transport.headerType = String(config.type);
      if (config.host) transport.quicSecurity = String(config.host);
      if (config.path) transport.quicKey = String(config.path);
    }

    const tlsFlag = config.tls === 'tls' || config.tls === 'reality';
    const ech = tlsFlag ? buildEchConfig(config.ech) : undefined;
    const tls: NodeIRTls = {
      enabled: tlsFlag,
      security: config.tls === 'reality' ? 'reality' : tlsFlag ? 'tls' : 'none',
    };
    if (tlsFlag) {
      if (config.sni) tls.sni = String(config.sni);
      if (config.fp) tls.clientFingerprint = String(config.fp);
      if (config.alpn) {
        tls.alpn = String(config.alpn)
          .split(',')
          .map((s) => s.trim())
          .filter(Boolean);
      }
      if (ech) tls.ech = ech;
    }

    return {
      name: String(config.ps || `VMess-${server}`).trim() || `VMess-${server}`,
      protocol: 'vmess',
      server,
      port,
      auth: {
        ...(config.id !== undefined ? { uuid: String(config.id) } : {}),
        alterId: Math.max(0, parseInt(config.aid, 10) || 0),
        cipher: String(config.scy || 'auto'),
      },
      transport,
      tls,
    };
  } catch (e) {
    console.error('解析 VMess URL 失败:', e);
    return null;
  }
}

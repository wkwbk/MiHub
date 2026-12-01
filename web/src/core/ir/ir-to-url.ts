/**
 * NodeIR 直接序列化为标准代理 URI（不经过 ClashProxy 中转，保证无损往返）
 */

import type { NodeIR, NodeIRReality } from '../types.js';
import { serializeXhttpExtra } from '../protocols/xhttp-extra.js';
import { utf8ToBase64 } from '../utils/base64.js';
import { resolveNodeIRWireguardAddresses } from './wireguard-utils.js';

function base64Encode(str: string): string {
  return utf8ToBase64(str);
}

function base64UrlSafeEncode(str: string): string {
  return base64Encode(str).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/g, '');
}

function formatUriServer(server: string): string {
  return server.includes(':') && !server.startsWith('[') ? `[${server}]` : server;
}

function asStr(value: unknown, fallback = ''): string {
  if (typeof value === 'string') return value;
  if (typeof value === 'number' || typeof value === 'boolean') return String(value);
  return fallback;
}

function asRecord(value: unknown): Record<string, unknown> | null {
  return value && typeof value === 'object' && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : null;
}

function realityToClashOpts(reality: NodeIRReality | undefined): Record<string, unknown> | undefined {
  if (!reality) return undefined;
  const out: Record<string, unknown> = {};
  if (reality.publicKey) out['public-key'] = reality.publicKey;
  if (reality.shortId) out['short-id'] = reality.shortId;
  if (reality.spiderX) out['spider-x'] = reality.spiderX;
  if (reality.supportX25519mlkem768 !== undefined) {
    out['support-x25519mlkem768'] = reality.supportX25519mlkem768;
  }
  if (reality.mldsa65Verify) out['mldsa65-verify'] = reality.mldsa65Verify;
  return Object.keys(out).length > 0 ? out : undefined;
}

function appendRealityQueryParams(params: string[], reality: NodeIRReality | undefined): void {
  if (!reality) return;
  params.push('security=reality');
  if (reality.publicKey) params.push(`pbk=${encodeURIComponent(reality.publicKey)}`);
  if (reality.shortId) params.push(`sid=${encodeURIComponent(reality.shortId)}`);
  if (reality.spiderX) params.push(`spx=${encodeURIComponent(reality.spiderX)}`);
  if (reality.supportX25519mlkem768 !== undefined) {
    params.push(`support-x25519mlkem768=${reality.supportX25519mlkem768 ? 'true' : 'false'}`);
  }
}

function formatEchQueryValue(ir: NodeIR): string | undefined {
  const ech = ir.tls?.ech;
  if (!ech) return undefined;
  if (ech.queryServerName) return ech.queryServerName;
  if (ech.config) return ech.config;
  if (ech.enabled) return '1';
  return undefined;
}

function appendHysteria2RealmParams(params: string[], realmOpts: unknown): void {
  const opts = asRecord(realmOpts);
  if (!opts) return;
  if (opts['realm-id']) params.push(`realm-id=${encodeURIComponent(asStr(opts['realm-id']))}`);
  if (opts.token) params.push(`realm-token=${encodeURIComponent(asStr(opts.token))}`);
  if (opts['server-url']) params.push(`realm-server=${encodeURIComponent(asStr(opts['server-url']))}`);
  if (Array.isArray(opts['stun-servers']) && opts['stun-servers'].length > 0) {
    params.push(`stun-servers=${encodeURIComponent(opts['stun-servers'].join(','))}`);
  }
}

function getHeaderHost(headers: Record<string, string | string[]> | undefined): string | undefined {
  if (!headers) return undefined;
  const entry = Object.entries(headers).find(([key]) => key.toLowerCase() === 'host');
  if (!entry) return undefined;
  return Array.isArray(entry[1]) ? entry[1][0] : entry[1];
}

/**
 * 将标准 NodeIR 直接序列化为代理 URI
 */
export function serializeNodeIRToUrl(ir: NodeIR | null | undefined): string | null {
  try {
    if (!ir || typeof ir !== 'object') return null;

    const protocol = String(ir.protocol || '').toLowerCase();
    const name = asStr(ir.name) || 'Untitled';
    const server = asStr(ir.server).trim();
    const port = ir.port ? Number(ir.port) || asStr(ir.port) : '';
    if (!protocol || !server || !port) return null;

    const uriServer = formatUriServer(server);
    const auth = ir.auth || {};
    const transport = ir.transport || { type: 'tcp' as const };
    const tls = ir.tls || { enabled: false, security: 'none' as const };
    const pp = (ir.protocolParams || {}) as Record<string, unknown>;

    if (protocol === 'mierus') {
      const params = new URLSearchParams();
      if (auth.username !== undefined) params.set('username', String(auth.username));
      if (auth.password !== undefined) params.set('password', String(auth.password));
      if (pp.transport !== undefined && pp.transport !== null) params.set('transport', String(pp.transport));
      if (ir.udp !== undefined) params.set('udp', String(ir.udp));
      if (pp.multiplexing !== undefined && pp.multiplexing !== null) {
        params.set('multiplexing', String(pp.multiplexing));
      }
      if (pp.handshakeMode !== undefined && pp.handshakeMode !== null) {
        params.set('handshake-mode', String(pp.handshakeMode));
      }
      if (pp.mtu !== undefined && pp.mtu !== null) params.set('mtu', String(pp.mtu));
      if (pp.profile !== undefined && pp.profile !== null) params.set('profile', String(pp.profile));
      return `mierus://${uriServer}:${port}?${params.toString()}#${encodeURIComponent(name)}`;
    }

    if (protocol === 'http' || protocol === 'https') {
      const useTls = protocol === 'https' || tls.enabled === true;
      const scheme = useTls ? 'https' : 'http';
      const userInfo = auth.username
        ? `${encodeURIComponent(auth.username)}${auth.password ? `:${encodeURIComponent(auth.password)}` : ''}@`
        : '';
      const params = new URLSearchParams();
      if (useTls) {
        if (tls.sni) params.set('sni', tls.sni);
        if (tls.skipCertVerify !== undefined) {
          params.set('allowInsecure', tls.skipCertVerify ? '1' : '0');
        }
        const fp = tls.clientFingerprint || tls.fingerprint;
        if (fp) params.set('fp', fp);
        if (Array.isArray(tls.alpn) && tls.alpn.length > 0) params.set('alpn', tls.alpn.join(','));
      }
      const query = params.toString();
      return `${scheme}://${userInfo}${uriServer}:${port}${query ? `?${query}` : ''}#${encodeURIComponent(name)}`;
    }

    if (protocol === 'socks5') {
      const userInfo =
        auth.username && auth.password
          ? `${encodeURIComponent(auth.username)}:${encodeURIComponent(auth.password)}@`
          : '';
      const useTls = Boolean(pp.socksTls || tls.enabled);
      if (!useTls) {
        return `socks5://${userInfo}${uriServer}:${port}#${encodeURIComponent(name)}`;
      }
      const params = new URLSearchParams();
      params.set('tls', '1');
      if (tls.sni) params.set('sni', tls.sni);
      if (tls.skipCertVerify) params.set('allowInsecure', '1');
      return `socks5://${userInfo}${uriServer}:${port}?${params.toString()}#${encodeURIComponent(name)}`;
    }

    if (protocol === 'ss') {
      const userInfo = base64Encode(`${auth.cipher || ''}:${auth.password || ''}`);
      let url = `ss://${userInfo}@${uriServer}:${port}`;
      const plugin = typeof pp.plugin === 'string' ? pp.plugin : '';
      if (plugin) {
        const params: string[] = [`plugin=${encodeURIComponent(plugin)}`];
        const pluginOpts = asRecord(pp.pluginOpts);
        if (pluginOpts) {
          if (pluginOpts.enabled !== undefined) params.push(`enabled=${pluginOpts.enabled}`);
          if (pluginOpts.padding !== undefined) params.push(`padding=${pluginOpts.padding}`);
          if (pluginOpts.mode) params.push(`obfs=${encodeURIComponent(asStr(pluginOpts.mode))}`);
          if (pluginOpts.host) params.push(`obfs-host=${encodeURIComponent(asStr(pluginOpts.host))}`);
        }
        if (params.length > 0) url += `?${params.join('&')}`;
      }
      return `${url}#${encodeURIComponent(name)}`;
    }

    if (protocol === 'ssr') {
      const password = base64UrlSafeEncode(asStr(auth.password));
      const ssrProtocol = asStr(pp.ssrProtocol, 'origin');
      const obfs = asStr(pp.obfs, 'plain');
      const params =
        `obfs=${obfs}` +
        `&obfsparam=${base64UrlSafeEncode(asStr(pp.obfsParam))}` +
        `&protocol=${ssrProtocol}` +
        `&protoparam=${base64UrlSafeEncode(asStr(pp.protocolParam))}` +
        `&remarks=${base64UrlSafeEncode(name)}`;
      const ssrBody = `${server}:${port}:${ssrProtocol}:${auth.cipher || 'none'}:${obfs}:${password}/?${params}`;
      return `ssr://${base64UrlSafeEncode(ssrBody)}`;
    }

    if (protocol === 'vmess') {
      const network = transport.type || 'tcp';
      const vmessConfig: Record<string, unknown> = {
        v: '2',
        ps: name,
        add: server,
        port: String(port),
        id: auth.uuid || '',
        aid: auth.alterId || 0,
        net: network,
        type: 'none',
        host: '',
        path: '',
        tls: tls.enabled ? 'tls' : '',
        sni: tls.sni || '',
        fp: tls.clientFingerprint || '',
      };

      if (network === 'ws') {
        if (transport.path) vmessConfig.path = transport.path;
        const wsHost = getHeaderHost(transport.headers) || (typeof transport.host === 'string' ? transport.host : '');
        if (wsHost) vmessConfig.host = wsHost;
      } else if (network === 'grpc') {
        if (transport.serviceName) vmessConfig.path = transport.serviceName;
      } else if (network === 'h2' || network === 'http') {
        if (transport.path) vmessConfig.path = transport.path;
        if (transport.host) {
          vmessConfig.host = Array.isArray(transport.host) ? transport.host.join(',') : transport.host;
        }
      } else if (network === 'quic') {
        if (transport.headerType) vmessConfig.type = transport.headerType;
        if (transport.quicSecurity) vmessConfig.host = transport.quicSecurity;
        if (transport.quicKey) vmessConfig.path = transport.quicKey;
      }

      if (Array.isArray(tls.alpn) && tls.alpn.length > 0) {
        vmessConfig.alpn = tls.alpn.join(',');
      }
      const echVal = formatEchQueryValue(ir);
      if (echVal) vmessConfig.ech = echVal;

      return `vmess://${base64Encode(JSON.stringify(vmessConfig))}`;
    }

    if (protocol === 'trojan') {
      const params: string[] = [];
      const network = transport.type || 'tcp';
      if (network !== 'tcp') params.push(`type=${encodeURIComponent(network)}`);
      if (network === 'ws') {
        if (transport.path) params.push(`path=${encodeURIComponent(transport.path)}`);
        const wsHost = getHeaderHost(transport.headers) || (typeof transport.host === 'string' ? transport.host : '');
        if (wsHost) params.push(`host=${encodeURIComponent(wsHost)}`);
      } else if (network === 'grpc') {
        if (transport.serviceName) params.push(`serviceName=${encodeURIComponent(transport.serviceName)}`);
        if (transport.mode) params.push(`mode=${encodeURIComponent(transport.mode)}`);
      }
      if (tls.sni !== undefined) params.push(`sni=${encodeURIComponent(tls.sni)}`);
      if (tls.clientFingerprint) params.push(`fp=${encodeURIComponent(tls.clientFingerprint)}`);
      if (Array.isArray(tls.alpn) && tls.alpn.length > 0) {
        params.push(`alpn=${encodeURIComponent(tls.alpn.join(','))}`);
      }
      if (ir.dialerProxy) params.push(`dp=${encodeURIComponent(ir.dialerProxy)}`);
      if (tls.skipCertVerify) params.push('allowInsecure=1');
      appendRealityQueryParams(params, tls.reality);
      const echVal = formatEchQueryValue(ir);
      if (echVal) params.push(`ech=${encodeURIComponent(echVal)}`);
      const query = params.length > 0 ? `?${params.join('&')}` : '';
      return `trojan://${encodeURIComponent(asStr(auth.password))}@${uriServer}:${port}${query}#${encodeURIComponent(name)}`;
    }

    if (protocol === 'vless') {
      const uuid = auth.uuid;
      if (!uuid) return null;
      const enc =
        typeof auth.encryption === 'string' && auth.encryption.trim() && auth.encryption.trim().toLowerCase() !== 'none'
          ? auth.encryption.trim()
          : 'none';
      const params: string[] = [enc === 'none' ? 'encryption=none' : `encryption=${encodeURIComponent(enc)}`];
      const network = transport.type;
      if (network && network !== 'tcp') params.push(`type=${network}`);

      if (network === 'ws') {
        if (transport.path) params.push(`path=${encodeURIComponent(transport.path)}`);
        const wsHost = getHeaderHost(transport.headers) || (typeof transport.host === 'string' ? transport.host : '');
        if (wsHost) params.push(`host=${encodeURIComponent(wsHost)}`);
      } else if (network === 'grpc') {
        if (transport.serviceName) params.push(`serviceName=${encodeURIComponent(transport.serviceName)}`);
        if (transport.mode) params.push(`mode=${encodeURIComponent(transport.mode)}`);
        const authority = (transport as Record<string, unknown>).authority;
        if (typeof authority === 'string' && authority) {
          params.push(`authority=${encodeURIComponent(authority)}`);
        }
      } else if (network === 'httpupgrade') {
        if (transport.path) params.push(`path=${encodeURIComponent(transport.path)}`);
        if (typeof transport.host === 'string' && transport.host) {
          params.push(`host=${encodeURIComponent(transport.host)}`);
        }
      } else if (network === 'xhttp') {
        const xhttpOpts: Record<string, unknown> = transport.xhttpOpts ? { ...transport.xhttpOpts } : {};
        if (transport.path !== undefined && xhttpOpts.path === undefined) xhttpOpts.path = transport.path;
        if (transport.host !== undefined && xhttpOpts.host === undefined) xhttpOpts.host = transport.host;
        if (transport.mode !== undefined && xhttpOpts.mode === undefined) xhttpOpts.mode = transport.mode;
        if (transport.headers && !xhttpOpts.headers) xhttpOpts.headers = { ...transport.headers };

        if (typeof xhttpOpts.path === 'string' && xhttpOpts.path) {
          params.push(`path=${encodeURIComponent(xhttpOpts.path)}`);
        }
        const headerHost = getHeaderHost(asRecord(xhttpOpts.headers) as Record<string, string | string[]> | undefined);
        const xhttpHost = (typeof xhttpOpts.host === 'string' && xhttpOpts.host) || headerHost;
        if (xhttpHost) params.push(`host=${encodeURIComponent(xhttpHost)}`);
        if (typeof xhttpOpts.mode === 'string' && xhttpOpts.mode) {
          params.push(`mode=${encodeURIComponent(xhttpOpts.mode)}`);
        }

        const extraObj = serializeXhttpExtra(xhttpOpts, {
          server: ir.server,
          port: ir.port,
          tls: tls.enabled === true,
          servername: tls.sni,
          clientFingerprint: tls.clientFingerprint,
          alpn: tls.alpn,
          skipCertVerify: tls.skipCertVerify === true,
          realityOpts: realityToClashOpts(tls.reality),
        });
        if (extraObj) {
          params.push(`extra=${encodeURIComponent(JSON.stringify(extraObj))}`);
        }
      }

      if (tls.reality) {
        appendRealityQueryParams(params, tls.reality);
      } else if (tls.enabled) {
        params.push('security=tls');
      }
      if (auth.flow) params.push(`flow=${auth.flow}`);
      if (tls.sni !== undefined) params.push(`sni=${encodeURIComponent(tls.sni)}`);
      if (tls.clientFingerprint) params.push(`fp=${encodeURIComponent(tls.clientFingerprint)}`);
      if (tls.skipCertVerify) params.push('allowInsecure=1');
      if (Array.isArray(tls.alpn) && tls.alpn.length > 0) {
        params.push(`alpn=${encodeURIComponent(tls.alpn.join(','))}`);
      }
      if (ir.dialerProxy) params.push(`dp=${encodeURIComponent(ir.dialerProxy)}`);
      const echVal = formatEchQueryValue(ir);
      if (echVal) params.push(`ech=${encodeURIComponent(echVal)}`);

      return `vless://${uuid}@${uriServer}:${port}?${params.join('&')}#${encodeURIComponent(name)}`;
    }

    if (protocol === 'hysteria2') {
      const params: string[] = [];
      const password = auth.password || '';
      if (pp.obfs) params.push(`obfs=${encodeURIComponent(asStr(pp.obfs))}`);
      if (pp.obfsPassword) params.push(`obfs-password=${encodeURIComponent(asStr(pp.obfsPassword))}`);
      if (tls.sni !== undefined) params.push(`sni=${encodeURIComponent(tls.sni)}`);
      if (tls.skipCertVerify) params.push('insecure=1');
      if (tls.fingerprint) params.push(`pinSHA256=${encodeURIComponent(tls.fingerprint)}`);
      if (pp.ports !== undefined) params.push(`ports=${encodeURIComponent(asStr(pp.ports))}`);
      if (pp.hopInterval !== undefined) params.push(`hop-interval=${encodeURIComponent(asStr(pp.hopInterval))}`);
      if (pp.up !== undefined) params.push(`up=${encodeURIComponent(asStr(pp.up))}`);
      if (pp.down !== undefined) params.push(`down=${encodeURIComponent(asStr(pp.down))}`);
      if (pp.fastOpen !== undefined) params.push(`fast_open=${pp.fastOpen ? '1' : '0'}`);
      if (ir.dialerProxy) params.push(`dp=${encodeURIComponent(ir.dialerProxy)}`);
      appendHysteria2RealmParams(params, pp.realmOpts);
      const query = params.length > 0 ? `?${params.join('&')}` : '';
      return `hysteria2://${encodeURIComponent(password)}@${uriServer}:${port}${query}#${encodeURIComponent(name)}`;
    }

    if (protocol === 'hysteria') {
      const params: string[] = [];
      const password = auth.password || '';
      if (pp.hyProtocol === 'udp' || transport.type === 'udp') params.push('protocol=udp');
      if (tls.sni !== undefined) params.push(`sni=${encodeURIComponent(tls.sni)}`);
      if (tls.skipCertVerify) params.push('insecure=1');
      if (pp.up !== undefined) params.push(`up=${asStr(pp.up)}`);
      if (pp.down !== undefined) params.push(`down=${asStr(pp.down)}`);
      const query = params.length > 0 ? `?${params.join('&')}` : '';
      return `hysteria://${encodeURIComponent(password)}@${uriServer}:${port}${query}#${encodeURIComponent(name)}`;
    }

    if (protocol === 'snell') {
      const params: string[] = [];
      if (pp.version !== undefined) params.push(`version=${pp.version}`);
      if (pp.reuse !== undefined) params.push(`reuse=${pp.reuse}`);
      if (ir.tfo !== undefined) params.push(`tfo=${ir.tfo}`);
      const obfsOpts = asRecord(pp.obfsOpts);
      if (obfsOpts) {
        if (obfsOpts.mode) params.push(`obfs=${obfsOpts.mode}`);
        if (obfsOpts.host) params.push(`obfs-host=${encodeURIComponent(asStr(obfsOpts.host))}`);
      }
      if (pp.ecn) params.push('ecn=true');
      const psk = auth.psk || auth.password || '';
      const query = params.length > 0 ? `?${params.join('&')}` : '';
      return `snell://${encodeURIComponent(psk)}@${uriServer}:${port}${query}#${encodeURIComponent(name)}`;
    }

    if (protocol === 'naive+https' || protocol === 'naive+quic' || protocol === 'naive+http') {
      const username = auth.username || '';
      const password = auth.password || '';
      const userPart = username && password ? `${encodeURIComponent(username)}:${encodeURIComponent(password)}@` : '';
      const params: string[] = [];
      if (pp.padding !== undefined) params.push(`padding=${pp.padding}`);
      if (pp.extraHeaders) {
        const extraHeaders =
          typeof pp.extraHeaders === 'string' ? pp.extraHeaders : JSON.stringify(pp.extraHeaders);
        params.push(`extra-headers=${encodeURIComponent(extraHeaders)}`);
      }
      const query = params.length > 0 ? `?${params.join('&')}` : '';
      return `${protocol}://${userPart}${uriServer}:${port}${query}#${encodeURIComponent(name)}`;
    }

    if (protocol === 'anytls') {
      const password = auth.password || '';
      const params: string[] = [];
      if (tls.sni !== undefined) params.push(`sni=${encodeURIComponent(tls.sni)}`);
      if (Array.isArray(tls.alpn) && tls.alpn.length > 0) {
        params.push(`alpn=${encodeURIComponent(tls.alpn.join(','))}`);
      }
      if (tls.skipCertVerify) params.push('insecure=1');
      if (tls.pinnedPeerCertSha256) params.push(`pinnedPeerCertSha256=${encodeURIComponent(tls.pinnedPeerCertSha256)}`);
      if (pp.padding !== undefined) params.push(`padding=${pp.padding}`);
      const query = params.length > 0 ? `?${params.join('&')}` : '';
      return `anytls://${encodeURIComponent(password)}@${uriServer}:${port}${query}#${encodeURIComponent(name)}`;
    }

    if (protocol === 'tuic') {
      const uuid = auth.uuid || '';
      const password = auth.password || auth.token || '';
      const authStr = password ? `${encodeURIComponent(uuid)}:${encodeURIComponent(password)}` : encodeURIComponent(uuid);
      const params: string[] = [];
      if (tls.sni !== undefined) params.push(`sni=${encodeURIComponent(tls.sni)}`);
      if (Array.isArray(tls.alpn) && tls.alpn.length > 0) {
        params.push(`alpn=${encodeURIComponent(tls.alpn.join(','))}`);
      }
      if (tls.skipCertVerify) params.push('allow_insecure=1');
      if (pp.congestionController) params.push(`congestion_control=${encodeURIComponent(asStr(pp.congestionController))}`);
      if (pp.udpRelayMode) params.push(`udp_relay_mode=${encodeURIComponent(asStr(pp.udpRelayMode))}`);
      if (pp.udpOverStream !== undefined) params.push(`udp_over_stream=${pp.udpOverStream ? '1' : '0'}`);
      if (pp.zeroRttHandshake !== undefined) params.push(`zero_rtt_handshake=${pp.zeroRttHandshake ? '1' : '0'}`);
      if (pp.heartbeat !== undefined) params.push(`heartbeat=${encodeURIComponent(asStr(pp.heartbeat))}`);
      if (pp.heartbeatInterval !== undefined) {
        params.push(`heartbeat_interval=${encodeURIComponent(asStr(pp.heartbeatInterval))}`);
      }
      if (pp.requestTimeout !== undefined) params.push(`request_timeout=${encodeURIComponent(asStr(pp.requestTimeout))}`);
      if (pp.cwnd !== undefined) params.push(`cwnd=${encodeURIComponent(asStr(pp.cwnd))}`);
      if (pp.bbrProfile) params.push(`bbr_profile=${encodeURIComponent(asStr(pp.bbrProfile))}`);
      if (pp.maxUdpRelayPacketSize !== undefined) {
        params.push(`max_udp_relay_packet_size=${encodeURIComponent(asStr(pp.maxUdpRelayPacketSize))}`);
      }
      if (pp.maxOpenStreams !== undefined) params.push(`max_open_streams=${encodeURIComponent(asStr(pp.maxOpenStreams))}`);
      if (tls.disableSni !== undefined) params.push(`disable_sni=${tls.disableSni ? '1' : '0'}`);
      if (pp.fastOpen !== undefined) params.push(`fast_open=${pp.fastOpen ? '1' : '0'}`);
      if (ir.dialerProxy) params.push(`dp=${encodeURIComponent(ir.dialerProxy)}`);
      const query = params.length > 0 ? `?${params.join('&')}` : '';
      return `tuic://${authStr}@${uriServer}:${port}${query}#${encodeURIComponent(name)}`;
    }

    if (protocol === 'wireguard') {
      const privateKey = auth.privateKey;
      if (!privateKey) return null;
      const params = new URLSearchParams();
      if (auth.publicKey) params.set('publickey', auth.publicKey);
      const addresses = resolveNodeIRWireguardAddresses(pp);
      if (addresses.length > 0) {
        params.set('address', addresses.join(','));
      }
      if (pp.allowedIps) {
        const ips = Array.isArray(pp.allowedIps) ? pp.allowedIps.join(',') : asStr(pp.allowedIps);
        if (ips) params.set('allowedips', ips);
      }
      if (pp.reserved) {
        params.set('reserved', Array.isArray(pp.reserved) ? pp.reserved.join(',') : String(pp.reserved));
      }
      if (pp.mtu !== undefined) params.set('mtu', String(pp.mtu));
      if (pp.dns) params.set('dns', Array.isArray(pp.dns) ? pp.dns.join(',') : asStr(pp.dns));
      if (pp.persistentKeepalive !== undefined) params.set('keepalive', String(pp.persistentKeepalive));
      if (auth.presharedKey) params.set('presharedkey', auth.presharedKey);
      return `wireguard://${encodeURIComponent(privateKey)}@${uriServer}:${port}?${params.toString()}#${encodeURIComponent(name)}`;
    }

    console.warn(`不支持的 NodeIR 协议: ${protocol}`);
    return null;
  } catch (e) {
    console.error('序列化 NodeIR 失败:', e);
    return null;
  }
}

/**
 * Hysteria / Hysteria2 / TUIC / WireGuard / Snell / AnyTLS / Mierus / Naive URL 直接解析为标准 NodeIR
 */
import type { NodeIR, NodeIRTls } from '../../types.js';
import {
  collectRawWireguardAddresses,
  extractWireguardBareIpPair,
  parseWireguardReserved,
} from '../wireguard-utils.js';
import { extractName, parseHostPort, parseQueryParams } from './common.js';

function safeDecode(value: string): string {
  try {
    return decodeURIComponent(value || '');
  } catch {
    return value || '';
  }
}

function parseAuthorityAndHost(url: string, schemeLength: number) {
  const body = url.slice(schemeLength);
  const hashIndex = body.indexOf('#');
  const beforeHash = hashIndex === -1 ? body : body.slice(0, hashIndex);
  const queryIndex = beforeHash.indexOf('?');
  const authorityAndHost = queryIndex === -1 ? beforeHash : beforeHash.slice(0, queryIndex);
  const atIndex = authorityAndHost.lastIndexOf('@');
  const userInfo = atIndex === -1 ? '' : authorityAndHost.slice(0, atIndex);
  const serverPart = atIndex === -1 ? authorityAndHost : authorityAndHost.slice(atIndex + 1);
  const { server, port } = parseHostPort(serverPart);
  return { userInfo, server, port };
}

/**
 * 将 Hysteria2 / hy2 URL 解析为标准 NodeIR
 */
export function parseHysteria2UrlToNodeIR(url: string): NodeIR | null {
  try {
    const prefixLen = url.toLowerCase().startsWith('hysteria2://') ? 12 : 6;
    const body = url.substring(prefixLen);
    const atIndex = body.indexOf('@');
    if (atIndex === -1) return null;

    const password = safeDecode(body.substring(0, atIndex));

    let serverPart = body.substring(atIndex + 1);
    const queryIndex = serverPart.indexOf('?');
    const hashIndex = serverPart.indexOf('#');
    if (queryIndex !== -1) serverPart = serverPart.substring(0, queryIndex);
    else if (hashIndex !== -1) serverPart = serverPart.substring(0, hashIndex);

    const { server, port } = parseHostPort(serverPart);
    if (!server || !Number.isInteger(port) || port < 1 || port > 65535) return null;

    const params = parseQueryParams(url);
    const name = extractName(url) || `Hysteria2-${server}`;

    const tls: NodeIRTls = { enabled: true, security: 'tls' };
    const sniParam = params.get('sni') || params.get('peer');
    if (sniParam) tls.sni = sniParam;
    if (params.get('insecure') === '1' || params.get('allowInsecure') === '1') {
      tls.skipCertVerify = true;
    }
    const pinParam = params.get('pinSHA256') || params.get('hpkp') || params.get('fingerprint');
    if (pinParam) tls.fingerprint = pinParam;

    const protocolParams: Record<string, unknown> = {};
    const handshakeTimeout = params.get('handshake-timeout');
    if (handshakeTimeout) protocolParams.handshakeTimeout = parseInt(handshakeTimeout, 10);

    if (params.get('obfs')) {
      protocolParams.obfs = params.get('obfs');
      if (params.get('obfs-password')) {
        protocolParams.obfsPassword = params.get('obfs-password');
      }
    }
    if (params.get('ports') || params.get('mport')) {
      protocolParams.ports = params.get('ports') || params.get('mport');
    }
    if (params.get('hop-interval')) protocolParams.hopInterval = params.get('hop-interval');
    if (params.get('up')) protocolParams.up = params.get('up');
    else if (params.get('upmbps')) protocolParams.up = `${params.get('upmbps')} Mbps`;
    if (params.get('down')) protocolParams.down = params.get('down');
    else if (params.get('downmbps')) protocolParams.down = `${params.get('downmbps')} Mbps`;

    const fastOpen = params.get('fast_open') || params.get('fast-open');
    if (fastOpen === '1' || fastOpen === 'true') protocolParams.fastOpen = true;
    else if (fastOpen === '0' || fastOpen === 'false') protocolParams.fastOpen = false;

    const realmId = params.get('realm-id');
    const realmToken = params.get('realm-token') || params.get('token');
    const realmServerUrl = params.get('realm-server') || params.get('server-url');
    const stunServers = params.get('stun-servers');
    if (realmId || realmToken || realmServerUrl || stunServers) {
      const realmOpts: Record<string, unknown> = { enable: true };
      if (realmId) realmOpts['realm-id'] = realmId;
      if (realmToken) realmOpts.token = realmToken;
      if (realmServerUrl) realmOpts['server-url'] = realmServerUrl;
      if (stunServers) {
        realmOpts['stun-servers'] = stunServers
          .split(',')
          .map((item) => item.trim())
          .filter(Boolean);
      }
      protocolParams.realmOpts = realmOpts;
    }

    const dp = params.get('dp');

    return {
      name,
      protocol: 'hysteria2',
      server,
      port,
      ...(dp ? { dialerProxy: dp } : {}),
      auth: { password },
      transport: { type: 'tcp' },
      tls,
      ...(Object.keys(protocolParams).length > 0 ? { protocolParams } : {}),
    };
  } catch (e) {
    console.error('解析 Hysteria2 URL 失败:', e);
    return null;
  }
}

/**
 * 将 Hysteria v1 URL 解析为标准 NodeIR
 */
export function parseHysteriaV1UrlToNodeIR(url: string): NodeIR | null {
  try {
    const schemeIdx = url.indexOf('://');
    if (schemeIdx === -1) return null;
    const { userInfo, server, port } = parseAuthorityAndHost(url, schemeIdx + 3);
    if (!server || !Number.isInteger(port) || port < 1 || port > 65535) return null;

    const params = parseQueryParams(url);
    const password = safeDecode(userInfo) || params.get('auth') || '';
    const name = extractName(url) || `Hysteria-${server}`;

    const tls: NodeIRTls = { enabled: true, security: 'tls' };
    const sni = params.get('sni') || params.get('peer');
    if (sni) tls.sni = sni;
    if (params.get('insecure') === '1' || params.get('allowInsecure') === '1') {
      tls.skipCertVerify = true;
    }
    const alpn = params.get('alpn');
    if (alpn) tls.alpn = alpn.split(',');

    const protocolParams: Record<string, unknown> = {};
    const hyProtocol = params.get('protocol');
    if (hyProtocol) protocolParams.hyProtocol = hyProtocol;
    const up = params.get('up') || (params.get('upmbps') ? `${params.get('upmbps')} Mbps` : '');
    const down = params.get('down') || (params.get('downmbps') ? `${params.get('downmbps')} Mbps` : '');
    if (up) protocolParams.up = up;
    if (down) protocolParams.down = down;
    const obfs = params.get('obfs');
    if (obfs) protocolParams.obfs = obfs;

    return {
      name,
      protocol: 'hysteria',
      server,
      port,
      udp: true,
      auth: { password },
      transport: { type: hyProtocol === 'udp' ? 'udp' : 'tcp' },
      tls,
      ...(Object.keys(protocolParams).length > 0 ? { protocolParams } : {}),
    };
  } catch (e) {
    console.error('解析 Hysteria URL 失败:', e);
    return null;
  }
}

/**
 * 将 TUIC URL 解析为标准 NodeIR
 */
export function parseTuicUrlToNodeIR(url: string): NodeIR | null {
  try {
    const body = url.substring(7);
    const atIndex = body.lastIndexOf('@');
    if (atIndex === -1) return null;

    const rawToken = body.substring(0, atIndex);
    const token = rawToken.includes(':') ? rawToken : rawToken.replace(/%3a/gi, ':');
    const separatorIndex = token.indexOf(':');
    const uuid = safeDecode(separatorIndex === -1 ? token : token.substring(0, separatorIndex));
    const password = safeDecode(separatorIndex === -1 ? '' : token.substring(separatorIndex + 1));

    let serverPart = body.substring(atIndex + 1);
    const queryIndex = serverPart.indexOf('?');
    const hashIndex = serverPart.indexOf('#');
    if (queryIndex !== -1) serverPart = serverPart.substring(0, queryIndex);
    else if (hashIndex !== -1) serverPart = serverPart.substring(0, hashIndex);

    const { server, port } = parseHostPort(serverPart);
    if (!server || !Number.isInteger(port) || port < 1 || port > 65535) return null;

    const params = parseQueryParams(url);
    const name = extractName(url) || `TUIC-${server}`;

    const tls: NodeIRTls = { enabled: true, security: 'tls' };
    const sni = params.get('sni');
    if (sni) tls.sni = sni;
    const alpn = params.get('alpn');
    if (alpn) tls.alpn = alpn.split(',');
    if (params.get('allowInsecure') === '1' || params.get('insecure') === '1' || params.get('allow_insecure') === '1') {
      tls.skipCertVerify = true;
    }
    const disableSni = params.get('disable_sni') || params.get('disable-sni');
    if (disableSni === '1' || disableSni === 'true') tls.disableSni = true;
    else if (disableSni === '0' || disableSni === 'false') tls.disableSni = false;

    const protocolParams: Record<string, unknown> = {};
    const congestionControl =
      params.get('congestion_control') || params.get('congestion-control') || params.get('congestion-controller');
    if (congestionControl) protocolParams.congestionController = congestionControl;

    const udpRelayMode = params.get('udp_relay_mode') || params.get('udp-relay-mode');
    if (udpRelayMode) protocolParams.udpRelayMode = udpRelayMode;

    const udpOverStream = params.get('udp_over_stream') || params.get('udp-over-stream');
    if (udpOverStream === '1' || udpOverStream === 'true') protocolParams.udpOverStream = true;
    else if (udpOverStream === '0' || udpOverStream === 'false') protocolParams.udpOverStream = false;

    const zeroRttHandshake =
      params.get('zero_rtt_handshake') ||
      params.get('zero-rtt-handshake') ||
      params.get('reduce_rtt') ||
      params.get('reduce-rtt');
    if (zeroRttHandshake === '1' || zeroRttHandshake === 'true') protocolParams.zeroRttHandshake = true;
    else if (zeroRttHandshake === '0' || zeroRttHandshake === 'false') protocolParams.zeroRttHandshake = false;

    if (params.get('heartbeat')) protocolParams.heartbeat = params.get('heartbeat');
    if (params.get('heartbeat_interval') || params.get('heartbeat-interval')) {
      protocolParams.heartbeatInterval = params.get('heartbeat_interval') || params.get('heartbeat-interval');
    }
    if (params.get('request_timeout') || params.get('request-timeout')) {
      protocolParams.requestTimeout = Number(params.get('request_timeout') || params.get('request-timeout'));
    }
    if (params.get('cwnd')) protocolParams.cwnd = Number(params.get('cwnd'));
    if (params.get('bbr_profile') || params.get('bbr-profile')) {
      protocolParams.bbrProfile = params.get('bbr_profile') || params.get('bbr-profile');
    }
    if (params.get('max_udp_relay_packet_size') || params.get('max-udp-relay-packet-size')) {
      protocolParams.maxUdpRelayPacketSize = Number(
        params.get('max_udp_relay_packet_size') || params.get('max-udp-relay-packet-size'),
      );
    }
    if (params.get('max_open_streams') || params.get('max-open-streams')) {
      protocolParams.maxOpenStreams = Number(params.get('max_open_streams') || params.get('max-open-streams'));
    }

    const fastOpen = params.get('fast_open') || params.get('fast-open');
    if (fastOpen === '1' || fastOpen === 'true') protocolParams.fastOpen = true;
    else if (fastOpen === '0' || fastOpen === 'false') protocolParams.fastOpen = false;

    const dp = params.get('dp');

    return {
      name,
      protocol: 'tuic',
      server,
      port,
      udp: true,
      ...(dp ? { dialerProxy: dp } : {}),
      auth: {
        uuid,
        password,
      },
      transport: { type: 'tcp' },
      tls,
      ...(Object.keys(protocolParams).length > 0 ? { protocolParams } : {}),
    };
  } catch (e) {
    console.error('解析 TUIC URL 失败:', e);
    return null;
  }
}

/**
 * 将 WireGuard URL 解析为标准 NodeIR
 * - `protocolParams.addresses` 完整保留带 CIDR 的地址列表，供 Sing-Box `local_address` 与无损 URI 往返使用
 * - `protocolParams.ip` / `protocolParams.ipv6` 存裸单地址字符串，供 Mihomo / INI 客户端使用
 */
export function parseWireguardUrlToNodeIR(url: string): NodeIR | null {
  try {
    const schemeIdx = url.indexOf('://');
    if (schemeIdx === -1) return null;
    const body = url.slice(schemeIdx + 3);
    const atIndex = body.indexOf('@');
    if (atIndex === -1) return null;

    const privateKey = safeDecode(body.substring(0, atIndex));

    let serverPart = body.substring(atIndex + 1);
    const queryIndex = serverPart.indexOf('?');
    const hashIndex = serverPart.indexOf('#');
    if (queryIndex !== -1) serverPart = serverPart.substring(0, queryIndex);
    else if (hashIndex !== -1) serverPart = serverPart.substring(0, hashIndex);

    const { server, port } = parseHostPort(serverPart);
    if (!server || !Number.isInteger(port) || port < 1 || port > 65535) return null;

    const params = parseQueryParams(url);
    const name = extractName(url) || `WireGuard-${server}`;

    const publicKey = params.get('publickey') || params.get('public-key');
    const presharedKey = params.get('presharedkey') || params.get('preshared-key') || params.get('pre-shared-key');

    const protocolParams: Record<string, unknown> = {
      remoteDnsResolve: true,
    };

    const rawAddress = params.get('address');
    if (rawAddress) {
      const addresses = collectRawWireguardAddresses(rawAddress);
      if (addresses.length > 0) {
        protocolParams.addresses = addresses;
        const { ipv4, ipv6 } = extractWireguardBareIpPair(addresses);
        if (ipv4) protocolParams.ip = ipv4;
        if (ipv6) protocolParams.ipv6 = ipv6;
      }
    }

    const allowedIPs = params.get('allowedips') || params.get('allowed-ips');
    if (allowedIPs) {
      protocolParams.allowedIps = allowedIPs.split(',').map((a) => a.trim());
    }

    const reserved = params.get('reserved');
    if (reserved) {
      const parsedReserved = parseWireguardReserved(reserved);
      if (parsedReserved && parsedReserved.length === reserved.split(',').length) {
        protocolParams.reserved = parsedReserved;
      } else if (parsedReserved && !reserved.includes(',')) {
        protocolParams.reserved = parsedReserved;
      }
    }

    const mtu = params.get('mtu');
    if (mtu) protocolParams.mtu = parseInt(mtu, 10);

    const dns = params.get('dns');
    if (dns) protocolParams.dns = dns.split(',').map((d) => d.trim());

    const keepalive = params.get('keepalive');
    if (keepalive) protocolParams.persistentKeepalive = parseInt(keepalive, 10);

    return {
      name,
      protocol: 'wireguard',
      server,
      port,
      udp: true,
      auth: {
        privateKey,
        ...(publicKey ? { publicKey } : {}),
        ...(presharedKey ? { presharedKey } : {}),
      },
      transport: { type: 'udp' },
      tls: { enabled: false, security: 'none' },
      protocolParams,
    };
  } catch (e) {
    console.error('解析 WireGuard URL 失败:', e);
    return null;
  }
}

/**
 * 将 Snell URL 解析为标准 NodeIR
 */
export function parseSnellUrlToNodeIR(url: string): NodeIR | null {
  try {
    const body = url.substring('snell://'.length);
    let psk = '';
    let serverPart = body;
    const atIndex = body.indexOf('@');
    if (atIndex !== -1) {
      psk = safeDecode(body.substring(0, atIndex));
      serverPart = body.substring(atIndex + 1);
    }

    const queryIndex = serverPart.indexOf('?');
    const hashIndex = serverPart.indexOf('#');
    let hostPortStr = serverPart;
    if (queryIndex !== -1) hostPortStr = serverPart.substring(0, queryIndex);
    else if (hashIndex !== -1) hostPortStr = serverPart.substring(0, hashIndex);

    const { server, port } = parseHostPort(hostPortStr);
    if (!server || !Number.isInteger(port) || port < 1 || port > 65535) return null;

    const params = parseQueryParams(url);
    const name = extractName(url) || `Snell-${server}`;
    if (!psk) psk = params.get('psk') || params.get('password') || '';

    const tfoParam = params.get('tfo');
    const tfo = tfoParam !== null ? tfoParam === 'true' : undefined;
    const udp = params.get('udp-relay') === 'true' ? true : undefined;

    const protocolParams: Record<string, unknown> = {};
    const version = params.get('version');
    if (version) protocolParams.version = parseInt(version, 10);
    const reuse = params.get('reuse');
    if (reuse !== null) protocolParams.reuse = reuse === 'true';

    const obfs = params.get('obfs');
    const obfsHost = params.get('obfs-host');
    if (obfs || obfsHost) {
      const obfsOpts: Record<string, string> = {};
      if (obfs) obfsOpts.mode = obfs;
      if (obfsHost) obfsOpts.host = obfsHost;
      protocolParams.obfsOpts = obfsOpts;
    }
    if (params.get('ecn') === 'true' || params.get('ecn') === '1') {
      protocolParams.ecn = true;
    }

    return {
      name,
      protocol: 'snell',
      server,
      port,
      ...(udp !== undefined ? { udp } : {}),
      ...(tfo !== undefined ? { tfo } : {}),
      auth: { psk },
      transport: { type: 'tcp' },
      tls: { enabled: false, security: 'none' },
      ...(Object.keys(protocolParams).length > 0 ? { protocolParams } : {}),
    };
  } catch (e) {
    console.error('解析 Snell URL 失败:', e);
    return null;
  }
}

/**
 * 将 AnyTLS URL 解析为标准 NodeIR
 */
export function parseAnytlsUrlToNodeIR(url: string): NodeIR | null {
  try {
    const body = url.substring(9);
    let password = '';
    let serverPart = body;
    const atIndex = body.indexOf('@');
    if (atIndex !== -1) {
      password = safeDecode(body.substring(0, atIndex));
      serverPart = body.substring(atIndex + 1);
    }

    const queryIndex = serverPart.indexOf('?');
    const hashIndex = serverPart.indexOf('#');
    let hostPortStr = serverPart;
    if (queryIndex !== -1) hostPortStr = serverPart.substring(0, queryIndex);
    else if (hashIndex !== -1) hostPortStr = serverPart.substring(0, hashIndex);

    const { server, port } = parseHostPort(hostPortStr);
    const safePort = Number.isNaN(port) ? 443 : port;
    if (!server || !Number.isInteger(safePort) || safePort < 1 || safePort > 65535) return null;

    const params = parseQueryParams(url);
    const name = extractName(url) || `AnyTLS-${server}`;

    const tls: NodeIRTls = { enabled: true, security: 'tls' };
    const sni = params.get('sni') || params.get('peer');
    if (sni) tls.sni = sni;
    const alpn = params.get('alpn');
    if (alpn) tls.alpn = alpn.split(',');
    const fingerprint = params.get('fp') || params.get('client-fingerprint');
    if (fingerprint) tls.clientFingerprint = fingerprint;
    if (params.get('insecure') === '1' || params.get('allowInsecure') === '1') {
      tls.skipCertVerify = true;
    }
    const pinnedPeerCertSha256 =
      params.get('pinnedPeerCertSha256') ||
      params.get('pinned-peer-cert-sha256') ||
      params.get('peer-cert-sha256') ||
      params.get('certSha256');
    if (pinnedPeerCertSha256) tls.pinnedPeerCertSha256 = pinnedPeerCertSha256;

    return {
      name,
      protocol: 'anytls',
      server,
      port: safePort,
      udp: true,
      auth: { password },
      transport: { type: 'tcp' },
      tls,
    };
  } catch (e) {
    console.error('解析 AnyTLS URL 失败:', e);
    return null;
  }
}

/**
 * 将 Mierus URL 解析为标准 NodeIR
 */
export function parseMierusUrlToNodeIR(url: string): NodeIR | null {
  try {
    const body = url.slice(url.indexOf('//') + 2);
    const hashIndex = body.indexOf('#');
    const beforeHash = hashIndex < 0 ? body : body.slice(0, hashIndex);
    const queryIndex = beforeHash.indexOf('?');
    const authority = queryIndex < 0 ? beforeHash : beforeHash.slice(0, queryIndex);
    const query = new URLSearchParams(queryIndex < 0 ? '' : beforeHash.slice(queryIndex + 1));

    const decodePart = (value: string): string => {
      try {
        return decodeURIComponent(value);
      } catch {
        return value;
      }
    };

    const auth: Record<string, unknown> = {};
    let hostPortRaw = authority;
    const atIndex = authority.lastIndexOf('@');
    if (atIndex >= 0) {
      const userInfo = authority.slice(0, atIndex);
      hostPortRaw = authority.slice(atIndex + 1);
      const colonIdx = userInfo.indexOf(':');
      if (colonIdx >= 0) {
        const rawUser = userInfo.slice(0, colonIdx);
        const rawPass = userInfo.slice(colonIdx + 1);
        if (rawUser) auth.username = decodePart(rawUser);
        if (rawPass) auth.password = decodePart(rawPass);
      } else if (userInfo) {
        auth.username = decodePart(userInfo);
      }
    }

    if (auth.username === undefined && query.has('username')) {
      auth.username = query.get('username') || '';
    }
    if (auth.password === undefined && query.has('password')) {
      auth.password = query.get('password') || '';
    }

    const slashIndex = hostPortRaw.indexOf('/');
    const hostPortPart = slashIndex < 0 ? hostPortRaw : hostPortRaw.slice(0, slashIndex);

    let server = '';
    let portStr = '';
    if (hostPortPart.startsWith('[')) {
      const closeBracket = hostPortPart.indexOf(']');
      if (closeBracket < 0) return null;
      server = hostPortPart.slice(1, closeBracket).trim();
      const afterBracket = hostPortPart.slice(closeBracket + 1).trim();
      if (afterBracket.startsWith(':')) {
        portStr = afterBracket.slice(1).trim();
      } else if (afterBracket) {
        return null;
      }
    } else {
      const colonIdx = hostPortPart.lastIndexOf(':');
      if (colonIdx >= 0) {
        server = hostPortPart.slice(0, colonIdx).trim();
        portStr = hostPortPart.slice(colonIdx + 1).trim();
      } else {
        server = hostPortPart.trim();
      }
    }

    if (!portStr) {
      portStr = (query.get('port') || '').trim();
    }

    if (!server || !/^\d+$/.test(portStr)) return null;
    const port = Number(portStr);
    if (!Number.isInteger(port) || port < 1 || port > 65535) return null;

    const protocolParams: Record<string, unknown> = {};
    const rawTransport = (query.get('transport') || query.get('protocol') || '').trim();
    if (rawTransport) protocolParams.transport = rawTransport;
    for (const [paramKey, irKey] of [
      ['handshake-mode', 'handshakeMode'],
      ['profile', 'profile'],
    ] as const) {
      if (query.has(paramKey)) protocolParams[irKey] = query.get(paramKey);
    }
    if (query.has('multiplexing')) {
      const rawMux = (query.get('multiplexing') || '').trim();
      if (rawMux === 'true') {
        protocolParams.multiplexing = true;
      } else if (rawMux === 'false') {
        protocolParams.multiplexing = false;
      } else if (rawMux) {
        protocolParams.multiplexing = rawMux;
      }
    }
    if (query.has('mtu')) {
      const mtuNum = Number(query.get('mtu'));
      if (Number.isFinite(mtuNum)) protocolParams.mtu = mtuNum;
    }

    return {
      name: extractName(url) || `Mieru-${server}`,
      protocol: 'mierus',
      server,
      port,
      ...(query.has('udp') ? { udp: query.get('udp') === 'true' } : {}),
      ...(Object.keys(auth).length > 0 ? { auth } : {}),
      transport: { type: 'tcp' },
      tls: { enabled: false, security: 'none' },
      ...(Object.keys(protocolParams).length > 0 ? { protocolParams } : {}),
    };
  } catch {
    return null;
  }
}

/**
 * 将 Naive+HTTPS / Naive+QUIC / Naive+HTTP URL 解析为标准 NodeIR
 */
export function parseNaiveUrlToNodeIR(url: string, scheme: 'naive+https' | 'naive+quic' | 'naive+http'): NodeIR | null {
  try {
    const { userInfo, server, port } = parseAuthorityAndHost(url, `${scheme}://`.length);
    if (!server || !Number.isInteger(port) || port < 1 || port > 65535) return null;

    const colonIndex = userInfo.indexOf(':');
    const username = colonIndex === -1 ? safeDecode(userInfo) : safeDecode(userInfo.slice(0, colonIndex));
    const password = colonIndex === -1 ? '' : safeDecode(userInfo.slice(colonIndex + 1));
    const params = parseQueryParams(url);
    const name = extractName(url) || `Naive-${server}`;

    const tls: NodeIRTls = {
      enabled: scheme !== 'naive+http',
      security: scheme !== 'naive+http' ? 'tls' : 'none',
    };
    const sni = params.get('sni') || params.get('peer');
    if (sni) tls.sni = sni;
    if (params.get('allowInsecure') === '1' || params.get('insecure') === '1') {
      tls.skipCertVerify = true;
    }

    const protocolParams: Record<string, unknown> = {};
    if (scheme === 'naive+quic') protocolParams.quic = true;
    const rawPadding = params.get('padding');
    if (rawPadding !== null) {
      protocolParams.padding = rawPadding === 'true' ? true : rawPadding === 'false' ? false : rawPadding;
    }
    const extraHeaders = params.get('extra-headers');
    if (extraHeaders) protocolParams.extraHeaders = extraHeaders;

    return {
      name,
      protocol: scheme,
      server,
      port,
      auth: { username, password },
      transport: { type: scheme === 'naive+quic' ? 'quic' : 'tcp' },
      tls,
      ...(Object.keys(protocolParams).length > 0 ? { protocolParams } : {}),
    };
  } catch {
    return null;
  }
}

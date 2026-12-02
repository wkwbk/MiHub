import type { ClashProxy, NodeIR, NodeIRAuth, NodeIRTls, NodeIRTransport } from '../types.js';
import {
  extractWireguardBareIpPair,
  isValidMihomoClientFingerprint,
  resolveNodeIRWireguardAddresses,
} from './wireguard-utils.js';

function isRecord(value: unknown): value is Record<string, unknown> {
  return Boolean(value && typeof value === 'object' && !Array.isArray(value));
}

interface NodeIRToClashOptions {
  stripMetadata?: boolean;
  stripEchFingerprintConflict?: boolean;
  validateClientFingerprint?: boolean;
}

/**
 * 将标准 NodeIR 导出为严格合法的 Clash / Mihomo 代理对象
 */
export function nodeIRToClashProxy(
  ir: NodeIR | null | undefined,
  options: NodeIRToClashOptions = {},
): ClashProxy | null {
  if (!ir || typeof ir !== 'object') return null;

  const {
    stripMetadata = false,
    stripEchFingerprintConflict = true,
    validateClientFingerprint = true,
  } = options;

  const protocol = String(ir.protocol || '').toLowerCase();
  const clashType =
    protocol === 'mierus'
      ? 'mieru'
      : protocol === 'https'
        ? 'http'
        : protocol.startsWith('naive+')
          ? 'naive'
          : protocol;

  const auth: NodeIRAuth = ir.auth || {};
  const transport: Partial<NodeIRTransport> = ir.transport || {};
  const tls: Partial<NodeIRTls> = ir.tls || {};
  const pp: Record<string, unknown> = ir.protocolParams || {};

  const proxy: ClashProxy = {
    name: ir.name,
    type: clashType,
    server: ir.server,
    port: ir.port,
  };

  if (protocol === 'socks5' && (pp.socksTls || tls.enabled)) {
    proxy.type = 'socks5-tls';
  }

  if (ir.udp !== undefined) proxy.udp = ir.udp;
  if (ir.tfo !== undefined) proxy.tfo = ir.tfo;
  if (ir.dialerProxy) proxy['dialer-proxy'] = ir.dialerProxy;

  // Auth fields
  if (auth.uuid !== undefined) proxy.uuid = auth.uuid;
  if (auth.password !== undefined) proxy.password = auth.password;
  if (protocol === 'hysteria2' && auth.password !== undefined) proxy.auth = auth.password;
  if (auth.username !== undefined) proxy.username = auth.username;
  if (auth.cipher !== undefined) proxy.cipher = auth.cipher;
  if (auth.alterId !== undefined) proxy.alterId = auth.alterId;
  if (auth.psk !== undefined) proxy.psk = auth.psk;
  if (auth.token !== undefined) proxy.token = auth.token;
  if (auth.privateKey !== undefined) proxy['private-key'] = auth.privateKey;
  if (auth.publicKey !== undefined) proxy['public-key'] = auth.publicKey;
  if (protocol === 'wireguard') {
    if (auth.presharedKey !== undefined && auth.presharedKey !== '') {
      proxy['pre-shared-key'] = auth.presharedKey;
    }
  } else if (auth.presharedKey !== undefined) {
    proxy['preshared-key'] = auth.presharedKey;
  }
  if (auth.flow !== undefined) proxy.flow = auth.flow;
  if (auth.encryption !== undefined) proxy.encryption = auth.encryption;

  // Transport fields
  const network = transport.type && transport.type !== 'tcp' && transport.type !== 'udp' ? transport.type : '';
  if (network) {
    proxy.network = network;
    if (network === 'ws') {
      const wsOpts: Record<string, unknown> = {};
      if (transport.path !== undefined) wsOpts.path = transport.path;
      const headers = transport.headers ? { ...transport.headers } : {};
      if (transport.host && !headers.Host) headers.Host = String(transport.host);
      if (Object.keys(headers).length > 0) wsOpts.headers = headers;
      if (Object.keys(wsOpts).length > 0) proxy['ws-opts'] = wsOpts;
    } else if (network === 'grpc') {
      const grpcOpts: Record<string, unknown> = {};
      if (transport.serviceName) grpcOpts['grpc-service-name'] = transport.serviceName;
      if (transport.mode) grpcOpts['grpc-mode'] = transport.mode;
      if (Object.keys(grpcOpts).length > 0) proxy['grpc-opts'] = grpcOpts;
    } else if (network === 'h2' || network === 'http') {
      const opts: Record<string, unknown> = {};
      if (transport.path !== undefined) opts.path = transport.path;
      if (transport.host !== undefined) opts.host = transport.host;
      if (transport.headers) opts.headers = { ...transport.headers };
      proxy[`${network}-opts`] = opts;
    } else if (network === 'quic') {
      const quicOpts: Record<string, unknown> = {};
      if (transport.headerType) quicOpts.header = { type: transport.headerType };
      if (transport.quicSecurity) quicOpts.security = transport.quicSecurity;
      if (transport.quicKey) quicOpts.key = transport.quicKey;
      if (Object.keys(quicOpts).length > 0) proxy['quic-opts'] = quicOpts;
    } else if (network === 'httpupgrade') {
      const opts: Record<string, unknown> = {};
      if (transport.path !== undefined) opts.path = transport.path;
      if (transport.host !== undefined) opts.host = transport.host;
      if (Object.keys(opts).length > 0) proxy['httpupgrade-opts'] = opts;
    } else if (network === 'xhttp') {
      const xhttpOpts: Record<string, unknown> = transport.xhttpOpts ? { ...transport.xhttpOpts } : {};
      if (transport.path !== undefined && xhttpOpts.path === undefined) xhttpOpts.path = transport.path;
      if (transport.host !== undefined && xhttpOpts.host === undefined) xhttpOpts.host = transport.host;
      if (transport.mode !== undefined && xhttpOpts.mode === undefined) xhttpOpts.mode = transport.mode;
      if (transport.headers && !xhttpOpts.headers) xhttpOpts.headers = { ...transport.headers };
      if (
        validateClientFingerprint &&
        isRecord(xhttpOpts['download-settings']) &&
        xhttpOpts['download-settings']['client-fingerprint'] !== undefined &&
        !isValidMihomoClientFingerprint(xhttpOpts['download-settings']['client-fingerprint'])
      ) {
        const nextDs = { ...xhttpOpts['download-settings'] };
        delete nextDs['client-fingerprint'];
        xhttpOpts['download-settings'] = nextDs;
      }
      if (Object.keys(xhttpOpts).length > 0) proxy['xhttp-opts'] = xhttpOpts;
    }
  }

  // TLS / Reality / ECH fields
  const setExplicitTls =
    protocol === 'vmess' ||
    protocol === 'vless' ||
    protocol === 'ss' ||
    protocol === 'https' ||
    protocol === 'socks5' ||
    tls.security === 'reality';
  if (tls.enabled && setExplicitTls) {
    proxy.tls = true;
  }
  if (tls.sni !== undefined) {
    proxy.servername = tls.sni;
    proxy.sni = tls.sni;
  }
  if (Array.isArray(tls.alpn) && tls.alpn.length > 0) proxy.alpn = [...tls.alpn];
  if (tls.skipCertVerify !== undefined) proxy['skip-cert-verify'] = tls.skipCertVerify;

  const hasEchConflict = Boolean(stripEchFingerprintConflict && tls.ech?.enabled);
  if (
    !hasEchConflict &&
    tls.clientFingerprint &&
    (!validateClientFingerprint || isValidMihomoClientFingerprint(tls.clientFingerprint))
  ) {
    proxy['client-fingerprint'] = tls.clientFingerprint;
  }

  if (tls.fingerprint && protocol === 'hysteria2') proxy.fingerprint = tls.fingerprint;
  if (tls.pinnedPeerCertSha256) proxy.pinnedPeerCertSha256 = tls.pinnedPeerCertSha256;
  if (tls.disableSni !== undefined) proxy['disable-sni'] = tls.disableSni;

  if (tls.reality) {
    const realityOpts: Record<string, unknown> = {};
    if (tls.reality.publicKey) realityOpts['public-key'] = tls.reality.publicKey;
    if (tls.reality.shortId) realityOpts['short-id'] = tls.reality.shortId;
    if (tls.reality.spiderX) realityOpts['spider-x'] = tls.reality.spiderX;
    if (tls.reality.supportX25519mlkem768 !== undefined) {
      realityOpts['support-x25519mlkem768'] = tls.reality.supportX25519mlkem768;
    }
    if (tls.reality.mldsa65Verify) realityOpts['mldsa65-verify'] = tls.reality.mldsa65Verify;
    if (Object.keys(realityOpts).length > 0) proxy['reality-opts'] = realityOpts;
  }

  if (tls.ech) {
    const echOpts: Record<string, unknown> = {};
    if (tls.ech.enabled !== undefined) echOpts.enable = tls.ech.enabled;
    if (tls.ech.config) echOpts.config = tls.ech.config;
    if (tls.ech.queryServerName) echOpts['query-server-name'] = tls.ech.queryServerName;
    if (Object.keys(echOpts).length > 0) proxy['ech-opts'] = echOpts;
  }

  // Protocol-specific fields
  switch (protocol) {
    case 'ss':
      if (pp.plugin) proxy.plugin = pp.plugin;
      if (isRecord(pp.pluginOpts)) proxy['plugin-opts'] = { ...pp.pluginOpts };
      break;
    case 'ssr':
      if (pp.ssrProtocol) proxy.protocol = pp.ssrProtocol;
      if (pp.obfs) proxy.obfs = pp.obfs;
      if (pp.obfsParam !== undefined) proxy['obfs-param'] = pp.obfsParam;
      if (pp.protocolParam !== undefined) proxy['protocol-param'] = pp.protocolParam;
      if (pp.group !== undefined) proxy.group = pp.group;
      if (pp.udpport !== undefined) proxy.udpport = pp.udpport;
      break;
    case 'hysteria2':
    case 'hysteria':
      if (pp.obfs) proxy.obfs = pp.obfs;
      if (pp.obfsPassword !== undefined) proxy['obfs-password'] = pp.obfsPassword;
      if (pp.ports !== undefined) proxy.ports = pp.ports;
      if (pp.hopInterval !== undefined) proxy['hop-interval'] = pp.hopInterval;
      if (pp.up !== undefined) proxy.up = pp.up;
      if (pp.down !== undefined) proxy.down = pp.down;
      if (pp.fastOpen !== undefined) proxy['fast-open'] = pp.fastOpen;
      if (pp.handshakeTimeout !== undefined) proxy['handshake-timeout'] = pp.handshakeTimeout;
      if (isRecord(pp.realmOpts)) proxy['realm-opts'] = { ...pp.realmOpts };
      if (protocol === 'hysteria' && pp.hyProtocol) proxy.protocol = pp.hyProtocol;
      break;
    case 'tuic':
      if (pp.congestionController) proxy['congestion-controller'] = pp.congestionController;
      if (pp.udpRelayMode) proxy['udp-relay-mode'] = pp.udpRelayMode;
      if (pp.udpOverStream !== undefined) proxy['udp-over-stream'] = pp.udpOverStream;
      if (pp.zeroRttHandshake !== undefined) {
        proxy['zero-rtt-handshake'] = pp.zeroRttHandshake;
        proxy['reduce-rtt'] = pp.zeroRttHandshake;
      }
      if (pp.heartbeat !== undefined) proxy.heartbeat = pp.heartbeat;
      if (pp.heartbeatInterval !== undefined) proxy['heartbeat-interval'] = pp.heartbeatInterval;
      if (pp.requestTimeout !== undefined) proxy['request-timeout'] = pp.requestTimeout;
      if (pp.cwnd !== undefined) proxy.cwnd = pp.cwnd;
      if (pp.bbrProfile) proxy['bbr-profile'] = pp.bbrProfile;
      if (pp.maxUdpRelayPacketSize !== undefined) proxy['max-udp-relay-packet-size'] = pp.maxUdpRelayPacketSize;
      if (pp.maxOpenStreams !== undefined) proxy['max-open-streams'] = pp.maxOpenStreams;
      if (pp.fastOpen !== undefined) proxy['fast-open'] = pp.fastOpen;
      break;
    case 'snell':
      if (pp.version !== undefined) proxy.version = pp.version;
      if (pp.reuse !== undefined) proxy.reuse = pp.reuse;
      if (isRecord(pp.obfsOpts)) proxy['obfs-opts'] = { ...pp.obfsOpts };
      if (pp.ecn !== undefined) proxy.ecn = pp.ecn;
      break;
    case 'anytls':
      if (pp.padding !== undefined) proxy.padding = pp.padding;
      break;
    case 'naive+https':
    case 'naive+quic':
    case 'naive+http':
      if (pp.padding !== undefined) proxy.padding = pp.padding;
      if (pp.extraHeaders) proxy['extra-headers'] = pp.extraHeaders;
      if (protocol === 'naive+quic' || pp.quic) proxy.quic = true;
      if (protocol === 'naive+http') proxy.scheme = 'naive+http';
      break;
    case 'wireguard': {
      // Mihomo WireGuardOption 强制要求 ip / ipv6 为单个不带 CIDR 的 IP 字符串
      const addresses = resolveNodeIRWireguardAddresses(pp);
      const { ipv4, ipv6 } = extractWireguardBareIpPair(addresses);
      if (ipv4) proxy.ip = ipv4;
      if (ipv6) proxy.ipv6 = ipv6;
      if (pp.allowedIps) proxy['allowed-ips'] = pp.allowedIps;
      if (pp.reserved !== undefined) proxy.reserved = pp.reserved;
      if (pp.mtu !== undefined) proxy.mtu = pp.mtu;
      if (pp.dns) proxy.dns = pp.dns;
      if (pp.persistentKeepalive !== undefined) proxy['persistent-keepalive'] = pp.persistentKeepalive;
      if (pp.remoteDnsResolve !== undefined) proxy['remote-dns-resolve'] = pp.remoteDnsResolve;
      break;
    }
    case 'mierus':
      if (pp.transport) proxy.transport = pp.transport;
      if (pp.multiplexing !== undefined) proxy.multiplexing = pp.multiplexing;
      if (pp.handshakeMode) proxy['handshake-mode'] = pp.handshakeMode;
      if (pp.mtu !== undefined) proxy.mtu = pp.mtu;
      if (pp.profile) proxy.profile = pp.profile;
      break;
  }

  if (!stripMetadata && ir.metadata) {
    proxy.metadata = { ...ir.metadata };
  }

  return proxy;
}

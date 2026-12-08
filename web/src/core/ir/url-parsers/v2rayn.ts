/**
 * v2rayN 专有分享格式 (v2rayn://) 直接解析为标准 NodeIR
 */
import type {
  NodeIR,
  NodeIRAuth,
  NodeIRProtocol,
  NodeIRTls,
  NodeIRTransport,
  NodeIRTransportType,
} from '../../types.js';
import { decodeV2raynNodeUrl } from '../../protocols/v2rayn-utils.js';

const V2RAYN_PROTOCOL_ALIAS: Record<string, NodeIRProtocol> = {
  hy2: 'hysteria2',
  hy: 'hysteria2',
  hysteria: 'hysteria2',
  hysteria2: 'hysteria2',
  tuic: 'tuic',
  trojan: 'trojan',
  vless: 'vless',
  anytls: 'anytls',
  ss: 'ss',
  shadowsocks: 'ss',
};

export function parseV2raynUrlToNodeIR(url: string): NodeIR | null {
  const decoded = decodeV2raynNodeUrl(url);
  if (!decoded) return null;

  const { protocol: rawProtocol, config } = decoded;
  const protocol = V2RAYN_PROTOCOL_ALIAS[String(config.Protocol || config.protocol || rawProtocol || '').toLowerCase()];
  if (!protocol) return null;

  const server = String(config.Address || config.address || config.Server || config.server || '').trim();
  const port = Number(config.Port || config.port);
  if (!server || !Number.isInteger(port) || port < 1 || port > 65535) return null;

  const name = String(config.Remarks || config.remarks || config.Name || '').trim() || `${protocol}-${server}`;
  const shouldSkipCertVerify =
    config.AllowInsecure === true ||
    config.AllowInsecure === 'true' ||
    config.AllowInsecure === 1 ||
    config.AllowInsecure === '1' ||
    Boolean(config.Cert || config.cert);

  const rawNetwork = String(config.Network || config.network || '').toLowerCase();
  const network = rawNetwork === 'raw' ? 'tcp' : rawNetwork;
  const streamSecurity = String(config.StreamSecurity || config.streamSecurity || '').toLowerCase();
  const tlsEnabled = streamSecurity === 'tls' || streamSecurity === 'reality';

  const auth: NodeIRAuth = {};
  const transport: NodeIRTransport = { type: 'tcp' };
  const tls: NodeIRTls = {
    enabled: false,
    security: 'none',
  };
  const protocolParams: Record<string, unknown> = {};
  let udp: boolean | undefined;

  switch (protocol) {
    case 'hysteria2': {
      const password = String(config.Password || config.password || config.Auth || config.auth || '');
      if (!password) return null;
      auth.password = password;
      tls.enabled = true;
      tls.security = 'tls';
      const extra =
        config.ProtoExtraObj && typeof config.ProtoExtraObj === 'object' && !Array.isArray(config.ProtoExtraObj)
          ? (config.ProtoExtraObj as Record<string, unknown>)
          : {};
      const upMbps = config.UpMbps ?? extra.UpMbps ?? config.upMbps;
      const downMbps = config.DownMbps ?? extra.DownMbps ?? config.downMbps;
      if (upMbps) protocolParams.up = `${upMbps} Mbps`;
      if (downMbps) protocolParams.down = `${downMbps} Mbps`;
      break;
    }
    case 'tuic': {
      auth.uuid = String(config.Username || config.Id || config.id || config.UUID || '');
      auth.password = String(config.Password || config.password || '');
      udp = true;
      tls.enabled = true;
      tls.security = 'tls';
      if (config.Alpn) {
        tls.alpn = String(config.Alpn)
          .split(',')
          .map((item) => item.trim())
          .filter(Boolean);
      }
      const tuicExtra =
        config.ProtoExtraObj && typeof config.ProtoExtraObj === 'object' && !Array.isArray(config.ProtoExtraObj)
          ? (config.ProtoExtraObj as Record<string, unknown>)
          : {};
      const congestion = tuicExtra.CongestionControl || config.CongestionControl || config.congestionControl;
      if (congestion) protocolParams.congestionController = String(congestion);
      break;
    }
    case 'trojan': {
      auth.password = String(config.Password || config.password || config.Id || '');
      tls.enabled = true;
      tls.security = 'tls';
      break;
    }
    case 'vless': {
      const uuid = String(config.Id || config.id || config.UUID || config.Password || '');
      if (!uuid) return null;
      auth.uuid = uuid;
      if (config.Flow || config.flow) auth.flow = String(config.Flow || config.flow);
      if (network && network !== 'tcp') {
        transport.type = network as NodeIRTransportType;
        if (network === 'ws') {
          if (config.Path || config.path) transport.path = String(config.Path || config.path);
          const host = config.RequestHost || config.Host || config.host;
          if (host) {
            transport.host = String(host);
            transport.headers = { Host: String(host) };
          }
        } else if (network === 'grpc') {
          if (config.Path || config.path) transport.serviceName = String(config.Path || config.path);
        }
      }
      if (streamSecurity === 'reality') {
        tls.enabled = true;
        tls.security = 'reality';
        const reality: { publicKey?: string; shortId?: string } = {};
        if (config.PublicKey) reality.publicKey = String(config.PublicKey);
        if (config.ShortId) reality.shortId = String(config.ShortId);
        if (Object.keys(reality).length > 0) tls.reality = reality;
      } else if (tlsEnabled) {
        tls.enabled = true;
        tls.security = 'tls';
      }
      break;
    }
    case 'anytls': {
      auth.password = String(config.Password || config.password || '');
      udp = true;
      tls.enabled = true;
      tls.security = 'tls';
      break;
    }
    case 'ss': {
      const cipher = String(config.Method || config.method || '');
      const password = String(config.Password || config.password || '');
      if (!cipher || !password) return null;
      auth.cipher = cipher;
      auth.password = password;
      udp = true;
      break;
    }
    default:
      return null;
  }

  const sni = config.Sni || config.sni || config.ServerName;
  if (sni) tls.sni = String(sni);
  const fingerprint = config.Fingerprint || config.fingerprint;
  if (fingerprint) tls.clientFingerprint = String(fingerprint);
  if (shouldSkipCertVerify) tls.skipCertVerify = true;

  return {
    name,
    protocol,
    server,
    port,
    ...(udp !== undefined ? { udp } : {}),
    auth,
    transport,
    tls,
    ...(Object.keys(protocolParams).length > 0 ? { protocolParams } : {}),
  };
}

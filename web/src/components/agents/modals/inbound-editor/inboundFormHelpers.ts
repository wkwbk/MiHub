import { BYTES_PER_GB, fromDatetimeLocal, splitCommaList } from '../../constants.js';
import type {
  CertInfo,
  CoreProtocolCapability,
  FallbackSpec,
  ProtocolName,
  ProxyAccount,
  SockoptSettings,
  StreamSettings,
  WireguardPeerSpec,
} from '../../types.js';
import { serializeProtocolFields } from './protocolRegistry.js';

export const NONE_SENTINEL = '__none__';
export const MANUAL_CERT_SENTINEL = '__manual__';
export const AUTO_TLS_SENTINEL = '__auto__';
export const DEFAULT_RELAY_SENTINEL = '__default__';

export const SS_NETWORK_OPTIONS = [
  { value: 'tcp,udp', label: 'TCP + UDP' },
  { value: 'tcp', label: 'ssNetTcpOnly' },
  { value: 'udp', label: 'ssNetUdpOnly' },
] as const;

export const MIXED_AUTH_OPTIONS = [
  { value: 'noauth', label: 'mixedNoAuth' },
  { value: 'password', label: 'mixedPassword' },
] as const;

export function getCertCandidateDomains(cert: Pick<CertInfo, 'domain' | 'dnsNames'>): string[] {
  const seen = new Set<string>();
  const out: string[] = [];
  for (const raw of [cert.domain, ...(cert.dnsNames || [])]) {
    const trimmed = String(raw || '').trim();
    if (!trimmed) continue;
    const lower = trimmed.toLowerCase();
    if (seen.has(lower)) continue;
    seen.add(lower);
    out.push(trimmed);
  }
  return out;
}

export function certMatchesDomain(certDomain: string, sni: string): boolean {
  const cd = certDomain.trim().toLowerCase();
  const target = sni.trim().toLowerCase();
  if (!cd || !target) return false;
  if (cd === target) return true;
  if (cd.startsWith('*.')) {
    const suffix = cd.slice(1); // ".example.com"
    if (target.endsWith(suffix)) {
      const sub = target.slice(0, target.length - suffix.length);
      return Boolean(sub) && !sub.includes('.');
    }
  }
  return false;
}

export function certMatchesAnyName(cert: Pick<CertInfo, 'domain' | 'dnsNames'>, sni: string): boolean {
  return getCertCandidateDomains(cert).some((candidate) => certMatchesDomain(candidate, sni));
}

export function defaultSockopt(): SockoptSettings {
  return {
    enabled: false,
    mark: 0,
    tcpFastOpen: false,
    tproxy: 'off',
    acceptProxyProtocol: false,
    tcpKeepAliveInterval: 0,
    tcpKeepAliveIdle: 0,
    tcpUserTimeout: 0,
    tcpMaxSeg: 0,
    tcpcongestion: '',
    v6Only: false,
    penetrate: false,
    trustedXForwardedFor: [],
  };
}

export function serializeHeaderMap(headers?: Record<string, string>): string {
  if (!headers) return '';
  return Object.entries(headers)
    .map(([k, v]) => `${k}: ${v}`)
    .join('\n');
}

export function parseHeaderMap(raw: string): Record<string, string> | undefined {
  const out: Record<string, string> = {};
  for (const line of raw.split(/\r?\n/)) {
    const trimmed = line.trim();
    if (!trimmed) continue;
    const colon = trimmed.indexOf(':');
    if (colon <= 0) continue;
    const key = trimmed.slice(0, colon).trim();
    const val = trimmed.slice(colon + 1).trim();
    if (key) out[key] = val;
  }
  return Object.keys(out).length > 0 ? out : undefined;
}

export function createDefaultInboundFormState() {
  return {
    workerId: '',
    core: 'xray' as string,
    managedCertDomain: '',
    tag: '',
    remark: '',
    tagsText: '',
    protocol: 'vless' as ProtocolName,
    port: 24443,
    listen: '0.0.0.0',
    shareHost: '',
    sharePort: 0,
    enabled: true,
    sniMux: false,
    totalGBInput: 0,
    expiryLocal: '',
    trafficReset: 'never' as string,
    method: '2022-blake3-aes-128-gcm',
    password: '',
    ssNetwork: 'tcp,udp',
    ivCheck: false,
    decryption: 'none',
    encryption: 'none',
    testseedText: '',
    fallbacks: [] as FallbackSpec[],
    wgSecretKey: '',
    wgPublicKey: '',
    wgMtu: 1420,
    wgSubnetIp: '10.0.0.0',
    wgSubnetCidr: 24,
    wgDns: '1.1.1.1, 1.0.0.1',
    wgNoKernelTun: false,
    wgPeers: [] as WireguardPeerSpec[],
    mixedAuth: 'noauth',
    mixedUdp: false,
    mixedIp: '127.0.0.1',
    mixedAccounts: [] as ProxyAccount[],
    httpAllowTransparent: false,
    httpAccounts: [] as ProxyAccount[],
    tunnelAddress: '',
    tunnelPort: 443,
    tunnelNetwork: 'tcp,udp',
    tunnelFollowRedirect: false,
    sniffingEnabled: true,
    sniffDestOverride: ['http', 'tls', 'quic', 'fakedns'] as string[],
    sniffMetadataOnly: false,
    sniffRouteOnly: false,
    sniffDomainsExcluded: '',
    network: 'tcp' as 'tcp' | 'kcp' | 'ws' | 'grpc' | 'xhttp' | 'httpupgrade' | 'xdrive' | 'udp',
    security: 'reality' as 'none' | 'tls' | 'reality',
    tcpAcceptProxyProtocol: false,
    tcpHttpHeader: false,
    tcpHttpPath: '/',
    tcpHttpHost: '',
    kcpMtu: 1350,
    kcpTti: 50,
    kcpUplinkCapacity: 5,
    kcpDownlinkCapacity: 20,
    kcpCongestion: false,
    kcpReadBufferSize: 2,
    kcpWriteBufferSize: 2,
    kcpHeaderType: 'none',
    kcpSeed: '',
    wsPath: '/',
    wsHost: '',
    wsAcceptProxyProtocol: false,
    wsHeartbeatPeriod: 0,
    wsHeadersText: '',
    grpcServiceName: 'grpc',
    grpcAuthority: '',
    grpcMultiMode: false,
    grpcIdleTimeout: 0,
    grpcHealthCheckTimeout: 0,
    xhttpPath: '/',
    xhttpHost: '',
    xhttpMode: 'auto' as 'auto' | 'packet-up' | 'stream-up' | 'stream-one',
    xhttpScMaxEachPostBytes: '',
    xhttpScMaxBufferedPosts: 0,
    xhttpScMinPostsIntervalMs: '',
    xhttpPaddingBytes: '',
    xhttpNoGrpcHeader: false,
    xhttpHeadersText: '',
    httpupgradePath: '/',
    httpupgradeHost: '',
    httpupgradeAcceptProxyProtocol: false,
    httpupgradeHeadersText: '',
    xdriveService: 's3' as string,
    xdriveRemoteFolder: '',
    xdriveSecrets: '',
    xdriveS3Endpoint: '',
    xdriveS3Region: 'auto',
    xdriveS3Bucket: '',
    xdriveS3PathStyle: true,
    xdriveExtra: '',
    rawStreamPatchText: '',
    tlsServerName: '',
    tlsAlpn: 'h2,http/1.1',
    tlsFingerprint: 'chrome',
    tlsCertMode: 'file' as 'file' | 'content',
    tlsCertFile: '',
    tlsKeyFile: '',
    tlsCertPem: '',
    tlsKeyPem: '',
    tlsAllowInsecure: true,
    tlsMinVersion: '',
    tlsMaxVersion: '',
    tlsCipherSuites: '',
    tlsRejectUnknownSni: false,
    tlsOcspStapling: 0,
    tlsEchServerKeys: '',
    tlsEchConfigList: '',
    realityShow: false,
    realityXver: 0,
    realityDest: 'www.microsoft.com:443',
    realityServerNames: 'www.microsoft.com',
    realityPrivateKey: '',
    realityPublicKey: '',
    realityShortIds: '',
    realityFingerprint: 'chrome',
    realitySpiderX: '/',
    realityMaxTimeDiff: 0,
    realityMinClientVer: '',
    realityMaxClientVer: '',
    realityMldsa65Seed: '',
    realityMldsa65Verify: '',
    sockopt: defaultSockopt(),
    hy2UpMbps: 0,
    hy2DownMbps: 0,
    hy2ObfsType: '' as '' | 'salamander',
    hy2ObfsPassword: '',
    hy2IgnoreClientBandwidth: false,
    hy2PortHopping: '',
    tuicCongestionControl: 'bbr' as 'bbr' | 'cubic' | 'new_reno',
    tuicZeroRttHandshake: false,
    protocolSettings: {} as Record<string, unknown>,
    relayTargetWorkerId: '',
  };
}

export type InboundEditorFormState = ReturnType<typeof createDefaultInboundFormState>;

export function buildInboundPayload(
  form: InboundEditorFormState,
  cap: CoreProtocolCapability,
): Record<string, unknown> {
  const effectiveNetwork = (
    cap.canTransport ? form.network : cap.defaultNetwork || 'tcp'
  ) as StreamSettings['network'];
  const effectiveSecurity = (cap.canSecurity ? form.security : 'none') as StreamSettings['security'];

  const streamSettings: StreamSettings = {
    network: effectiveNetwork,
    security: effectiveSecurity,
  };

  if (cap.canTransport) {
    if (effectiveNetwork === 'tcp' && (form.tcpAcceptProxyProtocol || form.tcpHttpHeader)) {
      streamSettings.tcpSettings = {
        acceptProxyProtocol: form.tcpAcceptProxyProtocol,
        headerType: form.tcpHttpHeader ? 'http' : 'none',
        httpPath: form.tcpHttpHeader ? splitCommaList(form.tcpHttpPath) : undefined,
        httpHost: form.tcpHttpHeader ? splitCommaList(form.tcpHttpHost) : undefined,
      };
    } else if (effectiveNetwork === 'kcp') {
      streamSettings.kcpSettings = {
        mtu: Number(form.kcpMtu) || 1350,
        tti: Number(form.kcpTti) || 50,
        uplinkCapacity: Number(form.kcpUplinkCapacity) || 0,
        downlinkCapacity: Number(form.kcpDownlinkCapacity) || 0,
        congestion: form.kcpCongestion,
        readBufferSize: Number(form.kcpReadBufferSize) || 2,
        writeBufferSize: Number(form.kcpWriteBufferSize) || 2,
        headerType: form.kcpHeaderType || 'none',
        seed: form.kcpSeed.trim(),
      };
    } else if (effectiveNetwork === 'ws') {
      streamSettings.wsSettings = {
        path: form.wsPath.trim() || '/',
        host: form.wsHost.trim(),
        acceptProxyProtocol: form.wsAcceptProxyProtocol,
        heartbeatPeriod: Number(form.wsHeartbeatPeriod) || 0,
        headers: parseHeaderMap(form.wsHeadersText),
      };
    } else if (effectiveNetwork === 'grpc') {
      streamSettings.grpcSettings = {
        serviceName: form.grpcServiceName.trim() || 'grpc',
        authority: form.grpcAuthority.trim(),
        multiMode: form.grpcMultiMode,
        idleTimeout: Number(form.grpcIdleTimeout) || 0,
        healthCheckTimeout: Number(form.grpcHealthCheckTimeout) || 0,
      };
    } else if (effectiveNetwork === 'xhttp') {
      streamSettings.xhttpSettings = {
        path: form.xhttpPath.trim() || '/',
        host: form.xhttpHost.trim(),
        mode: form.xhttpMode,
        scMaxEachPostBytes: form.xhttpScMaxEachPostBytes.trim() || undefined,
        scMaxBufferedPosts: Number(form.xhttpScMaxBufferedPosts) || undefined,
        scMinPostsIntervalMs: form.xhttpScMinPostsIntervalMs.trim() || undefined,
        xPaddingBytes: form.xhttpPaddingBytes.trim() || undefined,
        noGRPCHeader: form.xhttpNoGrpcHeader || undefined,
        headers: parseHeaderMap(form.xhttpHeadersText),
      };
    } else if (effectiveNetwork === 'httpupgrade') {
      streamSettings.httpupgradeSettings = {
        path: form.httpupgradePath.trim() || '/',
        host: form.httpupgradeHost.trim(),
        acceptProxyProtocol: form.httpupgradeAcceptProxyProtocol,
        headers: parseHeaderMap(form.httpupgradeHeadersText),
      };
    } else if (effectiveNetwork === 'xdrive') {
      const secrets = splitCommaList(form.xdriveSecrets);
      streamSettings.xdriveSettings = {
        service: form.xdriveService || 's3',
        remoteFolder: form.xdriveRemoteFolder.trim() || undefined,
        secrets: secrets.length > 0 ? secrets : undefined,
        s3:
          form.xdriveService === 's3'
            ? {
                endpoint: form.xdriveS3Endpoint.trim() || undefined,
                region: form.xdriveS3Region.trim() || undefined,
                bucket: form.xdriveS3Bucket.trim() || undefined,
                pathStyle: form.xdriveS3PathStyle,
              }
            : undefined,
        extra: form.xdriveExtra.trim() || undefined,
      };
    }
  }

  if (cap.canSecurity) {
    if (effectiveSecurity === 'tls') {
      streamSettings.tlsSettings = {
        serverName: form.tlsServerName.trim(),
        alpn: splitCommaList(form.tlsAlpn),
        certFile: form.tlsCertMode === 'file' ? form.tlsCertFile.trim() : '',
        keyFile: form.tlsCertMode === 'file' ? form.tlsKeyFile.trim() : '',
        certPem: form.tlsCertMode === 'content' ? form.tlsCertPem.trim() : undefined,
        keyPem: form.tlsCertMode === 'content' ? form.tlsKeyPem.trim() : undefined,
        fingerprint: form.tlsFingerprint || undefined,
        allowInsecure: form.tlsAllowInsecure,
        minVersion: form.tlsMinVersion || undefined,
        maxVersion: form.tlsMaxVersion || undefined,
        cipherSuites: form.tlsCipherSuites.trim() || undefined,
        rejectUnknownSni: form.tlsRejectUnknownSni || undefined,
        ocspStapling: Number(form.tlsOcspStapling) || undefined,
        echServerKeys: form.tlsEchServerKeys.trim() || undefined,
        echConfigList: form.tlsEchConfigList.trim() || undefined,
      };
    } else if (effectiveSecurity === 'reality') {
      streamSettings.realitySettings = {
        show: form.realityShow || undefined,
        dest: form.realityDest.trim(),
        xver: Number(form.realityXver) || 0,
        serverNames: splitCommaList(form.realityServerNames),
        privateKey: form.realityPrivateKey.trim(),
        publicKey: form.realityPublicKey.trim(),
        shortIds: splitCommaList(form.realityShortIds),
        fingerprint: form.realityFingerprint || 'chrome',
        spiderX: form.realitySpiderX.trim(),
        maxTimediff: Number(form.realityMaxTimeDiff) || undefined,
        minClientVer: form.realityMinClientVer.trim() || undefined,
        maxClientVer: form.realityMaxClientVer.trim() || undefined,
        mldsa65Seed: form.realityMldsa65Seed.trim() || undefined,
        mldsa65Verify: form.realityMldsa65Verify.trim() || undefined,
      };
    }
  }

  if (cap.canSockopt && form.sockopt.enabled) {
    streamSettings.sockopt = { ...form.sockopt };
  }

  const rawPatchTrimmed = form.rawStreamPatchText.trim();
  if (rawPatchTrimmed) {
    try {
      const parsed = JSON.parse(rawPatchTrimmed);
      if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
        streamSettings.rawStreamPatch = parsed as Record<string, unknown>;
      }
    } catch {
      // Validated on submitInbound
    }
  }

  const protocolFields = serializeProtocolFields(form, cap);
  const serializedProtoSettings =
    cap.fields && cap.fields.length > 0 && Object.keys(form.protocolSettings).length > 0
      ? { protocolSettings: { ...form.protocolSettings } }
      : {};

  return {
    workerId: form.workerId,
    core: form.core,
    tag: form.tag.trim() || undefined,
    remark: form.remark.trim(),
    tags: splitCommaList(form.tagsText),
    protocol: form.protocol,
    port: Number(form.port),
    listen: form.listen.trim() || '0.0.0.0',
    shareHost: form.shareHost.trim(),
    sharePort: Number(form.sharePort) > 0 ? Number(form.sharePort) : 0,
    enabled: form.enabled,
    sniMux: Boolean(cap.supportsSniMux && form.sniMux),
    totalGB: form.totalGBInput > 0 ? Math.round(form.totalGBInput * BYTES_PER_GB) : 0,
    expiryTime: fromDatetimeLocal(form.expiryLocal),
    trafficReset: form.trafficReset || 'never',
    ...(form.managedCertDomain.trim() && form.tlsCertMode === 'file' && effectiveSecurity === 'tls'
      ? { managedCertDomain: form.managedCertDomain.trim() }
      : {}),
    ...protocolFields,
    ...serializedProtoSettings,
    streamSettings,
    sniffing: {
      enabled: cap.canSniffing ? form.sniffingEnabled : false,
      destOverride: form.sniffDestOverride.length > 0 ? form.sniffDestOverride : ['http', 'tls', 'quic', 'fakedns'],
      metadataOnly: form.sniffMetadataOnly || undefined,
      routeOnly: form.sniffRouteOnly || undefined,
      domainsExcluded: splitCommaList(form.sniffDomainsExcluded),
    },
    relayTargetWorkerId: form.relayTargetWorkerId || '',
  };
}

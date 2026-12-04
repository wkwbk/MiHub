import { computed, nextTick, reactive, ref, watch } from 'vue';
import { useI18n } from '@/i18n/index.js';
import {
  fetchAgentXrayUuid,
  generateAgentRealityKeypair,
  generateAgentWireguardKeypair,
  issueAgentWorkerCert,
  saveAgentInbound,
  scanAgentRealityTargets,
} from '@/lib/agent-api.js';
import {
  BYTES_PER_GB,
  PROTOCOL_CAPABILITIES,
  SECURITY_OPTIONS,
  formatPublicHost,
  fromDatetimeLocal,
  splitCommaList,
  toDatetimeLocal,
} from '../../constants.js';
import type {
  FallbackSpec,
  InboundModalTab,
  InboundSpec,
  ProtocolName,
  ProxyAccount,
  RealityScanResult,
  SockoptSettings,
  StreamSettings,
  WireguardPeerSpec,
  WorkerInfo,
} from '../../types.js';

export const NONE_SENTINEL = '__none__';
export const MANUAL_CERT_SENTINEL = '__manual__';
export const AUTO_TLS_SENTINEL = '__auto__';
export const DEFAULT_RELAY_SENTINEL = '__default__';

export const PRESET_OPTIONS = [
  { value: '', label: 'presetPlaceholder' },
  { value: 'reality-vision', label: 'VLESS + REALITY' },
  { value: 'xhttp-reality', label: 'VLESS + XHTTP + REALITY' },
  { value: 'ws-tls-cf', label: 'VLESS + WS + TLS (CDN)' },
  { value: 'httpupgrade-tls-cf', label: 'VLESS + HTTPUpgrade + TLS' },
  { value: 'hysteria2', label: 'Hysteria2 (sing-box)' },
  { value: 'tuic', label: 'TUIC v5 (sing-box)' },
  { value: 'anytls', label: 'AnyTLS (sing-box)' },
] as const;

export const SS_NETWORK_OPTIONS = [
  { value: 'tcp,udp', label: 'TCP + UDP' },
  { value: 'tcp', label: 'ssNetTcpOnly' },
  { value: 'udp', label: 'ssNetUdpOnly' },
] as const;

export const MIXED_AUTH_OPTIONS = [
  { value: 'noauth', label: 'mixedNoAuth' },
  { value: 'password', label: 'mixedPassword' },
] as const;

export type InboundPresetName =
  | 'reality-vision'
  | 'xhttp-reality'
  | 'ws-tls-cf'
  | 'httpupgrade-tls-cf'
  | 'hysteria2'
  | 'tuic'
  | 'anytls';

export interface InboundEditorProps {
  show: boolean;
  editingInbound: InboundSpec | null;
  cloningInbound?: InboundSpec | null;
  workers: WorkerInfo[];
  defaultWorkerId: string;
  inboundsCount: number;
  hideIp?: boolean;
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
    tag: '',
    remark: '',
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
    network: 'tcp' as 'tcp' | 'kcp' | 'ws' | 'grpc' | 'xhttp' | 'httpupgrade' | 'udp',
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
    relayTargetWorkerId: '',
  };
}

export type InboundEditorFormState = ReturnType<typeof createDefaultInboundFormState>;

export interface InboundEditorCallbacks {
  onClose: () => void;
  onSaved: (inboundId: string | undefined, message: string) => void;
  onRefreshWorkers: () => void;
  onFlash: (message: string, isError?: boolean) => void;
}

export function useInboundEditorForm(props: InboundEditorProps, callbacks: InboundEditorCallbacks) {
  const { t } = useI18n();
  const activeModalTab = ref<InboundModalTab>('basic');
  const selectedPreset = ref('');
  const savingInbound = ref(false);
  const generatingKeys = ref(false);
  const generatingWgKeys = ref(false);
  const selectedTlsCertDomain = ref('');
  const issueCertDomain = ref('');
  const issueCertEmail = ref('');
  const issuingCert = ref(false);
  const showScannerModal = ref(false);
  const scanningReality = ref(false);
  const realityScanResult = ref<RealityScanResult | null>(null);
  const showJsonPreview = ref(false);

  const form = reactive(createDefaultInboundFormState());

  const currentCap = computed(() => PROTOCOL_CAPABILITIES[form.protocol] || PROTOCOL_CAPABILITIES.vless);
  const allowedSecurityOptions = computed(() =>
    SECURITY_OPTIONS.filter((opt) =>
      currentCap.value.allowedSecurities.includes(opt.value as 'none' | 'tls' | 'reality'),
    ),
  );

  const hasProtocolTab = computed(() =>
    ['vless', 'trojan', 'shadowsocks', 'hysteria2', 'tuic', 'wireguard', 'mixed', 'http', 'dokodemo-door'].includes(
      form.protocol,
    ),
  );

  const modalTabs = computed<Array<{ id: InboundModalTab; label: string }>>(() => {
    const tabs: Array<{ id: InboundModalTab; label: string }> = [
      { id: 'basic', label: t('agents.modals.inboundEditor.tabBasic') },
    ];
    if (hasProtocolTab.value) {
      const labelMap: Record<string, string> = {
        vless: t('agents.modals.inboundEditor.tabVless'),
        trojan: t('agents.modals.inboundEditor.tabTrojan'),
        shadowsocks: 'Shadowsocks',
        hysteria2: 'Hysteria2',
        tuic: 'TUIC',
        wireguard: 'WireGuard',
        mixed: t('agents.modals.inboundEditor.tabMixed'),
        http: t('agents.modals.inboundEditor.tabHttp'),
        'dokodemo-door': t('agents.modals.inboundEditor.tabTunnel'),
      };
      tabs.push({
        id: 'protocol',
        label: labelMap[form.protocol] || t('agents.modals.inboundEditor.tabProtocolFallback'),
      });
    }
    if (currentCap.value.canTransport) {
      tabs.push({ id: 'transport', label: t('agents.modals.inboundEditor.tabTransport') });
    }
    if (currentCap.value.canSecurity) {
      tabs.push({ id: 'security', label: t('agents.modals.inboundEditor.tabSecurity') });
    }
    if (currentCap.value.canSniffing) {
      tabs.push({ id: 'sniffing', label: t('agents.modals.inboundEditor.tabSniffing') });
    }
    tabs.push({ id: 'advanced', label: t('agents.modals.inboundEditor.tabAdvanced') });
    return tabs;
  });

  // 回填已有入站时关闭协议联动默认值覆写，待本轮微任务刷完再恢复
  let isHydrating = false;
  let hydrateToken = 0;

  function runWhileHydrating(fn: () => void) {
    isHydrating = true;
    const token = ++hydrateToken;
    try {
      fn();
    } finally {
      void nextTick(() => {
        if (hydrateToken === token) {
          isHydrating = false;
        }
      });
    }
  }

  watch(
    () => form.protocol,
    (proto) => {
      if (isHydrating) return;
      const cap = PROTOCOL_CAPABILITIES[proto] || PROTOCOL_CAPABILITIES.vless;
      if (!modalTabs.value.some((t) => t.id === activeModalTab.value)) {
        activeModalTab.value = 'basic';
      }
      if (!cap.allowedSecurities.includes(form.security)) {
        form.security = cap.defaultSecurity;
      }
      if (proto === 'hysteria2' || proto === 'tuic') {
        form.network = 'udp';
        form.security = 'tls';
        if (!form.tlsAlpn.trim() || form.tlsAlpn === 'h2,http/1.1') {
          form.tlsAlpn = 'h3';
        }
        if (!form.tlsCertFile.trim() && !form.tlsKeyFile.trim()) {
          form.tlsAllowInsecure = true;
        }
      } else if (proto === 'anytls') {
        form.network = 'tcp';
        form.security = 'tls';
        if (!form.tlsAlpn.trim() || form.tlsAlpn === 'h3') {
          form.tlsAlpn = 'h2,http/1.1';
        }
        if (!form.tlsCertFile.trim() && !form.tlsKeyFile.trim()) {
          form.tlsAllowInsecure = true;
        }
      } else if (proto === 'wireguard') {
        form.network = 'udp';
        form.security = 'none';
        if (!props.editingInbound && form.port >= 24443) {
          form.port = 51820;
        }
      } else if (form.network === 'udp') {
        form.network = 'tcp';
      }
    },
  );

  const workerOptions = computed(() =>
    props.workers.map((wk) => ({
      value: wk.id,
      label: `${wk.name} (${formatPublicHost(wk.publicHost, Boolean(props.hideIp))})`,
    })),
  );
  const formWorker = computed(() => props.workers.find((wk) => wk.id === form.workerId) || null);
  const formWorkerCertOptions = computed(() => [
    { value: '', label: t('agents.modals.inboundEditor.manualCertOption') },
    ...(formWorker.value?.certs || []).map((c) => ({
      value: c.domain,
      label: t('agents.modals.inboundEditor.certDaysLeftOption', { domain: c.domain, days: c.daysLeft }),
    })),
  ]);
  const relayTargetOptions = computed(() => [
    { value: '', label: t('agents.modals.inboundEditor.defaultRelayOption') },
    ...props.workers
      .filter((wk) => wk.id !== form.workerId)
      .map((wk) => ({
        value: wk.id,
        label: t('agents.modals.inboundEditor.relayTargetOption', {
          name: wk.name,
          status: wk.online
            ? t('agents.modals.inboundEditor.relayTargetOnline')
            : t('agents.modals.inboundEditor.relayTargetOffline'),
          host: formatPublicHost(wk.publicHost, Boolean(props.hideIp)),
        }),
      })),
  ]);

  function toggleSniffDest(dest: string) {
    if (form.sniffDestOverride.includes(dest)) {
      form.sniffDestOverride = form.sniffDestOverride.filter((d) => d !== dest);
    } else {
      form.sniffDestOverride = [...form.sniffDestOverride, dest];
    }
  }

  function populateFormFromInbound(ib: InboundSpec, isClone: boolean) {
    runWhileHydrating(() => {
      form.workerId = isClone ? props.defaultWorkerId || ib.workerId || props.workers[0]?.id || '' : ib.workerId;
      form.tag = isClone ? '' : ib.tag || '';
      form.remark = isClone ? (ib.remark ? `${ib.remark}-copy` : '') : ib.remark;
      form.protocol = ib.protocol;
      form.port = isClone ? (ib.port < 65535 ? ib.port + 1 : 24443 + props.inboundsCount) : ib.port;
      form.listen = ib.listen || '0.0.0.0';
      form.shareHost = ib.shareHost || '';
      form.sharePort = ib.sharePort || 0;
      form.enabled = ib.enabled !== false;
      form.sniMux = Boolean(ib.sniMux);
      form.totalGBInput = ib.totalGB ? Number((ib.totalGB / BYTES_PER_GB).toFixed(2)) : 0;
      form.expiryLocal = toDatetimeLocal(ib.expiryTime || 0);
      form.trafficReset = ib.trafficReset || 'never';
      form.method = ib.method || '2022-blake3-aes-128-gcm';
      form.password = isClone ? '' : ib.password || '';
      form.ssNetwork = ib.ssNetwork || 'tcp,udp';
      form.ivCheck = Boolean(ib.ivCheck);
      form.decryption = ib.decryption || 'none';
      form.encryption = ib.encryption || 'none';
      form.testseedText = (ib.testseed || []).join(',');
      form.fallbacks = (ib.fallbacks || []).map((fb) => ({ ...fb }));

      form.wgSecretKey = isClone ? '' : ib.wireguardSettings?.secretKey || '';
      form.wgPublicKey = isClone ? '' : ib.wireguardSettings?.publicKey || '';
      form.wgMtu = ib.wireguardSettings?.mtu || 1420;
      form.wgSubnetIp = ib.wireguardSettings?.subnetIp || '10.0.0.0';
      form.wgSubnetCidr = ib.wireguardSettings?.subnetCidr || 24;
      form.wgDns = ib.wireguardSettings?.dns || '1.1.1.1, 1.0.0.1';
      form.wgNoKernelTun = Boolean(ib.wireguardSettings?.noKernelTun);
      form.wgPeers = isClone
        ? []
        : (ib.wireguardSettings?.peers || []).map((p) => ({ ...p, allowedIPs: [...(p.allowedIPs || [])] }));

      form.mixedAuth = ib.mixedSettings?.auth || 'noauth';
      form.mixedUdp = Boolean(ib.mixedSettings?.udp);
      form.mixedIp = ib.mixedSettings?.ip || '127.0.0.1';
      form.mixedAccounts = (ib.mixedSettings?.accounts || []).map((a) => ({ ...a }));

      form.httpAllowTransparent = Boolean(ib.httpSettings?.allowTransparent);
      form.httpAccounts = (ib.httpSettings?.accounts || []).map((a) => ({ ...a }));

      form.tunnelAddress = ib.tunnelSettings?.address || '';
      form.tunnelPort = ib.tunnelSettings?.port || 443;
      form.tunnelNetwork = ib.tunnelSettings?.network || 'tcp,udp';
      form.tunnelFollowRedirect = Boolean(ib.tunnelSettings?.followRedirect);

      form.sniffingEnabled = ib.sniffing?.enabled !== false;
      form.sniffDestOverride = ib.sniffing?.destOverride?.length
        ? [...ib.sniffing.destOverride]
        : ['http', 'tls', 'quic', 'fakedns'];
      form.sniffMetadataOnly = Boolean(ib.sniffing?.metadataOnly);
      form.sniffRouteOnly = Boolean(ib.sniffing?.routeOnly);
      form.sniffDomainsExcluded = (ib.sniffing?.domainsExcluded || []).join(',');

      const ss = ib.streamSettings || { network: 'tcp', security: 'none' };
      form.network = ss.network || 'tcp';
      form.security = ss.security || 'none';

      form.tcpAcceptProxyProtocol = Boolean(ss.tcpSettings?.acceptProxyProtocol);
      form.tcpHttpHeader = ss.tcpSettings?.headerType === 'http';
      form.tcpHttpPath = (ss.tcpSettings?.httpPath || ['/']).join(',');
      form.tcpHttpHost = (ss.tcpSettings?.httpHost || []).join(',');

      form.kcpMtu = ss.kcpSettings?.mtu || 1350;
      form.kcpTti = ss.kcpSettings?.tti || 50;
      form.kcpUplinkCapacity = ss.kcpSettings?.uplinkCapacity ?? 5;
      form.kcpDownlinkCapacity = ss.kcpSettings?.downlinkCapacity ?? 20;
      form.kcpCongestion = Boolean(ss.kcpSettings?.congestion);
      form.kcpReadBufferSize = ss.kcpSettings?.readBufferSize ?? 2;
      form.kcpWriteBufferSize = ss.kcpSettings?.writeBufferSize ?? 2;
      form.kcpHeaderType = ss.kcpSettings?.headerType || 'none';
      form.kcpSeed = ss.kcpSettings?.seed || '';

      form.wsPath = ss.wsSettings?.path || '/';
      form.wsHost = ss.wsSettings?.host || '';
      form.wsAcceptProxyProtocol = Boolean(ss.wsSettings?.acceptProxyProtocol);
      form.wsHeartbeatPeriod = ss.wsSettings?.heartbeatPeriod || 0;
      form.wsHeadersText = serializeHeaderMap(ss.wsSettings?.headers);

      form.grpcServiceName = ss.grpcSettings?.serviceName || 'grpc';
      form.grpcAuthority = ss.grpcSettings?.authority || '';
      form.grpcMultiMode = Boolean(ss.grpcSettings?.multiMode);
      form.grpcIdleTimeout = ss.grpcSettings?.idleTimeout || 0;
      form.grpcHealthCheckTimeout = ss.grpcSettings?.healthCheckTimeout || 0;

      form.xhttpPath = ss.xhttpSettings?.path || '/';
      form.xhttpHost = ss.xhttpSettings?.host || '';
      form.xhttpMode = ss.xhttpSettings?.mode || 'auto';
      form.xhttpScMaxEachPostBytes = ss.xhttpSettings?.scMaxEachPostBytes || '';
      form.xhttpScMaxBufferedPosts = ss.xhttpSettings?.scMaxBufferedPosts || 0;
      form.xhttpScMinPostsIntervalMs = ss.xhttpSettings?.scMinPostsIntervalMs || '';
      form.xhttpPaddingBytes = ss.xhttpSettings?.xPaddingBytes || '';
      form.xhttpNoGrpcHeader = Boolean(ss.xhttpSettings?.noGRPCHeader);
      form.xhttpHeadersText = serializeHeaderMap(ss.xhttpSettings?.headers);

      form.httpupgradePath = ss.httpupgradeSettings?.path || '/';
      form.httpupgradeHost = ss.httpupgradeSettings?.host || '';
      form.httpupgradeAcceptProxyProtocol = Boolean(ss.httpupgradeSettings?.acceptProxyProtocol);
      form.httpupgradeHeadersText = serializeHeaderMap(ss.httpupgradeSettings?.headers);

      form.tlsServerName = ss.tlsSettings?.serverName || '';
      form.tlsAlpn = (
        ss.tlsSettings?.alpn || (ib.protocol === 'hysteria2' || ib.protocol === 'tuic' ? ['h3'] : ['h2', 'http/1.1'])
      ).join(',');
      form.tlsFingerprint = ss.tlsSettings?.fingerprint || 'chrome';
      form.tlsCertMode = ss.tlsSettings?.certPem ? 'content' : 'file';
      form.tlsCertFile = ss.tlsSettings?.certFile || '';
      form.tlsKeyFile = ss.tlsSettings?.keyFile || '';
      form.tlsCertPem = ss.tlsSettings?.certPem || '';
      form.tlsKeyPem = ss.tlsSettings?.keyPem || '';
      form.tlsAllowInsecure = Boolean(ss.tlsSettings?.allowInsecure);
      form.tlsMinVersion = ss.tlsSettings?.minVersion || '';
      form.tlsMaxVersion = ss.tlsSettings?.maxVersion || '';
      form.tlsCipherSuites = ss.tlsSettings?.cipherSuites || '';
      form.tlsRejectUnknownSni = Boolean(ss.tlsSettings?.rejectUnknownSni);
      form.tlsOcspStapling = ss.tlsSettings?.ocspStapling || 0;
      form.tlsEchServerKeys = ss.tlsSettings?.echServerKeys || '';
      form.tlsEchConfigList = ss.tlsSettings?.echConfigList || '';
      selectedTlsCertDomain.value =
        (props.workers.find((w) => w.id === form.workerId)?.certs || []).find((c) => c.certFile === form.tlsCertFile)
          ?.domain || '';
      issueCertDomain.value = form.tlsServerName;

      form.realityShow = Boolean(ss.realitySettings?.show);
      form.realityXver = ss.realitySettings?.xver || 0;
      form.realityDest = ss.realitySettings?.dest || 'www.microsoft.com:443';
      form.realityServerNames = (ss.realitySettings?.serverNames || ['www.microsoft.com']).join(',');
      form.realityPrivateKey = isClone ? '' : ss.realitySettings?.privateKey || '';
      form.realityPublicKey = isClone ? '' : ss.realitySettings?.publicKey || '';
      form.realityShortIds = isClone ? '' : (ss.realitySettings?.shortIds || []).join(',');
      form.realityFingerprint = ss.realitySettings?.fingerprint || 'chrome';
      form.realitySpiderX = ss.realitySettings?.spiderX || '/';
      form.realityMaxTimeDiff = ss.realitySettings?.maxTimediff || 0;
      form.realityMinClientVer = ss.realitySettings?.minClientVer || '';
      form.realityMaxClientVer = ss.realitySettings?.maxClientVer || '';
      form.realityMldsa65Seed = isClone ? '' : ss.realitySettings?.mldsa65Seed || '';
      form.realityMldsa65Verify = isClone ? '' : ss.realitySettings?.mldsa65Verify || '';

      form.sockopt = ss.sockopt
        ? { ...defaultSockopt(), ...ss.sockopt, trustedXForwardedFor: [...(ss.sockopt.trustedXForwardedFor || [])] }
        : defaultSockopt();

      form.hy2UpMbps = ib.hysteria2Settings?.upMbps || 0;
      form.hy2DownMbps = ib.hysteria2Settings?.downMbps || 0;
      form.hy2ObfsType = ib.hysteria2Settings?.obfsType || '';
      form.hy2ObfsPassword = ib.hysteria2Settings?.obfsPassword || '';
      form.hy2IgnoreClientBandwidth = Boolean(ib.hysteria2Settings?.ignoreClientBandwidth);
      form.hy2PortHopping = ib.hysteria2Settings?.portHopping || '';

      form.tuicCongestionControl = ib.tuicSettings?.congestionControl || 'bbr';
      form.tuicZeroRttHandshake = Boolean(ib.tuicSettings?.zeroRttHandshake);
      form.relayTargetWorkerId = isClone ? '' : ib.relayTargetWorkerId || '';
      realityScanResult.value = null;
    });
  }

  function initForm() {
    activeModalTab.value = 'basic';
    showJsonPreview.value = false;
    realityScanResult.value = null;
    const ib = props.editingInbound;
    if (ib) {
      populateFormFromInbound(ib, false);
      return;
    }
    if (props.cloningInbound) {
      populateFormFromInbound(props.cloningInbound, true);
      return;
    }

    runWhileHydrating(() => {
      Object.assign(form, createDefaultInboundFormState(), {
        workerId: props.defaultWorkerId || props.workers[0]?.id || '',
        port: 24443 + props.inboundsCount,
      });
      selectedTlsCertDomain.value = '';
      issueCertDomain.value = '';
    });
  }

  watch(
    () => props.show,
    (open) => {
      if (open) initForm();
    },
    { immediate: true },
  );

  function handleTlsCertSelect(domain: string) {
    selectedTlsCertDomain.value = domain;
    if (!domain) return;
    const cert = (formWorker.value?.certs || []).find((c) => c.domain === domain);
    if (!cert) return;
    if (!cert.domain.startsWith('*.')) {
      form.tlsServerName = cert.domain;
    } else if (!form.tlsServerName.trim() || form.tlsServerName.trim() === 'bing.com') {
      form.tlsServerName = cert.domain.slice(2);
    }
    form.tlsCertMode = 'file';
    form.tlsCertFile = cert.certFile;
    form.tlsKeyFile = cert.keyFile;
    form.tlsAllowInsecure = false;
    callbacks.onFlash(
      cert.domain.startsWith('*.')
        ? t('agents.modals.inboundEditor.certFilledWildcard', { domain: cert.domain })
        : t('agents.modals.inboundEditor.certFilledExact', { domain: cert.domain }),
    );
  }

  async function issueWorkerCert() {
    if (!form.workerId) {
      callbacks.onFlash(t('agents.modals.inboundEditor.selectWorkerFirst'), true);
      return;
    }
    const targetDomain = (issueCertDomain.value || form.tlsServerName).trim();
    if (!targetDomain) {
      callbacks.onFlash(t('agents.modals.inboundEditor.issueCertDomainRequired'), true);
      return;
    }
    issuingCert.value = true;
    try {
      const res = await issueAgentWorkerCert<{ success: boolean; error?: string }>(form.workerId, {
        domain: targetDomain,
        email: issueCertEmail.value.trim() || undefined,
      });
      if (!res.success) {
        callbacks.onFlash(res.error || t('agents.modals.inboundEditor.issueCertFailed'), true);
        return;
      }
      form.tlsServerName = targetDomain;
      form.tlsCertMode = 'file';
      form.tlsCertFile = `./certs/${targetDomain.toLowerCase()}/fullchain.pem`;
      form.tlsKeyFile = `./certs/${targetDomain.toLowerCase()}/privkey.pem`;
      const workerName = formWorker.value?.name || form.workerId;
      callbacks.onFlash(
        t('agents.modals.inboundEditor.issueCertSent', { worker: workerName, domain: targetDomain }),
      );
      setTimeout(() => {
        callbacks.onRefreshWorkers();
      }, 5000);
    } catch (err) {
      callbacks.onFlash(err instanceof Error ? err.message : String(err), true);
    } finally {
      issuingCert.value = false;
    }
  }

  async function generateRealityKeys() {
    generatingKeys.value = true;
    try {
      const res = await generateAgentRealityKeypair<{
        success: boolean;
        privateKey: string;
        publicKey: string;
        shortId: string;
      }>();
      if (res.success) {
        form.realityPrivateKey = res.privateKey;
        form.realityPublicKey = res.publicKey;
        if (!form.realityShortIds.trim() && res.shortId) {
          form.realityShortIds = res.shortId;
        }
        callbacks.onFlash(t('agents.modals.inboundEditor.realityKeysGenerated'));
      }
    } catch (err) {
      callbacks.onFlash(err instanceof Error ? err.message : String(err), true);
    } finally {
      generatingKeys.value = false;
    }
  }

  async function generateRandomShortId() {
    try {
      const res = await fetchAgentXrayUuid<{ success: boolean; shortId: string }>();
      if (res.success && res.shortId) {
        form.realityShortIds = res.shortId;
      }
    } catch (err) {
      callbacks.onFlash(err instanceof Error ? err.message : String(err), true);
    }
  }

  async function generateWireguardKeys() {
    generatingWgKeys.value = true;
    try {
      const res = await generateAgentWireguardKeypair<{ success: boolean; privateKey: string; publicKey: string }>();
      if (res.success) {
        form.wgSecretKey = res.privateKey;
        form.wgPublicKey = res.publicKey;
        callbacks.onFlash(t('agents.modals.inboundEditor.wgKeysGenerated'));
      }
    } catch (err) {
      callbacks.onFlash(err instanceof Error ? err.message : String(err), true);
    } finally {
      generatingWgKeys.value = false;
    }
  }

  async function addWireguardPeer() {
    const nextIndex = form.wgPeers.length + 2;
    try {
      const res = await generateAgentWireguardKeypair<{ success: boolean; privateKey: string; publicKey: string }>();
      if (res.success) {
        form.wgPeers = [
          ...form.wgPeers,
          {
            privateKey: res.privateKey,
            publicKey: res.publicKey,
            allowedIPs: [`10.0.0.${nextIndex}/32`],
            keepAlive: 25,
          },
        ];
        return;
      }
    } catch {
      // fallback to blank peer entry
    }
    form.wgPeers = [...form.wgPeers, { publicKey: '', allowedIPs: [`10.0.0.${nextIndex}/32`], keepAlive: 25 }];
  }

  async function scanSingleRealityTarget() {
    const target = form.realityDest.trim();
    if (!target) {
      callbacks.onFlash(t('agents.modals.inboundEditor.realityDestRequired'), true);
      return;
    }
    scanningReality.value = true;
    try {
      const snis = splitCommaList(form.realityServerNames);
      const res = await scanAgentRealityTargets<{
        success: boolean;
        result?: RealityScanResult;
        error?: string;
      }>({
        mode: 'single',
        target,
        sni: snis[0] || '',
        xver: Number(form.realityXver) || 0,
      });
      if (res.success && res.result) {
        realityScanResult.value = res.result;
      } else {
        callbacks.onFlash(res.error || t('agents.modals.inboundEditor.realityScanFailed'), true);
      }
    } catch (err) {
      callbacks.onFlash(err instanceof Error ? err.message : String(err), true);
    } finally {
      scanningReality.value = false;
    }
  }

  function applyPickedRealityTarget(result: RealityScanResult) {
    form.realityDest = result.target;
    if (result.serverNames && result.serverNames.length > 0) {
      form.realityServerNames = result.serverNames.slice(0, 3).join(',');
    } else if (result.host) {
      form.realityServerNames = result.host;
    }
    realityScanResult.value = result;
    callbacks.onFlash(
      t('agents.modals.inboundEditor.realityTargetPicked', {
        target: result.target,
        latency: result.latencyMs,
      }),
    );
  }

  async function applyInboundPreset(preset: InboundPresetName) {
    const isEdit = Boolean(props.editingInbound);
    if (preset === 'reality-vision') {
      form.protocol = 'vless';
      form.network = 'tcp';
      form.security = 'reality';
      if (!isEdit) form.port = 24443;
      form.realityDest = 'www.microsoft.com:443';
      form.realityServerNames = 'www.microsoft.com';
      form.realityFingerprint = 'chrome';
      form.realitySpiderX = '/';
      if (!form.realityPrivateKey.trim() || !form.realityPublicKey.trim()) {
        await generateRealityKeys();
      }
      callbacks.onFlash(t('agents.modals.inboundEditor.presetAppliedRealityVision'));
    } else if (preset === 'xhttp-reality') {
      form.protocol = 'vless';
      form.network = 'xhttp';
      form.security = 'reality';
      if (!isEdit) form.port = 24444;
      form.xhttpPath = '/xhttp';
      form.xhttpMode = 'auto';
      form.realityDest = 'www.microsoft.com:443';
      form.realityServerNames = 'www.microsoft.com';
      form.realityFingerprint = 'chrome';
      form.realitySpiderX = '/';
      if (!form.realityPrivateKey.trim() || !form.realityPublicKey.trim()) {
        await generateRealityKeys();
      }
      callbacks.onFlash(t('agents.modals.inboundEditor.presetAppliedXhttpReality'));
    } else if (preset === 'ws-tls-cf') {
      form.protocol = 'vless';
      form.network = 'ws';
      form.security = 'tls';
      if (!isEdit) form.port = 443;
      form.wsPath = '/ws';
      form.tlsAlpn = 'http/1.1';
      form.tlsAllowInsecure = false;
      callbacks.onFlash(t('agents.modals.inboundEditor.presetAppliedWsTlsCf'));
    } else if (preset === 'httpupgrade-tls-cf') {
      form.protocol = 'vless';
      form.network = 'httpupgrade';
      form.security = 'tls';
      if (!isEdit) form.port = 443;
      form.httpupgradePath = '/hu';
      form.tlsAlpn = 'http/1.1';
      form.tlsAllowInsecure = false;
      callbacks.onFlash(t('agents.modals.inboundEditor.presetAppliedHttpupgradeTlsCf'));
    } else if (preset === 'hysteria2') {
      form.protocol = 'hysteria2';
      form.network = 'udp';
      form.security = 'tls';
      if (!isEdit) form.port = 8443;
      form.tlsServerName = form.tlsServerName || 'bing.com';
      form.tlsAlpn = 'h3';
      form.tlsAllowInsecure = !form.tlsCertFile.trim();
      form.hy2ObfsType = '';
      form.hy2ObfsPassword = '';
      callbacks.onFlash(t('agents.modals.inboundEditor.presetAppliedHysteria2'));
    } else if (preset === 'anytls') {
      form.protocol = 'anytls';
      form.network = 'tcp';
      form.security = 'tls';
      if (!isEdit) form.port = 10443;
      form.tlsServerName = form.tlsServerName || 'bing.com';
      form.tlsAlpn = 'h2,http/1.1';
      form.tlsAllowInsecure = !form.tlsCertFile.trim();
      callbacks.onFlash(t('agents.modals.inboundEditor.presetAppliedAnytls'));
    } else {
      form.protocol = 'tuic';
      form.network = 'udp';
      form.security = 'tls';
      if (!isEdit) form.port = 9443;
      form.tlsServerName = form.tlsServerName || 'bing.com';
      form.tlsAlpn = 'h3';
      form.tlsAllowInsecure = !form.tlsCertFile.trim();
      form.tuicCongestionControl = 'bbr';
      form.tuicZeroRttHandshake = false;
      callbacks.onFlash(t('agents.modals.inboundEditor.presetAppliedTuic'));
    }
  }

  function handlePresetChange(value: string) {
    if (!value) return;
    void applyInboundPreset(value as InboundPresetName);
    selectedPreset.value = '';
  }

  function buildPayload(): Record<string, unknown> {
    const isQuic = form.protocol === 'hysteria2' || form.protocol === 'tuic' || form.protocol === 'wireguard';
    const streamSettings: StreamSettings = {
      network: isQuic
        ? 'udp'
        : form.protocol === 'anytls'
          ? 'tcp'
          : currentCap.value.canTransport
            ? form.network
            : 'tcp',
      security: currentCap.value.canSecurity ? form.security : 'none',
    };
    if (currentCap.value.canTransport) {
      if (form.network === 'tcp' && (form.tcpAcceptProxyProtocol || form.tcpHttpHeader)) {
        streamSettings.tcpSettings = {
          acceptProxyProtocol: form.tcpAcceptProxyProtocol,
          headerType: form.tcpHttpHeader ? 'http' : 'none',
          httpPath: form.tcpHttpHeader ? splitCommaList(form.tcpHttpPath) : undefined,
          httpHost: form.tcpHttpHeader ? splitCommaList(form.tcpHttpHost) : undefined,
        };
      } else if (form.network === 'kcp') {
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
      } else if (form.network === 'ws') {
        streamSettings.wsSettings = {
          path: form.wsPath.trim() || '/',
          host: form.wsHost.trim(),
          acceptProxyProtocol: form.wsAcceptProxyProtocol,
          heartbeatPeriod: Number(form.wsHeartbeatPeriod) || 0,
          headers: parseHeaderMap(form.wsHeadersText),
        };
      } else if (form.network === 'grpc') {
        streamSettings.grpcSettings = {
          serviceName: form.grpcServiceName.trim() || 'grpc',
          authority: form.grpcAuthority.trim(),
          multiMode: form.grpcMultiMode,
          idleTimeout: Number(form.grpcIdleTimeout) || 0,
          healthCheckTimeout: Number(form.grpcHealthCheckTimeout) || 0,
        };
      } else if (form.network === 'xhttp') {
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
      } else if (form.network === 'httpupgrade') {
        streamSettings.httpupgradeSettings = {
          path: form.httpupgradePath.trim() || '/',
          host: form.httpupgradeHost.trim(),
          acceptProxyProtocol: form.httpupgradeAcceptProxyProtocol,
          headers: parseHeaderMap(form.httpupgradeHeadersText),
        };
      }
    }
    if (currentCap.value.canSecurity) {
      if (streamSettings.security === 'tls') {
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
      } else if (streamSettings.security === 'reality') {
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

    if (form.sockopt.enabled) {
      streamSettings.sockopt = { ...form.sockopt };
    }

    const parsedTestseed = splitCommaList(form.testseedText)
      .map((n) => parseInt(n, 10))
      .filter((n) => Number.isFinite(n) && n > 0);

    const payload: Record<string, unknown> = {
      workerId: form.workerId,
      tag: form.tag.trim() || undefined,
      remark: form.remark.trim(),
      protocol: form.protocol,
      port: Number(form.port),
      listen: form.listen.trim() || '0.0.0.0',
      shareHost: form.shareHost.trim(),
      sharePort: Number(form.sharePort) > 0 ? Number(form.sharePort) : 0,
      enabled: form.enabled,
      sniMux: Boolean(form.sniMux),
      totalGB: form.totalGBInput > 0 ? Math.round(form.totalGBInput * BYTES_PER_GB) : 0,
      expiryTime: fromDatetimeLocal(form.expiryLocal),
      trafficReset: form.trafficReset || 'never',
      method: form.protocol === 'shadowsocks' ? form.method : undefined,
      password: form.protocol === 'shadowsocks' ? form.password.trim() : undefined,
      ssNetwork: form.protocol === 'shadowsocks' ? form.ssNetwork : undefined,
      ivCheck: form.protocol === 'shadowsocks' ? form.ivCheck : undefined,
      decryption: form.protocol === 'vless' ? form.decryption.trim() || 'none' : undefined,
      encryption: form.protocol === 'vless' ? form.encryption.trim() || 'none' : undefined,
      testseed: form.protocol === 'vless' && parsedTestseed.length === 4 ? parsedTestseed : undefined,
      fallbacks:
        (form.protocol === 'vless' || form.protocol === 'trojan') && form.fallbacks.length > 0
          ? form.fallbacks.filter((fb) => fb.dest && fb.dest.trim())
          : undefined,
      streamSettings,
      sniffing: {
        enabled: currentCap.value.canSniffing ? form.sniffingEnabled : false,
        destOverride: form.sniffDestOverride.length > 0 ? form.sniffDestOverride : ['http', 'tls', 'quic', 'fakedns'],
        metadataOnly: form.sniffMetadataOnly || undefined,
        routeOnly: form.sniffRouteOnly || undefined,
        domainsExcluded: splitCommaList(form.sniffDomainsExcluded),
      },
      relayTargetWorkerId: form.relayTargetWorkerId || '',
    };

    if (form.protocol === 'hysteria2') {
      payload.hysteria2Settings = {
        upMbps: Number(form.hy2UpMbps) || 0,
        downMbps: Number(form.hy2DownMbps) || 0,
        obfsType: form.hy2ObfsType || '',
        obfsPassword: form.hy2ObfsType === 'salamander' ? form.hy2ObfsPassword.trim() : '',
        ignoreClientBandwidth: form.hy2IgnoreClientBandwidth,
        portHopping: form.hy2PortHopping.trim(),
      };
    } else if (form.protocol === 'tuic') {
      payload.tuicSettings = {
        congestionControl: form.tuicCongestionControl || 'bbr',
        zeroRttHandshake: form.tuicZeroRttHandshake,
      };
    } else if (form.protocol === 'wireguard') {
      payload.wireguardSettings = {
        secretKey: form.wgSecretKey.trim(),
        publicKey: form.wgPublicKey.trim(),
        mtu: Number(form.wgMtu) || 1420,
        subnetIp: form.wgSubnetIp.trim() || '10.0.0.0',
        subnetCidr: Number(form.wgSubnetCidr) || 24,
        dns: form.wgDns.trim(),
        noKernelTun: form.wgNoKernelTun,
        peers: form.wgPeers,
      };
    } else if (form.protocol === 'mixed') {
      payload.mixedSettings = {
        auth: form.mixedAuth || 'noauth',
        udp: form.mixedUdp,
        ip: form.mixedIp.trim() || '127.0.0.1',
        accounts: form.mixedAccounts.filter((a) => a.user.trim()),
      };
    } else if (form.protocol === 'http') {
      payload.httpSettings = {
        allowTransparent: form.httpAllowTransparent,
        accounts: form.httpAccounts.filter((a) => a.user.trim()),
      };
    } else if (form.protocol === 'dokodemo-door') {
      payload.tunnelSettings = {
        address: form.tunnelAddress.trim(),
        port: Number(form.tunnelPort) || 0,
        network: form.tunnelNetwork || 'tcp,udp',
        followRedirect: form.tunnelFollowRedirect,
      };
    }
    return payload;
  }

  const previewPayloadJson = computed(() => JSON.stringify(buildPayload(), null, 2));

  async function submitInbound() {
    if (!form.workerId) {
      callbacks.onFlash(t('agents.modals.inboundEditor.workerAgentRequired'), true);
      return;
    }
    savingInbound.value = true;
    try {
      const payload = buildPayload();
      const editId = props.editingInbound?.id;
      const res = await saveAgentInbound<{
        success: boolean;
        inbound?: InboundSpec;
        syncedCount?: number;
        relay?: { targetWorkerName?: string; outboundTag?: string };
        error?: string;
      }>(editId, payload);

      if (res.success) {
        const relayMsg = res.relay
          ? t('agents.modals.inboundEditor.savedRelaySuffix', {
              target: res.relay.targetWorkerName || form.relayTargetWorkerId,
              tag: res.relay.outboundTag || '',
            })
          : '';
        const msg = t('agents.modals.inboundEditor.savedMessage', {
          verb: editId
            ? t('agents.modals.inboundEditor.savedUpdatedVerb')
            : t('agents.modals.inboundEditor.savedCreatedVerb'),
          count: res.syncedCount ?? 0,
          relay: relayMsg,
        });
        callbacks.onClose();
        callbacks.onSaved(res.inbound?.id, msg);
      } else {
        callbacks.onFlash(res.error || t('agents.modals.inboundEditor.saveFailed'), true);
      }
    } catch (err) {
      callbacks.onFlash(err instanceof Error ? err.message : String(err), true);
    } finally {
      savingInbound.value = false;
    }
  }

  return {
    activeModalTab,
    selectedPreset,
    savingInbound,
    generatingKeys,
    generatingWgKeys,
    selectedTlsCertDomain,
    issueCertDomain,
    issueCertEmail,
    issuingCert,
    showScannerModal,
    scanningReality,
    realityScanResult,
    showJsonPreview,
    form,
    currentCap,
    allowedSecurityOptions,
    modalTabs,
    workerOptions,
    formWorker,
    formWorkerCertOptions,
    relayTargetOptions,
    previewPayloadJson,
    toggleSniffDest,
    handleTlsCertSelect,
    issueWorkerCert,
    generateRealityKeys,
    generateRandomShortId,
    generateWireguardKeys,
    addWireguardPeer,
    scanSingleRealityTarget,
    applyPickedRealityTarget,
    handlePresetChange,
    submitInbound,
  };
}

<script setup lang="ts">
import { computed, nextTick, reactive, ref, watch } from 'vue';
import { Loader2, Plus, Radar, Search, Trash2 } from '@lucide/vue';
import { request } from '@/lib/http.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import InboundFallbacksEditor from './InboundFallbacksEditor.vue';
import InboundSockoptSection from './InboundSockoptSection.vue';
import RealityScannerModal from './RealityScannerModal.vue';
import {
  BYTES_PER_GB,
  FINGERPRINT_OPTIONS,
  HY2_OBFS_OPTIONS,
  INBOUND_PROTOCOL_OPTIONS,
  KCP_HEADER_OPTIONS,
  NETWORK_OPTIONS,
  PROTOCOL_CAPABILITIES,
  SECURITY_OPTIONS,
  SNIFFING_DEST_OPTIONS,
  SS_METHOD_OPTIONS,
  TLS_VERSION_OPTIONS,
  TRAFFIC_RESET_OPTIONS,
  TUIC_CC_OPTIONS,
  XHTTP_MODE_OPTIONS,
  formatPublicHost,
  fromDatetimeLocal,
  splitCommaList,
  toDatetimeLocal,
} from '../constants.js';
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
} from '../types.js';

const props = defineProps<{
  show: boolean;
  editingInbound: InboundSpec | null;
  cloningInbound?: InboundSpec | null;
  workers: WorkerInfo[];
  defaultWorkerId: string;
  inboundsCount: number;
  hideIp?: boolean;
}>();

const emit = defineEmits<{
  'update:show': [value: boolean];
  saved: [inboundId: string | undefined, message: string];
  'refresh-workers': [];
  'open-cloudflare-certs': [];
  flash: [message: string, isError?: boolean];
}>();

const NONE_SENTINEL = '__none__';
const MANUAL_CERT_SENTINEL = '__manual__';
const AUTO_TLS_SENTINEL = '__auto__';
const DEFAULT_RELAY_SENTINEL = '__default__';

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

const PRESET_OPTIONS = [
  { value: '', label: '套用快捷预设...' },
  { value: 'reality-vision', label: 'VLESS + REALITY' },
  { value: 'xhttp-reality', label: 'VLESS + XHTTP + REALITY' },
  { value: 'ws-tls-cf', label: 'VLESS + WS + TLS (CDN)' },
  { value: 'httpupgrade-tls-cf', label: 'VLESS + HTTPUpgrade + TLS' },
  { value: 'hysteria2', label: 'Hysteria2 (sing-box)' },
  { value: 'tuic', label: 'TUIC v5 (sing-box)' },
  { value: 'anytls', label: 'AnyTLS (sing-box)' },
];

const SS_NETWORK_OPTIONS = [
  { value: 'tcp,udp', label: 'TCP + UDP' },
  { value: 'tcp', label: '仅 TCP' },
  { value: 'udp', label: '仅 UDP' },
];

const MIXED_AUTH_OPTIONS = [
  { value: 'noauth', label: '无密码认证 (noauth)' },
  { value: 'password', label: '账号密码认证 (password)' },
];

const defaultSockopt = (): SockoptSettings => ({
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
});

function serializeHeaderMap(headers?: Record<string, string>): string {
  if (!headers) return '';
  return Object.entries(headers)
    .map(([k, v]) => `${k}: ${v}`)
    .join('\n');
}

function parseHeaderMap(raw: string): Record<string, string> | undefined {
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

const form = reactive({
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
});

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
    { id: 'basic', label: '基础配置' },
  ];
  if (hasProtocolTab.value) {
    const labelMap: Record<string, string> = {
      vless: 'VLESS / 回落',
      trojan: '回落 (Fallbacks)',
      shadowsocks: 'Shadowsocks',
      hysteria2: 'Hysteria2',
      tuic: 'TUIC',
      wireguard: 'WireGuard',
      mixed: 'Mixed 代理',
      http: 'HTTP 代理',
      'dokodemo-door': '隧道转发',
    };
    tabs.push({ id: 'protocol', label: labelMap[form.protocol] || '协议设置' });
  }
  if (currentCap.value.canTransport) {
    tabs.push({ id: 'transport', label: '传输 / Sockopt' });
  }
  if (currentCap.value.canSecurity) {
    tabs.push({ id: 'security', label: '安全' });
  }
  if (currentCap.value.canSniffing) {
    tabs.push({ id: 'sniffing', label: '嗅探' });
  }
  tabs.push({ id: 'advanced', label: '高级 / 预览' });
  return tabs;
});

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
  { value: '', label: '手动填写证书路径' },
  ...(formWorker.value?.certs || []).map((c) => ({
    value: c.domain,
    label: `${c.domain}（剩余 ${c.daysLeft} 天）`,
  })),
]);
const relayTargetOptions = computed(() => [
  { value: '', label: '默认出口（直连 / 节点默认）' },
  ...props.workers
    .filter((wk) => wk.id !== form.workerId)
    .map((wk) => ({
      value: wk.id,
      label: `转发至 ${wk.name} (${wk.online ? '在线' : '离线'} · ${formatPublicHost(wk.publicHost, Boolean(props.hideIp))})`,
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
    form.workerId = isClone ? (props.defaultWorkerId || ib.workerId || props.workers[0]?.id || '') : ib.workerId;
    form.tag = isClone ? '' : (ib.tag || '');
    form.remark = isClone ? (ib.remark ? `${ib.remark}-copy` : '') : ib.remark;
    form.protocol = ib.protocol;
  form.port = isClone
    ? (ib.port < 65535 ? ib.port + 1 : 24443 + props.inboundsCount)
    : ib.port;
  form.listen = ib.listen || '0.0.0.0';
  form.shareHost = ib.shareHost || '';
  form.sharePort = ib.sharePort || 0;
  form.enabled = ib.enabled !== false;
  form.sniMux = Boolean(ib.sniMux);
  form.totalGBInput = ib.totalGB ? Number((ib.totalGB / BYTES_PER_GB).toFixed(2)) : 0;
  form.expiryLocal = toDatetimeLocal(ib.expiryTime || 0);
  form.trafficReset = ib.trafficReset || 'never';
  form.method = ib.method || '2022-blake3-aes-128-gcm';
  form.password = isClone ? '' : (ib.password || '');
  form.ssNetwork = ib.ssNetwork || 'tcp,udp';
  form.ivCheck = Boolean(ib.ivCheck);
  form.decryption = ib.decryption || 'none';
  form.encryption = ib.encryption || 'none';
  form.testseedText = (ib.testseed || []).join(',');
  form.fallbacks = (ib.fallbacks || []).map((fb) => ({ ...fb }));

  form.wgSecretKey = isClone ? '' : (ib.wireguardSettings?.secretKey || '');
  form.wgPublicKey = isClone ? '' : (ib.wireguardSettings?.publicKey || '');
  form.wgMtu = ib.wireguardSettings?.mtu || 1420;
  form.wgSubnetIp = ib.wireguardSettings?.subnetIp || '10.0.0.0';
  form.wgSubnetCidr = ib.wireguardSettings?.subnetCidr || 24;
  form.wgDns = ib.wireguardSettings?.dns || '1.1.1.1, 1.0.0.1';
  form.wgNoKernelTun = Boolean(ib.wireguardSettings?.noKernelTun);
  form.wgPeers = isClone ? [] : (ib.wireguardSettings?.peers || []).map((p) => ({ ...p, allowedIPs: [...(p.allowedIPs || [])] }));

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
  form.sniffDestOverride = ib.sniffing?.destOverride?.length ? [...ib.sniffing.destOverride] : ['http', 'tls', 'quic', 'fakedns'];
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
  form.realityPrivateKey = isClone ? '' : (ss.realitySettings?.privateKey || '');
  form.realityPublicKey = isClone ? '' : (ss.realitySettings?.publicKey || '');
  form.realityShortIds = isClone ? '' : (ss.realitySettings?.shortIds || []).join(',');
  form.realityFingerprint = ss.realitySettings?.fingerprint || 'chrome';
  form.realitySpiderX = ss.realitySettings?.spiderX || '/';
  form.realityMaxTimeDiff = ss.realitySettings?.maxTimediff || 0;
  form.realityMinClientVer = ss.realitySettings?.minClientVer || '';
  form.realityMaxClientVer = ss.realitySettings?.maxClientVer || '';
  form.realityMldsa65Seed = isClone ? '' : (ss.realitySettings?.mldsa65Seed || '');
  form.realityMldsa65Verify = isClone ? '' : (ss.realitySettings?.mldsa65Verify || '');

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
  form.relayTargetWorkerId = isClone ? '' : (ib.relayTargetWorkerId || '');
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

  form.workerId = props.defaultWorkerId || props.workers[0]?.id || '';
  form.tag = '';
  form.remark = '';
  form.protocol = 'vless';
  form.port = 24443 + props.inboundsCount;
  form.listen = '0.0.0.0';
  form.shareHost = '';
  form.sharePort = 0;
  form.enabled = true;
  form.sniMux = false;
  form.totalGBInput = 0;
  form.expiryLocal = '';
  form.trafficReset = 'never';
  form.method = '2022-blake3-aes-128-gcm';
  form.password = '';
  form.ssNetwork = 'tcp,udp';
  form.ivCheck = false;
  form.decryption = 'none';
  form.encryption = 'none';
  form.testseedText = '';
  form.fallbacks = [];
  form.wgSecretKey = '';
  form.wgPublicKey = '';
  form.wgMtu = 1420;
  form.wgSubnetIp = '10.0.0.0';
  form.wgSubnetCidr = 24;
  form.wgDns = '1.1.1.1, 1.0.0.1';
  form.wgNoKernelTun = false;
  form.wgPeers = [];
  form.mixedAuth = 'noauth';
  form.mixedUdp = false;
  form.mixedIp = '127.0.0.1';
  form.mixedAccounts = [];
  form.httpAllowTransparent = false;
  form.httpAccounts = [];
  form.tunnelAddress = '';
  form.tunnelPort = 443;
  form.tunnelNetwork = 'tcp,udp';
  form.tunnelFollowRedirect = false;
  form.sniffingEnabled = true;
  form.sniffDestOverride = ['http', 'tls', 'quic', 'fakedns'];
  form.sniffMetadataOnly = false;
  form.sniffRouteOnly = false;
  form.sniffDomainsExcluded = '';
  form.network = 'tcp';
  form.security = 'reality';
  form.tcpAcceptProxyProtocol = false;
  form.tcpHttpHeader = false;
  form.tcpHttpPath = '/';
  form.tcpHttpHost = '';
  form.kcpMtu = 1350;
  form.kcpTti = 50;
  form.kcpUplinkCapacity = 5;
  form.kcpDownlinkCapacity = 20;
  form.kcpCongestion = false;
  form.kcpReadBufferSize = 2;
  form.kcpWriteBufferSize = 2;
  form.kcpHeaderType = 'none';
  form.kcpSeed = '';
  form.wsPath = '/';
  form.wsHost = '';
  form.wsAcceptProxyProtocol = false;
  form.wsHeartbeatPeriod = 0;
  form.wsHeadersText = '';
  form.grpcServiceName = 'grpc';
  form.grpcAuthority = '';
  form.grpcMultiMode = false;
  form.grpcIdleTimeout = 0;
  form.grpcHealthCheckTimeout = 0;
  form.xhttpPath = '/';
  form.xhttpHost = '';
  form.xhttpMode = 'auto';
  form.xhttpScMaxEachPostBytes = '';
  form.xhttpScMaxBufferedPosts = 0;
  form.xhttpScMinPostsIntervalMs = '';
  form.xhttpPaddingBytes = '';
  form.xhttpNoGrpcHeader = false;
  form.xhttpHeadersText = '';
  form.httpupgradePath = '/';
  form.httpupgradeHost = '';
  form.httpupgradeAcceptProxyProtocol = false;
  form.httpupgradeHeadersText = '';
  form.tlsServerName = '';
  form.tlsAlpn = 'h2,http/1.1';
  form.tlsFingerprint = 'chrome';
  form.tlsCertMode = 'file';
  form.tlsCertFile = '';
  form.tlsKeyFile = '';
  form.tlsCertPem = '';
  form.tlsKeyPem = '';
  form.tlsAllowInsecure = true;
  form.tlsMinVersion = '';
  form.tlsMaxVersion = '';
  form.tlsCipherSuites = '';
  form.tlsRejectUnknownSni = false;
  form.tlsOcspStapling = 0;
  form.tlsEchServerKeys = '';
  form.tlsEchConfigList = '';
  selectedTlsCertDomain.value = '';
  issueCertDomain.value = '';
  form.realityShow = false;
  form.realityXver = 0;
  form.realityDest = 'www.microsoft.com:443';
  form.realityServerNames = 'www.microsoft.com';
  form.realityPrivateKey = '';
  form.realityPublicKey = '';
  form.realityShortIds = '';
  form.realityFingerprint = 'chrome';
  form.realitySpiderX = '/';
  form.realityMaxTimeDiff = 0;
  form.realityMinClientVer = '';
  form.realityMaxClientVer = '';
  form.realityMldsa65Seed = '';
  form.realityMldsa65Verify = '';
  form.sockopt = defaultSockopt();
  form.hy2UpMbps = 0;
  form.hy2DownMbps = 0;
  form.hy2ObfsType = '';
  form.hy2ObfsPassword = '';
  form.hy2IgnoreClientBandwidth = false;
  form.hy2PortHopping = '';
  form.tuicCongestionControl = 'bbr';
  form.tuicZeroRttHandshake = false;
  form.relayTargetWorkerId = '';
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
  emit(
    'flash',
    cert.domain.startsWith('*.')
      ? `已填入泛域名证书 ${cert.domain}，请确保下方 ServerName (SNI) 为匹配的具体子域名`
      : `已填入 ${cert.domain} 的 Worker 证书路径`,
  );
}

async function issueWorkerCert() {
  if (!form.workerId) {
    emit('flash', '请先选择目标主机 (Worker)', true);
    return;
  }
  const targetDomain = (issueCertDomain.value || form.tlsServerName).trim();
  if (!targetDomain) {
    emit('flash', '请输入需要申请证书的域名（需已解析到该主机 IP 且 80 端口可达）', true);
    return;
  }
  issuingCert.value = true;
  try {
    const res = await request<{ success: boolean; error?: string }>(
      `/api/agent/workers/${encodeURIComponent(form.workerId)}/certs/issue`,
      {
        method: 'POST',
        body: JSON.stringify({
          domain: targetDomain,
          email: issueCertEmail.value.trim() || undefined,
        }),
      },
    );
    if (!res.success) {
      emit('flash', res.error || '下发证书申请指令失败', true);
      return;
    }
    form.tlsServerName = targetDomain;
    form.tlsCertMode = 'file';
    form.tlsCertFile = `./certs/${targetDomain.toLowerCase()}/fullchain.pem`;
    form.tlsKeyFile = `./certs/${targetDomain.toLowerCase()}/privkey.pem`;
    const workerName = formWorker.value?.name || form.workerId;
    emit('flash', `已向 ${workerName} 下发 ACME 证书签发任务（${targetDomain}），请等待数秒后刷新状态`);
    setTimeout(() => {
      emit('refresh-workers');
    }, 5000);
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    issuingCert.value = false;
  }
}

async function generateRealityKeys() {
  generatingKeys.value = true;
  try {
    const res = await request<{ success: boolean; privateKey: string; publicKey: string; shortId: string }>(
      '/api/agent/xray/reality-keypair',
      { method: 'POST' },
    );
    if (res.success) {
      form.realityPrivateKey = res.privateKey;
      form.realityPublicKey = res.publicKey;
      if (!form.realityShortIds.trim() && res.shortId) {
        form.realityShortIds = res.shortId;
      }
      emit('flash', '已生成 X25519 REALITY 密钥对');
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    generatingKeys.value = false;
  }
}

async function generateRandomShortId() {
  try {
    const res = await request<{ success: boolean; shortId: string }>('/api/agent/xray/uuid');
    if (res.success && res.shortId) {
      form.realityShortIds = res.shortId;
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  }
}

async function generateWireguardKeys() {
  generatingWgKeys.value = true;
  try {
    const res = await request<{ success: boolean; privateKey: string; publicKey: string }>(
      '/api/agent/xray/wireguard-keypair',
      { method: 'POST' },
    );
    if (res.success) {
      form.wgSecretKey = res.privateKey;
      form.wgPublicKey = res.publicKey;
      emit('flash', '已生成 WireGuard 服务端密钥对');
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    generatingWgKeys.value = false;
  }
}

async function addWireguardPeer() {
  const nextIndex = form.wgPeers.length + 2;
  try {
    const res = await request<{ success: boolean; privateKey: string; publicKey: string }>(
      '/api/agent/xray/wireguard-keypair',
      { method: 'POST' },
    );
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
  form.wgPeers = [
    ...form.wgPeers,
    { publicKey: '', allowedIPs: [`10.0.0.${nextIndex}/32`], keepAlive: 25 },
  ];
}

async function scanSingleRealityTarget() {
  const target = form.realityDest.trim();
  if (!target) {
    emit('flash', '请先填写需要探测的回落目标（如 www.microsoft.com:443）', true);
    return;
  }
  scanningReality.value = true;
  try {
    const snis = splitCommaList(form.realityServerNames);
    const res = await request<{
      success: boolean;
      result?: RealityScanResult;
      error?: string;
    }>('/api/agent/xray/reality-scan', {
      method: 'POST',
      body: JSON.stringify({
        mode: 'single',
        target,
        sni: snis[0] || '',
        xver: Number(form.realityXver) || 0,
      }),
    });
    if (res.success && res.result) {
      realityScanResult.value = res.result;
    } else {
      emit('flash', res.error || 'REALITY 探测失败', true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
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
  emit('flash', `已选用目标 ${result.target}（延迟 ${result.latencyMs} ms）`);
}

async function applyInboundPreset(
  preset: 'reality-vision' | 'xhttp-reality' | 'ws-tls-cf' | 'httpupgrade-tls-cf' | 'hysteria2' | 'tuic' | 'anytls',
) {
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
    emit('flash', '已套用预设：VLESS + REALITY (直连主力)');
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
    emit('flash', '已套用预设：VLESS + XHTTP + REALITY');
  } else if (preset === 'ws-tls-cf') {
    form.protocol = 'vless';
    form.network = 'ws';
    form.security = 'tls';
    if (!isEdit) form.port = 443;
    form.wsPath = '/ws';
    form.tlsAlpn = 'http/1.1';
    form.tlsAllowInsecure = false;
    emit('flash', '已套用预设：VLESS + WS + TLS (过 CF CDN)，请在「安全 / TLS」页签填写域名或申请证书');
  } else if (preset === 'httpupgrade-tls-cf') {
    form.protocol = 'vless';
    form.network = 'httpupgrade';
    form.security = 'tls';
    if (!isEdit) form.port = 443;
    form.httpupgradePath = '/hu';
    form.tlsAlpn = 'http/1.1';
    form.tlsAllowInsecure = false;
    emit('flash', '已套用预设：VLESS + HTTPUpgrade + TLS (轻量 CDN)，请在「安全 / TLS」页签填写域名或申请证书');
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
    emit('flash', '已套用预设：Hysteria2 (sing-box UDP QUIC，留空证书将由 Worker 自动签发自签证书)');
  } else if (preset === 'anytls') {
    form.protocol = 'anytls';
    form.network = 'tcp';
    form.security = 'tls';
    if (!isEdit) form.port = 10443;
    form.tlsServerName = form.tlsServerName || 'bing.com';
    form.tlsAlpn = 'h2,http/1.1';
    form.tlsAllowInsecure = !form.tlsCertFile.trim();
    emit('flash', '已套用预设：AnyTLS (sing-box 抗 TLS-in-TLS 指纹特征，支持与 VLESS 共用 443 SNI 复用)');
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
    emit('flash', '已套用预设：TUIC v5 (sing-box BBR + TLS h3，留空证书自动签发自签证书)');
  }
}

function handlePresetChange(value: string) {
  if (!value) return;
  void applyInboundPreset(
    value as 'reality-vision' | 'xhttp-reality' | 'ws-tls-cf' | 'httpupgrade-tls-cf' | 'hysteria2' | 'tuic' | 'anytls',
  );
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
    emit('flash', '请先选择一台主机（Worker Agent）', true);
    return;
  }
  savingInbound.value = true;
  try {
    const payload = buildPayload();
    const editId = props.editingInbound?.id;
    const url = editId ? `/api/agent/inbounds/${encodeURIComponent(editId)}` : '/api/agent/inbounds';
    const method = editId ? 'PUT' : 'POST';

    const res = await request<{
      success: boolean;
      inbound?: InboundSpec;
      syncedCount?: number;
      relay?: { targetWorkerName?: string; outboundTag?: string };
      error?: string;
    }>(url, { method, body: JSON.stringify(payload) });

    if (res.success) {
      const relayMsg = res.relay
        ? `；已自动编排中转 → ${res.relay.targetWorkerName || form.relayTargetWorkerId}（${res.relay.outboundTag}）`
        : '';
      const msg = `${editId ? '入站已更新' : '入站已创建'}并推送给目标主机（同步 MiHub 节点 ${res.syncedCount ?? 0} 条${relayMsg}）`;
      emit('update:show', false);
      emit('saved', res.inbound?.id, msg);
    } else {
      emit('flash', res.error || '保存入站失败', true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    savingInbound.value = false;
  }
}
</script>

<template>
  <Dialog :open="show" @update:open="(val) => emit('update:show', val)">
    <DialogContent :aria-describedby="undefined" size="2xl">
      <DialogHeader>
        <div class="flex flex-wrap items-center justify-between gap-3">
          <div>
            <DialogTitle>
              {{
                editingInbound
                  ? '编辑入站'
                  : cloningInbound
                    ? `克隆入站（基于 ${cloningInbound.remark}）`
                    : '添加入站'
              }}
            </DialogTitle>
            <p class="text-xs text-fg-muted mt-0.5">
              支持 11 种 Xray / sing-box 协议与完整流控安全参数，保存后自动下发
            </p>
          </div>
          <div class="w-full sm:w-48 sm:shrink-0">
            <Select
              :model-value="selectedPreset || NONE_SENTINEL"
              :disabled="generatingKeys"
              @update:model-value="(val) => handlePresetChange(val === NONE_SENTINEL ? '' : String(val ?? ''))"
            >
              <SelectTrigger aria-label="套用快捷预设" size="sm">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem
                  v-for="opt in PRESET_OPTIONS"
                  :key="opt.value || NONE_SENTINEL"
                  :value="opt.value || NONE_SENTINEL"
                >
                  {{ opt.label }}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>
        </div>
      </DialogHeader>

      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
        <div class="space-y-4 text-xs">
        <Tabs :model-value="activeModalTab" @update:model-value="(val) => { activeModalTab = val as InboundModalTab; }">
          <TabsList variant="modal">
            <TabsTrigger v-for="tab in modalTabs" :key="tab.id" :value="tab.id" variant="modal">
              {{ tab.label }}
            </TabsTrigger>
          </TabsList>
        </Tabs>

        <!-- TAB: basic -->
        <div v-if="activeModalTab === 'basic'" class="space-y-3">
          <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right">启用</span>
            <div class="flex flex-wrap items-center gap-3">
              <Switch v-model="form.enabled" aria-label="启用该入站" />
              <span
                v-if="form.protocol === 'hysteria2' || form.protocol === 'tuic' || form.protocol === 'anytls'"
                class="text-[11px] text-fg-muted"
              >
                <code class="px-1 py-0.5 rounded bg-hover">sing-box</code> 按需托管
              </span>
            </div>
          </div>

          <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right">目标主机</span>
            <Select v-model="form.workerId">
              <SelectTrigger size="sm">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem v-for="opt in workerOptions" :key="opt.value" :value="opt.value">
                  {{ opt.label }}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>

          <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right">备注</span>
            <input
              v-model="form.remark"
              type="text"
              placeholder="如 JP-Reality-Main"
              class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
            />
          </label>

          <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right">入站 Tag</span>
            <input
              v-model="form.tag"
              type="text"
              placeholder="留空自动生成，如 vless-24443（供路由规则 inboundTag 匹配）"
              class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
            />
          </label>

          <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right">协议</span>
            <Select
              :model-value="form.protocol"
              @update:model-value="(val) => { form.protocol = String(val) as ProtocolName; }"
            >
              <SelectTrigger size="sm">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem v-for="opt in INBOUND_PROTOCOL_OPTIONS" :key="opt.value" :value="opt.value">
                  {{ opt.label }}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>

          <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right">监听地址</span>
            <input
              v-model="form.listen"
              type="text"
              placeholder="留空或 0.0.0.0 监听全部网卡"
              class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
            />
          </label>

          <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right">端口</span>
            <input
              v-model.number="form.port"
              type="number"
              min="1"
              max="65535"
              class="w-full sm:w-36 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg font-mono focus:border-line-strong focus:outline-none"
            />
          </label>

          <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right">总流量 / 重置</span>
            <div class="flex flex-wrap items-center gap-2">
              <input
                v-model.number="form.totalGBInput"
                type="number"
                min="0"
                step="1"
                class="w-28 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg font-mono focus:border-line-strong focus:outline-none"
              />
              <span class="text-[11px] text-fg-muted">GB（0=不限）</span>
              <div class="w-full sm:w-40">
                <Select v-model="form.trafficReset">
                  <SelectTrigger size="sm">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem v-for="opt in TRAFFIC_RESET_OPTIONS" :key="opt.value" :value="opt.value">
                      {{ opt.label }}
                    </SelectItem>
                  </SelectContent>
                </Select>
              </div>
            </div>
          </div>

          <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right">到期时间</span>
            <input
              v-model="form.expiryLocal"
              type="datetime-local"
              class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg focus:border-line-strong focus:outline-none"
            />
          </label>

          <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right">分享覆盖</span>
            <div class="flex flex-col sm:flex-row gap-2">
              <input
                v-model="form.shareHost"
                type="text"
                placeholder="可选 NAT / CDN 域名（更多端点请用 Host 覆写页签）"
                class="flex-1 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
              />
              <input
                v-model.number="form.sharePort"
                type="number"
                min="0"
                max="65535"
                placeholder="端口(0=同上)"
                class="w-full sm:w-32 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg font-mono focus:border-line-strong focus:outline-none"
              />
            </div>
          </div>
        </div>

        <!-- TAB: protocol -->
        <div v-else-if="activeModalTab === 'protocol'" class="space-y-3">
          <template v-if="form.protocol === 'vless'">
            <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">Decryption</span>
              <input v-model="form.decryption" type="text" placeholder="none" class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
            </label>
            <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">Encryption</span>
              <input v-model="form.encryption" type="text" placeholder="none（分享链接加密参数）" class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
            </label>
            <label v-if="form.network === 'tcp' && (form.security === 'tls' || form.security === 'reality')" class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">Vision Testseed</span>
              <input v-model="form.testseedText" type="text" placeholder="可选 4 个整数，如 900,500,900,256" class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
            </label>
            <InboundFallbacksEditor
              v-if="form.network === 'tcp' && (form.security === 'tls' || form.security === 'reality')"
              v-model="form.fallbacks"
            />
          </template>

          <template v-else-if="form.protocol === 'trojan'">
            <InboundFallbacksEditor
              v-if="form.network === 'tcp' && (form.security === 'tls' || form.security === 'reality')"
              v-model="form.fallbacks"
            />
            <p v-else class="text-fg-muted py-2">
              端口回落（Fallbacks）仅在传输层为 TCP 且安全层为 TLS / REALITY 时生效。
            </p>
          </template>

          <template v-else-if="form.protocol === 'shadowsocks'">
            <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">加密方式</span>
              <Select v-model="form.method">
                <SelectTrigger size="sm">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem v-for="opt in SS_METHOD_OPTIONS" :key="opt.value" :value="opt.value">
                    {{ opt.label }}
                  </SelectItem>
                </SelectContent>
              </Select>
            </div>
            <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">服务端密码</span>
              <input v-model="form.password" type="text" placeholder="留空自动生成（SS2022 自动生成 Base64 PSK）" class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
            </label>
            <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">传输网络</span>
              <Select v-model="form.ssNetwork">
                <SelectTrigger size="sm">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem v-for="opt in SS_NETWORK_OPTIONS" :key="opt.value" :value="opt.value">
                    {{ opt.label }}
                  </SelectItem>
                </SelectContent>
              </Select>
            </div>
            <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">IV Check</span>
              <Switch v-model="form.ivCheck" aria-label="启用 Shadowsocks IV 检查" />
            </div>
          </template>

          <template v-else-if="form.protocol === 'wireguard'">
            <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">SecretKey</span>
              <div class="flex gap-1.5">
                <input v-model="form.wgSecretKey" type="text" placeholder="留空由 Master 自动生成 Curve25519 私钥" class="flex-1 h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
                <button type="button" class="inline-flex h-8 px-2.5 items-center rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:bg-hover hover:text-fg" :disabled="generatingWgKeys" @click="generateWireguardKeys">
                  {{ generatingWgKeys ? '生成中...' : '生成密钥' }}
                </button>
              </div>
            </div>
            <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">PublicKey</span>
              <input v-model="form.wgPublicKey" type="text" readonly placeholder="保存或点击生成密钥后自动派生" class="w-full h-8 px-3 rounded-md border border-line bg-inset/60 text-xs font-mono text-fg-muted" />
            </label>
            <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">虚拟子网 / MTU</span>
              <div class="flex flex-wrap gap-2">
                <input v-model="form.wgSubnetIp" type="text" placeholder="10.0.0.0" class="w-32 h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
                <input v-model.number="form.wgSubnetCidr" type="number" min="1" max="32" class="w-16 h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
                <input v-model.number="form.wgMtu" type="number" min="500" max="9000" placeholder="MTU" class="w-24 h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
              </div>
            </div>
            <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">DNS / noKernelTun</span>
              <div class="flex flex-wrap items-center gap-3">
                <input v-model="form.wgDns" type="text" placeholder="1.1.1.1, 1.0.0.1" class="flex-1 min-w-[180px] h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
                <label class="inline-flex items-center gap-2 text-fg-muted cursor-pointer">
                  <Switch v-model="form.wgNoKernelTun" />
                  <span>noKernelTun</span>
                </label>
              </div>
            </label>

            <div class="rounded-md border border-line bg-inset/50 p-3 space-y-2">
              <div class="flex flex-wrap items-center justify-between gap-2">
                <span class="font-medium text-fg">对端 Peers（留空保存时自动生成 1 个可用 Peer）</span>
                <button type="button" class="inline-flex h-7 px-2.5 items-center gap-1 whitespace-nowrap shrink-0 rounded-md border border-line text-xs text-fg hover:bg-hover" @click="addWireguardPeer">
                  <Plus class="h-3.5 w-3.5" /> 添加 Peer
                </button>
              </div>
              <div v-for="(peer, idx) in form.wgPeers" :key="idx" class="rounded border border-line bg-elevated-card p-2 space-y-1.5">
                <div class="flex items-center justify-between">
                  <span class="text-[11px] text-fg-muted">Peer #{{ idx + 1 }}</span>
                  <button type="button" class="p-1 text-status-danger hover:bg-status-danger-bg rounded" @click="form.wgPeers.splice(idx, 1)">
                    <Trash2 class="h-3 w-3" />
                  </button>
                </div>
                <div class="grid grid-cols-1 sm:grid-cols-3 gap-2">
                  <input v-model="peer.publicKey" type="text" placeholder="Peer PublicKey" class="h-7 px-2 rounded border border-line bg-inset text-xs font-mono text-fg" />
                  <input
                    :value="(peer.allowedIPs || []).join(',')"
                    type="text"
                    placeholder="AllowedIPs (如 10.0.0.2/32)"
                    class="h-7 px-2 rounded border border-line bg-inset text-xs font-mono text-fg"
                    @input="peer.allowedIPs = splitCommaList(($event.target as HTMLInputElement).value)"
                  />
                  <input v-model.number="peer.keepAlive" type="number" min="0" placeholder="KeepAlive (s)" class="h-7 px-2 rounded border border-line bg-inset text-xs font-mono text-fg" />
                </div>
              </div>
            </div>
          </template>

          <template v-else-if="form.protocol === 'mixed'">
            <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">认证模式</span>
              <Select v-model="form.mixedAuth">
                <SelectTrigger size="sm">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem v-for="opt in MIXED_AUTH_OPTIONS" :key="opt.value" :value="opt.value">
                    {{ opt.label }}
                  </SelectItem>
                </SelectContent>
              </Select>
            </div>
            <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">UDP 转发</span>
              <div class="flex items-center gap-3">
                <Switch v-model="form.mixedUdp" class="shrink-0" />
                <input v-if="form.mixedUdp" v-model="form.mixedIp" type="text" placeholder="UDP 监听 IP (如 127.0.0.1)" class="flex-1 min-w-0 h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
              </div>
            </div>
            <div v-if="form.mixedAuth === 'password'" class="rounded-md border border-line bg-inset/50 p-3 space-y-2">
              <div class="flex flex-wrap items-center justify-between gap-2">
                <span class="font-medium text-fg">认证账号列表</span>
                <button type="button" class="inline-flex h-7 px-2.5 items-center gap-1 whitespace-nowrap shrink-0 rounded-md border border-line text-xs text-fg hover:bg-hover" @click="form.mixedAccounts.push({ user: '', pass: '' })">
                  <Plus class="h-3.5 w-3.5" /> 添加账号
                </button>
              </div>
              <div v-for="(acc, idx) in form.mixedAccounts" :key="idx" class="flex items-center gap-2">
                <input v-model="acc.user" type="text" placeholder="用户名" class="flex-1 min-w-0 h-7 px-2 rounded border border-line bg-inset text-xs font-mono text-fg" />
                <input v-model="acc.pass" type="text" placeholder="密码" class="flex-1 min-w-0 h-7 px-2 rounded border border-line bg-inset text-xs font-mono text-fg" />
                <button type="button" class="p-1 shrink-0 text-status-danger hover:bg-status-danger-bg rounded" @click="form.mixedAccounts.splice(idx, 1)">
                  <Trash2 class="h-3.5 w-3.5" />
                </button>
              </div>
            </div>
          </template>

          <template v-else-if="form.protocol === 'http'">
            <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">透明代理模式</span>
              <Switch v-model="form.httpAllowTransparent" aria-label="允许透明代理" />
            </div>
            <div class="rounded-md border border-line bg-inset/50 p-3 space-y-2">
              <div class="flex flex-wrap items-center justify-between gap-2">
                <span class="font-medium text-fg">Basic 认证账号（可选，留空为无认证）</span>
                <button type="button" class="inline-flex h-7 px-2.5 items-center gap-1 whitespace-nowrap shrink-0 rounded-md border border-line text-xs text-fg hover:bg-hover" @click="form.httpAccounts.push({ user: '', pass: '' })">
                  <Plus class="h-3.5 w-3.5" /> 添加账号
                </button>
              </div>
              <div v-for="(acc, idx) in form.httpAccounts" :key="idx" class="flex items-center gap-2">
                <input v-model="acc.user" type="text" placeholder="用户名" class="flex-1 min-w-0 h-7 px-2 rounded border border-line bg-inset text-xs font-mono text-fg" />
                <input v-model="acc.pass" type="text" placeholder="密码" class="flex-1 min-w-0 h-7 px-2 rounded border border-line bg-inset text-xs font-mono text-fg" />
                <button type="button" class="p-1 shrink-0 text-status-danger hover:bg-status-danger-bg rounded" @click="form.httpAccounts.splice(idx, 1)">
                  <Trash2 class="h-3.5 w-3.5" />
                </button>
              </div>
            </div>
          </template>

          <template v-else-if="form.protocol === 'dokodemo-door'">
            <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">目标地址</span>
              <input v-model="form.tunnelAddress" type="text" placeholder="转发目的地 IP/域名（TProxy 模式可留空）" class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
            </label>
            <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">目标端口</span>
              <input v-model.number="form.tunnelPort" type="number" min="0" max="65535" class="w-32 h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
            </label>
            <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">网络类型</span>
              <Select v-model="form.tunnelNetwork">
                <SelectTrigger size="sm">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem v-for="opt in SS_NETWORK_OPTIONS" :key="opt.value" :value="opt.value">
                    {{ opt.label }}
                  </SelectItem>
                </SelectContent>
              </Select>
            </div>
            <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">FollowRedirect</span>
              <div class="flex items-center gap-2">
                <Switch v-model="form.tunnelFollowRedirect" />
                <span class="text-[11px] text-fg-muted">配合「高级 / 预览」页签下的 Sockopt TProxy 使用</span>
              </div>
            </div>
          </template>

          <template v-else-if="form.protocol === 'hysteria2'">
            <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">上行带宽</span>
              <div class="flex items-center gap-2">
                <input v-model.number="form.hy2UpMbps" type="number" min="0" class="w-32 h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
                <span class="text-[11px] text-fg-muted">Mbps（0 不限 / BBR）</span>
              </div>
            </label>
            <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">下行带宽</span>
              <div class="flex items-center gap-2">
                <input v-model.number="form.hy2DownMbps" type="number" min="0" class="w-32 h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
                <span class="text-[11px] text-fg-muted">Mbps（0 不限 / BBR）</span>
              </div>
            </label>
            <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">混淆模式</span>
              <Select
                :model-value="form.hy2ObfsType || NONE_SENTINEL"
                @update:model-value="(val) => { form.hy2ObfsType = (val === NONE_SENTINEL ? '' : String(val ?? '')) as typeof form.hy2ObfsType; }"
              >
                <SelectTrigger size="sm">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem
                    v-for="opt in HY2_OBFS_OPTIONS"
                    :key="opt.value || NONE_SENTINEL"
                    :value="opt.value || NONE_SENTINEL"
                  >
                    {{ opt.label }}
                  </SelectItem>
                </SelectContent>
              </Select>
            </div>
            <label v-if="form.hy2ObfsType === 'salamander'" class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">混淆密码</span>
              <input v-model="form.hy2ObfsPassword" type="text" placeholder="填写客户端一致的 Salamander 密钥" class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
            </label>
            <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">UDP 端口跳跃</span>
              <input v-model="form.hy2PortHopping" type="text" placeholder="如 20000-30000（Linux nftables，自动写入 mport=）" class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
            </label>
            <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">忽略客户端带宽</span>
              <div class="flex flex-wrap items-center gap-2.5">
                <Switch v-model="form.hy2IgnoreClientBandwidth" aria-label="忽略客户端上报带宽" />
                <span class="text-[11px] text-fg-muted">强制使用服务端 Brutal / BBR 速率控制</span>
              </div>
            </div>
          </template>

          <template v-else-if="form.protocol === 'tuic'">
            <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">拥塞控制</span>
              <Select
                :model-value="form.tuicCongestionControl"
                @update:model-value="(val) => { form.tuicCongestionControl = String(val) as typeof form.tuicCongestionControl; }"
              >
                <SelectTrigger size="sm">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem v-for="opt in TUIC_CC_OPTIONS" :key="opt.value" :value="opt.value">
                    {{ opt.label }}
                  </SelectItem>
                </SelectContent>
              </Select>
            </div>
            <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">0-RTT 握手</span>
              <Switch v-model="form.tuicZeroRttHandshake" aria-label="开启 0-RTT 握手加速" />
            </div>
          </template>
        </div>

        <!-- TAB: transport -->
        <div v-else-if="activeModalTab === 'transport' && currentCap.canTransport" class="space-y-3">
          <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right">传输协议</span>
            <Select
              :model-value="form.network"
              @update:model-value="(val) => { form.network = String(val) as typeof form.network; }"
            >
              <SelectTrigger size="sm">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem v-for="opt in NETWORK_OPTIONS" :key="opt.value" :value="opt.value">
                  {{ opt.label }}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>

          <template v-if="form.network === 'tcp'">
            <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">ProxyProtocol</span>
              <Switch v-model="form.tcpAcceptProxyProtocol" aria-label="acceptProxyProtocol" />
            </div>
            <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">HTTP 伪装</span>
              <Switch v-model="form.tcpHttpHeader" aria-label="启用 TCP HTTP 头伪装" />
            </div>
            <template v-if="form.tcpHttpHeader">
              <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">请求 Path</span>
                <input v-model="form.tcpHttpPath" type="text" placeholder="/,/api" class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
              </label>
              <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">请求 Host</span>
                <input v-model="form.tcpHttpHost" type="text" placeholder="逗号分隔，如 www.example.com" class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
              </label>
            </template>
          </template>

          <template v-else-if="form.network === 'kcp'">
            <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">伪装类型</span>
              <Select v-model="form.kcpHeaderType">
                <SelectTrigger size="sm">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem v-for="opt in KCP_HEADER_OPTIONS" :key="opt.value" :value="opt.value">
                    {{ opt.label }}
                  </SelectItem>
                </SelectContent>
              </Select>
            </div>
            <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">Seed 密钥</span>
              <input v-model="form.kcpSeed" type="text" placeholder="可选混淆密码" class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
            </label>
            <div class="grid grid-cols-2 sm:grid-cols-4 gap-2">
              <label class="space-y-1"><span class="text-[11px] text-fg-muted">MTU</span><input v-model.number="form.kcpMtu" type="number" class="w-full h-8 px-2 rounded border border-line bg-inset text-xs font-mono text-fg" /></label>
              <label class="space-y-1"><span class="text-[11px] text-fg-muted">TTI (ms)</span><input v-model.number="form.kcpTti" type="number" class="w-full h-8 px-2 rounded border border-line bg-inset text-xs font-mono text-fg" /></label>
              <label class="space-y-1"><span class="text-[11px] text-fg-muted">上行 Mbps</span><input v-model.number="form.kcpUplinkCapacity" type="number" class="w-full h-8 px-2 rounded border border-line bg-inset text-xs font-mono text-fg" /></label>
              <label class="space-y-1"><span class="text-[11px] text-fg-muted">下行 Mbps</span><input v-model.number="form.kcpDownlinkCapacity" type="number" class="w-full h-8 px-2 rounded border border-line bg-inset text-xs font-mono text-fg" /></label>
            </div>
            <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">BBR 拥塞控制</span>
              <Switch v-model="form.kcpCongestion" />
            </div>
          </template>

          <template v-else-if="form.network === 'ws'">
            <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">WS Path</span>
              <input v-model="form.wsPath" type="text" class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
            </label>
            <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">WS Host</span>
              <input v-model="form.wsHost" type="text" placeholder="可选" class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg" />
            </label>
            <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">ProxyProtocol / 心跳</span>
              <div class="flex flex-wrap items-center gap-3">
                <Switch v-model="form.wsAcceptProxyProtocol" />
                <span class="text-fg-muted">heartbeatPeriod(s):</span>
                <input v-model.number="form.wsHeartbeatPeriod" type="number" min="0" class="w-24 h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
              </div>
            </div>
            <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-start gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right pt-1.5">自定义 Headers</span>
              <textarea v-model="form.wsHeadersText" rows="2" placeholder="每行一条 Header: Value" class="w-full px-3 py-1.5 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
            </label>
          </template>

          <template v-else-if="form.network === 'grpc'">
            <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">ServiceName</span>
              <input v-model="form.grpcServiceName" type="text" class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
            </label>
            <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">Authority</span>
              <input v-model="form.grpcAuthority" type="text" placeholder="可选 HTTP/2 :authority" class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
            </label>
            <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">MultiMode / 超时</span>
              <div class="flex flex-wrap items-center gap-3">
                <Switch v-model="form.grpcMultiMode" />
                <input v-model.number="form.grpcIdleTimeout" type="number" min="0" placeholder="idle(s)" class="w-24 h-8 px-2 rounded border border-line bg-inset text-xs font-mono text-fg" />
                <input v-model.number="form.grpcHealthCheckTimeout" type="number" min="0" placeholder="health(s)" class="w-24 h-8 px-2 rounded border border-line bg-inset text-xs font-mono text-fg" />
              </div>
            </div>
          </template>

          <template v-else-if="form.network === 'xhttp'">
            <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">XHTTP Path</span>
              <input v-model="form.xhttpPath" type="text" class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
            </label>
            <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">XHTTP Host</span>
              <input v-model="form.xhttpHost" type="text" placeholder="可选" class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg" />
            </label>
            <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">XHTTP Mode</span>
              <Select v-model="form.xhttpMode">
                <SelectTrigger size="sm">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem v-for="opt in XHTTP_MODE_OPTIONS" :key="opt.value" :value="opt.value">
                    {{ opt.label }}
                  </SelectItem>
                </SelectContent>
              </Select>
            </div>
            <div class="grid grid-cols-1 sm:grid-cols-3 gap-2">
              <label class="space-y-1"><span class="text-[11px] text-fg-muted">scMaxEachPostBytes</span><input v-model="form.xhttpScMaxEachPostBytes" type="text" placeholder="如 1000000" class="w-full h-8 px-2 rounded border border-line bg-inset text-xs font-mono text-fg" /></label>
              <label class="space-y-1"><span class="text-[11px] text-fg-muted">scMinPostsIntervalMs</span><input v-model="form.xhttpScMinPostsIntervalMs" type="text" placeholder="如 30" class="w-full h-8 px-2 rounded border border-line bg-inset text-xs font-mono text-fg" /></label>
              <label class="space-y-1"><span class="text-[11px] text-fg-muted">xPaddingBytes</span><input v-model="form.xhttpPaddingBytes" type="text" placeholder="如 100-1000" class="w-full h-8 px-2 rounded border border-line bg-inset text-xs font-mono text-fg" /></label>
            </div>
            <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">noGRPCHeader</span>
              <Switch v-model="form.xhttpNoGrpcHeader" />
            </div>
            <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-start gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right pt-1.5">自定义 Headers</span>
              <textarea v-model="form.xhttpHeadersText" rows="2" placeholder="每行一条 Header: Value" class="w-full px-3 py-1.5 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
            </label>
          </template>

          <template v-else-if="form.network === 'httpupgrade'">
            <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">Path</span>
              <input v-model="form.httpupgradePath" type="text" class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
            </label>
            <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">Host</span>
              <input v-model="form.httpupgradeHost" type="text" placeholder="可选（CDN 回源域名）" class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg" />
            </label>
            <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">ProxyProtocol</span>
              <Switch v-model="form.httpupgradeAcceptProxyProtocol" />
            </div>
            <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-start gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right pt-1.5">自定义 Headers</span>
              <textarea v-model="form.httpupgradeHeadersText" rows="2" placeholder="每行一条 Header: Value" class="w-full px-3 py-1.5 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
            </label>
          </template>

          <InboundSockoptSection v-model="form.sockopt" :network="form.network" />
        </div>

        <!-- TAB: security -->
        <div v-else-if="activeModalTab === 'security' && currentCap.canSecurity" class="space-y-3">
          <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right">安全层</span>
            <Select
              :model-value="form.security"
              @update:model-value="(val) => { form.security = String(val) as typeof form.security; }"
            >
              <SelectTrigger size="sm">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem v-for="opt in allowedSecurityOptions" :key="opt.value" :value="opt.value">
                  {{ opt.label }}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>

          <div
            v-if="(form.security === 'tls' || form.security === 'reality') && form.network === 'tcp'"
            class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5"
          >
            <span class="text-fg-muted sm:text-right">SNI 复用</span>
            <div class="flex flex-wrap items-center gap-2.5">
              <Switch v-model="form.sniMux" aria-label="开启同端口 TCP SNI 复用" />
              <span class="text-[11px] text-fg-muted">允许同主机多个 TLS / REALITY 入站共用 443 端口</span>
            </div>
          </div>

          <template v-if="form.security === 'tls'">
            <div class="border-t border-line pt-3 space-y-3">
              <div
                v-if="currentCap.supportsSelfSignedTls"
                class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5"
              >
                <span class="text-fg-muted sm:text-right">跳过验证 / 自签</span>
                <div class="flex flex-wrap items-center gap-2.5">
                  <Switch v-model="form.tlsAllowInsecure" aria-label="允许跳过证书验证 / 自签模式" />
                  <span class="text-[11px] text-fg-muted">留空证书路径时自动生成 ECDSA 自签证书</span>
                </div>
              </div>

              <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">已签发证书</span>
                <div class="space-y-1">
                  <Select
                    :model-value="selectedTlsCertDomain || MANUAL_CERT_SENTINEL"
                    @update:model-value="(val) => handleTlsCertSelect(val === MANUAL_CERT_SENTINEL ? '' : String(val ?? ''))"
                  >
                    <SelectTrigger size="sm">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem
                        v-for="opt in formWorkerCertOptions"
                        :key="opt.value || MANUAL_CERT_SENTINEL"
                        :value="opt.value || MANUAL_CERT_SENTINEL"
                      >
                        {{ opt.label }}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                  <div class="flex flex-wrap items-center justify-between gap-2 text-[11px]">
                    <span class="text-fg-muted">
                      {{ (formWorker?.certs?.length || 0) > 0 ? `主机已有 ${formWorker?.certs?.length} 张托管证书` : '暂无托管证书，可下方申请或集中签发' }}
                    </span>
                    <button
                      type="button"
                      class="text-sky-600 dark:text-sky-400 hover:underline"
                      @click="emit('open-cloudflare-certs')"
                    >
                      Cloudflare DNS-01 泛域名签发 →
                    </button>
                  </div>
                </div>
              </div>

              <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">ServerName</span>
                <input v-model="form.tlsServerName" type="text" placeholder="bing.com" class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg" />
              </label>

              <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">ALPN / uTLS</span>
                <div class="grid grid-cols-1 sm:grid-cols-2 gap-2">
                  <input v-model="form.tlsAlpn" type="text" placeholder="h2,http/1.1" class="h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
                  <Select v-model="form.tlsFingerprint">
                    <SelectTrigger size="sm">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem v-for="opt in FINGERPRINT_OPTIONS" :key="opt.value" :value="opt.value">
                        {{ opt.label }}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                </div>
              </div>

              <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">TLS 版本范围</span>
                <div class="grid grid-cols-2 gap-2">
                  <Select
                    :model-value="form.tlsMinVersion || AUTO_TLS_SENTINEL"
                    @update:model-value="(val) => { form.tlsMinVersion = val === AUTO_TLS_SENTINEL ? '' : String(val ?? ''); }"
                  >
                    <SelectTrigger size="sm">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem
                        v-for="opt in TLS_VERSION_OPTIONS"
                        :key="opt.value || AUTO_TLS_SENTINEL"
                        :value="opt.value || AUTO_TLS_SENTINEL"
                      >
                        {{ opt.label }}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                  <Select
                    :model-value="form.tlsMaxVersion || AUTO_TLS_SENTINEL"
                    @update:model-value="(val) => { form.tlsMaxVersion = val === AUTO_TLS_SENTINEL ? '' : String(val ?? ''); }"
                  >
                    <SelectTrigger size="sm">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem
                        v-for="opt in TLS_VERSION_OPTIONS"
                        :key="opt.value || AUTO_TLS_SENTINEL"
                        :value="opt.value || AUTO_TLS_SENTINEL"
                      >
                        {{ opt.label }}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                </div>
              </div>

              <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">CipherSuites</span>
                <input v-model="form.tlsCipherSuites" type="text" placeholder="可选加密套件列表" class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
              </div>

              <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">安全开关 / OCSP</span>
                <div class="flex flex-wrap items-center gap-3">
                  <label class="inline-flex items-center gap-2 text-fg-muted cursor-pointer">
                    <Switch v-model="form.tlsRejectUnknownSni" />
                    <span>拒绝未知 SNI</span>
                  </label>
                  <span class="text-fg-muted">OCSP Stapling (s):</span>
                  <input v-model.number="form.tlsOcspStapling" type="number" min="0" class="w-24 h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
                </div>
              </div>

              <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">证书输入方式</span>
                <div class="inline-flex rounded-md border border-line bg-inset p-0.5 w-fit">
                  <button type="button" class="px-2.5 py-1 rounded text-[11px] font-medium" :class="form.tlsCertMode === 'file' ? 'bg-active text-fg' : 'text-fg-muted'" @click="form.tlsCertMode = 'file'">证书文件路径</button>
                  <button type="button" class="px-2.5 py-1 rounded text-[11px] font-medium" :class="form.tlsCertMode === 'content' ? 'bg-active text-fg' : 'text-fg-muted'" @click="form.tlsCertMode = 'content'">直接粘贴 PEM 内容</button>
                </div>
              </div>

              <template v-if="form.tlsCertMode === 'file'">
                <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                  <span class="text-fg-muted sm:text-right">证书路径</span>
                  <input v-model="form.tlsCertFile" type="text" placeholder="留空自动自签，如 ./certs/example.com/fullchain.pem" class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
                </label>
                <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                  <span class="text-fg-muted sm:text-right">私钥路径</span>
                  <input v-model="form.tlsKeyFile" type="text" placeholder="留空自动自签，如 ./certs/example.com/privkey.pem" class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
                </label>
              </template>
              <template v-else>
                <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-start gap-x-4 gap-y-1.5">
                  <span class="text-fg-muted sm:text-right pt-1.5">证书 PEM</span>
                  <textarea v-model="form.tlsCertPem" rows="3" placeholder="-----BEGIN CERTIFICATE-----" class="w-full px-3 py-1.5 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
                </label>
                <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-start gap-x-4 gap-y-1.5">
                  <span class="text-fg-muted sm:text-right pt-1.5">私钥 PEM</span>
                  <textarea v-model="form.tlsKeyPem" rows="3" placeholder="-----BEGIN PRIVATE KEY-----" class="w-full px-3 py-1.5 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
                </label>
              </template>

              <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">ECH ServerKeys</span>
                <input v-model="form.tlsEchServerKeys" type="text" placeholder="可选 Encrypted Client Hello 服务端密钥" class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
              </label>
              <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">ECH ConfigList</span>
                <input v-model="form.tlsEchConfigList" type="text" placeholder="可选分享链接 ech= 参数" class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
              </label>

              <div class="modal-section-card rounded-md p-3.5 space-y-2.5">
                <div class="flex flex-wrap items-center justify-between gap-2">
                  <span class="font-medium text-fg">一键申请 Let's Encrypt 证书（HTTP-01 · 80 端口）</span>
                  <span class="text-[11px] text-fg-muted font-mono">./certs/{domain}/</span>
                </div>
                <div class="grid grid-cols-1 sm:grid-cols-12 gap-2">
                  <input v-model="issueCertDomain" type="text" placeholder="已解析到该主机的域名（如 cdn.example.com）" class="sm:col-span-5 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg" />
                  <input v-model="issueCertEmail" type="email" placeholder="通知邮箱（可选）" class="sm:col-span-4 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg" />
                  <button type="button" class="sm:col-span-3 inline-flex h-8 px-3 items-center justify-center rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover disabled:opacity-50" :disabled="issuingCert || !form.workerId" @click="issueWorkerCert">
                    {{ issuingCert ? '签发中...' : '一键申请证书' }}
                  </button>
                </div>
              </div>
            </div>
          </template>

          <template v-else-if="form.security === 'reality'">
            <div class="border-t border-line pt-3 space-y-3">
              <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">调试 / xver</span>
                <div class="flex flex-wrap items-center gap-3">
                  <label class="inline-flex items-center gap-2 text-fg-muted cursor-pointer">
                    <Switch v-model="form.realityShow" />
                    <span>Show 握手日志</span>
                  </label>
                  <span class="text-fg-muted">xver:</span>
                  <input v-model.number="form.realityXver" type="number" min="0" max="2" class="w-20 h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
                </div>
              </div>

              <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">回落目标 (Dest)</span>
                <div class="flex flex-wrap gap-1.5">
                  <input v-model="form.realityDest" type="text" placeholder="www.microsoft.com:443" class="w-full sm:w-auto sm:flex-1 sm:min-w-[180px] h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
                  <button
                    type="button"
                    class="inline-flex h-8 px-2.5 items-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg disabled:opacity-50"
                    :disabled="scanningReality"
                    @click="scanSingleRealityTarget"
                  >
                    <Radar class="h-3.5 w-3.5" />
                    {{ scanningReality ? '探测中' : '探测' }}
                  </button>
                  <button
                    type="button"
                    class="inline-flex h-8 px-2.5 items-center gap-1 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-medium text-fg hover:bg-hover"
                    @click="showScannerModal = true"
                  >
                    <Search class="h-3.5 w-3.5" />
                    发现目标
                  </button>
                </div>
              </div>

              <div
                v-if="realityScanResult"
                class="sm:ml-[136px] rounded-md border p-2.5 text-[11px] space-y-1"
                :class="realityScanResult.feasible ? 'border-status-success-border bg-status-success-bg/50' : 'border-status-warning-border bg-status-warning-bg/50'"
              >
                <div class="flex items-center justify-between font-medium">
                  <span>{{ realityScanResult.feasible ? '✅ 符合 REALITY 握手要求' : `⚠️ ${realityScanResult.reason || '不推荐作为伪装目标'}` }}</span>
                  <span class="font-mono">{{ realityScanResult.latencyMs }} ms</span>
                </div>
                <div class="font-mono text-fg-muted flex flex-wrap gap-x-3 gap-y-0.5">
                  <span>TLS: {{ realityScanResult.tlsVersion || '-' }}</span>
                  <span>ALPN: {{ realityScanResult.alpn || '-' }}</span>
                  <span>Curve: {{ realityScanResult.curveID || '-' }}</span>
                  <span>证书链: {{ realityScanResult.certChainBytes }} B</span>
                </div>
              </div>

              <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">ServerNames</span>
                <input v-model="form.realityServerNames" type="text" placeholder="www.microsoft.com（逗号分隔）" class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
              </label>

              <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">密钥对操作</span>
                <div>
                  <button type="button" class="inline-flex h-7 px-2.5 items-center rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg disabled:opacity-50" :disabled="generatingKeys" @click="generateRealityKeys">
                    {{ generatingKeys ? '生成中...' : '一键生成 X25519 密钥对' }}
                  </button>
                </div>
              </div>

              <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">PrivateKey</span>
                <input v-model="form.realityPrivateKey" type="text" placeholder="留空自动生成" class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
              </label>

              <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">PublicKey</span>
                <input v-model="form.realityPublicKey" type="text" placeholder="留空自动生成" class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
              </label>

              <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">ShortIds</span>
                <div class="flex gap-1.5">
                  <input v-model="form.realityShortIds" type="text" placeholder="留空自动生成（逗号分隔）" class="flex-1 h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
                  <button type="button" class="inline-flex h-8 px-2.5 items-center rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:bg-hover hover:text-fg shrink-0" @click="generateRandomShortId">
                    随机
                  </button>
                </div>
              </div>

              <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">Fingerprint</span>
                <Select v-model="form.realityFingerprint">
                  <SelectTrigger size="sm">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem v-for="opt in FINGERPRINT_OPTIONS" :key="opt.value" :value="opt.value">
                      {{ opt.label }}
                    </SelectItem>
                  </SelectContent>
                </Select>
              </div>

              <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">SpiderX</span>
                <input v-model="form.realitySpiderX" type="text" class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
              </label>

              <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">客户端约束</span>
                <div class="grid grid-cols-1 sm:grid-cols-3 gap-2">
                  <input v-model.number="form.realityMaxTimeDiff" type="number" min="0" placeholder="maxTimediff(ms)" class="h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
                  <input v-model="form.realityMinClientVer" type="text" placeholder="minClientVer" class="h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
                  <input v-model="form.realityMaxClientVer" type="text" placeholder="maxClientVer" class="h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
                </div>
              </div>

              <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">ML-DSA-65 Seed</span>
                <input v-model="form.realityMldsa65Seed" type="text" placeholder="可选后量子认证种子" class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
              </label>
              <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">ML-DSA-65 Verify</span>
                <input v-model="form.realityMldsa65Verify" type="text" placeholder="可选后量子公钥 (pqv=)" class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
              </label>
            </div>
          </template>

          <div v-else class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right">说明</span>
            <p class="text-fg-muted">当前入站未开启 TLS / REALITY 加密安全层。</p>
          </div>
        </div>

        <!-- TAB: sniffing -->
        <div v-else-if="activeModalTab === 'sniffing' && currentCap.canSniffing" class="space-y-3">
          <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right">开启流量嗅探</span>
            <Switch v-model="form.sniffingEnabled" aria-label="开启流量嗅探 (Sniffing)" />
          </div>
          <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right">destOverride</span>
            <div class="flex flex-wrap gap-2">
              <button
                v-for="dest in SNIFFING_DEST_OPTIONS"
                :key="dest"
                type="button"
                class="px-2.5 py-1 rounded border text-[11px] font-mono transition-colors"
                :class="form.sniffDestOverride.includes(dest) ? 'border-accent bg-accent/15 text-fg font-medium' : 'border-line bg-inset text-fg-muted'"
                @click="toggleSniffDest(dest)"
              >
                {{ dest }}
              </button>
            </div>
          </div>
          <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right">嗅探模式</span>
            <div class="flex flex-wrap items-center gap-4">
              <label class="inline-flex items-center gap-2 text-fg-muted cursor-pointer">
                <Switch v-model="form.sniffMetadataOnly" />
                <span>metadataOnly</span>
              </label>
              <label class="inline-flex items-center gap-2 text-fg-muted cursor-pointer">
                <Switch v-model="form.sniffRouteOnly" />
                <span>routeOnly</span>
              </label>
            </div>
          </div>
          <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right">排除域名</span>
            <input v-model="form.sniffDomainsExcluded" type="text" placeholder="逗号分隔，如 courier.push.apple.com" class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg" />
          </label>
        </div>

        <!-- TAB: advanced -->
        <div v-else-if="activeModalTab === 'advanced'" class="space-y-3">
          <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right">跨机中转出口</span>
            <Select
              :model-value="form.relayTargetWorkerId || DEFAULT_RELAY_SENTINEL"
              @update:model-value="(val) => { form.relayTargetWorkerId = val === DEFAULT_RELAY_SENTINEL ? '' : String(val ?? ''); }"
            >
              <SelectTrigger size="sm">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem
                  v-for="opt in relayTargetOptions"
                  :key="opt.value || DEFAULT_RELAY_SENTINEL"
                  :value="opt.value || DEFAULT_RELAY_SENTINEL"
                >
                  {{ opt.label }}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-start gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right pt-0.5">编排说明</span>
            <p v-if="form.relayTargetWorkerId" class="text-[11px] text-sky-600 dark:text-sky-400 leading-relaxed">
              保存后将为目标主机自动检查/创建内部 VLESS+REALITY 落地入站，并把当前入站所有流量定向中转至该主机。
            </p>
            <p v-else class="text-[11px] text-fg-muted leading-relaxed">
              选择其他在线主机即可一键组建双机链式落地中转；保留默认则按该主机的出站及路由规则处理流量。
            </p>
          </div>

          <InboundSockoptSection
            v-if="!currentCap.canTransport && (form.protocol === 'dokodemo-door' || form.protocol === 'wireguard')"
            v-model="form.sockopt"
            :network="form.network"
          />

          <div class="border-t border-line pt-3 space-y-2">
            <div class="flex items-center justify-between">
              <span class="font-medium text-fg">下发负载 JSON 预览</span>
              <button
                type="button"
                class="text-[11px] text-sky-600 dark:text-sky-400 hover:underline"
                @click="showJsonPreview = !showJsonPreview"
              >
                {{ showJsonPreview ? '收起 JSON' : '展开实时 JSON' }}
              </button>
            </div>
            <pre v-if="showJsonPreview" class="max-h-60 overflow-auto rounded-md border border-line bg-inset p-3 text-[11px] font-mono text-fg-muted leading-relaxed">{{ previewPayloadJson }}</pre>
          </div>
        </div>
        </div>
      </div>

      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)">取消</Button>
        <Button :disabled="savingInbound" type="button" variant="primary" @click="submitInbound">
          <Loader2 v-if="savingInbound" class="h-3.5 w-3.5 animate-spin shrink-0" />
          <span>{{ savingInbound ? '保存并下发中...' : '保存并同步节点' }}</span>
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>

  <RealityScannerModal
    :show="showScannerModal"
    :mldsa65-enabled="Boolean(form.realityMldsa65Seed.trim() || form.realityMldsa65Verify.trim())"
    @update:show="(v) => { showScannerModal = v; }"
    @pick="applyPickedRealityTarget"
    @flash="(m, e) => emit('flash', m, e)"
  />
</template>

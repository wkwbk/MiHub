export interface AgentConfig {
  enabled: boolean;
  endpoint: string;
  hasToken: boolean;
  workerToken?: string;
  githubProxy?: string;
}

export interface ProbeCoreInfo {
  Engine: string;
  Path: string;
  Source: string;
  Version?: string;
}

export interface ProbeCoreEntry {
  engine: 'sing-box' | 'xray' | string;
  repo: string;
  detected: ProbeCoreInfo;
  activeVersion?: string;
  installedVersions: string[];
}

export interface ProbeCoreRelease {
  tag: string;
  name?: string;
  prerelease: boolean;
  publishedAt?: string;
  installed: boolean;
}

export interface ProbeCoresStatus {
  success: boolean;
  engines?: Record<string, ProbeCoreEntry>;
  githubProxy?: string;
  hasGithubToken?: boolean;
  envGithubToken?: boolean;
  error?: string;
}

export interface HealthInfo {
  success: boolean;
  version?: string;
  uptimeSeconds?: number;
  workersTotal?: number;
  workersOnline?: number;
  inboundsTotal?: number;
  usersTotal?: number;
  hostsTotal?: number;
  globalOutboundsTotal?: number;
  routingProfilesTotal?: number;
  balancersTotal?: number;
  probeCore?: string;
  probeCorePath?: string;
  probeCoreSource?: string;
  probeCores?: Record<string, ProbeCoreInfo>;
  error?: string;
}

export interface WorkerMetrics {
  cpuPercent: number;
  cpuCores?: number;
  cpuFreqMHz?: number;
  load1?: number;
  memUsedBytes: number;
  memTotalBytes: number;
  swapUsedBytes?: number;
  swapTotalBytes?: number;
  diskUsedBytes?: number;
  diskTotalBytes?: number;
  tcpConnections?: number;
  udpConnections?: number;
  uptimeSec: number;
  agentUptimeSec?: number;
  agentCpuPercent?: number;
  agentMemBytes?: number;
  agentGoroutines?: number;
  xrayUptimeSec?: number;
  singboxUptimeSec?: number;
  rxBytesPerSec: number;
  txBytesPerSec: number;
  rxTotalBytes?: number;
  txTotalBytes?: number;
}

export type MetricsTimeWindow = '2m' | '15m' | '1h';

export interface MetricsSample {
  ts: number;
  cpu: number;
  mem: number;
  swap: number;
  disk: number;
  rx: number;
  tx: number;
  tcp: number;
  udp: number;
}

export interface WorkerCommandResult {
  id: string;
  action: string;
  ok: boolean;
  message?: string;
  finishedAt: string;
}

export type CertKeyType = 'ecdsa256' | 'ecdsa384' | 'rsa2048';

export interface CertInfo {
  domain: string;
  dnsNames?: string[];
  certFile: string;
  keyFile: string;
  keyType?: string;
  issuer?: string;
  notAfter?: string;
  daysLeft: number;
  updatedAt?: string;
}

export interface NetDiagTarget {
  name: string;
  carrier: string;
  addr: string;
}

export type NetDiagWindowHours = 1 | 6 | 12 | 24;

export interface NetDiagItem {
  name: string;
  carrier: string;
  target: string;
  avgMs: number;
  lossPct: number;
  route?: string;
  hops?: string[];
  error?: string;
}

export interface NetDiagReport {
  testedAt: string;
  mode?: 'full' | 'latency';
  routeTestedAt?: string;
  results: NetDiagItem[];
}

export interface NetDiagHistoryPoint {
  testedAt: string;
  latencies: Record<string, number>;
  losses?: Record<string, number>;
}

export interface TrafficBucket {
  hour: string;
  up: number;
  down: number;
}

export interface CoreRuntimeStatus {
  installed: boolean;
  running: boolean;
  version?: string;
}

export interface CoreProtocolCapability {
  id: string;
  label: string;
  category: 'proxy' | 'quic' | 'tunnel' | 'local' | string;
  protocolSection?: string;
  fields?: FieldSchema[];
  canTransport: boolean;
  allowedNetworks: Array<'tcp' | 'kcp' | 'ws' | 'grpc' | 'xhttp' | 'httpupgrade' | 'udp' | string>;
  defaultNetwork: 'tcp' | 'kcp' | 'ws' | 'grpc' | 'xhttp' | 'httpupgrade' | 'udp' | string;
  canSecurity: boolean;
  allowedSecurities: Array<'none' | 'tls' | 'reality' | string>;
  defaultSecurity: 'none' | 'tls' | 'reality' | string;
  canSniffing: boolean;
  canSockopt: boolean;
  supportsFallbacks: boolean;
  supportsFlow: boolean;
  supportsTestseed: boolean;
  supportsSniMux: boolean;
  supportsSelfSignedTls: boolean;
  supportsPortHopping: boolean;
  usesUUID: boolean;
  usesPassword: boolean;
  clientless: boolean;
  defaultPort: number;
  defaultAlpn?: string[];
}

export interface CoreDescriptor {
  id: string;
  name: string;
  description?: string;
  onDemand?: boolean;
  reservedPorts?: number[];
  protocols: CoreProtocolCapability[];
}

export interface InboundPresetDescriptor {
  id: string;
  label: string;
  core: string;
  protocol: string;
  network: string;
  security: string;
  defaultPort: number;
  certMode: 'none' | 'selfsigned' | 'required' | string;
  defaults?: Record<string, unknown>;
}

export interface FieldOption {
  value: string;
  label: string;
}

export interface FieldCondition {
  key: string;
  values: string[];
}

export interface FieldSchema {
  key: string;
  label: string;
  type: 'text' | 'password' | 'number' | 'select' | 'switch' | 'textarea' | 'json' | string;
  placeholder?: string;
  help?: string;
  required?: boolean;
  advanced?: boolean;
  monospace?: boolean;
  default?: unknown;
  options?: FieldOption[];
  visibleWhen?: FieldCondition;
}

export interface TransportDescriptor {
  id: string;
  label: string;
  allowedSecurities?: string[];
  fields?: FieldSchema[];
}

export interface CoreCatalogResponse {
  success: boolean;
  cores: CoreDescriptor[];
  presets: InboundPresetDescriptor[];
  transports?: Record<string, TransportDescriptor>;
}

export interface WorkerDDNSConfig {
  enabled: boolean;
  providerId?: string;
  zoneId?: string;
  recordName?: string;
  proxied?: boolean;
  ttl?: number;
  lastSyncedIp?: string;
  lastSyncedIpv6?: string;
  lastSyncedAt?: string;
  lastError?: string;
}

export type ConfigSyncState = 'synced' | 'syncing' | 'retrying' | 'failed';

export interface ConfigSyncStatus {
  state: ConfigSyncState;
  targetHash?: string;
  error?: string;
  attempt?: number;
  nextRetryAt?: string;
  updatedAt?: string;
}

export interface WorkerInfo {
  id: string;
  name: string;
  region?: string;
  tags?: string[];
  publicHost: string;
  reportedPublicHost?: string;
  reportedPublicIpv4?: string;
  reportedPublicIpv6?: string;
  publicHostOverride?: boolean;
  ddns?: WorkerDDNSConfig;
  os: string;
  osDistro?: string;
  arch: string;
  version: string;
  cores?: Record<string, CoreRuntimeStatus>;
  dryRun: boolean;
  configHash?: string;
  appliedHash?: string;
  configSync?: ConfigSyncStatus;
  inboundsCount: number;
  online: boolean;
  onlineUsersCount?: number;
  lastSeen: string;
  lastError?: string;
  metrics?: WorkerMetrics;
  lastCommandResult?: WorkerCommandResult;
  certs?: CertInfo[];
  netDiag?: NetDiagReport;
  hasToken?: boolean;
  connectionMode?: 'pull' | 'dial' | string;
  dialEndpoint?: string;
  dialProxy?: string;
  dialInsecureTls?: boolean;
  wsConnected?: boolean;
  dialLastError?: string;
}

export interface TCPSettings {
  acceptProxyProtocol?: boolean;
  headerType?: '' | 'none' | 'http';
  httpPath?: string[];
  httpHost?: string[];
}

export interface KCPSettings {
  mtu?: number;
  tti?: number;
  uplinkCapacity?: number;
  downlinkCapacity?: number;
  congestion?: boolean;
  readBufferSize?: number;
  writeBufferSize?: number;
  headerType?: string;
  seed?: string;
}

export interface SockoptSettings {
  enabled?: boolean;
  mark?: number;
  tcpFastOpen?: boolean;
  tproxy?: '' | 'off' | 'redirect' | 'tproxy';
  acceptProxyProtocol?: boolean;
  tcpKeepAliveInterval?: number;
  tcpKeepAliveIdle?: number;
  tcpUserTimeout?: number;
  tcpMaxSeg?: number;
  tcpcongestion?: string;
  v6Only?: boolean;
  penetrate?: boolean;
  trustedXForwardedFor?: string[];
}

export interface XDriveS3Settings {
  endpoint?: string;
  region?: string;
  bucket?: string;
  pathStyle?: boolean;
}

export interface XDriveSettings {
  service?: 's3' | 'google-drive' | 'template' | 'local' | string;
  remoteFolder?: string;
  secrets?: string[];
  s3?: XDriveS3Settings;
  extra?: string;
}

export interface StreamSettings {
  network: 'tcp' | 'kcp' | 'ws' | 'grpc' | 'xhttp' | 'httpupgrade' | 'xdrive' | 'udp';
  security: 'none' | 'tls' | 'reality';
  tcpSettings?: TCPSettings;
  kcpSettings?: KCPSettings;
  wsSettings?: {
    path: string;
    host: string;
    acceptProxyProtocol?: boolean;
    heartbeatPeriod?: number;
    headers?: Record<string, string>;
  };
  grpcSettings?: {
    serviceName: string;
    authority?: string;
    multiMode: boolean;
    idleTimeout?: number;
    healthCheckTimeout?: number;
  };
  xhttpSettings?: {
    path: string;
    host: string;
    mode: 'auto' | 'packet-up' | 'stream-up' | 'stream-one';
    scMaxEachPostBytes?: string;
    scMaxBufferedPosts?: number;
    scMinPostsIntervalMs?: string;
    xPaddingBytes?: string;
    noGRPCHeader?: boolean;
    headers?: Record<string, string>;
  };
  httpupgradeSettings?: {
    path: string;
    host: string;
    acceptProxyProtocol?: boolean;
    headers?: Record<string, string>;
  };
  xdriveSettings?: XDriveSettings;
  tlsSettings?: {
    serverName: string;
    alpn: string[];
    certFile: string;
    keyFile: string;
    certPem?: string;
    keyPem?: string;
    fingerprint?: string;
    allowInsecure?: boolean;
    minVersion?: string;
    maxVersion?: string;
    cipherSuites?: string;
    rejectUnknownSni?: boolean;
    ocspStapling?: number;
    echServerKeys?: string;
    echConfigList?: string;
  };
  realitySettings?: {
    show?: boolean;
    dest: string;
    xver?: number;
    serverNames: string[];
    privateKey: string;
    publicKey: string;
    shortIds: string[];
    fingerprint: string;
    spiderX: string;
    maxTimediff?: number;
    minClientVer?: string;
    maxClientVer?: string;
    mldsa65Seed?: string;
    mldsa65Verify?: string;
  };
  sockopt?: SockoptSettings;
  rawStreamPatch?: Record<string, unknown>;
}

export interface FallbackSpec {
  name?: string;
  alpn?: string;
  path?: string;
  dest: string;
  xver?: number;
}

export interface ProxyAccount {
  user: string;
  pass: string;
}

export interface WireguardPeerSpec {
  publicKey: string;
  privateKey?: string;
  preSharedKey?: string;
  allowedIPs?: string[];
  keepAlive?: number;
}

export interface WireguardInboundSettings {
  secretKey: string;
  publicKey?: string;
  mtu?: number;
  subnetIp?: string;
  subnetCidr?: number;
  dns?: string;
  noKernelTun?: boolean;
  peers?: WireguardPeerSpec[];
}

export interface MixedInboundSettings {
  auth?: 'noauth' | 'password' | string;
  udp?: boolean;
  ip?: string;
  accounts?: ProxyAccount[];
}

export interface HTTPInboundSettings {
  allowTransparent?: boolean;
  accounts?: ProxyAccount[];
}

export interface TunnelInboundSettings {
  address?: string;
  port?: number;
  network?: string;
  followRedirect?: boolean;
}

export interface RealityScanResult {
  target: string;
  host: string;
  ip?: string;
  port: number;
  feasible: boolean;
  privateTarget?: boolean;
  cloudflare?: boolean;
  tls13: boolean;
  tlsVersion?: string;
  h2: boolean;
  alpn?: string;
  x25519: boolean;
  curveID?: string;
  certValid: boolean;
  certChainValid: boolean;
  certChainBytes: number;
  certSubject?: string;
  certIssuer?: string;
  notAfter?: string;
  serverNames?: string[];
  latencyMs: number;
  reason?: string;
}

export interface Hysteria2Settings {
  upMbps?: number;
  downMbps?: number;
  obfsType?: '' | 'salamander';
  obfsPassword?: string;
  ignoreClientBandwidth?: boolean;
  portHopping?: string;
}

export interface TuicSettings {
  congestionControl?: 'bbr' | 'cubic' | 'new_reno';
  zeroRttHandshake?: boolean;
}

export type ProtocolName =
  | 'vless'
  | 'vmess'
  | 'trojan'
  | 'shadowsocks'
  | 'hysteria2'
  | 'tuic'
  | 'anytls'
  | 'wireguard'
  | 'mixed'
  | 'http'
  | 'dokodemo-door'
  | string;
export type InboundModalTab = 'basic' | 'network' | 'advanced' | 'preview';

export type InboundScopeMode = 'all' | 'selector' | 'manual';
export type InboundScopeTagMatchMode = 'any' | 'all';
export type InboundScopeHostOverrideMode = 'both' | 'override_only' | 'direct_only';

export interface InboundScope {
  enabled: boolean;
  mode: InboundScopeMode;
  regions?: string[];
  workerTags?: string[];
  workerIds?: string[];
  protocols?: string[];
  cores?: string[];
  inboundTags?: string[];
  inboundIds?: string[];
  excludeInboundIds?: string[];
  tagMatchMode?: InboundScopeTagMatchMode;
  skipOfflineWorkers?: boolean;
  hostOverrideMode?: InboundScopeHostOverrideMode;
  includeClientless?: boolean;
  nameTemplate?: string;
}

export interface PreviewMatchedWorker {
  id: string;
  name: string;
  region?: string;
  tags?: string[];
  online: boolean;
  inboundCount: number;
  skippedByOffline?: boolean;
}

export interface PreviewMatchedInbound {
  id: string;
  workerId: string;
  workerName: string;
  workerOnline: boolean;
  remark: string;
  protocol: string;
  core: string;
  port: number;
  tags?: string[];
  clientless?: boolean;
  hostOverrideCount: number;
  variantCount: number;
  estimatedNodeCount: number;
  skippedByOffline?: boolean;
}

export interface SelfHostedPreviewSummary {
  totalWorkers: number;
  onlineWorkers: number;
  offlineWorkers: number;
  totalInbounds: number;
  activeInbounds: number;
  skippedOfflineInbounds: number;
  totalVariants: number;
  estimatedNodeCount: number;
}

export interface InboundScopePreviewResult {
  matchedWorkers: PreviewMatchedWorker[];
  matchedInbounds: PreviewMatchedInbound[];
  summary: SelfHostedPreviewSummary;
}

export interface UserInboundLink {
  inboundId: string;
  workerId: string;
  workerName: string;
  remark: string;
  core?: string;
  protocol: string;
  port: number;
  enabled: boolean;
  hostOverrideId?: string;
  hostRemark?: string;
  tags?: string[];
  shareLink?: string;
}

export interface InboundClientSummary {
  id: string;
  email: string;
  enable: boolean;
  online?: boolean;
}

export interface UserSpec {
  id: string;
  email: string;
  note?: string;
  tags?: string[];
  telemetryKey?: string;
  uuid?: string;
  password?: string;
  flow?: string;
  enable: boolean;
  expiryTime: number;
  totalGB: number;
  resetDay?: number;
  lastResetAt?: number;
  quotaDisabled?: boolean;
  maxOnlineIps?: number;
  maxIpAction?: 'alert' | 'disable' | string;
  scope: InboundScope;
  online?: boolean;
  onlineWorkers?: string[];
  onlineIps?: string[];
  up?: number;
  down?: number;
  nodeCount: number;
  links?: UserInboundLink[];
  createdAt: string;
  updatedAt?: string;
}

export interface UpsertAgentUserPayload {
  email: string;
  note?: string;
  tags?: string[];
  uuid?: string;
  password?: string;
  flow?: string;
  enable?: boolean;
  expiryTime?: number;
  totalGB?: number;
  resetDay?: number;
  maxOnlineIps?: number;
  maxIpAction?: string;
  scope?: InboundScope;
}

export type AgentBatchUsersAction = 'enable' | 'disable' | 'reset_traffic' | 'set_scope' | 'delete';

export interface BatchAgentUsersPayload {
  action: AgentBatchUsersAction;
  ids: string[];
  scope?: InboundScope;
}

export interface AgentUserTrafficHistoryPoint {
  hour: string;
  up: number;
  down: number;
}

export interface OutboundTestResult {
  id?: string;
  tag: string;
  protocol: string;
  ok: boolean;
  latencyMs: number;
  probeMode?: 'core' | 'direct' | 'tcp-fallback' | 'skipped' | string;
  coreEngine?: string;
  exitIp?: string;
  country?: string;
  asn?: string;
  org?: string;
  error?: string;
  testedAt: string;
}

export interface GlobalOutboundSpec {
  id: string;
  tag: string;
  remark?: string;
  protocol: string;
  domainStrategy?: string;
  sourceUri?: string;
  settings?: Record<string, unknown>;
  streamSettings?: StreamSettings;
  enabled: boolean;
  applyAllWorkers: boolean;
  workerIds?: string[];
  lastTest?: OutboundTestResult;
  createdAt: string;
  updatedAt?: string;
}

export interface HostOverrideSpec {
  id: string;
  remark: string;
  enabled: boolean;
  inboundIds: string[];
  address: string;
  port?: number;
  security?: '' | 'same' | 'tls' | 'reality' | 'none';
  sni?: string;
  host?: string;
  path?: string;
  alpn?: string[];
  fingerprint?: string;
  allowInsecure?: boolean;
  tags?: string[];
  sortOrder?: number;
  createdAt: string;
  updatedAt?: string;
}

export interface BalancerSpec {
  id: string;
  tag: string;
  remark?: string;
  selector: string[];
  strategy: 'random' | 'leastPing' | 'roundRobin' | 'leastLoad' | string;
  fallbackTag?: string;
  enabled: boolean;
  applyAllWorkers: boolean;
  workerIds?: string[];
  createdAt: string;
  updatedAt?: string;
}

export interface ObservatoryConfig {
  enabled: boolean;
  subjectSelector?: string[];
  probeUrl: string;
  probeInterval: string;
  enableConcurrency: boolean;
}

export interface RouteTestRequest {
  workerId: string;
  core?: string;
  domain?: string;
  ip?: string;
  port?: number;
  protocol?: string;
  network?: string;
  inboundTag?: string;
}

export interface RouteTestTraceItem {
  index: number;
  ruleId?: string;
  remark?: string;
  source?: string;
  target: string;
  matched: boolean;
  matchedConditions?: string[];
  reason?: string;
}

export interface RouteTestResponse {
  workerId: string;
  core?: string;
  matched: boolean;
  matchedRuleId?: string;
  matchedRuleRemark?: string;
  matchedSource?: string;
  matchedConditions?: string[];
  actionType: 'outbound' | 'balancer' | 'default' | string;
  finalOutboundTag?: string;
  finalBalancerTag?: string;
  balancerStrategy?: string;
  balancerCandidates?: string[];
  defaultOutboundTag: string;
  notes?: string[];
  evaluatedCount: number;
  trace?: RouteTestTraceItem[];
}

export interface RoutingProfileSpec {
  id: string;
  name: string;
  description?: string;
  enabled: boolean;
  priority: number;
  applyAllWorkers: boolean;
  workerIds?: string[];
  rules: RoutingRuleSpec[];
  createdAt: string;
  updatedAt?: string;
}

export interface InboundSpec {
  id: string;
  workerId: string;
  core?: string;
  tag: string;
  remark: string;
  tags?: string[];
  protocol: ProtocolName;
  listen: string;
  port: number;
  shareHost?: string;
  sharePort?: number;
  enabled: boolean;
  sniMux?: boolean;
  method?: string;
  password?: string;
  ssNetwork?: string;
  ivCheck?: boolean;
  decryption?: string;
  encryption?: string;
  testseed?: number[];
  fallbacks?: FallbackSpec[];
  totalGB?: number;
  expiryTime?: number;
  trafficReset?: 'never' | 'daily' | 'weekly' | 'monthly' | string;
  lastTrafficResetAt?: number;
  streamSettings: StreamSettings;
  sniffing: {
    enabled: boolean;
    destOverride: string[];
    metadataOnly?: boolean;
    routeOnly?: boolean;
    domainsExcluded?: string[];
  };
  hysteria2Settings?: Hysteria2Settings;
  tuicSettings?: TuicSettings;
  wireguardSettings?: WireguardInboundSettings;
  mixedSettings?: MixedInboundSettings;
  httpSettings?: HTTPInboundSettings;
  tunnelSettings?: TunnelInboundSettings;
  protocolSettings?: Record<string, unknown>;
  clients?: InboundClientSummary[];
  up?: number;
  down?: number;
  onlineCount?: number;
  shareLink?: string;
  relayTargetWorkerId?: string;
  relayLandingInboundId?: string;
  createdAt: string;
  updatedAt?: string;
}

export interface OutboundSpec {
  id: string;
  tag: string;
  remark?: string;
  protocol: string;
  isDefault?: boolean;
  domainStrategy?: string;
  sourceUri?: string;
  settings?: Record<string, unknown>;
  streamSettings?: StreamSettings;
  lastTest?: OutboundTestResult;
  createdAt?: string;
}

export interface RoutingRuleSpec {
  id: string;
  remark?: string;
  enabled: boolean;
  type: string;
  inboundTag?: string[];
  domain?: string[];
  ip?: string[];
  port?: string;
  network?: string;
  protocol?: string[];
  outboundTag: string;
  balancerTag?: string;
}

export interface ProbeResult {
  id?: string;
  name?: string;
  url: string;
  host?: string;
  port?: number;
  ok: boolean;
  latencyMs: number;
  mode: string;
  probeMode?: 'core' | 'tcp-fallback' | 'unsupported';
  coreEngine?: string;
  exitIp?: string;
  country?: string;
  asn?: string;
  org?: string;
  speedMbps?: number;
  error?: string;
}

export type WorkerCommandAction =
  | 'restart_xray'
  | 'upgrade_xray'
  | 'restart_singbox'
  | 'upgrade_singbox'
  | 'upgrade_worker'
  | 'update_geodata'
  | 'run_netdiag'
  | 'retry_config_sync';

export interface PendingImportSummary {
  filename: string;
  workersCount: number;
  inboundsCount: number;
  exportedAt?: string;
}

export interface ConfigPreviewData {
  workerName: string;
  configHash: string;
  xrayConfig: string;
  singboxConfig: string;
}

export interface WorkerLogsMeta {
  cores?: Record<string, CoreRuntimeStatus>;
  lastError?: string;
  lastCommandResult?: WorkerCommandResult;
}

export interface DnsZone {
  id: string;
  name: string;
  status: string;
}

export interface DnsRecord {
  id?: string;
  type: 'A' | 'AAAA' | 'CNAME' | 'TXT' | string;
  name: string;
  content: string;
  ttl: number;
  proxied?: boolean;
  comment?: string;
  tags?: string[];
  created_on?: string;
  modified_on?: string;
}

export interface DnsProviderInfo {
  id: string;
  name: string;
  type: 'cloudflare' | 'aliyun' | 'dnspod' | string;
  isDefault: boolean;
  hasToken: boolean;
  tokenHint?: string;
  accessKeyHint?: string;
  createdAt?: string;
  updatedAt?: string;
}

export interface ManagedCertInfo {
  domain: string;
  domains?: string[];
  email?: string;
  keyType?: string;
  issuer?: string;
  notAfter?: string;
  daysLeft: number;
  updatedAt?: string;
  method?: string;
  dnsProviderId?: string;
  dnsProviderName?: string;
  autoRenew?: boolean;
  autoSyncNewWorkers?: boolean;
  usedByPanelTls?: boolean;
  lastError?: string;
  targetWorkerIds?: string[];
}

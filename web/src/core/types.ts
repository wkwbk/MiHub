/**
 * 核心领域模型与协议中间表示（TypeScript 类型契约）
 */

export type NodeIRProtocol =
  | 'ss'
  | 'ssr'
  | 'vmess'
  | 'vless'
  | 'trojan'
  | 'hysteria'
  | 'hysteria2'
  | 'tuic'
  | 'anytls'
  | 'snell'
  | 'socks5'
  | 'http'
  | 'https'
  | 'wireguard'
  | 'naive+https'
  | 'naive+quic'
  | 'naive+http'
  | 'mierus'
  | 'masque'
  | 'openvpn';

export type NodeIRTransportType =
  'tcp' | 'ws' | 'grpc' | 'http' | 'h2' | 'quic' | 'httpupgrade' | 'xhttp' | 'xdrive' | 'udp';

export interface NodeIRAuth {
  uuid?: string;
  password?: string;
  username?: string;
  cipher?: string;
  alterId?: number;
  psk?: string;
  token?: string;
  privateKey?: string;
  publicKey?: string;
  presharedKey?: string;
  flow?: string;
  encryption?: string;

  [key: string]: unknown;
}

export interface NodeIRTransport {
  type: NodeIRTransportType;
  path?: string;
  host?: string | string[];
  headers?: Record<string, string | string[]>;
  serviceName?: string;
  authority?: string;
  mode?: string;
  headerType?: string;
  quicSecurity?: string;
  quicKey?: string;
  xhttpOpts?: Record<string, unknown>;
  xdriveOpts?: Record<string, unknown>;

  [key: string]: unknown;
}

export interface NodeIRReality {
  publicKey?: string;
  shortId?: string;
  spiderX?: string;
  supportX25519mlkem768?: boolean;
  mldsa65Verify?: string;

  [key: string]: unknown;
}

export interface NodeIREch {
  enabled?: boolean;
  config?: string;
  queryServerName?: string;

  [key: string]: unknown;
}

export interface NodeIRTls {
  enabled: boolean;
  security: 'none' | 'tls' | 'reality';
  sni?: string;
  alpn?: string[];
  skipCertVerify?: boolean;
  clientFingerprint?: string;
  fingerprint?: string;
  pinnedPeerCertSha256?: string;
  serverCertFingerprintSha256?: string;
  disableSni?: boolean;
  reality?: NodeIRReality;
  ech?: NodeIREch;

  [key: string]: unknown;
}

export interface NodeIRMetadata {
  region?: string;
  regionZh?: string;
  regionCode?: string;
  flag?: string;
  cleanName?: string;
  tags?: string[];
  multiplier?: number;
  originalName?: string;

  [key: string]: unknown;
}

export interface NodeIR {
  id?: string;
  name: string;
  protocol: NodeIRProtocol;
  server: string;
  port: number;
  udp?: boolean;
  tfo?: boolean;
  dialerProxy?: string;
  auth?: NodeIRAuth;
  transport?: NodeIRTransport;
  tls?: NodeIRTls;
  protocolParams?: Record<string, unknown>;
  metadata?: NodeIRMetadata;
  sourceUrl?: string;
  rawFormat?: RawNodeConfigFormat;
  rawConfig?: Record<string, unknown>;

  [key: string]: unknown;
}

export type RawNodeConfigFormat = 'clash' | 'singbox-outbound' | 'singbox-endpoint';
export type SubscriptionSourceType = 'remote' | 'local';

export interface RegexRuleObject {
  pattern: string;
  replacement?: string;
  flags?: string;

  [key: string]: unknown;
}

type RegexRuleItem = string | RegexRuleObject;

export interface OperatorFilterParams {
  useless?: {
    enabled?: boolean;
    [key: string]: unknown;
  };
  include?: {
    enabled?: boolean;
    rules?: string | RegexRuleItem[];
    [key: string]: unknown;
  };
  exclude?: {
    enabled?: boolean;
    rules?: string | RegexRuleItem[];
    [key: string]: unknown;
  };
  protocols?: {
    enabled?: boolean;
    values?: string[];
    [key: string]: unknown;
  };
  regions?: {
    enabled?: boolean;
    values?: string[];
    [key: string]: unknown;
  };

  [key: string]: unknown;
}

export interface OperatorSortKey {
  key: string;
  order?: 'asc' | 'desc';
  customOrder?: string[];

  [key: string]: unknown;
}

export interface OperatorSortParams {
  keys: OperatorSortKey[];

  [key: string]: unknown;
}

export interface OperatorDedupParams {
  mode?: 'serverPort' | 'url';
  includeProtocol?: boolean;
  prefer?: {
    protocolOrder?: string[];
    [key: string]: unknown;
  };

  [key: string]: unknown;
}

export interface OperatorSetPropertyMatch {
  enabled?: boolean;
  pattern?: string;
  protocols?: string[];
  regions?: string[];

  [key: string]: unknown;
}

export interface OperatorSetPropertyParams {
  udp?: 'keep' | 'true' | 'false' | boolean;
  tfo?: 'keep' | 'true' | 'false' | boolean;
  skipCertVerify?: 'keep' | 'true' | 'false' | boolean;
  dialerProxy?: string;
  clearDialerProxy?: boolean;
  interfaceName?: string;
  ipVersion?: '' | 'dual' | 'ipv4' | 'ipv6' | 'ipv4-prefer' | 'ipv6-prefer';
  match?: OperatorSetPropertyMatch;

  [key: string]: unknown;
}

export interface OperatorResolveDomainParams {
  provider?: 'auto' | 'cloudflare' | 'alidns' | 'dnspod' | 'google' | 'system';
  ipType?: 'IPv4' | 'IPv6' | 'IPv4First' | 'IPv6First';
  removeUnresolved?: boolean;

  [key: string]: unknown;
}

export interface OperatorTraceStepSummary {
  stepIndex: number;
  type: string;
  enabled: boolean;
  beforeCount: number;
  afterCount: number;
  removedCount: number;
  renamedCount: number;
  modifiedCount: number;
}

export interface OperatorTraceKeptItem {
  originalIndex: number;
  finalIndex: number;
  originalName: string;
  finalName: string;
  protocol: string;
  originalServer: string;
  finalServer: string;
  port: number;
  region: string;
  renamed: boolean;
  propertyChanged: boolean;
  changedProps?: string[];
}

export interface OperatorTraceRemovedItem {
  originalIndex: number;
  originalName: string;
  protocol: string;
  server: string;
  port: number;
  region: string;
  stepIndex: number;
  stepType: string;
  reason: 'filtered' | 'deduped' | 'unresolved' | string;
}

export interface OperatorTraceResult {
  beforeCount: number;
  afterCount: number;
  removedCount: number;
  renamedCount: number;
  modifiedCount: number;
  dedupedCount: number;
  steps: OperatorTraceStepSummary[];
  kept: OperatorTraceKeptItem[];
  removed: OperatorTraceRemovedItem[];
}

export interface OperatorRule {
  id?: string;
  type: 'filter' | 'rename' | 'sort' | 'dedup' | 'set-property' | 'resolve-domain';
  enabled: boolean;
  params: Record<string, unknown>;

  [key: string]: unknown;
}

export type TransformMode = 'smart' | 'template' | 'external';
export type SmartPreset = 'minimal' | 'balanced' | 'full';
type CustomVisualRuleAction = 'proxy' | 'direct' | 'reject';

export interface CustomVisualRule {
  name: string;
  action: CustomVisualRuleAction;
  domainSuffix: string[];
  domainKeyword: string[];
  ipCidr: string[];
  srcIpCidr: string[];
  ruleSet: string[];

  [key: string]: unknown;
}

export interface CustomVisualRulesConfig {
  selectedRules?: string[];
  customRules: CustomVisualRule[];
  groupByCountry?: boolean;
  includeAutoSelect?: boolean;

  [key: string]: unknown;
}

export interface AdvancedBaseConfig {
  enableClashApi: boolean;
  externalController: string;
  externalUiDownloadUrl: string;
  baseConfig: {
    singbox: string;
    clash: string;
    surge: string;
    [key: string]: unknown;
  };

  [key: string]: unknown;
}

export interface ExternalBackendConfig {
  url: string;
  templateUrl: string;
  sort: boolean;
  tfo: boolean;
  list: boolean;

  [key: string]: unknown;
}

export interface ProfileExternalBackend {
  url?: string;
  templateUrl?: string;
  sort?: boolean | null;
  tfo?: boolean | null;
  list?: boolean | null;

  [key: string]: unknown;
}

export type SubscriptionUserInfo = {
  upload?: number;
  download?: number;
  total?: number;
  expire?: number;
  [key: string]: unknown;
} | null;

export interface ResourceItem {
  id: string;
  name: string;
  url: string;
  enabled: boolean;
  tags: string[];
  isManualNode?: boolean;
  autoUpdate?: boolean;
  nodeCount?: number;
  lastGoodNodeCount?: number;
  exclude?: string;
  include?: string;
  customUserAgent?: string;
  customHeaders?: Record<string, string>;
  fetchProxy?: string;
  plusAsSpace?: boolean;
  clashProxyProvider?: boolean;
  notes?: string;
  operators?: OperatorRule[];
  disabledNodes?: string[];
  userInfo?: SubscriptionUserInfo;
  detectedName?: string;
  lastError?: string | null;
  lastUpdate?: string | null;
  sortIndex?: number;
  configVersion?: number;
  createdAt?: string | null;
  updatedAt?: string | null;
  status?: string;
  colorTag?: string | null;
  probe?: NodeProbeRuntime | null;
  network?: NodeNetworkRuntime | null;
  isUpdating?: boolean;
  enableNodeCache?: boolean;
  nodeCacheUpdatedAt?: string | null;
  nodeCacheCount?: number | null;
  excludeTraffic?: boolean;
  targetProfileIds?: string[];
  website?: string;
  source?: string;
  sourceType?: SubscriptionSourceType;
  content?: string;
  protocol?: string;
  rawFormat?: RawNodeConfigFormat;
  rawConfig?: Record<string, unknown>;
  server?: string;
  port?: number;
  dialerProxy?: string;

  [key: string]: unknown;
}

export type NodeProbePreset = 'inspect' | 'tcping' | 'standard' | 'speed';
export type NodeProbeEngine = 'auto' | 'sing-box' | 'xray' | 'mihomo';

export interface NodeProbeConfig {
  preset: NodeProbePreset;
  engine?: NodeProbeEngine;
  testUrl: string;
  downloadUrl: string;
  speedConcurrency: number;
  speedTimeoutSec: number;
}

export interface NodeProbeRuntime {
  status: 'ok' | 'timeout' | 'error' | 'unsupported';
  latency: number;
  mode: 'tcping' | 'agent';
  probeMode?: 'core' | 'tcp-fallback' | 'unsupported';
  coreEngine?: string;
  speedMbps?: number;
  speedError?: string;
  message?: string;
  testedAt?: string;
}

export interface NodeNetworkRuntime {
  ip?: string;
  isDomain?: boolean;
  countryCode?: string;
  country?: string;
  flag?: string;
  asn?: string;
  org?: string;
  cdnProvider?: string;
  exitIp?: string;
  exitCountryCode?: string;
  exitCountry?: string;
  exitFlag?: string;
  exitAsn?: string;
  exitOrg?: string;
  exitProbedAt?: string;
  networkType?: 'direct' | 'cdn' | 'relay' | 'unknown' | string;
  isRelay?: boolean;
  relayReason?: 'cn_entry' | 'country_mismatch' | 'asn_mismatch' | 'subnet_mismatch' | 'verified_direct' | string;
  effectiveCountryCode?: string;
  updatedAt?: string;

  [key: string]: unknown;
}

export type StoreResourceItem = ResourceItem;
export type SubscriptionItem = ResourceItem;
export type ManualNodeItem = ResourceItem;

export type ProfileSubscriptionRef =
  | string
  | {
      id: string;
      exclude?: string;
      include?: string;
      operators?: OperatorRule[];
      [key: string]: unknown;
    };

export interface ProfilePrefixSettings {
  enableManualNodes?: boolean | null;
  enableSubscriptions?: boolean | null;
  manualNodePrefix?: string;
  subscriptionPrefix?: string;
  prependTagName?: boolean | null;

  [key: string]: unknown;
}

export type ProfileSelfHostedSourceMode = 'all' | 'selector' | 'manual';
export type ProfileSelfHostedTagMatchMode = 'any' | 'all';
export type ProfileSelfHostedHostOverrideMode = 'both' | 'override_only' | 'direct_only';

export interface ProfileSelfHostedSource {
  enabled: boolean;
  mode: ProfileSelfHostedSourceMode;
  regions?: string[];
  workerTags?: string[];
  workerIds?: string[];
  protocols?: string[];
  cores?: string[];
  inboundTags?: string[];
  inboundIds?: string[];
  excludeInboundIds?: string[];
  tagMatchMode?: ProfileSelfHostedTagMatchMode;
  skipOfflineWorkers?: boolean;
  hostOverrideMode?: ProfileSelfHostedHostOverrideMode;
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

export interface SelfHostedSourcePreviewResult {
  matchedWorkers: PreviewMatchedWorker[];
  matchedInbounds: PreviewMatchedInbound[];
  summary: SelfHostedPreviewSummary;
}

export interface ProfileConfig {
  id: string;
  name: string;
  description?: string;
  linkId?: string;
  shortLink?: string;
  enabled: boolean;
  isPublic: boolean;
  notifyOnAccess?: boolean;
  downloadCount: number;
  subscriptions: ProfileSubscriptionRef[];
  manualNodes: string[];
  subProfiles: string[];
  selfHostedSource?: ProfileSelfHostedSource;
  memberCount?: number;
  selfHostedNodeCount?: number;
  tags?: string[];
  transformMode?: TransformMode;
  smartPreset?: SmartPreset;
  customVisualRules?: CustomVisualRulesConfig;
  templateConfig?: string;
  externalBackend?: ProfileExternalBackend;
  enableUdp?: boolean;
  skipCertVerify?: boolean;
  enableRelay?: boolean;
  target?: string;
  prefixSettings?: ProfilePrefixSettings;
  operators?: OperatorRule[];
  expiresAt?: string | null;
  portalMode?: 'inherit' | 'portal' | 'redirect' | 'raw';
  portalRedirectUrl?: string;
  portalNotice?: string;
  multiSocksEnabled?: boolean | null;
  multiSocksLite?: boolean | null;
  multiSocksStartPort?: number | null;
  multiSocksListen?: '' | '127.0.0.1' | '0.0.0.0' | null;
  multiSocksUsername?: string;
  multiSocksPassword?: string;
  multiSocksMaxPorts?: number | null;
  sortIndex?: number;
  configVersion?: number;
  shareCount?: number;
  createdAt?: string | null;
  updatedAt?: string | null;

  [key: string]: unknown;
}

export type ProfileShareExpireMode = 'never' | 'duration' | 'after_first_use' | 'fixed';
export type ProfileShareClientPolicy = 'inherit' | 'proxy_only';
export type ProfileShareFailAction = 'disguise' | 'notice_node';
export type ProfileShareStatus = 'active' | 'pending' | 'disabled' | 'expired' | 'burned' | 'exhausted';

export type ProfileShareKind = 'temporary' | 'member';

export interface ProfileShareItem {
  id: string;
  profileId: string;
  shareKind?: ProfileShareKind;
  memberId?: string;
  token: string;
  remark: string;
  displayName: string;
  enabled: boolean;
  burnAfterRead: boolean;
  maxUses: number;
  usedCount: number;
  graceSeconds: number;
  expireMode: ProfileShareExpireMode;
  expireDurationSec: number;
  expiresAt: number | null;
  firstUsedAt: number | null;
  passcode: string;
  lockedTarget: string;
  hideTrafficInfo: boolean;
  clientPolicy: ProfileShareClientPolicy;
  allowedClients: string[];
  maxUniqueIps: number;
  ipWindowHours: number;
  failAction: ProfileShareFailAction;
  lastUsedAt: number | null;
  lastUsedIp: string;
  lastUsedUa: string;
  createdAt: number;
  updatedAt: number;
  activeIpCount: number;
  status: ProfileShareStatus;
}

export interface ProfileShareIPItem {
  shareId: string;
  ipKey: string;
  firstSeenAt: number;
  lastSeenAt: number;
  hitCount: number;
}

export interface ProfileSharePayload {
  token?: string;
  remark?: string;
  displayName?: string;
  enabled?: boolean;
  burnAfterRead?: boolean;
  maxUses?: number;
  graceSeconds?: number;
  expireMode?: ProfileShareExpireMode;
  expireDurationSec?: number;
  expiresAt?: number | string | null;
  passcode?: string;
  lockedTarget?: string;
  hideTrafficInfo?: boolean;
  clientPolicy?: ProfileShareClientPolicy;
  allowedClients?: string[];
  maxUniqueIps?: number;
  ipWindowHours?: number;
  failAction?: ProfileShareFailAction;
}

export type StoreProfileConfig = ProfileConfig;

export interface PublicProfileItem {
  id: string;
  name: string;
  description?: string;
  tags?: string[];
  linkId?: string;
  shortLink?: string;
  updatedAt?: string | null;
  subscriptionCount?: number;
  manualNodeCount?: number;

  [key: string]: unknown;
}

export interface TokenAutoRotateConfig {
  enabled: boolean;
  intervalDays: number;
  lastRotatedAt?: string | null;

  [key: string]: unknown;
}

interface DisguiseConfig {
  pageType: 'default' | 'redirect';
  redirectUrl: string;

  [key: string]: unknown;
}

export interface AnnouncementConfig {
  enabled: boolean;
  title: string;
  content: string;
  type: 'info' | 'warning' | 'success' | 'error';
  dismissible: boolean;
  updatedAt?: string | null;

  [key: string]: unknown;
}

export interface HeroConfig {
  title1?: string;
  title2?: string;
  description?: string;

  [key: string]: unknown;
}

export interface GuestbookConfig {
  enabled: boolean;
  allowAnonymous: boolean;

  [key: string]: unknown;
}

export interface WebdavBackupConfig {
  enabled: boolean;
  endpoint: string;
  username: string;
  password: string;
  hasPassword?: boolean;
  remotePath: string;
  filenameTemplate: string;
  backupScope: 'dataOnly' | 'dataAndSettings';
  includeAgentState: boolean;
  includeSqliteBackup: boolean;
  autoBackup: boolean;
  interval: 'hourly' | 'daily' | 'weekly' | 'monthly';
  retentionCount: number;
  lastCheckedAt?: string | null;
  lastBackupAt?: string | null;
  lastBackupStatus?: string | null;
  lastBackupMessage?: string;
  lastBackupFile?: string;

  [key: string]: unknown;
}

export interface R2BackupConfig {
  enabled: boolean;
  accountId: string;
  endpoint: string;
  region: string;
  bucket: string;
  accessKeyId: string;
  secretAccessKey: string;
  hasSecretAccessKey?: boolean;
  prefix: string;
  filenameTemplate: string;
  backupScope: 'dataOnly' | 'dataAndSettings';
  includeAgentState: boolean;
  includeSqliteBackup: boolean;
  autoBackup: boolean;
  interval: 'hourly' | 'daily' | 'weekly' | 'monthly';
  retentionCount: number;
  lastCheckedAt?: string | null;
  lastBackupAt?: string | null;
  lastBackupStatus?: string | null;
  lastBackupMessage?: string;
  lastBackupFile?: string;

  [key: string]: unknown;
}

export interface ExternalApiToken {
  id?: string;
  name: string;
  token: string;
  hasToken?: boolean;
  tokenPreview?: string;
  clearToken?: boolean;

  [key: string]: unknown;
}

export interface ExternalApiConfig {
  enabled: boolean;
  tokens: ExternalApiToken[];

  [key: string]: unknown;
}

export interface GitHubConfig {
  token?: string;
  proxy?: string;
  hasToken?: boolean;
  hasEnvToken?: boolean;
  clearToken?: boolean;
}

export interface ShortLinkConfig {
  enabled: boolean;
  provider: string;
  apiUrl: string;
  apiToken: string;
  hasToken?: boolean;

  [key: string]: unknown;
}

export interface TurnstileConfig {
  enabled: boolean;
  siteKey: string;
  secretKey: string;
  enableForGuestbook: boolean;
  enableForLogin: boolean;
  hasSecretKey?: boolean;
  hasEnvKeys?: boolean;
  loginDisabledByEnv?: boolean;

  [key: string]: unknown;
}

export interface NotificationTelegramConfig {
  enabled: boolean;
  botToken: string;
  chatId: string;
  hasBotToken?: boolean;
  clearBotToken?: boolean;
}

export interface NotificationWebhookConfig {
  enabled: boolean;
  url: string;
  secret: string;
  hasSecret?: boolean;
  clearSecret?: boolean;
}

export interface PanelNotifyEventsConfig {
  enabled: boolean;
  subscriptionAccess: boolean;
  subscriptionSync: boolean;
  tokenRotate: boolean;
  guestbook: boolean;
  settingsUpdate: boolean;
}

export interface AgentAlertEventsConfig {
  workerOffline: boolean;
  coreError: boolean;
  certExpiring: boolean;
  quotaWarning: boolean;
  maxIpAlert: boolean;
}

export interface AgentAlertsNotifyConfig {
  enabled: boolean;
  telegramChatIdOverride: string;
  events: AgentAlertEventsConfig;
}

export interface NotificationsConfig {
  telegram: NotificationTelegramConfig;
  webhook: NotificationWebhookConfig;
  panelEvents: PanelNotifyEventsConfig;
  agentAlerts: AgentAlertsNotifyConfig;
}

export interface TelegramPushConfig {
  enabled: boolean;
  useSharedBot: boolean;
  botToken: string;
  webhookSecret: string;
  pollingMode?: boolean;
  allowedUserIds: string[];
  allowAllUsers: boolean;
  hasBotToken?: boolean;
  hasWebhookSecret?: boolean;
  clearBotToken?: boolean;
  clearWebhookSecret?: boolean;

  [key: string]: unknown;
}

export interface CustomPageConfig {
  enabled: boolean;
  type: 'html' | string;
  content: string;
  css: string;
  useDefaultLayout: boolean;
  hideBranding: boolean;
  hideHeader: boolean;
  hideFooter: boolean;

  [key: string]: unknown;
}

export interface PortalCustomPageConfig {
  enabled: boolean;
  type: 'html';
  content: string;
  css: string;
  useDefaultLayout: boolean;
  hideBranding: boolean;
  hideHeader: boolean;
  hideFooter: boolean;

  [key: string]: unknown;
}

export interface RegionOverrideRule {
  pattern: string;
  region: string;
  flags: string;

  [key: string]: unknown;
}

export interface RuleTemplate {
  id?: string;
  name?: string;
  description?: string;
  enabled?: boolean;
  content?: string;
  type?: string;
  createdAt?: string;
  updatedAt?: string;

  [key: string]: unknown;
}

export interface SettingsConfig {
  configVersion?: number;
  fileName?: string;
  myToken?: string;
  profileToken?: string;
  publicUrl?: string;
  tokenAutoRotate?: TokenAutoRotateConfig;
  defaultLocale?: string;
  cronSecret?: string;
  hasCronSecret?: boolean;
  hasEnvCronSecret?: boolean;
  clearCronSecret?: boolean;
  github?: GitHubConfig;
  panelBasePath?: string;
  transformMode?: TransformMode;
  smartPreset?: SmartPreset;
  templateConfig?: string;
  customVisualRules?: CustomVisualRulesConfig;
  advancedBaseConfig?: AdvancedBaseConfig;
  enableUdp?: boolean;
  skipCertVerify?: boolean;
  enableRelay?: boolean;
  enableAccessLog?: boolean;
  accessLogRetentionDays?: number;
  recordBlockedSubAccess?: boolean;
  notifyThresholdDays?: number;
  notifyThresholdPercent?: number;
  mergeExpireStrategy?: 'max' | 'min';
  enableTrafficNode?: boolean;
  enableFlagEmoji?: boolean;
  enablePublicPage?: boolean;
  allowBrowserSubAccess?: boolean;
  blockCrawlerSubAccess?: boolean;
  subClientWhitelistOnly?: boolean;
  blockCnCloudSubAccess?: boolean;
  subPortalMode?: 'portal' | 'redirect' | 'raw';
  subPortalRedirectUrl?: string;
  subPortalTitle?: string;
  subPortalNotice?: string;
  defaultMultiSocksEnabled?: boolean;
  defaultMultiSocksLite?: boolean;
  defaultMultiSocksStartPort?: number;
  defaultMultiSocksListen?: '127.0.0.1' | '0.0.0.0';
  disguise?: DisguiseConfig;
  autoUpdateInterval?: number;
  profileUpdateInterval?: number;
  subFetchMinInterval?: number;
  subFetchLimitMode?: 'cache' | 'strict';
  defaultPrefixSettings?: ProfilePrefixSettings;
  manualNodeTagOrder?: string[];
  subscriptionTagOrder?: string[];
  profileTagOrder?: string[];
  dismissedHealthItems?: string[];
  defaultOperators?: OperatorRule[];
  regionOverrides?: RegionOverrideRule[];
  announcement?: AnnouncementConfig;
  guestbook?: GuestbookConfig;
  webdavBackup?: WebdavBackupConfig;
  r2Backup?: R2BackupConfig;
  externalApi?: ExternalApiConfig;
  externalBackend?: ExternalBackendConfig;
  shortLink?: ShortLinkConfig;
  turnstile?: TurnstileConfig;
  notifications?: NotificationsConfig;
  telegramPushConfig?: TelegramPushConfig;
  customDnsOverride?: string;
  dnsMode?: 'clean' | 'polluted';
  customPage?: CustomPageConfig;
  portalCustomPage?: PortalCustomPageConfig;
  nodeProbeConfig?: NodeProbeConfig;
  heroTitle1?: string;
  heroTitle2?: string;
  heroDescription?: string;

  [key: string]: unknown;
}

export interface RemoteBackupFile {
  name: string;
  path: string;
  kind?: 'json' | 'sqlite';
  size?: number;
  lastModified?: string;
}

export interface ParseSubscriptionNodeItem {
  name: string;
  url: string;
  protocol?: string;
  server?: string;
  port?: number;
  region?: string;
  rawFormat?: RawNodeConfigFormat;
  rawConfig?: Record<string, unknown>;
  dialerProxy?: string;
  [key: string]: unknown;
}

export interface ParseSubscriptionResponse {
  success: boolean;
  data?: {
    nodes: ParseSubscriptionNodeItem[];
    totalCount: number;
    detectedFormat?: string;
    stats?: {
      protocols?: Record<string, number>;
      regions?: Record<string, number>;
    };
  };
  error?: string;

  [key: string]: unknown;
}

export interface NodeMetadata {
  originalName: string;
  cleanName: string;
  multiplier: number;
  region: string;
  regionZh?: string;
  regionCode?: string;
  flag: string;
  tags: string[];
}

export interface ParsedNodeInfo {
  protocol: string;
  name: string;
  region: string;
  server?: string;
  port?: string | number;
  url: string;
}

export interface ClashProxy {
  name: string;
  type: string;
  server: string;
  port: number;
  udp?: boolean;
  tfo?: boolean;
  tls?: boolean;
  skipCertVerify?: boolean;
  'skip-cert-verify'?: boolean;
  servername?: string;
  sni?: string;
  metadata?: NodeMetadata | NodeIRMetadata;

  [key: string]: unknown;
}

export interface NormalizedCustomVisualRules {
  selectedRules: string[];
  customRules: CustomVisualRule[];
  groupByCountry: boolean;
  includeAutoSelect: boolean;

  [key: string]: unknown;
}

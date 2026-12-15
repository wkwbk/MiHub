/**
 * API端点定义常量
 * @author MiHub Team
 */

export const API_ENDPOINTS = {
  // 认证相关
  LOGIN: '/api/login',
  LOGOUT: '/api/logout',
  AUTH_PASSWORD: '/api/auth/password',
  AUTH_2FA_STATUS: '/api/auth/2fa/status',
  AUTH_2FA_SETUP: '/api/auth/2fa/setup',
  AUTH_2FA_ENABLE: '/api/auth/2fa/enable',
  AUTH_2FA_DISABLE: '/api/auth/2fa/disable',

  // 数据与设置相关
  DATA: '/api/data',
  SETTINGS: '/api/settings',
  SETTINGS_RESET: '/api/settings/reset',
  SETTINGS_ROTATE_TOKEN: '/api/settings/rotate-token',
  RULE_TEMPLATES: '/api/rule-templates',
  LOGS: '/api/logs',
  ANALYTICS: '/api/analytics',
  ANALYTICS_SUMMARY: '/api/analytics/summary',
  ANALYTICS_GEO: '/api/analytics/geo',
  ANALYTICS_RECENT: '/api/analytics/recent',

  // 细粒度资源 CRUD
  SUBSCRIPTIONS: '/api/subscriptions',
  SUBSCRIPTIONS_BATCH: '/api/subscriptions/batch',
  SUBSCRIPTIONS_BATCH_DELETE: '/api/subscriptions/batch-delete',
  SUBSCRIPTIONS_BATCH_TAGS: '/api/subscriptions/batch-tags',
  SUBSCRIPTIONS_BATCH_RENAME: '/api/subscriptions/batch-rename',
  SUBSCRIPTIONS_REORDER: '/api/subscriptions/reorder',

  NODES: '/api/nodes',
  NODES_BATCH: '/api/nodes/batch',
  NODES_BATCH_DELETE: '/api/nodes/batch-delete',
  NODES_BATCH_TAGS: '/api/nodes/batch-tags',
  NODES_BATCH_RENAME: '/api/nodes/batch-rename',
  NODES_REORDER: '/api/nodes/reorder',

  PROFILES: '/api/profiles',
  PROFILES_PREVIEW_SELF_HOSTED_SOURCE: '/api/profiles/preview-self-hosted-source',
  PROFILES_BATCH_DELETE: '/api/profiles/batch-delete',
  PROFILES_BATCH_TAGS: '/api/profiles/batch-tags',
  PROFILES_BATCH_RENAME: '/api/profiles/batch-rename',
  PROFILES_REORDER: '/api/profiles/reorder',
  MEMBERS: '/api/members',

  // 订阅与节点相关
  SUB_NODES: '/api/subscription-nodes',
  NODE_COUNT: '/api/node-count',
  NODES_INSPECT: '/api/nodes/inspect',
  NODES_TCPING: '/api/nodes/tcping',
  FETCH_EXTERNAL: '/api/fetch-external-url',
  PARSE_SUBSCRIPTION: '/api/parse-subscription',
  BATCH_UPDATE: '/api/batch-update-nodes',
  DETECT_AIRPORT_NAME: '/api/detect-airport-name',

  // 转换与短链服务
  SUBCONVERTER_TEST: '/api/subconverter/test',
  SUBCONVERTER_CONFIG: '/api/subconverter-config',
  SHORTLINK_TEST: '/api/shortlink/test',
  SHORTLINK_CREATE: '/api/shortlink/create',

  // 备份与 WebDAV / R2
  BACKUP_EXPORT: '/api/backup/export',
  BACKUP_RESTORE: '/api/backup/restore',
  BACKUP_SQLITE: '/api/backup/sqlite',
  BACKUP_WEBDAV_TEST: '/api/backup/webdav/test',
  BACKUP_WEBDAV_RUN: '/api/backup/webdav/run',
  BACKUP_WEBDAV_SQLITE: '/api/backup/webdav/sqlite',
  BACKUP_WEBDAV_LIST: '/api/backup/webdav/list',
  BACKUP_WEBDAV_DOWNLOAD: '/api/backup/webdav/download',
  BACKUP_WEBDAV_RESTORE: '/api/backup/webdav/restore',
  BACKUP_WEBDAV_DELETE: '/api/backup/webdav/delete',
  BACKUP_R2_TEST: '/api/backup/r2/test',
  BACKUP_R2_RUN: '/api/backup/r2/run',
  BACKUP_R2_SQLITE: '/api/backup/r2/sqlite',
  BACKUP_R2_LIST: '/api/backup/r2/list',
  BACKUP_R2_DOWNLOAD: '/api/backup/r2/download',
  BACKUP_R2_RESTORE: '/api/backup/r2/restore',
  BACKUP_R2_DELETE: '/api/backup/r2/delete',

  // 通知与 Telegram
  TEST_NOTIFICATION: '/api/test-notification',
  TELEGRAM_SETUP: '/api/telegram/setup',
  TELEGRAM_WEBHOOK: '/api/telegram/webhook',

  // 系统 TLS 与服务控制
  SYSTEM_TLS: '/api/system/tls',
  SYSTEM_TLS_TEST: '/api/system/tls/test',
  SYSTEM_TLS_RELOAD: '/api/system/tls/reload',
  SYSTEM_RESTART: '/api/system/restart',
  SYSTEM_LOGS: '/api/system/logs',
  SYSTEM_LOGS_WS: '/api/system/logs/ws',
  SYSTEM_LOGS_LEVEL: '/api/system/logs/level',
  SYSTEM_LOGS_DOWNLOAD: '/api/system/logs/download',
  SYSTEM_AUDIT_LOGS: '/api/system/audit-logs',
  SYSTEM_DIAGNOSTICS_BUNDLE: '/api/system/diagnostics/bundle',
  SYSTEM_ERROR_REPORT: '/api/system/error-report',
  SYSTEM_ERROR_REPORTS: '/api/system/error-reports',

  // 公开页与管理资源
  PUBLIC_CONFIG: '/api/public/config',
  PUBLIC_PROFILES: '/api/public/profiles',
  PUBLIC_PREVIEW: '/api/public/preview',
  PUBLIC_GUESTBOOK: '/api/public/guestbook',
  GUESTBOOK_MANAGE: '/api/guestbook/manage',
  CLIENTS: '/api/clients',
  PUBLIC_CORES: '/api/public/cores',
  PUBLIC_LINKS: '/api/public/links',
  GITHUB_RELEASE: '/api/github/release',
  RELEASES_BATCH: '/api/releases/batch',
  TOOLS_SUBSCRIPTION_SIMULATE: '/api/tools/subscription-simulate',

  // Agent 控制面
  AGENT_CONFIG: '/api/agent/config',
  AGENT_EVENTS_WS: '/api/agent/events/ws',
  AGENT_HEALTH: '/api/agent/health',
  AGENT_WORKERS: '/api/agent/workers',
  AGENT_WORKER_TAGS: '/api/agent/worker-tags',
  AGENT_INBOUNDS: '/api/agent/inbounds',
  AGENT_INBOUNDS_BATCH: '/api/agent/inbounds/batch',
  AGENT_INBOUNDS_DEPLOY_TEMPLATE: '/api/agent/inbounds/deploy-template',
  AGENT_USERS: '/api/agent/users',
  AGENT_USERS_BATCH: '/api/agent/users/batch',
  AGENT_HOSTS: '/api/agent/hosts',
  AGENT_OUTBOUNDS: '/api/agent/outbounds',
  AGENT_OUTBOUNDS_TEST: '/api/agent/outbounds/test',
  AGENT_ROUTING_PROFILES: '/api/agent/routing-profiles',
  AGENT_ROUTING_TEST: '/api/agent/routing/test',
  AGENT_BALANCERS: '/api/agent/balancers',
  AGENT_OBSERVATORY: '/api/agent/observatory',
  AGENT_DNS_ZONES: '/api/agent/dns/zones',
  AGENT_DNS_PROVIDERS: '/api/agent/dns-providers',
  AGENT_CERTS: '/api/agent/certs',
  AGENT_CERTS_UPLOAD: '/api/agent/certs/upload',
  AGENT_CORES_CAPABILITIES: '/api/agent/cores/capabilities',
  AGENT_PROBE: '/api/agent/probe',
  AGENT_PROBE_CORES: '/api/agent/probe/cores',
  AGENT_XRAY_UUID: '/api/agent/xray/uuid',
  AGENT_XRAY_REALITY_KEYPAIR: '/api/agent/xray/reality-keypair',
  AGENT_XRAY_REALITY_SCAN: '/api/agent/xray/reality-scan',
  AGENT_XRAY_WIREGUARD_KEYPAIR: '/api/agent/xray/wireguard-keypair',
  AGENT_XRAY_VLESS_ENCRYPTION_KEYPAIR: '/api/agent/xray/vless-encryption-keypair',
  AGENT_STATE_EXPORT: '/api/agent/state/export',
  AGENT_STATE_IMPORT: '/api/agent/state/import',
} as const;

export const AGENT_PATHS = {
  worker: (id: string) => `${API_ENDPOINTS.AGENT_WORKERS}/${encodeURIComponent(id)}`,
  workerCommand: (id: string) => `${API_ENDPOINTS.AGENT_WORKERS}/${encodeURIComponent(id)}/command`,
  workerLogs: (id: string) => `${API_ENDPOINTS.AGENT_WORKERS}/${encodeURIComponent(id)}/logs`,
  workerOutbounds: (id: string) => `${API_ENDPOINTS.AGENT_WORKERS}/${encodeURIComponent(id)}/outbounds`,
  workerOutbound: (id: string, outboundId: string) =>
    `${API_ENDPOINTS.AGENT_WORKERS}/${encodeURIComponent(id)}/outbounds/${encodeURIComponent(outboundId)}`,
  workerNetdiag: (id: string) => `${API_ENDPOINTS.AGENT_WORKERS}/${encodeURIComponent(id)}/netdiag`,
  workerMetricsHistory: (id: string) => `${API_ENDPOINTS.AGENT_WORKERS}/${encodeURIComponent(id)}/metrics-history`,
  workerConfigPreview: (id: string) => `${API_ENDPOINTS.AGENT_WORKERS}/${encodeURIComponent(id)}/config-preview`,
  workerCertsIssue: (id: string) => `${API_ENDPOINTS.AGENT_WORKERS}/${encodeURIComponent(id)}/certs/issue`,
  workerReconnect: (id: string) => `${API_ENDPOINTS.AGENT_WORKERS}/${encodeURIComponent(id)}/reconnect`,
  workerDdns: (id: string) => `${API_ENDPOINTS.AGENT_WORKERS}/${encodeURIComponent(id)}/ddns`,
  workerDdnsSync: (id: string) => `${API_ENDPOINTS.AGENT_WORKERS}/${encodeURIComponent(id)}/ddns/sync`,

  inbound: (id: string) => `${API_ENDPOINTS.AGENT_INBOUNDS}/${encodeURIComponent(id)}`,
  inboundToggle: (id: string) => `${API_ENDPOINTS.AGENT_INBOUNDS}/${encodeURIComponent(id)}/toggle`,
  inboundResetTraffic: (id: string) => `${API_ENDPOINTS.AGENT_INBOUNDS}/${encodeURIComponent(id)}/reset-traffic`,

  user: (id: string) => `${API_ENDPOINTS.AGENT_USERS}/${encodeURIComponent(id)}`,
  userToggle: (id: string) => `${API_ENDPOINTS.AGENT_USERS}/${encodeURIComponent(id)}/toggle`,
  userResetTraffic: (id: string) => `${API_ENDPOINTS.AGENT_USERS}/${encodeURIComponent(id)}/reset-traffic`,
  userKick: (id: string) => `${API_ENDPOINTS.AGENT_USERS}/${encodeURIComponent(id)}/kick`,

  host: (id: string) => `${API_ENDPOINTS.AGENT_HOSTS}/${encodeURIComponent(id)}`,
  hostToggle: (id: string) => `${API_ENDPOINTS.AGENT_HOSTS}/${encodeURIComponent(id)}/toggle`,

  outbound: (id: string) => `${API_ENDPOINTS.AGENT_OUTBOUNDS}/${encodeURIComponent(id)}`,
  outboundToggle: (id: string) => `${API_ENDPOINTS.AGENT_OUTBOUNDS}/${encodeURIComponent(id)}/toggle`,

  routingProfile: (id: string) => `${API_ENDPOINTS.AGENT_ROUTING_PROFILES}/${encodeURIComponent(id)}`,
  routingProfileToggle: (id: string) => `${API_ENDPOINTS.AGENT_ROUTING_PROFILES}/${encodeURIComponent(id)}/toggle`,

  balancer: (id: string) => `${API_ENDPOINTS.AGENT_BALANCERS}/${encodeURIComponent(id)}`,
  balancerToggle: (id: string) => `${API_ENDPOINTS.AGENT_BALANCERS}/${encodeURIComponent(id)}/toggle`,

  cert: (domain: string) => `${API_ENDPOINTS.AGENT_CERTS}/${encodeURIComponent(domain)}`,
  certPush: (domain: string) => `${API_ENDPOINTS.AGENT_CERTS}/${encodeURIComponent(domain)}/push`,
  certRenew: (domain: string) => `${API_ENDPOINTS.AGENT_CERTS}/${encodeURIComponent(domain)}/renew`,

  cloudflareZoneDns: (zoneId: string) => `${API_ENDPOINTS.AGENT_DNS_ZONES}/${encodeURIComponent(zoneId)}/dns`,
  cloudflareZoneDnsRecord: (zoneId: string, recordId: string) =>
    `${API_ENDPOINTS.AGENT_DNS_ZONES}/${encodeURIComponent(zoneId)}/dns/${encodeURIComponent(recordId)}`,
  cloudflareZoneDnsBatch: (zoneId: string) =>
    `${API_ENDPOINTS.AGENT_DNS_ZONES}/${encodeURIComponent(zoneId)}/dns/batch`,
  cloudflareZoneDnsUpsert: (zoneId: string) =>
    `${API_ENDPOINTS.AGENT_DNS_ZONES}/${encodeURIComponent(zoneId)}/dns/upsert`,
  cloudflareZoneDnsExport: (zoneId: string) =>
    `${API_ENDPOINTS.AGENT_DNS_ZONES}/${encodeURIComponent(zoneId)}/dns/export`,
  cloudflareZoneDnsImport: (zoneId: string) =>
    `${API_ENDPOINTS.AGENT_DNS_ZONES}/${encodeURIComponent(zoneId)}/dns/import`,
  dnsProvider: (id: string) => `${API_ENDPOINTS.AGENT_DNS_PROVIDERS}/${encodeURIComponent(id)}`,
  dnsProviderTest: (id: string) => `${API_ENDPOINTS.AGENT_DNS_PROVIDERS}/${encodeURIComponent(id)}/test`,
} as const;

export const PROFILE_SHARES_PATHS = {
  list: (profileId: string) => `${API_ENDPOINTS.PROFILES}/${encodeURIComponent(profileId)}/shares`,
  item: (profileId: string, shareId: string) =>
    `${API_ENDPOINTS.PROFILES}/${encodeURIComponent(profileId)}/shares/${encodeURIComponent(shareId)}`,
  rotateToken: (profileId: string, shareId: string) =>
    `${API_ENDPOINTS.PROFILES}/${encodeURIComponent(profileId)}/shares/${encodeURIComponent(shareId)}/rotate-token`,
  resetUsage: (profileId: string, shareId: string) =>
    `${API_ENDPOINTS.PROFILES}/${encodeURIComponent(profileId)}/shares/${encodeURIComponent(shareId)}/reset-usage`,
  batch: (profileId: string) => `${API_ENDPOINTS.PROFILES}/${encodeURIComponent(profileId)}/shares/batch`,
  ips: (profileId: string, shareId: string) =>
    `${API_ENDPOINTS.PROFILES}/${encodeURIComponent(profileId)}/shares/${encodeURIComponent(shareId)}/ips`,
  kickIp: (profileId: string, shareId: string) =>
    `${API_ENDPOINTS.PROFILES}/${encodeURIComponent(profileId)}/shares/${encodeURIComponent(shareId)}/ips/kick`,
} as const;

export const PROFILE_MEMBERS_PATHS = {
  list: (profileId: string) => `${API_ENDPOINTS.PROFILES}/${encodeURIComponent(profileId)}/members`,
  item: (profileId: string, memberId: string) =>
    `${API_ENDPOINTS.PROFILES}/${encodeURIComponent(profileId)}/members/${encodeURIComponent(memberId)}`,
} as const;

export const MEMBERS_PATHS = {
  list: () => API_ENDPOINTS.MEMBERS,
  item: (memberId: string) => `${API_ENDPOINTS.MEMBERS}/${encodeURIComponent(memberId)}`,
  resetTraffic: (memberId: string) => `${API_ENDPOINTS.MEMBERS}/${encodeURIComponent(memberId)}/reset-traffic`,
  kick: (memberId: string) => `${API_ENDPOINTS.MEMBERS}/${encodeURIComponent(memberId)}/kick`,
  trafficHistory: (memberId: string, hours = 24) =>
    `${API_ENDPOINTS.MEMBERS}/${encodeURIComponent(memberId)}/traffic-history?hours=${encodeURIComponent(String(hours))}`,
} as const;

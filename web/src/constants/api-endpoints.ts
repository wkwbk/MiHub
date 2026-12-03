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
  SETTINGS_ROTATE_TOKEN: '/api/settings/rotate_token',
  RULE_TEMPLATES: '/api/rule_templates',
  LOGS: '/api/logs',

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
  PROFILES_BATCH_DELETE: '/api/profiles/batch-delete',
  PROFILES_BATCH_TAGS: '/api/profiles/batch-tags',
  PROFILES_BATCH_RENAME: '/api/profiles/batch-rename',
  PROFILES_REORDER: '/api/profiles/reorder',

  // 订阅与节点相关
  SUB_NODES: '/api/subscription_nodes',
  NODE_COUNT: '/api/node_count',
  NODES_INSPECT: '/api/nodes/inspect',
  NODES_TCPING: '/api/nodes/tcping',
  FETCH_EXTERNAL: '/api/fetch_external_url',
  PARSE_SUBSCRIPTION: '/api/parse_subscription',
  BATCH_UPDATE: '/api/batch_update_nodes',
  DETECT_AIRPORT_NAME: '/api/detect_airport_name',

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
  TEST_NOTIFICATION: '/api/test_notification',
  TELEGRAM_SETUP: '/api/telegram/setup',
  TELEGRAM_WEBHOOK: '/api/telegram/webhook',

  // 系统 TLS 与服务控制
  SYSTEM_TLS: '/api/system/tls',
  SYSTEM_TLS_TEST: '/api/system/tls/test',
  SYSTEM_TLS_RELOAD: '/api/system/tls/reload',
  SYSTEM_RESTART: '/api/system/restart',

  // 公开页与管理资源
  PUBLIC_CONFIG: '/api/public_config',
  PUBLIC_PROFILES: '/api/public/profiles',
  PUBLIC_PREVIEW: '/api/public/preview',
  PUBLIC_GUESTBOOK: '/api/public/guestbook',
  GUESTBOOK_MANAGE: '/api/guestbook/manage',
  CLIENTS: '/api/clients',
  PUBLIC_CORES: '/api/public_cores',
  PUBLIC_LINKS: '/api/public_links',
  GITHUB_RELEASE: '/api/github/release',
  APPSTORE_RELEASE: '/api/appstore/release',
  RELEASES_BATCH: '/api/releases/batch',
} as const;

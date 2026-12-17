import type {
  AdvancedBaseConfig,
  CustomVisualRulesConfig,
  ExternalApiToken,
  ExternalBackendConfig,
  NodeProbeConfig,
  NotificationsConfig,
  OperatorRule,
  RegionOverrideRule,
  SmartPreset,
  TelegramPushConfig,
  TransformMode,
} from '../types.js';

export const DEFAULT_CUSTOM_VISUAL_RULES: CustomVisualRulesConfig = Object.freeze({
  customRules: [],
  groupByCountry: true,
  includeAutoSelect: true,
});

export const DEFAULT_ADVANCED_BASE_CONFIG: Readonly<AdvancedBaseConfig> = Object.freeze({
  enableClashApi: false,
  externalController: '0.0.0.0:9090',
  externalUiDownloadUrl: '',
  baseConfig: {
    singbox: '',
    clash: '',
    surge: '',
  },
});

export const DEFAULT_SUBCONVERTER_BACKEND = 'subapi.cmliussss.net';

export const DEFAULT_PROBE_URL = 'https://www.gstatic.com/generate_204';
export const DEFAULT_PROBE_DOWNLOAD_URL = 'https://speed.cloudflare.com/__down?bytes=25000000';

export const DEFAULT_NODE_PROBE_CONFIG: Readonly<NodeProbeConfig> = Object.freeze({
  preset: 'standard',
  testUrl: DEFAULT_PROBE_URL,
  downloadUrl: DEFAULT_PROBE_DOWNLOAD_URL,
  speedConcurrency: 2,
  speedTimeoutSec: 10,
});

export const DEFAULT_SHARED_SETTINGS = {
  fileName: 'MiHub',
  myToken: '',
  profileToken: 'sub',
  panelBasePath: '',
  publicUrl: '',
  tokenAutoRotate: {
    enabled: false,
    intervalDays: 2,
    lastRotatedAt: null as string | null,
  },
  defaultLocale: 'zh-CN',
  cronSecret: '',
  github: {
    token: '',
    proxy: '',
  },
  notifications: {
    telegram: {
      enabled: false,
      botToken: '',
      chatId: '',
    },
    webhook: {
      enabled: false,
      url: '',
      secret: '',
    },
    panelEvents: {
      enabled: true,
      subscriptionAccess: true,
      subscriptionSync: true,
      tokenRotate: true,
      guestbook: true,
      settingsUpdate: false,
    },
    agentAlerts: {
      enabled: false,
      telegramChatIdOverride: '',
      events: {
        workerOffline: true,
        coreError: true,
        certExpiring: true,
        quotaWarning: true,
        maxIpAlert: true,
      },
    },
  },
  telegramPushConfig: {
    enabled: false,
    useSharedBot: true,
    botToken: '',
    webhookSecret: '',
    pollingMode: false,
    allowedUserIds: [] as string[],
    allowAllUsers: false,
  },
  transformMode: 'smart' as TransformMode,
  smartPreset: 'balanced' as SmartPreset,
  enableRelay: false,
  templateConfig: '',
  customVisualRules: {
    ...DEFAULT_CUSTOM_VISUAL_RULES,
    customRules: [],
  } as CustomVisualRulesConfig,
  advancedBaseConfig: {
    ...DEFAULT_ADVANCED_BASE_CONFIG,
    baseConfig: { ...DEFAULT_ADVANCED_BASE_CONFIG.baseConfig },
  } as AdvancedBaseConfig,
  enableUdp: true,
  skipCertVerify: false,
  enableFlagEmoji: true,
  externalBackend: {
    url: DEFAULT_SUBCONVERTER_BACKEND,
    templateUrl: '',
    sort: false,
    tfo: false,
    list: false,
  } as ExternalBackendConfig,
  enableAccessLog: false,
  accessLogPersistenceMode: 'light',
  accessLogMaxEntries: 200,
  accessLogRetentionDays: 30,
  recordBlockedSubAccess: true,
  notifyThresholdDays: 3,
  notifyThresholdPercent: 90,
  enableTrafficNode: false,
  enablePublicPage: true,
  allowBrowserSubAccess: true,
  blockCrawlerSubAccess: true,
  subClientWhitelistOnly: false,
  blockCnCloudSubAccess: false,
  subPortalMode: 'portal' as 'portal' | 'redirect' | 'raw',
  subPortalRedirectUrl: '',
  subPortalTitle: '',
  subPortalNotice: '',
  defaultMultiSocksEnabled: false,
  defaultMultiSocksLite: false,
  defaultMultiSocksStartPort: 42001,
  defaultMultiSocksListen: '127.0.0.1' as '127.0.0.1' | '0.0.0.0',
  portalCustomPage: {
    enabled: false,
    type: 'html' as const,
    content: '',
    css: '',
    useDefaultLayout: true,
    hideBranding: false,
    hideHeader: false,
    hideFooter: false,
  },
  mergeExpireStrategy: 'max' as 'max' | 'min',
  disguise: {
    pageType: 'default' as 'default' | 'redirect',
    redirectUrl: '',
  },
  autoUpdateInterval: 360,
  profileUpdateInterval: 24,
  subFetchMinInterval: 15,
  subFetchLimitMode: 'cache' as 'cache' | 'strict',
  defaultPrefixSettings: {
    enableManualNodes: true,
    enableSubscriptions: true,
    manualNodePrefix: '\u624b\u52a8\u8282\u70b9',
    prependTagName: false,
  },
  defaultOperators: [] as OperatorRule[],
  manualNodeTagOrder: [] as string[],
  subscriptionTagOrder: [] as string[],
  profileTagOrder: [] as string[],
  dismissedHealthItems: [] as string[],
  customDnsOverride: '',
  dnsMode: 'clean' as 'clean' | 'polluted',
  regionOverrides: [] as RegionOverrideRule[],
  guestbook: {
    enabled: false,
    allowAnonymous: true,
  },
  webdavBackup: {
    enabled: false,
    endpoint: '',
    username: '',
    password: '',
    remotePath: '/MiHub',
    filenameTemplate: 'mihub-backup-{datetime}.json',
    backupScope: 'dataOnly' as 'dataOnly' | 'dataAndSettings',
    includeAgentState: false,
    includeSqliteBackup: false,
    autoBackup: false,
    interval: 'daily' as 'hourly' | 'daily' | 'weekly' | 'monthly',
    retentionCount: 7,
    lastCheckedAt: null as string | null,
    lastBackupAt: null as string | null,
    lastBackupStatus: null as string | null,
    lastBackupMessage: '',
    lastBackupFile: '',
  },
  r2Backup: {
    enabled: false,
    accountId: '',
    endpoint: '',
    region: 'auto',
    bucket: '',
    accessKeyId: '',
    secretAccessKey: '',
    prefix: 'MiHub',
    filenameTemplate: 'mihub-backup-{datetime}.json',
    backupScope: 'dataOnly' as 'dataOnly' | 'dataAndSettings',
    includeAgentState: false,
    includeSqliteBackup: false,
    autoBackup: false,
    interval: 'daily' as 'hourly' | 'daily' | 'weekly' | 'monthly',
    retentionCount: 7,
    lastCheckedAt: null as string | null,
    lastBackupAt: null as string | null,
    lastBackupStatus: null as string | null,
    lastBackupMessage: '',
    lastBackupFile: '',
  },
  externalApi: {
    enabled: false,
    tokens: [] as ExternalApiToken[],
  },
  shortLink: {
    enabled: false,
    provider: 'sink',
    apiUrl: '',
    apiToken: '',
  },
  turnstile: {
    enabled: false,
    siteKey: '',
    secretKey: '',
    enableForGuestbook: true,
    enableForLogin: false,
  },
  nodeProbeConfig: { ...DEFAULT_NODE_PROBE_CONFIG },
};

export function normalizeNotificationsConfig(raw?: Partial<NotificationsConfig> | null): NotificationsConfig {
  const defaults = DEFAULT_SHARED_SETTINGS.notifications;
  const src = raw && typeof raw === 'object' ? raw : undefined;
  const rawTg = src?.telegram && typeof src.telegram === 'object' ? src.telegram : undefined;
  const rawWh = src?.webhook && typeof src.webhook === 'object' ? src.webhook : undefined;
  const rawPanel = src?.panelEvents && typeof src.panelEvents === 'object' ? src.panelEvents : undefined;
  const rawAgent = src?.agentAlerts && typeof src.agentAlerts === 'object' ? src.agentAlerts : undefined;
  const rawAgentEvents = rawAgent?.events && typeof rawAgent.events === 'object' ? rawAgent.events : undefined;

  return {
    telegram: {
      enabled: Boolean(rawTg?.enabled),
      botToken: typeof rawTg?.botToken === 'string' ? rawTg.botToken : '',
      chatId: typeof rawTg?.chatId === 'string' ? rawTg.chatId : '',
      hasBotToken: Boolean(rawTg?.hasBotToken),
      clearBotToken: Boolean(rawTg?.clearBotToken),
    },
    webhook: {
      enabled: Boolean(rawWh?.enabled),
      url: typeof rawWh?.url === 'string' ? rawWh.url : '',
      secret: typeof rawWh?.secret === 'string' ? rawWh.secret : '',
      hasSecret: Boolean(rawWh?.hasSecret),
      clearSecret: Boolean(rawWh?.clearSecret),
    },
    panelEvents: {
      enabled: rawPanel?.enabled !== undefined ? Boolean(rawPanel.enabled) : defaults.panelEvents.enabled,
      subscriptionAccess:
        rawPanel?.subscriptionAccess !== undefined
          ? Boolean(rawPanel.subscriptionAccess)
          : defaults.panelEvents.subscriptionAccess,
      subscriptionSync:
        rawPanel?.subscriptionSync !== undefined
          ? Boolean(rawPanel.subscriptionSync)
          : defaults.panelEvents.subscriptionSync,
      tokenRotate:
        rawPanel?.tokenRotate !== undefined ? Boolean(rawPanel.tokenRotate) : defaults.panelEvents.tokenRotate,
      guestbook: rawPanel?.guestbook !== undefined ? Boolean(rawPanel.guestbook) : defaults.panelEvents.guestbook,
      settingsUpdate:
        rawPanel?.settingsUpdate !== undefined ? Boolean(rawPanel.settingsUpdate) : defaults.panelEvents.settingsUpdate,
    },
    agentAlerts: {
      enabled: Boolean(rawAgent?.enabled),
      telegramChatIdOverride:
        typeof rawAgent?.telegramChatIdOverride === 'string' ? rawAgent.telegramChatIdOverride : '',
      events: {
        workerOffline:
          rawAgentEvents?.workerOffline !== undefined
            ? Boolean(rawAgentEvents.workerOffline)
            : defaults.agentAlerts.events.workerOffline,
        coreError:
          rawAgentEvents?.coreError !== undefined
            ? Boolean(rawAgentEvents.coreError)
            : defaults.agentAlerts.events.coreError,
        certExpiring:
          rawAgentEvents?.certExpiring !== undefined
            ? Boolean(rawAgentEvents.certExpiring)
            : defaults.agentAlerts.events.certExpiring,
        quotaWarning:
          rawAgentEvents?.quotaWarning !== undefined
            ? Boolean(rawAgentEvents.quotaWarning)
            : defaults.agentAlerts.events.quotaWarning,
        maxIpAlert:
          rawAgentEvents?.maxIpAlert !== undefined
            ? Boolean(rawAgentEvents.maxIpAlert)
            : defaults.agentAlerts.events.maxIpAlert,
      },
    },
  };
}

export function normalizeTelegramPushConfig(raw?: Partial<TelegramPushConfig> | null): TelegramPushConfig {
  const defaults = DEFAULT_SHARED_SETTINGS.telegramPushConfig;
  const src = raw && typeof raw === 'object' ? raw : ({} as Partial<TelegramPushConfig>);
  return {
    ...defaults,
    ...src,
    enabled: Boolean(src.enabled),
    useSharedBot: src.useSharedBot !== undefined ? Boolean(src.useSharedBot) : true,
    botToken: typeof src.botToken === 'string' ? src.botToken : '',
    webhookSecret: typeof src.webhookSecret === 'string' ? src.webhookSecret : '',
    pollingMode: Boolean(src.pollingMode),
    allowedUserIds: Array.isArray(src.allowedUserIds) ? src.allowedUserIds.map((id) => String(id)) : [],
    allowAllUsers: Boolean(src.allowAllUsers),
    clearBotToken: Boolean(src.clearBotToken),
    clearWebhookSecret: Boolean(src.clearWebhookSecret),
  };
}

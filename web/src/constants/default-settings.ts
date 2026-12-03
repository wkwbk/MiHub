import type { AdvancedBaseConfig, CustomVisualRulesConfig, ExternalBackendConfig } from '@/core/types.js';
import { DEFAULT_SHARED_SETTINGS } from '@/core/domain/default-settings.js';

export const DEFAULT_SETTINGS = {
  ...DEFAULT_SHARED_SETTINGS,
  hasCronSecret: false,
  hasEnvCronSecret: false,
  clearCronSecret: false,
  customVisualRules: {
    ...DEFAULT_SHARED_SETTINGS.customVisualRules,
    customRules: [],
  } as CustomVisualRulesConfig,
  advancedBaseConfig: {
    ...DEFAULT_SHARED_SETTINGS.advancedBaseConfig,
    baseConfig: { ...DEFAULT_SHARED_SETTINGS.advancedBaseConfig.baseConfig },
  } as AdvancedBaseConfig,
  externalBackend: {
    ...DEFAULT_SHARED_SETTINGS.externalBackend,
  } as ExternalBackendConfig,
  defaultPrefixSettings: {
    ...DEFAULT_SHARED_SETTINGS.defaultPrefixSettings,
    subscriptionPrefix: '',
  },
  // 公告设置
  announcement: {
    enabled: false, // 是否启用公告
    title: '', // 公告标题
    content: '', // 公告内容（支持富文本/Markdown）
    type: 'info' as 'info' | 'warning' | 'success' | 'error', // 类型: 'info' | 'warning' | 'success' | 'error'
    dismissible: true, // 是否可关闭
    updatedAt: null as string | null, // 更新时间
  },
  // 短链服务设置（支持 Sink）
  shortLink: {
    ...DEFAULT_SHARED_SETTINGS.shortLink,
    hasToken: false,
  },
  // Cloudflare Turnstile 人机验证设置
  turnstile: {
    ...DEFAULT_SHARED_SETTINGS.turnstile,
    hasSecretKey: false,
    hasEnvKeys: false,
    loginDisabledByEnv: false,
  },
  // WebDAV 备份设置
  webdavBackup: {
    ...DEFAULT_SHARED_SETTINGS.webdavBackup,
    hasPassword: false,
  },
  // Cloudflare R2 备份设置
  r2Backup: {
    ...DEFAULT_SHARED_SETTINGS.r2Backup,
    hasSecretAccessKey: false,
  },
  // 自定义公开页
  customPage: {
    enabled: false,
    type: 'html',
    content: '',
    css: '',
    iframeUrl: '',
    iframeHeight: '100vh',
    iframeFullWidth: true,
    iframeAllowFullscreen: true,
    iframeFillViewport: false,
    iframePaddingY: '0px',
    iframeRadius: '0px',
    iframeShadow: false,
    useDefaultLayout: true,
    allowExternalStylesheets: false,
    allowScripts: false,
    hideBranding: false,
    hideHeader: false,
    hideFooter: false,
  },
  // 自定义订阅门户页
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
};

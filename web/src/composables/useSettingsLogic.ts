import { computed, getCurrentInstance, provide, ref } from 'vue';
import { getActivePinia } from 'pinia';
import router from '@/router';
import { useToastStore } from '@/stores/useToastStore.js';
import { useSettingsStore } from '@/stores/useSettingsStore.js';
import { useSessionStore } from '@/stores/useSessionStore.js';
import {
  buildPanelPath,
  DEFAULT_PANEL_BASE_PATH,
  extractPanelSubPath,
  getPanelBasePath,
  isWithinPanelBasePath,
  normalizePanelBasePath,
} from '@/utils/panel-path.js';
import { DEFAULT_SETTINGS } from '@/constants/default-settings.js';
import {
  SETTINGS_SERVER_SYNC_KEY,
  type PersistedSettingsPatch,
  type SyncPersistedSettingsFn,
} from '@/constants/settings-sync.js';
import type { ExternalApiConfig, SmartPreset, TransformMode } from '@/core/types.js';
import { normalizeNotificationsConfig, normalizeTelegramPushConfig } from '@/core/domain/default-settings.js';
import {
  type AppSettingsConfig,
  clearAppDataQueryCache,
  fetchSettingsWithQueryClient,
  type SaveSettingsResponse,
  syncSettingsSnapshotToCache,
} from '@/queries/useAppDataQueries.js';
import { QUERY_KEYS, resolveComponentQueryClient } from '@/lib/query-client.js';
import { fetchSettings, resetSettings, saveSettings } from '@/lib/api.js';
import { useBackupLogic } from '@/composables/useBackupLogic.js';
import { setLocale, t } from '@/i18n/index.js';
import { confirmAction } from '@/composables/useConfirm.js';
import { extractErrorMessage } from '@/utils/error-handler.js';
import { notifyShortLinkSync } from '@/utils/shortlink-sync.js';
import { clearAllPreferences } from '@/utils/local-preference.js';
import { isValidHttpUrlString } from '@/core/utils/url-validators.js';
import { normalizeAdvancedBaseConfig, normalizeCustomVisualRules } from '@/core/domain/visual-rules-catalog.js';

export interface DisguiseConfig {
  pageType: 'default' | 'redirect';
  redirectUrl: string;
}

export { SETTINGS_SERVER_SYNC_KEY, type PersistedSettingsPatch, type SyncPersistedSettingsFn };

function isPlainObject(value: unknown): value is Record<string, unknown> {
  return Boolean(value) && typeof value === 'object' && !Array.isArray(value);
}

function clonePlain<T>(value: T): T {
  if (Array.isArray(value)) {
    return value.map((item) => clonePlain(item)) as unknown as T;
  }
  if (isPlainObject(value)) {
    const out: Record<string, unknown> = {};
    for (const [key, entry] of Object.entries(value)) {
      out[key] = clonePlain(entry);
    }
    return out as T;
  }
  return value;
}

function mergeSettingsPatch(base: AppSettingsConfig, patch: PersistedSettingsPatch): AppSettingsConfig {
  const next: Record<string, unknown> = { ...base };
  for (const [key, val] of Object.entries(patch)) {
    if (val === undefined) continue;
    const prevVal = next[key];
    if (isPlainObject(val) && isPlainObject(prevVal)) {
      next[key] = {
        ...prevVal,
        ...clonePlain(val),
      };
    } else {
      next[key] = clonePlain(val);
    }
  }
  return next as AppSettingsConfig;
}

interface ApiFailureShape {
  success?: boolean;
  error?: string;
  message?: string;
}

function normalizeExternalApiConfig(value: unknown): ExternalApiConfig {
  const defaults = DEFAULT_SETTINGS.externalApi;
  const externalApi = value && typeof value === 'object' ? (value as Partial<ExternalApiConfig>) : {};
  const tokens = Array.isArray(externalApi.tokens)
    ? externalApi.tokens
        .map((item, index) => ({
          ...(typeof item?.id === 'string' && item.id.trim() ? { id: item.id.trim() } : {}),
          name: String(item?.name || `token-${index + 1}`).trim() || `token-${index + 1}`,
          token: String(item?.token || '').trim(),
          ...(item?.hasToken ? { hasToken: true } : {}),
          ...(typeof item?.tokenPreview === 'string' && item.tokenPreview.trim()
            ? { tokenPreview: item.tokenPreview.trim() }
            : {}),
        }))
        .filter((item) => item.token || item.name || item.hasToken)
    : [];

  return {
    ...defaults,
    ...externalApi,
    tokens: tokens.length > 0 ? tokens : defaults.tokens.map((item) => ({ ...item })),
  };
}

function normalizeSettingsObject(source: Partial<AppSettingsConfig> = {}): AppSettingsConfig {
  const merged = {
    ...DEFAULT_SETTINGS,
    ...source,
  } as AppSettingsConfig;
  const rawMode = String(source.transformMode || merged.transformMode || 'smart');
  merged.transformMode = (rawMode === 'template' || rawMode === 'external' ? rawMode : 'smart') as TransformMode;
  const rawPreset = String(source.smartPreset || merged.smartPreset || 'balanced');
  merged.smartPreset = (
    rawPreset === 'minimal' || rawPreset === 'balanced' || rawPreset === 'full' ? rawPreset : 'balanced'
  ) as SmartPreset;
  merged.enableRelay = Boolean(merged.enableRelay);
  merged.templateConfig = typeof merged.templateConfig === 'string' ? merged.templateConfig : '';
  merged.customVisualRules = normalizeCustomVisualRules(source.customVisualRules ?? merged.customVisualRules, {
    smartPreset: merged.smartPreset,
    allowEmptyName: true,
  });
  merged.advancedBaseConfig = normalizeAdvancedBaseConfig(source.advancedBaseConfig ?? merged.advancedBaseConfig);
  merged.enableUdp = merged.enableUdp !== false;
  merged.skipCertVerify = Boolean(merged.skipCertVerify);
  merged.enableFlagEmoji = merged.enableFlagEmoji !== false;
  const srcExternal =
    source.externalBackend && typeof source.externalBackend === 'object'
      ? source.externalBackend
      : merged.externalBackend;
  merged.externalBackend = {
    url:
      typeof srcExternal?.url === 'string' && srcExternal.url.trim()
        ? srcExternal.url.trim()
        : DEFAULT_SETTINGS.externalBackend.url,
    templateUrl: typeof srcExternal?.templateUrl === 'string' ? srcExternal.templateUrl : '',
    sort: Boolean(srcExternal?.sort),
    tfo: Boolean(srcExternal?.tfo),
    list: Boolean(srcExternal?.list),
  };
  merged.externalApi = normalizeExternalApiConfig(source.externalApi ?? merged.externalApi);
  merged.shortLink = {
    ...DEFAULT_SETTINGS.shortLink,
    ...(source.shortLink && typeof source.shortLink === 'object' ? source.shortLink : {}),
  };
  merged.turnstile = {
    ...DEFAULT_SETTINGS.turnstile,
    ...(source.turnstile && typeof source.turnstile === 'object' ? source.turnstile : {}),
  };
  merged.notifications = normalizeNotificationsConfig(source.notifications);
  merged.telegramPushConfig = normalizeTelegramPushConfig(source.telegramPushConfig);
  merged.cronSecret = typeof merged.cronSecret === 'string' ? merged.cronSecret : '';
  merged.hasCronSecret = Boolean(merged.hasCronSecret);
  merged.hasEnvCronSecret = Boolean(merged.hasEnvCronSecret);
  merged.clearCronSecret = Boolean(source.clearCronSecret);
  merged.subPortalMode =
    merged.subPortalMode === 'redirect' || merged.subPortalMode === 'raw' ? merged.subPortalMode : 'portal';
  merged.subPortalRedirectUrl = typeof merged.subPortalRedirectUrl === 'string' ? merged.subPortalRedirectUrl : '';
  merged.subPortalTitle = typeof merged.subPortalTitle === 'string' ? merged.subPortalTitle : '';
  merged.subPortalNotice = typeof merged.subPortalNotice === 'string' ? merged.subPortalNotice : '';
  merged.panelBasePath = typeof merged.panelBasePath === 'string' ? merged.panelBasePath : '';
  merged.defaultMultiSocksEnabled = Boolean(merged.defaultMultiSocksEnabled);
  merged.defaultMultiSocksLite = Boolean(merged.defaultMultiSocksLite);
  merged.dnsMode = merged.dnsMode === 'polluted' ? 'polluted' : 'clean';
  const parsedStartPort = Number(merged.defaultMultiSocksStartPort);
  merged.defaultMultiSocksStartPort =
    Number.isInteger(parsedStartPort) && parsedStartPort >= 1024 && parsedStartPort <= 60000 ? parsedStartPort : 42001;
  merged.defaultMultiSocksListen = merged.defaultMultiSocksListen === '0.0.0.0' ? '0.0.0.0' : '127.0.0.1';
  const rawPortalCustom =
    source.portalCustomPage && typeof source.portalCustomPage === 'object'
      ? source.portalCustomPage
      : merged.portalCustomPage;
  merged.portalCustomPage = {
    ...DEFAULT_SETTINGS.portalCustomPage,
    ...(rawPortalCustom && typeof rawPortalCustom === 'object' ? rawPortalCustom : {}),
    type: 'html',
  };
  return merged as AppSettingsConfig;
}

function stableStringify(value: unknown): string {
  if (value === null || typeof value !== 'object') {
    return JSON.stringify(value);
  }
  if (Array.isArray(value)) {
    return `[${value.map((item) => (item === undefined ? 'null' : stableStringify(item))).join(',')}]`;
  }
  const record = value as Record<string, unknown>;
  const keys = Object.keys(record).sort();
  const entries: string[] = [];
  for (const key of keys) {
    const entryValue = record[key];
    if (entryValue === undefined) continue;
    entries.push(`${JSON.stringify(key)}:${stableStringify(entryValue)}`);
  }
  return `{${entries.join(',')}}`;
}

function buildSettingsSnapshot(currentSettings: AppSettingsConfig, currentDisguise: DisguiseConfig): string {
  const {
    disguise: _omitDisguise,
    ...restSettings
  } = currentSettings;
  return stableStringify({
    settings: restSettings,
    disguise: {
      pageType: currentDisguise?.pageType === 'redirect' ? 'redirect' : 'default',
      redirectUrl: typeof currentDisguise?.redirectUrl === 'string' ? currentDisguise.redirectUrl : '',
    },
  });
}

/**
 * 设置页面的核心逻辑 composable，供 SettingsView.vue 使用
 */
export function useSettingsLogic(options: { initialLoading?: boolean } = {}) {
  const { showToast } = useToastStore();
  const capturedQueryClient = getActivePinia() ? resolveComponentQueryClient() : null;
  const getActiveQueryClient = () => {
    if (!getActivePinia()) return null;
    return capturedQueryClient || resolveComponentQueryClient();
  };

  // 使用备份 composable
  const { exportBackup, importBackup } = useBackupLogic();

  // ========== 状态定义 ==========
  const initialCachedSettings = getActiveQueryClient()?.getQueryData<Partial<AppSettingsConfig>>(QUERY_KEYS.settings);
  const hasInitialCache = Boolean(initialCachedSettings && typeof initialCachedSettings === 'object');
  const settings = ref<AppSettingsConfig>(
    normalizeSettingsObject(hasInitialCache ? initialCachedSettings : (DEFAULT_SETTINGS as Partial<AppSettingsConfig>)),
  );
  const isLoading = ref(Boolean(options.initialLoading) && !hasInitialCache);
  const isSaving = ref(false);

  // 嵌套配置对象（拦截响应策略）
  const initialDisguise = settings.value.disguise || DEFAULT_SETTINGS.disguise;
  const disguiseConfig = ref<DisguiseConfig>({
    pageType: initialDisguise?.pageType === 'redirect' ? 'redirect' : 'default',
    redirectUrl: typeof initialDisguise?.redirectUrl === 'string' ? initialDisguise.redirectUrl : '',
  });
  const savedBaselineSettings = ref<AppSettingsConfig>(clonePlain(settings.value));
  const savedDisguiseBaseline = ref<DisguiseConfig>(clonePlain(disguiseConfig.value));
  const savedSnapshot = computed(() =>
    buildSettingsSnapshot(savedBaselineSettings.value, savedDisguiseBaseline.value),
  );

  const syncStoreSnapshots = (patch: Partial<AppSettingsConfig>) => {
    const queryClient = getActiveQueryClient();
    if (getActivePinia()) {
      const settingsStore = useSettingsStore();
      const sessionStore = useSessionStore();
      settingsStore.updateConfig(patch);
      sessionStore.subscriptionConfig = {
        ...sessionStore.subscriptionConfig,
        ...patch,
      };
      syncSettingsSnapshotToCache(queryClient, patch);
      return sessionStore;
    }
    return null;
  };

  const applyLoadedSettings = (incoming: Partial<AppSettingsConfig> = {}): void => {
    const normalized = normalizeSettingsObject(incoming);
    settings.value = normalized;

    const incomingDisguise = normalized.disguise || DEFAULT_SETTINGS.disguise;
    const nextDisguise: DisguiseConfig = {
      pageType: incomingDisguise?.pageType === 'redirect' ? 'redirect' : 'default',
      redirectUrl: typeof incomingDisguise?.redirectUrl === 'string' ? incomingDisguise.redirectUrl : '',
    };
    disguiseConfig.value = nextDisguise;
    savedBaselineSettings.value = clonePlain(normalized);
    savedDisguiseBaseline.value = clonePlain(nextDisguise);

    // 应用默认显示语言设置
    if (normalized.defaultLocale) {
      setLocale(normalized.defaultLocale);
    }
  };

  /**
   * 原子同步由独立后端端点写入的服务端字段（如 Token 轮换、远程备份元数据、2FA configVersion），
   * 同时推进已保存基线、当前表单与全局 Store/缓存，既不产生误脏状态，也不覆盖用户未保存编辑。
   */
  const syncPersistedSettings: SyncPersistedSettingsFn = (patch) => {
    const nextBaseline = mergeSettingsPatch(savedBaselineSettings.value, patch);
    savedBaselineSettings.value = nextBaseline;
    settings.value = mergeSettingsPatch(settings.value, patch);

    const storePatch: Partial<AppSettingsConfig> = {};
    for (const [key, val] of Object.entries(patch)) {
      if (val === undefined) continue;
      (storePatch as Record<string, unknown>)[key] = clonePlain(nextBaseline[key as keyof AppSettingsConfig]);
    }
    if (Object.keys(storePatch).length > 0) {
      syncStoreSnapshots(storePatch);
    }
  };

  if (getCurrentInstance()) {
    provide(SETTINGS_SERVER_SYNC_KEY, syncPersistedSettings);
  }

  // ========== 计算属性 ==========
  const hasChanges = computed(() => {
    if (isLoading.value) return false;
    return buildSettingsSnapshot(settings.value, disguiseConfig.value) !== savedSnapshot.value;
  });
  const hasWhitespace = computed(() => {
    const fieldsCheck = ['fileName', 'myToken', 'profileToken', 'templateConfig'] as const;
    for (const key of fieldsCheck) {
      const value = settings.value[key];
      if (typeof value === 'string' && value && /\s/.test(value)) return true;
    }
    const extraFields = [
      settings.value.notifications?.telegram?.botToken,
      settings.value.notifications?.telegram?.chatId,
      settings.value.notifications?.agentAlerts?.telegramChatIdOverride,
      settings.value.telegramPushConfig?.botToken,
    ];
    for (const value of extraFields) {
      if (typeof value === 'string' && value && /\s/.test(value)) return true;
    }
    return false;
  });

  // ========== 核心函数 ==========

  /**
   * 从 API 加载设置（命中 Vue Query 缓存时零请求直返）
   */
  const loadSettings = async (options: { force?: boolean } = {}): Promise<void> => {
    const queryClient = getActiveQueryClient();
    const cachedSettings =
      !options.force && queryClient
        ? queryClient.getQueryData<Partial<AppSettingsConfig>>(QUERY_KEYS.settings)
        : undefined;
    const hasWarmCache = Boolean(cachedSettings && typeof cachedSettings === 'object');
    if (hasWarmCache) {
      applyLoadedSettings(cachedSettings);
      isLoading.value = false;
    } else {
      isLoading.value = true;
    }
    try {
      const result = (
        queryClient ? await fetchSettingsWithQueryClient(queryClient, options) : await fetchSettings()
      ) as ApiFailureShape & { success?: boolean; data?: unknown };
      if (result.success) {
        const incoming =
          result.data && typeof result.data === 'object' ? (result.data as Partial<AppSettingsConfig>) : {};
        if (!hasWarmCache || !hasChanges.value) {
          applyLoadedSettings(incoming);
        }
      } else {
        showToast(
          t('settings.loadFailedWithMessage', { message: result.error || result.message || t('settings.loadFailed') }),
          'error',
        );
        applyLoadedSettings(DEFAULT_SETTINGS as Partial<AppSettingsConfig>);
      }
    } catch {
      showToast(t('settings.loadFailed'), 'error');
      applyLoadedSettings(DEFAULT_SETTINGS as Partial<AppSettingsConfig>);
    } finally {
      isLoading.value = false;
    }
  };

  /**
   * 保存设置到 API
   */
  const handleSave = async (): Promise<boolean> => {
    if (isSaving.value || !hasChanges.value) return false;
    if (hasWhitespace.value) {
      showToast(t('settings.noWhitespace'), 'error');
      return false;
    }
    const redirectUrl = String(settings.value.subPortalRedirectUrl || '').trim();
    if (redirectUrl && !isValidHttpUrlString(redirectUrl)) {
      showToast(t('settings.invalidPortalRedirectUrlError'), 'error');
      return false;
    }
    const startPort = Number(settings.value.defaultMultiSocksStartPort);
    if (!Number.isInteger(startPort) || startPort < 1024 || startPort > 60000) {
      showToast(t('settings.invalidStartPortError'), 'error');
      return false;
    }

    isSaving.value = true;
    try {
      const normalizedExtApi = normalizeExternalApiConfig(settings.value.externalApi);
      settings.value.externalApi = normalizedExtApi;

      const restSettings = settings.value;

      const rawPanelBase = String(settings.value.panelBasePath || '').trim();
      const normalizedPanelBaseInput = rawPanelBase
        ? (() => {
            const candidate = normalizePanelBasePath(rawPanelBase);
            return candidate === DEFAULT_PANEL_BASE_PATH ? '' : candidate;
          })()
        : '';

      const settingsToSave: Partial<AppSettingsConfig> = {
        ...restSettings,
        panelBasePath: normalizedPanelBaseInput,
        externalApi: {
          ...normalizedExtApi,
          tokens: normalizedExtApi.tokens.filter((item) => Boolean(item.token || item.hasToken)),
        },
        notifications: normalizeNotificationsConfig(settings.value.notifications),
        telegramPushConfig: normalizeTelegramPushConfig(settings.value.telegramPushConfig),
        disguise: disguiseConfig.value,
        transformMode: settings.value.transformMode || 'smart',
        smartPreset: settings.value.smartPreset || 'balanced',
        enableRelay: Boolean(settings.value.enableRelay),
        templateConfig: String(settings.value.templateConfig || ''),
        customVisualRules: normalizeCustomVisualRules(settings.value.customVisualRules, {
          smartPreset: settings.value.smartPreset || 'balanced',
          allowEmptyName: false,
        }),
        advancedBaseConfig: normalizeAdvancedBaseConfig(settings.value.advancedBaseConfig),
        enableUdp: settings.value.enableUdp !== false,
        skipCertVerify: Boolean(settings.value.skipCertVerify),
        enableFlagEmoji: settings.value.enableFlagEmoji !== false,
        externalBackend: {
          url: String(settings.value.externalBackend?.url || DEFAULT_SETTINGS.externalBackend.url),
          templateUrl: String(settings.value.externalBackend?.templateUrl || ''),
          sort: Boolean(settings.value.externalBackend?.sort),
          tfo: Boolean(settings.value.externalBackend?.tfo),
          list: Boolean(settings.value.externalBackend?.list),
        },
      };

      const prevBasePath = getPanelBasePath();
      const result = (await saveSettings(settingsToSave)) as SaveSettingsResponse & ApiFailureShape;
      if (result.success) {
        const savedData = (
          result.data && typeof result.data === 'object' ? result.data : settingsToSave
        ) as Partial<AppSettingsConfig>;
        applyLoadedSettings(savedData);

        const sessionStore = syncStoreSnapshots(savedData);
        if (sessionStore && savedData.panelBasePath !== undefined) {
          const nextBasePath = sessionStore.applyPanelBasePath
            ? sessionStore.applyPanelBasePath(savedData.panelBasePath)
            : normalizePanelBasePath(savedData.panelBasePath);
          if (
            nextBasePath !== prevBasePath &&
            typeof router?.replace === 'function' &&
            router.currentRoute?.value?.path &&
            isWithinPanelBasePath(router.currentRoute.value.path, prevBasePath)
          ) {
            const subPath = extractPanelSubPath(router.currentRoute.value.path, prevBasePath);
            await router
              .replace({
                path: buildPanelPath(subPath, nextBasePath),
                query: router.currentRoute.value.query,
                hash: router.currentRoute.value.hash,
              })
              .catch(() => {});
          }
        }

        showToast(t('store.settingsUpdated'), 'success');
        notifyShortLinkSync(result, showToast);
        return true;
      } else {
        const isConflict = result.status === 409 || result.code === 'VERSION_CONFLICT';
        if (isConflict) {
          const conflictBody =
            result.data && typeof result.data === 'object' ? (result.data as Record<string, unknown>) : null;
          const latestServerData =
            conflictBody && conflictBody.data && typeof conflictBody.data === 'object'
              ? (conflictBody.data as Partial<AppSettingsConfig>)
              : (conflictBody as Partial<AppSettingsConfig> | null);
          if (latestServerData) {
            applyLoadedSettings(latestServerData);
            syncStoreSnapshots(latestServerData);
          }
          const queryClient = getActiveQueryClient();
          if (queryClient) {
            void queryClient.invalidateQueries({ queryKey: QUERY_KEYS.settings });
          }
        }
        throw new Error(result.error || result.message || t('settings.saveFailed'));
      }
    } catch (error: unknown) {
      showToast(extractErrorMessage(error, t('settings.saveFailed')), 'error');
      return false;
    } finally {
      isSaving.value = false;
    }
  };

  /**
   * 处理恢复出厂设置
   */
  const handleReset = async (): Promise<void> => {
    const firstConfirmed = await confirmAction({
      message: t('settings.resetConfirm'),
      variant: 'danger',
    });
    if (!firstConfirmed) {
      return;
    }

    const secondConfirmed = await confirmAction({
      message: t('settings.resetConfirmAgain'),
      variant: 'danger',
    });
    if (!secondConfirmed) {
      return;
    }

    isLoading.value = true;
    try {
      const result = (await resetSettings()) as ApiFailureShape;
      if (result.success) {
        clearAllPreferences();
        const queryClient = getActiveQueryClient();
        if (queryClient) {
          clearAppDataQueryCache(queryClient);
        }
        showToast(t('settings.resetSuccess'), 'success');
        setTimeout(() => window.location.assign(DEFAULT_PANEL_BASE_PATH), 1500);
      } else {
        showToast(
          t('settings.resetFailedWithMessage', {
            message: result.error || result.message || t('settings.resetRequestFailed'),
          }),
          'error',
        );
      }
    } catch {
      showToast(t('settings.resetRequestFailed'), 'error');
    } finally {
      isLoading.value = false;
    }
  };

  return {
    settings,
    disguiseConfig,
    isLoading,
    isSaving,
    hasWhitespace,
    hasChanges,
    loadSettings,
    handleSave,
    handleReset,
    syncPersistedSettings,
    exportBackup,
    importBackup,
  };
}

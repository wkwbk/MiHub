import { computed, ref } from 'vue';
import { defineStore } from 'pinia';
import router from '@/router';
import { login as apiLogin, logoutSession } from '@/lib/api/auth.js';
import { fetchInitialData } from '@/lib/api/resources.js';
import { fetchPublicConfig } from '@/lib/api/settings.js';
import { handleError } from '@/utils/error-handler.js';
import { useDataStore } from '@/stores/useDataStore.js';
import { useSettingsStore } from '@/stores/useSettingsStore.js';
import type { RawAppDataPayload } from '@/queries/useAppDataQueries.js';
import { t } from '@/i18n/index.js';
import {
  DEFAULT_PANEL_BASE_PATH,
  getPanelBasePath,
  getPanelDashboardPath,
  getPanelLoginPath,
  isCustomPanelBasePath,
  isWithinPanelBasePath,
  normalizePanelBasePath,
  panelBasePathRef,
  readBootstrappedAppConfig,
  resolveSafeLoginRedirect,
  setPanelBasePath,
} from '@/utils/panel-path.js';
import { readBootstrappedPublicData } from '@/utils/public-bootstrap.js';

export type SessionState = 'loading' | 'loggedIn' | 'loggedOut';

interface TurnstilePublicConfig {
  siteKey: string;
  enableForGuestbook: boolean;
  enableForLogin: boolean;

  [key: string]: unknown;
}

interface CustomPagePublicConfig {
  enabled: boolean;
  useDefaultLayout: boolean;
  hideBranding: boolean;
  hideHeader: boolean;
  hideFooter: boolean;

  [key: string]: unknown;
}

export interface PublicConfig {
  enablePublicPage: boolean;
  isLoginPath: boolean;
  hasCustomPanelPath: boolean;
  panelBasePath?: string;
  defaultLocale?: string;
  turnstile: TurnstilePublicConfig;
  customPage: CustomPagePublicConfig;

  [key: string]: unknown;
}

function inferCustomBaseFromCurrentPath(pathname: string): string {
  const clean = String(pathname || '')
    .trim()
    .replace(/\/+$/, '');
  if (!clean || clean === '/') return '';
  return isCustomPanelBasePath(clean) ? normalizePanelBasePath(clean) : '';
}

export const useSessionStore = defineStore('session', () => {
  const defaultPublicConfig: PublicConfig = Object.freeze({
    enablePublicPage: true,
    isLoginPath: false,
    hasCustomPanelPath: false,
    turnstile: {
      siteKey: '',
      enableForGuestbook: false,
      enableForLogin: false,
    },
    customPage: {
      enabled: false,
      useDefaultLayout: true,
      hideBranding: false,
      hideHeader: false,
      hideFooter: false,
    },
  });

  function mergePublicConfig(base: PublicConfig, incoming?: Partial<PublicConfig> | null): PublicConfig {
    return {
      ...base,
      ...incoming,
      turnstile: {
        ...base.turnstile,
        ...incoming?.turnstile,
      },
      customPage: {
        ...base.customPage,
        ...incoming?.customPage,
      },
    };
  }

  const isLoggingOut = ref(false);

  const disabledPublicConfig: PublicConfig = Object.freeze({
    ...defaultPublicConfig,
    enablePublicPage: false,
  });

  const initialBootstrap = readBootstrappedAppConfig();
  const initialPublicBootstrap = readBootstrappedPublicData();
  const hasBootstrappedSession = ref(Boolean(initialPublicBootstrap));

  const sessionState = ref<SessionState>(
    initialPublicBootstrap ? (initialPublicBootstrap.authenticated ? 'loggedIn' : 'loggedOut') : 'loading',
  );

  const fallbackPublicConfig = mergePublicConfig(defaultPublicConfig, {
    hasCustomPanelPath: Boolean(initialBootstrap?.hasCustomPanelPath),
    ...(initialBootstrap?.panelBasePath ? { panelBasePath: initialBootstrap.panelBasePath } : {}),
  });
  const bootstrappedPublicConfig = initialPublicBootstrap
    ? mergePublicConfig(fallbackPublicConfig, initialPublicBootstrap.publicConfig)
    : fallbackPublicConfig;

  const publicConfig = ref<PublicConfig>(bootstrappedPublicConfig);

  function resolveInitialVerifiedPanelBasePath(): string {
    if (initialPublicBootstrap) {
      const cfg = bootstrappedPublicConfig;
      if (typeof cfg.panelBasePath === 'string' && cfg.panelBasePath.trim()) {
        const normalized = setPanelBasePath(cfg.panelBasePath);
        return cfg.hasCustomPanelPath && (cfg.isLoginPath || initialPublicBootstrap.authenticated) ? normalized : '';
      }
      if (!cfg.hasCustomPanelPath) {
        setPanelBasePath(DEFAULT_PANEL_BASE_PATH);
        return '';
      }
    }
    return initialBootstrap?.hasCustomPanelPath && initialBootstrap?.panelBasePath
      ? normalizePanelBasePath(initialBootstrap.panelBasePath)
      : '';
  }

  const verifiedPanelBasePath = ref(resolveInitialVerifiedPanelBasePath());
  const hasLoadedPublicConfig = ref(Boolean(initialPublicBootstrap));

  const panelBasePath = computed(() => {
    const configPath = useSettingsStore().config?.panelBasePath;
    if (typeof configPath === 'string' && configPath.trim()) {
      return normalizePanelBasePath(configPath);
    }
    if (verifiedPanelBasePath.value) {
      return verifiedPanelBasePath.value;
    }
    const pubPath = publicConfig.value?.panelBasePath;
    if (typeof pubPath === 'string' && pubPath.trim()) {
      return normalizePanelBasePath(pubPath);
    }
    return panelBasePathRef.value || DEFAULT_PANEL_BASE_PATH;
  });

  function applyPanelBasePath(nextBasePath: unknown): string {
    const normalized = setPanelBasePath(nextBasePath);
    const hasCustom = isCustomPanelBasePath(normalized);
    verifiedPanelBasePath.value = hasCustom ? normalized : '';
    publicConfig.value = {
      ...publicConfig.value,
      hasCustomPanelPath: hasCustom,
      panelBasePath: normalized,
    };
    return normalized;
  }

  async function checkSession(): Promise<void> {
    const currentPathname = typeof window !== 'undefined' ? window.location?.pathname || '' : '';
    const [dataResult, pConfigResult] = await Promise.all([fetchInitialData(), fetchPublicConfig()]);

    if (pConfigResult.success) {
      const nextPublicConfig = pConfigResult.data as PublicConfig;
      publicConfig.value = nextPublicConfig;
      if (typeof nextPublicConfig.panelBasePath === 'string' && nextPublicConfig.panelBasePath.trim()) {
        const normalized = setPanelBasePath(nextPublicConfig.panelBasePath);
        if (nextPublicConfig.hasCustomPanelPath && nextPublicConfig.isLoginPath) {
          verifiedPanelBasePath.value = normalized;
        } else if (!nextPublicConfig.hasCustomPanelPath) {
          verifiedPanelBasePath.value = '';
        }
      } else if (!nextPublicConfig.hasCustomPanelPath) {
        verifiedPanelBasePath.value = '';
        setPanelBasePath(DEFAULT_PANEL_BASE_PATH);
      } else if (nextPublicConfig.isLoginPath) {
        const inferred = inferCustomBaseFromCurrentPath(currentPathname);
        if (inferred) {
          verifiedPanelBasePath.value = setPanelBasePath(inferred);
        }
      }
      hasLoadedPublicConfig.value = true;
    } else if (!hasLoadedPublicConfig.value) {
      publicConfig.value = {
        ...disabledPublicConfig,
        turnstile: { ...disabledPublicConfig.turnstile },
        customPage: { ...disabledPublicConfig.customPage },
      };
      verifiedPanelBasePath.value = '';
    }

    if (dataResult.success) {
      const payload = dataResult.data as RawAppDataPayload;
      if (payload?.config) {
        useSettingsStore().setConfig(payload.config);
        const rawConfigPath = payload.config.panelBasePath;
        if (rawConfigPath !== undefined) {
          const resolvedBase = setPanelBasePath(rawConfigPath);
          if (isCustomPanelBasePath(resolvedBase)) {
            verifiedPanelBasePath.value = resolvedBase;
          } else {
            verifiedPanelBasePath.value = '';
          }
        }
      }

      const dataStore = useDataStore();
      dataStore.hydrateFromData(payload);

      sessionState.value = 'loggedIn';

      if (
        typeof window !== 'undefined' &&
        router?.currentRoute?.value?.name === 'Entrance' &&
        typeof router?.replace === 'function' &&
        window.location?.pathname &&
        isWithinPanelBasePath(window.location.pathname, getPanelBasePath())
      ) {
        void router
          .replace(`${window.location.pathname}${window.location.search || ''}${window.location.hash || ''}`)
          .catch(() => {});
      }
    } else {
      if (dataResult.errorType === 'auth') {
        sessionState.value = 'loggedOut';
      } else {
        console.error('Session check failed:', dataResult.error);
        handleError(
          new Error(dataResult.error || t('settings.sessionCheckFailed')),
          t('settings.sessionCheckContext'),
          {
            errorType: dataResult.errorType,
          },
        );
        sessionState.value = 'loggedOut';
      }
    }
  }

  async function login(password: string, turnstileToken = '', totpCode = '', preAuthToken = ''): Promise<void> {
    const result = await apiLogin(password, turnstileToken, totpCode, preAuthToken);
    if (result.success) {
      const authenticated = await handleLoginSuccess();
      if (!authenticated) {
        throw new Error(t('settings.sessionCheckFailed'));
      }
      const targetBase = panelBasePath.value;
      const targetDashboard = getPanelDashboardPath(targetBase);
      const currentPath = router.currentRoute?.value?.path;
      const disallow = [getPanelLoginPath(targetBase)];
      if (currentPath && currentPath !== targetDashboard) {
        disallow.push(currentPath);
      }
      const target = resolveSafeLoginRedirect(router.currentRoute?.value?.query?.redirect, targetDashboard, disallow);
      await router.push(target);
    } else {
      const err = new Error(result.error || t('settings.loginFailed')) as Error & {
        code?: string;
        requires2FA?: boolean;
        preAuthToken?: string;
      };
      const rawData = result.data && typeof result.data === 'object' ? (result.data as Record<string, unknown>) : {};
      if (result.code) err.code = result.code;
      if (rawData.requires2FA) err.requires2FA = true;
      if (typeof rawData.preAuthToken === 'string') err.preAuthToken = rawData.preAuthToken;
      throw err;
    }
  }

  async function handleLoginSuccess(): Promise<boolean> {
    await checkSession();
    return sessionState.value === 'loggedIn';
  }

  let logoutInFlightPromise: Promise<boolean | undefined> | null = null;

  const loginPath = computed(() => {
    if (publicConfig.value?.hasCustomPanelPath) {
      const ownPath = useSettingsStore().config?.panelBasePath;
      if (typeof ownPath === 'string' && isCustomPanelBasePath(ownPath)) {
        return getPanelLoginPath(ownPath);
      }
      if (verifiedPanelBasePath.value && isCustomPanelBasePath(verifiedPanelBasePath.value)) {
        return getPanelLoginPath(verifiedPanelBasePath.value);
      }
      const pubPath = publicConfig.value?.panelBasePath;
      if (typeof pubPath === 'string' && isCustomPanelBasePath(pubPath)) {
        return getPanelLoginPath(pubPath);
      }
      return '/';
    }
    return getPanelLoginPath(panelBasePath.value);
  });

  function syncVerifiedCustomPanelPath(): void {
    if (!publicConfig.value?.hasCustomPanelPath) return;
    const knownBase = panelBasePath.value;
    if (knownBase && isCustomPanelBasePath(knownBase)) {
      verifiedPanelBasePath.value = knownBase;
      publicConfig.value = {
        ...publicConfig.value,
        isLoginPath: true,
        panelBasePath: knownBase,
      };
    }
  }

  async function handleUnauthorized(): Promise<boolean> {
    if (sessionState.value !== 'loggedIn') return false;
    syncVerifiedCustomPanelPath();
    sessionState.value = 'loggedOut';
    useDataStore().clearCachedData();
    return true;
  }

  function logout(): Promise<boolean | undefined> {
    if (logoutInFlightPromise) {
      return logoutInFlightPromise;
    }

    logoutInFlightPromise = (async (): Promise<boolean | undefined> => {
      let logoutConfirmed = false;
      try {
        await logoutSession();
        logoutConfirmed = true;
      } catch (error: unknown) {
        console.warn('Logout request failed:', error);
      }

      if (!logoutConfirmed) {
        const sessionCheck = await fetchInitialData();
        if (sessionCheck.success || sessionCheck.errorType !== 'auth') {
          sessionState.value = 'loggedIn';
          handleError(new Error(t('settings.logoutFailed')), t('settings.logoutContext'), {
            errorType: 'logout_failed',
          });
          return false;
        }
      }

      syncVerifiedCustomPanelPath();

      const isPublicEnabled = publicConfig.value?.enablePublicPage !== false;
      const targetPath = isPublicEnabled ? '/' : loginPath.value;

      isLoggingOut.value = true;
      try {
        sessionState.value = 'loggedOut';

        const dataStore = useDataStore();
        dataStore.clearCachedData();

        await Promise.resolve(router.push({ path: targetPath })).catch(() => {});
      } finally {
        isLoggingOut.value = false;
      }
      return undefined;
    })().finally(() => {
      logoutInFlightPromise = null;
    });

    return logoutInFlightPromise;
  }

  return {
    sessionState,
    hasBootstrappedSession,
    isLoggingOut,
    panelBasePath,
    loginPath,
    publicConfig,
    verifiedPanelBasePath,
    applyPanelBasePath,
    checkSession,
    handleUnauthorized,
    login,
    logout,
  };
});

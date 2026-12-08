<script lang="ts" setup>
import { computed, defineAsyncComponent, onMounted, onUnmounted, ref, watch } from 'vue';
import { Globe } from '@lucide/vue';
import RouteErrorBoundary from '@/components/ui/RouteErrorBoundary.vue';
import RouteProgressBar from '@/components/ui/RouteProgressBar.vue';
import ConfirmDialog from '@/components/ui/ConfirmDialog.vue';
import { TooltipProvider } from '@/components/ui/tooltip/index.js';
import { useRouteLoading } from '@/composables/useRouteLoading.js';
import { useRoute, useRouter } from 'vue-router';
import { useThemeStore } from '@/stores/useThemeStore.js';
import { useSessionStore } from '@/stores/useSessionStore.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { useDataStore } from '@/stores/useDataStore.js';
import { useVersionStore } from '@/stores/useVersionStore.js';
import { storeToRefs } from 'pinia';
import NavBar from '@/components/layout/NavBar.vue';
import DesktopContextMenu from '@/components/ui/DesktopContextMenu.vue';
import { useI18n } from '@/i18n/index.js';
import { configureAuthGuard, translateRouteTitle } from '@/router/index.js';
import { getPanelDashboardPath } from '@/utils/panel-path.js';
import { readBootstrappedPortalData } from '@/utils/portal-bootstrap.js';
import { installDesktopAppGuards, isDesktopApp, scrollPrimaryContainerToTop } from '@/utils/desktop.js';
import { useEverOpened } from '@/composables/useLazyModal.js';

const DesktopTitleBar = defineAsyncComponent(() => import('@/components/layout/DesktopTitleBar.vue'));
const DesktopSidebar = defineAsyncComponent(() => import('@/components/layout/DesktopSidebar.vue'));
const Login = defineAsyncComponent(() => import('@/views/LoginView.vue'));
const NotFound = defineAsyncComponent(() => import('@/views/NotFound.vue'));
const SubscriptionPortalView = defineAsyncComponent(() => import('@/views/SubscriptionPortalView.vue'));
const Toast = defineAsyncComponent(() => import('@/components/ui/Toast.vue'));
const Footer = defineAsyncComponent(() => import('@/components/layout/Footer.vue'));
const Header = defineAsyncComponent(() => import('@/components/layout/Header.vue'));
const ScrollToTop = defineAsyncComponent(() => import('@/components/ui/ScrollToTop.vue'));
const VersionChangelogModal = defineAsyncComponent(() => import('@/components/modals/VersionChangelogModal.vue'));

const route = useRoute();
const router = useRouter();
const { isNavigating, progress, isFadingOut, showSlowIndicator, pendingPath } = useRouteLoading(router);
const { t, locale } = useI18n();
const portalData = ref(readBootstrappedPortalData());
const themeStore = useThemeStore();
const { theme } = storeToRefs(themeStore);
const { initTheme } = themeStore;

const sessionStore = useSessionStore();
const { sessionState, isLoggingOut, loginPath, panelBasePath } = storeToRefs(sessionStore);
const { checkSession, login, logout } = sessionStore;

const toastStore = useToastStore();

const dataStore = useDataStore();

const versionStore = useVersionStore();
const {
  showModal: showVersionChangelogModal,
  showUpdateNotice,
  latestRelease: versionReleaseInfo,
  currentVersion,
} = storeToRefs(versionStore);
const mountVersionChangelogModal = useEverOpened(showVersionChangelogModal);

const isLoggedIn = computed(() => sessionState.value === 'loggedIn');
const isPublicRoute = computed(() => route.meta.isPublic);
const isCustomPublicPageRoute = computed(() => route.name === 'Home');
const isSessionLoading = computed(() => sessionState.value === 'loading');

const isRedirectingFromProtectedRoute = computed(
  () =>
    sessionState.value === 'loggedOut' &&
    Boolean(route.meta?.requiresAuth) &&
    (isLoggingOut.value || route.path !== loginPath.value),
);

configureAuthGuard(() => ({
  state: sessionState.value,
  loginPath: loginPath.value,
  panelBasePath: panelBasePath.value,
}));

const showModernNavBar = computed(() => isLoggedIn.value);
const shouldHidePublicBranding = computed(() => {
  if (isLoggedIn.value || !isCustomPublicPageRoute.value) return false;
  return (
    sessionStore.publicConfig?.customPage?.enabled === true &&
    sessionStore.publicConfig?.customPage?.hideBranding === true
  );
});
const shouldHidePublicHeader = computed(() => {
  if (isLoggedIn.value || !isCustomPublicPageRoute.value) return false;
  return (
    sessionStore.publicConfig?.customPage?.enabled === true &&
    sessionStore.publicConfig?.customPage?.hideHeader === true
  );
});

const shouldHidePublicFooter = computed(() => {
  if (isLoggedIn.value || !isCustomPublicPageRoute.value) return false;
  return (
    sessionStore.publicConfig?.customPage?.enabled === true &&
    sessionStore.publicConfig?.customPage?.hideFooter === true
  );
});

const showLegacyHeader = computed(() => {
  if (showModernNavBar.value) return false;
  if (isSessionLoading.value || !isPublicRoute.value) return false;
  return !shouldHidePublicHeader.value;
});
const isDesktop = isDesktopApp();
const useDesktopShell = computed(() => isDesktop && !portalData.value && !isCustomPageFullWidth.value);
const showPublicFooter = computed(() => {
  return !shouldHidePublicFooter.value;
});
const shouldShowFooter = computed(
  () => !isDesktop && !isSessionLoading.value && (!isPublicRoute.value || showPublicFooter.value),
);

const shouldCenterMain = computed(
  () =>
    sessionState.value !== 'loggedIn' &&
    sessionState.value !== 'loading' &&
    (!isPublicRoute.value || route.name === 'Entrance' || route.name === 'PanelLogin'),
);

const loginComponent = computed(() => {
  return sessionStore.publicConfig?.hasCustomPanelPath ? NotFound : Login;
});

const APP_DATA_ROUTE_NAMES = new Set(['Dashboard', 'SubscriptionGroups', 'ManualNodes', 'MySubscriptions']);

const refreshAppDataIfNeeded = () => {
  if (!isLoggedIn.value) return;
  if (typeof route.name === 'string' && APP_DATA_ROUTE_NAMES.has(route.name)) {
    void dataStore.refreshIfStale();
  }
};

const handleAppVisibilityChange = () => {
  if (typeof document !== 'undefined' && document.visibilityState === 'visible') {
    refreshAppDataIfNeeded();
  }
};

let cleanupDesktopGuards: (() => void) | null = null;

onMounted(async () => {
  initTheme();
  cleanupDesktopGuards = installDesktopAppGuards(router);
  if (portalData.value) {
    return;
  }
  window.addEventListener('mihub:unauthorized', handleUnauthorized);
  document.addEventListener('visibilitychange', handleAppVisibilityChange);
  await checkSession();
});

watch(
  () => [
    route.fullPath,
    sessionStore.publicConfig?.customPage?.enabled,
    sessionStore.publicConfig?.customPage?.hideBranding,
    portalData.value?.title,
    // 切换语言时也要重算标题，否则会一直停在启动时的语言
    locale.value,
  ],
  () => {
    if (typeof document === 'undefined') return;
    if (portalData.value) {
      const hidePortalBranding = Boolean(
        portalData.value.portalCustomPage?.enabled && portalData.value.portalCustomPage?.hideBranding,
      );
      document.title = hidePortalBranding ? portalData.value.title : `${portalData.value.title} - MiHub`;
      return;
    }
    const rawTitle = translateRouteTitle(route, t);
    document.title = shouldHidePublicBranding.value
      ? rawTitle || document.title || ''
      : rawTitle
        ? `${rawTitle} - MiHub`
        : 'MiHub';
  },
  { immediate: true },
);

let versionCheckTimer: ReturnType<typeof setTimeout> | null = null;

function clearVersionCheckTimer() {
  if (versionCheckTimer !== null) {
    clearTimeout(versionCheckTimer);
    versionCheckTimer = null;
  }
}

onUnmounted(() => {
  window.removeEventListener('mihub:unauthorized', handleUnauthorized);
  if (typeof document !== 'undefined') {
    document.removeEventListener('visibilitychange', handleAppVisibilityChange);
  }
  clearVersionCheckTimer();
  cleanupDesktopGuards?.();
  cleanupDesktopGuards = null;
});

watch(
  sessionState,
  async (newVal) => {
    clearVersionCheckTimer();
    if (newVal === 'loggedIn') {
      await dataStore.fetchData();

      // 延迟检查版本，避免阻塞首屏渲染与核心数据加载
      versionCheckTimer = setTimeout(() => {
        versionCheckTimer = null;
        if (sessionState.value === 'loggedIn') {
          versionStore.checkVersion(false).catch(() => {});
        }
      }, 3000);
    }
  },
  { immediate: true },
);

const handleVersionModalConfirm = () => {
  versionStore.closeModal();
};

const handleVersionModalSuppress = () => {
  versionStore.suppressUpdateModal();
};

const redirectUnauthenticatedRoute = () => {
  if (isLoggingOut.value) return;
  if (sessionState.value !== 'loggedOut' || !route.meta?.requiresAuth) return;
  if (route.path === loginPath.value) return;
  const dashboardPath = getPanelDashboardPath(panelBasePath.value);
  const query = route.fullPath && route.fullPath !== dashboardPath ? { redirect: route.fullPath } : undefined;
  router.replace({ path: loginPath.value, ...(query ? { query } : {}) }).catch(() => {});
};

const handleUnauthorized = async () => {
  const changed = await sessionStore.handleUnauthorized();
  if (!changed) return;
  toastStore.showToast(t('settings.authFailedRelogin'), 'error');
  redirectUnauthenticatedRoute();
};

watch([sessionState, isLoggingOut, () => route.fullPath, loginPath, panelBasePath], redirectUnauthenticatedRoute, {
  immediate: true,
});

watch(
  () => route.name,
  () => {
    refreshAppDataIfNeeded();
  },
);

watch(
  () => route.path,
  () => {
    if (useDesktopShell.value) {
      scrollPrimaryContainerToTop('auto');
    }
  },
);

const isCustomPageFullWidth = computed(() => {
  if (sessionState.value === 'loading') return false;
  const cp = sessionStore.publicConfig?.customPage;
  if (cp?.enabled !== true || cp?.useDefaultLayout !== false) return false;
  return isCustomPublicPageRoute.value;
});
</script>

<template>
  <TooltipProvider :delay-duration="250">
    <div
      :class="[
        theme,
        useDesktopShell
          ? 'h-screen overflow-hidden flex flex-col text-fg transition-colors duration-200 bg-canvas'
          : 'min-h-screen flex flex-col text-fg transition-colors duration-200 bg-canvas',
      ]"
    >
      <template v-if="portalData">
        <SubscriptionPortalView :portal-data="portalData" />
        <Toast />
        <ScrollToTop />
      </template>

      <template v-else>
        <RouteProgressBar
          :is-fading-out="isFadingOut"
          :is-navigating="isNavigating"
          :progress="progress"
          :show-slow-indicator="showSlowIndicator"
        />

        <DesktopTitleBar v-if="useDesktopShell" :is-logged-in="isLoggedIn" @logout="logout" />
        <NavBar v-else-if="showModernNavBar" :is-logged-in="true" :pending-path="pendingPath" @logout="logout" />
        <Header
          v-else-if="showLegacyHeader"
          :hide-branding="shouldHidePublicBranding"
          :is-logged-in="isLoggedIn"
          @logout="logout"
        />

        <div :class="useDesktopShell ? 'flex flex-1 min-h-0 overflow-hidden' : 'contents'">
          <DesktopSidebar v-if="useDesktopShell && isLoggedIn" :pending-path="pendingPath" />

          <div
            :class="useDesktopShell ? 'flex-1 min-w-0 min-h-0 overflow-y-auto overscroll-contain' : 'contents'"
            :data-desktop-scroll-container="useDesktopShell ? 'true' : undefined"
          >
            <main
              :class="[
                isCustomPageFullWidth
                  ? 'grow w-full min-h-dvh'
                  : shouldCenterMain
                    ? [
                        'grow app-page-container py-6 flex items-center justify-center',
                        useDesktopShell ? 'min-h-full' : '',
                      ]
                    : isLoggedIn
                      ? ['grow w-full', useDesktopShell ? 'pb-5' : showModernNavBar ? 'app-page-bottom-nav' : 'pb-6']
                      : ['grow app-page-container app-page-top', useDesktopShell ? 'pb-5' : 'pb-6'],
                {
                  'ios-header-padding': showLegacyHeader,
                },
              ]"
            >
              <div
                v-if="sessionState === 'loading' || isRedirectingFromProtectedRoute"
                aria-live="polite"
                class="flex flex-col items-center justify-center p-8 min-h-[60vh] select-none"
                role="status"
              >
                <div class="relative flex items-center justify-center mb-6">
                  <div class="w-12 h-12 rounded-full border border-line"></div>
                  <div
                    class="absolute inset-0 w-12 h-12 rounded-full border border-transparent border-t-fg animate-spin"
                  ></div>
                  <div class="absolute inset-0 flex items-center justify-center text-fg-subtle">
                    <Globe class="w-5 h-5" stroke-width="1.75" />
                  </div>
                </div>
                <div class="flex flex-col items-center gap-1.5">
                  <span class="font-display font-semibold tracking-tight text-sm text-fg"> MiHub </span>
                  <span class="text-xs font-mono text-fg-subtle">
                    {{ t('common.loading') }}
                  </span>
                </div>
              </div>

              <template v-else-if="isLoggedIn">
                <div v-if="showUpdateNotice && versionReleaseInfo" class="app-page-container pt-4">
                  <div class="rounded-md border border-line bg-surface card-shadow px-4 py-3 text-fg">
                    <div class="flex items-start justify-between gap-4">
                      <div class="space-y-1">
                        <p class="text-sm font-semibold text-fg flex items-center gap-2 font-mono">
                          <span class="h-1.5 w-1.5 rounded-full bg-amber-500 shrink-0"></span>
                          {{
                            t('notices.updateAvailable', {
                              version: versionReleaseInfo.tag_name,
                            })
                          }}
                        </p>
                        <p class="text-xs sm:text-sm text-fg-muted font-mono">
                          {{ t('notices.currentVersion', { version: currentVersion }) }}
                        </p>
                        <div class="flex flex-wrap items-center gap-3 pt-0.5">
                          <button
                            class="inline-flex items-center gap-1.5 text-xs sm:text-sm font-mono font-medium text-fg underline decoration-line-strong underline-offset-4 hover:text-fg-muted transition-colors cursor-pointer"
                            type="button"
                            @click="versionStore.openModal"
                          >
                            {{ t('actions.viewChangelog') }}
                          </button>
                          <a
                            v-if="versionReleaseInfo.html_url"
                            :href="versionReleaseInfo.html_url"
                            class="inline-flex items-center gap-2 text-xs sm:text-sm font-mono font-medium text-fg-muted underline decoration-line underline-offset-4 hover:text-fg transition-colors"
                            rel="noopener noreferrer"
                            target="_blank"
                          >
                            {{ t('actions.viewReleaseNotes') }}
                          </a>
                        </div>
                      </div>
                      <button
                        class="rounded-md border border-line bg-transparent px-2.5 py-1 text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors shrink-0 cursor-pointer"
                        type="button"
                        @click="versionStore.dismissUpdateNotice"
                      >
                        {{ t('actions.gotIt') }}
                      </button>
                    </div>
                  </div>
                </div>

                <router-view v-slot="{ Component, route: currentRoute }">
                  <RouteErrorBoundary :reset-key="currentRoute.fullPath">
                    <transition mode="out-in" name="route-fade">
                      <div
                        v-if="Component"
                        :key="currentRoute.path"
                        :class="
                          currentRoute.meta?.hasWorkspaceSubnav || isCustomPageFullWidth
                            ? 'w-full'
                            : 'app-page-container app-page-top'
                        "
                      >
                        <component :is="Component" />
                      </div>
                    </transition>
                  </RouteErrorBoundary>
                </router-view>
              </template>

              <template v-else-if="isPublicRoute">
                <router-view v-slot="{ Component, route: currentRoute }">
                  <RouteErrorBoundary :reset-key="currentRoute.fullPath">
                    <transition mode="out-in" name="route-fade">
                      <component :is="Component" v-if="Component" :key="currentRoute.path" />
                    </transition>
                  </RouteErrorBoundary>
                </router-view>
              </template>

              <template v-else>
                <component
                  :is="loginComponent"
                  :login="login"
                  :show-back-home="sessionStore.publicConfig?.enablePublicPage !== false"
                />
              </template>
            </main>
          </div>
        </div>

        <Toast />
        <ConfirmDialog />
        <DesktopContextMenu />
        <VersionChangelogModal
          v-if="mountVersionChangelogModal"
          :current-version="currentVersion"
          :release="versionReleaseInfo || undefined"
          :show="showVersionChangelogModal"
          @confirm="handleVersionModalConfirm"
          @suppress="handleVersionModalSuppress"
          @update:show="versionStore.closeModal"
        />
        <Footer v-if="shouldShowFooter" :has-mobile-nav="showModernNavBar" :hide-branding="shouldHidePublicBranding" />
        <ScrollToTop v-if="!isDesktop && (isLoggedIn || isPublicRoute)" />
      </template>
    </div>
  </TooltipProvider>
</template>

<style>
.fade-enter-active,
.fade-leave-active {
  transition: opacity 0.15s ease;
}

.fade-enter-from,
.fade-leave-to {
  opacity: 0;
}

.route-fade-enter-active {
  transition: opacity 0.16s ease-out;
}

.route-fade-leave-active {
  transition: opacity 0.1s ease-in;
}

.route-fade-enter-from,
.route-fade-leave-to {
  opacity: 0;
}

.slide-fade-enter-active,
.slide-fade-leave-active {
  transition: all 0.3s ease;
}

.slide-fade-enter-from,
.slide-fade-leave-to {
  transform: translateY(-10px);
  opacity: 0;
}

@supports (-webkit-touch-callout: none) {
  .ios-header-padding {
    padding-top: calc(env(safe-area-inset-top, 0px) + 80px) !important;
  }
}
</style>

import type { RouteLocationNormalizedLoaded, RouteRecordRaw } from 'vue-router';
import { createRouter, createWebHistory } from 'vue-router';
import { isChunkLoadError, shouldReloadForChunkError } from '@/utils/chunk-reload.js';
import { extractErrorMessage } from '@/utils/error-handler.js';
import type { PrefetchLoader } from '@/utils/prefetch.js';
import { prefetchLoader } from '@/utils/prefetch.js';
import {
  extractPanelSubPath,
  getPanelBasePath,
  getPanelDashboardPath,
  getPanelLoginPath,
  isWithinPanelBasePath,
  normalizePanelBasePath,
  panelBasePathRef,
  registerPanelBaseChangeHandler,
} from '@/utils/panel-path.js';

export interface AuthGuardContext {
  state: string;
  loginPath?: string;
  panelBasePath?: string;
}

export type AuthContextResolver = () => AuthGuardContext;

/**
 * 解析路由页标题。
 *
 * 路由表是**模块级常量**，只会在应用启动时求值一次，所以那里不能直接写
 * `t('...')` —— 否则切换语言后标题永远是启动时的那个。约定：
 * - 需要翻译的页面放 `meta.titleKey`（i18n key）
 * - 品牌名等无需翻译的放 `meta.title`（字面量）
 */
export function translateRouteTitle(
  route: RouteLocationNormalizedLoaded | { meta?: Record<string, unknown> } | null | undefined,
  translate: (key: string) => string,
): string {
  const key = typeof route?.meta?.titleKey === 'string' ? route.meta.titleKey : '';
  if (key) return translate(key);
  return route?.meta?.title ? String(route.meta.title) : '';
}

const DashboardView = () => import('@/views/DashboardView.vue');
const SubscriptionGroupsView = () => import('@/views/SubscriptionGroupsView.vue');
const ManualNodesView = () => import('@/views/ManualNodesView.vue');
const MySubscriptionsView = () => import('@/views/MySubscriptionsView.vue');
const AgentHubView = () => import('@/views/AgentHubView.vue');
const LogsCenterView = () => import('@/views/LogsCenterView.vue');
const SettingsView = () => import('@/views/SettingsView.vue');
const HomeView = () => import('@/views/HomeView.vue');
const EntranceView = () => import('@/views/Entrance.vue');

const ROUTE_PREFETCH_SUB_LOADERS: Record<string, PrefetchLoader> = {
  '/dashboard': DashboardView,
  '/subscriptions': SubscriptionGroupsView,
  '/nodes': ManualNodesView,
  '/profiles': MySubscriptionsView,
  '/hosts': AgentHubView,
  '/analytics': DashboardView,
  '/logs': LogsCenterView,
  '/settings': SettingsView,
};

export function prefetchRoute(path: string): void {
  if (path === '/') {
    prefetchLoader(HomeView);
    return;
  }
  const subPath = isWithinPanelBasePath(path) ? extractPanelSubPath(path) : path;
  const loader = ROUTE_PREFETCH_SUB_LOADERS[subPath];
  if (loader) {
    prefetchLoader(loader);
  }
}

let authContextResolver: AuthContextResolver = () => ({
  state: 'loading',
  loginPath: getPanelLoginPath(),
  panelBasePath: getPanelBasePath(),
});

export function configureAuthGuard(resolver: AuthContextResolver | null | undefined): void {
  authContextResolver = typeof resolver === 'function' ? resolver : authContextResolver;
}

export function buildPanelRoutes(basePath: string): RouteRecordRaw[] {
  const cleanBase = normalizePanelBasePath(basePath);
  return [
    {
      path: cleanBase,
      name: 'PanelLogin',
      component: EntranceView,
      meta: { title: 'MiHub', isPublic: true },
    },
    {
      path: `${cleanBase}/dashboard`,
      name: 'Dashboard',
      component: DashboardView,
      meta: { titleKey: 'pageTitles.dashboard', requiresAuth: true, hasWorkspaceSubnav: true },
    },
    {
      path: `${cleanBase}/subscriptions`,
      name: 'SubscriptionGroups',
      component: SubscriptionGroupsView,
      meta: { titleKey: 'pageTitles.groups', requiresAuth: true },
    },
    {
      path: `${cleanBase}/nodes`,
      name: 'ManualNodes',
      component: ManualNodesView,
      meta: { titleKey: 'pageTitles.nodes', requiresAuth: true },
    },
    {
      path: `${cleanBase}/profiles`,
      name: 'MySubscriptions',
      component: MySubscriptionsView,
      meta: { titleKey: 'pageTitles.subscriptions', requiresAuth: true },
    },
    {
      path: `${cleanBase}/hosts`,
      name: 'AgentHub',
      component: AgentHubView,
      meta: { titleKey: 'pageTitles.agents', requiresAuth: true, hasWorkspaceSubnav: true },
    },
    {
      path: `${cleanBase}/analytics`,
      name: 'Analytics',
      redirect: (to) => ({
        path: `${cleanBase}/dashboard`,
        query: { ...to.query, tab: 'analytics' },
      }),
      meta: { titleKey: 'pageTitles.analytics', requiresAuth: true },
    },
    {
      path: `${cleanBase}/logs`,
      name: 'LogsCenter',
      component: LogsCenterView,
      meta: { titleKey: 'pageTitles.logs', requiresAuth: true, hasWorkspaceSubnav: true },
    },
    {
      path: `${cleanBase}/settings`,
      name: 'Settings',
      component: SettingsView,
      meta: { titleKey: 'pageTitles.settings', requiresAuth: true, hasWorkspaceSubnav: true },
    },
  ];
}

const ENTRANCE_ROUTE: RouteRecordRaw = {
  path: '/:pathMatch(.*)*',
  name: 'Entrance',
  component: EntranceView,
  meta: { title: 'MiHub', isPublic: true },
};

const MANAGED_PANEL_ROUTE_NAMES = [
  'Dashboard',
  'SubscriptionGroups',
  'ManualNodes',
  'MySubscriptions',
  'AgentHub',
  'Analytics',
  'LogsCenter',
  'Settings',
  'PanelLogin',
  'Entrance',
] as const;

let currentRegisteredPanelBase = getPanelBasePath();

const routes: RouteRecordRaw[] = [
  {
    path: '/',
    name: 'Home',
    component: HomeView,
    meta: { titleKey: 'pageTitles.publicPage', isPublic: true },
  },
  ...buildPanelRoutes(currentRegisteredPanelBase),
  ENTRANCE_ROUTE,
];

if (typeof window !== 'undefined' && 'scrollRestoration' in window.history) {
  window.history.scrollRestoration = 'manual';
}

const router = createRouter({
  history: createWebHistory(),
  routes,
  scrollBehavior(to, from, savedPosition) {
    if (savedPosition) {
      return savedPosition;
    } else {
      return { top: 0 };
    }
  },
});

export function syncRouterPanelBasePath(nextBasePath: string): string {
  const normalized = normalizePanelBasePath(nextBasePath);
  if (panelBasePathRef.value !== normalized) {
    panelBasePathRef.value = normalized;
  }
  if (currentRegisteredPanelBase === normalized) {
    return normalized;
  }
  for (const name of MANAGED_PANEL_ROUTE_NAMES) {
    if (router.hasRoute(name)) {
      router.removeRoute(name);
    }
  }
  for (const route of buildPanelRoutes(normalized)) {
    router.addRoute(route);
  }
  router.addRoute(ENTRANCE_ROUTE);
  currentRegisteredPanelBase = normalized;
  return normalized;
}

registerPanelBaseChangeHandler((nextBasePath) => {
  syncRouterPanelBasePath(nextBasePath);
});

// 自动恢复动态 chunk 加载失败导致的白屏
router.onError((error: unknown) => {
  const message = extractErrorMessage(error);
  if (isChunkLoadError(message) && shouldReloadForChunkError()) {
    window.location.reload();
  }
});

router.beforeEach((to) => {
  const context = authContextResolver() || {};
  const resolvedPanelBase = context.panelBasePath || getPanelBasePath();
  const resolvedLoginPath = context.loginPath || getPanelLoginPath(resolvedPanelBase);
  const resolvedDashboardPath = getPanelDashboardPath(resolvedPanelBase);

  if (context.state === 'loggedIn' && (to.name === 'PanelLogin' || to.name === 'Entrance')) {
    const cleanToPath = to.path.replace(/\/+$/, '') || '/';
    if (cleanToPath === resolvedLoginPath) {
      return { path: resolvedDashboardPath, replace: true };
    }
  }

  if (!to.meta.requiresAuth) return true;

  if (context.state === 'loading') return true;
  if (context.state === 'loggedIn') return true;

  return {
    path: resolvedLoginPath,
    ...(to.fullPath && to.fullPath !== resolvedDashboardPath ? { query: { redirect: to.fullPath } } : {}),
  };
});

export default router;

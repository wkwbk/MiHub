import { ref } from 'vue';

export const DEFAULT_PANEL_BASE_PATH = '/panel';

/**
 * 与后端 internal/api/page_access.go 的 PanelAdminSubRoutes 保持严格一致的管理后台子路径集合。
 */
export const PANEL_ADMIN_SUB_ROUTES = Object.freeze([
  '/dashboard',
  '/subscriptions',
  '/sources',
  '/hosts',
  '/settings',
] as const);

export const APP_CONFIG_SCRIPT_ID = '__MIHUB_APP_CONFIG__';

export interface AppBootstrapConfig {
  panelBasePath?: string;
  hasCustomPanelPath: boolean;
}

type PanelBaseChangeHandler = (nextBasePath: string) => void;
let panelBaseChangeHandler: PanelBaseChangeHandler | null = null;

export function registerPanelBaseChangeHandler(handler: PanelBaseChangeHandler | null): void {
  panelBaseChangeHandler = handler;
}

export function normalizePanelBasePath(raw: unknown): string {
  if (typeof raw !== 'string') return DEFAULT_PANEL_BASE_PATH;
  const trimmed = raw.trim().replace(/^\/+|\/+$/g, '');
  if (!trimmed || trimmed.toLowerCase() === 'panel') {
    return DEFAULT_PANEL_BASE_PATH;
  }
  return `/${trimmed}`;
}

export function isCustomPanelBasePath(raw: unknown): boolean {
  return normalizePanelBasePath(raw) !== DEFAULT_PANEL_BASE_PATH;
}

export function readBootstrappedAppConfig(): AppBootstrapConfig | null {
  if (typeof document === 'undefined') return null;
  const scriptEl = document.getElementById(APP_CONFIG_SCRIPT_ID);
  const rawJson = scriptEl?.textContent?.trim();
  if (!rawJson) return null;

  try {
    const parsed = JSON.parse(rawJson) as Partial<AppBootstrapConfig> | null;
    if (!parsed || typeof parsed !== 'object') return null;
    const hasCustomPanelPath = Boolean(parsed.hasCustomPanelPath);
    const rawBase = typeof parsed.panelBasePath === 'string' ? parsed.panelBasePath.trim() : '';
    return {
      hasCustomPanelPath,
      ...(rawBase ? { panelBasePath: normalizePanelBasePath(rawBase) } : {}),
    };
  } catch {
    return null;
  }
}

const initialBootstrap = readBootstrappedAppConfig();
export const panelBasePathRef = ref<string>(
  initialBootstrap?.panelBasePath ? normalizePanelBasePath(initialBootstrap.panelBasePath) : DEFAULT_PANEL_BASE_PATH,
);

export function getPanelBasePath(): string {
  return panelBasePathRef.value || DEFAULT_PANEL_BASE_PATH;
}

export function setPanelBasePath(nextBasePath: unknown): string {
  const normalized = normalizePanelBasePath(nextBasePath);
  panelBasePathRef.value = normalized;
  panelBaseChangeHandler?.(normalized);
  return normalized;
}

export function buildPanelPath(subPath = '', basePath?: string): string {
  const cleanBase = normalizePanelBasePath(basePath ?? getPanelBasePath());
  const trimmedSub = String(subPath || '')
    .trim()
    .replace(/^\/+|\/+$/g, '');
  if (!trimmedSub) {
    return cleanBase;
  }
  return `${cleanBase}/${trimmedSub}`;
}

export function getPanelLoginPath(basePath?: string): string {
  return normalizePanelBasePath(basePath ?? getPanelBasePath());
}

export function getPanelDashboardPath(basePath?: string): string {
  return buildPanelPath('/dashboard', basePath);
}

export function isWithinPanelBasePath(pathname: string, basePath?: string): boolean {
  const pathOnly =
    String(pathname || '')
      .split(/[?#]/)[0]
      .trim()
      .replace(/\/+$/, '') || '/';
  const cleanBase = normalizePanelBasePath(basePath ?? getPanelBasePath());
  return pathOnly === cleanBase || pathOnly.startsWith(`${cleanBase}/`);
}

export function extractPanelSubPath(pathname: string, basePath?: string): string {
  const pathOnly =
    String(pathname || '')
      .split(/[?#]/)[0]
      .trim()
      .replace(/\/+$/, '') || '/';
  const cleanBase = normalizePanelBasePath(basePath ?? getPanelBasePath());
  if (pathOnly === cleanBase) return '';
  if (pathOnly.startsWith(`${cleanBase}/`)) {
    return pathOnly.slice(cleanBase.length);
  }
  return '';
}

function normalizePathOnly(raw: string): string {
  return (
    String(raw || '')
      .split(/[?#]/)[0]
      .replace(/\/+$/, '') || '/'
  );
}

/**
 * 解析登录成功后的安全跳转路径，仅允许站内相对路径且排除登录页自身。
 */
export function resolveSafeLoginRedirect(
  rawRedirect: unknown,
  fallback = getPanelDashboardPath(DEFAULT_PANEL_BASE_PATH),
  disallowPaths: string[] = [],
): string {
  const candidate = Array.isArray(rawRedirect) ? rawRedirect[0] : rawRedirect;
  if (typeof candidate !== 'string') return fallback;
  const trimmed = candidate.trim();
  if (!trimmed.startsWith('/') || trimmed.startsWith('//')) {
    return fallback;
  }
  const pathnameOnly = normalizePathOnly(trimmed);
  const normalizedFallback = normalizePathOnly(fallback);
  const inferredLoginPath = normalizedFallback.endsWith('/dashboard')
    ? normalizedFallback.slice(0, -'/dashboard'.length) || '/'
    : '';
  const normalizedDisallowed = new Set([
    ...(inferredLoginPath && inferredLoginPath !== normalizedFallback ? [inferredLoginPath] : []),
    ...disallowPaths.map((p) => normalizePathOnly(p)),
  ]);
  if (normalizedDisallowed.has(pathnameOnly)) {
    return fallback;
  }
  return trimmed;
}

export interface LocationLike {
  pathname?: string;
  search?: string;
  hash?: string;
}

const ADMIN_SUB_ROUTE_SET = new Set<string>(PANEL_ADMIN_SUB_ROUTES);

/**
 * 根据恢复接口返回的新 panelBasePath 计算刷新目标站内 URL。
 * 保留已知管理子路由（如 /settings）及 query/hash；否则回退到 {nextBase}/dashboard。
 * 若响应未提供 panelBasePath，返回 null 由调用方回退到原页 reload。
 */
export function resolvePostRestoreReloadUrl(
  nextPanelBasePath: unknown,
  currentLocation?: LocationLike | null,
  currentBasePath?: string,
): string | null {
  if (typeof nextPanelBasePath !== 'string' || !nextPanelBasePath.trim()) {
    return null;
  }
  const normalizedNextBase = normalizePanelBasePath(nextPanelBasePath);
  const normalizedPrevBase = normalizePanelBasePath(currentBasePath ?? getPanelBasePath());
  const loc = currentLocation ?? (typeof window !== 'undefined' ? window.location : null);
  const pathname = loc?.pathname || '';
  const suffix = `${loc?.search || ''}${loc?.hash || ''}`;

  let subPath = '';
  if (pathname && isWithinPanelBasePath(pathname, normalizedPrevBase)) {
    subPath = extractPanelSubPath(pathname, normalizedPrevBase);
  } else if (pathname && isWithinPanelBasePath(pathname, normalizedNextBase)) {
    subPath = extractPanelSubPath(pathname, normalizedNextBase);
  }

  if (subPath && ADMIN_SUB_ROUTE_SET.has(subPath)) {
    return `${buildPanelPath(subPath, normalizedNextBase)}${suffix}`;
  }
  return `${getPanelDashboardPath(normalizedNextBase)}${suffix}`;
}

/**
 * 备份恢复成功后刷新或替换跳转到最新后台路径：
 * - 当目标 URL 与当前路径不同（例如 panelBasePath 变更）时，使用 location.replace 避免旧路径留在历史栈；
 * - 当目标 URL 与当前路径完全相同时，使用 location.reload 确保即使包含 #hash 也触发完整页面重载。
 */
export function reloadAfterBackupRestore(nextPanelBasePath?: unknown): void {
  if (typeof window === 'undefined' || !window.location) return;
  const target = resolvePostRestoreReloadUrl(nextPanelBasePath, window.location);
  const currentFull = `${window.location.pathname || ''}${window.location.search || ''}${window.location.hash || ''}`;
  if (target && target !== currentFull) {
    window.location.replace(target);
    return;
  }
  window.location.reload();
}

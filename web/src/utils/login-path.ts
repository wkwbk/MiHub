import { DEFAULT_PANEL_BASE_PATH, getPanelLoginPath } from '@/utils/panel-path.js';

/**
 * 解析登录成功后的安全跳转路径，仅允许站内相对路径且排除登录页自身。
 */
export function resolveSafeLoginRedirect(
  rawRedirect: unknown,
  fallback = DEFAULT_PANEL_BASE_PATH,
  disallowPaths: string[] = [],
): string {
  const candidate = Array.isArray(rawRedirect) ? rawRedirect[0] : rawRedirect;
  if (typeof candidate !== 'string') return fallback;
  const trimmed = candidate.trim();
  if (!trimmed.startsWith('/') || trimmed.startsWith('//')) {
    return fallback;
  }
  const pathnameOnly = trimmed.split(/[?#]/)[0].replace(/\/+$/, '') || '/';
  const normalizedDisallowed = new Set([
    '/login',
    getPanelLoginPath(fallback),
    ...disallowPaths.map((p) => String(p || '').split(/[?#]/)[0].replace(/\/+$/, '') || '/'),
  ]);
  if (normalizedDisallowed.has(pathnameOnly)) {
    return fallback;
  }
  return trimmed;
}

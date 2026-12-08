import { DEFAULT_PANEL_BASE_PATH, getPanelDashboardPath } from '@/utils/panel-path.js';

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

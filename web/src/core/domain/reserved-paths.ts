import generatedReservedPaths from './reserved-paths.generated.json';

/**
 * 系统保留一级路径列表（由 Go internal/repo/entities.go 生成，go run ./scripts/gen-reserved-paths.go）
 * 这些路径与公开页、订阅路由或静态资源/API 冲突，
 * 不允许用作自定义管理后台路径（默认 /panel 除外）或订阅 URL 路径（默认 /sub 除外）。
 */
const RESERVED_PATH_ROOTS: readonly string[] = Object.freeze(generatedReservedPaths.reservedPathRoots);

const RESERVED_PATH_ROOT_SET: ReadonlySet<string> = new Set(RESERVED_PATH_ROOTS);

/**
 * 提取路径或 Token 的一级路径段（小写）
 */
export function getPathRootSegment(value: string): string {
  if (typeof value !== 'string') return '';
  return value.trim().replace(/^\/+/, '').split('/')[0].toLowerCase();
}

/**
 * 判断输入值的一级路径段是否命中系统保留路径
 */
export function isReservedPathRoot(value: string): boolean {
  const segment = getPathRootSegment(value);
  return Boolean(segment && RESERVED_PATH_ROOT_SET.has(segment));
}

/**
 * 规范化订阅 URL 路径前缀（去除首尾斜杠和空白，空值回退为默认 'sub'）
 */
export function normalizeSubPath(value: unknown, fallback = 'sub'): string {
  if (typeof value !== 'string') return fallback;
  const trimmed = value.trim().replace(/^\/+|\/+$/g, '');
  return trimmed || fallback;
}

/**
 * 判断输入值是否命中订阅 URL 路径保留字（允许默认路径 'sub'，拒绝其余系统保留路径）
 */
export function isReservedSubPath(value: string): boolean {
  const segment = getPathRootSegment(value);
  return Boolean(segment && segment !== 'sub' && RESERVED_PATH_ROOT_SET.has(segment));
}

/**
 * 判断输入值是否命中管理后台路径保留字（允许留空或默认 '/panel'，拒绝根路径 '/' 及系统保留一级路径）
 */
export function isReservedPanelPath(value: string): boolean {
  if (typeof value !== 'string') return false;
  const trimmed = value.trim().replace(/^\/+|\/+$/g, '');
  if (!trimmed) {
    return value.trim().includes('/');
  }
  if (trimmed.toLowerCase() === 'panel') {
    return false;
  }
  return isReservedPathRoot(trimmed);
}

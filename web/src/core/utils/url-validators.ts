import { NODE_PROTOCOL_REGEX } from '../protocols/constants.js';

export const HTTP_URL_REGEX = /^https?:\/\/.+/i;
export const HTTP_PROXY_AUTH_URL_REGEX = /^https?:\/\/[^/\s]+@[^/\s]+/i;

const HTTP_PROXY_QUERY_KEYS = new Set([
  'sni',
  'peer',
  'allowinsecure',
  'insecure',
  'fp',
  'alpn',
  'tls',
  'skip-cert-verify',
  'tfo',
]);

function hasExplicitAuthorityPort(rawUrl: string): boolean {
  const schemeIdx = rawUrl.indexOf('://');
  if (schemeIdx === -1) return false;
  const afterScheme = rawUrl.slice(schemeIdx + 3);
  const authorityEndMatch = afterScheme.match(/[/?#]/);
  const authority = authorityEndMatch?.index !== undefined ? afterScheme.slice(0, authorityEndMatch.index) : afterScheme;
  const atIdx = authority.lastIndexOf('@');
  const hostPort = atIdx !== -1 ? authority.slice(atIdx + 1) : authority;
  if (!hostPort) return false;

  let portMatch: RegExpMatchArray | null = null;
  if (hostPort.startsWith('[')) {
    portMatch = hostPort.match(/\]:(\d+)$/);
  } else if (!hostPort.includes(']')) {
    portMatch = hostPort.match(/:(\d+)$/);
  }
  if (!portMatch) return false;
  const port = Number(portMatch[1]);
  return Number.isInteger(port) && port >= 1 && port <= 65535;
}

function hasOnlyHttpProxyQueryParams(parsed: URL): boolean {
  if (!parsed.search) return true;
  for (const key of parsed.searchParams.keys()) {
    if (!HTTP_PROXY_QUERY_KEYS.has(key.toLowerCase())) return false;
  }
  return true;
}

function parseValidHttpUrl(value: unknown): { trimmed: string; parsed: URL } | null {
  if (typeof value !== 'string') return null;
  const trimmed = value.trim();
  if (!HTTP_URL_REGEX.test(trimmed)) return null;
  try {
    const parsed = new URL(trimmed);
    if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') return null;
    if (!parsed.hostname) return null;
    return { trimmed, parsed };
  } catch {
    return null;
  }
}

export function isValidHttpUrlString(value: unknown): boolean {
  return Boolean(parseValidHttpUrl(value));
}

export function isHttpProxyNodeUrl(value: unknown): boolean {
  const result = parseValidHttpUrl(value);
  if (!result) return false;
  const { trimmed, parsed } = result;
  if (parsed.username || parsed.password) return true;
  return (
    hasExplicitAuthorityPort(trimmed) &&
    (parsed.pathname === '' || parsed.pathname === '/') &&
    trimmed.includes('#') &&
    parsed.hash.length > 1 &&
    hasOnlyHttpProxyQueryParams(parsed)
  );
}

export function isExplicitManualHttpProxyUrl(value: unknown): boolean {
  if (isHttpProxyNodeUrl(value)) return true;
  const result = parseValidHttpUrl(value);
  if (!result) return false;
  const { trimmed, parsed } = result;
  return (
    hasExplicitAuthorityPort(trimmed) &&
    (parsed.pathname === '' || parsed.pathname === '/') &&
    hasOnlyHttpProxyQueryParams(parsed)
  );
}

export function isValidRemoteSubscriptionUrl(value: unknown): boolean {
  return isValidHttpUrlString(value) && !isHttpProxyNodeUrl(value);
}

export function isValidManualNodeUrl(value: unknown): boolean {
  if (typeof value !== 'string') return false;
  const trimmed = value.trim();
  if (!trimmed) return false;
  if (/^https?:\/\//i.test(trimmed)) {
    return isExplicitManualHttpProxyUrl(trimmed);
  }
  return NODE_PROTOCOL_REGEX.test(trimmed);
}

export function isManualNodeItem(item: unknown): boolean {
  if (!item || typeof item !== 'object' || Array.isArray(item)) return false;
  const record = item as { url?: unknown; isManualNode?: unknown };
  const url = typeof record.url === 'string' ? record.url.trim() : '';
  if (!url) return false;
  if (record.isManualNode === true) return true;
  if (record.isManualNode === false) return false;
  if (!/^https?:\/\//i.test(url)) return true;
  return isHttpProxyNodeUrl(url);
}

export function isRemoteSubscriptionItem(item: unknown): boolean {
  if (!item || typeof item !== 'object' || Array.isArray(item)) return false;
  const record = item as { url?: unknown };
  const url = typeof record.url === 'string' ? record.url.trim() : '';
  if (!url || !/^https?:\/\//i.test(url)) return false;
  return !isManualNodeItem(item);
}

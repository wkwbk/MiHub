import { base64ToUtf8, normalizeBase64String, utf8ToBase64 } from '../utils/base64.js';

export function base64UrlSafeEncodeUtf8(str: string): string {
  return utf8ToBase64(str).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/g, '');
}

/**
 * Decode JSON payload of a `vmess://` URI (ignoring any trailing `#fragment` or `?query`).
 * Returns `null` when the payload is not valid JSON (e.g. legacy `vmess://user@host:port`).
 */
export function decodeVmessJson(url: string): Record<string, unknown> | null {
  const raw = String(url || '').trim();
  if (!/^vmess:\/\//i.test(raw)) return null;
  const payload = raw.slice('vmess://'.length).split('#')[0].split('?')[0].trim();
  if (!payload || payload.includes('@')) return null;
  try {
    const decoded = base64ToUtf8(payload);
    const parsed = JSON.parse(decoded);
    if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
      return parsed as Record<string, unknown>;
    }
  } catch {
    // Ignore non-JSON or malformed vmess payloads
  }
  return null;
}

export interface DecodedSsrPayload {
  decoded: string;
  base: string;
  query: string;
  queryDelimiter: '/?' | '?' | '';
}

function tryDecodeSsrString(rawPayload: string): string {
  const normalized = normalizeBase64String(rawPayload.replace(/\s+/g, ''));
  if (!normalized) return '';
  try {
    return base64ToUtf8(normalized);
  } catch {
    try {
      return atob(normalized);
    } catch {
      return '';
    }
  }
}

/**
 * Decode the outer base64 body of an `ssr://` URI and split `base` and `query`.
 */
export function decodeSsrPayload(url: string): DecodedSsrPayload | null {
  const raw = String(url || '').trim();
  if (!/^ssr:\/\//i.test(raw)) return null;
  const rawPayload = raw.slice('ssr://'.length).split('#')[0].split('?')[0].trim();
  if (!rawPayload) return null;
  const decoded = tryDecodeSsrString(rawPayload);
  if (!decoded) return null;

  const slashQ = decoded.indexOf('/?');
  if (slashQ !== -1) {
    return {
      decoded,
      base: decoded.slice(0, slashQ),
      query: decoded.slice(slashQ + 2),
      queryDelimiter: '/?',
    };
  }
  const qIdx = decoded.indexOf('?');
  if (qIdx !== -1) {
    return {
      decoded,
      base: decoded.slice(0, qIdx),
      query: decoded.slice(qIdx + 1),
      queryDelimiter: '?',
    };
  }
  return {
    decoded,
    base: decoded,
    query: '',
    queryDelimiter: '',
  };
}

/**
 * Decode `remarks` parameter from an already-decoded SSR query string, preserving UTF-8 and raw fallback.
 */
export function decodeSsrRemarks(query: string): string {
  if (!query) return '';
  const match = query.match(/(?:^|&)remarks=([^&]*)/);
  if (!match || !match[1]) return '';
  const rawRemarks = match[1].replace(/\s+/g, '');
  const decoded = tryDecodeSsrString(rawRemarks);
  return decoded ? decoded.trim() : '';
}

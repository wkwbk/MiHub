export interface SubscriptionUaPreset {
  value: string;
  label: string;
}

export const SUBSCRIPTION_UA_PRESETS: readonly SubscriptionUaPreset[] = [
  { value: 'MiSub', label: 'MiSub' },
  { value: 'clash-verge/v2.4.3', label: 'Clash Verge' },
  { value: 'clash.meta', label: 'Clash Meta' },
  { value: 'v2rayN/7.23', label: 'v2rayN' },
  { value: 'Shadowrocket/1.9.0', label: 'Shadowrocket' },
  { value: 'Happ/2.4.0', label: 'Happ' },
  { value: 'INCY/1.0', label: 'INCY' },
  { value: 'Mozilla/5.0', label: 'Mozilla' },
];

export const COMMON_CUSTOM_HEADER_NAMES = ['x-hwid', 'x-device-model', 'x-ver-os', 'x-device-os'] as const;

export const FORBIDDEN_CUSTOM_HEADERS = new Set([
  'host',
  'connection',
  'keep-alive',
  'transfer-encoding',
  'te',
  'trailer',
  'upgrade',
  'content-length',
  'content-type',
  'expect',
  'cookie',
  'set-cookie',
  'authorization',
  'proxy-authorization',
  'origin',
  'referer',
  'x-forwarded-for',
  'x-forwarded-host',
  'x-forwarded-proto',
  'x-real-ip',
  'forwarded',
  'via',
  'user-agent',
  'accept-encoding',
]);

export const FORBIDDEN_CUSTOM_HEADER_PREFIXES = ['proxy-', 'sec-', 'cf-'] as const;

export const MAX_CUSTOM_HEADERS = 20;
export const MAX_CUSTOM_HEADER_NAME_LENGTH = 64;
export const MAX_CUSTOM_HEADER_VALUE_LENGTH = 512;
export const MAX_CUSTOM_UA_LENGTH = 256;

const HEADER_NAME_PATTERN = /^[A-Za-z0-9-]+$/;

function hasDisallowedControlChars(str: string, allowTab: boolean): boolean {
  for (let i = 0; i < str.length; i++) {
    const code = str.charCodeAt(i);
    if (code === 127) return true;
    if (code < 32 && !(allowTab && code === 9)) return true;
  }
  return false;
}

export function validateCustomHeaderName(name: string): {
  valid: boolean;
  reason?: 'empty' | 'format' | 'length' | 'forbidden';
} {
  if (typeof name !== 'string') return { valid: false, reason: 'format' };
  const trimmed = name.trim();
  if (!trimmed) return { valid: false, reason: 'empty' };
  if (trimmed.length > MAX_CUSTOM_HEADER_NAME_LENGTH) return { valid: false, reason: 'length' };
  if (!HEADER_NAME_PATTERN.test(trimmed)) return { valid: false, reason: 'format' };
  const lower = trimmed.toLowerCase();
  if (
    FORBIDDEN_CUSTOM_HEADERS.has(lower) ||
    FORBIDDEN_CUSTOM_HEADER_PREFIXES.some((prefix) => lower.startsWith(prefix))
  ) {
    return { valid: false, reason: 'forbidden' };
  }
  return { valid: true };
}

export function validateCustomHeaderValue(value: string): {
  valid: boolean;
  reason?: 'empty' | 'control' | 'length';
} {
  if (typeof value !== 'string') return { valid: false, reason: 'empty' };
  if (hasDisallowedControlChars(value, true)) return { valid: false, reason: 'control' };
  const trimmed = value.trim();
  if (!trimmed) return { valid: false, reason: 'empty' };
  if (trimmed.length > MAX_CUSTOM_HEADER_VALUE_LENGTH) return { valid: false, reason: 'length' };
  return { valid: true };
}

export function sanitizeCustomUserAgent(value: unknown): string {
  if (typeof value !== 'string') return '';
  let clean = '';
  for (let i = 0; i < value.length; i++) {
    const code = value.charCodeAt(i);
    if (code >= 32 && code !== 127) {
      clean += value[i];
    }
  }
  return clean.trim().slice(0, MAX_CUSTOM_UA_LENGTH);
}

export function sanitizeCustomHeaders(raw: unknown): Record<string, string> {
  const deduped = new Map<string, { name: string; value: string }>();
  const addEntry = (rawName: unknown, rawValue: unknown) => {
    if (typeof rawName !== 'string' || typeof rawValue !== 'string') return;
    const nameCheck = validateCustomHeaderName(rawName);
    if (!nameCheck.valid) return;
    const valueCheck = validateCustomHeaderValue(rawValue);
    if (!valueCheck.valid) return;
    const trimmedName = rawName.trim();
    const trimmedValue = rawValue.trim();
    const lowerKey = trimmedName.toLowerCase();
    if (!deduped.has(lowerKey) && deduped.size >= MAX_CUSTOM_HEADERS) return;
    deduped.set(lowerKey, { name: trimmedName, value: trimmedValue });
  };

  if (Array.isArray(raw)) {
    for (const entry of raw) {
      if (entry && typeof entry === 'object' && !Array.isArray(entry)) {
        const record = entry as { name?: unknown; value?: unknown };
        addEntry(record.name, record.value);
      }
    }
  } else if (raw && typeof raw === 'object') {
    for (const [key, val] of Object.entries(raw as Record<string, unknown>)) {
      addEntry(key, val);
    }
  }

  const sanitized: Record<string, string> = {};
  for (const { name, value } of deduped.values()) {
    sanitized[name] = value;
  }
  return sanitized;
}

export function buildSubscriptionRequestHeaders(
  userAgent: string,
  customHeaders?: unknown,
): Record<string, string> {
  const sanitized = sanitizeCustomHeaders(customHeaders);
  const safeUa = sanitizeCustomUserAgent(userAgent) || 'MiSub';
  return {
    ...sanitized,
    'User-Agent': safeUa,
  };
}

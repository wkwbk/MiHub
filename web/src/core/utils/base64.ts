/**
 * 现代 UTF-8 Base64 编解码工具（基于 TextEncoder / TextDecoder，无 Node Buffer 依赖）
 */

const textEncoder = new TextEncoder();
const textDecoder = new TextDecoder();

/**
 * 将 UTF-8 字符串编码为标准 Base64
 */
export function utf8ToBase64(str: string): string {
  const input = String(str ?? '');
  const bytes = textEncoder.encode(input);
  let binary = '';
  const chunkSize = 0x8000;
  for (let i = 0; i < bytes.length; i += chunkSize) {
    binary += String.fromCharCode(...bytes.subarray(i, i + chunkSize));
  }
  return btoa(binary);
}

/**
 * 规范化 Base64 字符串（兼容 URL-safe 字符与缺失 padding）
 */
export function normalizeBase64String(str: string): string {
  let normalized = String(str ?? '')
    .trim()
    .replace(/\s+/g, '');
  if (!normalized) return '';
  if (normalized.includes('%')) {
    try {
      normalized = decodeURIComponent(normalized);
    } catch {
      // Ignore malformed percent-encoding and continue normalizing Base64 characters
    }
  }
  normalized = normalized.replace(/-/g, '+').replace(/_/g, '/');
  const mod = normalized.length % 4;
  if (mod) {
    normalized += '='.repeat(4 - mod);
  }
  return normalized;
}

/**
 * 将 Base64（含 URL-safe）解码为 UTF-8 字符串
 */
export function base64ToUtf8(str: string): string {
  const binary = atob(normalizeBase64String(str));
  const bytes = Uint8Array.from(binary, (ch) => ch.charCodeAt(0));
  return textDecoder.decode(bytes);
}

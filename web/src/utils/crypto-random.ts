const DEFAULT_ALPHANUMERIC_CHARSET = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghjkmnpqrstuvwxyz23456789';

/**
 * 使用密码学安全随机数生成器生成指定长度的随机字符串，仅在运行环境不支持 Web Crypto 时回退到 Math.random。
 */
export function randomAlphanumeric(length: number, charset = DEFAULT_ALPHANUMERIC_CHARSET): string {
  if (length <= 0 || !charset) {
    return '';
  }
  let out = '';
  if (typeof globalThis.crypto?.getRandomValues === 'function') {
    const randomInts = new Uint32Array(length);
    globalThis.crypto.getRandomValues(randomInts);
    for (let i = 0; i < length; i++) {
      out += charset[randomInts[i] % charset.length];
    }
    return out;
  }
  for (let i = 0; i < length; i++) {
    out += charset[Math.floor(Math.random() * charset.length)];
  }
  return out;
}

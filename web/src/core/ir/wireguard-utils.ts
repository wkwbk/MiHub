/**
 * WireGuard 与 Mihomo uTLS 指纹共享规范化工具
 */

const VALID_MIHOMO_CLIENT_FINGERPRINTS = new Set([
  'chrome',
  'firefox',
  'safari',
  'ios',
  'android',
  'edge',
  '360',
  'qq',
  'random',
  'randomized',
  'none',
]);

/**
 * 检查 uTLS client-fingerprint 是否被 Mihomo/Clash Meta 支持
 */
export function isValidMihomoClientFingerprint(fp: unknown): boolean {
  if (typeof fp !== 'string') return false;
  const normalized = fp.trim().toLowerCase();
  return Boolean(normalized && VALID_MIHOMO_CLIENT_FINGERPRINTS.has(normalized));
}

/**
 * 从 string / 逗号分隔 string / string[] 中收集原始 WireGuard 接口地址（保留 CIDR 前缀）
 */
export function collectRawWireguardAddresses(...inputs: unknown[]): string[] {
  const result: string[] = [];
  const seen = new Set<string>();

  const pushToken = (raw: string) => {
    const token = raw.trim();
    if (!token || seen.has(token)) return;
    seen.add(token);
    result.push(token);
  };

  const walk = (value: unknown) => {
    if (Array.isArray(value)) {
      for (const item of value) {
        walk(item);
      }
      return;
    }
    if (typeof value !== 'string') return;
    for (const part of value.split(',')) {
      pushToken(part);
    }
  };

  for (const input of inputs) {
    walk(input);
  }
  return result;
}

/**
 * Resolve WireGuard local addresses from a NodeIR `protocolParams` object.
 * Prefers CIDR-preserving `addresses` when present and only falls back to bare `ip`/`ipv6`
 * when `addresses` is absent, avoiding duplicating bare IPs alongside CIDR entries.
 */
export function resolveNodeIRWireguardAddresses(pp: Record<string, unknown> | undefined): string[] {
  const fromAddresses = collectRawWireguardAddresses(pp?.addresses);
  if (fromAddresses.length > 0) {
    return fromAddresses;
  }
  return collectRawWireguardAddresses(pp?.ip, pp?.ipv6);
}

/**
 * 去除地址末尾的 CIDR 前缀与 IPv6 方括号（先去 `/prefix`，再去 `[ ]`）
 */
function stripAddressCidrAndBrackets(addr: string): string {
  return String(addr || '')
    .trim()
    .replace(/\/\d+$/, '')
    .replace(/^\[|\]$/g, '');
}

/**
 * 提取 Mihomo / Surge / Loon / Shadowrocket 使用的单个裸 IPv4 与裸 IPv6 字符串
 */
export function extractWireguardBareIpPair(addresses: readonly string[]): { ipv4?: string; ipv6?: string } {
  let ipv4: string | undefined;
  let ipv6: string | undefined;

  for (const raw of addresses) {
    const bare = stripAddressCidrAndBrackets(raw);
    if (!bare) continue;
    if (bare.includes(':')) {
      if (!ipv6) ipv6 = bare;
    } else if (!ipv4) {
      ipv4 = bare;
    }
  }

  return { ipv4, ipv6 };
}

/**
 * 规范化 WireGuard reserved 字段（支持数字数组或 `,` / `/` 分隔字符串）
 */
export function parseWireguardReserved(raw: unknown): number[] | undefined {
  if (Array.isArray(raw)) {
    const nums = raw.map((item) => Number(item)).filter((n) => Number.isFinite(n));
    return nums.length > 0 ? nums : undefined;
  }
  if (typeof raw === 'string' && raw.trim()) {
    const nums = raw
      .split(/[/,]/)
      .map((part) => Number(part.trim()))
      .filter((n) => Number.isFinite(n));
    return nums.length > 0 ? nums : undefined;
  }
  return undefined;
}

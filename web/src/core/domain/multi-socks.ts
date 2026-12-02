/**
 * 订阅门户与多端口 SOCKS5 覆写参数规范化工具
 */

export type MultiSocksListen = '127.0.0.1' | '0.0.0.0';
type PortalMode = 'portal' | 'redirect' | 'raw';
type ProfilePortalMode = 'inherit' | PortalMode;

export interface MultiSocksBinding {
  port: number;
  listen: MultiSocksListen;
  protocol: 'socks5';
  proxyName: string;
  region: string;
  countryCode: string;
  username?: string;
  password?: string;
}

function normalizeProfilePortalMode(raw: unknown): ProfilePortalMode {
  return raw === 'portal' || raw === 'redirect' || raw === 'raw' ? raw : 'inherit';
}

function normalizeOptionalBooleanOverride(raw: unknown): boolean | null {
  return typeof raw === 'boolean' ? raw : null;
}

export function normalizeOptionalListenOverride(raw: unknown): '' | MultiSocksListen {
  return raw === '127.0.0.1' || raw === '0.0.0.0' ? raw : '';
}

export function parseOptionalInteger(raw: unknown): number | null {
  if (raw === undefined || raw === null || raw === '') return null;
  const parsed = typeof raw === 'number' ? raw : Number.parseInt(String(raw), 10);
  return Number.isInteger(parsed) ? parsed : null;
}

export function normalizeProfilePortalSocksOverrides(
  source: Record<string, unknown> = {},
  options: { stringifyNumbers?: boolean } = {},
) {
  const startPort = parseOptionalInteger(source.multiSocksStartPort);
  const maxPorts = parseOptionalInteger(source.multiSocksMaxPorts);
  const stringify = Boolean(options.stringifyNumbers);

  return {
    portalMode: normalizeProfilePortalMode(source.portalMode),
    portalRedirectUrl: typeof source.portalRedirectUrl === 'string' ? source.portalRedirectUrl.trim() : '',
    portalNotice: typeof source.portalNotice === 'string' ? source.portalNotice.trim() : '',
    multiSocksEnabled: normalizeOptionalBooleanOverride(source.multiSocksEnabled),
    multiSocksLite: normalizeOptionalBooleanOverride(source.multiSocksLite),
    multiSocksStartPort: stringify ? (startPort === null ? '' : String(startPort)) : startPort,
    multiSocksListen: normalizeOptionalListenOverride(source.multiSocksListen),
    multiSocksUsername: typeof source.multiSocksUsername === 'string' ? source.multiSocksUsername.trim() : '',
    multiSocksPassword: typeof source.multiSocksPassword === 'string' ? source.multiSocksPassword.trim() : '',
    multiSocksMaxPorts: stringify ? (maxPorts === null ? '' : String(maxPorts)) : maxPorts,
  };
}

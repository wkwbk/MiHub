import type { MultiSocksBinding } from '@/core/domain/multi-socks.js';
import type { PortalCustomPageConfig } from '@/core/types.js';

export interface PortalShareInfo {
  isShare: boolean;
  burnAfterRead: boolean;
  maxUses: number;
  usedCount: number;
  remainingUses: number | null;
  expireMode: string;
  expireDurationSec: number;
  pendingActivation: boolean;
  status: string;
  statusReason: string;
  hideTrafficInfo: boolean;
  lockedTarget: string;
  allowedClients?: string[];
  graceSeconds: number;
}

export type PortalExpireState = 'active' | 'expiring_soon' | 'expired';

export interface SubscriptionPortalPayload {
  version: string;
  title: string;
  subName: string;
  siteTitle: string;
  notice: string;
  subscriptionUrl: string;
  pathname: string;
  isExpired: boolean;
  passcodeRequired?: boolean;
  passcodeError?: boolean;
  shareInfo?: PortalShareInfo;
  traffic: {
    upload: number;
    download: number;
    total: number;
    remaining: number;
  };
  expireText: string;
  expireStatus: string;
  expireState?: PortalExpireState;
  nodeCount: number;
  defaultLocale: string;
  multiSocks: {
    enabled: boolean;
    listen: string;
    startPort: number;
    maxPorts: number;
    hasAuth: boolean;
    totalRealNodes: number;
    bindings: MultiSocksBinding[];
  };
  portalCustomPage?: Partial<PortalCustomPageConfig>;
}

export function resolvePortalExpireState(
  payload: Pick<SubscriptionPortalPayload, 'isExpired' | 'expireStatus' | 'expireState'>,
): PortalExpireState {
  if (
    payload.expireState === 'expired' ||
    payload.expireState === 'expiring_soon' ||
    payload.expireState === 'active'
  ) {
    return payload.expireState;
  }
  if (payload.isExpired || payload.expireStatus === '已到期') {
    return 'expired';
  }
  if (payload.expireStatus === '即将到期') {
    return 'expiring_soon';
  }
  return 'active';
}

const PORTAL_DATA_SCRIPT_ID = '__MIHUB_PORTAL_DATA__';

function normalizePath(value: string): string {
  return String(value || '')
    .trim()
    .replace(/\/+$/, '');
}

/**
 * 读取服务端注入到 SPA HTML 中的订阅门户初始载荷。
 */
export function readBootstrappedPortalData(): SubscriptionPortalPayload | null {
  if (typeof document === 'undefined') return null;
  const scriptEl = document.getElementById(PORTAL_DATA_SCRIPT_ID);
  const rawJson = scriptEl?.textContent?.trim();
  if (!rawJson) return null;

  try {
    const parsed = JSON.parse(rawJson) as Partial<SubscriptionPortalPayload> | null;
    if (!parsed || typeof parsed !== 'object' || typeof parsed.subscriptionUrl !== 'string') {
      return null;
    }

    if (typeof window !== 'undefined' && parsed.pathname && window.location?.pathname) {
      if (normalizePath(parsed.pathname) !== normalizePath(window.location.pathname)) {
        return null;
      }
    }

    return {
      version: String(parsed.version || '1.0.0'),
      title: String(parsed.title || parsed.subName || 'MiHub'),
      subName: String(parsed.subName || parsed.title || 'MiHub'),
      siteTitle: String(parsed.siteTitle || 'MiHub'),
      notice: String(parsed.notice || ''),
      subscriptionUrl: parsed.subscriptionUrl,
      pathname: String(parsed.pathname || ''),
      isExpired: Boolean(parsed.isExpired),
      passcodeRequired: Boolean(parsed.passcodeRequired),
      passcodeError: Boolean(parsed.passcodeError),
      shareInfo:
        parsed.shareInfo && typeof parsed.shareInfo === 'object'
          ? {
              isShare: Boolean(parsed.shareInfo.isShare),
              burnAfterRead: Boolean(parsed.shareInfo.burnAfterRead),
              maxUses: Math.max(0, Number(parsed.shareInfo.maxUses) || 0),
              usedCount: Math.max(0, Number(parsed.shareInfo.usedCount) || 0),
              remainingUses:
                parsed.shareInfo.remainingUses === null || parsed.shareInfo.remainingUses === undefined
                  ? null
                  : Math.max(0, Number(parsed.shareInfo.remainingUses) || 0),
              expireMode: String(parsed.shareInfo.expireMode || 'never'),
              expireDurationSec: Math.max(0, Number(parsed.shareInfo.expireDurationSec) || 0),
              pendingActivation: Boolean(parsed.shareInfo.pendingActivation),
              status: String(parsed.shareInfo.status || 'active'),
              statusReason: String(parsed.shareInfo.statusReason || ''),
              hideTrafficInfo: Boolean(parsed.shareInfo.hideTrafficInfo),
              lockedTarget: String(parsed.shareInfo.lockedTarget || ''),
              allowedClients: Array.isArray(parsed.shareInfo.allowedClients)
                ? parsed.shareInfo.allowedClients.map((v) => String(v))
                : [],
              graceSeconds: Math.max(0, Number(parsed.shareInfo.graceSeconds) || 0),
            }
          : undefined,
      traffic: {
        upload: Math.max(0, Number(parsed.traffic?.upload) || 0),
        download: Math.max(0, Number(parsed.traffic?.download) || 0),
        total: Math.max(0, Number(parsed.traffic?.total) || 0),
        remaining: Math.max(0, Number(parsed.traffic?.remaining) || 0),
      },
      expireText: String(parsed.expireText || ''),
      expireStatus: String(parsed.expireStatus || ''),
      expireState: resolvePortalExpireState({
        isExpired: Boolean(parsed.isExpired),
        expireStatus: String(parsed.expireStatus || ''),
        expireState: parsed.expireState,
      }),
      nodeCount: Math.max(0, Number(parsed.nodeCount) || 0),
      defaultLocale: String(parsed.defaultLocale || 'zh-CN'),
      multiSocks: {
        enabled: Boolean(parsed.multiSocks?.enabled),
        listen: String(parsed.multiSocks?.listen || '127.0.0.1'),
        startPort: Number(parsed.multiSocks?.startPort) || 42001,
        maxPorts: Number(parsed.multiSocks?.maxPorts) || 300,
        hasAuth: Boolean(parsed.multiSocks?.hasAuth),
        totalRealNodes: Math.max(0, Number(parsed.multiSocks?.totalRealNodes) || 0),
        bindings: Array.isArray(parsed.multiSocks?.bindings) ? parsed.multiSocks.bindings : [],
      },
      portalCustomPage:
        parsed.portalCustomPage && typeof parsed.portalCustomPage === 'object' ? parsed.portalCustomPage : undefined,
    };
  } catch {
    return null;
  }
}

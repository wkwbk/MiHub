import type { PublicClientsConfig } from '@/core/domain/default-public-clients.js';
import type { PublicCoresConfig } from '@/core/domain/default-public-cores.js';
import type { PublicLinksConfig } from '@/core/domain/default-public-links.js';
import type { PublicProfilesResponse } from '@/queries/usePublicProfilesQuery.js';
import type { PublicConfig } from '@/stores/useSessionStore.js';

export const PUBLIC_BOOTSTRAP_SCRIPT_ID = '__MIHUB_PUBLIC_BOOTSTRAP__';

export interface PublicCollectionBootstrapPayload<T> {
  success?: boolean;
  data?: T;
}

export interface PublicBootstrapPageData {
  publicProfiles?: PublicProfilesResponse;
  clients?: PublicCollectionBootstrapPayload<PublicClientsConfig>;
  cores?: PublicCollectionBootstrapPayload<PublicCoresConfig>;
  links?: PublicCollectionBootstrapPayload<PublicLinksConfig>;
}

export interface PublicBootstrapPayload extends PublicBootstrapPageData {
  pathname?: string;
  authenticated: boolean;
  publicConfig: Partial<PublicConfig>;
}

function isPlainRecord(value: unknown): value is Record<string, unknown> {
  return Boolean(value) && typeof value === 'object' && !Array.isArray(value);
}

function normalizePathname(path: string): string {
  return (path || '/').replace(/\/+$/, '') || '/';
}

function matchesCurrentPathname(expectedPath?: string): boolean {
  if (typeof window === 'undefined' || !window.location) return true;
  return normalizePathname(window.location.pathname) === normalizePathname(expectedPath || '/');
}

/**
 * 读取服务端注入到页面 HTML 中的公开配置与（可选）公开页初始化载荷。
 */
export function readBootstrappedPublicData(): PublicBootstrapPayload | null {
  if (typeof document === 'undefined') return null;
  const scriptEl = document.getElementById(PUBLIC_BOOTSTRAP_SCRIPT_ID);
  const rawJson = scriptEl?.textContent?.trim();
  if (!rawJson) return null;

  try {
    const parsed = JSON.parse(rawJson) as Partial<PublicBootstrapPayload> | null;
    if (!isPlainRecord(parsed) || typeof parsed.authenticated !== 'boolean' || !isPlainRecord(parsed.publicConfig)) {
      return null;
    }
    const expectedPath = typeof parsed.pathname === 'string' && parsed.pathname ? parsed.pathname : '/';
    if (!matchesCurrentPathname(expectedPath)) {
      return null;
    }

    return {
      pathname: normalizePathname(expectedPath),
      authenticated: parsed.authenticated,
      publicConfig: parsed.publicConfig as Partial<PublicConfig>,
      publicProfiles: isPlainRecord(parsed.publicProfiles)
        ? (parsed.publicProfiles as unknown as PublicProfilesResponse)
        : undefined,
      clients: isPlainRecord(parsed.clients)
        ? (parsed.clients as unknown as PublicCollectionBootstrapPayload<PublicClientsConfig>)
        : undefined,
      cores: isPlainRecord(parsed.cores)
        ? (parsed.cores as unknown as PublicCollectionBootstrapPayload<PublicCoresConfig>)
        : undefined,
      links: isPlainRecord(parsed.links)
        ? (parsed.links as unknown as PublicCollectionBootstrapPayload<PublicLinksConfig>)
        : undefined,
    };
  } catch {
    return null;
  }
}

/**
 * 消费一次公开页首屏业务数据载荷，避免 SPA 切走后再次返回 `/` 时复读旧快照。
 */
export function consumeBootstrappedPublicPageData(): PublicBootstrapPageData | null {
  if (typeof document === 'undefined' || !matchesCurrentPathname('/')) return null;
  const scriptEl = document.getElementById(PUBLIC_BOOTSTRAP_SCRIPT_ID);
  if (!scriptEl || scriptEl.dataset.publicPageConsumed === '1') {
    return null;
  }

  const payload = readBootstrappedPublicData();
  if (!payload || (!payload.publicProfiles && !payload.clients && !payload.cores && !payload.links)) {
    return null;
  }

  scriptEl.dataset.publicPageConsumed = '1';
  return {
    publicProfiles: payload.publicProfiles,
    clients: payload.clients,
    cores: payload.cores,
    links: payload.links,
  };
}

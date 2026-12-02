import type { ReleasesBatchResponse } from '@/lib/api.js';

export interface PublicReleaseMeta {
  version: string;
  publishedAt: string;
}

export type PublicReleasesMap = Record<string, PublicReleaseMeta>;

export interface AppStoreTarget {
  id: string;
  country: string;
}

export interface ReleaseTargetCandidate {
  repo?: string | null;
  url?: string | null;
}

const GITHUB_REPO_RE = /^[\w\-.]+\/[\w\-.]+$/;

export function extractAppStoreInfo(rawUrl?: string | null): AppStoreTarget | null {
  if (!rawUrl) return null;
  try {
    const parsed = new URL(rawUrl);
    if (parsed.hostname !== 'apps.apple.com' && parsed.hostname !== 'itunes.apple.com') {
      return null;
    }
    const idMatch = parsed.pathname.match(/\/id(\d+)/i);
    if (!idMatch) return null;
    const countryMatch = parsed.pathname.match(/^\/([a-z]{2})\//i);
    return {
      id: idMatch[1],
      country: countryMatch ? countryMatch[1].toLowerCase() : 'us',
    };
  } catch {
    return null;
  }
}

export function extractGithubRepo(item?: ReleaseTargetCandidate | null): string | null {
  const explicitRepo = String(item?.repo || '').trim();
  if (explicitRepo && GITHUB_REPO_RE.test(explicitRepo)) {
    return explicitRepo;
  }
  if (!item?.url) return null;
  try {
    const parsed = new URL(item.url);
    if (parsed.hostname !== 'github.com' && parsed.hostname !== 'www.github.com') {
      return null;
    }
    const parts = parsed.pathname.split('/').filter(Boolean);
    if (parts.length < 2) return null;
    const owner = parts[0];
    const repo = parts[1].replace(/\.git$/i, '');
    const slug = `${owner}/${repo}`;
    return GITHUB_REPO_RE.test(slug) ? slug : null;
  } catch {
    return null;
  }
}

export function getClientReleaseKey(client?: ReleaseTargetCandidate | null): string {
  const repo = String(client?.repo || '').trim();
  if (repo && GITHUB_REPO_RE.test(repo)) return `gh:${repo}`;
  const appStore = extractAppStoreInfo(client?.url);
  if (appStore) return `as:${appStore.country}:${appStore.id}`;
  return '';
}

export function getCoreReleaseKey(core?: ReleaseTargetCandidate | null): string {
  const repo = extractGithubRepo(core);
  return repo ? `gh:${repo}` : '';
}

export function collectPublicReleaseQueries(
  clients: ReleaseTargetCandidate[] = [],
  cores: ReleaseTargetCandidate[] = [],
  alreadyFetchedKeys?: Set<string>,
): {
  repos: string[];
  appStoreIds: AppStoreTarget[];
  keys: string[];
} {
  const seenKeys = new Set<string>();
  const repos: string[] = [];
  const appStoreIds: AppStoreTarget[] = [];
  const keys: string[] = [];

  const registerGithubRepo = (repo: string) => {
    const key = `gh:${repo}`;
    if (seenKeys.has(key) || alreadyFetchedKeys?.has(key)) return;
    seenKeys.add(key);
    keys.push(key);
    repos.push(repo);
  };

  const registerAppStore = (target: AppStoreTarget) => {
    const key = `as:${target.country}:${target.id}`;
    if (seenKeys.has(key) || alreadyFetchedKeys?.has(key)) return;
    seenKeys.add(key);
    keys.push(key);
    appStoreIds.push(target);
  };

  for (const client of clients) {
    const repo = String(client?.repo || '').trim();
    if (repo && GITHUB_REPO_RE.test(repo)) {
      registerGithubRepo(repo);
      continue;
    }
    const appStore = extractAppStoreInfo(client?.url);
    if (appStore) {
      registerAppStore(appStore);
    }
  }

  for (const core of cores) {
    const repo = extractGithubRepo(core);
    if (repo) {
      registerGithubRepo(repo);
    }
  }

  return { repos, appStoreIds, keys };
}

export function mergeBatchReleaseResponse(
  current: PublicReleasesMap,
  data: ReleasesBatchResponse | null | undefined,
): PublicReleasesMap {
  if (!data || typeof data !== 'object') return current;
  let next: PublicReleasesMap | null = null;

  const ensureNext = () => {
    if (!next) next = { ...current };
    return next;
  };

  if (data.github && typeof data.github === 'object') {
    for (const [repo, entry] of Object.entries(data.github)) {
      if (!entry || (!entry.tag_name && !entry.published_at)) continue;
      ensureNext()[`gh:${repo}`] = {
        version: entry.tag_name || '',
        publishedAt: entry.published_at || '',
      };
    }
  }

  if (data.appstore && typeof data.appstore === 'object') {
    for (const [appKey, entry] of Object.entries(data.appstore)) {
      if (!entry || (!entry.tag_name && !entry.published_at)) continue;
      ensureNext()[`as:${appKey}`] = {
        version: entry.tag_name || '',
        publishedAt: entry.published_at || '',
      };
    }
  }

  return next ?? current;
}

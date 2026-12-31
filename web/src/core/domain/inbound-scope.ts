import type { InboundScope, InboundScopeMode, InboundSpec, WorkerInfo } from '@/core/agent-types.js';

function cleanList(items?: string[] | null): string[] {
  if (!Array.isArray(items)) return [];
  return items
    .map((v) =>
      String(v || '')
        .trim()
        .toLowerCase(),
    )
    .filter(Boolean);
}

/**
 * Creates a default disabled InboundScope (zero implicit inbound authorization).
 */
export function createDefaultInboundScope(): InboundScope {
  return {
    enabled: false,
    mode: 'selector',
    regions: [],
    workerTags: [],
    workerIds: [],
    protocols: [],
    cores: [],
    inboundTags: [],
    inboundIds: [],
    excludeInboundIds: [],
    tagMatchMode: 'any',
    skipOfflineWorkers: true,
    hostOverrideMode: 'both',
    includeClientless: true,
    nameTemplate: '',
  };
}

/**
 * Normalizes a persisted or UI InboundScope mode.
 */
export function normalizeInboundScopeMode(rawMode: unknown, rawEnabled?: unknown): InboundScopeMode {
  if (rawMode === 'selector' || rawMode === 'manual' || rawMode === 'all') return rawMode;
  return rawEnabled === true ? 'all' : 'selector';
}

/**
 * Normalizes an InboundScope into a complete object with safe defaults.
 */
export function normalizeInboundScope(raw?: Partial<InboundScope> | null): InboundScope {
  const base = createDefaultInboundScope();
  if (!raw || typeof raw !== 'object') return base;
  const enabled = Boolean(raw.enabled);
  const mode = normalizeInboundScopeMode(raw.mode, enabled);
  return {
    enabled,
    mode,
    regions: Array.isArray(raw.regions) ? [...raw.regions] : [],
    workerTags: Array.isArray(raw.workerTags) ? [...raw.workerTags] : [],
    workerIds: Array.isArray(raw.workerIds) ? [...raw.workerIds] : [],
    protocols: Array.isArray(raw.protocols) ? [...raw.protocols] : [],
    cores: Array.isArray(raw.cores) ? [...raw.cores] : [],
    inboundTags: Array.isArray(raw.inboundTags) ? [...raw.inboundTags] : [],
    inboundIds: Array.isArray(raw.inboundIds) ? [...raw.inboundIds] : [],
    excludeInboundIds: Array.isArray(raw.excludeInboundIds) ? [...raw.excludeInboundIds] : [],
    tagMatchMode: raw.tagMatchMode === 'all' ? 'all' : 'any',
    skipOfflineWorkers: raw.skipOfflineWorkers !== false,
    hostOverrideMode:
      raw.hostOverrideMode === 'override_only' || raw.hostOverrideMode === 'direct_only'
        ? raw.hostOverrideMode
        : 'both',
    includeClientless: raw.includeClientless !== false,
    nameTemplate: typeof raw.nameTemplate === 'string' ? raw.nameTemplate : '',
  };
}

/**
 * Returns true when any advanced condition or manual inbound mode rule is configured.
 */
export function hasAdvancedScopeFilters(scope?: InboundScope | null): boolean {
  if (!scope) return false;
  if (scope.mode === 'manual' && cleanList(scope.inboundIds).length > 0) return true;
  if (cleanList(scope.regions).length > 0) return true;
  if (cleanList(scope.workerTags).length > 0) return true;
  if (cleanList(scope.protocols).length > 0) return true;
  if (cleanList(scope.cores).length > 0) return true;
  if (cleanList(scope.inboundTags).length > 0) return true;
  if (cleanList(scope.excludeInboundIds).length > 0) return true;
  return false;
}

/**
 * Estimates matched active inbound count locally from loaded workers and inbounds
 * for instant UI badge rendering before or alongside server preview.
 */
export function countLocalMatchedInbounds(
  scope: InboundScope | null | undefined,
  workers: WorkerInfo[],
  inbounds: InboundSpec[],
): number {
  if (!scope || !scope.enabled) return 0;
  const workerMap = new Map<string, WorkerInfo>();
  for (const w of workers || []) {
    if (w && w.id) workerMap.set(w.id, w);
  }

  const skipOffline = scope.skipOfflineWorkers !== false;
  const manualIds = new Set(cleanList(scope.inboundIds));
  const excludeIds = new Set(cleanList(scope.excludeInboundIds));
  const workerIds = new Set(cleanList(scope.workerIds));
  const regions = new Set(cleanList(scope.regions));
  const workerTags = cleanList(scope.workerTags);
  const protocols = new Set(cleanList(scope.protocols));
  const cores = new Set(cleanList(scope.cores));
  const inboundTags = cleanList(scope.inboundTags);
  const tagMatchAll = scope.tagMatchMode === 'all';

  let count = 0;
  for (const ib of inbounds || []) {
    if (!ib || !ib.enabled) continue;
    if (ib.tag && ib.tag.startsWith('relay-in-')) continue;
    const ibId = String(ib.id || '')
      .trim()
      .toLowerCase();
    if (!ibId || excludeIds.has(ibId)) continue;

    const wk = workerMap.get(ib.workerId);
    if (skipOffline && wk && !wk.online) continue;

    if (scope.mode === 'manual') {
      if (manualIds.has(ibId)) count++;
      continue;
    }

    if (scope.mode === 'selector') {
      if (workerIds.size > 0 && !workerIds.has(String(ib.workerId || '').toLowerCase())) {
        continue;
      }
      if (regions.size > 0) {
        const reg = String(wk?.region || '')
          .trim()
          .toLowerCase();
        if (!reg || !regions.has(reg)) continue;
      }
      if (workerTags.length > 0) {
        const wTags = new Set(cleanList(wk?.tags));
        const matched = tagMatchAll ? workerTags.every((t) => wTags.has(t)) : workerTags.some((t) => wTags.has(t));
        if (!matched) continue;
      }
      if (
        protocols.size > 0 &&
        !protocols.has(
          String(ib.protocol || '')
            .trim()
            .toLowerCase(),
        )
      ) {
        continue;
      }
      if (
        cores.size > 0 &&
        !cores.has(
          String(ib.core || 'xray')
            .trim()
            .toLowerCase(),
        )
      ) {
        continue;
      }
      if (inboundTags.length > 0) {
        const iTags = new Set(cleanList(ib.tags));
        const matched = tagMatchAll ? inboundTags.every((t) => iTags.has(t)) : inboundTags.some((t) => iTags.has(t));
        if (!matched) continue;
      }
    }

    count++;
  }
  return count;
}

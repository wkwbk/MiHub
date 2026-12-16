import type { InboundSpec, WorkerInfo } from '@/components/agents/types.js';
import type { ProfileSelfHostedSource, ProfileSelfHostedSourceMode } from '@/core/types.js';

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
 * Normalizes a persisted or UI self-hosted source mode.
 */
export function normalizeSelfHostedMode(rawMode: unknown, rawEnabled?: unknown): ProfileSelfHostedSourceMode {
  if (rawMode === 'selector' || rawMode === 'manual' || rawMode === 'all') return rawMode;
  return rawEnabled === true ? 'all' : 'selector';
}

/**
 * Returns true when any advanced condition or manual inbound mode rule is configured.
 */
export function hasAdvancedSelfHostedFilters(source?: ProfileSelfHostedSource | null): boolean {
  if (!source) return false;
  if (source.mode === 'manual' && cleanList(source.inboundIds).length > 0) return true;
  if (cleanList(source.regions).length > 0) return true;
  if (cleanList(source.workerTags).length > 0) return true;
  if (cleanList(source.protocols).length > 0) return true;
  if (cleanList(source.cores).length > 0) return true;
  if (cleanList(source.inboundTags).length > 0) return true;
  if (cleanList(source.excludeInboundIds).length > 0) return true;
  return false;
}

/**
 * Automatically derives whether `selfHostedSource.enabled` should be active based on selected
 * servers, All-Servers mode, manual inbound selection, or advanced filter conditions.
 */
export function deriveSelfHostedEnabled(source?: ProfileSelfHostedSource | null): boolean {
  if (!source) return false;
  if (source.mode === 'all') return true;
  if (cleanList(source.workerIds).length > 0) return true;
  if (hasAdvancedSelfHostedFilters(source)) return true;
  return false;
}

/**
 * Estimates matched active inbound count locally from loaded workers and inbounds
 * for instant UI badge rendering before or alongside server preview.
 */
export function countLocalMatchedInbounds(
  source: ProfileSelfHostedSource | null | undefined,
  workers: WorkerInfo[],
  inbounds: InboundSpec[],
): number {
  if (!source || !source.enabled) return 0;
  const workerMap = new Map<string, WorkerInfo>();
  for (const w of workers || []) {
    if (w && w.id) workerMap.set(w.id, w);
  }

  const skipOffline = source.skipOfflineWorkers !== false;
  const manualIds = new Set(cleanList(source.inboundIds));
  const excludeIds = new Set(cleanList(source.excludeInboundIds));
  const workerIds = new Set(cleanList(source.workerIds));
  const regions = new Set(cleanList(source.regions));
  const workerTags = cleanList(source.workerTags);
  const protocols = new Set(cleanList(source.protocols));
  const cores = new Set(cleanList(source.cores));
  const inboundTags = cleanList(source.inboundTags);
  const tagMatchAll = source.tagMatchMode === 'all';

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

    if (source.mode === 'manual') {
      if (manualIds.has(ibId)) count++;
      continue;
    }

    if (source.mode === 'selector') {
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

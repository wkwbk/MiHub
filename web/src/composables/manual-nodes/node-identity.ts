import { base64ToUtf8 } from '@/core/utils/base64.js';
import { applyManualNodeName, cleanNodeUrl } from '@/core/node/node-cleaner.js';
import { extractNodeName } from '@/core/node/node-name.js';
import { decodeV2raynNodeUrl, getV2raynRemarks, isV2raynUrl } from '@/core/protocols/v2rayn-utils.js';
import type { StoreResourceItem } from '@/queries/useAppDataQueries.js';
import type { NodeRenameUpdate } from '@/stores/useDataStore.js';

const safeBase64Decode = (input: string): string => {
  try {
    return base64ToUtf8(input);
  } catch {
    return '';
  }
};

const buildSortedQuery = (params: URLSearchParams): string => {
  const items = Array.from(params.entries()).sort(([a], [b]) => a.localeCompare(b));
  return items.length ? `?${items.map(([k, v]) => `${k}=${v}`).join('&')}` : '';
};

const sortObjectKeys = (obj: Record<string, unknown>): Record<string, unknown> => {
  return Object.keys(obj)
    .sort()
    .reduce<Record<string, unknown>>((acc, key) => {
      acc[key] = obj[key];
      return acc;
    }, {});
};

/**
 * 提取节点 URL 的规范化身份键（剔除备注/名称字段，保留协议、服务器、端口、认证与传输参数）。
 * 用于手动节点去重，以及批量导入时识别「同一节点仅名称变更」。
 */
export function normalizeNodeUrlIdentity(url: string): string {
  try {
    const raw = String(url || '').trim();
    if (!raw) return '';

    if (isV2raynUrl(raw)) {
      const decoded = decodeV2raynNodeUrl(raw);
      if (!decoded) return raw.split('#')[0];
      const config = { ...decoded.config };
      delete config.Remarks;
      delete config.remarks;
      return `v2rayn://${decoded.protocol}/${JSON.stringify(sortObjectKeys(config))}`;
    }

    if (raw.startsWith('vmess://')) {
      const payload = raw.substring('vmess://'.length);
      const decoded = safeBase64Decode(payload);
      if (!decoded) return raw;
      const nodeConfig = JSON.parse(decoded) as Record<string, unknown>;
      delete nodeConfig.ps;
      delete nodeConfig.remark;
      delete nodeConfig.remarks;
      delete nodeConfig.name;
      return `vmess://${JSON.stringify(sortObjectKeys(nodeConfig))}`;
    }

    if (raw.startsWith('ssr://')) {
      const payload = raw.substring('ssr://'.length);
      const decoded = safeBase64Decode(payload);
      if (!decoded) return raw.split('#')[0];
      const parts = decoded.split('/?');
      const base = parts[0] || decoded;
      const query = parts[1] || '';
      const params = new URLSearchParams(query);
      params.delete('remarks');
      params.delete('remark');
      params.delete('group');
      params.delete('name');
      const normalizedQuery = buildSortedQuery(params).replace('?', '');
      return normalizedQuery ? `ssr://${base}/?${normalizedQuery}` : `ssr://${base}`;
    }

    const hashIndex = raw.indexOf('#');
    const withoutHash = hashIndex !== -1 ? raw.substring(0, hashIndex) : raw;

    let parsed: URL;
    try {
      parsed = new URL(withoutHash);
    } catch {
      return withoutHash;
    }

    const params = new URLSearchParams(parsed.search);
    params.delete('remarks');
    params.delete('remark');
    params.delete('name');
    params.delete('ps');
    params.delete('desc');

    const protocol = parsed.protocol.toLowerCase();
    const username = parsed.username ? decodeURIComponent(parsed.username) : '';
    const password = parsed.password ? decodeURIComponent(parsed.password) : '';
    const host = parsed.hostname;
    const port = parsed.port || params.get('port') || '';
    const path = parsed.pathname || '';
    const query = buildSortedQuery(params);
    const auth = username || password ? `${username}:${password}@` : '';

    return `${protocol}//${auth}${host}${port ? `:${port}` : ''}${path}${query}`;
  } catch {
    return url;
  }
}

/**
 * 判断节点链接是否显式携带了名称（例如 URI #fragment、VMess ps、SSR remarks、v2rayn Remarks）。
 * 若未显式携带名称（仅依赖 host 回退名），批量导入时不应用回退名覆盖已有节点名称。
 */
export function hasExplicitNodeName(url: string): boolean {
  const raw = String(url || '').trim();
  if (!raw) return false;

  if (isV2raynUrl(raw)) {
    return Boolean(getV2raynRemarks(raw).trim());
  }

  if (raw.startsWith('vmess://')) {
    const hashIdx = raw.indexOf('#');
    const payload = hashIdx !== -1 ? raw.substring('vmess://'.length, hashIdx) : raw.substring('vmess://'.length);
    const decoded = safeBase64Decode(payload);
    if (!decoded) return false;
    try {
      const config = JSON.parse(decoded) as Record<string, unknown>;
      const candidate = config.ps ?? config.remark ?? config.remarks ?? config.name;
      return typeof candidate === 'string' && candidate.trim().length > 0;
    } catch {
      return false;
    }
  }

  if (raw.startsWith('ssr://')) {
    const payload = raw.substring('ssr://'.length).split('#')[0];
    const decoded = safeBase64Decode(payload);
    if (!decoded) return false;
    const parts = decoded.split('/?');
    if (parts.length < 2) return false;
    const params = new URLSearchParams(parts[1]);
    return Boolean((params.get('remarks') || '').trim());
  }

  const hashIndex = raw.indexOf('#');
  if (hashIndex === -1 || hashIndex >= raw.length - 1) return false;
  const rawFragment = raw.substring(hashIndex + 1);
  try {
    return decodeURIComponent(rawFragment).trim().length > 0;
  } catch {
    return rawFragment.trim().length > 0;
  }
}

export interface IncomingManualNodeEntry<T extends { url: string; name?: string }> {
  url: string;
  name?: string;
  hasExplicitName?: boolean;
  item: T;
}

export interface ReconciledRenameUpdate extends NodeRenameUpdate {
  previousName: string;
}

export interface ReconciledImportNodesResult<T> {
  newItems: T[];
  renameUpdates: ReconciledRenameUpdate[];
  duplicateCount: number;
}

/**
 * 将待导入的手动节点与现有节点进行比对：
 * - 完全相同的链接 -> 跳过（duplicateCount）
 * - 同一节点（连接参数一致）但显式名称不同 -> 原地更新名称与链接（renameUpdates）
 * - 全新节点 -> 新增（newItems）
 */
export function reconcileImportedManualNodes<T extends { url: string; name?: string }>(
  existingNodes: StoreResourceItem[],
  incomingEntries: Array<IncomingManualNodeEntry<T>>,
): ReconciledImportNodesResult<T> {
  const existingByExactUrl = new Map<string, StoreResourceItem>();
  const existingByIdentity = new Map<string, StoreResourceItem>();

  for (const node of existingNodes || []) {
    const cleaned = cleanNodeUrl(node?.url || '');
    if (!cleaned) continue;
    if (!existingByExactUrl.has(cleaned)) {
      existingByExactUrl.set(cleaned, node);
    }
    const identity = normalizeNodeUrlIdentity(cleaned) || cleaned;
    if (!existingByIdentity.has(identity)) {
      existingByIdentity.set(identity, node);
    }
  }

  const seenExactUrls = new Set<string>();
  const seenIdentities = new Set<string>();
  const newItems: T[] = [];
  const renameUpdates: ReconciledRenameUpdate[] = [];
  let duplicateCount = 0;

  for (const entry of incomingEntries || []) {
    const cleanedUrl = cleanNodeUrl(entry.url);
    if (!cleanedUrl) continue;

    const identity = normalizeNodeUrlIdentity(cleanedUrl) || cleanedUrl;
    if (seenExactUrls.has(cleanedUrl) || seenIdentities.has(identity)) {
      duplicateCount++;
      continue;
    }
    seenExactUrls.add(cleanedUrl);
    seenIdentities.add(identity);

    if (existingByExactUrl.has(cleanedUrl)) {
      duplicateCount++;
      continue;
    }

    const matchedExisting = existingByIdentity.get(identity);
    if (matchedExisting) {
      const candidateName = String(entry.name || extractNodeName(cleanedUrl) || '').trim();
      const isExplicit = entry.hasExplicitName ?? hasExplicitNodeName(cleanedUrl);
      const existingName = String(matchedExisting.name || '').trim();

      if (isExplicit && candidateName && candidateName !== existingName) {
        renameUpdates.push({
          id: matchedExisting.id,
          name: candidateName,
          url: applyManualNodeName(cleanedUrl, candidateName),
          previousName: existingName,
        });
      } else {
        duplicateCount++;
      }
      continue;
    }

    newItems.push(entry.item);
  }

  return {
    newItems,
    renameUpdates,
    duplicateCount,
  };
}

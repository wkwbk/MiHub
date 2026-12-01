import type { ClashProxy, ManualNodeItem } from '@/core/types.js';
import { applyManualNodeName } from '@/core/node/node-cleaner.js';
import { urlToClashProxy } from '@/core/protocols/url-to-clash.js';
import { utf8ToBase64 } from '@/core/utils/base64.js';
import { cleanNodeUrl } from '@/lib/utils.js';
import { getItemTags } from '@/utils/tags.js';
import { getManualNodeProtocol } from './filters.js';

export type NodeExportScope = 'selected' | 'filtered' | 'all';
export type NodeExportFormat = 'uri' | 'base64' | 'clash' | 'json';

export interface NodeExportOptions {
  format: NodeExportFormat;
  syncNodeName?: boolean;
  readableFragment?: boolean;
  now?: Date;
}

export interface NodeExportResult {
  format: NodeExportFormat;
  content: string;
  previewContent: string;
  isTruncated: boolean;
  exportedCount: number;
  skippedCount: number;
  skippedNames: string[];
  byteSize: number;
  mimeType: string;
  extension: string;
}

export interface ResolveExportNodesParams {
  scope: NodeExportScope;
  filteredNodes?: ManualNodeItem[];
  selectedIds?: Set<string> | string[];
  onlyEnabled?: boolean;
}

const PREVIEW_MAX_LINES = 400;
const PREVIEW_MAX_CHARS = 40000;
const textEncoder = new TextEncoder();

export function resolveExportNodes(
  allNodes: ManualNodeItem[],
  { scope, filteredNodes = [], selectedIds, onlyEnabled = false }: ResolveExportNodesParams,
): ManualNodeItem[] {
  const list = Array.isArray(allNodes) ? allNodes : [];
  let scoped: ManualNodeItem[];

  if (scope === 'selected') {
    const idSet = selectedIds instanceof Set ? selectedIds : new Set(Array.isArray(selectedIds) ? selectedIds : []);
    scoped = list.filter((node) => idSet.has(node.id));
  } else if (scope === 'filtered') {
    scoped = Array.isArray(filteredNodes) ? filteredNodes : [];
  } else {
    scoped = list;
  }

  if (onlyEnabled) {
    return scoped.filter((node) => node.enabled !== false);
  }
  return scoped;
}

export function formatExportNodeUrl(
  node: Pick<ManualNodeItem, 'url' | 'name'>,
  options: { syncNodeName?: boolean; readableFragment?: boolean } = {},
): string {
  const cleanedUrl = cleanNodeUrl(node?.url || '');
  if (!cleanedUrl) return '';
  const syncNodeName = options.syncNodeName !== false;
  const trimmedName = String(node?.name || '').trim();
  if (syncNodeName && trimmedName) {
    return applyManualNodeName(cleanedUrl, trimmedName, {
      decodeFragment: Boolean(options.readableFragment),
    });
  }
  return cleanedUrl;
}

export function buildExportFilename(scope: NodeExportScope, format: NodeExportFormat, now = new Date()): string {
  const timestamp = now.toISOString().slice(0, 19).replace('T', '_').replace(/:/g, '-');
  const ext = format === 'clash' ? 'yaml' : format === 'json' ? 'json' : 'txt';
  return `misub-nodes-${scope}-${timestamp}.${ext}`;
}

function truncateExportPreview(content: string): { previewContent: string; isTruncated: boolean } {
  if (!content) return { previewContent: '', isTruncated: false };
  const lines = content.split('\n');
  if (lines.length > PREVIEW_MAX_LINES) {
    const sliced = lines.slice(0, PREVIEW_MAX_LINES).join('\n');
    return {
      previewContent: sliced.length > PREVIEW_MAX_CHARS ? sliced.slice(0, PREVIEW_MAX_CHARS) : sliced,
      isTruncated: true,
    };
  }
  if (content.length > PREVIEW_MAX_CHARS) {
    return {
      previewContent: content.slice(0, PREVIEW_MAX_CHARS),
      isTruncated: true,
    };
  }
  return { previewContent: content, isTruncated: false };
}

function ensureUniqueProxyName(baseName: string, usedNames: Set<string>): string {
  const normalizedBase = baseName.trim() || 'Node';
  if (!usedNames.has(normalizedBase)) {
    usedNames.add(normalizedBase);
    return normalizedBase;
  }
  let suffix = 2;
  let candidate = `${normalizedBase} ${suffix}`;
  while (usedNames.has(candidate)) {
    suffix += 1;
    candidate = `${normalizedBase} ${suffix}`;
  }
  usedNames.add(candidate);
  return candidate;
}

async function dumpClashYaml(proxies: Array<Omit<ClashProxy, 'metadata'>>): Promise<string> {
  const yaml = await import('js-yaml');
  return yaml.dump({ proxies }, { lineWidth: -1, noRefs: true }).trim();
}

export async function buildNodesExportPayload(
  nodes: ManualNodeItem[],
  options: NodeExportOptions,
): Promise<NodeExportResult> {
  const list = Array.isArray(nodes) ? nodes : [];
  const syncNodeName = options.syncNodeName !== false;
  const readableFragment = Boolean(options.readableFragment);
  const format = options.format;

  if (format === 'uri') {
    const lines = list.map((node) => formatExportNodeUrl(node, { syncNodeName, readableFragment })).filter(Boolean);
    const content = lines.join('\n');
    const { previewContent, isTruncated } = truncateExportPreview(content);
    return {
      format,
      content,
      previewContent,
      isTruncated,
      exportedCount: lines.length,
      skippedCount: 0,
      skippedNames: [],
      byteSize: textEncoder.encode(content).byteLength,
      mimeType: 'text/plain;charset=utf-8',
      extension: 'txt',
    };
  }

  if (format === 'base64') {
    const lines = list
      .map((node) => formatExportNodeUrl(node, { syncNodeName, readableFragment: false }))
      .filter(Boolean);
    const content = lines.length > 0 ? utf8ToBase64(lines.join('\n')) : '';
    const { previewContent, isTruncated } = truncateExportPreview(content);
    return {
      format,
      content,
      previewContent,
      isTruncated,
      exportedCount: lines.length,
      skippedCount: 0,
      skippedNames: [],
      byteSize: textEncoder.encode(content).byteLength,
      mimeType: 'text/plain;charset=utf-8',
      extension: 'txt',
    };
  }

  if (format === 'clash') {
    const proxies: Array<Omit<ClashProxy, 'metadata'>> = [];
    const usedNames = new Set<string>();
    const skippedNames: string[] = [];

    for (const node of list) {
      const url = formatExportNodeUrl(node, { syncNodeName, readableFragment: false });
      if (!url) continue;
      let parsed: ClashProxy | null = null;
      try {
        parsed = urlToClashProxy(url);
      } catch {
        parsed = null;
      }
      if (!parsed) {
        skippedNames.push(node.name || url.slice(0, 32));
        continue;
      }
      const { metadata: _metadata, ...cleanProxy } = parsed;
      const desiredName = (syncNodeName && node.name ? node.name : cleanProxy.name) || 'Node';
      cleanProxy.name = ensureUniqueProxyName(desiredName, usedNames);
      proxies.push(cleanProxy);
    }

    const content = proxies.length > 0 ? await dumpClashYaml(proxies) : '';
    const { previewContent, isTruncated } = truncateExportPreview(content);
    return {
      format,
      content,
      previewContent,
      isTruncated,
      exportedCount: proxies.length,
      skippedCount: skippedNames.length,
      skippedNames,
      byteSize: textEncoder.encode(content).byteLength,
      mimeType: 'text/yaml;charset=utf-8',
      extension: 'yaml',
    };
  }

  const exportedNodes = list
    .map((node) => {
      const url = formatExportNodeUrl(node, { syncNodeName, readableFragment: false });
      if (!url) return null;
      const tags = getItemTags(node);
      const protocol = node.protocol && node.protocol !== 'unknown' ? node.protocol : getManualNodeProtocol(url);
      return {
        name: String(node.name || '').trim(),
        url,
        enabled: node.enabled !== false,
        tags,
        protocol,
        ...(node.notes && node.notes.trim() ? { notes: node.notes.trim() } : {}),
        ...(node.colorTag ? { colorTag: node.colorTag } : {}),
      };
    })
    .filter((entry): entry is NonNullable<typeof entry> => entry !== null);

  const payload = {
    format: 'misub-nodes',
    version: 1,
    exportedAt: (options.now || new Date()).toISOString(),
    count: exportedNodes.length,
    nodes: exportedNodes,
  };
  const content = JSON.stringify(payload, null, 2);
  const { previewContent, isTruncated } = truncateExportPreview(content);
  return {
    format,
    content,
    previewContent,
    isTruncated,
    exportedCount: exportedNodes.length,
    skippedCount: 0,
    skippedNames: [],
    byteSize: textEncoder.encode(content).byteLength,
    mimeType: 'application/json;charset=utf-8',
    extension: 'json',
  };
}

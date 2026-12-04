import type { ClashProxy, ManualNodeItem } from '@/core/types.js';
import { applyManualNodeName } from '@/core/node/node-cleaner.js';
import { urlToClashProxy } from '@/core/protocols/url-to-clash.js';
import { utf8ToBase64 } from '@/core/utils/base64.js';
import { cleanNodeUrl } from '@/lib/utils.js';
import { getItemTags } from '@/utils/tags.js';
import { resolveScopedResources, type ResourceScope } from '@/composables/common/batch-rename-core.js';
import { computeUtf8ByteSize, truncateExportPreview } from '@/composables/common/export-utils.js';
import { getManualNodeProtocol } from './filters.js';

export type NodeExportScope = ResourceScope;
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

export function resolveExportNodes(
  allNodes: ManualNodeItem[],
  { scope, filteredNodes = [], selectedIds, onlyEnabled = false }: ResolveExportNodesParams,
): ManualNodeItem[] {
  return resolveScopedResources(allNodes, {
    scope,
    filteredItems: filteredNodes,
    selectedIds,
    onlyEnabled,
  });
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
  return `mihub-nodes-${scope}-${timestamp}.${ext}`;
}

function finalizeNodePreview(content: string): { previewContent: string; isTruncated: boolean } {
  return truncateExportPreview(content, { maxChars: PREVIEW_MAX_CHARS, maxLines: PREVIEW_MAX_LINES });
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
    const { previewContent, isTruncated } = finalizeNodePreview(content);
    return {
      format,
      content,
      previewContent,
      isTruncated,
      exportedCount: lines.length,
      skippedCount: 0,
      skippedNames: [],
      byteSize: computeUtf8ByteSize(content),
      mimeType: 'text/plain;charset=utf-8',
      extension: 'txt',
    };
  }

  if (format === 'base64') {
    const lines = list
      .map((node) => formatExportNodeUrl(node, { syncNodeName, readableFragment: false }))
      .filter(Boolean);
    const content = lines.length > 0 ? utf8ToBase64(lines.join('\n')) : '';
    const { previewContent, isTruncated } = finalizeNodePreview(content);
    return {
      format,
      content,
      previewContent,
      isTruncated,
      exportedCount: lines.length,
      skippedCount: 0,
      skippedNames: [],
      byteSize: computeUtf8ByteSize(content),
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
    const { previewContent, isTruncated } = finalizeNodePreview(content);
    return {
      format,
      content,
      previewContent,
      isTruncated,
      exportedCount: proxies.length,
      skippedCount: skippedNames.length,
      skippedNames,
      byteSize: computeUtf8ByteSize(content),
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
    format: 'mihub-nodes',
    version: 1,
    exportedAt: (options.now || new Date()).toISOString(),
    count: exportedNodes.length,
    nodes: exportedNodes,
  };
  const content = JSON.stringify(payload, null, 2);
  const { previewContent, isTruncated } = finalizeNodePreview(content);
  return {
    format,
    content,
    previewContent,
    isTruncated,
    exportedCount: exportedNodes.length,
    skippedCount: 0,
    skippedNames: [],
    byteSize: computeUtf8ByteSize(content),
    mimeType: 'application/json;charset=utf-8',
    extension: 'json',
  };
}

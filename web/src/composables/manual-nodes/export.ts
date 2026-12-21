import type { ManualNodeItem } from '@/core/types.js';
import { applyManualNodeName, cleanNodeUrl } from '@/core/node/node-cleaner.js';
import { exportNodesClashApi } from '@/lib/api/resources.js';
import { utf8ToBase64 } from '@/core/utils/base64.js';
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

export async function buildNodesExportPayload(
  nodes: ManualNodeItem[],
  options: NodeExportOptions,
): Promise<NodeExportResult> {
  const list = Array.isArray(nodes) ? nodes : [];
  const syncNodeName = options.syncNodeName !== false;
  const readableFragment = Boolean(options.readableFragment);
  const format = options.format;

  if (format === 'uri') {
    const lines: string[] = [];
    const skippedNames: string[] = [];
    for (const node of list) {
      const line = formatExportNodeUrl(node, { syncNodeName, readableFragment });
      if (line) {
        lines.push(line);
      } else {
        skippedNames.push(String(node?.name || '').trim() || 'unnamed');
      }
    }
    const content = lines.join('\n');
    const { previewContent, isTruncated } = finalizeNodePreview(content);
    return {
      format,
      content,
      previewContent,
      isTruncated,
      exportedCount: lines.length,
      skippedCount: skippedNames.length,
      skippedNames,
      byteSize: computeUtf8ByteSize(content),
      mimeType: 'text/plain;charset=utf-8',
      extension: 'txt',
    };
  }

  if (format === 'base64') {
    const lines: string[] = [];
    const skippedNames: string[] = [];
    for (const node of list) {
      const line = formatExportNodeUrl(node, { syncNodeName, readableFragment: false });
      if (line) {
        lines.push(line);
      } else {
        skippedNames.push(String(node?.name || '').trim() || 'unnamed');
      }
    }
    const content = lines.length > 0 ? utf8ToBase64(lines.join('\n')) : '';
    const { previewContent, isTruncated } = finalizeNodePreview(content);
    return {
      format,
      content,
      previewContent,
      isTruncated,
      exportedCount: lines.length,
      skippedCount: skippedNames.length,
      skippedNames,
      byteSize: computeUtf8ByteSize(content),
      mimeType: 'text/plain;charset=utf-8',
      extension: 'txt',
    };
  }

  if (format === 'clash') {
    const clashNodes = list
      .map((node) => {
        const url = formatExportNodeUrl(node, { syncNodeName, readableFragment: false });
        const hasRaw = Boolean(node?.rawFormat && node?.rawConfig && typeof node.rawConfig === 'object');
        if (!url && !hasRaw) return null;
        return {
          name: String(node?.name || '').trim(),
          ...(url ? { url } : {}),
          ...(hasRaw ? { rawFormat: node.rawFormat, rawConfig: node.rawConfig } : {}),
        };
      })
      .filter((item): item is NonNullable<typeof item> => item !== null);

    let content = '';
    let exportedCount = 0;
    let skippedCount = 0;
    let skippedNames: string[] = [];

    if (clashNodes.length > 0) {
      const res = await exportNodesClashApi({ nodes: clashNodes, syncNodeName });
      content = String(res?.yaml || '').trim();
      exportedCount = Number(res?.exportedCount || 0);
      skippedCount = Number(res?.skippedCount || 0);
      skippedNames = Array.isArray(res?.skippedNames) ? res.skippedNames : [];
    }

    const { previewContent, isTruncated } = finalizeNodePreview(content);
    return {
      format,
      content,
      previewContent,
      isTruncated,
      exportedCount,
      skippedCount,
      skippedNames,
      byteSize: computeUtf8ByteSize(content),
      mimeType: 'text/yaml;charset=utf-8',
      extension: 'yaml',
    };
  }

  const exportedNodes = list
    .map((node) => {
      const url = formatExportNodeUrl(node, { syncNodeName, readableFragment: false });
      const hasRaw = Boolean(node?.rawFormat && node?.rawConfig && typeof node.rawConfig === 'object');
      if (!url && !hasRaw) return null;
      const tags = getItemTags(node);
      const protocol =
        node.protocol && node.protocol !== 'unknown'
          ? node.protocol
          : url
            ? getManualNodeProtocol(url)
            : 'unknown';
      return {
        name: String(node.name || '').trim(),
        url,
        enabled: node.enabled !== false,
        tags,
        protocol,
        ...(hasRaw ? { rawFormat: node.rawFormat, rawConfig: node.rawConfig } : {}),
        ...(node.server ? { server: node.server } : {}),
        ...(node.port ? { port: node.port } : {}),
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

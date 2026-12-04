import type { ResourceScope } from '@/composables/common/batch-rename-core.js';

const textEncoder = typeof TextEncoder !== 'undefined' ? new TextEncoder() : null;

export interface ResolveInitialScopeParams {
  initialScope?: ResourceScope;
  selectedCount: number;
  hasActiveFilters: boolean;
  preferFilteredWhenIdle?: boolean;
}

export function resolveInitialResourceScope({
  initialScope = 'all',
  selectedCount,
  hasActiveFilters,
  preferFilteredWhenIdle = false,
}: ResolveInitialScopeParams): ResourceScope {
  if (initialScope === 'selected' && selectedCount > 0) {
    return 'selected';
  }
  if (initialScope === 'filtered' && hasActiveFilters) {
    return 'filtered';
  }
  if (preferFilteredWhenIdle) {
    if (hasActiveFilters && initialScope !== 'all') {
      return 'filtered';
    }
    return 'all';
  }
  if (selectedCount > 0) {
    return 'selected';
  }
  return 'all';
}

export interface TruncateExportPreviewOptions {
  maxChars: number;
  maxLines?: number;
  ellipsis?: string;
}

export function computeUtf8ByteSize(content: string): number {
  if (!content) return 0;
  try {
    return textEncoder ? textEncoder.encode(content).byteLength : content.length;
  } catch {
    return content.length;
  }
}

export function truncateExportPreview(
  content: string,
  options: TruncateExportPreviewOptions,
): { previewContent: string; isTruncated: boolean } {
  if (!content) return { previewContent: '', isTruncated: false };
  const { maxChars, maxLines = 0, ellipsis = '' } = options;

  if (maxLines > 0) {
    const lines = content.split('\n');
    if (lines.length > maxLines) {
      const sliced = lines.slice(0, maxLines).join('\n');
      const capped = sliced.length > maxChars ? sliced.slice(0, maxChars) : sliced;
      return {
        previewContent: ellipsis ? `${capped}${ellipsis}` : capped,
        isTruncated: true,
      };
    }
  }

  if (content.length > maxChars) {
    const capped = content.slice(0, maxChars);
    return {
      previewContent: ellipsis ? `${capped}${ellipsis}` : capped,
      isTruncated: true,
    };
  }

  return { previewContent: content, isTruncated: false };
}

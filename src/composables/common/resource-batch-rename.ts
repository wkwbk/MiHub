import { isSafeUserRegexPattern } from '@/core/utils/regex-safety.js';
import type { ResourceRenameUpdate } from '@/stores/useDataStore.js';
import { getItemTags } from '@/utils/tags.js';

export type ResourceScope = 'selected' | 'filtered' | 'all';
export type ResourceBatchRenameMode = 'rules' | 'template' | 'lines';

export interface RenameableResource {
  id: string;
  name?: string;
  tags?: string[];
  enabled?: boolean;
}

export interface ResourceBatchRenameRulesConfig {
  find?: string;
  replace?: string;
  useRegex?: boolean;
  caseSensitive?: boolean;
  prefix?: string;
  suffix?: string;
  stripEmoji?: boolean;
  trimWhitespace?: boolean;
}

export interface ResourceBatchRenameTemplateConfig {
  template: string;
  indexStart?: number;
}

export interface ResourceBatchRenamePreviewItem {
  id: string;
  oldName: string;
  newName: string;
  changed: boolean;
}

export interface ResourceBatchRenamePlan {
  items: ResourceBatchRenamePreviewItem[];
  totalCount: number;
  changedCount: number;
  error: string | null;
  lineCountMismatch: { expected: number; actual: number } | null;
}

export const RESOURCE_RENAME_TEMPLATE_VARS = ['{name}', '{tag}', '{index}', '{index:2}', '{index:3}'] as const;

export const RESOURCE_RENAME_TEMPLATE_PRESETS = [
  { key: 'nameIndex', template: '{name}-{index:2}' },
  { key: 'tagName', template: '[{tag}] {name}' },
  { key: 'indexName', template: '{index:2} {name}' },
] as const;

const EMOJI_STRIP_REGEX =
  /(?:[\u{1F1E6}-\u{1F1FF}]{2}|[\u{1F300}-\u{1FAFF}\u{2600}-\u{27BF}]|\u{FE0E}|\u{FE0F}|\u{200D})+/gu;

export function stripLeadingAndInlineEmoji(input: string): string {
  return String(input || '')
    .replace(EMOJI_STRIP_REGEX, '')
    .replace(/\s{2,}/g, ' ')
    .trim();
}

export function resolveScopedResources<T extends { id: string; enabled?: boolean }>(
  allItems: T[],
  options: {
    scope: ResourceScope;
    filteredItems?: T[];
    selectedIds?: Set<string> | string[];
    onlyEnabled?: boolean;
  },
): T[] {
  const { scope, filteredItems = allItems, selectedIds, onlyEnabled = false } = options;
  let result: T[];
  if (scope === 'selected') {
    const idSet = selectedIds instanceof Set ? selectedIds : new Set(selectedIds || []);
    result = allItems.filter((item) => idSet.has(item.id));
  } else if (scope === 'filtered') {
    result = [...filteredItems];
  } else {
    result = [...allItems];
  }
  if (onlyEnabled) {
    result = result.filter((item) => item.enabled !== false);
  }
  return result;
}

function escapeRegExp(str: string): string {
  return str.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}

function applyRulesRename(
  oldName: string,
  rules: ResourceBatchRenameRulesConfig,
  compiledRegex: RegExp | null,
): string {
  let next = oldName;
  if (rules.stripEmoji) {
    next = stripLeadingAndInlineEmoji(next);
  }
  if (compiledRegex) {
    next = next.replace(compiledRegex, rules.replace ?? '');
  }
  if (rules.prefix) {
    next = `${rules.prefix}${next}`;
  }
  if (rules.suffix) {
    next = `${next}${rules.suffix}`;
  }
  if (rules.trimWhitespace !== false) {
    next = next.trim();
  }
  return next;
}

function renderTemplate(template: string, name: string, tag: string, index: number): string {
  const rendered = template
    .replace(/\{name\}/g, name)
    .replace(/\{tag\}/g, tag)
    .replace(/\{index(?::(\d+))?\}/g, (_match, padRaw) => {
      const pad = padRaw ? Math.min(6, Math.max(1, Number(padRaw))) : 0;
      const raw = String(index);
      return pad > 0 ? raw.padStart(pad, '0') : raw;
    });

  return rendered
    .replace(/\[\s*\]/g, '')
    .replace(/\(\s*\)/g, '')
    .replace(/\s{2,}/g, ' ')
    .replace(/^[-\s|_]+|[-\s|_]+$/g, '')
    .trim();
}

export function buildResourceBatchRenamePlan(
  items: RenameableResource[],
  options: {
    mode: ResourceBatchRenameMode;
    rules?: ResourceBatchRenameRulesConfig;
    template?: ResourceBatchRenameTemplateConfig;
    linesText?: string;
  },
): ResourceBatchRenamePlan {
  if (!Array.isArray(items) || items.length === 0) {
    return { items: [], totalCount: 0, changedCount: 0, error: null, lineCountMismatch: null };
  }

  const { mode } = options;

  if (mode === 'rules') {
    const rules = options.rules || {};
    let compiledRegex: RegExp | null = null;
    const findPattern = rules.find ?? '';

    if (findPattern) {
      const flags = rules.caseSensitive ? 'g' : 'gi';
      if (rules.useRegex) {
        if (!isSafeUserRegexPattern(findPattern)) {
          return {
            items: items.map((item) => ({
              id: item.id,
              oldName: String(item.name || '').trim(),
              newName: String(item.name || '').trim(),
              changed: false,
            })),
            totalCount: items.length,
            changedCount: 0,
            error: 'UNSAFE_REGEX',
            lineCountMismatch: null,
          };
        }
        try {
          compiledRegex = new RegExp(findPattern, flags);
        } catch {
          return {
            items: items.map((item) => ({
              id: item.id,
              oldName: String(item.name || '').trim(),
              newName: String(item.name || '').trim(),
              changed: false,
            })),
            totalCount: items.length,
            changedCount: 0,
            error: 'INVALID_REGEX',
            lineCountMismatch: null,
          };
        }
      } else {
        compiledRegex = new RegExp(escapeRegExp(findPattern), flags);
      }
    }

    const previewItems = items.map((item) => {
      const oldName = String(item.name || '').trim();
      const candidate = applyRulesRename(oldName, rules, compiledRegex);
      const newName = candidate || oldName;
      return {
        id: item.id,
        oldName,
        newName,
        changed: newName !== oldName,
      };
    });

    return {
      items: previewItems,
      totalCount: previewItems.length,
      changedCount: previewItems.filter((item) => item.changed).length,
      error: null,
      lineCountMismatch: null,
    };
  }

  if (mode === 'template') {
    const tpl = options.template || { template: '' };
    const templateStr = String(tpl.template || '');
    const indexStart = Number.isFinite(Number(tpl.indexStart)) ? Math.max(0, Math.floor(Number(tpl.indexStart))) : 1;

    const previewItems = items.map((item, idx) => {
      const oldName = String(item.name || '').trim();
      const firstTag = getItemTags(item)[0] || '';
      const candidate = templateStr.trim() ? renderTemplate(templateStr, oldName, firstTag, indexStart + idx) : oldName;
      const newName = candidate || oldName;
      return {
        id: item.id,
        oldName,
        newName,
        changed: newName !== oldName,
      };
    });

    return {
      items: previewItems,
      totalCount: previewItems.length,
      changedCount: previewItems.filter((item) => item.changed).length,
      error: null,
      lineCountMismatch: null,
    };
  }

  // Lines mode
  const rawLines = String(options.linesText ?? '')
    .replace(/\r\n/g, '\n')
    .split('\n');
  while (rawLines.length > items.length && rawLines[rawLines.length - 1] === '') {
    rawLines.pop();
  }
  const hasAnyLine = rawLines.some((line) => line.trim() !== '');
  const lineCountMismatch =
    hasAnyLine && rawLines.length !== items.length ? { expected: items.length, actual: rawLines.length } : null;

  const previewItems = items.map((item, idx) => {
    const oldName = String(item.name || '').trim();
    const lineValue = idx < rawLines.length ? rawLines[idx].trim() : '';
    const newName = lineValue || oldName;
    return {
      id: item.id,
      oldName,
      newName,
      changed: newName !== oldName,
    };
  });

  return {
    items: previewItems,
    totalCount: previewItems.length,
    changedCount: previewItems.filter((item) => item.changed).length,
    error: null,
    lineCountMismatch,
  };
}

export function extractResourceRenameUpdates(plan: ResourceBatchRenamePlan): ResourceRenameUpdate[] {
  return plan.items
    .filter((item) => item.changed && item.newName.trim().length > 0)
    .map((item) => ({
      id: item.id,
      name: item.newName.trim(),
    }));
}

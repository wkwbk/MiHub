import { isSafeUserRegexPattern } from '@/core/utils/regex-safety.js';

export type ResourceScope = 'selected' | 'filtered' | 'all';
export type BatchRenameMode = 'rules' | 'template' | 'lines';
export type EmojiStripMode = 'flags' | 'all';

export interface BatchRenameRulesConfig {
  find?: string;
  replace?: string;
  useRegex?: boolean;
  caseSensitive?: boolean;
  prefix?: string;
  suffix?: string;
  stripEmoji?: boolean;
  trimWhitespace?: boolean;
}

export interface BatchRenamePreviewBase {
  id: string;
  oldName: string;
  newName: string;
  changed: boolean;
}

export interface BatchRenamePlanBase<P extends BatchRenamePreviewBase> {
  items: P[];
  totalCount: number;
  changedCount: number;
  error: string | null;
  lineCountMismatch: { expected: number; actual: number } | null;
}

const EMOJI_FLAG_STRIP_REGEX =
  /[\u{1F1E6}-\u{1F1FF}]{2}|\u{1F3F4}[\u{E0061}-\u{E007A}]{2,}\u{E007F}|[\u{1F3F1}\u{1F3F3}\u{1F3F4}\u{1F6A9}\u{1F3C1}\u{1F38C}]/gu;

const EMOJI_ALL_STRIP_REGEX =
  /(?:[\u{1F1E6}-\u{1F1FF}]{2}|[\u{1F300}-\u{1FAFF}\u{2600}-\u{27BF}]|\u{FE0E}|\u{FE0F}|\u{200D})+/gu;

export function stripEmojiByMode(input: string, mode: EmojiStripMode = 'all'): string {
  const pattern = mode === 'flags' ? EMOJI_FLAG_STRIP_REGEX : EMOJI_ALL_STRIP_REGEX;
  return String(input || '')
    .replace(pattern, '')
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

export function compileRulesRegex(
  find: string,
  options: { useRegex?: boolean; caseSensitive?: boolean },
): { regex: RegExp | null; literalSplit: boolean; error: 'INVALID_REGEX' | 'UNSAFE_REGEX' | null } {
  if (!find) {
    return { regex: null, literalSplit: false, error: null };
  }
  const flags = options.caseSensitive ? 'g' : 'gi';
  if (options.useRegex) {
    let regex: RegExp;
    try {
      regex = new RegExp(find, flags);
    } catch {
      return { regex: null, literalSplit: false, error: 'INVALID_REGEX' };
    }
    if (!isSafeUserRegexPattern(find, 512)) {
      return { regex: null, literalSplit: false, error: 'UNSAFE_REGEX' };
    }
    return { regex, literalSplit: false, error: null };
  }
  if (options.caseSensitive) {
    return { regex: null, literalSplit: true, error: null };
  }
  return { regex: new RegExp(escapeRegExp(find), flags), literalSplit: false, error: null };
}

export function applyRulesToName(
  oldName: string,
  rules: BatchRenameRulesConfig,
  compiled: { regex: RegExp | null; literalSplit: boolean },
  emojiMode: EmojiStripMode,
): string {
  let next = oldName;
  if (rules.stripEmoji) {
    next = stripEmojiByMode(next, emojiMode);
  }
  const find = rules.find ?? '';
  const replace = rules.replace ?? '';
  if (find) {
    if (compiled.regex) {
      compiled.regex.lastIndex = 0;
      next = next.replace(compiled.regex, replace);
    } else if (compiled.literalSplit) {
      next = next.split(find).join(replace);
    }
  }
  if (rules.prefix || rules.suffix) {
    next = `${rules.prefix ?? ''}${next}${rules.suffix ?? ''}`;
  }
  if (rules.trimWhitespace !== false) {
    next = next.trim();
  }
  return next;
}

export function renderRenameTemplate(
  template: string,
  vars: Record<string, string | number>,
  indexNum: number,
  options: { cleanupEmptyBrackets?: boolean; clampPad?: boolean } = {},
): string {
  const rendered = String(template || '').replace(
    /\{([a-zA-Z0-9_]+)(?::(\d+))?\}/g,
    (_match, key: string, padWidth?: string) => {
      if (key === 'index') {
        const rawWidth = padWidth ? Number.parseInt(padWidth, 10) : 0;
        const width = options.clampPad && rawWidth > 0 ? Math.min(6, Math.max(1, rawWidth)) : rawWidth;
        return width > 0 ? String(indexNum).padStart(width, '0') : String(indexNum);
      }
      const val = vars[key];
      return val === undefined || val === null ? '' : String(val);
    },
  );
  if (options.cleanupEmptyBrackets) {
    return rendered
      .replace(/\[\s*\]/g, '')
      .replace(/\(\s*\)/g, '')
      .replace(/\s{2,}/g, ' ')
      .replace(/^[-\s|_]+|[-\s|_]+$/g, '')
      .trim();
  }
  return rendered.replace(/\s{2,}/g, ' ').trim();
}

export interface BatchRenameEngineHooks<T extends { id: string; name?: string }, P extends BatchRenamePreviewBase> {
  trimOldNameInRules: boolean;
  emojiStripMode: EmojiStripMode;
  cleanupEmptyBrackets?: boolean;
  clampPad?: boolean;
  trimLinesTrailingBlank?: 'single' | 'all';
  defaultTemplate?: string;
  getTemplateVars: (
    item: T,
    oldName: string,
    pos: number,
  ) => {
    vars: Record<string, string | number>;
    indexNum: number;
  };
  mapItem: (item: T, oldName: string, newName: string, changed: boolean) => P;
}

export function buildGenericBatchRenamePlan<T extends { id: string; name?: string }, P extends BatchRenamePreviewBase>(
  items: T[],
  config: {
    mode: BatchRenameMode;
    rules?: BatchRenameRulesConfig;
    templateStr?: string;
    linesText?: string;
  },
  hooks: BatchRenameEngineHooks<T, P>,
): BatchRenamePlanBase<P> {
  const list = Array.isArray(items) ? items : [];
  if (list.length === 0) {
    return { items: [], totalCount: 0, changedCount: 0, error: null, lineCountMismatch: null };
  }

  if (config.mode === 'rules') {
    const rules = config.rules || {};
    const compiled = compileRulesRegex(rules.find ?? '', {
      useRegex: rules.useRegex,
      caseSensitive: rules.caseSensitive,
    });
    if (compiled.error) {
      const errorItems = list.map((item) => {
        const oldName = String(item.name || '').trim();
        return hooks.mapItem(item, oldName, oldName, false);
      });
      return {
        items: errorItems,
        totalCount: errorItems.length,
        changedCount: 0,
        error: compiled.error,
        lineCountMismatch: null,
      };
    }

    const previewItems = list.map((item) => {
      const rawName = String(item.name || '');
      const oldName = hooks.trimOldNameInRules ? rawName.trim() : rawName;
      const candidate = applyRulesToName(oldName, rules, compiled, hooks.emojiStripMode);
      const finalName = candidate || oldName;
      const changed = finalName !== oldName && finalName.trim().length > 0;
      return hooks.mapItem(item, oldName, finalName, changed);
    });
    return {
      items: previewItems,
      totalCount: previewItems.length,
      changedCount: previewItems.filter((item) => item.changed).length,
      error: null,
      lineCountMismatch: null,
    };
  }

  if (config.mode === 'template') {
    const templateStr = String(config.templateStr ?? hooks.defaultTemplate ?? '');
    const previewItems = list.map((item, idx) => {
      const oldName = String(item.name || '').trim();
      const { vars, indexNum } = hooks.getTemplateVars(item, oldName, idx);
      const rendered = templateStr.trim()
        ? renderRenameTemplate(templateStr, vars, indexNum, {
            cleanupEmptyBrackets: hooks.cleanupEmptyBrackets,
            clampPad: hooks.clampPad,
          })
        : oldName;
      const finalName = rendered || oldName;
      const changed = finalName !== oldName && finalName.trim().length > 0;
      return hooks.mapItem(item, oldName, finalName, changed);
    });
    return {
      items: previewItems,
      totalCount: previewItems.length,
      changedCount: previewItems.filter((item) => item.changed).length,
      error: null,
      lineCountMismatch: null,
    };
  }

  const rawLines = String(config.linesText ?? '')
    .replace(/\r\n/g, '\n')
    .split('\n');
  if (hooks.trimLinesTrailingBlank === 'all') {
    while (rawLines.length > list.length && rawLines[rawLines.length - 1] === '') {
      rawLines.pop();
    }
  } else if (rawLines.length > list.length && rawLines[rawLines.length - 1] === '') {
    rawLines.pop();
  }
  const hasAnyLine = rawLines.some((line) => line.trim() !== '');
  const lineCountMismatch =
    hasAnyLine && rawLines.length !== list.length ? { expected: list.length, actual: rawLines.length } : null;

  const previewItems = list.map((item, idx) => {
    const oldName = String(item.name || '').trim();
    const lineValue = idx < rawLines.length ? rawLines[idx].trim() : '';
    const finalName = lineValue || oldName;
    const changed = Boolean(lineValue) && finalName !== oldName;
    return hooks.mapItem(item, oldName, finalName, changed);
  });

  return {
    items: previewItems,
    totalCount: previewItems.length,
    changedCount: previewItems.filter((item) => item.changed).length,
    error: null,
    lineCountMismatch,
  };
}

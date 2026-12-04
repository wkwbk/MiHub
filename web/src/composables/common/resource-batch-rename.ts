import type { ResourceRenameUpdate } from '@/stores/useDataStore.js';
import { getItemTags } from '@/utils/tags.js';
import {
  buildGenericBatchRenamePlan,
  resolveScopedResources,
  stripEmojiByMode,
  type BatchRenameMode,
  type BatchRenamePlanBase,
  type BatchRenamePreviewBase,
  type BatchRenameRulesConfig,
  type ResourceScope,
} from '@/composables/common/batch-rename-core.js';

export type { ResourceScope };
export type ResourceBatchRenameMode = BatchRenameMode;

export interface RenameableResource {
  id: string;
  name?: string;
  tags?: string[];
  enabled?: boolean;
}

export type ResourceBatchRenameRulesConfig = BatchRenameRulesConfig;

export interface ResourceBatchRenameTemplateConfig {
  template: string;
  indexStart?: number;
}

export type ResourceBatchRenamePreviewItem = BatchRenamePreviewBase;
export type ResourceBatchRenamePlan = BatchRenamePlanBase<ResourceBatchRenamePreviewItem>;

export const RESOURCE_RENAME_TEMPLATE_VARS = ['{name}', '{tag}', '{index}', '{index:2}', '{index:3}'] as const;

export const RESOURCE_RENAME_TEMPLATE_PRESETS = [
  { key: 'nameIndex', template: '{name}-{index:2}' },
  { key: 'tagName', template: '[{tag}] {name}' },
  { key: 'indexName', template: '{index:2} {name}' },
] as const;

export function stripLeadingAndInlineEmoji(input: string): string {
  return stripEmojiByMode(input, 'all');
}

export { resolveScopedResources };

export function buildResourceBatchRenamePlan(
  items: RenameableResource[],
  options: {
    mode: ResourceBatchRenameMode;
    rules?: ResourceBatchRenameRulesConfig;
    template?: ResourceBatchRenameTemplateConfig;
    linesText?: string;
  },
): ResourceBatchRenamePlan {
  const tpl = options.template || { template: '' };
  const indexStart = Number.isFinite(Number(tpl.indexStart)) ? Math.max(0, Math.floor(Number(tpl.indexStart))) : 1;

  return buildGenericBatchRenamePlan<RenameableResource, ResourceBatchRenamePreviewItem>(
    items,
    {
      mode: options.mode,
      rules: options.rules,
      templateStr: tpl.template,
      linesText: options.linesText,
    },
    {
      trimOldNameInRules: true,
      emojiStripMode: 'all',
      cleanupEmptyBrackets: true,
      clampPad: true,
      trimLinesTrailingBlank: 'all',
      getTemplateVars: (item, oldName, idx) => ({
        vars: {
          name: oldName,
          tag: getItemTags(item)[0] || '',
        },
        indexNum: indexStart + idx,
      }),
      mapItem: (item, oldName, newName, changed) => ({
        id: item.id,
        oldName,
        newName,
        changed,
      }),
    },
  );
}

export function extractResourceRenameUpdates(plan: ResourceBatchRenamePlan): ResourceRenameUpdate[] {
  return plan.items
    .filter((item) => item.changed && item.newName.trim().length > 0)
    .map((item) => ({
      id: item.id,
      name: item.newName.trim(),
    }));
}

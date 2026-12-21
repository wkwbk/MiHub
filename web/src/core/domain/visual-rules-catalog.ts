/**
 * 可视化分流规则目录与预设定义
 */

import type { AdvancedBaseConfig, CustomVisualRule, NormalizedCustomVisualRules } from '../types.js';
import { DEFAULT_ADVANCED_BASE_CONFIG } from './default-settings.js';
import { isRecord } from '../utils/guards.js';
import generatedVisualRulesCatalog from './visual-rules-catalog.generated.json';

export interface VisualRuleCategory {
  id: string;
  emoji: string;
  labelZh: string;
  labelEn: string;
  groupName: string;
  defaultAction: 'proxy' | 'direct' | 'reject';
  geoip?: readonly string[];
  domains?: readonly string[];
  ipCidrs?: readonly string[];
}

export const VISUAL_RULE_CATEGORIES: readonly VisualRuleCategory[] = Object.freeze(
  generatedVisualRulesCatalog.categories as VisualRuleCategory[],
);

export const VISUAL_RULE_MAP: Readonly<Record<string, VisualRuleCategory>> = Object.freeze(
  Object.fromEntries(VISUAL_RULE_CATEGORIES.map((item) => [item.id, item])),
);

export const VISUAL_RULE_PRESETS: Readonly<Record<'minimal' | 'balanced' | 'full', readonly string[]>> = Object.freeze(
  generatedVisualRulesCatalog.presets as Record<'minimal' | 'balanced' | 'full', readonly string[]>,
);

export function getSmartPresetRuleIds(preset?: string): string[] {
  const normalized = String(preset || 'balanced')
    .trim()
    .toLowerCase();
  if (normalized === 'minimal') return [...VISUAL_RULE_PRESETS.minimal];
  if (normalized === 'full') return [...VISUAL_RULE_PRESETS.full];
  return [...VISUAL_RULE_PRESETS.balanced];
}

export function detectVisualRulePreset(selectedRules: unknown[] = []): 'minimal' | 'balanced' | 'full' | 'custom' {
  const normalized = new Set(
    Array.isArray(selectedRules)
      ? selectedRules.filter((id): id is string => typeof id === 'string' && Boolean(VISUAL_RULE_MAP[id]))
      : [],
  );
  for (const [presetKey, presetList] of Object.entries(VISUAL_RULE_PRESETS)) {
    if (presetList.length === normalized.size && presetList.every((id) => normalized.has(id))) {
      return presetKey as 'minimal' | 'balanced' | 'full';
    }
  }
  return 'custom';
}

function normalizeStringList(value: unknown): string[] {
  if (Array.isArray(value)) {
    return value.map((item) => String(item || '').trim()).filter(Boolean);
  }
  if (typeof value === 'string') {
    return value
      .split(/[\n,]+/)
      .map((item) => item.trim())
      .filter(Boolean);
  }
  return [];
}

export interface NormalizeCustomVisualRulesOptions {
  smartPreset?: string;
  allowEmptyName?: boolean;
}

export function normalizeCustomRule(raw: unknown, options: { allowEmptyName?: boolean } = {}): CustomVisualRule | null {
  if (!isRecord(raw)) return null;
  const rawName = typeof raw.name === 'string' ? raw.name : String(raw.name || '');
  const name = options.allowEmptyName ? rawName : rawName.trim();
  if (!options.allowEmptyName && !name) return null;
  const rawAction = String(raw.action || 'proxy')
    .trim()
    .toLowerCase();
  const action: CustomVisualRule['action'] =
    rawAction === 'proxy' || rawAction === 'direct' || rawAction === 'reject' ? rawAction : 'proxy';
  return {
    name,
    action,
    domainSuffix: normalizeStringList(raw.domainSuffix),
    domainKeyword: normalizeStringList(raw.domainKeyword),
    ipCidr: normalizeStringList(raw.ipCidr),
    srcIpCidr: normalizeStringList(raw.srcIpCidr),
    ruleSet: normalizeStringList(raw.ruleSet),
  };
}

export function normalizeCustomVisualRules(
  raw: unknown = {},
  options: NormalizeCustomVisualRulesOptions = {},
): NormalizedCustomVisualRules {
  const input = isRecord(raw) ? raw : {};
  const selectedRules = Array.isArray(input.selectedRules)
    ? Array.from(
        new Set(
          input.selectedRules.filter((id): id is string => typeof id === 'string' && Boolean(VISUAL_RULE_MAP[id])),
        ),
      )
    : getSmartPresetRuleIds(options.smartPreset);
  const customRules = Array.isArray(input.customRules)
    ? input.customRules
        .map((item) => normalizeCustomRule(item, { allowEmptyName: options.allowEmptyName }))
        .filter((rule): rule is CustomVisualRule => Boolean(rule))
    : [];

  return {
    selectedRules,
    customRules,
    groupByCountry: input.groupByCountry !== false,
    includeAutoSelect: input.includeAutoSelect !== false,
  };
}

export function normalizeAdvancedBaseConfig(raw: unknown = {}): AdvancedBaseConfig {
  const input = isRecord(raw) ? raw : {};
  const rawBase = isRecord(input.baseConfig) ? input.baseConfig : {};

  return {
    enableClashApi: Boolean(input.enableClashApi),
    externalController:
      String(input.externalController || DEFAULT_ADVANCED_BASE_CONFIG.externalController).trim() || '0.0.0.0:9090',
    externalUiDownloadUrl: String(input.externalUiDownloadUrl || '').trim(),
    baseConfig: {
      singbox: typeof rawBase.singbox === 'string' ? rawBase.singbox : '',
      clash: typeof rawBase.clash === 'string' ? rawBase.clash : '',
      surge: typeof rawBase.surge === 'string' ? rawBase.surge : '',
    },
  };
}

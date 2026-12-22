<script lang="ts" setup>
import { ChevronDown, Plus, X } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { Badge } from '@/components/ui/badge/index.js';
import { FilterChip } from '@/components/ui/filter-chip/index.js';

interface RenameRegexRule {
  pattern: string;
  replacement: string;
  flags?: string;
}

interface RenameParams {
  regex?: {
    enabled?: boolean;
    rules?: RenameRegexRule[];
  };
  template?: {
    enabled?: boolean;
    template?: string;
    offset?: number;
  };
}

const props = withDefaults(
  defineProps<{
    modelValue?: RenameParams;
  }>(),
  {
    modelValue: () => ({}),
  },
);

const emit = defineEmits<{
  'update:modelValue': [value: RenameParams];
}>();
const { t } = useI18n();

const updateParam = <K extends keyof RenameParams>(key: K, value: NonNullable<RenameParams[K]>) => {
  const newParams: RenameParams = { ...props.modelValue };
  newParams[key] = { ...(newParams[key] as Record<string, unknown>), ...value } as RenameParams[K];
  emit('update:modelValue', newParams);
};

const updateTemplate = (updates: Partial<NonNullable<RenameParams['template']>>) => {
  const current = props.modelValue.template || { enabled: false, template: '', offset: 1 };
  updateParam('template', { ...current, ...updates });
};

const addRule = () => {
  const current = { ...(props.modelValue.regex || { enabled: true, rules: [] }) };
  current.rules = [...(current.rules || []), { pattern: '', replacement: '', flags: 'g' }];
  updateParam('regex', current);
};

const normalizeRuleFlags = (index: number) => {
  const current = { ...(props.modelValue.regex || { rules: [] }) };
  current.rules = [...(current.rules || [])];
  const rule = current.rules[index];
  if (!rule) return;
  current.rules[index] = { ...rule, flags: 'gi' };
  updateParam('regex', current);
};

const removeRule = (index: number) => {
  const current = { ...(props.modelValue.regex || { rules: [] }) };
  current.rules = [...(current.rules || [])];
  current.rules.splice(index, 1);
  updateParam('regex', current);
};

// 预设模板
const presetTemplates = [
  {
    nameKey: 'operators.templatePresetStandard',
    template: '{emoji}{region}-{protocol}-{index:2}',
  },
  { nameKey: 'operators.templatePresetRegex', template: '{emoji}{g1}-{g2}-{index:2}' },
  { nameKey: 'operators.templatePresetSimple', template: '{emoji}{regionZh} {index:2}' },
  { nameKey: 'operators.templatePresetName', template: '{name}' },
];

const applyPresetTemplate = (tpl: string) => {
  updateTemplate({ enabled: true, template: tpl });
};

// 预设正则
const presetRegexRules = [
  {
    nameKey: 'operators.regexPresetRegionProviderLine',
    pattern: '\\[(.*?)\\]-(.*?)-(.*)$',
    replacement: '',
  },
  {
    nameKey: 'operators.regexPresetExtractSuffix',
    pattern: '(.*?) -(.*?)$',
    replacement: '$1',
  },
];

const statusLabel = (enabled?: boolean) => t(enabled ? 'operators.statusOn' : 'operators.statusOff');

const applyPresetRegex = (rule: { pattern: string; replacement: string }) => {
  const current = { ...(props.modelValue.regex || { enabled: true, rules: [] }) };
  current.enabled = true;
  current.rules = [...(current.rules || []), { ...rule, flags: 'gi' }];
  updateParam('regex', current);
};
</script>

<template>
  <div class="space-y-6">
    <div class="space-y-3">
      <div class="flex items-center justify-between">
        <label class="text-xs font-semibold text-fg-muted uppercase tracking-tight">{{
          t('operators.regexReplace')
        }}</label>
        <div class="flex items-center gap-2">
          <div class="relative group/presets">
            <button class="text-xs text-fg-muted font-medium hover:text-fg transition-colors flex items-center gap-0.5">
              {{ t('operators.commonRegex') }}
              <ChevronDown class="h-2.5 w-2.5" />
            </button>
            <div
              class="absolute right-0 top-full mt-1 w-40 bg-surface border border-line rounded-md shadow-none opacity-0 invisible group-hover/presets:opacity-100 group-hover/presets:visible transition-all z-10 py-1"
            >
              <button
                v-for="rule in presetRegexRules"
                :key="rule.nameKey"
                class="w-full text-left px-3 py-1.5 text-xs text-fg-muted hover:bg-hover hover:text-fg transition-colors"
                @click="applyPresetRegex(rule)"
              >
                {{ t(rule.nameKey) }}
              </button>
            </div>
          </div>
          <button
            v-if="props.modelValue.regex?.enabled"
            class="h-6 inline-flex items-center gap-1 rounded-md border border-line bg-surface px-2 text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors cursor-pointer"
            @click="addRule"
          >
            <Plus class="h-3 w-3 shrink-0 text-fg-subtle" />
            <span>{{ t('operators.addItem') }}</span>
          </button>
          <button
            :class="[
              'inline-flex h-6 items-center rounded-sm px-1.5 text-xs font-medium transition-colors hover:bg-hover hover:text-fg',
              props.modelValue.regex?.enabled ? 'text-fg' : 'text-fg-subtle',
            ]"
            @click="
              updateParam('regex', {
                ...props.modelValue.regex,
                enabled: !props.modelValue.regex?.enabled,
              })
            "
          >
            {{ statusLabel(props.modelValue.regex?.enabled) }}
          </button>
        </div>
      </div>

      <div v-if="props.modelValue.regex?.enabled" class="space-y-2">
        <div
          v-for="(rule, idx) in props.modelValue.regex.rules"
          :key="idx"
          class="flex flex-col gap-2 p-3 bg-transparent rounded-md border border-line relative group transition-all"
        >
          <button
            :aria-label="t('operators.removeRule')"
            class="absolute top-2 right-2 inline-flex h-6 w-6 items-center justify-center rounded-md text-fg-subtle hover:bg-status-danger-bg hover:text-status-danger transition-colors cursor-pointer"
            @click="removeRule(idx)"
          >
            <X class="h-3 w-3" />
          </button>

          <div class="grid grid-cols-1 md:grid-cols-2 gap-2 pr-6">
            <div class="space-y-1">
              <input
                :aria-label="t('operators.regexFindPlaceholder')"
                :placeholder="t('operators.regexFindPlaceholder')"
                :value="rule.pattern"
                class="h-8 w-full px-2 font-mono text-xs rounded-md bg-inset border border-line text-fg placeholder:text-fg-subtle outline-none focus:border-line-strong"
                @change="normalizeRuleFlags(idx)"
                @input="
                  (e) => {
                    rule.pattern = (e.target as HTMLInputElement).value;
                    updateParam('regex', props.modelValue.regex || {});
                  }
                "
              />
            </div>
            <div class="space-y-1">
              <input
                :aria-label="t('operators.regexReplacePlaceholder')"
                :placeholder="t('operators.regexReplacePlaceholder')"
                :value="rule.replacement"
                class="h-8 w-full px-2 font-mono text-xs rounded-md bg-inset border border-line text-fg placeholder:text-fg-subtle outline-none focus:border-line-strong"
                @change="normalizeRuleFlags(idx)"
                @input="
                  (e) => {
                    rule.replacement = (e.target as HTMLInputElement).value;
                    updateParam('regex', props.modelValue.regex || {});
                  }
                "
              />
            </div>
          </div>
        </div>
        <p class="px-1 text-xs text-fg-subtle">
          {{ t('operators.regexReplaceHint') }}
        </p>
        <div v-if="!props.modelValue.regex.rules?.length" class="text-center py-2 text-xs text-fg-subtle italic">
          {{ t('operators.renameEmptyRules') }}
        </div>
      </div>
    </div>

    <div class="space-y-3 pt-4 border-t border-line">
      <div class="flex items-center justify-between">
        <label class="text-xs font-semibold text-fg-muted uppercase tracking-tight">{{
          t('operators.templateRewrite')
        }}</label>
        <button
          :class="[
            'inline-flex h-6 items-center rounded-sm px-1.5 text-xs font-medium transition-colors hover:bg-hover hover:text-fg',
            props.modelValue.template?.enabled ? 'text-fg' : 'text-fg-subtle',
          ]"
          @click="updateTemplate({ enabled: !props.modelValue.template?.enabled })"
        >
          {{ statusLabel(props.modelValue.template?.enabled) }}
        </button>
      </div>

      <div v-if="props.modelValue.template?.enabled" class="space-y-3">
        <div class="p-3 bg-transparent rounded-md border border-line">
          <div class="space-y-2">
            <input
              :aria-label="t('operators.templateRewrite')"
              :value="props.modelValue.template.template || ''"
              class="h-8 w-full px-3 font-mono text-xs rounded-md bg-inset border border-line text-fg placeholder:text-fg-subtle outline-none focus:border-line-strong"
              placeholder="{emoji}{region}-{index}"
              @input="(e) => updateTemplate({ template: (e.target as HTMLInputElement).value })"
            />
            <div class="flex flex-wrap gap-1.5">
              <Badge
                v-for="tag in [
                  '{name}',
                  '{subName}',
                  '{protocol}',
                  '{regionZh}',
                  '{region}',
                  '{emoji}',
                  '{index}',
                  '{index:2}',
                  '{g1}',
                  '{g2}',
                  '{g3}',
                  '{server}',
                ]"
                :key="tag"
                as="button"
                class="font-mono"
                interactive
                size="md"
                variant="muted"
                @click="
                  updateTemplate({
                    template: (props.modelValue.template.template || '') + tag,
                  })
                "
              >
                {{ tag }}
              </Badge>
            </div>
            <div class="flex flex-wrap items-center gap-1.5 mt-1">
              <span class="text-xs text-fg-subtle">{{ t('operators.recommendedTemplates') }}</span>
              <FilterChip
                v-for="tpl in presetTemplates"
                :key="tpl.nameKey"
                :active="(props.modelValue.template.template || '') === tpl.template"
                size="sm"
                variant="subtle"
                @click="applyPresetTemplate(tpl.template)"
              >
                {{ t(tpl.nameKey) }}
              </FilterChip>
            </div>
          </div>

          <div class="flex items-center gap-2 mt-3 pt-3 border-t border-line">
            <span class="text-xs text-fg-muted font-medium">{{ t('operators.startIndex') }}</span>
            <input
              :aria-label="t('operators.startIndex')"
              :value="props.modelValue.template.offset || 1"
              class="h-7 w-14 px-2 font-mono text-xs rounded-md bg-inset border border-line text-fg outline-none focus:border-line-strong"
              type="number"
              @input="(e) => updateTemplate({ offset: parseInt((e.target as HTMLInputElement).value) || 1 })"
            />
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script lang="ts" setup>
import { computed } from 'vue';
import { Plus, X } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import type { OperatorFilterParams, RegexRuleObject } from '@/core/types.js';

type NormalizedFilterParams = {
  useless: { enabled: boolean };
  include: { enabled: boolean; rules: RegexRuleObject[] };
  exclude: { enabled: boolean; rules: RegexRuleObject[] };
  protocols: { enabled: boolean; values: string[] };
  regions: { enabled: boolean; values: string[] };
};

type RuleSectionKey = 'include' | 'exclude';
type ValueSectionKey = 'protocols' | 'regions';
type DimensionKey = 'useless' | 'protocols' | 'regions' | 'include' | 'exclude';

const props = withDefaults(
  defineProps<{
    modelValue?: OperatorFilterParams;
  }>(),
  {
    modelValue: () => ({}),
  },
);

const emit = defineEmits<{
  'update:modelValue': [value: OperatorFilterParams];
}>();
const { t, locale } = useI18n();

const params = computed<NormalizedFilterParams>({
  get: () => {
    const rawInclude = props.modelValue.include;
    const rawExclude = props.modelValue.exclude;
    return {
      useless: {
        enabled: Boolean(props.modelValue.useless?.enabled),
      },
      include: {
        enabled: false,
        ...rawInclude,
        rules: (Array.isArray(rawInclude?.rules) ? rawInclude.rules : []) as RegexRuleObject[],
      },
      exclude: {
        enabled: false,
        ...rawExclude,
        rules: (Array.isArray(rawExclude?.rules) ? rawExclude.rules : []) as RegexRuleObject[],
      },
      protocols: { enabled: false, values: [], ...props.modelValue.protocols },
      regions: { enabled: false, values: [], ...props.modelValue.regions },
    };
  },
  set: (val: NormalizedFilterParams) => emit('update:modelValue', val),
});

const updateParam = <K extends keyof NormalizedFilterParams>(key: K, value: NormalizedFilterParams[K]): void => {
  const newParams: NormalizedFilterParams = { ...params.value, [key]: value };
  emit('update:modelValue', newParams);
};

const dimensionPills: Array<{ key: DimensionKey; labelKey: string }> = [
  { key: 'useless', labelKey: 'operators.filterUseless' },
  { key: 'protocols', labelKey: 'operators.protocolLimit' },
  { key: 'regions', labelKey: 'operators.regionLimit' },
  { key: 'include', labelKey: 'operators.includeRegex' },
  { key: 'exclude', labelKey: 'operators.excludeRegex' },
];

const toggleDimension = (key: DimensionKey): void => {
  if (key === 'useless') {
    updateParam('useless', { enabled: !params.value.useless.enabled });
    return;
  }
  if (key === 'include' || key === 'exclude') {
    const current = params.value[key];
    const nextEnabled = !current.enabled;
    const nextRules =
      nextEnabled && current.rules.length === 0 ? [{ pattern: '', flags: 'i' }] : current.rules;
    updateParam(key, { ...current, enabled: nextEnabled, rules: nextRules });
    return;
  }
  const current = params.value[key];
  updateParam(key, { ...current, enabled: !current.enabled });
};

const hasAnyDimension = computed(
  () =>
    params.value.useless.enabled ||
    params.value.protocols.enabled ||
    params.value.regions.enabled ||
    params.value.include.enabled ||
    params.value.exclude.enabled,
);

const addRule = (type: RuleSectionKey): void => {
  const current = { ...params.value[type] };
  current.rules = [...(current.rules || []), { pattern: '', flags: 'i' }];
  updateParam(type, current);
};

const normalizeRuleFlags = (type: RuleSectionKey, index: number): void => {
  const current = { ...params.value[type] };
  current.rules = [...(current.rules || [])];
  const rule = current.rules[index];
  if (!rule) return;
  current.rules[index] = { ...rule, flags: 'i' };
  updateParam(type, current);
};

const removeRule = (type: RuleSectionKey, index: number): void => {
  const current = { ...params.value[type] };
  current.rules = [...current.rules];
  current.rules.splice(index, 1);
  updateParam(type, current);
};

const commonProtocols = ['vless', 'vmess', 'trojan', 'ss', 'hysteria2', 'socks'];
const commonRegions = ['香港', '美国', '日本', '新加坡', '台湾', '韩国', '英国', '德国'];
const regionLabels: Record<string, string> = {
  香港: 'Hong Kong',
  美国: 'United States',
  日本: 'Japan',
  新加坡: 'Singapore',
  台湾: 'Taiwan',
  韩国: 'South Korea',
  英国: 'United Kingdom',
  德国: 'Germany',
};
const regionLabel = (region: string): string =>
  t('operators.regionLabel', { region: locale.value === 'en-US' ? regionLabels[region] || region : region });

const toggleValue = (type: ValueSectionKey, value: string): void => {
  const current = { ...params.value[type] };
  const values = new Set(current.values || []);
  if (values.has(value)) {
    values.delete(value);
  } else {
    values.add(value);
  }
  current.values = Array.from(values);
  updateParam(type, current);
};
</script>

<template>
  <div class="space-y-4">
    <div class="flex flex-wrap gap-1.5">
      <button
        v-for="pill in dimensionPills"
        :key="pill.key"
        :aria-pressed="params[pill.key].enabled"
        :class="[
          'inline-flex h-7 items-center rounded-md border px-2.5 text-xs font-medium transition-colors cursor-pointer whitespace-nowrap',
          params[pill.key].enabled
            ? 'border-line-strong bg-active font-medium text-fg'
            : 'border-line bg-transparent text-fg-muted hover:bg-hover hover:text-fg',
        ]"
        :data-testid="`filter-pill-${pill.key}`"
        type="button"
        @click="toggleDimension(pill.key)"
      >
        {{ t(pill.labelKey) }}
      </button>
    </div>

    <p v-if="!hasAnyDimension" class="rounded-md border border-dashed border-line px-3 py-3 text-xs text-fg-subtle">
      {{ t('operators.filterEmptyDimensionsHint') }}
    </p>

    <template v-else>
      <p
        v-if="params.useless.enabled"
        class="rounded-md border border-line bg-inset/60 px-3 py-2 text-xs text-fg-muted"
      >
        {{ t('operators.filterUselessHint') }}
      </p>

      <div v-if="params.protocols.enabled" class="space-y-2">
        <label class="block text-xs font-semibold text-fg-muted">{{ t('operators.protocolLimit') }}</label>
        <div class="flex flex-wrap gap-1.5 p-2 bg-transparent rounded-md border border-line">
          <button
            v-for="p in commonProtocols"
            :key="p"
            :class="[
              'inline-flex h-7 items-center px-2 rounded-md border font-mono text-xs transition-colors cursor-pointer',
              params.protocols.values?.includes(p)
                ? 'border-line-strong bg-active font-medium text-fg'
                : 'border-line bg-transparent text-fg-muted hover:bg-hover hover:text-fg',
            ]"
            type="button"
            @click="toggleValue('protocols', p)"
          >
            {{ p }}
          </button>
        </div>
      </div>

      <div v-if="params.regions.enabled" class="space-y-2">
        <label class="block text-xs font-semibold text-fg-muted">{{ t('operators.regionLimit') }}</label>
        <div class="flex flex-wrap gap-1.5 p-2 bg-transparent rounded-md border border-line">
          <button
            v-for="r in commonRegions"
            :key="r"
            :class="[
              'inline-flex h-7 items-center px-2 rounded-md border text-xs transition-colors cursor-pointer',
              params.regions.values?.includes(r)
                ? 'border-line-strong bg-active font-medium text-fg'
                : 'border-line bg-transparent text-fg-muted hover:bg-hover hover:text-fg',
            ]"
            type="button"
            @click="toggleValue('regions', r)"
          >
            {{ regionLabel(r) }}
          </button>
        </div>
      </div>

      <template v-for="type in ['include', 'exclude'] as const" :key="type">
        <div v-if="params[type].enabled" class="space-y-2">
          <div class="flex items-center justify-between">
            <label class="text-xs font-semibold text-fg-muted">
              {{ t(type === 'include' ? 'operators.includeRegex' : 'operators.excludeRegex') }}
            </label>
            <button
              class="h-6 inline-flex items-center gap-1 rounded-md border border-line bg-surface px-2 text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors cursor-pointer"
              type="button"
              @click="addRule(type)"
            >
              <Plus class="h-3 w-3 shrink-0 text-fg-subtle" />
              <span>{{ t('operators.add') }}</span>
            </button>
          </div>

          <div class="space-y-1.5">
            <div v-for="(rule, idx) in params[type].rules" :key="idx" class="flex items-center gap-2 group">
              <input
                v-model="rule.pattern"
                :aria-label="t('operators.regexPlaceholder')"
                :placeholder="t('operators.regexPlaceholder')"
                class="h-8 flex-1 px-3 font-mono text-xs rounded-md bg-inset border border-line text-fg placeholder:text-fg-subtle focus:border-line-strong transition-colors outline-none"
                @input="normalizeRuleFlags(type, idx)"
              />
              <button
                :aria-label="t('operators.removeRule')"
                class="inline-flex h-7 w-7 shrink-0 items-center justify-center rounded-md text-fg-subtle hover:bg-status-danger-bg hover:text-status-danger transition-colors cursor-pointer"
                type="button"
                @click="removeRule(type, idx)"
              >
                <X class="h-3.5 w-3.5" />
              </button>
            </div>
            <p class="text-xs text-fg-subtle px-1">
              {{ t('operators.regexFlagsHint') }}
            </p>
            <div v-if="!params[type].rules?.length" class="text-center py-2 text-xs text-fg-subtle italic">
              {{ t('operators.filterEmptyRules') }}
            </div>
          </div>
        </div>
      </template>
    </template>
  </div>
</template>

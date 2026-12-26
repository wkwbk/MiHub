<script generic="T extends Record<string, unknown>" lang="ts" setup>
import type { Ref } from 'vue';
import { computed, onMounted, ref } from 'vue';
import type {
  CustomVisualRulesConfig,
  NormalizedCustomVisualRules,
  RuleTemplate,
  SmartPreset,
  TransformMode,
} from '@/core/types.js';
import { Braces, RotateCcw, SlidersHorizontal } from '@lucide/vue';
import { getActivePinia, storeToRefs } from 'pinia';
import TemplateVariablesModal from '@/components/forms/TemplateVariablesModal.vue';
import TransformSelector from '@/components/forms/TransformSelector.vue';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import VisualTransformCard from '@/components/settings/sections/ServiceSettings/VisualTransformCard.vue';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import RuleTemplateModal from '@/components/modals/RuleTemplateModal.vue';
import { useDataStore } from '@/stores/useDataStore.js';
import type { AppSettingsConfig, RuleTemplateItem } from '@/queries/useAppDataQueries.js';
import { useI18n } from '@/i18n/index.js';
import {
  detectVisualRulePreset,
  getSmartPresetRuleIds,
  normalizeCustomVisualRules,
} from '@/core/domain/visual-rules-catalog.js';
import { isRecord } from '@/core/utils/guards.js';

type EditorTransformMode = 'global' | TransformMode;

function resolveValidSmartPreset(value: unknown): SmartPreset {
  return value === 'minimal' || value === 'balanced' || value === 'full' ? value : 'balanced';
}

const { t } = useI18n();

const props = withDefaults(
  defineProps<{
    scope: 'global' | 'profile';
    model: T;
    globalSettings?: Partial<AppSettingsConfig>;
    hideModeTabs?: boolean;
  }>(),
  {
    globalSettings: () => ({}),
    hideModeTabs: false,
  },
);

const emit = defineEmits<{
  'update:model': [value: T];
}>();

function patchModel(patch: Record<string, unknown>): void {
  emit('update:model', {
    ...props.model,
    ...patch,
  } as T);
}

const isGlobalScope = computed(() => props.scope === 'global');

const activePinia = getActivePinia();
const dataStore = activePinia ? useDataStore() : null;
const ruleTemplates = dataStore
  ? (storeToRefs(dataStore).ruleTemplates as Ref<Array<RuleTemplateItem | RuleTemplate>>)
  : ref<Array<RuleTemplateItem | RuleTemplate>>([]);
const ruleTemplateCount = computed(() => (ruleTemplates.value || []).length);

onMounted(() => {
  if (activePinia) {
    void dataStore?.ensureRuleTemplatesLoaded?.();
  }
});

const globalSmartPreset = computed<SmartPreset>(() => resolveValidSmartPreset(props.globalSettings?.smartPreset));

const activeMode = computed<EditorTransformMode>({
  get() {
    const rawMode = props.model?.transformMode;
    if (!isGlobalScope.value && !rawMode) {
      return 'global';
    }
    if (rawMode === 'template') {
      return rawMode;
    }
    return 'smart';
  },
  set(nextMode) {
    if (nextMode === 'global' && !isGlobalScope.value) {
      patchModel({ transformMode: null });
      return;
    }

    if (nextMode === 'smart') {
      if (isGlobalScope.value) {
        patchModel({ transformMode: 'smart' });
        return;
      }
      const nextPreset = props.model?.smartPreset
        ? resolveValidSmartPreset(props.model.smartPreset)
        : globalSmartPreset.value;
      const hasRules = isRecord(props.model?.customVisualRules);
      patchModel({
        transformMode: 'smart',
        ...(props.model?.smartPreset ? {} : { smartPreset: nextPreset }),
        ...(!hasRules
          ? {
              customVisualRules: normalizeCustomVisualRules(props.globalSettings?.customVisualRules, {
                smartPreset: nextPreset,
                allowEmptyName: true,
              }),
            }
          : {}),
      });
      return;
    }

    patchModel({ transformMode: 'template' });
  },
});

const modeTabs = computed<Array<{ value: EditorTransformMode; label: string }>>(() => {
  const items: Array<{ value: EditorTransformMode; label: string }> = [
    { value: 'smart', label: t('settings.transformModeSmart') },
    { value: 'template', label: t('settings.transformModeTemplate') },
  ];
  if (!isGlobalScope.value) {
    return [{ value: 'global', label: t('profileModal.followGlobalSchemeShort') }, ...items];
  }
  return items;
});

const isGlobalSmartMode = computed(() => props.globalSettings?.transformMode !== 'template');

const showProfileRelayOverride = computed(
  () =>
    !isGlobalScope.value &&
    (activeMode.value === 'smart' || (activeMode.value === 'global' && isGlobalSmartMode.value)),
);

const effectiveSmartPresetSetting = computed<SmartPreset>(() =>
  props.model?.smartPreset
    ? resolveValidSmartPreset(props.model.smartPreset)
    : !isGlobalScope.value
      ? globalSmartPreset.value
      : 'balanced',
);

const customVisualRules = computed<NormalizedCustomVisualRules>(() => {
  const raw = isRecord(props.model?.customVisualRules)
    ? props.model.customVisualRules
    : !isGlobalScope.value && isRecord(props.globalSettings?.customVisualRules)
      ? props.globalSettings.customVisualRules
      : undefined;
  return normalizeCustomVisualRules(raw, {
    smartPreset: effectiveSmartPresetSetting.value,
    allowEmptyName: true,
  });
});

const smartPreset = computed<string>({
  get() {
    const rawRules = isRecord(props.model?.customVisualRules)
      ? props.model.customVisualRules
      : !isGlobalScope.value && isRecord(props.globalSettings?.customVisualRules)
        ? props.globalSettings.customVisualRules
        : null;
    if (rawRules && Array.isArray(rawRules.selectedRules)) {
      return detectVisualRulePreset(customVisualRules.value.selectedRules);
    }
    return effectiveSmartPresetSetting.value;
  },
  set(preset) {
    if (preset === 'minimal' || preset === 'balanced' || preset === 'full') {
      patchModel({
        transformMode: 'smart',
        smartPreset: preset,
        customVisualRules: {
          ...customVisualRules.value,
          selectedRules: getSmartPresetRuleIds(preset),
        },
      });
    }
  },
});

const smartPresetOptions = computed(() => [
  { value: 'minimal', label: t('settings.transformPresetMinimalDesc') },
  { value: 'balanced', label: t('settings.transformPresetBalancedDesc') },
  { value: 'full', label: t('settings.transformPresetFullDesc') },
  { value: 'custom', label: t('settings.visualPresetCustom'), disabled: true },
]);

const TRI_INHERIT = '__inherit__';

function encodeTriState(val: unknown): string {
  if (val === true) return 'true';
  if (val === false) return 'false';
  return TRI_INHERIT;
}

function decodeTriState(val: unknown): boolean | null {
  if (val === 'true') return true;
  if (val === 'false') return false;
  return null;
}

const triStateOptions = computed(() => [
  { value: TRI_INHERIT, label: t('profileModal.followGlobal') },
  { value: 'true', label: t('profileModal.on') },
  { value: 'false', label: t('profileModal.off') },
]);

function patchCustomVisualRules(patch: Partial<CustomVisualRulesConfig>): void {
  const nextRules = {
    ...customVisualRules.value,
    ...patch,
  };
  const detected = detectVisualRulePreset(nextRules.selectedRules);
  patchModel({
    transformMode: 'smart',
    ...(detected === 'minimal' || detected === 'balanced' || detected === 'full'
      ? { smartPreset: detected }
      : { smartPreset: effectiveSmartPresetSetting.value }),
    customVisualRules: nextRules,
  });
}

function syncVisualRulesFromGlobal(): void {
  const gPreset = globalSmartPreset.value;
  patchModel({
    transformMode: 'smart',
    smartPreset: gPreset,
    customVisualRules: normalizeCustomVisualRules(props.globalSettings?.customVisualRules, {
      smartPreset: gPreset,
      allowEmptyName: true,
    }),
  });
}

// 模板管理与变量说明弹框
const showRuleTemplateModal = ref(false);
const showTemplateVariables = ref(false);

function handleRuleTemplatesSaved(savedTemplateId: string): void {
  if (activeMode.value !== 'template' || !savedTemplateId) return;
  const current = String(props.model?.templateConfig || '').trim();
  const stillExists = (ruleTemplates.value || []).some(
    (item) => item && item.enabled !== false && `custom:${item.id}` === current,
  );
  if (!current || (current.startsWith('custom:') && !stillExists)) {
    patchModel({ templateConfig: `custom:${savedTemplateId}` });
  }
}

// 订阅组「跟随全局」模式摘要
const globalSummaryLabel = computed(() => {
  const g = props.globalSettings || {};
  const gMode = String(g.transformMode || 'smart');
  if (gMode === 'template') {
    const cfgUrl = String(g.templateConfig || '');
    let label = t('profileModal.notSet');
    if (cfgUrl.startsWith('custom:')) {
      const tplId = cfgUrl.slice('custom:'.length);
      const foundTpl = (ruleTemplates.value || []).find((item) => item?.id === tplId);
      label = foundTpl?.name || cfgUrl;
    } else if (cfgUrl) {
      label = t('profileModal.customUrl');
    }
    return t('profileModal.smartSummaryTemplate', { value: label });
  }

  const gPreset = resolveValidSmartPreset(g.smartPreset);
  let presetKey: string = gPreset;
  if (isRecord(g.customVisualRules)) {
    const normalized = normalizeCustomVisualRules(g.customVisualRules, { smartPreset: gPreset });
    presetKey = detectVisualRulePreset(normalized.selectedRules);
  }
  const presetLabelMap: Record<string, string> = {
    minimal: t('settings.visualPresetMinimal'),
    balanced: t('settings.visualPresetBalanced'),
    full: t('settings.visualPresetFull'),
    custom: t('settings.visualPresetCustom'),
  };
  const baseLabel = presetLabelMap[presetKey] || presetKey;
  const summaryValue = g.enableRelay ? `${baseLabel} + ${t('settings.transformRelayBadge')}` : baseLabel;
  return t('profileModal.smartSummarySmart', { value: summaryValue });
});
</script>

<template>
  <div>
    <div :class="isGlobalScope ? 'bezel-sections' : 'space-y-4'">
      <!-- 顶层单排互斥模式选择 -->
      <Tabs
        v-if="!hideModeTabs"
        :model-value="activeMode"
        class="sm:items-start"
        @update:model-value="
          (val) => {
            activeMode = val as TransformMode;
          }
        "
      >
        <TabsList
          :class="[
            isGlobalScope
              ? 'grid w-full grid-cols-2 sm:inline-flex sm:w-auto'
              : 'grid w-full grid-cols-3 sm:inline-flex sm:w-auto',
          ]"
          data-testid="transform-mode-tabs"
        >
          <TabsTrigger
            v-for="tab in modeTabs"
            :key="tab.value"
            :data-testid="`mode-btn-${tab.value}`"
            :value="tab.value"
            class="flex px-2.5 sm:px-4"
          >
            {{ tab.label }}
          </TabsTrigger>
        </TabsList>
      </Tabs>

      <!-- 1. 跟随全局（仅订阅组） -->
      <div
        v-if="activeMode === 'global' && !isGlobalScope"
        class="flex items-center gap-2 rounded-md bg-inset/60 px-3 py-2 text-xs text-fg-muted"
        data-testid="profile-follow-global-summary"
      >
        <span class="h-1.5 w-1.5 shrink-0 rounded-full bg-accent"></span>
        <span>{{ globalSummaryLabel }}</span>
      </div>

      <!-- 2. 智能分流（内置） -->
      <div
        v-else-if="activeMode === 'smart'"
        :class="isGlobalScope ? 'bezel-section-raw bezel-sections' : 'space-y-4'"
        data-testid="smart-mode-panel"
      >
        <div :class="isGlobalScope ? 'flex flex-col sm:flex-row sm:items-center justify-between gap-3 sm:gap-4' : ''">
          <div
            :class="
              isGlobalScope
                ? 'flex-1 min-w-0 pr-0 sm:pr-4 space-y-0.5'
                : 'mb-1.5 flex flex-wrap items-baseline gap-x-2 gap-y-1'
            "
          >
            <label :class="isGlobalScope ? 'block text-sm font-medium text-fg' : 'text-xs font-semibold text-fg'">
              {{ t('settings.transformSmartPresetLabel') }}
            </label>
            <span
              :class="
                isGlobalScope
                  ? 'block text-xs leading-relaxed text-fg-subtle'
                  : 'text-xs leading-relaxed text-fg-subtle'
              "
            >
              {{ t('settings.transformSmartHint') }}
            </span>
          </div>
          <div :class="isGlobalScope ? 'w-full sm:w-56 shrink-0' : 'w-full md:w-64'">
            <Select
              :model-value="smartPreset"
              @update:model-value="
                (val) => {
                  smartPreset = String(val ?? 'balanced');
                }
              "
            >
              <SelectTrigger :size="isGlobalScope ? 'default' : 'sm'" data-testid="smart-preset-select">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem
                  v-for="opt in smartPresetOptions"
                  :key="opt.value"
                  :disabled="opt.disabled"
                  :value="opt.value"
                >
                  {{ opt.label }}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>
        </div>

        <!-- 智能分流功能开关区（全局） -->
        <div v-if="isGlobalScope" class="grid grid-cols-1 gap-2.5 sm:grid-cols-3">
          <div class="setting-switch-card">
            <span class="truncate text-xs font-medium text-fg-muted">{{ t('settings.visualGroupByCountry') }}</span>
            <Switch
              :model-value="Boolean(customVisualRules.groupByCountry)"
              @update:model-value="patchCustomVisualRules({ groupByCountry: Boolean($event) })"
            />
          </div>
          <div class="setting-switch-card">
            <span class="truncate text-xs font-medium text-fg-muted">{{ t('settings.visualIncludeAutoSelect') }}</span>
            <Switch
              :model-value="Boolean(customVisualRules.includeAutoSelect)"
              @update:model-value="patchCustomVisualRules({ includeAutoSelect: Boolean($event) })"
            />
          </div>
          <div class="setting-switch-card relative">
            <div class="flex min-w-0 items-center gap-1">
              <span class="truncate text-xs font-medium text-fg-muted">{{
                t('settings.transformEnableRelayLabel')
              }}</span>
              <SettingHelpTip
                :content="t('settings.transformEnableRelayDesc')"
                :label="t('settings.transformEnableRelayDesc')"
                align="end"
                content-test-id="relay-info-tooltip"
                test-id="relay-info-trigger"
              />
            </div>
            <Switch
              :model-value="Boolean(model?.enableRelay)"
              data-testid="toggle-enable-relay"
              @update:model-value="patchModel({ enableRelay: Boolean($event) })"
            />
          </div>
        </div>
      </div>

      <!-- 3. 规则模板（内置本地渲染） -->
      <div v-else-if="activeMode === 'template'" class="space-y-2" data-testid="template-mode-panel">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <label class="block text-xs font-semibold text-fg">
            {{ isGlobalScope ? t('settings.transformTemplateConfig') : t('profileModal.templateLabel') }}
          </label>
          <div class="flex flex-wrap items-center gap-2">
            <button
              :aria-expanded="showTemplateVariables"
              class="inline-flex h-7 items-center gap-1.5 rounded-md border border-line bg-inset px-2.5 text-xs font-medium text-fg-muted transition-colors hover:bg-hover hover:text-fg"
              data-testid="open-template-variables"
              type="button"
              @click="showTemplateVariables = true"
            >
              <Braces class="h-3.5 w-3.5" />
              <span>{{ t('transformSelector.templateVariablesTitle') }}</span>
            </button>
            <button
              class="inline-flex h-7 items-center gap-1.5 rounded-md border border-line bg-inset px-2.5 text-xs font-medium text-fg-muted transition-colors hover:bg-hover hover:text-fg"
              data-testid="open-rule-templates-modal"
              type="button"
              @click="showRuleTemplateModal = true"
            >
              <SlidersHorizontal class="h-3 w-3" />
              <span>{{
                ruleTemplateCount > 0
                  ? t('settings.ruleTemplatesManageWithCount', { count: ruleTemplateCount })
                  : t('settings.ruleTemplatesManage')
              }}</span>
            </button>
          </div>
        </div>
        <TransformSelector
          :allowEmpty="false"
          :custom-placeholder="t('settings.transformRemotePlaceholder')"
          :helper-text="t('settings.transformTemplateUnifiedHint')"
          :hide-variables-button="true"
          :model-value="String(model?.templateConfig || '')"
          :placeholder="t('settings.transformPresetPlaceholder')"
          type="config"
          @update:model-value="patchModel({ templateConfig: String($event ?? '') })"
        />
      </div>

      <!-- 订阅组三态功能与节点参数覆写（顺序与全局设置一致：链式中转 -> UDP 转发 -> 跳过证书校验） -->
      <div
        v-if="!isGlobalScope"
        :class="showProfileRelayOverride ? 'sm:grid-cols-3' : 'sm:grid-cols-2'"
        class="grid grid-cols-1 gap-4"
        data-testid="profile-node-flags-override"
      >
        <div v-if="showProfileRelayOverride" class="space-y-1.5">
          <div class="relative flex min-h-5 max-w-full items-center gap-1">
            <label class="text-xs font-medium text-fg-muted">{{ t('settings.transformEnableRelayLabel') }}</label>
            <SettingHelpTip
              :content="t('settings.transformEnableRelayDesc')"
              :label="t('settings.transformEnableRelayDesc')"
              align="start"
              content-test-id="relay-info-tooltip"
              test-id="relay-info-trigger"
            />
          </div>
          <Select
            :model-value="encodeTriState(model?.enableRelay)"
            @update:model-value="patchModel({ enableRelay: decodeTriState($event) })"
          >
            <SelectTrigger data-testid="profile-override-relay" size="sm">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem v-for="opt in triStateOptions" :key="opt.value" :value="opt.value">
                {{ opt.label }}
              </SelectItem>
            </SelectContent>
          </Select>
          <div v-if="model?.enableRelay == null" class="flex items-center gap-1.5 text-xs text-fg-muted">
            <span class="h-1.5 w-1.5 rounded-full bg-fg-subtle"></span>
            <span>
              {{
                t('profileModal.currentGlobal', {
                  value: globalSettings?.enableRelay ? t('profileModal.on') : t('profileModal.off'),
                })
              }}
            </span>
          </div>
        </div>

        <div class="space-y-1.5">
          <label class="flex min-h-5 items-center text-xs font-medium text-fg-muted">{{
            t('settings.transformUdp')
          }}</label>
          <Select
            :model-value="encodeTriState(model?.enableUdp)"
            @update:model-value="patchModel({ enableUdp: decodeTriState($event) })"
          >
            <SelectTrigger data-testid="profile-override-udp" size="sm">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem v-for="opt in triStateOptions" :key="opt.value" :value="opt.value">
                {{ opt.label }}
              </SelectItem>
            </SelectContent>
          </Select>
          <div v-if="model?.enableUdp == null" class="flex items-center gap-1.5 text-xs text-fg-muted">
            <span class="h-1.5 w-1.5 rounded-full bg-fg-subtle"></span>
            <span>
              {{
                t('profileModal.currentGlobal', {
                  value: globalSettings?.enableUdp !== false ? t('profileModal.on') : t('profileModal.off'),
                })
              }}
            </span>
          </div>
        </div>

        <div class="space-y-1.5">
          <label class="flex min-h-5 items-center text-xs font-medium text-fg-muted">{{
            t('settings.transformSkipCert')
          }}</label>
          <Select
            :model-value="encodeTriState(model?.skipCertVerify)"
            @update:model-value="patchModel({ skipCertVerify: decodeTriState($event) })"
          >
            <SelectTrigger data-testid="profile-override-scv" size="sm">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem v-for="opt in triStateOptions" :key="opt.value" :value="opt.value">
                {{ opt.label }}
              </SelectItem>
            </SelectContent>
          </Select>
          <div v-if="model?.skipCertVerify == null" class="flex items-center gap-1.5 text-xs text-fg-muted">
            <span class="h-1.5 w-1.5 rounded-full bg-fg-subtle"></span>
            <span>
              {{
                t('profileModal.currentGlobal', {
                  value: globalSettings?.skipCertVerify ? t('profileModal.on') : t('profileModal.off'),
                })
              }}
            </span>
          </div>
        </div>
      </div>

      <!-- 可视化分类勾选与自定义规则 -->
      <div
        v-if="activeMode === 'smart'"
        :class="isGlobalScope ? 'bezel-section-raw' : 'border-t border-line pt-4'"
        data-testid="visual-customize-section"
      >
        <VisualTransformCard
          :custom-visual-rules="customVisualRules"
          :flush="isGlobalScope"
          :smart-preset="effectiveSmartPresetSetting"
          @update:custom-visual-rules="patchCustomVisualRules($event)"
        >
          <template v-if="!isGlobalScope" #rules-actions>
            <button
              class="inline-flex h-7 items-center gap-1.5 rounded-md border border-line bg-inset px-2.5 text-xs font-medium text-fg-muted transition-colors hover:bg-hover hover:text-fg"
              data-testid="sync-global-visual-rules"
              type="button"
              @click="syncVisualRulesFromGlobal"
            >
              <RotateCcw class="h-3 w-3" />
              <span>{{ t('profileModal.syncGlobalVisualRules') }}</span>
            </button>
          </template>
        </VisualTransformCard>
      </div>
    </div>

    <RuleTemplateModal
      v-if="showRuleTemplateModal"
      v-model:show="showRuleTemplateModal"
      @saved="handleRuleTemplatesSaved"
    />

    <TemplateVariablesModal v-model:show="showTemplateVariables" />
  </div>
</template>

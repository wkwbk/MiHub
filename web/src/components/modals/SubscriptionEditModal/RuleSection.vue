<script lang="ts" setup>
import { computed } from 'vue';
import type { SubscriptionItem } from '@/core/types.js';
import type { EditableSubscriptionForm } from '@/composables/useSubscriptionForms.js';
import type { StoreResourceItem } from '@/queries/useAppDataQueries.js';
import { ChevronRight, X } from '@lucide/vue';
import { Textarea } from '@/components/ui/textarea/index.js';
import CountryFlag from '@/components/shared/CountryFlag.vue';
import { countryCodeToFlagEmoji } from '@/utils/country-flag.js';
import { useI18n } from '@/i18n/index.js';

interface RuleTagOption {
  label: string;
  pattern: string;
  icon?: string;
  flagCode?: string;
  type?: string;
}

interface ExcludeRuleState {
  tagKey?: string;
  tag: string;
  tagClass: string;
  errors: Array<{ line: number; message: string }>;
  errorsText: string;
}

type EditableSub = EditableSubscriptionForm | StoreResourceItem | SubscriptionItem;

const { t } = useI18n();

const props = withDefaults(
  defineProps<{
    editingSubscription: EditableSub;
    isRuleExpanded?: boolean;
    isAdvancedMode?: boolean;
    ruleMode?: string;
    customKeyword?: string;
    selectedRules?: RuleTagOption[];
    keepRules?: RuleTagOption[];
    excludeRules?: RuleTagOption[];
    presetRegions?: RuleTagOption[];
    presetProtocols?: RuleTagOption[];
    presetKeywords?: RuleTagOption[];
    excludeRuleState: ExcludeRuleState;
    toggleTag: (tag: RuleTagOption, type: string) => void;
    isSelected: (pattern: string) => boolean;
    isOtherSelected?: (pattern: string) => boolean;
    addCustomKeyword: () => void;
    removeRule: (index: number, pool?: string | null) => void;
    removeKeepRule?: ((index: number) => void) | null;
    removeExcludeRule?: ((index: number) => void) | null;
    switchToAdvanced: () => void;
    switchToVisual: () => void;
  }>(),
  {
    isRuleExpanded: false,
    isAdvancedMode: false,
    ruleMode: 'exclude',
    customKeyword: '',
    selectedRules: () => [],
    keepRules: () => [],
    excludeRules: () => [],
    presetRegions: () => [],
    presetProtocols: () => [],
    presetKeywords: () => [],
    isOtherSelected: () => false,
    removeKeepRule: null,
    removeExcludeRule: null,
  },
);

const emit = defineEmits<{
  'toggle-expand': [];
  'update:ruleMode': [value: string];
  'update:customKeyword': [value: string];
  'update:editingSubscription': [value: EditableSub];
}>();

const updateExcludeText = (exclude: string) => {
  emit('update:editingSubscription', {
    ...props.editingSubscription,
    exclude,
  } as EditableSub);
};

const ruleModeModel = computed({
  get: () => props.ruleMode,
  set: (val: string) => emit('update:ruleMode', val),
});

const customKeywordModel = computed({
  get: () => props.customKeyword,
  set: (val: string) => emit('update:customKeyword', val),
});

const effectiveKeepRules = computed(() => {
  if (props.keepRules && props.keepRules.length > 0) return props.keepRules;
  if (props.ruleMode === 'keep') return props.selectedRules;
  return [];
});

const effectiveExcludeRules = computed(() => {
  if (props.excludeRules && props.excludeRules.length > 0) return props.excludeRules;
  if (props.ruleMode === 'exclude') return props.selectedRules;
  return [];
});

const handleRemoveKeep = (index: number) => {
  if (props.removeKeepRule) {
    props.removeKeepRule(index);
  } else {
    props.removeRule(index, 'keep');
  }
};

const handleRemoveExclude = (index: number) => {
  if (props.removeExcludeRule) {
    props.removeExcludeRule(index);
  } else {
    props.removeRule(index, 'exclude');
  }
};

const hasTagFlag = (tag: RuleTagOption): boolean => Boolean(countryCodeToFlagEmoji(tag.flagCode || tag.icon));
</script>

<template>
  <!-- 包含/排除节点 -->
  <div class="border border-line rounded-md overflow-hidden">
    <!-- 折叠头部 -->
    <div class="flex items-center justify-between px-4 py-3 bg-inset hover:bg-hover transition-colors">
      <button
        :aria-expanded="isRuleExpanded"
        aria-controls="sub-edit-rule-content"
        class="flex flex-1 items-center gap-2 text-left cursor-pointer"
        type="button"
        @click="emit('toggle-expand')"
      >
        <div class="flex items-center gap-2">
          <ChevronRight
            :class="{ 'rotate-90': isRuleExpanded }"
            class="w-4 h-4 text-fg-subtle transition-transform duration-200"
          />
          <span class="text-sm font-medium text-fg cursor-pointer">{{ t('subscriptions.includeExclude') }}</span>
          <span
            v-if="selectedRules.length > 0"
            class="px-1.5 py-0.5 text-xs font-mono font-medium rounded-md border border-line bg-surface text-fg-muted"
          >
            {{ selectedRules.length }}
          </span>
        </div>
      </button>
      <div class="flex shrink-0 items-center gap-2" @click.stop>
        <button
          v-if="!isAdvancedMode"
          class="whitespace-nowrap text-xs text-fg-muted hover:text-fg hover:underline"
          @click="switchToAdvanced"
        >
          {{ t('subscriptions.advancedMode') }}
        </button>
        <button
          v-else
          class="whitespace-nowrap text-xs text-fg-muted hover:text-fg hover:underline"
          @click="switchToVisual"
        >
          {{ t('subscriptions.visualMode') }}
        </button>
      </div>
    </div>

    <!-- 内容区域 -->
    <Transition name="collapse">
      <div v-show="isRuleExpanded" id="sub-edit-rule-content" class="px-4 py-3 border-t border-line bg-surface">
        <!-- 可视化模式 -->
        <div v-if="!isAdvancedMode" class="space-y-3">
          <!-- 模式选择（保留白名单 vs 剔除黑名单） -->
          <div class="flex gap-2">
            <button
              :aria-pressed="ruleModeModel === 'keep'"
              :class="[
                'flex-1 sm:flex-none whitespace-nowrap inline-flex items-center justify-center gap-1.5 px-3 py-1.5 text-xs sm:text-sm font-medium rounded-md border transition-all min-h-0! min-w-0! cursor-pointer',
                ruleModeModel === 'keep'
                  ? 'bg-active text-fg border-line-strong font-semibold'
                  : 'bg-transparent text-fg-subtle border-line hover:bg-hover',
              ]"
              type="button"
              @click="ruleModeModel = 'keep'"
            >
              <span class="h-1.5 w-1.5 shrink-0 rounded-full bg-emerald-500"></span>
              <span>{{ t('subscriptions.keepMode') }}</span>
              <span
                v-if="effectiveKeepRules.length > 0"
                class="shrink-0 px-1.5 py-0.2 rounded-md text-xs font-mono border border-current/20"
              >
                {{ effectiveKeepRules.length }}
              </span>
            </button>
            <button
              :aria-pressed="ruleModeModel === 'exclude'"
              :class="[
                'flex-1 sm:flex-none whitespace-nowrap inline-flex items-center justify-center gap-1.5 px-3 py-1.5 text-xs sm:text-sm font-medium rounded-md border transition-all min-h-0! min-w-0! cursor-pointer',
                ruleModeModel === 'exclude'
                  ? 'bg-active text-fg border-line-strong font-semibold'
                  : 'bg-transparent text-fg-subtle border-line hover:bg-hover',
              ]"
              type="button"
              @click="ruleModeModel = 'exclude'"
            >
              <span class="h-1.5 w-1.5 shrink-0 rounded-full bg-amber-500"></span>
              <span>{{ t('subscriptions.excludeMode') }}</span>
              <span
                v-if="effectiveExcludeRules.length > 0"
                class="shrink-0 px-1.5 py-0.2 rounded-md text-xs font-mono border border-current/20"
              >
                {{ effectiveExcludeRules.length }}
              </span>
            </button>
          </div>

          <!-- 地区标签 -->
          <div>
            <div class="text-xs text-fg-subtle mb-1.5">
              {{ t('subscriptions.region') }}
            </div>
            <div class="flex flex-wrap gap-1.5">
              <button
                v-for="tag in presetRegions"
                :key="tag.pattern"
                :aria-pressed="isSelected(tag.pattern)"
                :class="[
                  'inline-flex items-center gap-1.5 px-2.5 py-1 text-xs font-medium rounded-md border transition-all min-h-0! min-w-0! cursor-pointer',
                  isSelected(tag.pattern)
                    ? 'bg-active text-fg border-line-strong'
                    : isOtherSelected(tag.pattern)
                      ? 'bg-transparent text-fg-subtle border-dashed border-line-strong'
                      : 'bg-transparent text-fg-muted border-line hover:bg-hover',
                ]"
                type="button"
                @click="toggleTag(tag, 'region')"
              >
                <CountryFlag v-if="hasTagFlag(tag)" :code="tag.flagCode || tag.icon" decorative size="xs" />
                <span v-else-if="tag.icon">{{ tag.icon }}</span>
                <span>{{ tag.label }}</span>
              </button>
            </div>
          </div>

          <!-- 协议标签 -->
          <div>
            <div class="text-xs text-fg-subtle mb-1.5">
              {{ t('subscriptions.protocol') }}
            </div>
            <div class="flex flex-wrap gap-1.5">
              <button
                v-for="tag in presetProtocols"
                :key="tag.pattern"
                :aria-pressed="isSelected(tag.pattern)"
                :class="[
                  'px-2.5 py-1 text-xs font-mono font-medium rounded-md border transition-all min-h-0! min-w-0! cursor-pointer',
                  isSelected(tag.pattern)
                    ? 'bg-active text-fg border-line-strong'
                    : isOtherSelected(tag.pattern)
                      ? 'bg-transparent text-fg-subtle border-dashed border-line-strong'
                      : 'bg-transparent text-fg-muted border-line hover:bg-hover',
                ]"
                type="button"
                @click="toggleTag(tag, 'protocol')"
              >
                {{ tag.label }}
              </button>
            </div>
          </div>

          <!-- 关键词标签 -->
          <div>
            <div class="text-xs text-fg-subtle mb-1.5">
              {{ t('subscriptions.keyword') }}
            </div>
            <div class="flex flex-wrap gap-1.5">
              <button
                v-for="tag in presetKeywords"
                :key="tag.pattern"
                :aria-pressed="isSelected(tag.pattern)"
                :class="[
                  'px-2.5 py-1 text-xs font-medium rounded-md border transition-all min-h-0! min-w-0! cursor-pointer',
                  isSelected(tag.pattern)
                    ? 'bg-active text-fg border-line-strong'
                    : isOtherSelected(tag.pattern)
                      ? 'bg-transparent text-fg-subtle border-dashed border-line-strong'
                      : 'bg-transparent text-fg-muted border-line hover:bg-hover',
                ]"
                type="button"
                @click="toggleTag(tag, 'keyword')"
              >
                {{ tag.label }}
              </button>
            </div>
          </div>

          <!-- 自定义关键字输入 -->
          <div>
            <div class="text-xs text-fg-subtle mb-1.5">
              {{ t('subscriptions.customKeyword') }}
            </div>
            <div class="flex flex-col sm:flex-row gap-2">
              <input
                v-model="customKeywordModel"
                :aria-label="t('subscriptions.keywordPlaceholder')"
                :placeholder="t('subscriptions.keywordPlaceholder')"
                class="w-full sm:flex-1 min-w-0 px-3 py-1.5 text-sm bg-inset border border-line rounded-md focus-visible:outline-hidden focus:border-line-strong text-fg"
                type="text"
                @keyup.enter="addCustomKeyword"
              />
              <button
                class="w-full sm:w-auto shrink-0 whitespace-nowrap px-3 py-1.5 text-xs font-medium bg-accent text-accent-fg hover:opacity-90 rounded-md transition-colors min-h-0! min-w-0! cursor-pointer"
                type="button"
                @click="addCustomKeyword"
              >
                {{ t('subscriptions.addKeyword') }}
              </button>
            </div>
          </div>

          <!-- 已选规则展示：保留与剔除两组清晰列出 -->
          <div
            v-if="effectiveKeepRules.length > 0 || effectiveExcludeRules.length > 0"
            class="space-y-2 pt-2 border-t border-line"
          >
            <!-- 保留规则列表 -->
            <div v-if="effectiveKeepRules.length > 0">
              <div class="text-xs font-medium text-fg-muted mb-1 flex items-center gap-1.5">
                <span class="h-1.5 w-1.5 rounded-full bg-emerald-500"></span>
                {{ t('subscriptions.keepRulesTitle') }} (<span class="font-mono">{{ effectiveKeepRules.length }}</span
                >)
              </div>
              <div class="flex flex-wrap gap-1.5 p-2 bg-inset rounded-md border border-line">
                <span
                  v-for="(rule, index) in effectiveKeepRules"
                  :key="'keep-' + index"
                  class="inline-flex items-center gap-1 px-2 py-0.5 text-xs font-medium rounded-md border border-line bg-surface text-fg min-h-0! min-w-0!"
                >
                  <CountryFlag v-if="hasTagFlag(rule)" :code="rule.flagCode || rule.icon" decorative size="xs" />
                  <span v-else-if="rule.icon">{{ rule.icon }}</span>
                  <span>{{ rule.label }}</span>
                  <button
                    :aria-label="t('operators.removeRule')"
                    class="hover:text-red-500 text-fg-muted transition-colors cursor-pointer min-h-0! min-w-0!"
                    type="button"
                    @click="handleRemoveKeep(index)"
                  >
                    <X class="w-3.5 h-3.5" />
                  </button>
                </span>
              </div>
            </div>

            <!-- 剔除规则列表 -->
            <div v-if="effectiveExcludeRules.length > 0">
              <div class="text-xs font-medium text-fg-muted mb-1 flex items-center gap-1.5">
                <span class="h-1.5 w-1.5 rounded-full bg-amber-500"></span>
                {{ t('subscriptions.excludeRulesTitle') }} (<span class="font-mono">{{
                  effectiveExcludeRules.length
                }}</span
                >)
              </div>
              <div class="flex flex-wrap gap-1.5 p-2 bg-inset rounded-md border border-line">
                <span
                  v-for="(rule, index) in effectiveExcludeRules"
                  :key="'exclude-' + index"
                  class="inline-flex items-center gap-1 px-2 py-0.5 text-xs font-medium rounded-md border border-line bg-surface text-fg min-h-0! min-w-0!"
                >
                  <CountryFlag v-if="hasTagFlag(rule)" :code="rule.flagCode || rule.icon" decorative size="xs" />
                  <span v-else-if="rule.icon">{{ rule.icon }}</span>
                  <span>{{ rule.label }}</span>
                  <button
                    :aria-label="t('operators.removeRule')"
                    class="hover:text-red-500 text-fg-muted transition-colors cursor-pointer min-h-0! min-w-0!"
                    type="button"
                    @click="handleRemoveExclude(index)"
                  >
                    <X class="w-3.5 h-3.5" />
                  </button>
                </span>
              </div>
            </div>
          </div>

          <!-- 提示 -->
          <p class="text-xs text-fg-subtle">
            {{ ruleModeModel === 'keep' ? t('subscriptions.keepHint') : t('subscriptions.excludeHint') }}
          </p>
        </div>

        <!-- 高级模式（简化版文本编辑器） -->
        <div v-else>
          <div class="flex items-center gap-2 mb-2">
            <span class="text-xs px-2 py-0.5 rounded-md border border-line text-fg-muted font-mono">{{
              excludeRuleState.tag
            }}</span>
          </div>
          <Textarea
            id="sub-edit-exclude"
            :aria-describedby="excludeRuleState.errors.length ? 'sub-edit-exclude-error' : undefined"
            :aria-invalid="excludeRuleState.errors.length > 0 ? 'true' : 'false'"
            :class="[
              'px-3 py-2 sm:text-sm font-mono text-fg leading-6 resize-none',
              excludeRuleState.errors.length
                ? 'border-red-500 focus:border-red-500'
                : 'border-line focus:border-line-strong',
            ]"
            :model-value="editingSubscription.exclude ?? ''"
            :placeholder="t('subscriptions.excludePlaceholder')"
            rows="8"
            @update:model-value="updateExcludeText(String($event ?? ''))"
          />
          <div
            v-if="excludeRuleState.errors.length"
            id="sub-edit-exclude-error"
            class="mt-2 text-xs text-red-500"
            role="alert"
          >
            {{ t('subscriptions.ruleInvalid', { message: excludeRuleState.errorsText }) }}
          </div>
          <div class="mt-2 text-xs text-fg-subtle space-y-1">
            <p>
              {{ t('subscriptions.ruleLineHelp') }}
              <code class="font-mono">proto:</code>
            </p>
            <p>{{ t('subscriptions.ruleKeepHelp') }}</p>
          </div>
        </div>
      </div>
    </Transition>
  </div>
</template>

<style scoped>
.collapse-enter-active,
.collapse-leave-active {
  transition: all 0.2s ease;
  overflow: hidden;
}

.collapse-enter-from,
.collapse-leave-to {
  opacity: 0;
  max-height: 0;
}

.collapse-enter-to,
.collapse-leave-from {
  opacity: 1;
  max-height: 600px;
}
</style>

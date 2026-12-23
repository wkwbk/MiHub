<script lang="ts" setup>
import { computed, nextTick, reactive, ref, watch } from 'vue';
import type {
  CustomVisualRule,
  CustomVisualRulesConfig,
  NormalizedCustomVisualRules,
  SmartPreset,
} from '@/core/types.js';
import { ArrowDown, ArrowUp, Code2, GripVertical, Plus, Sliders, Trash2 } from '@lucide/vue';
import { Button } from '@/components/ui/button/index.js';
import { Input } from '@/components/ui/input/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Checkbox } from '@/components/ui/checkbox/index.js';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import { Textarea } from '@/components/ui/textarea/index.js';
import { useI18n } from '@/i18n/index.js';
import {
  normalizeCustomRule,
  normalizeCustomVisualRules,
  VISUAL_RULE_CATEGORIES,
} from '@/core/domain/visual-rules-catalog.js';

const { t, locale } = useI18n();

const props = withDefaults(
  defineProps<{
    smartPreset?: SmartPreset | string;
    customVisualRules?: Partial<CustomVisualRulesConfig> | null;
    flush?: boolean;
  }>(),
  {
    smartPreset: 'balanced',
    customVisualRules: null,
    flush: false,
  },
);

const emit = defineEmits<{
  'update:customVisualRules': [value: CustomVisualRulesConfig];
}>();

const rootRef = ref<HTMLElement | null>(null);

const bt = computed<NormalizedCustomVisualRules>(() =>
  normalizeCustomVisualRules(props.customVisualRules, {
    smartPreset: props.smartPreset,
    allowEmptyName: true,
  }),
);

function updateBt(patch: Partial<CustomVisualRulesConfig>): void {
  emit('update:customVisualRules', {
    selectedRules: [...bt.value.selectedRules],
    customRules: [...bt.value.customRules],
    groupByCountry: bt.value.groupByCountry,
    includeAutoSelect: bt.value.includeAutoSelect,
    ...patch,
  });
}

const isZh = computed(() => String(locale?.value || 'zh-CN').startsWith('zh'));

// --- 1. 规则选择 ---
function isRuleSelected(ruleId: string) {
  return Array.isArray(bt.value.selectedRules) && bt.value.selectedRules.includes(ruleId);
}

function toggleRule(ruleId: string) {
  const current: string[] = Array.isArray(bt.value.selectedRules) ? [...bt.value.selectedRules] : [];
  const idx = current.indexOf(ruleId);
  if (idx >= 0) {
    current.splice(idx, 1);
  } else {
    current.push(ruleId);
  }
  updateBt({
    selectedRules: current,
  });
}

function getCategoryLabel(cat: { labelZh: string; labelEn: string }) {
  return isZh.value ? cat.labelZh : cat.labelEn;
}

// --- 2. 自定义规则 ---
const customRuleMode = ref('form'); // 'form' | 'json'
const customRuleJsonText = ref('');
const customRuleJsonError = ref('');
const listInputDrafts = reactive<Record<string, string>>({});
const draggingRuleIndex = ref<number | null>(null);
const dragOverRuleIndex = ref<number | null>(null);

type ListFieldKey = 'domainSuffix' | 'domainKeyword' | 'ipCidr' | 'srcIpCidr' | 'ruleSet';

function draftKey(index: number, key: ListFieldKey): string {
  return `${index}:${key}`;
}

function clearAllListDrafts(): void {
  for (const k of Object.keys(listInputDrafts)) {
    delete listInputDrafts[k];
  }
}

const actionOptions = computed(() => [
  { value: 'proxy', label: t('settings.visualActionProxy') },
  { value: 'direct', label: t('settings.visualActionDirect') },
  { value: 'reject', label: t('settings.visualActionReject') },
]);

function syncJsonFromCustomRules() {
  customRuleJsonText.value = JSON.stringify(bt.value.customRules || [], null, 2);
  customRuleJsonError.value = '';
}

watch(customRuleMode, (mode) => {
  clearAllListDrafts();
  if (mode === 'json') {
    syncJsonFromCustomRules();
  }
});

async function addCustomRule() {
  customRuleMode.value = 'form';
  clearAllListDrafts();
  const nextRules: CustomVisualRule[] = [
    ...(bt.value.customRules || []),
    {
      name: '',
      action: 'proxy',
      domainSuffix: [],
      domainKeyword: [],
      ipCidr: [],
      srcIpCidr: [],
      ruleSet: [],
    },
  ];
  updateBt({ customRules: nextRules });

  await nextTick();
  const nameInputs = rootRef.value?.querySelectorAll<HTMLInputElement>('[data-testid="custom-rule-name-input"]');
  const lastInput = nameInputs && nameInputs.length > 0 ? nameInputs[nameInputs.length - 1] : null;
  if (lastInput) {
    lastInput.focus();
    lastInput.scrollIntoView?.({ behavior: 'smooth', block: 'nearest' });
  }
}

function removeCustomRule(index: number) {
  clearAllListDrafts();
  updateBt({
    customRules: (bt.value.customRules || []).filter((_, idx) => idx !== index),
  });
}

function moveCustomRule(fromIndex: number, toIndex: number) {
  const list = [...(bt.value.customRules || [])];
  if (fromIndex < 0 || fromIndex >= list.length || toIndex < 0 || toIndex >= list.length || fromIndex === toIndex) {
    return;
  }
  clearAllListDrafts();
  const [moved] = list.splice(fromIndex, 1);
  list.splice(toIndex, 0, moved);
  updateBt({ customRules: list });
}

function handleRuleDragStart(index: number, event: DragEvent) {
  draggingRuleIndex.value = index;
  dragOverRuleIndex.value = index;
  if (event.dataTransfer) {
    event.dataTransfer.effectAllowed = 'move';
    event.dataTransfer.setData('text/plain', String(index));
  }
}

function handleRuleDragOver(index: number, event: DragEvent) {
  event.preventDefault();
  if (event.dataTransfer) {
    event.dataTransfer.dropEffect = 'move';
  }
  dragOverRuleIndex.value = index;
}

function handleRuleDrop(targetIndex: number, event: DragEvent) {
  event.preventDefault();
  let fromIndex = draggingRuleIndex.value;
  if (fromIndex === null && event.dataTransfer) {
    const raw = event.dataTransfer.getData('text/plain');
    const parsed = Number.parseInt(raw, 10);
    if (!Number.isNaN(parsed)) fromIndex = parsed;
  }
  if (fromIndex !== null && fromIndex !== targetIndex) {
    moveCustomRule(fromIndex, targetIndex);
  }
  draggingRuleIndex.value = null;
  dragOverRuleIndex.value = null;
}

function handleRuleDragEnd() {
  draggingRuleIndex.value = null;
  dragOverRuleIndex.value = null;
}

function updateCustomRule(index: number, patch: Partial<CustomVisualRule>) {
  const nextRules = (bt.value.customRules || []).map((rule, idx) => (idx === index ? { ...rule, ...patch } : rule));
  updateBt({ customRules: nextRules });
}

function formatListField(list: unknown) {
  return Array.isArray(list) ? list.join(', ') : '';
}

function getListFieldValue(index: number, key: ListFieldKey, list: unknown): string {
  const k = draftKey(index, key);
  return k in listInputDrafts ? listInputDrafts[k] : formatListField(list);
}

function updateListField(index: number, key: ListFieldKey, rawValue: string) {
  listInputDrafts[draftKey(index, key)] = rawValue;
  const nextList = String(rawValue || '')
    .split(/[\n,]+/)
    .map((s) => s.trim())
    .filter(Boolean);
  updateCustomRule(index, { [key]: nextList } as Partial<CustomVisualRule>);
}

function clearListFieldDraft(index: number, key: ListFieldKey) {
  delete listInputDrafts[draftKey(index, key)];
}

function handleCustomRuleJsonInput(event: Event) {
  const raw = (event.target as HTMLTextAreaElement).value;
  customRuleJsonText.value = raw;
  if (!raw.trim()) {
    updateBt({ customRules: [] });
    customRuleJsonError.value = '';
    return;
  }
  try {
    const parsed = JSON.parse(raw);
    if (!Array.isArray(parsed)) {
      customRuleJsonError.value = t('settings.visualCustomRulesJsonArrayError');
      return;
    }
    const normalized = parsed
      .map((item) => normalizeCustomRule(item, { allowEmptyName: true }))
      .filter((item): item is CustomVisualRule => Boolean(item));
    updateBt({ customRules: normalized });
    customRuleJsonError.value = '';
  } catch {
    customRuleJsonError.value = t('settings.visualCustomRulesJsonInvalid');
  }
}
</script>

<template>
  <!-- 可视化规则勾选 + 自定义规则 -->
  <div ref="rootRef" :class="flush ? 'bezel-sections' : 'space-y-5'" data-testid="visual-rules-editor">
    <!-- 规则勾选网格 -->
    <div class="space-y-3">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h4 class="text-xs font-semibold text-fg">{{ t('settings.visualRulesTitle') }}</h4>
          <p class="mt-0.5 text-xs text-fg-muted">{{ t('settings.visualRulesGridHint') }}</p>
        </div>
        <div v-if="$slots['rules-actions']" class="shrink-0">
          <slot name="rules-actions" />
        </div>
      </div>

      <div class="grid grid-cols-2 gap-2 lg:grid-cols-3">
        <label
          v-for="cat in VISUAL_RULE_CATEGORIES"
          :key="cat.id"
          :class="
            isRuleSelected(cat.id)
              ? 'border-accent/60 bg-accent/10 text-fg'
              : 'border-line bg-inset text-fg-muted hover:border-line-strong hover:text-fg'
          "
          class="flex min-h-10 cursor-pointer items-center gap-2 rounded-md border px-2.5 py-2 text-xs font-medium transition-colors select-none"
        >
          <Checkbox :model-value="isRuleSelected(cat.id)" @update:model-value="toggleRule(cat.id)" />
          <span class="text-sm leading-none">{{ cat.emoji }}</span>
          <span class="truncate">{{ getCategoryLabel(cat) }}</span>
        </label>
      </div>
    </div>

    <!-- 自定义规则 -->
    <div :class="flush ? 'bezel-section-raw bezel-sections' : 'border-t border-line pt-5 space-y-3'">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h4 class="text-xs font-semibold text-fg">{{ t('settings.visualCustomRulesTitle') }}</h4>
          <p class="mt-0.5 text-xs text-fg-muted">{{ t('settings.visualCustomRulesDesc') }}</p>
        </div>
        <Tabs
          :model-value="customRuleMode"
          class="shrink-0"
          @update:model-value="(val) => (customRuleMode = val === 'json' ? 'json' : 'form')"
        >
          <TabsList data-testid="visual-custom-rules-mode-tabs">
            <TabsTrigger data-testid="visual-custom-rules-mode-form" value="form">
              <Sliders class="h-3.5 w-3.5 shrink-0" />
              <span>{{ t('settings.visualModeForm') }}</span>
            </TabsTrigger>
            <TabsTrigger data-testid="visual-custom-rules-mode-json" value="json">
              <Code2 class="h-3.5 w-3.5 shrink-0" />
              <span>{{ t('settings.visualModeJson') }}</span>
            </TabsTrigger>
          </TabsList>
        </Tabs>
      </div>

      <div v-if="customRuleMode === 'form'" :class="flush ? 'bezel-section-raw bezel-sections' : 'space-y-3'">
        <div
          v-if="!bt.customRules || bt.customRules.length === 0"
          :class="
            flush
              ? 'flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between'
              : 'flex flex-col gap-3 rounded-md border border-dashed border-line bg-inset p-4 sm:flex-row sm:items-center sm:justify-between'
          "
        >
          <p class="text-xs text-fg-muted">{{ t('settings.visualCustomRulesEmpty') }}</p>
          <button
            class="inline-flex min-h-9 w-full shrink-0 items-center justify-center gap-1.5 rounded-md bg-accent px-3 py-1.5 text-xs font-semibold text-accent-fg transition-opacity hover:opacity-90 sm:w-auto"
            data-testid="add-custom-rule-btn"
            type="button"
            @click="addCustomRule"
          >
            <Plus class="h-3.5 w-3.5" />
            {{ t('settings.visualAddCustomRule') }}
          </button>
        </div>

        <template v-else>
          <div
            v-for="(rule, index) in bt.customRules"
            :key="index"
            :class="[
              flush
                ? [
                    dragOverRuleIndex === index && draggingRuleIndex !== index
                      ? 'bg-accent/5 ring-1 ring-inset ring-accent/40'
                      : '',
                    draggingRuleIndex === index ? 'opacity-65' : '',
                  ]
                : [
                    'rounded-md border bg-inset/40 p-3.5 sm:p-4',
                    dragOverRuleIndex === index && draggingRuleIndex !== index
                      ? 'border-accent ring-1 ring-accent/40'
                      : 'border-line',
                    draggingRuleIndex === index ? 'opacity-65' : '',
                  ],
            ]"
            class="space-y-3 transition-colors"
            data-testid="custom-rule-card"
            draggable="true"
            @dragend="handleRuleDragEnd"
            @dragover="handleRuleDragOver(index, $event)"
            @dragstart="handleRuleDragStart(index, $event)"
            @drop="handleRuleDrop(index, $event)"
          >
            <div
              :class="
                flush
                  ? 'flex items-center justify-between gap-2'
                  : 'flex items-center justify-between gap-2 border-b border-line-subtle pb-2'
              "
            >
              <div class="flex items-center gap-1.5">
                <span
                  :title="t('settings.visualDragRule')"
                  class="inline-flex h-6 w-5 items-center justify-center rounded-sm text-fg-subtle hover:text-fg cursor-grab active:cursor-grabbing"
                  data-testid="custom-rule-drag-handle"
                >
                  <GripVertical class="h-3.5 w-3.5" />
                </span>
                <span class="font-mono text-xs font-semibold text-fg-muted">#{{ index + 1 }}</span>
              </div>
              <div class="flex items-center gap-1">
                <button
                  :aria-label="t('settings.visualMoveUp')"
                  :disabled="index === 0"
                  :title="t('settings.visualMoveUp')"
                  class="inline-flex h-7 w-7 items-center justify-center rounded-md border border-line text-fg-muted hover:text-fg hover:border-line-strong disabled:opacity-40"
                  data-testid="move-custom-rule-up"
                  type="button"
                  @click="moveCustomRule(index, index - 1)"
                >
                  <ArrowUp class="h-3.5 w-3.5" />
                </button>
                <button
                  :aria-label="t('settings.visualMoveDown')"
                  :disabled="index === bt.customRules.length - 1"
                  :title="t('settings.visualMoveDown')"
                  class="inline-flex h-7 w-7 items-center justify-center rounded-md border border-line text-fg-muted hover:text-fg hover:border-line-strong disabled:opacity-40"
                  data-testid="move-custom-rule-down"
                  type="button"
                  @click="moveCustomRule(index, index + 1)"
                >
                  <ArrowDown class="h-3.5 w-3.5" />
                </button>
                <Button
                  :aria-label="t('actions.delete')"
                  class="px-2.5"
                  data-testid="remove-custom-rule-btn"
                  size="xs"
                  type="button"
                  variant="destructive"
                  @click="removeCustomRule(index)"
                >
                  <Trash2 class="h-3.5 w-3.5" />
                  <span>{{ t('actions.delete') }}</span>
                </Button>
              </div>
            </div>

            <div class="grid grid-cols-1 gap-3 sm:grid-cols-12 sm:items-start">
              <div class="sm:col-span-7">
                <label class="mb-1 block text-xs font-medium text-fg-muted">
                  {{ t('settings.visualCustomRuleName') }}
                </label>
                <Input
                  :model-value="rule.name"
                  :placeholder="t('settings.visualCustomRuleNamePlaceholder')"
                  class="text-sm sm:text-xs"
                  data-testid="custom-rule-name-input"
                  type="text"
                  @update:model-value="updateCustomRule(index, { name: String($event ?? '') })"
                />
                <p
                  v-if="!String(rule.name || '').trim()"
                  class="mt-1 text-xs text-amber-500"
                  data-testid="custom-rule-name-hint"
                >
                  {{ t('settings.visualCustomRuleNameRequiredHint') }}
                </p>
              </div>
              <div class="sm:col-span-5">
                <label class="mb-1 block text-xs font-medium text-fg-muted">
                  {{ t('settings.visualCustomRuleAction') }}
                </label>
                <Select
                  :model-value="rule.action"
                  @update:model-value="
                    updateCustomRule(index, { action: String($event) as CustomVisualRule['action'] })
                  "
                >
                  <SelectTrigger size="sm">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem v-for="opt in actionOptions" :key="opt.value" :value="opt.value">
                      {{ opt.label }}
                    </SelectItem>
                  </SelectContent>
                </Select>
              </div>
            </div>

            <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div>
                <label class="mb-1 block text-xs font-medium text-fg-muted">
                  {{ t('settings.visualDomainSuffix') }}
                </label>
                <Input
                  :model-value="getListFieldValue(index, 'domainSuffix', rule.domainSuffix)"
                  class="font-mono text-sm sm:text-xs"
                  data-testid="custom-rule-domain-suffix-input"
                  placeholder="example.com, internal.local"
                  type="text"
                  @blur="clearListFieldDraft(index, 'domainSuffix')"
                  @update:model-value="updateListField(index, 'domainSuffix', String($event ?? ''))"
                />
              </div>
              <div>
                <label class="mb-1 block text-xs font-medium text-fg-muted">
                  {{ t('settings.visualDomainKeyword') }}
                </label>
                <Input
                  :model-value="getListFieldValue(index, 'domainKeyword', rule.domainKeyword)"
                  class="font-mono text-sm sm:text-xs"
                  placeholder="openai, company"
                  type="text"
                  @blur="clearListFieldDraft(index, 'domainKeyword')"
                  @update:model-value="updateListField(index, 'domainKeyword', String($event ?? ''))"
                />
              </div>
              <div>
                <label class="mb-1 block text-xs font-medium text-fg-muted">
                  {{ t('settings.visualIpCidr') }}
                </label>
                <Input
                  :model-value="getListFieldValue(index, 'ipCidr', rule.ipCidr)"
                  class="font-mono text-sm sm:text-xs"
                  placeholder="10.0.0.0/8, 192.168.1.0/24"
                  type="text"
                  @blur="clearListFieldDraft(index, 'ipCidr')"
                  @update:model-value="updateListField(index, 'ipCidr', String($event ?? ''))"
                />
              </div>
              <div>
                <label class="mb-1 block text-xs font-medium text-fg-muted">
                  {{ t('settings.visualSrcIpCidr') }}
                </label>
                <Input
                  :model-value="getListFieldValue(index, 'srcIpCidr', rule.srcIpCidr)"
                  class="font-mono text-sm sm:text-xs"
                  placeholder="192.168.1.100/32"
                  type="text"
                  @blur="clearListFieldDraft(index, 'srcIpCidr')"
                  @update:model-value="updateListField(index, 'srcIpCidr', String($event ?? ''))"
                />
              </div>
              <div class="sm:col-span-2">
                <label class="mb-1 block text-xs font-medium text-fg-muted">
                  {{ t('settings.visualRuleSet') }}
                </label>
                <Input
                  :model-value="getListFieldValue(index, 'ruleSet', rule.ruleSet)"
                  class="font-mono text-sm sm:text-xs"
                  data-testid="custom-rule-ruleset-input"
                  placeholder="openai, netflix, google"
                  type="text"
                  @blur="clearListFieldDraft(index, 'ruleSet')"
                  @update:model-value="updateListField(index, 'ruleSet', String($event ?? ''))"
                />
              </div>
            </div>
          </div>

          <div>
            <Button
              class="min-h-9 w-full sm:w-auto"
              data-testid="add-custom-rule-btn"
              size="sm"
              type="button"
              variant="secondary"
              @click="addCustomRule"
            >
              <Plus class="h-3.5 w-3.5" />
              {{ t('settings.visualAddCustomRule') }}
            </Button>
          </div>
        </template>
      </div>

      <div v-else class="space-y-2">
        <Textarea
          :model-value="customRuleJsonText"
          :placeholder="t('settings.visualCustomRulesJsonPlaceholder')"
          class="min-h-35 p-3 font-mono text-sm sm:text-xs"
          @input="handleCustomRuleJsonInput"
        />
        <p v-if="customRuleJsonError" class="text-xs text-status-danger">
          {{ customRuleJsonError }}
        </p>
      </div>
    </div>
  </div>
</template>

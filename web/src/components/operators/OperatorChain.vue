<script lang="ts" setup>
import type { Component } from 'vue';
import { computed, ref } from 'vue';
import { createReusableTemplate } from '@vueuse/core';
import type { OperatorRule } from '@/core/types.js';
import {
  ArrowUpDown,
  ChevronDown,
  ChevronUp,
  Copy,
  Eye,
  Filter,
  Globe,
  PauseCircle,
  PenLine,
  PlayCircle,
  Plus,
  Sliders,
  Sparkles,
  X,
} from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import FilterEditor from '@/components/operators/components/FilterEditor.vue';
import RenameEditor from '@/components/operators/components/RenameEditor.vue';
import SortEditor from '@/components/operators/components/SortEditor.vue';
import DedupEditor from '@/components/operators/components/DedupEditor.vue';
import SetPropertyEditor from '@/components/operators/components/SetPropertyEditor.vue';
import ResolveDomainEditor from '@/components/operators/components/ResolveDomainEditor.vue';
import { OPERATOR_PRESETS, type OperatorPreset } from '@/components/operators/presets.js';
import { formatOperatorSummary, summarizeOperatorTokens } from '@/components/operators/summary.js';
import { Button } from '@/components/ui/button/index.js';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover/index.js';
import { SegmentedControl } from '@/components/ui/segmented-control/index.js';

const props = withDefaults(
  defineProps<{
    modelValue?: OperatorRule[];
    showPreview?: boolean;
    title?: string;
    description?: string;
    flush?: boolean;
  }>(),
  {
    modelValue: () => [],
    showPreview: false,
    title: '',
    description: '',
    flush: false,
  },
);

const emit = defineEmits<{
  'update:modelValue': [value: OperatorRule[]];
  preview: [];
}>();
const { t, locale } = useI18n();

const expandedIndex = ref<number | null>(props.modelValue.length > 0 ? props.modelValue.length - 1 : null);
const showPresetMenu = ref(false);
const presetMode = ref<'append' | 'replace'>('append');
const hasHeaderMeta = computed(() => Boolean(props.title || props.description));
const operatorSummaries = computed(() =>
  props.modelValue.map((op) => {
    const tokens = summarizeOperatorTokens(op, t, locale.value);
    return {
      tokens,
      title: formatOperatorSummary(tokens, t),
    };
  }),
);
const [DefineChainActions, ReuseChainActions] = createReusableTemplate();

const toggleExpand = (index: number) => {
  expandedIndex.value = expandedIndex.value === index ? null : index;
};

const addOperator = (type: OperatorRule['type']) => {
  const newOp: OperatorRule = {
    id: Math.random().toString(36).substring(2, 11),
    type,
    enabled: true,
    params: getInitialParams(type),
  };
  const newList = [...props.modelValue, newOp];
  emit('update:modelValue', newList);
  expandedIndex.value = newList.length - 1;
};

const applyPreset = (preset: OperatorPreset, mode: 'append' | 'replace') => {
  const built = preset.build();
  const next = mode === 'replace' ? built : [...props.modelValue, ...built];
  emit('update:modelValue', next);
  expandedIndex.value = mode === 'replace' ? (next.length > 0 ? 0 : null) : next.length > 0 ? next.length - 1 : null;
  showPresetMenu.value = false;
};

const getInitialParams = (type: OperatorRule['type']): OperatorRule['params'] => {
  switch (type) {
    case 'filter':
      return {
        useless: { enabled: false },
        include: { enabled: false, rules: [] },
        exclude: { enabled: false, rules: [] },
        protocols: { enabled: false, values: [] },
        regions: { enabled: false, values: [] },
      };
    case 'rename':
      return {
        regex: { enabled: false, rules: [] },
        template: { enabled: false, template: '' },
      };
    case 'sort':
      return {
        keys: [
          {
            key: 'region',
            order: 'asc',
            customOrder: ['香港', '台湾', '日本', '新加坡', '美国', '韩国', '英国', '德国', '法国', '加拿大'],
          },
        ],
      };
    case 'dedup':
      return { mode: 'serverPort', includeProtocol: true, prefer: { protocolOrder: [] } };
    case 'set-property':
      return {
        udp: 'keep',
        tfo: 'keep',
        skipCertVerify: 'keep',
        dialerProxy: '',
        clearDialerProxy: false,
        interfaceName: '',
        ipVersion: '',
        match: { enabled: false, pattern: '', protocols: [], regions: [] },
      };
    case 'resolve-domain':
      return {
        provider: 'auto',
        ipType: 'IPv4',
        removeUnresolved: false,
      };
    default:
      return {};
  }
};

const removeOperator = (index: number) => {
  const newList = [...props.modelValue];
  newList.splice(index, 1);
  emit('update:modelValue', newList);
  if (expandedIndex.value === index) expandedIndex.value = null;
  else if (expandedIndex.value !== null && expandedIndex.value > index) expandedIndex.value -= 1;
};

const moveOperator = (event: MouseEvent, index: number, direction: number) => {
  event.stopPropagation();
  const newList = [...props.modelValue];
  const newIndex = index + direction;
  if (newIndex < 0 || newIndex >= newList.length) return;
  [newList[index], newList[newIndex]] = [newList[newIndex], newList[index]];
  emit('update:modelValue', newList);
  if (expandedIndex.value === index) expandedIndex.value = newIndex;
  else if (expandedIndex.value === newIndex) expandedIndex.value = index;
};

const isOperatorEnabled = (op: OperatorRule | undefined) => op?.enabled !== false;

const toggleOperator = (event: MouseEvent, index: number) => {
  event.stopPropagation();
  const newList = [...props.modelValue];
  newList[index] = { ...newList[index], enabled: !isOperatorEnabled(newList[index]) };
  emit('update:modelValue', newList);
};

const operatorLabelKeyMap: Record<OperatorRule['type'], string> = {
  filter: 'operators.filter',
  rename: 'operators.rename',
  sort: 'operators.sort',
  dedup: 'operators.dedup',
  'set-property': 'operators.setProperty',
  'resolve-domain': 'operators.resolveDomain',
};
const operatorShortLabelKeyMap: Record<OperatorRule['type'], string> = {
  filter: 'operators.shortFilter',
  rename: 'operators.shortRename',
  sort: 'operators.shortSort',
  dedup: 'operators.shortDedup',
  'set-property': 'operators.shortSetProperty',
  'resolve-domain': 'operators.shortResolveDomain',
};
const operatorLabel = (type: OperatorRule['type']) => t(operatorLabelKeyMap[type] || `operators.${type}`);
const operatorTypes: Array<OperatorRule['type']> = [
  'filter',
  'rename',
  'sort',
  'dedup',
  'set-property',
  'resolve-domain',
];

const OPERATOR_ICONS: Record<OperatorRule['type'], Component> = {
  filter: Filter,
  rename: PenLine,
  sort: ArrowUpDown,
  dedup: Copy,
  'set-property': Sliders,
  'resolve-domain': Globe,
};

const getOperatorIcon = (type: OperatorRule['type']) => OPERATOR_ICONS[type] || Filter;

const updateOperatorParams = (index: number, params: object) => {
  const newList = [...props.modelValue];
  newList[index] = { ...newList[index], params: params as OperatorRule['params'] };
  emit('update:modelValue', newList);
};
</script>

<template>
  <DefineChainActions>
    <div v-if="modelValue.length > 0 || showPreview" class="flex items-center gap-1.5 shrink-0">
      <Popover v-if="modelValue.length > 0" v-model:open="showPresetMenu" modal>
        <PopoverTrigger as-child>
          <Button data-testid="operator-presets-btn" size="xs" type="button" variant="outline">
            <Sparkles class="h-3.5 w-3.5" />
            {{ t('operators.applyPreset') }}
          </Button>
        </PopoverTrigger>
        <PopoverContent align="end" class="w-64 p-1.5 space-y-1" data-testid="operator-presets-menu">
          <SegmentedControl
            :model-value="presetMode"
            :options="[
              { value: 'append', label: t('operators.presetAppend'), testId: 'preset-mode-append' },
              { value: 'replace', label: t('operators.presetReplace'), testId: 'preset-mode-replace' },
            ]"
            full-width
            item-class="px-2"
            size="sm"
            @update:model-value="(val) => (presetMode = val as 'append' | 'replace')"
          />

          <div class="space-y-0.5">
            <button
              v-for="preset in OPERATOR_PRESETS"
              :key="preset.id"
              :data-testid="`preset-apply-${preset.id}`"
              :title="t(preset.descKey)"
              class="w-full rounded-md px-2.5 py-1.5 text-left text-xs text-fg hover:bg-hover transition-colors cursor-pointer"
              type="button"
              @click="applyPreset(preset, presetMode)"
            >
              {{ t(preset.labelKey) }}
            </button>
          </div>
        </PopoverContent>
      </Popover>

      <Button
        v-if="showPreview"
        data-testid="operator-diff-preview-btn"
        size="xs"
        type="button"
        variant="outline"
        @click="emit('preview')"
      >
        <Eye class="h-3.5 w-3.5" />
        {{ t('operators.diffPreview') }}
      </Button>
    </div>
  </DefineChainActions>

  <div :class="flush ? 'bezel-section-raw' : 'space-y-2.5'">
    <div
      v-if="hasHeaderMeta"
      :class="
        flush
          ? 'flex flex-wrap items-center justify-between gap-2 px-3.5 sm:px-4 py-2.5 border-b border-line-subtle'
          : 'flex flex-wrap items-center justify-between gap-2'
      "
    >
      <div class="flex items-center gap-2 min-w-0">
        <h3 v-if="title" class="text-xs font-semibold uppercase tracking-wider text-fg shrink-0">
          {{ title }}
        </h3>
        <span v-if="description" class="truncate text-xs text-fg-subtle">{{ description }}</span>
      </div>

      <ReuseChainActions />
    </div>

    <div :class="flush ? 'overflow-hidden' : 'rounded-lg border border-line bg-card-well/35 overflow-hidden'">
      <div v-if="modelValue.length === 0" :class="flush ? 'px-3.5 sm:px-4 py-3.5 space-y-2' : 'px-3.5 py-3 space-y-2'">
        <p class="text-xs text-fg-subtle">{{ t('operators.emptyCompactHint') }}</p>
        <div class="flex flex-wrap gap-1.5">
          <button
            v-for="preset in OPERATOR_PRESETS"
            :key="preset.id"
            :data-testid="`empty-preset-${preset.id}`"
            :title="t(preset.descKey)"
            class="inline-flex items-center h-7 rounded-md border border-[var(--card-inner-border)] bg-card-inner px-2.5 text-xs text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors cursor-pointer"
            type="button"
            @click="applyPreset(preset, 'replace')"
          >
            {{ t(preset.labelKey) }}
          </button>
        </div>
      </div>

      <div v-else :class="flush ? 'divide-y divide-line-subtle' : 'divide-y divide-line'">
        <div
          v-for="(op, index) in modelValue"
          :key="op.id || index"
          :class="!isOperatorEnabled(op) && 'bg-inset/20'"
        >
          <div
            :class="flush ? 'px-3.5 sm:px-4 py-2.5' : 'px-3 py-2'"
            class="flex items-center justify-between gap-2 cursor-pointer select-none hover:bg-hover transition-colors"
            data-testid="operator-card-header"
            @click="toggleExpand(index)"
          >
            <div class="flex items-center gap-2 min-w-0 flex-1">
              <span class="w-4 shrink-0 text-center font-mono text-xs text-fg-subtle">{{ index + 1 }}</span>
              <component :is="getOperatorIcon(op.type)" class="h-3.5 w-3.5 shrink-0 text-fg-muted" />
              <span
                :class="isOperatorEnabled(op) ? 'text-fg' : 'text-fg-subtle line-through'"
                class="min-w-16 text-xs font-medium shrink-0"
              >
                {{ operatorLabel(op.type) }}
              </span>
              <div
                :class="expandedIndex === index && 'opacity-60'"
                :title="operatorSummaries[index].title"
                class="flex items-center gap-2 min-w-0 overflow-hidden text-xs text-fg-subtle transition-opacity"
                data-testid="operator-card-summary"
              >
                <template v-if="operatorSummaries[index].tokens.length > 0">
                  <template v-for="(tok, tokIdx) in operatorSummaries[index].tokens" :key="tokIdx">
                    <span v-if="tokIdx > 0" aria-hidden="true" class="shrink-0 text-fg-muted/80">•</span>
                    <span class="truncate">
                      <span v-if="tok.prefix">{{ tok.prefix }}: </span>
                      <span :class="tok.mono && 'font-mono text-[11px]'">{{ tok.text }}</span>
                    </span>
                  </template>
                </template>
                <span v-else class="truncate">
                  {{ t('operators.summaryEmpty') }}
                </span>
              </div>
            </div>

            <div class="flex items-center gap-0.5 shrink-0">
              <button
                :aria-label="t('actions.moveUp')"
                :disabled="index === 0"
                class="inline-flex h-6 w-6 items-center justify-center rounded-md text-fg-subtle hover:bg-active hover:text-fg transition-colors cursor-pointer disabled:opacity-25 disabled:cursor-not-allowed disabled:hover:bg-transparent"
                type="button"
                @click="(e) => moveOperator(e, index, -1)"
              >
                <ChevronUp class="h-3.5 w-3.5" />
              </button>
              <button
                :aria-label="t('actions.moveDown')"
                :disabled="index === modelValue.length - 1"
                class="inline-flex h-6 w-6 items-center justify-center rounded-md text-fg-subtle hover:bg-active hover:text-fg transition-colors cursor-pointer disabled:opacity-25 disabled:cursor-not-allowed disabled:hover:bg-transparent"
                type="button"
                @click="(e) => moveOperator(e, index, 1)"
              >
                <ChevronDown class="h-3.5 w-3.5" />
              </button>
              <button
                :aria-label="isOperatorEnabled(op) ? t('operators.paused') : t('operators.enabled')"
                :data-testid="`operator-toggle-${index}`"
                :title="isOperatorEnabled(op) ? t('operators.paused') : t('operators.enabled')"
                class="inline-flex h-6 w-6 items-center justify-center rounded-md text-fg-subtle hover:bg-active hover:text-fg transition-colors cursor-pointer"
                type="button"
                @click="(e) => toggleOperator(e, index)"
              >
                <PauseCircle v-if="isOperatorEnabled(op)" class="h-3.5 w-3.5" />
                <PlayCircle v-else class="h-3.5 w-3.5" />
              </button>
              <button
                :aria-label="t('actions.delete')"
                class="inline-flex h-6 w-6 items-center justify-center rounded-md text-fg-subtle hover:bg-status-danger-bg hover:text-status-danger transition-colors cursor-pointer"
                type="button"
                @click.stop="removeOperator(index)"
              >
                <X class="h-3.5 w-3.5" />
              </button>
              <span aria-hidden="true" class="mx-1 h-3.5 w-px bg-line" />
              <ChevronDown
                :class="{ 'rotate-180 text-fg': expandedIndex === index }"
                class="h-3.5 w-3.5 text-fg-subtle"
              />
            </div>
          </div>

          <div
            v-if="expandedIndex === index"
            :class="
              flush
                ? 'border-t border-line-subtle bg-inset/25 p-3.5 sm:p-4'
                : 'border-t border-line bg-inset/25 p-3.5'
            "
          >
            <FilterEditor
              v-if="op.type === 'filter'"
              :modelValue="op.params"
              @update:modelValue="(val) => updateOperatorParams(index, val)"
            />
            <RenameEditor
              v-else-if="op.type === 'rename'"
              :modelValue="op.params"
              @update:modelValue="(val) => updateOperatorParams(index, val)"
            />
            <SortEditor
              v-else-if="op.type === 'sort'"
              :modelValue="op.params"
              @update:modelValue="(val) => updateOperatorParams(index, val)"
            />
            <DedupEditor
              v-else-if="op.type === 'dedup'"
              :modelValue="op.params"
              @update:modelValue="(val) => updateOperatorParams(index, val)"
            />
            <SetPropertyEditor
              v-else-if="op.type === 'set-property'"
              :modelValue="op.params"
              @update:modelValue="(val) => updateOperatorParams(index, val)"
            />
            <ResolveDomainEditor
              v-else-if="op.type === 'resolve-domain'"
              :modelValue="op.params"
              @update:modelValue="(val) => updateOperatorParams(index, val)"
            />
          </div>
        </div>
      </div>

      <div
        :class="
          flush
            ? 'border-t border-line-subtle bg-inset/25 px-3.5 sm:px-4 py-2.5 flex flex-wrap items-center justify-between gap-2'
            : 'border-t border-line bg-card-well/60 px-2.5 py-2 flex flex-wrap items-center justify-between gap-2'
        "
      >
        <div class="flex flex-wrap items-center gap-1.5">
          <button
            v-for="type in operatorTypes"
            :key="type"
            :data-testid="`add-op-${type}`"
            class="inline-flex items-center gap-1 h-7 rounded-md border border-[var(--card-inner-border)] bg-card-inner px-2.5 text-xs text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors cursor-pointer whitespace-nowrap"
            type="button"
            @click="addOperator(type)"
          >
            <Plus class="h-3 w-3 shrink-0 text-fg-subtle" />
            <span>{{ t(operatorShortLabelKeyMap[type]) }}</span>
          </button>
        </div>

        <ReuseChainActions v-if="!hasHeaderMeta" />
      </div>
    </div>
  </div>
</template>

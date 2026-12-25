<script lang="ts" setup>
import { computed, defineAsyncComponent, ref } from 'vue';
import { ChevronDown, ChevronUp, Plus, X } from '@lucide/vue';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { useI18n } from '@/i18n/index.js';
import CountryFlag from '@/components/shared/CountryFlag.vue';
import { REGION_EMOJI } from '@/core/node/region-emoji.js';
import type { OperatorSortKey, OperatorSortParams } from '@/core/types.js';

const draggable = defineAsyncComponent(() => import('vuedraggable'));

interface TagItem {
  id: string;
  name: string;
}

const props = withDefaults(
  defineProps<{
    modelValue?: Partial<OperatorSortParams>;
  }>(),
  {
    modelValue: () => ({}),
  },
);

const emit = defineEmits<{
  'update:modelValue': [value: OperatorSortParams];
}>();
const { t, locale } = useI18n();
const regexDrafts = ref<Record<number, string>>({});
const regexErrors = ref<Record<number, string>>({});
// 按行下标与条件类型暂存已编辑的 customOrder，防止切换条件类型后配置丢失
const stashedCustomOrders = ref<Record<number, Record<string, string[]>>>({});
const CUSTOM_ORDER_KEYS = new Set(['region', 'protocol', 'regex']);

const swapIndexedMap = <T,>(mapObj: Record<number, T>, idxA: number, idxB: number): Record<number, T> => {
  const next = { ...mapObj };
  const valA = next[idxA];
  const valB = next[idxB];
  if (valB === undefined) delete next[idxA];
  else next[idxA] = valB;
  if (valA === undefined) delete next[idxB];
  else next[idxB] = valA;
  return next;
};

const removeIndexedEntry = <T,>(mapObj: Record<number, T>, removedIdx: number): Record<number, T> => {
  const next: Record<number, T> = {};
  for (const [k, v] of Object.entries(mapObj)) {
    const num = Number(k);
    if (num < removedIdx) next[num] = v;
    else if (num > removedIdx) next[num - 1] = v;
  }
  return next;
};

const omitIndexedEntry = <T,>(mapObj: Record<number, T>, idx: number): Record<number, T> => {
  if (!(idx in mapObj)) return mapObj;
  const next = { ...mapObj };
  delete next[idx];
  return next;
};

const params = computed<OperatorSortParams>({
  get: () => ({
    keys: [],
    ...props.modelValue,
  }),
  set: (val: OperatorSortParams) => emit('update:modelValue', val),
});

const updateKeys = (updater: (keys: OperatorSortKey[]) => OperatorSortKey[]): void => {
  const currentKeys = Array.isArray(params.value.keys) ? params.value.keys : [];
  params.value = {
    ...params.value,
    keys: updater([...currentKeys]),
  };
};

const DEFAULT_CUSTOM_ORDERS: Record<string, string[]> = {
  region: ['香港', '台湾', '日本', '新加坡', '美国', '韩国', '英国', '德国', '法国', '加拿大'],
  protocol: ['vless', 'trojan', 'vmess', 'hysteria2', 'ss', 'ssr', 'anytls'],
};

const getDefaultCustomOrder = (keyType: string): string[] => [...(DEFAULT_CUSTOM_ORDERS[keyType] || [])];

const addKey = (): void => {
  updateKeys((keys) => [...keys, { key: 'region', order: 'asc', customOrder: getDefaultCustomOrder('region') }]);
};

const removeKey = (index: number): void => {
  updateKeys((keys) => {
    keys.splice(index, 1);
    return keys;
  });
  regexDrafts.value = removeIndexedEntry(regexDrafts.value, index);
  regexErrors.value = removeIndexedEntry(regexErrors.value, index);
  stashedCustomOrders.value = removeIndexedEntry(stashedCustomOrders.value, index);
};

const moveKey = (index: number, dir: number): void => {
  const currentLen = Array.isArray(params.value.keys) ? params.value.keys.length : 0;
  const target = index + dir;
  if (target < 0 || target >= currentLen) return;
  updateKeys((keys) => {
    [keys[index], keys[target]] = [keys[target], keys[index]];
    return keys;
  });
  regexDrafts.value = swapIndexedMap(regexDrafts.value, index, target);
  regexErrors.value = swapIndexedMap(regexErrors.value, index, target);
  stashedCustomOrders.value = swapIndexedMap(stashedCustomOrders.value, index, target);
};

const updateKeyField = (index: number, field: 'key' | 'order', value: string): void => {
  let nextDrafts = regexDrafts.value;
  let nextErrors = regexErrors.value;
  let nextStashed = stashedCustomOrders.value;

  updateKeys((keys) => {
    const current = keys[index];
    if (!current) return keys;
    const next: OperatorSortKey =
      field === 'order' ? { ...current, order: value === 'desc' ? 'desc' : 'asc' } : { ...current, key: value };
    if (field === 'key' && current.key !== value) {
      const rowStash = { ...nextStashed[index] };
      if (CUSTOM_ORDER_KEYS.has(current.key) && Array.isArray(current.customOrder)) {
        rowStash[current.key] = [...current.customOrder];
      }

      const restoredOrder = rowStash[value];
      if (Array.isArray(restoredOrder)) {
        next.customOrder = [...restoredOrder];
        delete rowStash[value];
      } else {
        next.customOrder = getDefaultCustomOrder(value);
      }

      if (Object.keys(rowStash).length > 0) {
        nextStashed = { ...nextStashed, [index]: rowStash };
      } else {
        nextStashed = omitIndexedEntry(nextStashed, index);
      }

      if (value === 'regex') {
        next.order = 'asc';
      }

      nextDrafts = omitIndexedEntry(nextDrafts, index);
      nextErrors = omitIndexedEntry(nextErrors, index);
    }
    keys[index] = next;
    return keys;
  });

  regexDrafts.value = nextDrafts;
  regexErrors.value = nextErrors;
  stashedCustomOrders.value = nextStashed;
};

const getRegionFlagInput = (region: string): string => {
  if (!region) return '';
  return (REGION_EMOJI as Record<string, string>)[region] || '';
};

const tagListsByIndex = computed<TagItem[][]>(() =>
  params.value.keys.map((item) => (item.customOrder || []).map((val) => ({ id: val, name: val }))),
);

const handleDragEnd = (idx: number, newOrder: TagItem[]): void => {
  updateKeys((keys) => {
    const current = keys[idx];
    if (!current) return keys;
    keys[idx] = {
      ...current,
      customOrder: newOrder.map((item) => item.name),
    };
    return keys;
  });
};

const resetToDefaultOrder = (idx: number, keyType: string): void => {
  updateKeys((keys) => {
    const current = keys[idx];
    if (!current) return keys;
    keys[idx] = { ...current, customOrder: getDefaultCustomOrder(keyType) };
    return keys;
  });
};

const clearRegexError = (idx: number): void => {
  regexErrors.value = omitIndexedEntry(regexErrors.value, idx);
};

const handleRegexEnter = (event: KeyboardEvent, idx: number): void => {
  if (event?.isComposing || event?.keyCode === 229) return;
  event?.preventDefault?.();
  addCustomOrderItem(idx);
};

const addCustomOrderItem = (idx: number): void => {
  const raw = String(regexDrafts.value[idx] || '').trim();
  if (!raw) return;
  try {
    new RegExp(raw, 'i');
  } catch {
    regexErrors.value = {
      ...regexErrors.value,
      [idx]: t('operators.invalidRegexError'),
    };
    return;
  }
  clearRegexError(idx);
  updateKeys((keys) => {
    const current = keys[idx];
    if (!current) return keys;
    const existing = Array.isArray(current.customOrder) ? current.customOrder : [];
    if (!existing.includes(raw)) {
      keys[idx] = {
        ...current,
        customOrder: [...existing, raw],
      };
    }
    return keys;
  });
  regexDrafts.value = omitIndexedEntry(regexDrafts.value, idx);
};

const removeCustomOrderItem = (idx: number, tagIdx: number): void => {
  updateKeys((keys) => {
    const current = keys[idx];
    if (!current) return keys;
    const nextOrder = [...(current.customOrder || [])];
    nextOrder.splice(tagIdx, 1);
    keys[idx] = { ...current, customOrder: nextOrder };
    return keys;
  });
};

const clearCustomOrder = (idx: number): void => {
  updateKeys((keys) => {
    const current = keys[idx];
    if (!current) return keys;
    keys[idx] = { ...current, customOrder: [] };
    return keys;
  });
  clearRegexError(idx);
};

const getPriorityTypeLabelKey = (key: string): string => {
  if (key === 'region') return 'operators.sortKeyRegion';
  if (key === 'protocol') return 'operators.sortKeyProtocol';
  return 'operators.sortKeyRegex';
};

const availableKeys = [
  { value: 'region', labelKey: 'operators.sortKeyRegion' },
  { value: 'protocol', labelKey: 'operators.sortKeyProtocol' },
  { value: 'name', labelKey: 'operators.sortKeyName' },
  { value: 'regex', labelKey: 'operators.sortKeyRegex' },
  { value: 'tag', labelKey: 'operators.sortKeyTag' },
  { value: 'server', labelKey: 'operators.sortKeyServer' },
  { value: 'port', labelKey: 'operators.sortKeyPort' },
];

const regionLabels: Record<string, string> = {
  香港: 'Hong Kong',
  台湾: 'Taiwan',
  日本: 'Japan',
  新加坡: 'Singapore',
  美国: 'United States',
  韩国: 'South Korea',
  英国: 'United Kingdom',
  德国: 'Germany',
  法国: 'France',
  加拿大: 'Canada',
};
const displayTagName = (item: OperatorSortKey, name: string): string =>
  item.key === 'region'
    ? t('operators.regionLabel', { region: locale.value === 'en-US' ? regionLabels[name] || name : name })
    : name;
</script>

<template>
  <div class="space-y-3">
    <div class="flex items-center justify-between">
      <label class="text-xs font-semibold text-fg-muted uppercase tracking-tight">{{
        t('operators.sortWeights')
      }}</label>
      <button
        class="h-6 inline-flex items-center gap-1 rounded-md border border-line bg-surface px-2 text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors cursor-pointer"
        @click="addKey"
      >
        <Plus class="h-3 w-3 shrink-0 text-fg-subtle" />
        <span>{{ t('operators.addCondition') }}</span>
      </button>
    </div>

    <div class="space-y-1.5">
      <div
        v-for="(item, idx) in params.keys"
        :key="idx"
        class="flex flex-col gap-2 p-2 bg-transparent rounded-md border border-line transition-all"
      >
        <div class="flex items-center gap-2">
          <div class="flex flex-col">
            <button
              :aria-label="t('actions.moveUp')"
              :disabled="idx === 0"
              class="rounded-sm text-fg-subtle hover:bg-active hover:text-fg disabled:opacity-20 cursor-pointer disabled:cursor-not-allowed disabled:hover:bg-transparent"
              @click="moveKey(idx, -1)"
            >
              <ChevronUp class="h-2.5 w-2.5" />
            </button>
            <button
              :aria-label="t('actions.moveDown')"
              :disabled="idx === params.keys.length - 1"
              class="rounded-sm text-fg-subtle hover:bg-active hover:text-fg disabled:opacity-20 cursor-pointer disabled:cursor-not-allowed disabled:hover:bg-transparent"
              @click="moveKey(idx, 1)"
            >
              <ChevronDown class="h-2.5 w-2.5" />
            </button>
          </div>

          <div class="min-w-0 flex-1">
            <Select
              :model-value="item.key"
              @update:model-value="updateKeyField(idx, 'key', String($event ?? 'region'))"
            >
              <SelectTrigger class="font-medium" size="xs">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem v-for="k in availableKeys" :key="k.value" :value="k.value">
                  {{ t(k.labelKey) }}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>

          <div v-if="item.key !== 'regex'" class="w-20 shrink-0">
            <Select
              :model-value="item.order"
              @update:model-value="updateKeyField(idx, 'order', String($event ?? 'asc'))"
            >
              <SelectTrigger size="xs">
                <SelectValue />
              </SelectTrigger>
              <SelectContent :style="{ minWidth: 'max(var(--reka-select-trigger-width), 110px)' }">
                <SelectItem value="asc">{{ t('operators.ascending') }}</SelectItem>
                <SelectItem value="desc">{{ t('operators.descending') }}</SelectItem>
              </SelectContent>
            </Select>
          </div>

          <button
            :aria-label="t('operators.removeSortKey')"
            class="inline-flex h-6 w-6 shrink-0 items-center justify-center rounded-md text-fg-subtle hover:bg-status-danger-bg hover:text-status-danger transition-colors cursor-pointer"
            @click="removeKey(idx)"
          >
            <X class="h-3.5 w-3.5" />
          </button>
        </div>

        <div
          v-if="item.key === 'region' || item.key === 'protocol' || item.key === 'regex'"
          class="mt-0.5 p-2 bg-inset rounded-md border border-line space-y-2"
        >
          <div class="flex items-center justify-between text-xs">
            <span class="font-semibold text-fg-muted uppercase tracking-tight flex items-center gap-1">
              {{
                t('operators.customPriorityOrder', {
                  type: t(getPriorityTypeLabelKey(item.key)),
                })
              }}
            </span>
            <button
              v-if="item.key === 'region' || item.key === 'protocol'"
              class="h-6 inline-flex items-center justify-center rounded-md border border-line bg-surface px-2 text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors cursor-pointer"
              type="button"
              @click="resetToDefaultOrder(idx, item.key)"
            >
              {{ t('operators.resetDefault') }}
            </button>
            <button
              v-else-if="(item.customOrder || []).length > 0"
              class="text-rose-500 hover:text-rose-600 font-bold"
              type="button"
              @click="clearCustomOrder(idx)"
            >
              {{ t('operators.clearAll') }}
            </button>
          </div>

          <div v-if="item.key === 'regex'" class="space-y-1">
            <div class="flex items-center gap-1.5">
              <input
                v-model="regexDrafts[idx]"
                :class="[
                  'h-7 flex-1 px-2.5 text-xs rounded-md bg-canvas border text-fg focus:bg-inset transition-all outline-none',
                  regexErrors[idx]
                    ? 'border-rose-400 dark:border-rose-500/70 focus:border-rose-500'
                    : 'border-line focus:border-line-strong',
                ]"
                :placeholder="t('operators.regexPinPlaceholder')"
                type="text"
                @input="clearRegexError(idx)"
                @keydown.enter="handleRegexEnter($event, idx)"
              />
              <button
                class="h-7 inline-flex items-center gap-1 px-2.5 rounded-md bg-accent hover:opacity-90 text-accent-fg text-xs font-bold transition-colors shrink-0 cursor-pointer"
                type="button"
                @click="addCustomOrderItem(idx)"
              >
                <Plus class="h-3 w-3 shrink-0" />
                <span>{{ t('operators.add') }}</span>
              </button>
            </div>
            <p v-if="regexErrors[idx]" class="text-xs text-rose-500">
              {{ regexErrors[idx] }}
            </p>
          </div>

          <draggable
            :model-value="tagListsByIndex[idx] || []"
            animation="200"
            class="flex flex-wrap gap-1.5"
            item-key="id"
            @update:model-value="(newOrder: TagItem[]) => handleDragEnd(idx, newOrder)"
          >
            <template #item="{ element, index }">
              <div
                class="cursor-move inline-flex items-center gap-1 px-2 py-0.5 rounded-sm bg-transparent border border-line font-mono text-xs text-fg-muted font-semibold hover:bg-hover hover:text-fg transition-colors select-none"
              >
                <span v-if="item.key === 'regex'" class="pointer-events-none opacity-60 font-mono"
                  >{{ index + 1 }}.</span
                >
                <CountryFlag
                  v-if="item.key === 'region'"
                  :code="getRegionFlagInput(element.name)"
                  class="pointer-events-none"
                  decorative
                  size="xs"
                />
                <span class="pointer-events-none">{{ displayTagName(item, element.name) }}</span>
                <button
                  v-if="item.key === 'regex'"
                  :aria-label="t('operators.removeRule')"
                  class="inline-flex items-center justify-center ml-0.5 text-fg-muted hover:text-rose-500 transition-colors leading-none"
                  type="button"
                  @click.stop="removeCustomOrderItem(idx, index)"
                >
                  <X aria-hidden="true" class="h-3 w-3" />
                </button>
              </div>
            </template>
          </draggable>

          <div v-if="!(item.customOrder || []).length" class="text-xs text-fg-subtle italic">
            {{ t(item.key === 'regex' ? 'operators.emptyRegexPriorityItems' : 'operators.emptyPriorityItems') }}
          </div>
        </div>
      </div>

      <div v-if="params.keys.length === 0" class="text-center py-2 text-xs text-fg-subtle italic">
        {{ t('operators.emptySortConditions') }}
      </div>
    </div>
    <p class="text-xs text-fg-subtle">{{ t('operators.sortHint') }}</p>
  </div>
</template>

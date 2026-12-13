<script lang="ts" setup>
import { computed, ref, watch } from 'vue';
import type { AnalyticsDimItem } from '@/queries/useAnalyticsQueries.js';
import { useI18n } from '@/i18n/index.js';
import { formatRejectReason } from '@/utils/access-log-format.js';
import { countryCodeToFlag, getCountryDisplayName } from '@/utils/world-map.js';

export interface BreakdownTab {
  key: string;
  label: string;
  items: AnalyticsDimItem[];
  kind?: 'country' | 'city' | 'reason' | 'referer' | 'default';
}

const props = defineProps<{
  title: string;
  tabs: BreakdownTab[];
  modelValue?: string;
}>();

const emit = defineEmits<{
  'update:modelValue': [value: string];
}>();

const { t, locale } = useI18n();
const activeKey = ref(props.modelValue || props.tabs[0]?.key || '');

watch(
  () => props.modelValue,
  (next) => {
    if (next && next !== activeKey.value) {
      activeKey.value = next;
    }
  },
);

watch(
  () => props.tabs,
  (next) => {
    if (!next.some((tab) => tab.key === activeKey.value)) {
      activeKey.value = next[0]?.key || '';
    }
  },
);

function selectTab(key: string): void {
  activeKey.value = key;
  emit('update:modelValue', key);
}

const activeTab = computed(() => props.tabs.find((tab) => tab.key === activeKey.value) || props.tabs[0]);
const activeItems = computed(() => activeTab.value?.items || []);
const totalCount = computed(() => activeItems.value.reduce((sum, it) => sum + (it.count || 0), 0));

function formatItemLabel(item: AnalyticsDimItem): string {
  const kind = activeTab.value?.kind || 'default';
  if (kind === 'country') {
    if (item.key === 'Unknown') return item.label;
    const flag = countryCodeToFlag(item.key);
    const name = getCountryDisplayName(item.key, item.label, locale.value);
    return flag ? `${flag} ${name}` : name;
  }
  if (kind === 'city') {
    const flag = item.extra ? countryCodeToFlag(item.extra) : '';
    return flag ? `${flag} ${item.label}` : item.label;
  }
  if (kind === 'reason') {
    return formatRejectReason(item.key, t);
  }
  if (kind === 'referer' && item.key === 'Direct') {
    return t('analytics.directReferer');
  }
  return item.label || item.key || 'Unknown';
}

function itemPercentage(count: number): string {
  if (!totalCount.value) return '0%';
  return `${Math.max(1, Math.round((count / totalCount.value) * 100))}%`;
}
</script>

<template>
  <section class="rounded-md border border-line bg-surface card-shadow p-4 flex flex-col gap-3 min-w-0">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h3 class="text-sm font-semibold text-fg">{{ title }}</h3>
      <div class="flex flex-wrap items-center gap-1" role="tablist">
        <button
          v-for="tab in tabs"
          :key="tab.key"
          :aria-selected="activeTab?.key === tab.key"
          :class="
            activeTab?.key === tab.key
              ? 'bg-active text-fg border-line-strong font-medium'
              : 'bg-inset/70 text-fg-muted border-line hover:text-fg hover:bg-hover'
          "
          :data-testid="`breakdown-tab-${tab.key}`"
          class="px-2 py-1 rounded text-[11px] border transition-colors cursor-pointer whitespace-nowrap"
          role="tab"
          type="button"
          @click="selectTab(tab.key)"
        >
          {{ tab.label }}
        </button>
      </div>
    </div>

    <div v-if="activeItems.length === 0" class="py-10 text-center text-xs text-fg-subtle">
      {{ t('analytics.dimEmpty') }}
    </div>

    <ul v-else class="space-y-2.5">
      <li v-for="item in activeItems" :key="`${item.key}-${item.extra || ''}`" class="space-y-1 min-w-0">
        <div class="flex items-center justify-between gap-2 text-xs min-w-0">
          <div class="flex items-center gap-1.5 min-w-0">
            <span class="truncate text-fg font-medium" :title="formatItemLabel(item)">
              {{ formatItemLabel(item) }}
            </span>
            <span
              v-if="activeTab?.kind === 'default' && item.extra"
              class="shrink-0 rounded border border-line bg-inset px-1 py-px text-[10px] text-fg-subtle"
            >
              {{ item.extra }}
            </span>
          </div>
          <div class="flex items-center gap-2 shrink-0 font-mono text-[11px] tabular-nums">
            <span class="text-fg font-semibold">{{ item.count }}</span>
            <span v-if="item.visitors > 0" class="text-fg-subtle hidden sm:inline">
              {{ t('analytics.uvLabel', { count: item.visitors }) }}
            </span>
            <span class="text-fg-muted w-9 text-right">{{ itemPercentage(item.count) }}</span>
          </div>
        </div>
        <div class="h-1.5 w-full rounded-full bg-inset overflow-hidden">
          <div
            :class="activeTab?.kind === 'reason' ? 'bg-amber-500/80' : 'bg-sky-500/80'"
            :style="{ width: itemPercentage(item.count) }"
            class="h-full rounded-full transition-all duration-300"
          />
        </div>
      </li>
    </ul>
  </section>
</template>

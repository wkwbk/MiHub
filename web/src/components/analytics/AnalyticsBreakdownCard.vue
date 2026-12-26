<script lang="ts" setup>
import { computed, ref, watch } from 'vue';
import { Maximize2, Search, X } from '@lucide/vue';
import {
  Dialog,
  DialogBody,
  DialogCloseButton,
  DialogContent,
  DialogHeader,
  DialogSubheader,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
import { Input } from '@/components/ui/input/index.js';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import type { AnalyticsDimItem } from '@/queries/useAnalyticsQueries.js';
import { useI18n } from '@/i18n/index.js';
import { formatRejectReason } from '@/utils/access-log-format.js';
import { countryCodeToFlag, getCountryDisplayName } from '@/utils/country-flag.js';

export interface BreakdownTab {
  key: string;
  label: string;
  items: AnalyticsDimItem[];
  kind?: 'country' | 'city' | 'reason' | 'referer' | 'default';
}

const props = withDefaults(
  defineProps<{
    title: string;
    tabs: BreakdownTab[];
    modelValue?: string;
  }>(),
  {
    modelValue: undefined,
  },
);

const emit = defineEmits<{
  'update:modelValue': [value: string];
}>();

const { t, locale } = useI18n();
const activeKey = ref(props.modelValue || props.tabs[0]?.key || '');
const showModal = ref(false);
const modalSearch = ref('');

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

watch(showModal, (open) => {
  if (!open) {
    modalSearch.value = '';
  }
});

function selectTab(key: string): void {
  activeKey.value = key;
  modalSearch.value = '';
  emit('update:modelValue', key);
}

const activeTab = computed(() => props.tabs.find((tab) => tab.key === activeKey.value) || props.tabs[0]);
const activeItems = computed(() => activeTab.value?.items || []);
const visibleItems = computed(() => activeItems.value.slice(0, 6));
const hasMore = computed(() => activeItems.value.length > 6);
const totalCount = computed(() => activeItems.value.reduce((sum, it) => sum + (it.count || 0), 0));

const filteredModalItems = computed(() => {
  const q = modalSearch.value.trim().toLowerCase();
  if (!q) return activeItems.value;
  return activeItems.value.filter((item) => {
    const formatted = formatItemLabel(item).toLowerCase();
    const raw = (item.label || item.key || '').toLowerCase();
    const extra = (item.extra || '').toLowerCase();
    return formatted.includes(q) || raw.includes(q) || extra.includes(q);
  });
});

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
  <section class="bezel-card flex flex-col min-w-0 h-full">
    <div class="bezel-card-tray-top">
      <h3 class="text-sm font-semibold text-fg truncate">{{ title }}</h3>
      <div class="flex items-center gap-1.5 shrink-0">
        <span
          class="bezel-well inline-flex h-6 items-center px-2 text-xs font-mono font-medium text-fg-muted tabular-nums shrink-0"
        >
          {{ totalCount }}
        </span>
        <button
          :aria-label="t('analytics.viewAll')"
          :title="t('analytics.viewAll')"
          class="inline-flex h-6 w-6 items-center justify-center rounded-md border border-line bg-card-inner text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors cursor-pointer"
          data-testid="breakdown-expand-btn"
          type="button"
          @click="showModal = true"
        >
          <Maximize2 class="h-3.5 w-3.5" />
        </button>
      </div>
    </div>

    <div class="bezel-card-inner p-3.5 flex-1 flex flex-col gap-3 min-w-0">
      <Tabs :model-value="activeTab?.key || ''" @update:model-value="selectTab(String($event ?? ''))">
        <TabsList class="flex flex-nowrap justify-start">
          <TabsTrigger
            v-for="tab in tabs"
            :key="tab.key"
            :data-testid="`breakdown-tab-${tab.key}`"
            :value="tab.key"
            class="min-h-0 h-7 px-2.5 py-0 font-normal data-[state=active]:bg-surface dark:data-[state=active]:bg-active data-[state=active]:border-line dark:data-[state=active]:border-line-strong data-[state=active]:shadow-xs data-[state=active]:font-medium"
          >
            {{ tab.label }}
          </TabsTrigger>
        </TabsList>
      </Tabs>

      <div
        v-if="activeItems.length === 0"
        class="flex-1 flex items-center justify-center min-h-[168px] text-center text-xs text-fg-subtle"
      >
        {{ t('analytics.dimEmpty') }}
      </div>

      <ul v-else class="space-y-2.5 flex-1">
        <li v-for="item in visibleItems" :key="`${item.key}-${item.extra || ''}`" class="space-y-1 min-w-0">
          <div class="flex items-center justify-between gap-2 text-xs min-w-0">
            <div class="flex items-center gap-1.5 min-w-0">
              <span class="truncate text-fg font-medium" :title="formatItemLabel(item)">
                {{ formatItemLabel(item) }}
              </span>
              <span
                v-if="activeTab?.kind === 'default' && item.extra"
                class="bezel-well inline-flex items-center shrink-0 px-1.5 py-0.5 text-[11px] leading-snug text-fg-subtle"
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
          <div class="h-1.5 w-full rounded-full bg-active overflow-hidden">
            <div
              :class="activeTab?.kind === 'reason' ? 'bg-amber-500/80' : 'bg-sky-500/80'"
              :style="{ width: itemPercentage(item.count) }"
              class="h-full rounded-full transition-all duration-300"
            />
          </div>
        </li>
      </ul>
    </div>

    <div v-if="hasMore" class="bezel-card-tray justify-center">
      <button
        class="w-full text-center text-xs font-medium text-fg-muted hover:text-fg transition-colors cursor-pointer"
        data-testid="breakdown-more-btn"
        type="button"
        @click="showModal = true"
      >
        {{ t('analytics.viewAllCount', { count: activeItems.length }) }}
      </button>
    </div>

    <Dialog v-if="showModal" v-model:open="showModal">
      <DialogContent :aria-describedby="undefined" size="lg">
        <DialogHeader>
          <div class="flex items-center justify-between gap-3">
            <div class="flex items-center gap-2 min-w-0">
              <DialogTitle class="text-base font-semibold text-fg truncate">{{ title }}</DialogTitle>
              <span
                class="inline-flex h-7 items-center rounded-md border border-line bg-canvas/60 dark:bg-inset px-2.5 text-xs font-mono font-medium text-fg-muted tabular-nums shrink-0"
              >
                {{ totalCount }}
              </span>
            </div>
            <DialogCloseButton @click="showModal = false" />
          </div>
        </DialogHeader>

        <DialogSubheader class="flex flex-col sm:flex-row sm:items-center justify-between gap-2 px-0.5">
          <Tabs :model-value="activeTab?.key || ''" @update:model-value="selectTab(String($event ?? ''))">
            <TabsList class="flex flex-nowrap justify-start bg-canvas dark:bg-inset">
              <TabsTrigger
                v-for="tab in tabs"
                :key="tab.key"
                :data-testid="`breakdown-modal-tab-${tab.key}`"
                :value="tab.key"
                class="min-h-0 h-7 px-2.5 py-0 font-normal data-[state=active]:bg-surface dark:data-[state=active]:bg-active data-[state=active]:border-line dark:data-[state=active]:border-line-strong data-[state=active]:shadow-xs data-[state=active]:font-medium"
              >
                {{ tab.label }}
              </TabsTrigger>
            </TabsList>
          </Tabs>

          <div class="relative w-full sm:w-56 shrink-0">
            <Search class="pointer-events-none absolute left-2.5 top-1/2 -translate-y-1/2 h-3.5 w-3.5 text-fg-subtle" />
            <Input
              v-model="modalSearch"
              :placeholder="t('analytics.searchDimPlaceholder')"
              class="pl-8 pr-7"
              data-testid="breakdown-modal-search"
              size="sm"
            />
            <button
              v-if="modalSearch"
              :aria-label="t('actions.clearSearch')"
              class="absolute right-2 top-1/2 -translate-y-1/2 text-fg-subtle hover:text-fg cursor-pointer"
              type="button"
              @click="modalSearch = ''"
            >
              <X class="h-3.5 w-3.5" />
            </button>
          </div>
        </DialogSubheader>

        <DialogBody viewport-class="max-h-[55vh]">
          <div v-if="filteredModalItems.length === 0" class="py-12 text-center text-xs text-fg-subtle">
            {{ modalSearch ? t('analytics.searchDimEmpty') : t('analytics.dimEmpty') }}
          </div>

          <ul v-else class="space-y-3" data-testid="breakdown-modal-list">
            <li
              v-for="(item, idx) in filteredModalItems"
              :key="`modal-${item.key}-${item.extra || ''}`"
              class="space-y-1 min-w-0"
            >
              <div class="flex items-center justify-between gap-2 text-xs min-w-0">
                <div class="flex items-center gap-2 min-w-0">
                  <span class="w-5 text-[11px] font-mono text-fg-subtle tabular-nums shrink-0">{{ idx + 1 }}.</span>
                  <span class="truncate text-fg font-medium" :title="formatItemLabel(item)">
                    {{ formatItemLabel(item) }}
                  </span>
                  <span
                    v-if="activeTab?.kind === 'default' && item.extra"
                    class="inline-flex items-center shrink-0 rounded-sm border border-line bg-canvas/80 dark:bg-inset px-1.5 py-0.5 text-[11px] leading-snug text-fg-subtle"
                  >
                    {{ item.extra }}
                  </span>
                </div>
                <div class="flex items-center gap-2.5 shrink-0 font-mono text-[11px] tabular-nums">
                  <span class="text-fg font-semibold">{{ item.count }}</span>
                  <span v-if="item.visitors > 0" class="text-fg-subtle">
                    {{ t('analytics.uvLabel', { count: item.visitors }) }}
                  </span>
                  <span class="text-fg-muted w-10 text-right">{{ itemPercentage(item.count) }}</span>
                </div>
              </div>
              <div class="h-1.5 w-full rounded-full bg-active overflow-hidden">
                <div
                  :class="activeTab?.kind === 'reason' ? 'bg-amber-500/80' : 'bg-sky-500/80'"
                  :style="{ width: itemPercentage(item.count) }"
                  class="h-full rounded-full transition-all duration-300"
                />
              </div>
            </li>
          </ul>
        </DialogBody>
      </DialogContent>
    </Dialog>
  </section>
</template>

<script lang="ts" setup>
import { computed } from 'vue';
import { Layers, Search, Zap } from '@lucide/vue';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { useI18n } from '@/i18n/index.js';
import { API_ENDPOINTS } from '@/constants/api-endpoints.js';

const { t } = useI18n();

const props = withDefaults(
  defineProps<{
    searchQuery?: string;
    protocolFilter?: string;
    regionFilter?: string;
    showProcessed?: boolean;
    availableProtocols?: string[];
    availableRegions?: string[];
    profileId?: string | null;
    apiEndpoint?: string;
  }>(),
  {
    searchQuery: '',
    protocolFilter: 'all',
    regionFilter: 'all',
    showProcessed: false,
    availableProtocols: () => [],
    availableRegions: () => [],
    profileId: '',
    apiEndpoint: '',
  },
);

const emit = defineEmits<{
  'update:searchQuery': [value: string];
  'update:protocolFilter': [value: string];
  'update:regionFilter': [value: string];
  'update:showProcessed': [value: boolean];
}>();

const searchModel = computed({
  get: () => props.searchQuery,
  set: (val: string) => emit('update:searchQuery', val),
});

const protocolModel = computed({
  get: () => props.protocolFilter,
  set: (val: string) => emit('update:protocolFilter', val),
});

const regionModel = computed({
  get: () => props.regionFilter,
  set: (val: string) => emit('update:regionFilter', val),
});

const isProcessedToggleVisible = computed(() => {
  return Boolean(props.profileId) && props.apiEndpoint !== API_ENDPOINTS.PUBLIC_PREVIEW;
});
</script>

<template>
  <!-- 响应式网格布局 -->
  <div class="rounded-md border border-line bg-inset p-3.5 shadow-none sm:p-4">
    <div
      :class="
        isProcessedToggleVisible
          ? 'lg:grid-cols-[minmax(0,1.4fr)_minmax(0,1fr)_minmax(0,1fr)_auto]'
          : 'lg:grid-cols-[minmax(0,1.4fr)_minmax(0,1fr)_minmax(0,1fr)]'
      "
      class="flex flex-col gap-3 lg:grid lg:items-end sm:gap-4"
    >
      <!-- 搜索 (移动端置顶) -->
      <div class="w-full">
        <label class="block text-xs uppercase font-medium text-fg-subtle mb-1.5 tracking-wider">
          {{ t('nodePreview.searchLabel') }}
        </label>
        <div class="flex gap-2">
          <div class="relative flex-1 group">
            <input
              v-model="searchModel"
              :aria-label="t('nodePreview.searchLabel')"
              :placeholder="t('nodePreview.searchPlaceholder')"
              class="h-9.5 w-full rounded-md border border-line bg-inset px-3 py-2 pr-9 text-sm text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-hidden transition-colors shadow-none"
              type="text"
            />
            <div class="absolute inset-y-0 right-0 flex items-center pr-3 pointer-events-none text-fg-subtle">
              <Search class="w-4 h-4" />
            </div>
          </div>

          <!-- 处理模式 toggler (仅移动端、订阅组且非公开页显示) -->
          <button
            v-if="isProcessedToggleVisible"
            :aria-label="t('nodePreview.toggleProcessed')"
            :class="
              showProcessed ? 'bg-active text-fg border-line-strong' : 'bg-transparent text-fg-subtle border-line'
            "
            class="flex h-9.5 w-9.5 shrink-0 items-center justify-center rounded-md border transition-colors lg:hidden"
            @click="emit('update:showProcessed', !showProcessed)"
          >
            <Layers v-if="!showProcessed" class="w-4 h-4" />
            <Zap v-else class="w-4 h-4" />
          </button>
        </div>
      </div>

      <!-- 筛选器组 (移动端并排) -->
      <div class="grid grid-cols-2 gap-3 lg:contents">
        <!-- 协议筛选 -->
        <div>
          <label class="block text-xs uppercase font-medium text-fg-subtle mb-1.5 tracking-wider">
            {{ t('nodePreview.protocolFilterLabel') }}
          </label>
          <Select v-model="protocolModel">
            <SelectTrigger class="font-mono">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">{{ t('nodePreview.allProtocols') }}</SelectItem>
              <SelectItem v-for="protocol in availableProtocols" :key="protocol" :value="protocol">
                {{ protocol.toUpperCase() }}
              </SelectItem>
            </SelectContent>
          </Select>
        </div>

        <!-- 地区筛选 -->
        <div>
          <label class="block text-xs uppercase font-medium text-fg-subtle mb-1.5 tracking-wider">
            {{ t('nodePreview.regionFilterLabel') }}
          </label>
          <Select v-model="regionModel">
            <SelectTrigger>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">{{ t('nodePreview.allRegions') }}</SelectItem>
              <SelectItem v-for="region in availableRegions" :key="region" :value="region">
                {{ region }}
              </SelectItem>
            </SelectContent>
          </Select>
        </div>
      </div>

      <!-- 规则处理 (Desktop Combined) -->
      <div v-if="isProcessedToggleVisible" class="hidden lg:block">
        <label class="block text-xs uppercase font-medium text-fg-subtle mb-1.5 tracking-wider">
          {{ t('nodePreview.optimizationLabel') }}
        </label>
        <div class="flex items-center gap-2">
          <button
            :aria-label="t('nodePreview.toggleRawName')"
            :class="
              showProcessed
                ? 'bg-active text-fg border-line-strong'
                : 'bg-transparent text-fg-subtle border-line hover:text-fg'
            "
            :title="t('nodePreview.toggleRawName')"
            class="flex h-9.5 w-9.5 items-center justify-center rounded-md border text-sm font-medium transition-colors"
            @click="emit('update:showProcessed', !showProcessed)"
          >
            <Zap v-if="showProcessed" class="w-4 h-4" />
            <Layers v-else class="w-4 h-4" />
          </button>
        </div>
      </div>
    </div>
  </div>
</template>

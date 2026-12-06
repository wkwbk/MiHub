<script setup lang="ts">
import { computed, ref } from 'vue';
import { Eye, EyeOff, Loader2, Plus, Search } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { formatPublicHost, getMemPercent } from './constants.js';
import type { WorkerInfo } from './types.js';

const props = withDefaults(
  defineProps<{
    workers: WorkerInfo[];
    selectedWorkerId: string;
    hideIp: boolean;
    loading?: boolean;
  }>(),
  {
    loading: false,
  },
);

const emit = defineEmits<{
  select: [workerId: string];
  onboard: [];
  'toggle-hide-ip': [];
}>();

const { t } = useI18n();
const hostSearchQuery = ref('');
const hostStatusFilter = ref<'all' | 'online' | 'offline'>('all');

const onlineWorkers = computed(() => props.workers.filter((w) => w.online));

const filteredWorkers = computed(() => {
  const q = hostSearchQuery.value.trim().toLowerCase();
  return props.workers.filter((wk) => {
    if (hostStatusFilter.value === 'online' && !wk.online) return false;
    if (hostStatusFilter.value === 'offline' && wk.online) return false;
    if (!q) return true;
    const hostPart = props.hideIp ? '' : wk.publicHost;
    const hay = `${wk.name} ${wk.region || ''} ${hostPart} ${wk.id}`.toLowerCase();
    return hay.includes(q);
  });
});
</script>

<template>
  <aside class="w-full lg:w-[288px] lg:shrink-0 rounded-md border border-line bg-surface card-shadow overflow-hidden">
    <div class="p-4 border-b border-line space-y-3">
      <div class="flex items-center justify-between gap-2">
        <h2 class="text-xs font-semibold text-fg">
          {{ t('agents.sidebar.title', { online: onlineWorkers.length, total: workers.length }) }}
        </h2>
        <div class="flex items-center gap-1.5 shrink-0">
          <button
            type="button"
            class="inline-flex h-7 w-7 items-center justify-center rounded-md border transition-colors"
            :class="
              hideIp
                ? 'border-line-strong bg-active text-fg'
                : 'border-line bg-transparent text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg'
            "
            :title="hideIp ? t('agents.sidebar.showIp') : t('agents.sidebar.hideIp')"
            :aria-label="hideIp ? t('agents.sidebar.showIp') : t('agents.sidebar.hideIp')"
            @click="emit('toggle-hide-ip')"
          >
            <EyeOff v-if="hideIp" class="h-3.5 w-3.5" />
            <Eye v-else class="h-3.5 w-3.5" />
          </button>
          <button
            type="button"
            class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
            @click="emit('onboard')"
          >
            <Plus class="h-3 w-3" />
            {{ t('agents.sidebar.onboardHost') }}
          </button>
        </div>
      </div>

      <!-- Host Search Box -->
      <div class="relative">
        <Search class="h-3.5 w-3.5 text-fg-muted absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
        <input
          v-model="hostSearchQuery"
          type="text"
          :placeholder="t('agents.sidebar.searchPlaceholder')"
          class="w-full h-8 pl-8 pr-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
        />
      </div>

      <!-- Status Filter Pills -->
      <div class="grid grid-cols-3 gap-0.5 rounded-md border border-line bg-inset p-0.5 text-[11px]">
        <button
          type="button"
          class="py-1 rounded-sm font-medium transition-colors"
          :class="
            hostStatusFilter === 'all'
              ? 'bg-active text-fg font-semibold'
              : 'text-fg-muted hover:text-fg hover:bg-hover/60'
          "
          @click="hostStatusFilter = 'all'"
        >
          {{ t('agents.sidebar.filterAll', { count: workers.length }) }}
        </button>
        <button
          type="button"
          class="py-1 rounded-sm font-medium transition-colors"
          :class="
            hostStatusFilter === 'online'
              ? 'bg-active text-fg font-semibold'
              : 'text-fg-muted hover:text-fg hover:bg-hover/60'
          "
          @click="hostStatusFilter = 'online'"
        >
          {{ t('agents.sidebar.filterOnline', { count: onlineWorkers.length }) }}
        </button>
        <button
          type="button"
          class="py-1 rounded-sm font-medium transition-colors"
          :class="
            hostStatusFilter === 'offline'
              ? 'bg-active text-fg font-semibold'
              : 'text-fg-muted hover:text-fg hover:bg-hover/60'
          "
          @click="hostStatusFilter = 'offline'"
        >
          {{ t('agents.sidebar.filterOffline', { count: workers.length - onlineWorkers.length }) }}
        </button>
      </div>
    </div>

    <div v-if="loading && workers.length === 0" class="p-4 flex items-center gap-2 text-xs text-fg-muted">
      <Loader2 class="h-3.5 w-3.5 animate-spin shrink-0" />
      <span>{{ t('agents.sidebar.loading') }}</span>
    </div>
    <div v-else-if="workers.length === 0" class="p-4 text-xs text-fg-muted">
      {{ t('agents.sidebar.emptyPrefix') }}<code class="px-1 py-0.5 rounded bg-hover">worker-agent</code>{{ t('agents.sidebar.emptySuffix') }}
    </div>
    <div v-else-if="filteredWorkers.length === 0" class="p-4 text-xs text-fg-muted">
      {{ t('agents.sidebar.noMatch') }}
    </div>
    <div
      v-else
      class="flex lg:flex-col gap-2.5 overflow-x-auto lg:overflow-x-visible lg:overflow-y-auto lg:max-h-[calc(100vh-230px)] p-3"
    >
      <button
        v-for="wk in filteredWorkers"
        :key="wk.id"
        type="button"
        class="min-w-[228px] lg:min-w-0 w-full text-left rounded-md border p-3 transition-colors space-y-2"
        :class="
          selectedWorkerId === wk.id
            ? 'border-line-strong bg-active'
            : 'border-line bg-inset/50 hover:border-line-strong hover:bg-hover/60'
        "
        @click="emit('select', wk.id)"
      >
        <div class="flex items-center justify-between gap-2">
          <div class="flex items-center gap-1.5 min-w-0">
            <span
              class="h-2 w-2 rounded-full shrink-0"
              :class="wk.online ? 'bg-emerald-500' : 'bg-fg-subtle'"
            />
            <span class="text-xs font-semibold text-fg truncate">{{ wk.name }}</span>
            <span
              v-if="wk.connectionMode === 'dial'"
              class="text-[10px] px-1.5 py-0.5 rounded-md border border-line bg-inset/80 text-fg-muted shrink-0"
            >
              {{ t('agents.sidebar.modeDial') }}
            </span>
            <span class="text-[10px] px-1.5 py-0.5 rounded-md border border-line bg-inset/60 text-fg-muted shrink-0">
              {{ wk.region || 'AUTO' }}
            </span>
          </div>
          <span class="text-[10px] font-mono text-fg-muted shrink-0">{{ t('agents.sidebar.inboundsCount', { count: wk.inboundsCount }) }}</span>
        </div>

        <div class="flex items-center justify-between gap-2 text-[11px] font-mono text-fg-muted">
          <span class="truncate">{{ formatPublicHost(wk.publicHost, hideIp) }}</span>
          <span class="shrink-0">v{{ wk.appliedVersion }}/v{{ wk.configVersion }}</span>
        </div>

        <div v-if="wk.metrics" class="space-y-1 pt-0.5">
          <div class="flex items-center justify-between text-[10px] font-mono text-fg-muted">
            <span>CPU {{ wk.metrics.cpuPercent.toFixed(0) }}%</span>
            <span>MEM {{ getMemPercent(wk.metrics) }}%</span>
          </div>
          <div class="grid grid-cols-2 gap-1.5">
            <div class="h-1.5 rounded-full bg-line overflow-hidden">
              <div
                class="h-full rounded-full transition-all"
                :class="wk.metrics.cpuPercent >= 85 ? 'bg-rose-500' : 'bg-emerald-500'"
                :style="{ width: `${Math.min(100, wk.metrics.cpuPercent)}%` }"
              />
            </div>
            <div class="h-1.5 rounded-full bg-line overflow-hidden">
              <div
                class="h-full rounded-full bg-sky-500 transition-all"
                :style="{ width: `${getMemPercent(wk.metrics)}%` }"
              />
            </div>
          </div>
        </div>
      </button>
    </div>
  </aside>
</template>

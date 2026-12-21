<script lang="ts" setup>
import { computed, ref } from 'vue';
import { Boxes, ClipboardList, Server, Zap } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { buildPanelPath } from '@/utils/panel-path.js';

interface TrafficStats {
  used?: string | number;
  total?: string | number;
  percentage?: number | string;
}

const { t } = useI18n();

const props = withDefaults(
  defineProps<{
    formattedTotalRemainingTraffic?: string;
    trafficStats: TrafficStats;
    manualNodesCount?: number;
    enabledManualNodesCount?: number;
    activeSubscriptionsCount?: number;
    subscriptionsCount?: number;
    totalNodesCount?: number;
    activeProfilesCount?: number;
  }>(),
  {
    formattedTotalRemainingTraffic: '0 B',
    manualNodesCount: 0,
    enabledManualNodesCount: 0,
    activeSubscriptionsCount: 0,
    subscriptionsCount: 0,
    totalNodesCount: 0,
    activeProfilesCount: 0,
  },
);

const emit = defineEmits<{
  navigate: [path: string, query?: Record<string, string>];
}>();

const trafficDisplay = computed(() => {
  const parts = props.formattedTotalRemainingTraffic.split(' ');
  return {
    value: parts[0] || props.formattedTotalRemainingTraffic,
    unit: parts[1] || '',
  };
});

const trafficUsedPercentage = computed(() => Number(props.trafficStats?.percentage || 0));
const remainingTrafficPercentage = computed(() => Math.max(0, 100 - trafficUsedPercentage.value));
const hasTrafficWarning = computed(() => props.subscriptionsCount > 0 && remainingTrafficPercentage.value <= 20);
const hasSubscriptionWarning = computed(() => props.subscriptionsCount === 0 || props.activeSubscriptionsCount === 0);
const hasNodeWarning = computed(() => props.subscriptionsCount > 0 && props.totalNodesCount === 0);
const hasManualNodeWarning = computed(() => props.manualNodesCount > 0 && props.enabledManualNodesCount === 0);
const hasProfileWarning = computed(() => props.activeProfilesCount === 0);

const isVisible = ref(true);

const cardBaseClass =
  'stat-card group relative flex w-full min-w-0 text-left rounded-[var(--mihub-radius-card-shell)] cursor-pointer focus-visible:outline-hidden';
const normalCardClass = '';
const warningCardClass = '';

const navigate = (path: string, query: Record<string, string> = {}): void => {
  emit('navigate', path, query);
};
</script>

<template>
  <div class="grid grid-cols-2 md:grid-cols-4 gap-3 sm:gap-4">
    <button
      :class="[cardBaseClass, { 'stat-card-visible': isVisible }]"
      data-testid="stat-card-traffic"
      style="--delay: 0ms"
      type="button"
      @click="
        navigate(
          buildPanelPath('/sources'),
          hasTrafficWarning ? { tab: 'airports', status: 'low-traffic' } : { tab: 'airports' },
        )
      "
    >
      <div
        :class="hasTrafficWarning ? warningCardClass : normalCardClass"
        class="stat-card-surface bezel-card bezel-card-interactive flex h-full w-full flex-col items-stretch group-focus-visible:border-line-strong"
      >
        <div class="bezel-card-inner flex flex-1 flex-col p-3.5 sm:p-4">
          <div class="flex w-full items-center justify-between mb-2.5">
            <h3 class="text-xs font-medium text-fg-muted uppercase tracking-wider">
              {{ t('dashboard.remainingTraffic') }}
            </h3>
            <span class="text-fg-subtle group-hover:text-fg transition-colors">
              <Zap class="h-4 w-4" stroke-width="1.5" />
            </span>
          </div>
          <p class="text-2xl font-semibold text-fg tracking-tight leading-none font-mono">
            {{ trafficDisplay.value }}
            <span class="ml-1 text-xs font-normal text-fg-subtle font-mono">{{ trafficDisplay.unit }}</span>
          </p>
          <div class="mt-auto pt-3 w-full">
            <div class="w-full bg-active rounded-full h-1 overflow-hidden">
              <div
                :class="hasTrafficWarning ? 'bg-amber-500' : 'bg-accent'"
                :style="{ width: isVisible ? remainingTrafficPercentage + '%' : '0%' }"
                class="h-1 rounded-full transition-all duration-1000 ease-out"
              ></div>
            </div>
          </div>
        </div>
        <div class="bezel-card-tray">
          <p class="text-xs flex w-full min-w-0 items-center gap-1.5 text-fg-muted font-mono">
            <span
              :class="hasTrafficWarning ? 'bg-amber-500' : 'bg-emerald-500'"
              class="inline-block w-1.5 h-1.5 rounded-full shrink-0"
            ></span>
            <span
              :title="
                hasTrafficWarning
                  ? t('dashboard.trafficLow')
                  : t('dashboard.trafficUsed', {
                      used: trafficStats.used,
                      total: trafficStats.total,
                    })
              "
              class="truncate"
            >
              {{
                hasTrafficWarning
                  ? t('dashboard.trafficLow')
                  : t('dashboard.trafficUsed', {
                      used: trafficStats.used,
                      total: trafficStats.total,
                    })
              }}
            </span>
          </p>
        </div>
      </div>
    </button>

    <button
      :class="[cardBaseClass, { 'stat-card-visible': isVisible }]"
      data-testid="stat-card-nodes"
      style="--delay: 100ms"
      type="button"
      @click="navigate(buildPanelPath('/sources'), { tab: 'nodes' })"
    >
      <div
        :class="hasManualNodeWarning ? warningCardClass : normalCardClass"
        class="stat-card-surface bezel-card bezel-card-interactive flex h-full w-full flex-col items-stretch group-focus-visible:border-line-strong"
      >
        <div class="bezel-card-inner flex flex-1 flex-col p-3.5 sm:p-4">
          <div class="flex w-full items-center justify-between mb-2.5">
            <h3 class="text-xs font-medium text-fg-muted uppercase tracking-wider">
              {{ t('dashboard.manualNodes') }}
            </h3>
            <span class="text-fg-subtle group-hover:text-fg transition-colors">
              <Server class="h-4 w-4" stroke-width="1.5" />
            </span>
          </div>
          <p class="text-2xl font-semibold text-fg tracking-tight leading-none font-mono">
            {{ enabledManualNodesCount }}
            <span class="text-xs font-normal text-fg-subtle font-mono">/ {{ manualNodesCount }}</span>
          </p>
        </div>
        <div class="bezel-card-tray">
          <p class="text-xs flex w-full min-w-0 items-center gap-1.5 text-fg-muted font-mono">
            <span
              :class="hasManualNodeWarning ? 'bg-amber-500' : manualNodesCount === 0 ? 'bg-zinc-500' : 'bg-emerald-500'"
              class="inline-block w-1.5 h-1.5 rounded-full shrink-0"
            ></span>
            <span
              :title="
                hasManualNodeWarning
                  ? t('dashboard.allManualNodesDisabled')
                  : manualNodesCount === 0
                    ? t('dashboard.noManualNodes')
                    : t('dashboard.enabledManualNodes', {
                        count: enabledManualNodesCount,
                      })
              "
              class="truncate"
            >
              {{
                hasManualNodeWarning
                  ? t('dashboard.allManualNodesDisabled')
                  : manualNodesCount === 0
                    ? t('dashboard.noManualNodes')
                    : t('dashboard.enabledManualNodes', {
                        count: enabledManualNodesCount,
                      })
              }}
            </span>
          </p>
        </div>
      </div>
    </button>

    <button
      :class="[cardBaseClass, { 'stat-card-visible': isVisible }]"
      data-testid="stat-card-subscriptions"
      style="--delay: 200ms"
      type="button"
      @click="
        navigate(
          buildPanelPath('/sources'),
          hasSubscriptionWarning
            ? { tab: 'airports', status: subscriptionsCount === 0 ? 'missing' : 'disabled' }
            : hasNodeWarning
              ? { tab: 'airports', status: 'zero-nodes' }
              : { tab: 'airports' },
        )
      "
    >
      <div
        :class="hasSubscriptionWarning || hasNodeWarning ? warningCardClass : normalCardClass"
        class="stat-card-surface bezel-card bezel-card-interactive flex h-full w-full flex-col items-stretch group-focus-visible:border-line-strong"
      >
        <div class="bezel-card-inner flex flex-1 flex-col p-3.5 sm:p-4">
          <div class="flex w-full items-center justify-between mb-2.5">
            <h3 class="text-xs font-medium text-fg-muted uppercase tracking-wider">
              {{ t('dashboard.activeSubscriptions') }}
            </h3>
            <span class="text-fg-subtle group-hover:text-fg transition-colors">
              <Boxes class="h-4 w-4" stroke-width="1.5" />
            </span>
          </div>
          <p class="text-2xl font-semibold text-fg tracking-tight leading-none font-mono">
            {{ activeSubscriptionsCount }}
            <span class="text-xs font-normal text-fg-subtle font-mono">/ {{ subscriptionsCount }}</span>
          </p>
        </div>
        <div class="bezel-card-tray">
          <p class="text-xs flex w-full min-w-0 items-center gap-1.5 text-fg-muted font-mono">
            <span
              :class="hasSubscriptionWarning || hasNodeWarning ? 'bg-amber-500' : 'bg-emerald-500'"
              class="inline-block w-1.5 h-1.5 rounded-full shrink-0"
            ></span>
            <span
              :title="
                hasSubscriptionWarning
                  ? t('dashboard.needsEnableSubscriptions')
                  : hasNodeWarning
                    ? t('dashboard.needsRefreshNodes')
                    : t('dashboard.normalRunningWithNodes', { count: totalNodesCount })
              "
              class="truncate"
              >{{
                hasSubscriptionWarning
                  ? t('dashboard.needsEnableSubscriptions')
                  : hasNodeWarning
                    ? t('dashboard.needsRefreshNodes')
                    : t('dashboard.normalRunningWithNodes', { count: totalNodesCount })
              }}</span
            >
          </p>
        </div>
      </div>
    </button>

    <button
      :class="[cardBaseClass, { 'stat-card-visible': isVisible }]"
      data-testid="stat-card-profiles"
      style="--delay: 300ms"
      type="button"
      @click="
        navigate(
          buildPanelPath('/subscriptions'),
          hasProfileWarning ? { tab: 'profiles', focus: 'profiles' } : { tab: 'profiles' },
        )
      "
    >
      <div
        :class="hasProfileWarning ? warningCardClass : normalCardClass"
        class="stat-card-surface bezel-card bezel-card-interactive flex h-full w-full flex-col items-stretch group-focus-visible:border-line-strong"
      >
        <div class="bezel-card-inner flex flex-1 flex-col p-3.5 sm:p-4">
          <div class="flex w-full items-center justify-between mb-2.5">
            <h3 class="text-xs font-medium text-fg-muted uppercase tracking-wider">
              {{ t('dashboard.combinedSubscriptions') }}
            </h3>
            <span class="text-fg-subtle group-hover:text-fg transition-colors">
              <ClipboardList class="h-4 w-4" stroke-width="1.5" />
            </span>
          </div>
          <p class="text-2xl font-semibold text-fg tracking-tight leading-none font-mono">
            {{ activeProfilesCount }}
          </p>
        </div>
        <div class="bezel-card-tray">
          <p class="text-xs flex w-full min-w-0 items-center gap-1.5 text-fg-muted font-mono">
            <span
              :class="hasProfileWarning ? 'bg-amber-500' : 'bg-emerald-500'"
              class="inline-block w-1.5 h-1.5 rounded-full shrink-0"
            ></span>
            <span
              :title="
                hasProfileWarning
                  ? t('dashboard.needsCreateProfile')
                  : t('dashboard.publishedProfiles', { count: activeProfilesCount })
              "
              class="truncate"
            >
              {{
                hasProfileWarning
                  ? t('dashboard.needsCreateProfile')
                  : t('dashboard.publishedProfiles', { count: activeProfilesCount })
              }}
            </span>
          </p>
        </div>
      </div>
    </button>
  </div>
</template>

<style scoped>
.stat-card {
  box-shadow: none;
  opacity: 0;
  transform: translateY(20px) scale(0.95);
  transition:
    opacity 0.6s ease-out,
    transform 0.2s cubic-bezier(0.16, 1, 0.3, 1);
  transition-delay: 0ms;
}

.stat-card-surface {
  transition:
    transform 0.2s cubic-bezier(0.16, 1, 0.3, 1),
    box-shadow 0.2s ease,
    background-color 0.2s ease,
    border-color 0.2s ease,
    color 0.2s ease;
}

.stat-card-visible {
  opacity: 1;
  transform: translateY(0) scale(1);
}

.stat-card-visible:hover {
  z-index: 10;
}

.stat-card-visible:hover .stat-card-surface {
  transform: translateY(-1px);
}

.stat-card-visible:active .stat-card-surface {
  transform: translateY(0);
}

@media (prefers-reduced-motion: reduce) {
  .stat-card,
  .stat-card-surface {
    opacity: 1;
    transform: none;
    transition: none;
  }
}
</style>

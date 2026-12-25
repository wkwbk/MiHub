<script lang="ts" setup>
import {
  Activity,
  ArrowDownUp,
  ChevronDown,
  ChevronRight,
  Loader2,
  Plus,
  RotateCcw,
  SlidersHorizontal,
  Trash2,
} from '@lucide/vue';
import TrafficPair from '@/components/shared/TrafficPair.vue';
import { Badge } from '@/components/ui/badge/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Dialog, DialogBody, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog/index.js';
import { SegmentedControl } from '@/components/ui/segmented-control/index.js';
import { formatBytes } from '@/core/utils/format-utils.js';
import MetricsSparkChart from './MetricsSparkChart.vue';
import { HOUR_WINDOW_OPTIONS, MAX_CUSTOM_TARGETS, useHostNetDiag } from './composables/useHostNetDiag.js';
import type { WorkerInfo } from './types.js';

const props = defineProps<{
  worker: WorkerInfo;
}>();

const emit = defineEmits<{
  flash: [message: string, isError?: boolean];
}>();

const {
  t,
  selectedHours,
  hasLoaded,
  runningTest,
  latest,
  history,
  expandedCarrier,
  configOpen,
  savingConfig,
  draftTargets,
  chartTimestamps,
  carrierSeries,
  carrierSummaries,
  latencyAxisLabels,
  trafficStats,
  trafficTimestamps,
  trafficSeries,
  trafficAxisLabels,
  triggerNetDiag,
  openConfigModal,
  addDraftTarget,
  removeDraftTarget,
  saveCustomTargets,
  resetDefaultTargets,
  getHopBackboneLabel,
  formatTrafficBytes,
  formatTrafficTime,
  formatMs,
  formatChartTime,
  formatTimeShort,
  toggleHops,
} = useHostNetDiag(props, emit);
</script>

<template>
  <section id="host-netdiag-card" class="bezel-card text-xs" data-testid="host-netdiag-card">
    <!-- Section Header (Outer Top Tray, matching HostOverviewCard) -->
    <div class="bezel-card-tray-top flex-wrap">
      <div>
        <h3 class="text-sm font-semibold text-fg">{{ t('agents.netdiag.title') }}</h3>
        <p class="text-[11px] text-fg-muted mt-0.5 flex flex-wrap items-center gap-x-2">
          <span>{{ t('agents.netdiag.sampleIntervalHint') }}</span>
          <template v-if="latest?.testedAt">
            <span>·</span>
            <span class="font-mono">{{ t('agents.netdiag.testedAt', { time: formatTimeShort(latest.testedAt) }) }}</span>
          </template>
          <template v-if="latest?.routeTestedAt">
            <span>·</span>
            <span class="font-mono">{{ t('agents.netdiag.routeTestedAt', { time: formatTimeShort(latest.routeTestedAt) }) }}</span>
          </template>
        </p>
      </div>

      <div class="flex flex-wrap items-center gap-2 w-full sm:w-auto">
        <SegmentedControl
          :model-value="String(selectedHours)"
          :options="HOUR_WINDOW_OPTIONS"
          class="font-mono"
          item-class="px-2 text-[11px]"
          size="sm"
          @update:model-value="
            (val) => {
              const n = Number(val);
              if (n === 1 || n === 6 || n === 12 || n === 24) selectedHours = n;
            }
          "
        />
        <button
          class="inline-flex h-8 px-2.5 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-card-inner text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors cursor-pointer"
          data-testid="netdiag-config-toggle"
          type="button"
          @click="openConfigModal"
        >
          <SlidersHorizontal class="h-3.5 w-3.5" />
          <span>{{ t('agents.netdiag.configTargets') }}</span>
        </button>
        <button
          :disabled="!worker.online || runningTest"
          class="inline-flex h-8 px-3 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors disabled:opacity-50 cursor-pointer"
          data-testid="netdiag-trigger-btn"
          type="button"
          @click="triggerNetDiag"
        >
          <Loader2 v-if="runningTest" class="h-3.5 w-3.5 animate-spin" />
          <Activity v-else class="h-3.5 w-3.5" />
          <span>{{ t('agents.netdiag.triggerNow') }}</span>
        </button>
      </div>
    </div>

    <div class="bezel-card-inner bezel-sections overflow-hidden">
      <!-- Row 1: Borderless Multi-Carrier Latency Line Chart -->
      <div
        v-if="!hasLoaded && (!latest || !latest.results || latest.results.length === 0) && carrierSeries.length === 0"
        class="flex items-center justify-center gap-2 py-8 text-fg-muted"
        data-testid="netdiag-routes-loading"
      >
        <Loader2 class="h-3.5 w-3.5 animate-spin shrink-0" />
        <span>{{ t('agents.netdiag.loadingRoutes') }}</span>
      </div>

      <div v-else class="space-y-3">
        <div class="flex flex-wrap items-start justify-between gap-2">
          <div>
            <div class="inline-flex items-center gap-1.5 font-medium text-fg">
              <Activity class="h-3.5 w-3.5 text-fg-subtle" />
              {{
                t('agents.netdiag.trendTitle', {
                  hours: selectedHours,
                  count: history.length,
                })
              }}
            </div>
          </div>
          <div class="flex flex-wrap items-center gap-x-3.5 gap-y-1 text-[11px] font-mono tabular-nums">
            <span
              v-for="summary in carrierSummaries"
              :key="summary.carrier"
              class="inline-flex items-center gap-1.5"
            >
              <span :style="{ backgroundColor: summary.color }" class="h-2 w-2 rounded-full shrink-0" />
              <span class="font-semibold text-fg">{{ summary.carrier }}</span>
              <span v-if="summary.latestMs !== null" class="text-fg">{{ summary.latestMs }}ms</span>
              <span v-if="summary.avgMs !== null" class="text-fg-subtle">
                ({{ t('agents.netdiag.avgLabel', { val: `${summary.avgMs}ms` }) }})
              </span>
            </span>
          </div>
        </div>

        <template v-if="carrierSeries.length > 0">
          <MetricsSparkChart
            :format-missing="t('agents.telemetry.timeout')"
            :format-time="formatChartTime"
            :format-value="formatMs"
            :height="148"
            :min-ceiling="50"
            :series="carrierSeries"
            :show-grid="true"
            :timestamps="chartTimestamps"
          />
          <div
            v-if="latencyAxisLabels.length > 0"
            class="flex items-center justify-between text-[10px] font-mono text-fg-subtle"
            data-testid="netdiag-latency-axis"
          >
            <span v-for="(lbl, idx) in latencyAxisLabels" :key="idx">{{ lbl }}</span>
          </div>
        </template>
        <div
          v-else
          class="py-6 text-center text-fg-muted"
          data-testid="netdiag-chart-empty"
        >
          {{ t('agents.netdiag.emptyChart', { hours: selectedHours }) }}
        </div>
      </div>

      <!-- Row 2: Borderless 24-hour Node Traffic Distribution Line Chart -->
      <div class="space-y-3">
        <div class="flex flex-wrap items-start justify-between gap-2">
          <div>
            <div class="inline-flex items-center gap-1.5 font-medium text-fg">
              <ArrowDownUp class="h-3.5 w-3.5 text-fg-subtle" />
              {{ t('agents.netdiag.trafficTitle') }}
            </div>
            <div v-if="hasLoaded" class="mt-0.5 flex flex-wrap items-center gap-x-2.5 gap-y-0.5 text-[11px] font-mono text-fg-subtle tabular-nums">
              <span>{{
                t('agents.netdiag.trafficTotal', {
                  total: formatBytes(trafficStats.totalUp + trafficStats.totalDown),
                })
              }}</span>
              <span>·</span>
              <TrafficPair
                :down="formatBytes(trafficStats.totalDown)"
                :up="formatBytes(trafficStats.totalUp)"
                class="text-[11px] text-fg-muted"
              />
            </div>
          </div>

          <div class="flex flex-wrap items-center gap-3 text-[11px] font-mono tabular-nums">
            <span class="inline-flex items-center gap-1.5 text-fg-muted">
              <span class="h-2 w-2 rounded-full bg-emerald-500" />
              {{ t('agents.netdiag.downlink') }}
            </span>
            <span class="inline-flex items-center gap-1.5 text-fg-muted">
              <span class="h-2 w-2 rounded-full bg-sky-500" />
              {{ t('agents.netdiag.uplink') }}
            </span>
          </div>
        </div>

        <div
          v-if="!hasLoaded && trafficStats.buckets.length === 0"
          class="flex items-center justify-center gap-2 py-6 text-fg-muted"
          data-testid="netdiag-traffic-loading"
        >
          <Loader2 class="h-3.5 w-3.5 animate-spin shrink-0" />
          <span>{{ t('agents.netdiag.loadingTraffic') }}</span>
        </div>

        <div v-else-if="trafficStats.buckets.length === 0" class="py-6 text-center text-fg-muted">
          {{ t('agents.netdiag.emptyTraffic') }}
        </div>

        <div v-else class="space-y-1.5" data-testid="netdiag-traffic-chart">
          <MetricsSparkChart
            :format-time="formatTrafficTime"
            :format-value="formatTrafficBytes"
            :height="128"
            :min-ceiling="1024"
            :series="trafficSeries"
            :show-grid="true"
            :timestamps="trafficTimestamps"
          />
          <div class="flex items-center justify-between text-[10px] font-mono text-fg-subtle">
            <span v-for="(lbl, idx) in trafficAxisLabels" :key="idx">{{ lbl }}</span>
          </div>
        </div>
      </div>

      <!-- Row 3 (Bottom): Carrier Return Routes & Collapsible Traceroute Hops -->
      <template v-if="hasLoaded || (latest?.results && latest.results.length > 0)">
        <div
          v-if="!latest || !latest.results || latest.results.length === 0"
          class="py-6 text-center text-fg-muted"
        >
          {{ t('agents.netdiag.emptyRoutes') }}
        </div>

        <div v-else class="bezel-section-raw divide-y divide-line-subtle">
          <div v-for="item in latest.results" :key="item.carrier + item.name">
            <button
              class="flex w-full flex-wrap items-center justify-between gap-2 px-3.5 py-2.5 text-left transition-colors hover:bg-hover/40 sm:px-4 cursor-pointer"
              type="button"
              @click="toggleHops(item.carrier + item.name)"
            >
              <div class="flex items-center gap-2 min-w-0">
                <ChevronDown
                  v-if="expandedCarrier[item.carrier + item.name]"
                  class="h-3.5 w-3.5 text-fg-muted shrink-0"
                />
                <ChevronRight v-else class="h-3.5 w-3.5 text-fg-muted shrink-0" />
                <span class="px-1.5 py-0.5 rounded-sm bg-hover font-mono font-semibold text-fg uppercase text-[10px]">
                  {{ item.carrier }}
                </span>
                <span class="font-medium text-fg">{{ item.name }}</span>
                <span class="font-mono text-[11px] text-fg-muted truncate">{{ item.target }}</span>
              </div>

              <div class="flex items-center gap-2.5 text-[11px] shrink-0">
                <Badge v-if="item.route" size="xs" variant="success">
                  {{ item.route }}
                </Badge>
                <span v-if="item.error" :title="item.error" class="font-mono text-status-danger truncate max-w-md">
                  {{ item.error }}
                </span>
                <template v-else>
                  <span class="font-mono tabular-nums text-fg">{{ Math.round(item.avgMs) }} ms</span>
                  <span class="font-mono tabular-nums text-fg-muted">{{
                    t('agents.netdiag.lossPct', { pct: item.lossPct })
                  }}</span>
                </template>
              </div>
            </button>

            <div
              v-if="expandedCarrier[item.carrier + item.name]"
              class="space-y-2 border-t border-line-subtle bg-inset/40 px-3.5 py-3 text-[11px] text-fg-muted sm:px-4"
              data-testid="netdiag-hops-panel"
            >
              <template v-if="item.hops && item.hops.length > 0">
                <div class="text-[11px] text-fg-muted">
                  {{ t('agents.netdiag.hopsHint') }}
                </div>
                <div class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-1.5">
                  <div
                    v-for="(hop, idx) in item.hops"
                    :key="idx"
                    :class="
                      getHopBackboneLabel(hop)
                        ? 'border-emerald-500/35 bg-emerald-500/10 text-fg'
                        : 'border-line-subtle bg-surface/60 text-fg-muted'
                    "
                    class="flex items-center justify-between gap-2 rounded-sm border px-2 py-1 min-w-0"
                  >
                    <div class="flex items-center gap-1.5 font-mono min-w-0">
                      <span class="text-[10px] text-fg-subtle shrink-0">#{{ idx + 1 }}</span>
                      <span class="truncate">{{ hop }}</span>
                    </div>
                    <Badge v-if="getHopBackboneLabel(hop)" class="shrink-0" size="2xs" variant="success">
                      {{ getHopBackboneLabel(hop) }}
                    </Badge>
                  </div>
                </div>
              </template>
              <div v-else class="font-mono text-fg-subtle">
                {{ t('agents.netdiag.noHops') }}
              </div>
            </div>
          </div>
        </div>
      </template>
    </div>

    <!-- Custom Probe Targets Modal -->
    <Dialog
      :open="configOpen"
      @update:open="
        (val) => {
          if (!savingConfig) configOpen = val;
        }
      "
    >
      <DialogContent :aria-describedby="undefined" size="2xl">
        <DialogHeader>
          <DialogTitle>{{ t('agents.netdiag.configTitle') }}</DialogTitle>
          <p class="text-xs text-fg-muted mt-0.5">
            {{ t('agents.netdiag.configHint') }}
          </p>
        </DialogHeader>

        <DialogBody class="space-y-3" data-testid="netdiag-config-drawer">
          <div class="grid grid-cols-12 items-center gap-2 text-[11px] font-medium text-fg-muted px-0.5">
            <span class="col-span-3 sm:col-span-2">{{ t('agents.netdiag.targetCarrier') }}</span>
            <span class="col-span-4 sm:col-span-3">{{ t('agents.netdiag.targetName') }}</span>
            <span class="col-span-4 sm:col-span-6">{{ t('agents.netdiag.targetAddr') }}</span>
            <span class="col-span-1" />
          </div>

          <div class="space-y-2">
            <div v-for="(row, idx) in draftTargets" :key="idx" class="grid grid-cols-12 items-center gap-2">
              <input
                v-model="row.carrier"
                :disabled="savingConfig"
                :placeholder="t('agents.netdiag.targetCarrier')"
                class="col-span-3 sm:col-span-2 h-8 rounded-md border border-line bg-surface px-2.5 font-mono text-xs text-fg uppercase placeholder:normal-case focus:border-line-strong focus:outline-none disabled:opacity-50"
                maxlength="12"
                spellcheck="false"
                type="text"
              />
              <input
                v-model="row.name"
                :disabled="savingConfig"
                :placeholder="t('agents.netdiag.targetName')"
                class="col-span-4 sm:col-span-3 h-8 rounded-md border border-line bg-surface px-2.5 text-xs text-fg focus:border-line-strong focus:outline-none disabled:opacity-50"
                maxlength="32"
                spellcheck="false"
                type="text"
              />
              <input
                v-model="row.addr"
                :disabled="savingConfig"
                :placeholder="t('agents.netdiag.targetAddr')"
                class="col-span-4 sm:col-span-6 h-8 rounded-md border border-line bg-surface px-2.5 font-mono text-xs text-fg focus:border-line-strong focus:outline-none disabled:opacity-50"
                spellcheck="false"
                type="text"
              />
              <button
                :aria-label="t('agents.netdiag.removeTargetAria')"
                :disabled="draftTargets.length <= 1 || savingConfig"
                class="col-span-1 inline-flex h-8 items-center justify-center rounded-md border border-line bg-transparent text-fg-muted hover:border-status-danger-border hover:text-status-danger transition-colors disabled:opacity-40 cursor-pointer"
                type="button"
                @click="removeDraftTarget(idx)"
              >
                <Trash2 class="h-3.5 w-3.5" />
              </button>
            </div>
          </div>

          <div class="pt-1">
            <Button
              :disabled="draftTargets.length >= MAX_CUSTOM_TARGETS || savingConfig"
              data-testid="netdiag-add-target-btn"
              size="sm"
              type="button"
              variant="secondary"
              @click="addDraftTarget"
            >
              <Plus class="h-3.5 w-3.5" />
              {{ t('agents.netdiag.addTarget') }}
            </Button>
          </div>
        </DialogBody>

        <DialogFooter class="flex-wrap items-center justify-between gap-2 sm:justify-between">
          <Button
            :disabled="savingConfig"
            data-testid="netdiag-reset-targets-btn"
            size="sm"
            type="button"
            variant="ghost"
            @click="resetDefaultTargets"
          >
            <RotateCcw class="h-3.5 w-3.5" />
            {{ t('agents.netdiag.resetDefault') }}
          </Button>
          <div class="flex items-center gap-2">
            <Button
              :disabled="savingConfig"
              size="sm"
              type="button"
              variant="secondary"
              @click="configOpen = false"
            >
              {{ t('agents.netdiag.cancel') }}
            </Button>
            <Button
              :disabled="savingConfig"
              data-testid="netdiag-save-targets-btn"
              size="sm"
              type="button"
              variant="default"
              @click="saveCustomTargets"
            >
              <Loader2 v-if="savingConfig" class="h-3.5 w-3.5 animate-spin" />
              {{ t('agents.netdiag.saveConfig') }}
            </Button>
          </div>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  </section>
</template>

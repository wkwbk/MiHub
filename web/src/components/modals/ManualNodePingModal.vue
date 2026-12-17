<script lang="ts" setup>
import { computed, ref, watch } from 'vue';
import type { ManualNodeItem } from '@/core/types.js';
import { Activity, Cpu, Gauge, Globe, Loader2, ShieldCheck } from '@lucide/vue';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import { DEFAULT_PROBE_URL } from '@/core/domain/default-settings.js';
import {
  type AgentProbeMode,
  type AgentProbeSettings,
  DEFAULT_AGENT_PROBE_SETTINGS,
  type NodeProbePreset,
  normalizeAgentProbeSettings,
  type PingMode,
} from '@/composables/useManualNodes.js';
import { useI18n } from '@/i18n/index.js';

type PingScope = 'all' | 'filtered' | 'selected';
const { t } = useI18n();

const props = withDefaults(
  defineProps<{
    show?: boolean;
    probePreset?: NodeProbePreset;
    refreshEntryDns?: boolean;
    pingMode?: PingMode | string;
    agentProbeMode?: AgentProbeMode;
    agentProbeSettings?: Partial<AgentProbeSettings>;
    availableProbeCores?: string[] | null;
    manualNodes?: ManualNodeItem[];
    filteredNodes?: ManualNodeItem[];
    selectedNodeIds?: Set<string>;
    hasActiveFilters?: boolean;
    isPingingAll?: boolean;
    isInspectingNodes?: boolean;
  }>(),
  {
    show: false,
    probePreset: undefined,
    refreshEntryDns: false,
    pingMode: 'tcping',
    agentProbeMode: 'geo',
    agentProbeSettings: () => ({ ...DEFAULT_AGENT_PROBE_SETTINGS }),
    availableProbeCores: null,
    manualNodes: () => [],
    filteredNodes: () => [],
    selectedNodeIds: () => new Set<string>(),
    hasActiveFilters: false,
    isPingingAll: false,
    isInspectingNodes: false,
  },
);

const emit = defineEmits<{
  'update:show': [value: boolean];
  'update:probePreset': [preset: NodeProbePreset];
  'update:refreshEntryDns': [value: boolean];
  'update:pingMode': [mode: PingMode];
  'update:agentProbeMode': [mode: AgentProbeMode];
  'update:agentProbeSettings': [patch: Partial<AgentProbeSettings>];
  'refresh-probe-cores': [];
  'open-core-manager': [];
  confirm: [payload: { targetIds: string[] | null; preset: NodeProbePreset; refreshEntry: boolean }];
}>();

const effectivePreset = computed<NodeProbePreset>(() => {
  if (props.probePreset) {
    return props.probePreset;
  }
  if (props.pingMode === 'agent') {
    return props.agentProbeMode === 'speed' ? 'speed' : 'standard';
  }
  return 'tcping';
});

const resolvedSettings = computed(() => normalizeAgentProbeSettings(props.agentProbeSettings));

const TEST_URL_PRESETS = [
  { label: 'gstatic 204', url: DEFAULT_PROBE_URL },
  { label: 'CF 204', url: 'https://cp.cloudflare.com/generate_204' },
];

const DOWNLOAD_URL_PRESETS = [
  { label: 'CF 25MB', url: 'https://speed.cloudflare.com/__down?bytes=25000000' },
  { label: 'CF 50MB', url: 'https://speed.cloudflare.com/__down?bytes=50000000' },
  { label: 'CacheFly 10MB', url: 'https://cachefly.cachefly.net/10mb.test' },
  { label: 'CacheFly 50MB', url: 'https://cachefly.cachefly.net/50mb.test' },
  { label: 'OVH 10MB', url: 'https://proof.ovh.net/files/10Mb.dat' },
];

const CONCURRENCY_OPTIONS = [1, 2, 3, 4, 6, 8, 10];
const TIMEOUT_OPTIONS = [5, 8, 10, 15, 20, 30];

const scope = ref<PingScope>('all');

const selectedNodes = computed(() => {
  const idSet = props.selectedNodeIds;
  if (!idSet || idSet.size === 0) return [];
  return props.manualNodes.filter((n) => idSet.has(n.id) && Boolean(n.url));
});

const filteredTargetNodes = computed(() => props.filteredNodes.filter((n) => Boolean(n.url)));
const enabledNodes = computed(() => props.manualNodes.filter((n) => n.enabled !== false && Boolean(n.url)));

watch(
  () => props.show,
  (open) => {
    if (!open) return;
    emit('refresh-probe-cores');
    if (selectedNodes.value.length > 0) {
      scope.value = 'selected';
    } else if (props.hasActiveFilters) {
      scope.value = 'filtered';
    } else {
      scope.value = 'all';
    }
  },
  { immediate: true },
);

const isAgentUnavailable = computed(() => props.availableProbeCores !== null && props.availableProbeCores.length === 0);

const isRunning = computed(() => props.isPingingAll || props.isInspectingNodes);

const isAgentPreset = computed(() => effectivePreset.value === 'standard' || effectivePreset.value === 'speed');

const formattedAvailableCores = computed(() =>
  (props.availableProbeCores || []).map((c) => (c === 'xray' ? 'Xray' : c)).join(' · '),
);

const targetIds = computed<string[]>(() => {
  if (scope.value === 'selected' && selectedNodes.value.length > 0) {
    return selectedNodes.value.map((n) => n.id);
  }
  if (scope.value === 'filtered' && props.hasActiveFilters) {
    return filteredTargetNodes.value.map((n) => n.id);
  }
  return enabledNodes.value.map((n) => n.id);
});

const canConfirm = computed(
  () => !isRunning.value && targetIds.value.length > 0 && !(isAgentPreset.value && isAgentUnavailable.value),
);

const confirmLabel = computed(() => {
  if (isRunning.value) return t('manualNodes.pingInProgress');
  return t('manualNodes.pingStartBtn', { count: targetIds.value.length });
});

function selectPreset(preset: NodeProbePreset) {
  if ((preset === 'standard' || preset === 'speed') && isAgentUnavailable.value) {
    return;
  }
  emit('update:probePreset', preset);
  if (preset === 'tcping') {
    emit('update:pingMode', 'tcping');
  } else if (preset === 'standard') {
    emit('update:pingMode', 'agent');
    emit('update:agentProbeMode', 'geo');
  } else if (preset === 'speed') {
    emit('update:pingMode', 'agent');
    emit('update:agentProbeMode', 'speed');
  }
}

function handleConfirm() {
  emit('update:show', false);
  emit('confirm', {
    targetIds: scope.value === 'all' ? null : targetIds.value,
    preset: effectivePreset.value,
    refreshEntry: Boolean(props.refreshEntryDns),
  });
}
</script>

<template>
  <Dialog :open="show" @update:open="(val) => emit('update:show', val)">
    <DialogContent :aria-describedby="undefined" size="md">
      <DialogHeader>
        <DialogTitle class="flex items-center gap-1.5">
          <span>{{ t('manualNodes.pingModalTitle') }}</span>
          <SettingHelpTip :content="t('manualNodes.pingModalDesc')" test-id="ping-modal-help-tip" />
        </DialogTitle>
      </DialogHeader>

      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
        <div class="space-y-4 text-xs">
          <!-- Tier Preset Selection (Single-Column Grouped Radio List) -->
          <div class="space-y-2" data-testid="ping-mode-selector">
            <div class="font-medium text-fg-muted">{{ t('manualNodes.pingModeHeading') }}</div>
            <div class="rounded-md border border-line overflow-hidden divide-y divide-line/70 bg-inset/30">
              <!-- L1: Entry IP Inspect Only -->
              <div
                :class="effectivePreset === 'inspect' ? 'bg-active' : 'hover:bg-hover/60'"
                class="flex items-center transition-colors"
              >
                <button
                  :aria-pressed="effectivePreset === 'inspect'"
                  class="flex min-w-0 flex-1 items-center justify-between gap-2 py-2.5 pl-3.5 pr-2 text-left cursor-pointer"
                  data-testid="ping-mode-inspect-btn"
                  data-tier="inspect"
                  type="button"
                  @click="selectPreset('inspect')"
                >
                  <span class="flex min-w-0 items-center gap-2.5">
                    <span
                      :class="effectivePreset === 'inspect' ? 'border-accent' : 'border-line-strong/80'"
                      class="flex h-3.5 w-3.5 shrink-0 items-center justify-center rounded-full border transition-colors"
                    >
                      <span v-if="effectivePreset === 'inspect'" class="h-1.5 w-1.5 rounded-full bg-accent"></span>
                    </span>
                    <Globe class="h-4 w-4 text-sky-500 shrink-0" />
                    <span
                      :class="effectivePreset === 'inspect' ? 'font-semibold' : 'font-medium'"
                      class="text-fg truncate"
                    >
                      {{ t('manualNodes.probeTierInspectTitle') }}
                    </span>
                  </span>
                </button>
                <div class="flex shrink-0 items-center pr-2.5">
                  <SettingHelpTip
                    :content="t('manualNodes.probeTierInspectDesc')"
                    align="end"
                    test-id="ping-tier-inspect-tip"
                  />
                </div>
              </div>

              <!-- L2: Quick Connectivity (TCPing + missing entry backfill) -->
              <div
                :class="effectivePreset === 'tcping' ? 'bg-active' : 'hover:bg-hover/60'"
                class="flex items-center transition-colors"
              >
                <button
                  :aria-pressed="effectivePreset === 'tcping'"
                  class="flex min-w-0 flex-1 items-center justify-between gap-2 py-2.5 pl-3.5 pr-2 text-left cursor-pointer"
                  data-testid="ping-mode-tcping-btn"
                  data-tier="tcping"
                  type="button"
                  @click="selectPreset('tcping')"
                >
                  <span class="flex min-w-0 items-center gap-2.5">
                    <span
                      :class="effectivePreset === 'tcping' ? 'border-accent' : 'border-line-strong/80'"
                      class="flex h-3.5 w-3.5 shrink-0 items-center justify-center rounded-full border transition-colors"
                    >
                      <span v-if="effectivePreset === 'tcping'" class="h-1.5 w-1.5 rounded-full bg-accent"></span>
                    </span>
                    <Activity class="h-4 w-4 text-emerald-500 shrink-0" />
                    <span
                      :class="effectivePreset === 'tcping' ? 'font-semibold' : 'font-medium'"
                      class="text-fg truncate"
                    >
                      {{ t('manualNodes.probeTierTcpingTitle') }}
                    </span>
                  </span>
                </button>
                <div class="flex shrink-0 items-center pr-2.5">
                  <SettingHelpTip
                    :content="t('manualNodes.probeTierTcpingDesc')"
                    align="end"
                    test-id="ping-tier-tcping-tip"
                  />
                </div>
              </div>

              <!-- L3: Standard Check (Latency + Entry + Exit + Relay) -->
              <div
                :class="
                  isAgentUnavailable
                    ? 'bg-inset/20 opacity-60'
                    : effectivePreset === 'standard'
                      ? 'bg-active'
                      : 'hover:bg-hover/60'
                "
                class="flex items-center transition-colors"
              >
                <button
                  :aria-pressed="!isAgentUnavailable && effectivePreset === 'standard'"
                  :class="isAgentUnavailable ? 'cursor-not-allowed' : 'cursor-pointer'"
                  :disabled="isAgentUnavailable"
                  class="flex min-w-0 flex-1 items-center justify-between gap-2 py-2.5 pl-3.5 pr-2 text-left"
                  data-testid="ping-mode-agent-btn"
                  data-tier="standard"
                  type="button"
                  @click="selectPreset('standard')"
                >
                  <span class="flex min-w-0 items-center gap-2.5">
                    <span
                      :class="
                        !isAgentUnavailable && effectivePreset === 'standard'
                          ? 'border-accent'
                          : 'border-line-strong/80'
                      "
                      class="flex h-3.5 w-3.5 shrink-0 items-center justify-center rounded-full border transition-colors"
                    >
                      <span
                        v-if="!isAgentUnavailable && effectivePreset === 'standard'"
                        class="h-1.5 w-1.5 rounded-full bg-accent"
                      ></span>
                    </span>
                    <ShieldCheck class="h-4 w-4 text-amber-500 shrink-0" />
                    <span
                      :class="!isAgentUnavailable && effectivePreset === 'standard' ? 'font-semibold' : 'font-medium'"
                      class="text-fg truncate"
                    >
                      {{ t('manualNodes.probeTierStandardTitle') }}
                    </span>
                    <span
                      v-if="!isAgentUnavailable"
                      class="rounded border border-emerald-500/40 bg-emerald-500/10 px-1.5 py-0.5 text-[10px] font-medium text-emerald-500 shrink-0"
                    >
                      {{ t('manualNodes.probeTierRecommended') }}
                    </span>
                  </span>
                  <span
                    v-if="isAgentUnavailable"
                    class="px-1.5 py-0.5 rounded border border-amber-500/40 bg-amber-500/10 text-amber-500 text-[10px] font-medium shrink-0"
                    data-testid="ping-mode-agent-unavailable-badge"
                  >
                    {{ t('manualNodes.pingAgentCoreNotInstalled') }}
                  </span>
                </button>
                <div class="flex shrink-0 items-center pr-2.5">
                  <SettingHelpTip
                    :content="t('manualNodes.probeTierStandardDesc')"
                    align="end"
                    test-id="ping-tier-standard-tip"
                  />
                </div>
              </div>

              <!-- L4: Full Speedtest -->
              <div
                :class="
                  isAgentUnavailable
                    ? 'bg-inset/20 opacity-60'
                    : effectivePreset === 'speed'
                      ? 'bg-active'
                      : 'hover:bg-hover/60'
                "
                class="flex items-center transition-colors"
              >
                <button
                  :aria-pressed="!isAgentUnavailable && effectivePreset === 'speed'"
                  :class="isAgentUnavailable ? 'cursor-not-allowed' : 'cursor-pointer'"
                  :disabled="isAgentUnavailable"
                  class="flex min-w-0 flex-1 items-center justify-between gap-2 py-2.5 pl-3.5 pr-2 text-left"
                  data-testid="ping-mode-speed-btn"
                  data-tier="speed"
                  type="button"
                  @click="selectPreset('speed')"
                >
                  <span class="flex min-w-0 items-center gap-2.5">
                    <span
                      :class="
                        !isAgentUnavailable && effectivePreset === 'speed' ? 'border-accent' : 'border-line-strong/80'
                      "
                      class="flex h-3.5 w-3.5 shrink-0 items-center justify-center rounded-full border transition-colors"
                    >
                      <span
                        v-if="!isAgentUnavailable && effectivePreset === 'speed'"
                        class="h-1.5 w-1.5 rounded-full bg-accent"
                      ></span>
                    </span>
                    <Gauge class="h-4 w-4 text-purple-500 shrink-0" />
                    <span
                      :class="!isAgentUnavailable && effectivePreset === 'speed' ? 'font-semibold' : 'font-medium'"
                      class="text-fg truncate"
                    >
                      {{ t('manualNodes.probeTierSpeedTitle') }}
                    </span>
                  </span>
                  <span
                    v-if="isAgentUnavailable"
                    class="px-1.5 py-0.5 rounded border border-amber-500/40 bg-amber-500/10 text-amber-500 text-[10px] font-medium shrink-0"
                  >
                    {{ t('manualNodes.pingAgentCoreNotInstalled') }}
                  </span>
                </button>
                <div class="flex shrink-0 items-center pr-2.5">
                  <SettingHelpTip
                    :content="t('manualNodes.probeTierSpeedDesc')"
                    align="end"
                    test-id="ping-tier-speed-tip"
                  />
                </div>
              </div>

              <!-- Probe Core Status Footer Row -->
              <div
                v-if="availableProbeCores !== null"
                class="flex items-center justify-between gap-2 bg-inset/50 px-3.5 py-2 text-[11px]"
              >
                <div class="flex min-w-0 items-center gap-1.5">
                  <template v-if="isAgentUnavailable">
                    <Cpu class="h-3.5 w-3.5 shrink-0 text-amber-500" />
                    <span class="truncate text-amber-500">{{ t('manualNodes.pingAgentCoreRequiredHint') }}</span>
                  </template>
                  <template v-else>
                    <span class="h-1.5 w-1.5 shrink-0 rounded-full bg-emerald-500"></span>
                    <span class="truncate text-fg-muted">
                      {{ t('manualNodes.pingAgentCoresReady', { cores: formattedAvailableCores }) }}
                    </span>
                  </template>
                </div>
                <button
                  v-if="isAgentUnavailable"
                  class="shrink-0 rounded border border-amber-500/40 bg-amber-500/10 px-2 py-0.5 font-medium text-amber-500 transition-colors hover:bg-amber-500/20 cursor-pointer"
                  data-testid="ping-mode-install-core-btn"
                  type="button"
                  @click="emit('open-core-manager')"
                >
                  {{ t('manualNodes.pingAgentInstallCore') }}
                </button>
                <button
                  v-else
                  class="shrink-0 font-medium text-fg-muted transition-colors hover:text-fg cursor-pointer"
                  data-testid="ping-mode-manage-core-btn"
                  type="button"
                  @click="emit('open-core-manager')"
                >
                  {{ t('manualNodes.pingAgentManageCore') }}
                </button>
              </div>
            </div>
          </div>

          <!-- Advanced Options (Entry DNS refresh + Agent URL + Speedtest) -->
          <div v-if="effectivePreset !== 'inspect'" class="modal-section-card rounded-md p-3.5 space-y-3">
            <!-- Force refresh entry DNS cache (L2 / L3 / L4) -->
            <div class="flex items-center justify-between gap-2">
              <label class="flex min-w-0 items-center gap-2 cursor-pointer select-none">
                <input
                  :checked="refreshEntryDns"
                  class="h-3.5 w-3.5 rounded border-line accent-accent cursor-pointer shrink-0"
                  data-testid="ping-refresh-entry-checkbox"
                  type="checkbox"
                  @change="emit('update:refreshEntryDns', ($event.target as HTMLInputElement).checked)"
                />
                <span class="font-medium text-fg truncate">{{ t('manualNodes.pingRefreshEntryLabel') }}</span>
              </label>
              <SettingHelpTip
                :content="t('manualNodes.pingRefreshEntryHint')"
                align="end"
                class="-mr-1"
                test-id="ping-refresh-entry-tip"
              />
            </div>

            <!-- Connectivity test URL (L3 / L4 when cores ready) -->
            <div v-if="isAgentPreset && !isAgentUnavailable" class="space-y-1.5 border-t border-line/60 pt-2.5">
              <div class="flex flex-wrap items-center justify-between gap-1.5">
                <label class="font-medium text-fg-muted" for="ping-agent-test-url">
                  {{ t('manualNodes.pingAgentTestUrlLabel') }}
                </label>
                <div class="flex flex-wrap gap-1">
                  <button
                    v-for="preset in TEST_URL_PRESETS"
                    :key="preset.url"
                    :class="
                      resolvedSettings.testUrl === preset.url
                        ? 'border-line-strong bg-active text-fg font-medium'
                        : 'border-line text-fg-muted hover:border-line-strong hover:text-fg'
                    "
                    class="rounded border px-1.5 py-0.5 text-[10px] font-mono transition-colors cursor-pointer"
                    type="button"
                    @click="emit('update:agentProbeSettings', { testUrl: preset.url })"
                  >
                    {{ preset.label }}
                  </button>
                </div>
              </div>
              <input
                id="ping-agent-test-url"
                :placeholder="DEFAULT_PROBE_URL"
                :value="resolvedSettings.testUrl"
                class="w-full h-8 rounded-md border border-line bg-inset/60 px-2.5 font-mono text-[11px] text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
                data-testid="ping-agent-test-url-input"
                type="url"
                @change="emit('update:agentProbeSettings', { testUrl: ($event.target as HTMLInputElement).value })"
              />
            </div>

            <!-- Speedtest settings (L4 when cores ready) -->
            <div
              v-if="effectivePreset === 'speed' && !isAgentUnavailable"
              class="space-y-2.5 border-t border-line/60 pt-2.5"
              data-testid="ping-speed-settings"
            >
              <div class="space-y-1.5">
                <div class="flex items-center gap-1">
                  <label class="font-medium text-fg-muted" for="ping-speed-download-url">
                    {{ t('manualNodes.pingAgentDownloadUrlLabel') }}
                  </label>
                  <SettingHelpTip :content="t('manualNodes.pingAgentSpeedHint')" test-id="ping-speed-hint-tip" />
                </div>
                <input
                  id="ping-speed-download-url"
                  :placeholder="t('manualNodes.pingAgentDownloadUrlPlaceholder')"
                  :value="resolvedSettings.downloadUrl"
                  class="w-full h-8 rounded-md border border-line bg-inset/60 px-2.5 font-mono text-[11px] text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
                  data-testid="ping-speed-download-url-input"
                  type="url"
                  @change="
                    emit('update:agentProbeSettings', { downloadUrl: ($event.target as HTMLInputElement).value })
                  "
                />
                <div class="flex flex-wrap gap-1">
                  <button
                    v-for="preset in DOWNLOAD_URL_PRESETS"
                    :key="preset.url"
                    :class="
                      resolvedSettings.downloadUrl === preset.url
                        ? 'border-line-strong bg-active text-fg font-medium'
                        : 'border-line text-fg-muted hover:border-line-strong hover:text-fg'
                    "
                    :data-testid="`ping-speed-preset-${preset.label}`"
                    class="rounded border px-1.5 py-0.5 text-[10px] font-mono transition-colors cursor-pointer"
                    type="button"
                    @click="emit('update:agentProbeSettings', { downloadUrl: preset.url })"
                  >
                    {{ preset.label }}
                  </button>
                </div>
              </div>

              <div class="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
                <div class="space-y-1">
                  <label class="block font-medium text-fg-muted" for="ping-speed-concurrency">
                    {{ t('manualNodes.pingAgentSpeedConcurrencyLabel') }}
                  </label>
                  <Select
                    :model-value="String(resolvedSettings.speedConcurrency)"
                    @update:model-value="
                      emit('update:agentProbeSettings', {
                        speedConcurrency: Number($event),
                      })
                    "
                  >
                    <SelectTrigger
                      id="ping-speed-concurrency"
                      class="bg-inset/60 font-mono"
                      data-testid="ping-speed-concurrency-select"
                      size="sm"
                    >
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem v-for="c in CONCURRENCY_OPTIONS" :key="c" :value="String(c)">
                        {{ c === 2 ? t('manualNodes.pingAgentConcurrencyRecommended', { count: c }) : c }}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                </div>
                <div class="space-y-1">
                  <label class="block font-medium text-fg-muted" for="ping-speed-timeout">
                    {{ t('manualNodes.pingAgentSpeedTimeoutLabel') }}
                  </label>
                  <Select
                    :model-value="String(resolvedSettings.speedTimeoutSec)"
                    @update:model-value="
                      emit('update:agentProbeSettings', {
                        speedTimeoutSec: Number($event),
                      })
                    "
                  >
                    <SelectTrigger
                      id="ping-speed-timeout"
                      class="bg-inset/60 font-mono"
                      data-testid="ping-speed-timeout-select"
                      size="sm"
                    >
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem v-for="sec in TIMEOUT_OPTIONS" :key="sec" :value="String(sec)">
                        {{ t('manualNodes.pingAgentSeconds', { count: sec }) }}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                </div>
              </div>
            </div>
          </div>

          <!-- Scope Selection -->
          <div class="space-y-2">
            <div class="font-medium text-fg-muted">{{ t('manualNodes.pingScopeHeading') }}</div>
            <div class="flex flex-wrap gap-2">
              <button
                :class="
                  scope === 'all'
                    ? 'border-line-strong bg-active text-fg font-semibold'
                    : 'border-line bg-transparent text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg'
                "
                class="inline-flex h-8 px-3 items-center rounded-md border text-xs transition-colors cursor-pointer"
                type="button"
                @click="scope = 'all'"
              >
                {{ t('manualNodes.pingScopeAll', { count: enabledNodes.length }) }}
              </button>
              <button
                v-if="hasActiveFilters"
                :class="
                  scope === 'filtered'
                    ? 'border-line-strong bg-active text-fg font-semibold'
                    : 'border-line bg-transparent text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg'
                "
                class="inline-flex h-8 px-3 items-center rounded-md border text-xs transition-colors cursor-pointer"
                type="button"
                @click="scope = 'filtered'"
              >
                {{ t('manualNodes.pingScopeFiltered', { count: filteredTargetNodes.length }) }}
              </button>
              <button
                v-if="selectedNodes.length > 0"
                :class="
                  scope === 'selected'
                    ? 'border-line-strong bg-active text-fg font-semibold'
                    : 'border-line bg-transparent text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg'
                "
                class="inline-flex h-8 px-3 items-center rounded-md border text-xs transition-colors cursor-pointer"
                type="button"
                @click="scope = 'selected'"
              >
                {{ t('manualNodes.pingScopeSelected', { count: selectedNodes.length }) }}
              </button>
            </div>
          </div>
        </div>
      </div>

      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)">{{ t('actions.cancel') }}</Button>
        <Button :disabled="!canConfirm" type="button" variant="primary" @click="handleConfirm">
          <Loader2 v-if="isRunning" class="h-3.5 w-3.5 animate-spin shrink-0" />
          <span>{{ confirmLabel }}</span>
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>

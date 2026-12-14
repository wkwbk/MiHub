<script lang="ts" setup>
import { computed, ref, watch } from 'vue';
import type { ManualNodeItem } from '@/core/types.js';
import { Cpu, Gauge, Globe, Loader2 } from '@lucide/vue';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { DEFAULT_PROBE_URL } from '@/core/domain/default-settings.js';
import {
  type AgentProbeMode,
  type AgentProbeSettings,
  DEFAULT_AGENT_PROBE_SETTINGS,
  normalizeAgentProbeSettings,
  type PingMode,
} from '@/composables/useManualNodes.js';
import { useI18n } from '@/i18n/index.js';

type PingScope = 'all' | 'filtered' | 'selected';
const { t } = useI18n();

const props = withDefaults(
  defineProps<{
    show?: boolean;
    pingMode?: PingMode | string;
    agentProbeMode?: AgentProbeMode;
    agentProbeSettings?: Partial<AgentProbeSettings>;
    availableProbeCores?: string[] | null;
    isLoadingProbeCores?: boolean;
    manualNodes?: ManualNodeItem[];
    filteredNodes?: ManualNodeItem[];
    selectedNodeIds?: Set<string>;
    hasActiveFilters?: boolean;
    isPingingAll?: boolean;
  }>(),
  {
    show: false,
    pingMode: 'tcping',
    agentProbeMode: 'geo',
    agentProbeSettings: () => ({ ...DEFAULT_AGENT_PROBE_SETTINGS }),
    availableProbeCores: null,
    isLoadingProbeCores: false,
    manualNodes: () => [],
    filteredNodes: () => [],
    selectedNodeIds: () => new Set<string>(),
    hasActiveFilters: false,
    isPingingAll: false,
  },
);

const emit = defineEmits<{
  'update:show': [value: boolean];
  'update:pingMode': [mode: PingMode];
  'update:agentProbeMode': [mode: AgentProbeMode];
  'update:agentProbeSettings': [patch: Partial<AgentProbeSettings>];
  'refresh-probe-cores': [];
  'open-core-manager': [];
  confirm: [targetIds: string[] | null];
}>();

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

const formattedAvailableCores = computed(() =>
  (props.availableProbeCores || []).map((c) => (c === 'xray' ? 'Xray' : c)).join(' · '),
);

const canConfirm = computed(
  () => !props.isPingingAll && targetIds.value.length > 0 && !(props.pingMode === 'agent' && isAgentUnavailable.value),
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

const confirmLabel = computed(() => {
  if (props.isPingingAll) return t('manualNodes.pingInProgress');
  return t('manualNodes.pingStartBtn', { count: targetIds.value.length });
});

function handleConfirm() {
  emit('update:show', false);
  emit('confirm', scope.value === 'all' ? null : targetIds.value);
}
</script>

<template>
  <Dialog :open="show" @update:open="(val) => emit('update:show', val)">
    <DialogContent :aria-describedby="undefined" size="md">
      <DialogHeader>
        <DialogTitle>{{ t('manualNodes.pingModalTitle') }}</DialogTitle>
        <p class="text-xs text-fg-muted mt-0.5">
          {{ t('manualNodes.pingModalDesc') }}
        </p>
      </DialogHeader>

      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
        <div class="space-y-4 text-xs">
          <!-- Ping Mode Selection -->
          <div class="space-y-2" data-testid="ping-mode-selector">
            <div class="font-medium text-fg-muted">{{ t('manualNodes.pingModeHeading') }}</div>
            <div class="grid grid-cols-1 gap-2">
              <button
                :aria-pressed="pingMode !== 'agent'"
                :class="
                  pingMode !== 'agent'
                    ? 'border-line-strong bg-active'
                    : 'border-line bg-inset/50 hover:border-line-strong hover:bg-hover/60'
                "
                class="w-full text-left rounded-md border p-3.5 transition-colors flex items-start gap-3"
                data-testid="ping-mode-tcping-btn"
                type="button"
                @click="emit('update:pingMode', 'tcping')"
              >
                <Globe class="h-4 w-4 text-sky-500 shrink-0 mt-0.5" />
                <div class="min-w-0 flex-1 space-y-0.5">
                  <div class="flex items-center justify-between gap-2">
                    <span class="font-semibold text-fg">{{ t('manualNodes.pingModeTcpingTitle') }}</span>
                    <span
                      v-if="pingMode !== 'agent'"
                      class="px-2 py-0.5 rounded-md bg-accent text-accent-fg text-[11px] font-semibold"
                    >
                      {{ t('manualNodes.pingModeSelected') }}
                    </span>
                  </div>
                  <p class="text-[11px] text-fg-muted leading-relaxed">
                    {{ t('manualNodes.pingModeTcpingDesc') }}
                  </p>
                </div>
              </button>

              <div
                :class="
                  isAgentUnavailable
                    ? 'border-line bg-inset/30'
                    : pingMode === 'agent'
                      ? 'border-line-strong bg-active'
                      : 'border-line bg-inset/50 hover:border-line-strong hover:bg-hover/60'
                "
                class="w-full rounded-md border transition-colors overflow-hidden"
              >
                <button
                  :aria-pressed="!isAgentUnavailable && pingMode === 'agent'"
                  :disabled="isAgentUnavailable"
                  class="w-full text-left p-3.5 flex items-start gap-3 transition-opacity disabled:cursor-not-allowed disabled:opacity-60"
                  data-testid="ping-mode-agent-btn"
                  type="button"
                  @click="!isAgentUnavailable && emit('update:pingMode', 'agent')"
                >
                  <Gauge class="h-4 w-4 text-amber-500 shrink-0 mt-0.5" />
                  <div class="min-w-0 flex-1 space-y-0.5">
                    <div class="flex items-center justify-between gap-2">
                      <span class="font-semibold text-fg">{{ t('manualNodes.pingModeAgentTitle') }}</span>
                      <span
                        v-if="isAgentUnavailable"
                        class="px-2 py-0.5 rounded-md border border-amber-500/40 bg-amber-500/10 text-amber-500 text-[11px] font-medium shrink-0"
                        data-testid="ping-mode-agent-unavailable-badge"
                      >
                        {{ t('manualNodes.pingAgentCoreNotInstalled') }}
                      </span>
                      <span
                        v-else-if="pingMode === 'agent'"
                        class="px-2 py-0.5 rounded-md bg-accent text-accent-fg text-[11px] font-semibold shrink-0"
                      >
                        {{ t('manualNodes.pingModeSelected') }}
                      </span>
                    </div>
                    <p class="text-[11px] text-fg-muted leading-relaxed">
                      {{ t('manualNodes.pingModeAgentDesc') }}
                    </p>
                  </div>
                </button>

                <div
                  v-if="availableProbeCores !== null"
                  class="flex items-center justify-between gap-2 border-t border-line/70 px-3.5 py-2 text-[11px]"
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
          </div>

          <!-- Agent Sub-options -->
          <div v-if="pingMode === 'agent' && !isAgentUnavailable" class="modal-section-card rounded-md p-3.5 space-y-3">
            <div class="space-y-2">
              <div class="font-medium text-fg-muted">{{ t('manualNodes.pingAgentProbeHeading') }}</div>
              <div class="modal-inset-surface grid grid-cols-1 sm:grid-cols-3 gap-1 rounded-md p-1">
                <button
                  v-for="opt in [
                    { value: 'latency', label: t('manualNodes.pingAgentProbeLatency') },
                    { value: 'geo', label: t('manualNodes.pingAgentProbeGeo') },
                    { value: 'speed', label: t('manualNodes.pingAgentProbeSpeed') },
                  ]"
                  :key="opt.value"
                  :class="
                    agentProbeMode === opt.value
                      ? 'modal-tab-active text-fg font-semibold'
                      : 'text-fg-muted hover:text-fg hover:bg-hover/60'
                  "
                  class="rounded-sm px-2 py-1.5 text-xs font-medium whitespace-nowrap transition-all"
                  type="button"
                  @click="emit('update:agentProbeMode', opt.value as AgentProbeMode)"
                >
                  {{ opt.label }}
                </button>
              </div>
            </div>

            <!-- Connectivity test URL -->
            <div class="space-y-1.5 border-t border-line/60 pt-2.5">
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

            <!-- Speedtest settings -->
            <div
              v-if="agentProbeMode === 'speed'"
              class="space-y-2.5 border-t border-line/60 pt-2.5"
              data-testid="ping-speed-settings"
            >
              <div class="space-y-1.5">
                <label class="block font-medium text-fg-muted" for="ping-speed-download-url">
                  {{ t('manualNodes.pingAgentDownloadUrlLabel') }}
                </label>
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

              <p class="text-[11px] text-fg-subtle leading-relaxed">
                {{ t('manualNodes.pingAgentSpeedHint') }}
              </p>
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
                class="inline-flex h-8 px-3 items-center rounded-md border text-xs transition-colors"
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
                class="inline-flex h-8 px-3 items-center rounded-md border text-xs transition-colors"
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
                class="inline-flex h-8 px-3 items-center rounded-md border text-xs transition-colors"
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
          <Loader2 v-if="isPingingAll" class="h-3.5 w-3.5 animate-spin shrink-0" />
          <span>{{ confirmLabel }}</span>
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import type { ManualNodeItem } from '@/core/types.js';
import { Cpu, Gauge, Globe, Loader2 } from '@lucide/vue';
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import type { AgentProbeMode, PingMode } from '@/composables/useManualNodes.js';
import { useI18n } from '@/i18n/index.js';

type PingScope = 'all' | 'filtered' | 'selected';
const { t } = useI18n();

const props = withDefaults(
  defineProps<{
    show?: boolean;
    pingMode?: PingMode | string;
    agentProbeMode?: AgentProbeMode;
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
  'refresh-probe-cores': [];
  'open-core-manager': [];
  confirm: [targetIds: string[] | null];
}>();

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

const isAgentUnavailable = computed(
  () => props.availableProbeCores !== null && props.availableProbeCores.length === 0,
);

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
              type="button"
              data-testid="ping-mode-tcping-btn"
              :aria-pressed="pingMode !== 'agent'"
              class="w-full text-left rounded-md border p-3.5 transition-colors flex items-start gap-3"
              :class="
                pingMode !== 'agent'
                  ? 'border-line-strong bg-active'
                  : 'border-line bg-inset/50 hover:border-line-strong hover:bg-hover/60'
              "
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
              class="w-full rounded-md border transition-colors overflow-hidden"
              :class="
                isAgentUnavailable
                  ? 'border-line bg-inset/30'
                  : pingMode === 'agent'
                    ? 'border-line-strong bg-active'
                    : 'border-line bg-inset/50 hover:border-line-strong hover:bg-hover/60'
              "
            >
              <button
                type="button"
                data-testid="ping-mode-agent-btn"
                :disabled="isAgentUnavailable"
                :aria-pressed="!isAgentUnavailable && pingMode === 'agent'"
                class="w-full text-left p-3.5 flex items-start gap-3 transition-opacity disabled:cursor-not-allowed disabled:opacity-60"
                @click="!isAgentUnavailable && emit('update:pingMode', 'agent')"
              >
                <Gauge class="h-4 w-4 text-amber-500 shrink-0 mt-0.5" />
                <div class="min-w-0 flex-1 space-y-0.5">
                  <div class="flex items-center justify-between gap-2">
                    <span class="font-semibold text-fg">{{ t('manualNodes.pingModeAgentTitle') }}</span>
                    <span
                      v-if="isAgentUnavailable"
                      data-testid="ping-mode-agent-unavailable-badge"
                      class="px-2 py-0.5 rounded-md border border-amber-500/40 bg-amber-500/10 text-amber-500 text-[11px] font-medium shrink-0"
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
                  type="button"
                  data-testid="ping-mode-install-core-btn"
                  class="shrink-0 rounded border border-amber-500/40 bg-amber-500/10 px-2 py-0.5 font-medium text-amber-500 transition-colors hover:bg-amber-500/20 cursor-pointer"
                  @click="emit('open-core-manager')"
                >
                  {{ t('manualNodes.pingAgentInstallCore') }}
                </button>
                <button
                  v-else
                  type="button"
                  data-testid="ping-mode-manage-core-btn"
                  class="shrink-0 font-medium text-fg-muted transition-colors hover:text-fg cursor-pointer"
                  @click="emit('open-core-manager')"
                >
                  {{ t('manualNodes.pingAgentManageCore') }}
                </button>
              </div>
            </div>
          </div>
        </div>

        <!-- Agent Sub-options -->
        <div v-if="pingMode === 'agent' && !isAgentUnavailable" class="modal-section-card rounded-md p-3.5 space-y-2">
          <div class="font-medium text-fg-muted">{{ t('manualNodes.pingAgentProbeHeading') }}</div>
          <div class="modal-inset-surface grid grid-cols-1 sm:grid-cols-3 gap-1 rounded-md p-1">
            <button
              v-for="opt in [
                { value: 'latency', label: t('manualNodes.pingAgentProbeLatency') },
                { value: 'geo', label: t('manualNodes.pingAgentProbeGeo') },
                { value: 'speed', label: t('manualNodes.pingAgentProbeSpeed') },
              ]"
              :key="opt.value"
              type="button"
              class="rounded-sm px-2 py-1.5 text-xs font-medium whitespace-nowrap transition-all"
              :class="
                agentProbeMode === opt.value
                  ? 'modal-tab-active text-fg font-semibold'
                  : 'text-fg-muted hover:text-fg hover:bg-hover/60'
              "
              @click="emit('update:agentProbeMode', opt.value as AgentProbeMode)"
            >
              {{ opt.label }}
            </button>
          </div>
        </div>

        <!-- Scope Selection -->
        <div class="space-y-2">
          <div class="font-medium text-fg-muted">{{ t('manualNodes.pingScopeHeading') }}</div>
          <div class="flex flex-wrap gap-2">
            <button
              type="button"
              class="inline-flex h-8 px-3 items-center rounded-md border text-xs transition-colors"
              :class="
                scope === 'all'
                  ? 'border-line-strong bg-active text-fg font-semibold'
                  : 'border-line bg-transparent text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg'
              "
              @click="scope = 'all'"
            >
              {{ t('manualNodes.pingScopeAll', { count: enabledNodes.length }) }}
            </button>
            <button
              v-if="hasActiveFilters"
              type="button"
              class="inline-flex h-8 px-3 items-center rounded-md border text-xs transition-colors"
              :class="
                scope === 'filtered'
                  ? 'border-line-strong bg-active text-fg font-semibold'
                  : 'border-line bg-transparent text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg'
              "
              @click="scope = 'filtered'"
            >
              {{ t('manualNodes.pingScopeFiltered', { count: filteredTargetNodes.length }) }}
            </button>
            <button
              v-if="selectedNodes.length > 0"
              type="button"
              class="inline-flex h-8 px-3 items-center rounded-md border text-xs transition-colors"
              :class="
                scope === 'selected'
                  ? 'border-line-strong bg-active text-fg font-semibold'
                  : 'border-line bg-transparent text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg'
              "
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
        <Button
          :disabled="!canConfirm"
          type="button"
          variant="primary"
          @click="handleConfirm"
        >
          <Loader2 v-if="isPingingAll" class="h-3.5 w-3.5 animate-spin shrink-0" />
          <span>{{ confirmLabel }}</span>
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>

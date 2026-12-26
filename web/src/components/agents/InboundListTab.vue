<script lang="ts" setup>
import { computed, ref, watch } from 'vue';
import { useI18n } from '@/i18n/index.js';
import { useVirtualList } from '@/composables/useVirtualList.js';
import { ArrowRight, ArrowUpRight, Copy, Layers, Pencil, Plus, RotateCcw, Sparkles, Tag, Trash2 } from '@lucide/vue';
import { formatBytes } from '@/core/utils/format-utils.js';
import {
  batchAgentInbounds,
  deleteAgentInbound,
  resetAgentInboundTraffic,
  toggleAgentInbound,
} from '@/lib/agent-api.js';
import { Checkbox } from '@/components/ui/checkbox/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import MoreActionsMenu from '@/components/shared/MoreActionsMenu.vue';
import { DropdownMenuItem, DropdownMenuSeparator } from '@/components/ui/dropdown-menu/index.js';
import EmptyState from '@/components/ui/EmptyState.vue';
import { SearchInput } from '@/components/ui/search-input/index.js';
import { Badge } from '@/components/ui/badge/index.js';
import TrafficPair from '@/components/shared/TrafficPair.vue';
import TabSkeleton from '@/components/ui/TabSkeleton.vue';
import { INBOUND_PROTOCOL_OPTIONS } from './constants.js';
import {
  coreCatalog,
  formatCoreDisplayName,
  normalizeCoreId,
  resolveDefaultCoreForProtocol,
} from './modals/inbound-editor/coreCapabilities.js';
import type { InboundSpec, WorkerInfo } from './types.js';

const props = defineProps<{
  inbounds: InboundSpec[];
  workers: WorkerInfo[];
  filterWorkerId?: string;
  loading?: boolean;
}>();

const emit = defineEmits<{
  create: [];
  'deploy-template': [];
  edit: [ib: InboundSpec];
  clone: [ib: InboundSpec];
  'open-profile': [profileId: string];
  'update:filter-worker-id': [workerId: string];
  refresh: [];
  flash: [message: string, isError?: boolean];
}>();

const searchQuery = ref('');
const coreFilter = ref('');
const protocolFilter = ref('');
const togglingInboundId = ref('');
const selectedIds = ref<string[]>([]);
const batchBusy = ref(false);

const { t } = useI18n();
const ALL_FILTER_VALUE = '__all__';

const hostFilterOptions = computed(() => [
  { value: '', label: t('agents.inbounds.allHosts') },
  ...props.workers.filter((w) => Boolean(w.id?.trim())).map((w) => ({ value: w.id, label: w.name })),
]);

const coreFilterOptions = computed(() => [
  { value: '', label: t('agents.inbounds.allCores') },
  ...coreCatalog.value.cores.filter((c) => Boolean(c.id?.trim())).map((c) => ({ value: c.id, label: c.name })),
]);

const protocolFilterOptions = computed(() => {
  const seen = new Set<string>();
  const list: Array<{ value: string; label: string }> = [{ value: '', label: t('agents.inbounds.allProtocols') }];
  const selectedCore = coreFilter.value.trim();
  const sourceCores = selectedCore
    ? coreCatalog.value.cores.filter((c) => c.id === selectedCore)
    : coreCatalog.value.cores;
  for (const core of sourceCores) {
    for (const p of core.protocols) {
      if (p.id?.trim() && !seen.has(p.id)) {
        seen.add(p.id);
        list.push({ value: p.id, label: p.id.toUpperCase() });
      }
    }
  }
  if (list.length === 1) {
    for (const o of INBOUND_PROTOCOL_OPTIONS) {
      list.push({ value: o.value, label: o.value.toUpperCase() });
    }
  }
  return list;
});

watch(protocolFilterOptions, (opts) => {
  if (protocolFilter.value && !opts.some((o) => o.value === protocolFilter.value)) {
    protocolFilter.value = '';
  }
});

function effectiveCoreId(ib: InboundSpec): string {
  return normalizeCoreId(ib.core) || resolveDefaultCoreForProtocol(ib.protocol);
}

const filteredInbounds = computed(() => {
  const q = searchQuery.value.trim().toLowerCase();
  const hostId = (props.filterWorkerId || '').trim();
  const coreId = coreFilter.value.trim().toLowerCase();
  const proto = protocolFilter.value.trim().toLowerCase();
  return props.inbounds.filter((ib) => {
    if (hostId && ib.workerId !== hostId) return false;
    if (coreId && effectiveCoreId(ib) !== coreId) return false;
    if (proto && ib.protocol.toLowerCase() !== proto) return false;
    if (q) {
      const tagStr = Array.isArray(ib.tags) ? ib.tags.join(' ') : '';
      const hay =
        `${ib.remark} ${ib.tag} ${tagStr} ${ib.port} ${effectiveCoreId(ib)} ${workerNameById(ib.workerId)}`.toLowerCase();
      if (!hay.includes(q)) return false;
    }
    return true;
  });
});

const selectedIdSet = computed(() => new Set(selectedIds.value));
const workerById = computed(() => new Map(props.workers.map((w) => [w.id, w])));

const {
  containerRef,
  isVirtualized,
  visibleItems: visibleInbounds,
  topSpacerHeight,
  bottomSpacerHeight,
  handleScroll,
} = useVirtualList({
  items: filteredInbounds,
  itemHeight: 60,
  overscan: 8,
  threshold: 50,
});

watch([searchQuery, coreFilter, protocolFilter, () => props.filterWorkerId], () => {
  if (containerRef.value) {
    containerRef.value.scrollTop = 0;
  }
  handleScroll();
});

watch(
  () => props.inbounds,
  (list) => {
    const valid = new Set(list.map((ib) => ib.id));
    selectedIds.value = selectedIds.value.filter((id) => valid.has(id));
  },
);

const allSelected = computed(
  () => filteredInbounds.value.length > 0 && filteredInbounds.value.every((ib) => selectedIdSet.value.has(ib.id)),
);
const someSelected = computed(
  () => filteredInbounds.value.some((ib) => selectedIdSet.value.has(ib.id)) && !allSelected.value,
);

function toggleSelectAll() {
  if (allSelected.value) {
    const visibleSet = new Set(filteredInbounds.value.map((ib) => ib.id));
    selectedIds.value = selectedIds.value.filter((id) => !visibleSet.has(id));
  } else {
    const next = new Set(selectedIds.value);
    for (const ib of filteredInbounds.value) next.add(ib.id);
    selectedIds.value = Array.from(next);
  }
}

function toggleSelectId(id: string) {
  if (selectedIdSet.value.has(id)) {
    selectedIds.value = selectedIds.value.filter((x) => x !== id);
  } else {
    selectedIds.value = [...selectedIds.value, id];
  }
}

async function runBatchAction(action: 'enable' | 'disable' | 'delete') {
  if (selectedIds.value.length === 0 || batchBusy.value) return;
  batchBusy.value = true;
  try {
    const res = await batchAgentInbounds<{
      success: boolean;
      updatedInbounds?: InboundSpec[];
      deletedIds?: string[];
      errors?: string[];
      error?: string;
    }>({ action, ids: selectedIds.value });
    if (!res.success) {
      emit('flash', res.error || t('agents.inbounds.batchFailed'), true);
      return;
    }
    const okCount = action === 'delete' ? (res.deletedIds?.length ?? 0) : (res.updatedInbounds?.length ?? 0);
    const label =
      action === 'enable'
        ? t('agents.inbounds.actionEnable')
        : action === 'disable'
          ? t('agents.inbounds.actionDisable')
          : t('agents.inbounds.actionDelete');
    if (res.errors && res.errors.length > 0) {
      emit(
        'flash',
        t('agents.inbounds.batchPartial', {
          action: label,
          count: okCount,
          errors: res.errors.join('；'),
        }),
        true,
      );
    } else {
      emit('flash', t('agents.inbounds.batchSuccess', { action: label, count: okCount }));
    }
    selectedIds.value = [];
    emit('refresh');
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    batchBusy.value = false;
  }
}

function workerNameById(workerId?: string): string {
  if (!workerId) return '';
  return workerById.value.get(workerId)?.name || workerId;
}

function formatTransportSummary(ib: InboundSpec): string {
  if (ib.protocol === 'hysteria2' || ib.protocol === 'hysteria' || ib.protocol === 'tuic') {
    return `QUIC · TLS${ib.streamSettings?.tlsSettings?.allowInsecure ? ` (${t('agents.inbounds.selfSigned')})` : ''}`;
  }
  if (ib.protocol === 'anytls' || ib.protocol === 'naive') {
    const netLabel =
      ib.protocol === 'naive' && ib.protocolSettings?.network === 'udp'
        ? 'QUIC'
        : ib.protocol === 'naive' && !ib.protocolSettings?.network
          ? 'H2+H3'
          : 'TCP';
    return `${netLabel} · TLS`;
  }
  if (ib.protocol === 'masque') {
    return `HTTP/3 · TLS${ib.protocolSettings?.address ? ` · ${String(ib.protocolSettings.address)}` : ''}`;
  }
  if (ib.protocol === 'shadowtls') {
    const ver = ib.protocolSettings?.version || '3';
    const hs = ib.protocolSettings?.handshakeServer ? ` · ${String(ib.protocolSettings.handshakeServer)}` : '';
    return `v${ver}${hs}`;
  }
  if (ib.protocol === 'snell') {
    const ver = ib.protocolSettings?.version || '5';
    return `v${ver}`;
  }
  if (ib.protocol === 'tailscale') {
    return String(ib.protocolSettings?.hostname || 'Tailnet');
  }
  if (ib.protocol === 'direct') {
    const addr = ib.protocolSettings?.overrideAddress;
    const port = ib.protocolSettings?.overridePort;
    return addr ? `${String(addr)}:${String(port || '')}` : 'DIRECT';
  }
  if (ib.protocol === 'shadowsocks') {
    return ib.method || 'shadowsocks';
  }
  if (ib.protocol === 'wireguard') {
    return `UDP · ${ib.wireguardSettings?.peers?.length ?? 0} Peer`;
  }
  if (ib.protocol === 'mixed' || ib.protocol === 'http') {
    return ib.protocol.toUpperCase();
  }
  if (ib.protocol === 'dokodemo-door') {
    const dest = ib.tunnelSettings?.address
      ? `${ib.tunnelSettings.address}:${ib.tunnelSettings.port || ''}`
      : t('agents.inbounds.tproxyForward');
    return dest;
  }
  const network = (ib.streamSettings?.network || 'tcp').toUpperCase();
  const security = (ib.streamSettings?.security || 'none').toUpperCase();
  return `${network} · ${security}`;
}

async function toggleInboundEnable(ib: InboundSpec) {
  togglingInboundId.value = ib.id;
  try {
    const nextEnabled = !ib.enabled;
    const res = await toggleAgentInbound<{ success: boolean; error?: string }>(ib.id, nextEnabled);
    if (res.success) {
      emit(
        'flash',
        t('agents.inbounds.toggleSuccess', {
          action: nextEnabled ? t('agents.inbounds.actionEnable') : t('agents.inbounds.actionDisable'),
          remark: ib.remark,
        }),
      );
      emit('refresh');
    } else {
      emit('flash', res.error || t('agents.inbounds.toggleFailed'), true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    togglingInboundId.value = '';
  }
}

async function resetInboundTraffic(ib: InboundSpec) {
  try {
    await resetAgentInboundTraffic(ib.id);
    emit('flash', t('agents.inbounds.resetTrafficSuccess', { remark: ib.remark }));
    emit('refresh');
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  }
}

async function deleteInbound(id: string) {
  try {
    await deleteAgentInbound(id);
    emit('flash', t('agents.inbounds.deleteSuccess', { id }));
    emit('refresh');
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  }
}
</script>

<template>
  <div class="space-y-4">
    <TabSkeleton v-if="loading" :label="t('common.loading')" data-testid="inbounds-tab-loading" variant="table" />

    <template v-else>
      <!-- Top Global Filter + Action Bar Card -->
      <div class="bezel-card">
        <div class="bezel-card-inner p-3.5 sm:p-4">
          <div
            class="flex flex-col lg:flex-row lg:items-center lg:justify-between gap-2.5"
            data-testid="inbound-toolbar"
          >
            <div class="flex flex-col sm:flex-row sm:flex-wrap sm:items-center gap-2 lg:flex-1 lg:min-w-0">
              <SearchInput
                v-model="searchQuery"
                :clear-label="t('actions.clearSearch')"
                :placeholder="t('agents.inbounds.searchPlaceholder')"
                class="w-full sm:w-56"
                size="sm"
              />
              <div class="grid grid-cols-2 sm:flex sm:items-center gap-2">
                <div class="min-w-0 sm:w-40 sm:shrink-0">
                  <Select
                    :model-value="filterWorkerId || ALL_FILTER_VALUE"
                    @update:model-value="
                      (val) => emit('update:filter-worker-id', val === ALL_FILTER_VALUE ? '' : String(val ?? ''))
                    "
                  >
                    <SelectTrigger :aria-label="t('agents.inbounds.filterHostAria')" size="sm">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem
                        v-for="opt in hostFilterOptions"
                        :key="opt.value || ALL_FILTER_VALUE"
                        :value="opt.value || ALL_FILTER_VALUE"
                      >
                        {{ opt.label }}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                </div>
                <div class="min-w-0 sm:w-32 sm:shrink-0">
                  <Select
                    :model-value="coreFilter || ALL_FILTER_VALUE"
                    @update:model-value="
                      (val) => {
                        coreFilter = val === ALL_FILTER_VALUE ? '' : String(val ?? '');
                      }
                    "
                  >
                    <SelectTrigger :aria-label="t('agents.inbounds.filterCoreAria')" size="sm">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem
                        v-for="opt in coreFilterOptions"
                        :key="opt.value || ALL_FILTER_VALUE"
                        :value="opt.value || ALL_FILTER_VALUE"
                      >
                        {{ opt.label }}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                </div>
                <div class="min-w-0 sm:w-36 sm:shrink-0">
                  <Select
                    :model-value="protocolFilter || ALL_FILTER_VALUE"
                    @update:model-value="
                      (val) => {
                        protocolFilter = val === ALL_FILTER_VALUE ? '' : String(val ?? '');
                      }
                    "
                  >
                    <SelectTrigger :aria-label="t('agents.inbounds.filterProtocolAria')" size="sm">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem
                        v-for="opt in protocolFilterOptions"
                        :key="opt.value || ALL_FILTER_VALUE"
                        :value="opt.value || ALL_FILTER_VALUE"
                      >
                        {{ opt.label }}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                </div>
              </div>
            </div>

            <div class="grid grid-cols-2 sm:flex sm:items-center gap-2 lg:shrink-0">
              <Button
                :disabled="workers.length === 0"
                size="sm"
                type="button"
                variant="secondary"
                @click="emit('deploy-template')"
              >
                <Sparkles class="h-3.5 w-3.5" />
                {{ t('agents.inbounds.applyTemplateGroup') }}
              </Button>
              <Button
                :disabled="workers.length === 0"
                size="sm"
                type="button"
                variant="default"
                @click="emit('create')"
              >
                <Plus class="h-3.5 w-3.5" />
                {{ t('agents.inbounds.createInbound') }}
              </Button>
            </div>
          </div>
        </div>
      </div>

      <div v-if="filteredInbounds.length === 0" class="bezel-card">
        <div class="bezel-card-inner py-2">
          <EmptyState
            :description="t('agents.inbounds.emptyDesc')"
            :hide-actions="inbounds.length > 0"
            :title="inbounds.length === 0 ? t('agents.inbounds.emptyNoInbounds') : t('agents.inbounds.emptyNoMatch')"
          >
            <template #icon>
              <Layers class="h-5 w-5" stroke-width="1.5" />
            </template>
            <template v-if="inbounds.length === 0">
              <Button
                :disabled="workers.length === 0"
                size="sm"
                type="button"
                variant="secondary"
                @click="emit('deploy-template')"
              >
                <Sparkles class="h-3.5 w-3.5" />
                {{ t('agents.inbounds.oneClickApplyTemplate') }}
              </Button>
              <Button
                :disabled="workers.length === 0"
                size="sm"
                type="button"
                variant="default"
                @click="emit('create')"
              >
                <Plus class="h-3.5 w-3.5" />
                {{ t('agents.inbounds.createFirstInbound') }}
              </Button>
            </template>
          </EmptyState>
        </div>
      </div>

      <div v-else class="bezel-card overflow-hidden">
        <div class="bezel-card-inner overflow-hidden">
          <!-- Contextual Batch Selection Toolbar -->
          <div
            v-if="selectedIds.length > 0"
            class="flex flex-wrap items-center justify-between gap-2 border-b border-line bg-inset/70 px-3.5 py-2 text-xs"
          >
            <span class="font-medium text-fg">
              {{ t('agents.inbounds.selectedCount', { count: selectedIds.length }) }}
            </span>
            <div class="flex flex-wrap items-center gap-1.5">
              <button
                :disabled="batchBusy"
                class="inline-flex h-7 px-2.5 items-center justify-center rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50"
                type="button"
                @click="runBatchAction('enable')"
              >
                {{ t('agents.inbounds.batchEnable') }}
              </button>
              <button
                :disabled="batchBusy"
                class="inline-flex h-7 px-2.5 items-center justify-center rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50"
                type="button"
                @click="runBatchAction('disable')"
              >
                {{ t('agents.inbounds.batchDisable') }}
              </button>
              <button
                :disabled="batchBusy"
                class="inline-flex h-7 px-2.5 items-center justify-center rounded-md border border-line bg-transparent text-xs font-medium text-status-danger hover:border-status-danger-border hover:bg-status-danger-bg transition-colors disabled:opacity-50"
                type="button"
                @click="runBatchAction('delete')"
              >
                {{ t('agents.inbounds.batchDelete') }}
              </button>
              <button
                class="inline-flex h-7 px-2 items-center justify-center rounded-md text-xs text-fg-muted hover:text-fg transition-colors"
                type="button"
                @click="selectedIds = []"
              >
                {{ t('agents.inbounds.clearSelection') }}
              </button>
            </div>
          </div>

          <!-- Clean Inbounds Table -->
          <div
            ref="containerRef"
            :class="isVirtualized ? 'max-h-160 overflow-auto contain-[layout_paint]' : 'overflow-x-auto'"
            data-testid="inbound-table-scroll-container"
            @scroll="handleScroll"
          >
            <table class="w-full text-left text-xs border-collapse">
              <thead :class="isVirtualized ? 'sticky top-0 z-10 bg-inset shadow-[inset_0_-1px_0_var(--line)]' : ''">
                <tr class="border-b border-line bg-inset/60 text-[11px] text-fg-muted">
                  <th class="w-10 py-2.5 px-3 font-medium whitespace-nowrap">
                    <Checkbox
                      :aria-label="t('agents.inbounds.selectAllAria')"
                      :model-value="allSelected ? true : someSelected ? 'indeterminate' : false"
                      class="align-middle"
                      @update:model-value="toggleSelectAll"
                    />
                  </th>
                  <th class="py-2.5 px-3 font-medium">{{ t('agents.inbounds.colName') }}</th>
                  <th class="py-2.5 px-3 font-medium whitespace-nowrap">{{ t('agents.inbounds.colHost') }}</th>
                  <th class="py-2.5 px-3 font-medium whitespace-nowrap">{{ t('agents.inbounds.colProtocol') }}</th>
                  <th class="py-2.5 px-3 font-medium whitespace-nowrap">{{ t('agents.inbounds.colPort') }}</th>
                  <th class="py-2.5 px-3 font-medium whitespace-nowrap">关联订阅组</th>
                  <th class="py-2.5 px-3 font-medium whitespace-nowrap">{{ t('agents.inbounds.colTraffic') }}</th>
                  <th class="w-16 py-2.5 px-3 font-medium whitespace-nowrap">{{ t('agents.inbounds.colEnabled') }}</th>
                  <th class="py-2.5 px-3 font-medium text-right whitespace-nowrap">
                    {{ t('agents.inbounds.colActions') }}
                  </th>
                </tr>
              </thead>
              <tbody>
                <tr v-if="topSpacerHeight > 0" aria-hidden="true" class="border-0">
                  <td :style="{ height: `${topSpacerHeight}px` }" class="p-0 border-0" colspan="9"></td>
                </tr>
                <tr
                  v-for="ib in visibleInbounds"
                  :key="ib.id"
                  :class="ib.enabled ? '' : 'opacity-65'"
                  class="border-b border-line-subtle last:border-b-0 hover:bg-hover/40 transition-colors"
                >
                  <td class="py-2.5 px-3 whitespace-nowrap">
                    <Checkbox
                      :aria-label="t('agents.inbounds.selectRowAria', { remark: ib.remark })"
                      :model-value="selectedIdSet.has(ib.id)"
                      class="align-middle"
                      @update:model-value="toggleSelectId(ib.id)"
                    />
                  </td>

                  <td class="py-2.5 px-3 min-w-40">
                    <div class="flex flex-col gap-1">
                      <button
                        class="font-semibold text-fg hover:underline text-left w-fit"
                        type="button"
                        @click="emit('edit', ib)"
                      >
                        {{ ib.remark }}
                      </button>
                      <div
                        v-if="
                          (ib.tags && ib.tags.length > 0) ||
                          ib.sniMux ||
                          (ib.protocol === 'hysteria2' && ib.hysteria2Settings?.portHopping) ||
                          ib.relayTargetWorkerId ||
                          ib.shareHost ||
                          (ib.sharePort && ib.sharePort > 0)
                        "
                        class="flex flex-wrap items-center gap-1"
                      >
                        <Badge
                          v-for="tag in ib.tags || []"
                          :key="tag"
                          class="gap-0.5 border-indigo-500/25 bg-indigo-500/10 text-indigo-600 dark:text-indigo-400"
                          size="2xs"
                          variant="default"
                        >
                          <Tag class="h-2.5 w-2.5" />
                          <span>{{ tag }}</span>
                        </Badge>
                        <Badge v-if="ib.sniMux" :title="t('agents.inbounds.sniMuxTip')" size="xs" variant="success">
                          {{ t('agents.inbounds.sniMuxLabel') }}
                        </Badge>
                        <Badge
                          v-if="ib.protocol === 'hysteria2' && ib.hysteria2Settings?.portHopping"
                          :title="t('agents.inbounds.portHoppingTip')"
                          size="xs"
                          variant="warning"
                        >
                          {{ t('agents.inbounds.portHoppingLabel', { ports: ib.hysteria2Settings.portHopping }) }}
                        </Badge>
                        <Badge v-if="ib.relayTargetWorkerId" size="xs" variant="info">
                          <span>{{ t('agents.inbounds.relayLabel') }}</span>
                          <ArrowRight aria-hidden="true" class="h-2.5 w-2.5 shrink-0 opacity-75" />
                          <span>{{ workerNameById(ib.relayTargetWorkerId) }}</span>
                        </Badge>
                        <Badge
                          v-if="ib.shareHost || (ib.sharePort && ib.sharePort > 0)"
                          class="bg-hover"
                          size="xs"
                          variant="muted"
                        >
                          <span>{{ t('agents.inbounds.shareLabel') }}</span>
                          <ArrowRight aria-hidden="true" class="h-2.5 w-2.5 shrink-0 opacity-75" />
                          <span>
                            {{ ib.shareHost || t('agents.inbounds.hostAddrFallback') }}:{{ ib.sharePort || ib.port }}
                          </span>
                        </Badge>
                      </div>
                    </div>
                  </td>

                  <td class="py-2.5 px-3 whitespace-nowrap">
                    <span class="px-2 py-0.5 rounded-sm border border-line bg-inset/60 text-fg text-[11px] font-medium">
                      {{ workerNameById(ib.workerId) || '-' }}
                    </span>
                  </td>

                  <td class="py-2.5 px-3 whitespace-nowrap">
                    <Badge
                      :class="
                        effectiveCoreId(ib) === 'sing-box'
                          ? 'border-violet-500/30 bg-violet-500/10 text-violet-600 dark:text-violet-400'
                          : 'border-sky-500/30 bg-sky-500/10 text-sky-600 dark:text-sky-400'
                      "
                      class="mr-1 font-mono"
                      size="2xs"
                      variant="default"
                    >
                      {{ formatCoreDisplayName(ib.core, ib.protocol) }}
                    </Badge>
                    <span
                      class="px-1.5 py-0.5 rounded-sm border border-line bg-hover text-fg uppercase font-mono text-[11px] font-medium"
                    >
                      {{ ib.protocol }}
                    </span>
                    <span class="ml-1.5 font-mono text-[11px] text-fg-muted">
                      {{ formatTransportSummary(ib) }}
                    </span>
                  </td>

                  <td class="py-2.5 px-3 whitespace-nowrap font-mono text-fg tabular-nums">
                    {{ ib.port }}
                  </td>

                  <td class="py-2.5 px-3 whitespace-nowrap">
                    <div class="inline-flex items-center gap-2">
                      <Popover v-if="(ib.referencedProfiles || []).length > 0">
                        <PopoverTrigger as-child>
                          <button
                            class="h-5 inline-flex items-center gap-1 px-2 rounded-md border border-sky-500/30 bg-sky-500/10 text-sky-700 dark:text-sky-300 text-[11px] font-medium hover:bg-sky-500/15 transition-colors"
                            data-testid="inbound-referenced-profiles-trigger"
                            type="button"
                          >
                            <span>被 {{ ib.referencedProfiles?.length }} 个订阅组引用</span>
                          </button>
                        </PopoverTrigger>
                        <PopoverContent align="start" class="w-56 p-2">
                          <div class="text-[11px] font-medium text-fg-muted px-1.5 pb-1.5 border-b border-line">
                            引用此入站的订阅组
                          </div>
                          <div class="mt-1 space-y-0.5 max-h-48 overflow-y-auto">
                            <button
                              v-for="refProfile in ib.referencedProfiles"
                              :key="refProfile.id"
                              class="w-full flex items-center justify-between gap-2 px-2 py-1.5 rounded-md text-left text-xs text-fg hover:bg-hover transition-colors"
                              type="button"
                              @click="emit('open-profile', refProfile.id)"
                            >
                              <span class="truncate">{{ refProfile.name }}</span>
                              <ArrowUpRight class="h-3.5 w-3.5 text-fg-muted shrink-0" />
                            </button>
                          </div>
                        </PopoverContent>
                      </Popover>
                      <span v-else class="text-[11px] text-fg-subtle">未引用</span>
                      <span
                        v-if="(ib.onlineCount || 0) > 0"
                        :title="t('agents.inbounds.onlineCountTip')"
                        class="inline-flex items-center gap-1 text-[11px] text-status-success font-mono"
                      >
                        <span class="h-1.5 w-1.5 rounded-full bg-emerald-500 animate-pulse" />
                        {{ ib.onlineCount }}
                      </span>
                    </div>
                  </td>

                  <td class="py-2.5 px-3 whitespace-nowrap">
                    <TrafficPair
                      :down="formatBytes(ib.down || 0)"
                      :up="formatBytes(ib.up || 0)"
                      class="text-[11px]"
                      icon-class="text-fg-muted"
                      value-class="text-fg"
                    />
                  </td>

                  <td class="py-2.5 px-3 whitespace-nowrap align-middle">
                    <div class="flex items-center h-7">
                      <Switch
                        :aria-label="t('agents.inbounds.toggleAria', { remark: ib.remark })"
                        :disabled="togglingInboundId === ib.id"
                        :model-value="ib.enabled"
                        @update:model-value="toggleInboundEnable(ib)"
                      />
                    </div>
                  </td>

                  <td class="py-2.5 px-3 text-right whitespace-nowrap">
                    <div class="inline-flex items-center justify-end gap-1.5">
                      <button
                        class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
                        type="button"
                        @click="emit('edit', ib)"
                      >
                        <Pencil class="h-3 w-3" />
                        {{ t('agents.inbounds.edit') }}
                      </button>
                      <MoreActionsMenu
                        :aria-label="t('agents.inbounds.moreActionsAria', { remark: ib.remark })"
                        menu-width-class="w-40"
                        trigger-class="h-7 w-7 border-line"
                      >
                        <template #menu>
                          <DropdownMenuItem @select="emit('clone', ib)">
                            <Copy />
                            {{ t('agents.inbounds.cloneInbound') }}
                          </DropdownMenuItem>
                          <DropdownMenuItem @select="resetInboundTraffic(ib)">
                            <RotateCcw />
                            {{ t('agents.inbounds.resetTraffic') }}
                          </DropdownMenuItem>
                          <DropdownMenuSeparator />
                          <DropdownMenuItem variant="destructive" @select="deleteInbound(ib.id)">
                            <Trash2 />
                            {{ t('agents.inbounds.deleteInbound') }}
                          </DropdownMenuItem>
                        </template>
                      </MoreActionsMenu>
                    </div>
                  </td>
                </tr>
                <tr v-if="bottomSpacerHeight > 0" aria-hidden="true" class="border-0">
                  <td :style="{ height: `${bottomSpacerHeight}px` }" class="p-0 border-0" colspan="9"></td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
      </div>
    </template>
  </div>
</template>

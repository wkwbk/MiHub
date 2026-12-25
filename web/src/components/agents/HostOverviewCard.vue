<script lang="ts" setup>
import { computed, ref } from 'vue';
import { ArrowRight, Code2, Layers, Route, Sparkles } from '@lucide/vue';
import { Button } from '@/components/ui/button/index.js';
import { useI18n } from '@/i18n/index.js';
import { saveAgentRoutingProfile, updateAgentWorkerOutbound } from '@/lib/agent-api.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { formatIPStrategyLabel, OUTBOUND_IP_STRATEGY_OPTIONS } from './constants.js';
import type { InboundSpec, OutboundSpec, RoutingProfileSpec, WorkerInfo } from './types.js';

const props = defineProps<{
  worker: WorkerInfo;
  inbounds: InboundSpec[];
  outbounds: OutboundSpec[];
  routingProfiles: RoutingProfileSpec[];
}>();

const emit = defineEmits<{
  'update:outbounds': [outbounds: OutboundSpec[]];
  'manage-inbounds': [workerId: string];
  'deploy-template': [workerId: string];
  'manage-outbounds': [];
  'manage-routing': [];
  'preview-config': [];
  refresh: [];
  flash: [message: string, isError?: boolean];
}>();

const busy = ref(false);
const { t } = useI18n();

const outboundTagOptions = computed(() =>
  props.outbounds
    .filter((ob) => Boolean(ob.tag?.trim()))
    .map((ob) => ({
      value: ob.tag,
      label: `${ob.tag} (${ob.protocol})${ob.remark ? ` · ${ob.remark}` : ''}`,
    })),
);

const defaultOutboundTag = computed(
  () => props.outbounds.find((o) => o.isDefault)?.tag || props.outbounds[0]?.tag || 'direct',
);

const directFreedomOutbound = computed(
  () =>
    props.outbounds.find((o) => o.tag === 'direct') || props.outbounds.find((o) => o.protocol === 'freedom') || null,
);

const directIPStrategy = computed(() => directFreedomOutbound.value?.domainStrategy || 'auto');

const hostInbounds = computed(() =>
  props.inbounds.filter((ib) => ib.workerId === props.worker.id && !ib.tag?.startsWith('relay-in-')),
);
const enabledHostInboundsCount = computed(() => hostInbounds.value.filter((ib) => ib.enabled).length);

const mountedProfiles = computed(() =>
  props.routingProfiles.filter(
    (rp) => rp.enabled && (rp.applyAllWorkers || (rp.workerIds || []).includes(props.worker.id)),
  ),
);

async function handleDefaultOutboundSelect(tag: string) {
  const ob = props.outbounds.find((o) => o.tag === tag);
  if (!ob || ob.isDefault) return;
  busy.value = true;
  try {
    const res = await updateAgentWorkerOutbound<{ success: boolean; outbounds?: OutboundSpec[]; error?: string }>(
      props.worker.id,
      ob.id,
      { isDefault: true },
    );
    if (res.success && Array.isArray(res.outbounds)) {
      emit('update:outbounds', res.outbounds);
      emit('flash', t('agents.overview.defaultOutboundChanged', { name: props.worker.name, tag: ob.tag }));
      emit('refresh');
    } else {
      emit('flash', res.error || t('agents.overview.updateDefaultOutboundFailed'), true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    busy.value = false;
  }
}

async function handleDirectIPStrategySelect(strategy: string) {
  const ob = directFreedomOutbound.value;
  if (!ob) return;
  const normalized = strategy === 'auto' ? '' : strategy;
  if ((ob.domainStrategy || '') === normalized) return;
  busy.value = true;
  try {
    const res = await updateAgentWorkerOutbound<{ success: boolean; outbounds?: OutboundSpec[]; error?: string }>(
      props.worker.id,
      ob.id,
      { domainStrategy: strategy },
    );
    if (res.success && Array.isArray(res.outbounds)) {
      emit('update:outbounds', res.outbounds);
      emit('flash', t('agents.overview.ipStrategyUpdated', { strategy: formatIPStrategyLabel(strategy) }));
      emit('refresh');
    } else {
      emit('flash', res.error || t('agents.overview.updateIpStrategyFailed'), true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    busy.value = false;
  }
}

async function toggleProfileMount(rp: RoutingProfileSpec) {
  if (rp.applyAllWorkers) return;
  busy.value = true;
  try {
    const current = new Set(rp.workerIds || []);
    const willMount = !current.has(props.worker.id);
    if (willMount) {
      current.add(props.worker.id);
    } else {
      current.delete(props.worker.id);
    }
    const res = await saveAgentRoutingProfile<{ success: boolean; error?: string }>(rp.id, {
      name: rp.name,
      description: rp.description || '',
      enabled: rp.enabled,
      priority: rp.priority,
      applyAllWorkers: false,
      workerIds: Array.from(current),
      rules: rp.rules || [],
    });
    if (res.success) {
      emit(
        'flash',
        t('agents.overview.profileMountChanged', {
          action: willMount ? t('agents.overview.profileMounted') : t('agents.overview.profileUnmounted'),
          name: rp.name,
        }),
      );
      emit('refresh');
    } else {
      emit('flash', res.error || t('agents.overview.updateMountFailed'), true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <section class="bezel-card text-xs">
    <!-- Section Header (Outer Top Tray) -->
    <div class="bezel-card-tray-top flex-wrap">
      <div>
        <h3 class="text-sm font-semibold text-fg">{{ t('agents.overview.title') }}</h3>
        <p class="text-[11px] text-fg-muted mt-0.5">
          {{ t('agents.overview.subtitle', { name: worker.name }) }}
        </p>
      </div>
      <div class="flex flex-wrap items-center gap-2 w-full sm:w-auto">
        <button
          class="inline-flex h-8 px-2.5 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-card-inner text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
          type="button"
          @click="emit('preview-config')"
        >
          <Code2 class="h-3.5 w-3.5" />
          {{ t('agents.overview.previewJson') }}
        </button>
        <button
          class="inline-flex h-8 px-3 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-card-inner text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
          type="button"
          @click="emit('deploy-template', worker.id)"
        >
          <Sparkles class="h-3.5 w-3.5" />
          {{ t('agents.overview.deployTemplate') }}
        </button>
        <button
          class="inline-flex h-8 px-3 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors"
          type="button"
          @click="emit('manage-inbounds', worker.id)"
        >
          <Layers class="h-3.5 w-3.5" />
          {{ t('agents.overview.manageInbounds', { enabled: enabledHostInboundsCount, total: hostInbounds.length }) }}
          <ArrowRight class="h-3 w-3" />
        </button>
      </div>
    </div>

    <div class="bezel-card-inner bezel-sections overflow-hidden">
      <!-- Default Outbound & IP Strategy -->
      <div class="grid grid-cols-1 md:grid-cols-2 gap-3">
        <div class="space-y-1.5">
          <span class="block text-fg-muted font-medium">{{ t('agents.overview.defaultOutbound') }}</span>
          <Select
            :disabled="busy || outboundTagOptions.length === 0"
            :model-value="defaultOutboundTag || undefined"
            @update:model-value="(val) => handleDefaultOutboundSelect(String(val ?? ''))"
          >
            <SelectTrigger size="sm">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem v-for="opt in outboundTagOptions" :key="opt.value" :value="opt.value">
                {{ opt.label }}
              </SelectItem>
            </SelectContent>
          </Select>
        </div>
        <div class="space-y-1.5">
          <span class="block text-fg-muted font-medium">{{ t('agents.overview.directIpStrategy') }}</span>
          <Select
            :disabled="busy || !directFreedomOutbound"
            :model-value="directIPStrategy || undefined"
            @update:model-value="(val) => handleDirectIPStrategySelect(String(val ?? ''))"
          >
            <SelectTrigger size="sm">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem v-for="opt in OUTBOUND_IP_STRATEGY_OPTIONS" :key="opt.value" :value="opt.value">
                {{ opt.label }}
              </SelectItem>
            </SelectContent>
          </Select>
        </div>
      </div>

      <!-- Active Outbounds & Mounted Routing Profiles -->
      <div class="bezel-section-raw grid grid-cols-1 lg:grid-cols-2">
        <!-- Compiled Outbounds Summary -->
        <div class="p-3.5 sm:p-4 space-y-2.5 min-w-0">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <span class="font-semibold text-fg">{{
              t('agents.overview.activeOutbounds', { count: outbounds.length })
            }}</span>
            <Button class="shrink-0" size="xs" type="button" variant="secondary" @click="emit('manage-outbounds')">
              <span>{{ t('agents.overview.manageOutbounds') }}</span>
              <ArrowRight aria-hidden="true" class="h-3 w-3 shrink-0 transition-transform group-hover:translate-x-0.5" />
            </Button>
          </div>
          <div class="flex flex-wrap gap-1.5">
            <span
              v-for="ob in outbounds"
              :key="ob.id || ob.tag"
              :class="
                ob.isDefault
                  ? 'border-status-success-border bg-status-success-bg text-status-success font-medium'
                  : 'border-line bg-card-inner text-fg'
              "
              class="inline-flex items-center gap-1.5 px-2 py-1 rounded-md border text-[11px] font-mono"
            >
              <span>{{ ob.tag }}</span>
              <span class="text-[10px] opacity-75 uppercase">{{ ob.protocol }}</span>
            </span>
          </div>
        </div>

        <!-- Routing Profiles Mount Summary -->
        <div class="p-3.5 sm:p-4 space-y-2.5 min-w-0 border-t border-line-subtle lg:border-t-0 lg:border-l">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <span class="font-semibold text-fg inline-flex items-center gap-1.5">
              <Route class="h-3.5 w-3.5 text-fg-muted" />
              {{
                t('agents.overview.routingProfiles', { mounted: mountedProfiles.length, total: routingProfiles.length })
              }}
            </span>
            <Button class="shrink-0" size="xs" type="button" variant="secondary" @click="emit('manage-routing')">
              <span>{{ t('agents.overview.manageRouting') }}</span>
              <ArrowRight aria-hidden="true" class="h-3 w-3 shrink-0 transition-transform group-hover:translate-x-0.5" />
            </Button>
          </div>

          <div v-if="routingProfiles.length === 0" class="text-[11px] text-fg-muted">
            {{ t('agents.overview.emptyRouting') }}
          </div>
          <div v-else class="divide-y divide-line-subtle">
            <div
              v-for="rp in routingProfiles"
              :key="rp.id"
              class="flex flex-wrap sm:flex-nowrap items-center justify-between gap-2 py-2 first:pt-0 last:pb-0"
            >
              <div class="flex items-center gap-2 min-w-0">
                <span class="font-medium text-fg truncate">{{ rp.name }}</span>
                <span class="font-mono text-[10px] text-fg-muted shrink-0">{{
                  t('agents.overview.rulesCount', { count: (rp.rules || []).length })
                }}</span>
                <span
                  v-if="!rp.enabled"
                  class="px-1.5 py-0.5 rounded-sm border border-line bg-hover text-[10px] text-fg-muted"
                >
                  {{ t('agents.overview.globallyDisabled') }}
                </span>
              </div>
              <span
                v-if="rp.applyAllWorkers"
                class="px-2 py-0.5 rounded-sm border border-status-success-border bg-status-success-bg text-status-success text-[10px] shrink-0"
              >
                {{ t('agents.overview.applyAllWorkers') }}
              </span>
              <button
                v-else
                :class="
                  (rp.workerIds || []).includes(worker.id)
                    ? 'border-status-success-border bg-status-success-bg text-status-success hover:opacity-80'
                    : 'border-line bg-transparent text-fg-muted hover:border-line-strong hover:text-fg'
                "
                :disabled="busy"
                class="h-5 inline-flex items-center justify-center px-2 rounded-sm border text-[10px] transition-colors shrink-0 disabled:opacity-50"
                type="button"
                @click="toggleProfileMount(rp)"
              >
                {{
                  (rp.workerIds || []).includes(worker.id)
                    ? t('agents.overview.mountedClickUnmount')
                    : t('agents.overview.unmountedClickMount')
                }}
              </button>
            </div>
          </div>
        </div>
      </div>
    </div>
  </section>
</template>

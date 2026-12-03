<script setup lang="ts">
import { computed, ref } from 'vue';
import { ArrowRight, Code2, Layers, Route, Sparkles } from '@lucide/vue';
import { request } from '@/lib/http.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { OUTBOUND_IP_STRATEGY_OPTIONS, formatIPStrategyLabel } from './constants.js';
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

const outboundTagOptions = computed(() =>
  props.outbounds.map((ob) => ({
    value: ob.tag,
    label: `${ob.tag} (${ob.protocol})${ob.remark ? ` · ${ob.remark}` : ''}`,
  })),
);

const defaultOutboundTag = computed(
  () => props.outbounds.find((o) => o.isDefault)?.tag || props.outbounds[0]?.tag || 'direct',
);

const directFreedomOutbound = computed(
  () =>
    props.outbounds.find((o) => o.tag === 'direct') ||
    props.outbounds.find((o) => o.protocol === 'freedom') ||
    null,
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
    const res = await request<{ success: boolean; outbounds?: OutboundSpec[]; error?: string }>(
      `/api/agent/workers/${encodeURIComponent(props.worker.id)}/outbounds/${encodeURIComponent(ob.id || ob.tag)}`,
      { method: 'PUT', body: JSON.stringify({ isDefault: true }) },
    );
    if (res.success && Array.isArray(res.outbounds)) {
      emit('update:outbounds', res.outbounds);
      emit('flash', `已将主机「${props.worker.name}」默认出口切换为 ${ob.tag}`);
      emit('refresh');
    } else {
      emit('flash', res.error || '更新默认出口失败', true);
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
    const res = await request<{ success: boolean; outbounds?: OutboundSpec[]; error?: string }>(
      `/api/agent/workers/${encodeURIComponent(props.worker.id)}/outbounds/${encodeURIComponent(ob.id)}`,
      { method: 'PUT', body: JSON.stringify({ domainStrategy: strategy }) },
    );
    if (res.success && Array.isArray(res.outbounds)) {
      emit('update:outbounds', res.outbounds);
      emit('flash', `已更新直连出站 IP 策略（${formatIPStrategyLabel(strategy)}）`);
      emit('refresh');
    } else {
      emit('flash', res.error || '更新 IP 策略失败', true);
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
    const res = await request<{ success: boolean; error?: string }>(
      `/api/agent/routing-profiles/${encodeURIComponent(rp.id)}`,
      {
        method: 'PUT',
        body: JSON.stringify({
          name: rp.name,
          description: rp.description || '',
          enabled: rp.enabled,
          priority: rp.priority,
          applyAllWorkers: false,
          workerIds: Array.from(current),
          rules: rp.rules || [],
        }),
      },
    );
    if (res.success) {
      emit('flash', `${willMount ? '已挂载' : '已卸载'}路由策略集「${rp.name}」`);
      emit('refresh');
    } else {
      emit('flash', res.error || '更新挂载状态失败', true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <section class="rounded-md border border-line bg-surface card-shadow p-4 space-y-4 text-xs">
    <!-- Section Header -->
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h3 class="text-sm font-semibold text-fg">主机配置与策略挂载</h3>
        <p class="text-[11px] text-fg-muted mt-0.5">
          控制 {{ worker.name }} 的默认出口、IP 优先级与已生效的全局出站/路由策略集
        </p>
      </div>
      <div class="flex flex-wrap items-center gap-2 w-full sm:w-auto">
        <button
          type="button"
          class="inline-flex h-8 px-2.5 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
          @click="emit('preview-config')"
        >
          <Code2 class="h-3.5 w-3.5" />
          预览 JSON
        </button>
        <button
          type="button"
          class="inline-flex h-8 px-3 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
          @click="emit('deploy-template', worker.id)"
        >
          <Sparkles class="h-3.5 w-3.5" />
          一键套用入站模板
        </button>
        <button
          type="button"
          class="inline-flex h-8 px-3 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors"
          @click="emit('manage-inbounds', worker.id)"
        >
          <Layers class="h-3.5 w-3.5" />
          管理入站 ({{ enabledHostInboundsCount }}/{{ hostInbounds.length }})
          <ArrowRight class="h-3 w-3" />
        </button>
      </div>
    </div>

    <!-- Default Outbound & IP Strategy -->
    <div class="grid grid-cols-1 md:grid-cols-2 gap-3 rounded-md border border-line bg-inset/40 p-3.5">
      <div class="space-y-1.5">
        <span class="block text-fg-muted font-medium">主机默认出站</span>
        <Select
          :model-value="defaultOutboundTag || undefined"
          :disabled="busy || outboundTagOptions.length === 0"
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
        <span class="block text-fg-muted font-medium">直连 (Freedom) IP 优先级</span>
        <Select
          :model-value="directIPStrategy || undefined"
          :disabled="busy || !directFreedomOutbound"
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
    <div class="grid grid-cols-1 lg:grid-cols-2 gap-3">
      <!-- Compiled Outbounds Summary -->
      <div class="rounded-md border border-line bg-elevated-card p-3.5 space-y-2.5">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <span class="font-semibold text-fg">当前生效出站 ({{ outbounds.length }})</span>
          <button
            type="button"
            class="text-[11px] text-fg-muted hover:text-fg hover:underline whitespace-nowrap shrink-0"
            @click="emit('manage-outbounds')"
          >
            管理全局出站库 →
          </button>
        </div>
        <div class="flex flex-wrap gap-1.5">
          <span
            v-for="ob in outbounds"
            :key="ob.id || ob.tag"
            class="inline-flex items-center gap-1.5 px-2 py-1 rounded-md border text-[11px] font-mono"
            :class="
              ob.isDefault
                ? 'border-status-success-border bg-status-success-bg text-status-success font-medium'
                : 'border-line bg-inset/60 text-fg'
            "
          >
            <span>{{ ob.tag }}</span>
            <span class="text-[10px] opacity-75 uppercase">{{ ob.protocol }}</span>
          </span>
        </div>
      </div>

      <!-- Routing Profiles Mount Summary -->
      <div class="rounded-md border border-line bg-elevated-card p-3.5 space-y-2.5">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <span class="font-semibold text-fg inline-flex items-center gap-1.5">
            <Route class="h-3.5 w-3.5 text-fg-muted" />
            路由策略集 ({{ mountedProfiles.length }}/{{ routingProfiles.length }} 生效)
          </span>
          <button
            type="button"
            class="text-[11px] text-fg-muted hover:text-fg hover:underline whitespace-nowrap shrink-0"
            @click="emit('manage-routing')"
          >
            管理全局策略集 →
          </button>
        </div>

        <div v-if="routingProfiles.length === 0" class="text-[11px] text-fg-muted">
          尚未创建路由策略集（当前仅使用默认防私有 IP 兜底规则与中转规则）。
        </div>
        <div v-else class="space-y-1.5">
          <div
            v-for="rp in routingProfiles"
            :key="rp.id"
            class="flex flex-wrap sm:flex-nowrap items-center justify-between gap-2 rounded border border-line/60 bg-inset/40 px-2.5 py-1.5"
          >
            <div class="flex items-center gap-2 min-w-0">
              <span class="font-medium text-fg truncate">{{ rp.name }}</span>
              <span class="font-mono text-[10px] text-fg-muted shrink-0">{{ (rp.rules || []).length }} 规则</span>
              <span
                v-if="!rp.enabled"
                class="px-1.5 py-0.5 rounded border border-line bg-hover text-[10px] text-fg-muted"
              >
                全局停用
              </span>
            </div>
            <span
              v-if="rp.applyAllWorkers"
              class="px-2 py-0.5 rounded border border-status-success-border bg-status-success-bg text-status-success text-[10px] shrink-0"
            >
              全网自动生效
            </span>
            <button
              v-else
              type="button"
              class="px-2 py-0.5 rounded border text-[10px] transition-colors shrink-0 disabled:opacity-50"
              :disabled="busy"
              :class="
                (rp.workerIds || []).includes(worker.id)
                  ? 'border-status-success-border bg-status-success-bg text-status-success hover:opacity-80'
                  : 'border-line bg-transparent text-fg-muted hover:border-line-strong hover:text-fg'
              "
              @click="toggleProfileMount(rp)"
            >
              {{ (rp.workerIds || []).includes(worker.id) ? '已挂载 · 点击卸下' : '未挂载 · 点击挂载' }}
            </button>
          </div>
        </div>
      </div>
    </div>
  </section>
</template>

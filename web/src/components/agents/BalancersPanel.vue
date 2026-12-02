<script setup lang="ts">
import { reactive, ref, watch } from 'vue';
import { Activity, GitFork, Pencil, Plus, Save, Trash2 } from '@lucide/vue';
import { request } from '@/lib/http.js';
import { Switch } from '@/components/ui/switch/index.js';
import { splitCommaList } from './constants.js';
import type { BalancerSpec, ObservatoryConfig, WorkerInfo } from './types.js';

const props = defineProps<{
  balancers: BalancerSpec[];
  observatory: ObservatoryConfig;
  workers: WorkerInfo[];
}>();

const emit = defineEmits<{
  create: [];
  edit: [balancer: BalancerSpec];
  refresh: [];
  flash: [message: string, isError?: boolean];
}>();

const togglingId = ref('');
const savingObs = ref(false);

const obsForm = reactive({
  enabled: false,
  probeUrl: 'https://www.gstatic.com/generate_204',
  probeInterval: '1m',
  enableConcurrency: false,
  subjectSelectorText: '',
});

watch(
  () => props.observatory,
  (val) => {
    obsForm.enabled = Boolean(val?.enabled);
    obsForm.probeUrl = val?.probeUrl || 'https://www.gstatic.com/generate_204';
    obsForm.probeInterval = val?.probeInterval || '1m';
    obsForm.enableConcurrency = Boolean(val?.enableConcurrency);
    obsForm.subjectSelectorText = (val?.subjectSelector || []).join(', ');
  },
  { immediate: true, deep: true },
);

function workerNameById(id: string): string {
  return props.workers.find((w) => w.id === id)?.name || id;
}

async function saveObservatory() {
  savingObs.value = true;
  try {
    const res = await request<{ success: boolean; error?: string }>('/api/agent/observatory', {
      method: 'POST',
      body: JSON.stringify({
        enabled: obsForm.enabled,
        probeUrl: obsForm.probeUrl.trim() || 'https://www.gstatic.com/generate_204',
        probeInterval: obsForm.probeInterval.trim() || '1m',
        enableConcurrency: obsForm.enableConcurrency,
        subjectSelector: splitCommaList(obsForm.subjectSelectorText),
      }),
    });
    if (res.success) {
      emit('flash', 'Observatory 探测配置已保存并同步主机配置版本');
      emit('refresh');
    } else {
      emit('flash', res.error || '保存 Observatory 配置失败', true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    savingObs.value = false;
  }
}

async function toggleBalancer(b: BalancerSpec) {
  togglingId.value = b.id;
  try {
    const nextEnabled = !b.enabled;
    const res = await request<{ success: boolean; error?: string }>(
      `/api/agent/balancers/${encodeURIComponent(b.id)}/toggle`,
      { method: 'POST', body: JSON.stringify({ enabled: nextEnabled }) },
    );
    if (res.success) {
      emit('flash', `负载均衡器「${b.tag}」已${nextEnabled ? '启用' : '停用'}`);
      emit('refresh');
    } else {
      emit('flash', res.error || '切换负载均衡器失败', true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    togglingId.value = '';
  }
}

async function deleteBalancer(b: BalancerSpec) {
  try {
    const res = await request<{ success: boolean; error?: string }>(
      `/api/agent/balancers/${encodeURIComponent(b.id)}`,
      { method: 'DELETE' },
    );
    if (res.success) {
      emit('flash', `已删除负载均衡器「${b.tag}」`);
      emit('refresh');
    } else {
      emit('flash', res.error || '删除负载均衡器失败', true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  }
}
</script>

<template>
  <div class="space-y-4 text-xs">
    <!-- Observatory Settings Card -->
    <div class="rounded-md border border-line bg-elevated-card p-3.5 space-y-3">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div class="flex items-start sm:items-center gap-2 min-w-0">
          <Activity class="h-4 w-4 text-fg-muted shrink-0 mt-0.5 sm:mt-0" />
          <div>
            <div class="font-semibold text-fg">Xray Observatory 健康观测器</div>
            <div class="text-[11px] text-fg-muted">
              为 <code class="px-1 rounded bg-hover">leastPing</code> / <code class="px-1 rounded bg-hover">leastLoad</code> 策略提供定时延迟测活；启用对应策略的负载均衡器时也会自动激活
            </div>
          </div>
        </div>
        <div class="flex flex-wrap items-center justify-between sm:justify-end gap-3 w-full sm:w-auto">
          <label class="inline-flex items-center gap-2.5 cursor-pointer select-none">
            <Switch v-model="obsForm.enabled" />
            <span class="text-xs sm:text-sm font-medium text-fg-muted whitespace-nowrap shrink-0">全局启用 Observatory</span>
          </label>
          <button
            type="button"
            :disabled="savingObs"
            class="inline-flex h-8 px-3 items-center gap-1.5 rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover disabled:opacity-50 transition-colors"
            @click="saveObservatory"
          >
            <Save class="h-3.5 w-3.5" />
            {{ savingObs ? '保存中...' : '保存观测配置' }}
          </button>
        </div>
      </div>
      <div class="grid grid-cols-1 sm:grid-cols-4 gap-2.5 items-center">
        <input
          v-model="obsForm.probeUrl"
          type="text"
          placeholder="探测 URL (如 https://www.gstatic.com/generate_204)"
          class="sm:col-span-2 h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
        />
        <input
          v-model="obsForm.probeInterval"
          type="text"
          placeholder="探测间隔 (如 1m / 30s)"
          class="h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
        />
        <div class="px-1">
          <label class="inline-flex items-center gap-2.5 cursor-pointer select-none">
            <Switch v-model="obsForm.enableConcurrency" />
            <span class="text-xs sm:text-sm font-medium text-fg-muted whitespace-nowrap shrink-0">并发探测</span>
          </label>
        </div>
      </div>
    </div>

    <!-- Balancers Header -->
    <div class="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-2.5">
      <div class="text-fg-muted">
        在路由规则的目标出站中选择 <code class="px-1 rounded bg-hover">balancer:&lt;tag&gt;</code> 即可将流量按策略分发到多个出站。
      </div>
      <button
        type="button"
        class="inline-flex h-8 px-3 w-full sm:w-auto justify-center shrink-0 items-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors"
        @click="emit('create')"
      >
        <Plus class="h-3.5 w-3.5" />
        新建负载均衡器
      </button>
    </div>

    <div
      v-if="balancers.length === 0"
      class="py-10 px-4 flex flex-col items-center justify-center text-center gap-3 rounded-md border border-line bg-elevated-card"
    >
      <div class="h-10 w-10 rounded-full border border-line bg-inset flex items-center justify-center text-fg-muted">
        <GitFork class="h-5 w-5" />
      </div>
      <div class="space-y-1 max-w-md">
        <p class="text-sm font-medium text-fg">尚未配置负载均衡器</p>
        <p class="text-xs text-fg-muted">
          通过出站 Tag 前缀选择器（如 <code class="px-1 rounded bg-hover">hk-</code>）把多个落地节点聚合成负载均衡池，支持随机、轮询、最低延迟或最低负载。
        </p>
      </div>
    </div>

    <div v-else class="rounded-md border border-line bg-elevated-card overflow-hidden">
      <div class="overflow-x-auto">
        <table class="w-full text-left text-xs border-collapse">
          <thead>
            <tr class="border-b border-line bg-inset/60 text-[11px] text-fg-muted">
              <th class="py-2.5 px-3 font-medium">Balancer Tag</th>
              <th class="py-2.5 px-3 font-medium">策略</th>
              <th class="py-2.5 px-3 font-medium">选择器前缀 (Selector)</th>
              <th class="py-2.5 px-3 font-medium">回退 (Fallback)</th>
              <th class="py-2.5 px-3 font-medium">生效主机</th>
              <th class="w-16 py-2.5 px-3 font-medium">启用</th>
              <th class="py-2.5 px-3 font-medium text-right">操作</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="b in balancers"
              :key="b.id"
              class="border-b border-line/60 last:border-b-0 hover:bg-hover/40 transition-colors"
              :class="b.enabled ? '' : 'opacity-65'"
            >
              <td class="py-2.5 px-3">
                <div class="font-mono font-semibold text-fg">{{ b.tag }}</div>
                <div v-if="b.remark" class="text-[11px] text-fg-muted">{{ b.remark }}</div>
              </td>
              <td class="py-2.5 px-3 whitespace-nowrap">
                <span class="px-1.5 py-0.5 rounded border border-line bg-hover font-mono text-[11px] text-fg">
                  {{ b.strategy }}
                </span>
              </td>
              <td class="py-2.5 px-3 font-mono text-[11px] text-fg-muted">
                <span
                  v-for="sel in b.selector || []"
                  :key="sel"
                  class="mr-1 inline-flex px-1.5 py-0.5 rounded border border-line bg-inset text-fg"
                >
                  {{ sel }}*
                </span>
              </td>
              <td class="py-2.5 px-3 font-mono text-fg-muted">{{ b.fallbackTag || '-' }}</td>
              <td class="py-2.5 px-3">
                <span
                  v-if="b.applyAllWorkers"
                  class="inline-flex items-center px-2 py-0.5 rounded-md border border-status-success-border bg-status-success-bg text-status-success text-[11px]"
                >
                  全网主机 ({{ workers.length }})
                </span>
                <div v-else-if="(b.workerIds || []).length > 0" class="flex flex-wrap gap-1">
                  <span
                    v-for="wid in b.workerIds || []"
                    :key="wid"
                    class="px-1.5 py-0.5 rounded border border-line bg-inset/60 text-fg text-[11px]"
                  >
                    {{ workerNameById(wid) }}
                  </span>
                </div>
                <span v-else class="text-fg-muted">未挂载</span>
              </td>
              <td class="py-2.5 px-3 whitespace-nowrap align-middle">
                <Switch
                  :model-value="b.enabled"
                  :disabled="togglingId === b.id"
                  :aria-label="`切换负载均衡器 ${b.tag} 状态`"
                  @update:model-value="toggleBalancer(b)"
                />
              </td>
              <td class="py-2.5 px-3 text-right whitespace-nowrap space-x-1.5">
                <button
                  type="button"
                  class="inline-flex h-7 px-2.5 items-center gap-1 rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
                  @click="emit('edit', b)"
                >
                  <Pencil class="h-3 w-3" /> 编辑
                </button>
                <button
                  type="button"
                  class="inline-flex h-7 px-2.5 items-center gap-1 rounded-md border border-line bg-transparent text-xs font-medium text-status-danger hover:border-status-danger-border hover:bg-status-danger-bg transition-colors"
                  @click="deleteBalancer(b)"
                >
                  <Trash2 class="h-3 w-3" /> 删除
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
  </div>
</template>

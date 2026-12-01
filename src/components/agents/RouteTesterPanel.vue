<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue';
import { CheckCircle2, Compass, Play, XCircle } from '@lucide/vue';
import { request } from '@/lib/http.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import type { InboundSpec, RouteTestResponse, WorkerInfo } from './types.js';

const props = defineProps<{
  workers: WorkerInfo[];
  inbounds: InboundSpec[];
}>();

const emit = defineEmits<{
  flash: [message: string, isError?: boolean];
}>();

const form = reactive({
  workerId: '',
  domain: 'api.openai.com',
  ip: '',
  port: 443,
  protocol: '',
  network: 'tcp',
  inboundTag: '',
});

const testing = ref(false);
const result = ref<RouteTestResponse | null>(null);

watch(
  () => props.workers,
  (list) => {
    if (!form.workerId && list.length > 0) {
      form.workerId = list[0].id;
    }
  },
  { immediate: true },
);

const ANY_VALUE = '__any__';

const workerOptions = computed(() =>
  props.workers.map((w) => ({
    value: w.id,
    label: `${w.name}${w.online ? '' : ' (离线)'}`,
  })),
);

const workerInboundOptions = computed(() => {
  const opts = [{ value: '', label: '任意入站 (不指定)' }];
  for (const ib of props.inbounds) {
    if (ib.workerId === form.workerId) {
      opts.push({ value: ib.tag, label: `${ib.tag} (${ib.remark})` });
    }
  }
  return opts;
});

const networkOptions = [
  { value: '', label: '任意' },
  { value: 'tcp', label: 'TCP' },
  { value: 'udp', label: 'UDP' },
];

const protocolOptions = [
  { value: '', label: '任意 / 未指定' },
  { value: 'tls', label: 'tls' },
  { value: 'http', label: 'http' },
  { value: 'bittorrent', label: 'bittorrent' },
  { value: 'quic', label: 'quic' },
];

function applySample(sample: 'ai' | 'private' | 'bt') {
  if (sample === 'ai') {
    form.domain = 'api.openai.com';
    form.ip = '';
    form.port = 443;
    form.protocol = 'tls';
    form.network = 'tcp';
  } else if (sample === 'private') {
    form.domain = '';
    form.ip = '192.168.1.10';
    form.port = 80;
    form.protocol = 'http';
    form.network = 'tcp';
  } else {
    form.domain = '';
    form.ip = '';
    form.port = 6881;
    form.protocol = 'bittorrent';
    form.network = 'udp';
  }
}

async function runRouteTest() {
  if (!form.workerId) {
    emit('flash', '请先选择要模拟测试的主机', true);
    return;
  }
  testing.value = true;
  try {
    const res = await request<{ success: boolean; result?: RouteTestResponse; error?: string }>(
      '/api/agent/routing/test',
      {
        method: 'POST',
        body: JSON.stringify({
          workerId: form.workerId,
          domain: form.domain.trim(),
          ip: form.ip.trim(),
          port: Number(form.port) || 0,
          protocol: form.protocol,
          network: form.network,
          inboundTag: form.inboundTag,
        }),
      },
    );
    if (!res.success || !res.result) {
      emit('flash', res.error || '路由测试失败', true);
      return;
    }
    result.value = res.result;
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    testing.value = false;
  }
}
</script>

<template>
  <div class="space-y-4 text-xs">
    <div class="rounded-md border border-line bg-elevated-card p-3.5 space-y-3">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div class="flex items-center gap-2">
          <Compass class="h-4 w-4 text-fg-muted" />
          <span class="font-semibold text-fg">在线路由模拟器 (Route Tester)</span>
        </div>
        <div class="flex flex-wrap items-center gap-1.5">
          <span class="text-[11px] text-fg-muted">快捷样本:</span>
          <button
            type="button"
            class="h-6 px-2 rounded border border-line bg-inset text-[11px] text-fg-muted hover:text-fg hover:border-line-strong"
            @click="applySample('ai')"
          >
            OpenAI (443)
          </button>
          <button
            type="button"
            class="h-6 px-2 rounded border border-line bg-inset text-[11px] text-fg-muted hover:text-fg hover:border-line-strong"
            @click="applySample('private')"
          >
            内网 IP
          </button>
          <button
            type="button"
            class="h-6 px-2 rounded border border-line bg-inset text-[11px] text-fg-muted hover:text-fg hover:border-line-strong"
            @click="applySample('bt')"
          >
            BitTorrent
          </button>
        </div>
      </div>

      <div class="grid grid-cols-1 sm:grid-cols-6 gap-2.5">
        <Select
          :model-value="form.workerId || undefined"
          @update:model-value="(val) => { form.workerId = String(val ?? ''); }"
        >
          <SelectTrigger size="sm">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem v-for="opt in workerOptions" :key="opt.value" :value="opt.value">
              {{ opt.label }}
            </SelectItem>
          </SelectContent>
        </Select>
        <input
          v-model="form.domain"
          type="text"
          placeholder="目标域名 (如 api.openai.com)"
          class="sm:col-span-2 h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
        />
        <input
          v-model="form.ip"
          type="text"
          placeholder="目标 IP (可选)"
          class="h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
        />
        <input
          v-model.number="form.port"
          type="number"
          min="0"
          max="65535"
          placeholder="端口"
          class="h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
        />
        <button
          type="button"
          :disabled="testing || !form.workerId"
          class="inline-flex h-8 px-3 items-center justify-center gap-1.5 rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover disabled:opacity-50 transition-colors"
          @click="runRouteTest"
        >
          <Play class="h-3.5 w-3.5" />
          {{ testing ? '评估中...' : '模拟路由测试' }}
        </button>
      </div>

      <div class="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
        <Select
          :model-value="form.inboundTag || ANY_VALUE"
          @update:model-value="(val) => { form.inboundTag = val === ANY_VALUE ? '' : String(val ?? ''); }"
        >
          <SelectTrigger size="sm">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem
              v-for="opt in workerInboundOptions"
              :key="opt.value || ANY_VALUE"
              :value="opt.value || ANY_VALUE"
            >
              {{ opt.label }}
            </SelectItem>
          </SelectContent>
        </Select>
        <Select
          :model-value="form.network || ANY_VALUE"
          @update:model-value="(val) => { form.network = val === ANY_VALUE ? '' : String(val ?? ''); }"
        >
          <SelectTrigger size="sm">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem v-for="opt in networkOptions" :key="opt.value || ANY_VALUE" :value="opt.value || ANY_VALUE">
              {{ opt.label }}
            </SelectItem>
          </SelectContent>
        </Select>
        <Select
          :model-value="form.protocol || ANY_VALUE"
          @update:model-value="(val) => { form.protocol = val === ANY_VALUE ? '' : String(val ?? ''); }"
        >
          <SelectTrigger size="sm">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem v-for="opt in protocolOptions" :key="opt.value || ANY_VALUE" :value="opt.value || ANY_VALUE">
              {{ opt.label }}
            </SelectItem>
          </SelectContent>
        </Select>
      </div>
    </div>

    <div v-if="result" class="space-y-3">
      <!-- Decision Banner -->
      <div
        class="rounded-md border p-3.5 space-y-2"
        :class="
          result.matched
            ? 'border-status-success-border bg-status-success-bg/40'
            : 'border-line bg-elevated-card'
        "
      >
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="flex items-center gap-2">
            <CheckCircle2 v-if="result.matched" class="h-4 w-4 text-emerald-500 shrink-0" />
            <Compass v-else class="h-4 w-4 text-fg-muted shrink-0" />
            <span class="font-semibold text-fg">
              <template v-if="result.actionType === 'balancer'">
                命中负载均衡器：<code class="font-mono">{{ result.finalBalancerTag }}</code>
                <span class="ml-1.5 text-[11px] font-normal text-fg-muted">({{ result.balancerStrategy }})</span>
              </template>
              <template v-else-if="result.matched">
                命中规则并路由至出站：<code class="font-mono">{{ result.finalOutboundTag }}</code>
              </template>
              <template v-else>
                未命中显式规则，回落默认出站：<code class="font-mono">{{ result.defaultOutboundTag }}</code>
              </template>
            </span>
          </div>
          <span class="font-mono text-[11px] text-fg-muted">已评估 {{ result.evaluatedCount }} 条启用规则</span>
        </div>

        <div v-if="result.matched" class="text-[11px] text-fg-muted flex flex-wrap gap-3">
          <span>规则：{{ result.matchedRuleRemark || result.matchedRuleId }}</span>
          <span v-if="result.matchedSource">来源：{{ result.matchedSource }}</span>
          <span v-if="result.matchedConditions?.length">
            命中条件：<code class="font-mono text-fg">{{ result.matchedConditions.join(' & ') }}</code>
          </span>
        </div>

        <div v-if="result.balancerCandidates?.length" class="text-[11px] text-fg-muted">
          候选出站池：
          <span
            v-for="c in result.balancerCandidates"
            :key="c"
            class="mr-1 inline-flex px-1.5 py-0.5 rounded border border-line bg-surface font-mono text-fg"
          >
            {{ c }}
          </span>
        </div>

        <div v-if="result.notes?.length" class="callout-warning text-[11px]">
          <div v-for="n in result.notes" :key="n">{{ n }}</div>
        </div>
      </div>

      <!-- Evaluation Trace -->
      <div v-if="result.trace?.length" class="rounded-md border border-line bg-elevated-card overflow-hidden">
        <div class="overflow-x-auto">
          <table class="w-full text-left text-xs border-collapse">
            <thead>
              <tr class="border-b border-line bg-inset/60 text-[11px] text-fg-muted">
                <th class="py-2 px-3 font-medium">#</th>
                <th class="py-2 px-3 font-medium">来源</th>
                <th class="py-2 px-3 font-medium">规则</th>
                <th class="py-2 px-3 font-medium">目标</th>
                <th class="py-2 px-3 font-medium">评估结果</th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="tr in result.trace"
                :key="tr.index"
                class="border-b border-line/60 last:border-0"
                :class="tr.matched ? 'bg-status-success-bg/30' : ''"
              >
                <td class="py-2 px-3 font-mono text-fg-muted">{{ tr.index }}</td>
                <td class="py-2 px-3 text-fg-muted">{{ tr.source || '-' }}</td>
                <td class="py-2 px-3 font-medium text-fg">{{ tr.remark || tr.ruleId }}</td>
                <td class="py-2 px-3 font-mono text-fg">{{ tr.target }}</td>
                <td class="py-2 px-3">
                  <span v-if="tr.matched" class="inline-flex items-center gap-1 text-status-success font-medium">
                    <CheckCircle2 class="h-3.5 w-3.5" /> 命中 ({{ (tr.matchedConditions || []).join(', ') }})
                  </span>
                  <span v-else class="inline-flex items-center gap-1 text-fg-muted">
                    <XCircle class="h-3.5 w-3.5 opacity-60" /> {{ tr.reason || '未命中' }}
                  </span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </div>
  </div>
</template>

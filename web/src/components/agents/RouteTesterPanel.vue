<script lang="ts" setup>
import { computed, reactive, ref, watch } from 'vue';
import { CheckCircle2, Compass, Play, XCircle } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { testAgentRouting } from '@/lib/agent-api.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Badge } from '@/components/ui/badge/index.js';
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
  core: 'auto' as 'auto' | 'xray' | 'sing-box',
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

const { t } = useI18n();
const ANY_VALUE = '__any__';

const workerOptions = computed(() =>
  props.workers.map((w) => ({
    value: w.id,
    label: `${w.name}${w.online ? '' : t('agents.routeTester.offlineSuffix')}`,
  })),
);

const workerInboundOptions = computed(() => {
  const opts = [{ value: '', label: t('agents.routeTester.anyInbound') }];
  for (const ib of props.inbounds) {
    if (ib.workerId === form.workerId && ib.tag?.trim()) {
      const coreLabel =
        ib.core ||
        (['hysteria2', 'tuic', 'anytls', 'naive', 'shadowtls', 'snell', 'tailscale', 'masque'].includes(ib.protocol)
          ? 'sing-box'
          : 'xray');
      opts.push({ value: ib.tag, label: `${ib.tag} [${coreLabel}] (${ib.remark})` });
    }
  }
  return opts;
});

const coreOptions = computed(() => [
  { value: 'auto', label: t('agents.routeTester.coreAuto') },
  { value: 'xray', label: t('agents.routeTester.coreXray') },
  { value: 'sing-box', label: t('agents.routeTester.coreSingbox') },
]);

const networkOptions = computed(() => [
  { value: '', label: t('agents.routeTester.anyNetwork') },
  { value: 'tcp', label: 'TCP' },
  { value: 'udp', label: 'UDP' },
]);

const protocolOptions = computed(() => [
  { value: '', label: t('agents.routeTester.anyProtocol') },
  { value: 'tls', label: 'tls' },
  { value: 'http', label: 'http' },
  { value: 'bittorrent', label: 'bittorrent' },
  { value: 'quic', label: 'quic' },
]);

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
    emit('flash', t('agents.routeTester.selectWorkerFirst'), true);
    return;
  }
  testing.value = true;
  try {
    const res = await testAgentRouting<{ success: boolean; result?: RouteTestResponse; error?: string }>({
      workerId: form.workerId,
      core: form.core === 'auto' ? undefined : form.core,
      domain: form.domain.trim(),
      ip: form.ip.trim(),
      port: Number(form.port) || 0,
      protocol: form.protocol,
      network: form.network,
      inboundTag: form.inboundTag,
    });
    if (!res.success || !res.result) {
      emit('flash', res.error || t('agents.routeTester.testFailed'), true);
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
    <div class="bezel-card">
      <div class="bezel-card-inner p-3.5 sm:p-4 space-y-3">
        <div v-if="$slots.subtabs" class="border-b border-line pb-3">
          <slot name="subtabs" />
        </div>

        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="flex items-center gap-2">
            <Compass class="h-4 w-4 text-fg-muted" />
            <span class="font-semibold text-fg">{{ t('agents.routeTester.title') }}</span>
          </div>
          <div class="flex flex-wrap items-center gap-1.5">
            <span class="text-[11px] text-fg-muted">{{ t('agents.routeTester.quickSamples') }}</span>
            <button
              class="h-6 px-2 rounded-sm border border-line bg-inset text-[11px] text-fg-muted hover:text-fg hover:border-line-strong"
              type="button"
              @click="applySample('ai')"
            >
              OpenAI (443)
            </button>
            <button
              class="h-6 px-2 rounded-sm border border-line bg-inset text-[11px] text-fg-muted hover:text-fg hover:border-line-strong"
              type="button"
              @click="applySample('private')"
            >
              {{ t('agents.routeTester.samplePrivateIp') }}
            </button>
            <button
              class="h-6 px-2 rounded-sm border border-line bg-inset text-[11px] text-fg-muted hover:text-fg hover:border-line-strong"
              type="button"
              @click="applySample('bt')"
            >
              BitTorrent
            </button>
          </div>
        </div>

        <div class="grid grid-cols-1 sm:grid-cols-6 gap-2.5">
          <Select
            :model-value="form.workerId || undefined"
            @update:model-value="
              (val) => {
                form.workerId = String(val ?? '');
              }
            "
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
            :placeholder="t('agents.routeTester.domainPlaceholder')"
            class="sm:col-span-2 h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
            type="text"
          />
          <input
            v-model="form.ip"
            :placeholder="t('agents.routeTester.ipPlaceholder')"
            class="h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
            type="text"
          />
          <input
            v-model.number="form.port"
            :placeholder="t('agents.routeTester.portPlaceholder')"
            class="h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
            max="65535"
            min="0"
            type="number"
          />
          <button
            :disabled="testing || !form.workerId"
            class="inline-flex h-8 px-3 items-center justify-center gap-1.5 rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover disabled:opacity-50 transition-colors"
            type="button"
            @click="runRouteTest"
          >
            <Play class="h-3.5 w-3.5" />
            {{ testing ? t('agents.routeTester.evaluating') : t('agents.routeTester.runTest') }}
          </button>
        </div>

        <div class="grid grid-cols-1 sm:grid-cols-4 gap-2.5">
          <Select
            :model-value="form.core"
            @update:model-value="
              (val) => {
                form.core = val === 'xray' || val === 'sing-box' ? val : 'auto';
              }
            "
          >
            <SelectTrigger data-testid="route-tester-core-select" size="sm">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem v-for="opt in coreOptions" :key="opt.value" :value="opt.value">
                {{ opt.label }}
              </SelectItem>
            </SelectContent>
          </Select>
          <Select
            :model-value="form.inboundTag || ANY_VALUE"
            @update:model-value="
              (val) => {
                form.inboundTag = val === ANY_VALUE ? '' : String(val ?? '');
              }
            "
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
            @update:model-value="
              (val) => {
                form.network = val === ANY_VALUE ? '' : String(val ?? '');
              }
            "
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
            @update:model-value="
              (val) => {
                form.protocol = val === ANY_VALUE ? '' : String(val ?? '');
              }
            "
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
    </div>

    <div v-if="result" class="bezel-card overflow-hidden">
      <div class="bezel-card-inner overflow-hidden">
        <!-- Decision Banner -->
        <div
          :class="[result.matched ? 'bg-status-success-bg/35' : '', result.trace?.length ? 'border-b border-line' : '']"
          class="p-3.5 sm:p-4 space-y-2"
        >
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div class="flex items-center gap-2">
              <CheckCircle2 v-if="result.matched" class="h-4 w-4 text-emerald-500 shrink-0" />
              <Compass v-else class="h-4 w-4 text-fg-muted shrink-0" />
              <span class="font-semibold text-fg">
                <template v-if="result.actionType === 'balancer'">
                  {{ t('agents.routeTester.hitBalancer') }}<code class="font-mono">{{ result.finalBalancerTag }}</code>
                  <span class="ml-1.5 text-[11px] font-normal text-fg-muted">({{ result.balancerStrategy }})</span>
                </template>
                <template v-else-if="result.matched">
                  {{ t('agents.routeTester.hitRuleOutbound')
                  }}<code class="font-mono">{{ result.finalOutboundTag }}</code>
                </template>
                <template v-else>
                  {{ t('agents.routeTester.fallbackDefaultOutbound')
                  }}<code class="font-mono">{{ result.defaultOutboundTag }}</code>
                </template>
              </span>
            </div>
            <div class="flex items-center gap-2 shrink-0">
              <Badge v-if="result.core" data-testid="route-tester-result-core" size="xs" variant="muted">
                {{ t('agents.routeTester.resultCoreBadge', { core: result.core }) }}
              </Badge>
              <span class="font-mono text-[11px] text-fg-muted">{{
                t('agents.routeTester.evaluatedCount', { count: result.evaluatedCount })
              }}</span>
            </div>
          </div>

          <div v-if="result.matched" class="text-[11px] text-fg-muted flex flex-wrap gap-3">
            <span>{{
              t('agents.routeTester.ruleLabel', { rule: result.matchedRuleRemark || result.matchedRuleId })
            }}</span>
            <span v-if="result.matchedSource">{{
              t('agents.routeTester.sourceLabel', { source: result.matchedSource })
            }}</span>
            <span v-if="result.matchedConditions?.length">
              {{ t('agents.routeTester.matchedConditions')
              }}<code class="font-mono text-fg">{{ result.matchedConditions.join(' & ') }}</code>
            </span>
          </div>

          <div v-if="result.balancerCandidates?.length" class="text-[11px] text-fg-muted">
            {{ t('agents.routeTester.candidateOutbounds') }}
            <span
              v-for="c in result.balancerCandidates"
              :key="c"
              class="mr-1 inline-flex px-1.5 py-0.5 rounded-sm border border-line bg-surface font-mono text-fg"
            >
              {{ c }}
            </span>
          </div>

          <div v-if="result.notes?.length" class="callout-warning text-[11px]">
            <div v-for="n in result.notes" :key="n">{{ n }}</div>
          </div>
        </div>

        <!-- Evaluation Trace -->
        <div v-if="result.trace?.length" class="overflow-x-auto">
          <table class="w-full text-left text-xs border-collapse">
            <thead>
              <tr class="border-b border-line bg-inset/60 text-[11px] text-fg-muted">
                <th class="py-2 px-3 font-medium">#</th>
                <th class="py-2 px-3 font-medium">{{ t('agents.routeTester.colSource') }}</th>
                <th class="py-2 px-3 font-medium">{{ t('agents.routeTester.colRule') }}</th>
                <th class="py-2 px-3 font-medium">{{ t('agents.routeTester.colTarget') }}</th>
                <th class="py-2 px-3 font-medium">{{ t('agents.routeTester.colResult') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="tr in result.trace"
                :key="tr.index"
                :class="tr.matched ? 'bg-status-success-bg/30' : ''"
                class="border-b border-line-subtle last:border-0"
              >
                <td class="py-2 px-3 font-mono text-fg-muted">{{ tr.index }}</td>
                <td class="py-2 px-3 text-fg-muted">{{ tr.source || '-' }}</td>
                <td class="py-2 px-3 font-medium text-fg">{{ tr.remark || tr.ruleId }}</td>
                <td class="py-2 px-3 font-mono text-fg">{{ tr.target }}</td>
                <td class="py-2 px-3">
                  <span v-if="tr.matched" class="inline-flex items-center gap-1 text-status-success font-medium">
                    <CheckCircle2 class="h-3.5 w-3.5" />
                    {{
                      t('agents.routeTester.hitWithConditions', { conditions: (tr.matchedConditions || []).join(', ') })
                    }}
                  </span>
                  <span v-else class="inline-flex items-center gap-1 text-fg-muted">
                    <XCircle class="h-3.5 w-3.5 opacity-60" /> {{ tr.reason || t('agents.routeTester.missed') }}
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

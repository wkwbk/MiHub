<script lang="ts" setup>
import { ref, watch } from 'vue';
import { RefreshCw, Search } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { scanAgentRealityTargets } from '@/lib/agent-api.js';
import {
  Dialog,
  DialogBody,
  DialogCloseButton,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { ScrollArea } from '@/components/ui/scroll-area/index.js';
import type { RealityScanResult } from '../types.js';

const MLDSA65_MIN_CERT_CHAIN_BYTES = 3500;

const props = defineProps<{
  show: boolean;
  mldsa65Enabled?: boolean;
  workerId?: string;
}>();

const emit = defineEmits<{
  'update:show': [value: boolean];
  pick: [result: RealityScanResult];
  flash: [message: string, isError?: boolean];
}>();

const { t } = useI18n();
const loading = ref(Boolean(props.show));
const query = ref('');
const results = ref<RealityScanResult[]>([]);
const filteredCloudflare = ref(0);
const executedOn = ref<'worker' | 'master' | ''>('');
let scanSeq = 0;

async function runDiscover(customInput?: string) {
  const seq = ++scanSeq;
  loading.value = true;
  results.value = [];
  filteredCloudflare.value = 0;
  executedOn.value = '';
  try {
    const tokens = (customInput ?? query.value)
      .split(/[\s,;]+/)
      .map((s) => s.trim())
      .filter(Boolean);
    const res = await scanAgentRealityTargets<{
      success: boolean;
      results?: RealityScanResult[];
      filteredCloudflare?: number;
      executedOn?: string;
      error?: string;
    }>({
      mode: 'discover',
      targets: tokens.length > 0 ? tokens : undefined,
      workerId: props.workerId || undefined,
    });
    if (seq !== scanSeq) return;
    executedOn.value = res.executedOn === 'worker' ? 'worker' : res.executedOn === 'master' ? 'master' : '';
    if (res.success) {
      const rawResults = res.results || [];
      const nonCloudflare = rawResults.filter((row) => !row.cloudflare);
      results.value = nonCloudflare;
      filteredCloudflare.value = (Number(res.filteredCloudflare) || 0) + (rawResults.length - nonCloudflare.length);
    } else {
      emit('flash', res.error || t('agents.modals.realityScanner.scanFailed'), true);
    }
  } catch (err) {
    if (seq === scanSeq) {
      emit('flash', err instanceof Error ? err.message : String(err), true);
    }
  } finally {
    if (seq === scanSeq) {
      loading.value = false;
    }
  }
}

watch(
  () => props.show,
  (open) => {
    if (open) {
      void runDiscover();
    } else {
      scanSeq += 1;
      loading.value = false;
      results.value = [];
      filteredCloudflare.value = 0;
      executedOn.value = '';
    }
  },
  { immediate: true },
);
</script>

<template>
  <Dialog :open="show" @update:open="(val) => emit('update:show', val)">
    <DialogContent :aria-describedby="undefined" size="4xl">
      <DialogHeader>
        <div class="flex items-start justify-between gap-3">
          <div class="min-w-0">
            <div class="flex flex-wrap items-center gap-2">
              <DialogTitle>{{ t('agents.modals.realityScanner.title') }}</DialogTitle>
              <span
                v-if="executedOn"
                :class="
                  executedOn === 'worker'
                    ? 'border-status-success-border bg-status-success-bg text-status-success'
                    : 'border-line bg-inset text-fg-muted'
                "
                class="inline-flex items-center px-2 py-0.5 rounded-sm border text-[11px] font-medium"
                data-testid="reality-scan-executed-on"
              >
                {{
                  executedOn === 'worker'
                    ? t('agents.modals.realityScanner.executedOnWorker')
                    : t('agents.modals.realityScanner.executedOnMaster')
                }}
              </span>
            </div>
            <p class="text-xs text-fg-muted mt-0.5">
              {{ t('agents.modals.realityScanner.subtitle') }}
            </p>
          </div>
          <DialogCloseButton
            :aria-label="t('agents.modals.realityScanner.close')"
            @click="emit('update:show', false)"
          />
        </div>
      </DialogHeader>

      <DialogBody flush>
        <div class="bezel-sections text-xs">
          <div class="space-y-2.5">
            <div class="flex flex-col sm:flex-row sm:items-center gap-2">
              <div class="relative w-full sm:flex-1 sm:min-w-55">
                <Search
                  class="h-3.5 w-3.5 text-fg-muted absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none"
                />
                <input
                  v-model="query"
                  :placeholder="t('agents.modals.realityScanner.queryPlaceholder')"
                  class="w-full h-8 pl-8 pr-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                  type="text"
                  @keyup.enter="runDiscover()"
                />
              </div>
              <button
                :disabled="loading"
                class="inline-flex h-8 px-3 w-full sm:w-auto justify-center items-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors disabled:opacity-50"
                type="button"
                @click="runDiscover()"
              >
                <RefreshCw :class="{ 'animate-spin': loading }" class="h-3.5 w-3.5" />
                {{ loading ? t('agents.modals.realityScanner.scanning') : t('agents.modals.realityScanner.startScan') }}
              </button>
            </div>

            <div
              v-if="!loading && filteredCloudflare > 0 && results.length > 0"
              class="rounded-md border border-line bg-inset px-3 py-1.5 text-[11px] text-fg-muted"
            >
              {{ t('agents.modals.realityScanner.filteredCloudflareHint', { count: filteredCloudflare }) }}
            </div>
          </div>

          <div class="bezel-section-raw">
            <ScrollArea class="max-h-95" horizontal>
              <table class="w-full text-left text-xs border-collapse">
                <thead class="sticky top-0 bg-inset border-b border-line text-[11px] text-fg-muted">
                  <tr>
                    <th class="py-2 px-3 font-medium">{{ t('agents.modals.realityScanner.colTarget') }}</th>
                    <th class="py-2 px-2.5 font-medium whitespace-nowrap">
                      {{ t('agents.modals.realityScanner.colStatus') }}
                    </th>
                    <th class="py-2 px-2.5 font-medium whitespace-nowrap">TLS / ALPN</th>
                    <th class="py-2 px-2.5 font-medium whitespace-nowrap">
                      {{ t('agents.modals.realityScanner.colCurve') }}
                    </th>
                    <th class="py-2 px-2.5 font-medium">{{ t('agents.modals.realityScanner.colCert') }}</th>
                    <th class="py-2 px-2.5 font-medium whitespace-nowrap">
                      {{ t('agents.modals.realityScanner.colLatency') }}
                    </th>
                    <th class="py-2 px-3 text-right font-medium whitespace-nowrap">
                      {{ t('agents.modals.realityScanner.colAction') }}
                    </th>
                  </tr>
                </thead>
                <tbody class="divide-y divide-line">
                  <tr v-if="loading && results.length === 0">
                    <td class="py-8 text-center text-fg-muted" colspan="7">
                      {{ t('agents.modals.realityScanner.probingHint') }}
                    </td>
                  </tr>
                  <tr v-else-if="results.length === 0">
                    <td class="py-8 text-center text-fg-muted" colspan="7">
                      {{
                        filteredCloudflare > 0
                          ? t('agents.modals.realityScanner.allFilteredCloudflareHint', { count: filteredCloudflare })
                          : t('agents.modals.realityScanner.emptyHint')
                      }}
                    </td>
                  </tr>
                  <tr v-for="row in results" :key="row.target" class="hover:bg-hover/40">
                    <td class="py-2 px-3 font-mono">
                      <div class="font-medium text-fg">{{ row.target }}</div>
                      <div v-if="row.ip" class="text-[11px] text-fg-muted">{{ row.ip }}</div>
                    </td>
                    <td class="py-2 px-2.5 whitespace-nowrap">
                      <span
                        v-if="row.feasible"
                        class="inline-flex px-1.5 py-0.5 rounded-sm border border-status-success-border bg-status-success-bg text-status-success text-[11px] font-medium"
                      >
                        {{ t('agents.modals.realityScanner.feasible') }}
                      </span>
                      <span
                        v-else
                        :title="row.reason || t('agents.modals.realityScanner.notFeasibleTitle')"
                        class="inline-flex px-1.5 py-0.5 rounded-sm border border-status-warning-border bg-status-warning-bg text-status-warning text-[11px] font-medium"
                      >
                        {{ t('agents.modals.realityScanner.notRecommended') }}
                      </span>
                    </td>
                    <td class="py-2 px-2.5 whitespace-nowrap font-mono text-fg-muted">
                      {{ row.tlsVersion || '—' }} / {{ row.alpn || '—' }}
                    </td>
                    <td class="py-2 px-2.5 whitespace-nowrap font-mono text-fg-muted">
                      {{ row.curveID || '—' }}
                    </td>
                    <td class="py-2 px-2.5">
                      <div :title="row.certSubject || row.reason" class="truncate max-w-50 text-fg">
                        {{
                          row.certValid
                            ? row.certSubject || t('agents.modals.realityScanner.trustedCert')
                            : row.reason || t('agents.modals.realityScanner.invalidCert')
                        }}
                      </div>
                      <div
                        v-if="row.certChainBytes > 0"
                        :class="
                          mldsa65Enabled && row.certChainBytes < MLDSA65_MIN_CERT_CHAIN_BYTES
                            ? 'text-status-warning'
                            : 'text-fg-muted'
                        "
                        class="text-[11px] font-mono"
                      >
                        {{ row.certChainBytes }} B
                        <span v-if="mldsa65Enabled && row.certChainBytes < MLDSA65_MIN_CERT_CHAIN_BYTES">{{
                          t('agents.modals.realityScanner.chainWarning', { bytes: MLDSA65_MIN_CERT_CHAIN_BYTES })
                        }}</span>
                      </div>
                    </td>
                    <td class="py-2 px-2.5 whitespace-nowrap font-mono">
                      {{ row.latencyMs > 0 ? `${row.latencyMs} ms` : '—' }}
                    </td>
                    <td class="py-2 px-3 text-right whitespace-nowrap">
                      <Button
                        size="xs"
                        type="button"
                        variant="secondary"
                        @click="
                          emit('pick', row);
                          emit('update:show', false);
                        "
                      >
                        {{ t('agents.modals.realityScanner.pick') }}
                      </Button>
                    </td>
                  </tr>
                </tbody>
              </table>
            </ScrollArea>
          </div>
        </div>
      </DialogBody>
    </DialogContent>
  </Dialog>
</template>

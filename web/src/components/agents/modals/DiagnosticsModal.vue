<script lang="ts" setup>
import { computed, ref } from 'vue';
import { useI18n } from '@/i18n/index.js';
import { formatSpeedMBs } from '@/utils/ping.js';
import { probeAgentTargets } from '@/lib/agent-api.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Textarea } from '@/components/ui/textarea/index.js';
import { DEFAULT_PROBE_URL } from '@/core/domain/default-settings.js';
import { PROBE_MODE_OPTIONS } from '../constants.js';
import type { InboundSpec, ProbeResult } from '../types.js';

const props = defineProps<{
  show: boolean;
  inbounds: InboundSpec[];
  defaultProbeCore?: string;
}>();

const emit = defineEmits<{
  'update:show': [value: boolean];
  'open-core-manager': [];
  flash: [message: string, isError?: boolean];
}>();

const { t } = useI18n();

const probeEngineOptions = computed(() => [
  { value: 'auto', label: t('agents.modals.diagnostics.engineAuto') },
  { value: 'sing-box', label: t('agents.modals.diagnostics.engineSingbox') },
  { value: 'xray', label: t('agents.modals.diagnostics.engineXray') },
]);

const probeModeOptions = computed(() =>
  PROBE_MODE_OPTIONS.map((opt) => ({
    value: opt.value,
    label:
      opt.value === 'latency'
        ? t('agents.modals.diagnostics.modeLatency')
        : opt.value === 'geo'
          ? t('agents.modals.diagnostics.modeGeo')
          : opt.value === 'speed'
            ? t('agents.modals.diagnostics.modeSpeed')
            : opt.label,
  })),
);

const probeInput = ref(`${DEFAULT_PROBE_URL}\n1.1.1.1:443`);
const probeEngine = ref<'auto' | 'sing-box' | 'xray'>('auto');
const probeMode = ref<'latency' | 'geo' | 'speed'>('latency');
const probeCoreEngine = ref('');
const probing = ref(false);
const probeResults = ref<ProbeResult[]>([]);
const shareLinkToNodeId = ref<Map<string, string>>(new Map());

function loadAgentInboundsToProbe() {
  const links: string[] = [];
  const idMap = new Map<string, string>();
  for (const ib of props.inbounds) {
    const clients = ib.clients || [];
    if (clients.length > 0) {
      for (const c of clients) {
        if (c.enable && c.shareLink) {
          const cleanLink = c.shareLink.trim();
          links.push(cleanLink);
          idMap.set(cleanLink, `probe:${ib.id}:${c.id || c.email || links.length}`);
        }
      }
    } else if (ib.enabled && ib.shareLink) {
      const cleanLink = ib.shareLink.trim();
      links.push(cleanLink);
      idMap.set(cleanLink, `probe:${ib.id}`);
    }
  }
  shareLinkToNodeId.value = idMap;
  if (links.length === 0) {
    emit('flash', t('agents.modals.diagnostics.noEnabledNodes'), true);
    return;
  }
  probeInput.value = links.join('\n');
}

async function runProbe() {
  const lines = probeInput.value
    .split('\n')
    .map((l) => l.trim())
    .filter(Boolean);
  if (lines.length === 0) {
    emit('flash', t('agents.modals.diagnostics.targetRequired'), true);
    return;
  }
  probing.value = true;
  try {
    const res = await probeAgentTargets<{
      success: boolean;
      probeCore?: string;
      results?: ProbeResult[];
      error?: string;
    }>({
      targets: lines.map((url, idx) => ({ id: shareLinkToNodeId.value.get(url) || `t-${idx}`, url })),
      timeoutMs: probeMode.value === 'speed' ? 10000 : 5000,
      mode: probeMode.value,
      engine: probeEngine.value === 'auto' ? '' : probeEngine.value,
    });
    probeResults.value = Array.isArray(res.results) ? res.results : [];
    probeCoreEngine.value = res.probeCore || '';
    emit(
      'flash',
      t('agents.modals.diagnostics.probeDone', {
        count: probeResults.value.length,
        engine: res.probeCore || t('agents.modals.diagnostics.tcpFallback'),
      }),
    );
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    probing.value = false;
  }
}
</script>

<template>
  <Dialog :open="show" @update:open="(val) => emit('update:show', val)">
    <DialogContent :aria-describedby="undefined" size="4xl">
      <DialogHeader>
        <div class="flex flex-wrap items-center justify-between gap-3">
          <div class="flex flex-wrap items-center gap-2 min-w-0">
            <DialogTitle>{{ t('agents.modals.diagnostics.title') }}</DialogTitle>
            <span
              v-if="probeCoreEngine || defaultProbeCore"
              class="text-[11px] px-2 py-0.5 rounded-md border border-line bg-inset text-fg-muted font-mono"
            >
              {{ probeCoreEngine || defaultProbeCore }}
            </span>
          </div>
          <div class="flex flex-col sm:flex-row sm:items-center gap-2 w-full sm:w-auto">
            <div class="w-full sm:w-40">
              <Select
                :model-value="probeEngine"
                @update:model-value="
                  (val) => {
                    probeEngine = String(val) as typeof probeEngine;
                  }
                "
              >
                <SelectTrigger :aria-label="t('agents.modals.diagnostics.engineAria')" size="sm">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem v-for="opt in probeEngineOptions" :key="opt.value" :value="opt.value">
                    {{ opt.label }}
                  </SelectItem>
                </SelectContent>
              </Select>
            </div>
            <div class="w-full sm:w-48">
              <Select
                :model-value="probeMode"
                @update:model-value="
                  (val) => {
                    probeMode = String(val) as typeof probeMode;
                  }
                "
              >
                <SelectTrigger :aria-label="t('agents.modals.diagnostics.modeAria')" size="sm">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem v-for="opt in probeModeOptions" :key="opt.value" :value="opt.value">
                    {{ opt.label }}
                  </SelectItem>
                </SelectContent>
              </Select>
            </div>
            <button
              class="inline-flex h-8 px-3 w-full sm:w-auto items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
              type="button"
              @click="emit('open-core-manager')"
            >
              {{ t('agents.modals.diagnostics.manageCores') }}
            </button>
            <button
              class="inline-flex h-8 px-3 w-full sm:w-auto items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
              type="button"
              @click="loadAgentInboundsToProbe"
            >
              {{ t('agents.modals.diagnostics.loadUserNodes') }}
            </button>
          </div>
        </div>
      </DialogHeader>

      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
        <div class="space-y-3 text-xs">
          <Textarea
            v-model="probeInput"
            :placeholder="t('agents.modals.diagnostics.inputPlaceholder')"
            class="text-xs font-mono whitespace-pre overflow-x-auto"
            rows="4"
          />
          <div class="flex justify-end">
            <button
              :disabled="probing"
              class="inline-flex h-8 px-4 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors disabled:opacity-50"
              type="button"
              @click="runProbe"
            >
              {{ probing ? t('agents.modals.diagnostics.probing') : t('agents.modals.diagnostics.startProbe') }}
            </button>
          </div>
          <div v-if="probeResults.length > 0" class="space-y-1.5 max-h-72 overflow-y-auto">
            <div
              v-for="(item, idx) in probeResults"
              :key="idx"
              class="modal-section-card rounded-md px-3.5 py-2.5 flex flex-wrap items-center justify-between gap-3"
            >
              <div class="min-w-0 flex-1 wrap-break-word">
                <span class="font-medium text-fg">{{ item.name || item.host || item.url }}</span>
                <span v-if="item.host && item.port" class="text-fg-muted ml-2">({{ item.host }}:{{ item.port }})</span>
                <span
                  v-if="item.exitIp"
                  class="ml-2 px-1.5 py-0.5 rounded-md border border-line bg-hover text-fg font-mono text-[11px]"
                >
                  {{ item.country || '?' }} · {{ item.exitIp }} {{ item.asn ? `· ${item.asn}` : '' }}
                </span>
              </div>
              <div class="shrink-0 flex items-center gap-2">
                <span
                  :class="
                    item.probeMode === 'core'
                      ? 'border-line-strong bg-active text-fg'
                      : 'border-line bg-transparent text-fg-muted'
                  "
                  class="px-1.5 py-0.5 rounded-md border text-[10px] uppercase"
                >
                  {{
                    item.probeMode === 'core' ? item.coreEngine || 'CORE' : t('agents.modals.diagnostics.tcpFallback')
                  }}
                </span>
                <span v-if="item.speedMbps" class="font-mono text-sky-600 dark:text-sky-400 font-semibold">
                  {{ formatSpeedMBs(item.speedMbps) }}
                </span>
                <span :class="item.ok ? 'text-status-success' : 'text-status-danger'" class="font-mono font-semibold">
                  {{ item.ok ? `${item.latencyMs} ms` : item.error || 'FAIL' }}
                </span>
              </div>
            </div>
          </div>
        </div>
      </div>

      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)">
          {{ t('agents.modals.diagnostics.close') }}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>

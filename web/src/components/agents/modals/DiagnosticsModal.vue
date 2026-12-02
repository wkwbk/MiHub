<script setup lang="ts">
import { ref } from 'vue';
import { request } from '@/lib/http.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { PROBE_MODE_OPTIONS } from '../constants.js';
import type { InboundSpec, ProbeResult } from '../types.js';

const props = defineProps<{
  show: boolean;
  inbounds: InboundSpec[];
  defaultProbeCore?: string;
}>();

const emit = defineEmits<{
  'update:show': [value: boolean];
  flash: [message: string, isError?: boolean];
}>();

const probeInput = ref('https://www.gstatic.com/generate_204\n1.1.1.1:443');
const probeMode = ref<'latency' | 'geo' | 'speed'>('latency');
const probeCoreEngine = ref('');
const probing = ref(false);
const probeResults = ref<ProbeResult[]>([]);

function loadAgentInboundsToProbe() {
  const links: string[] = [];
  for (const ib of props.inbounds) {
    for (const c of ib.clients || []) {
      if (c.enable && c.shareLink) links.push(c.shareLink);
    }
  }
  if (links.length === 0) {
    emit('flash', '当前没有可测速的启用节点', true);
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
    emit('flash', '请输入至少一行测速目标（节点链接 / host:port / URL）', true);
    return;
  }
  probing.value = true;
  try {
    const res = await request<{ success: boolean; probeCore?: string; results?: ProbeResult[]; error?: string }>(
      '/api/agent/probe',
      {
        method: 'POST',
        body: JSON.stringify({
          targets: lines.map((url, idx) => ({ id: `t-${idx}`, url })),
          timeoutMs: probeMode.value === 'speed' ? 10000 : 5000,
          mode: probeMode.value,
        }),
      },
    );
    probeResults.value = Array.isArray(res.results) ? res.results : [];
    probeCoreEngine.value = res.probeCore || '';
    emit('flash', `测速完成：共探测 ${probeResults.value.length} 个目标（引擎：${res.probeCore || 'TCP 降级'}）`);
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
            <DialogTitle>高级诊断（全协议真连接测速 / 落地检测）</DialogTitle>
            <span
              v-if="probeCoreEngine || defaultProbeCore"
              class="text-[11px] px-2 py-0.5 rounded-md border border-line bg-inset text-fg-muted font-mono"
            >
              {{ probeCoreEngine || defaultProbeCore }}
            </span>
          </div>
          <div class="flex flex-col sm:flex-row sm:items-center gap-2 w-full sm:w-auto">
            <div class="w-full sm:w-48">
              <Select
                :model-value="probeMode"
                @update:model-value="(val) => { probeMode = String(val) as typeof probeMode; }"
              >
                <SelectTrigger aria-label="测速模式" size="sm">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem v-for="opt in PROBE_MODE_OPTIONS" :key="opt.value" :value="opt.value">
                    {{ opt.label }}
                  </SelectItem>
                </SelectContent>
              </Select>
            </div>
            <button
              type="button"
              class="inline-flex h-8 px-3 w-full sm:w-auto items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
              @click="loadAgentInboundsToProbe"
            >
              载入已建用户节点
            </button>
          </div>
        </div>
      </DialogHeader>

      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
        <div class="space-y-3 text-xs">
          <textarea
            v-model="probeInput"
            rows="4"
            placeholder="每行一个目标：支持 vless:// / vmess:// / trojan:// / ss:// / hysteria2:// / tuic:// / anytls:// / host:port / https://..."
            class="w-full px-3 py-2 text-xs font-mono whitespace-pre overflow-x-auto rounded-md border border-line bg-inset text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
          />
          <div class="flex justify-end">
            <button
              type="button"
              class="inline-flex h-8 px-4 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors disabled:opacity-50"
              :disabled="probing"
              @click="runProbe"
            >
              {{ probing ? '探测中...' : '开始探测' }}
            </button>
          </div>
          <div v-if="probeResults.length > 0" class="space-y-1.5 max-h-72 overflow-y-auto">
            <div
              v-for="(item, idx) in probeResults"
              :key="idx"
              class="modal-section-card rounded-md px-3.5 py-2.5 flex flex-wrap items-center justify-between gap-3"
            >
              <div class="min-w-0 flex-1 break-words">
                <span class="font-medium text-fg">{{ item.name || item.host || item.url }}</span>
                <span v-if="item.host && item.port" class="text-fg-muted ml-2">({{ item.host }}:{{ item.port }})</span>
                <span v-if="item.exitIp" class="ml-2 px-1.5 py-0.5 rounded-md border border-line bg-hover text-fg font-mono text-[11px]">
                  {{ item.country || '?' }} · {{ item.exitIp }} {{ item.asn ? `· ${item.asn}` : '' }}
                </span>
              </div>
              <div class="shrink-0 flex items-center gap-2">
                <span
                  class="px-1.5 py-0.5 rounded-md border text-[10px] uppercase"
                  :class="item.probeMode === 'core' ? 'border-line-strong bg-active text-fg' : 'border-line bg-transparent text-fg-muted'"
                >
                  {{ item.probeMode === 'core' ? item.coreEngine || 'CORE' : 'TCP降级' }}
                </span>
                <span v-if="item.speedMbps" class="font-mono text-sky-600 dark:text-sky-400 font-semibold">
                  {{ item.speedMbps }} Mbps
                </span>
                <span
                  :class="item.ok ? 'text-status-success' : 'text-status-danger'"
                  class="font-mono font-semibold"
                >
                  {{ item.ok ? `${item.latencyMs} ms` : item.error || 'FAIL' }}
                </span>
              </div>
            </div>
          </div>
        </div>
      </div>

      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)">关闭</Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>

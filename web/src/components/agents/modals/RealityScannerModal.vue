<script setup lang="ts">
import { ref, watch } from 'vue';
import { RefreshCw, Search } from '@lucide/vue';
import { request } from '@/lib/http.js';
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import type { RealityScanResult } from '../types.js';

const MLDSA65_MIN_CERT_CHAIN_BYTES = 3500;

const props = defineProps<{
  show: boolean;
  mldsa65Enabled?: boolean;
}>();

const emit = defineEmits<{
  'update:show': [value: boolean];
  pick: [result: RealityScanResult];
  flash: [message: string, isError?: boolean];
}>();

const loading = ref(Boolean(props.show));
const query = ref('');
const results = ref<RealityScanResult[]>([]);
let scanSeq = 0;

async function runDiscover(customInput?: string) {
  const seq = ++scanSeq;
  loading.value = true;
  results.value = [];
  try {
    const tokens = (customInput ?? query.value)
      .split(/[\s,;]+/)
      .map((s) => s.trim())
      .filter(Boolean);
    const res = await request<{
      success: boolean;
      results?: RealityScanResult[];
      error?: string;
    }>('/api/agent/xray/reality-scan', {
      method: 'POST',
      body: JSON.stringify({
        mode: 'discover',
        targets: tokens.length > 0 ? tokens : undefined,
      }),
    });
    if (seq !== scanSeq) return;
    if (res.success) {
      results.value = res.results || [];
    } else {
      emit('flash', res.error || '扫描 REALITY 目标失败', true);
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
    }
  },
  { immediate: true },
);
</script>

<template>
  <Dialog :open="show" @update:open="(val) => emit('update:show', val)">
    <DialogContent :aria-describedby="undefined" size="4xl">
      <DialogHeader>
        <DialogTitle>REALITY 伪装目标扫描器</DialogTitle>
        <p class="text-xs text-fg-muted mt-0.5">
          测试候选域名的 TLS 1.3、HTTP/2 (h2)、X25519 及公开可信证书链（可输入自定义域名、IP 或 CIDR，逗号/空格分隔）
        </p>
      </DialogHeader>

      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
        <div class="space-y-3 text-xs">
        <div class="flex flex-col sm:flex-row sm:items-center gap-2">
          <div class="relative w-full sm:flex-1 sm:min-w-[220px]">
            <Search class="h-3.5 w-3.5 text-fg-muted absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
            <input
              v-model="query"
              type="text"
              placeholder="留空扫描默认候选池，或输入如 www.apple.com, 1.1.1.0/30"
              class="w-full h-8 pl-8 pr-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
              @keyup.enter="runDiscover()"
            />
          </div>
          <button
            type="button"
            class="inline-flex h-8 px-3 w-full sm:w-auto justify-center items-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors disabled:opacity-50"
            :disabled="loading"
            @click="runDiscover()"
          >
            <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': loading }" />
            {{ loading ? '扫描中...' : '开始 / 重新扫描' }}
          </button>
        </div>

        <div class="rounded-md border border-line bg-elevated-card overflow-hidden">
          <div class="max-h-[380px] overflow-auto">
            <table class="w-full text-left text-xs border-collapse">
              <thead class="sticky top-0 bg-inset border-b border-line text-[11px] text-fg-muted">
                <tr>
                  <th class="py-2 px-3 font-medium">目标 / IP</th>
                  <th class="py-2 px-2.5 font-medium whitespace-nowrap">状态</th>
                  <th class="py-2 px-2.5 font-medium whitespace-nowrap">TLS / ALPN</th>
                  <th class="py-2 px-2.5 font-medium whitespace-nowrap">曲线</th>
                  <th class="py-2 px-2.5 font-medium">证书主体 / 链字节</th>
                  <th class="py-2 px-2.5 font-medium whitespace-nowrap">延迟</th>
                  <th class="py-2 px-3 text-right font-medium whitespace-nowrap">操作</th>
                </tr>
              </thead>
              <tbody class="divide-y divide-line">
                <tr v-if="loading && results.length === 0">
                  <td colspan="7" class="py-8 text-center text-fg-muted">正在并发探测候选目标的 TLS 握手特性...</td>
                </tr>
                <tr v-else-if="results.length === 0">
                  <td colspan="7" class="py-8 text-center text-fg-muted">暂无扫描结果，请点击上方按钮发起扫描</td>
                </tr>
                <tr v-for="row in results" :key="row.target" class="hover:bg-hover/40">
                  <td class="py-2 px-3 font-mono">
                    <div class="font-medium text-fg">{{ row.target }}</div>
                    <div v-if="row.ip" class="text-[11px] text-fg-muted">{{ row.ip }}</div>
                  </td>
                  <td class="py-2 px-2.5 whitespace-nowrap">
                    <span
                      v-if="row.feasible"
                      class="inline-flex px-1.5 py-0.5 rounded border border-status-success-border bg-status-success-bg text-status-success text-[11px] font-medium"
                    >
                      可用
                    </span>
                    <span
                      v-else
                      :title="row.reason || '不满足 REALITY 条件'"
                      class="inline-flex px-1.5 py-0.5 rounded border border-status-warning-border bg-status-warning-bg text-status-warning text-[11px] font-medium"
                    >
                      不推荐
                    </span>
                  </td>
                  <td class="py-2 px-2.5 whitespace-nowrap font-mono text-fg-muted">
                    {{ row.tlsVersion || '—' }} / {{ row.alpn || '—' }}
                  </td>
                  <td class="py-2 px-2.5 whitespace-nowrap font-mono text-fg-muted">
                    {{ row.curveID || '—' }}
                  </td>
                  <td class="py-2 px-2.5">
                    <div class="truncate max-w-[200px] text-fg" :title="row.certSubject || row.reason">
                      {{ row.certValid ? (row.certSubject || '可信证书') : (row.reason || '证书无效') }}
                    </div>
                    <div v-if="row.certChainBytes > 0" class="text-[11px] font-mono" :class="mldsa65Enabled && row.certChainBytes < MLDSA65_MIN_CERT_CHAIN_BYTES ? 'text-status-warning' : 'text-fg-muted'">
                      {{ row.certChainBytes }} B
                      <span v-if="mldsa65Enabled && row.certChainBytes < MLDSA65_MIN_CERT_CHAIN_BYTES">(&lt;{{ MLDSA65_MIN_CERT_CHAIN_BYTES }} B 警告)</span>
                    </div>
                  </td>
                  <td class="py-2 px-2.5 whitespace-nowrap font-mono">
                    {{ row.latencyMs > 0 ? `${row.latencyMs} ms` : '—' }}
                  </td>
                  <td class="py-2 px-3 text-right whitespace-nowrap">
                    <button
                      type="button"
                      class="text-xs font-medium text-sky-600 dark:text-sky-400 hover:underline"
                      @click="emit('pick', row); emit('update:show', false)"
                    >
                      选用
                    </button>
                  </td>
                </tr>
              </tbody>
            </table>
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

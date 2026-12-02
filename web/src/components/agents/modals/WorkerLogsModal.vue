<script setup lang="ts">
import { ref, watch } from 'vue';
import { Loader2, RefreshCw } from '@lucide/vue';
import { request } from '@/lib/http.js';
import { useI18n } from '@/i18n/index.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { formatCoreVersion } from '../constants.js';
import type { WorkerCommandAction, WorkerCommandResult, WorkerInfo, WorkerLogsMeta } from '../types.js';

const UPGRADE_CORE_OPTIONS = [
  { value: 'upgrade_xray', label: 'Xray-core (VLESS / VMess / Trojan / SS)' },
  { value: 'upgrade_singbox', label: 'sing-box (Hysteria2 / TUIC v5 / AnyTLS)' },
  { value: 'upgrade_worker', label: 'Worker Agent 自身 · 校验并重启' },
  { value: 'update_geodata', label: 'GeoIP / GeoSite 分流数据 · 失败回滚' },
];

const props = defineProps<{
  logsShow: boolean;
  logsWorker: WorkerInfo | null;
  upgradeShow: boolean;
  upgradeWorker: WorkerInfo | null;
  commandBusy: boolean;
}>();

const emit = defineEmits<{
  'update:logsShow': [value: boolean];
  'update:upgradeShow': [value: boolean];
  'confirm-upgrade': [worker: WorkerInfo, action: WorkerCommandAction, proxyPrefix: string, useMasterProxy: boolean];
  flash: [message: string, isError?: boolean];
}>();

const { t } = useI18n();

const logsLoading = ref(false);
const logsLoaded = ref(false);
const logsLines = ref<string[]>([]);
const logsMeta = ref<WorkerLogsMeta>({});
let logsSeq = 0;
const upgradeProxyPrefix = ref('');
const useMasterProxy = ref(false);
const upgradeTarget = ref<WorkerCommandAction>('upgrade_xray');

async function refreshWorkerLogs(seq?: number) {
  if (!props.logsWorker) return;
  const activeSeq = typeof seq === 'number' ? seq : ++logsSeq;
  logsLoading.value = true;
  try {
    const res = await request<{
      success: boolean;
      lines?: string[];
      xrayRunning?: boolean;
      xrayVersion?: string;
      singboxRunning?: boolean;
      singboxVersion?: string;
      lastError?: string;
      lastCommandResult?: WorkerCommandResult;
      error?: string;
    }>(`/api/agent/workers/${encodeURIComponent(props.logsWorker.id)}/logs`);
    if (activeSeq !== logsSeq) return;
    if (res.success) {
      logsLines.value = Array.isArray(res.lines) ? res.lines : [];
      logsMeta.value = {
        xrayRunning: res.xrayRunning,
        xrayVersion: res.xrayVersion,
        singboxRunning: res.singboxRunning,
        singboxVersion: res.singboxVersion,
        lastError: res.lastError,
        lastCommandResult: res.lastCommandResult,
      };
    } else {
      emit('flash', res.error || '拉取运行日志失败', true);
    }
  } catch (err) {
    if (activeSeq === logsSeq) {
      emit('flash', err instanceof Error ? err.message : String(err), true);
    }
  } finally {
    if (activeSeq === logsSeq) {
      logsLoaded.value = true;
      logsLoading.value = false;
    }
  }
}

watch(
  () => [props.logsShow, props.logsWorker?.id] as const,
  ([open, workerId]) => {
    if (open && workerId) {
      logsLines.value = [];
      logsMeta.value = {};
      logsLoaded.value = false;
      logsLoading.value = true;
      void refreshWorkerLogs(++logsSeq);
    } else {
      logsSeq += 1;
      logsLoading.value = false;
      logsLoaded.value = Boolean(open && !workerId);
      logsLines.value = [];
      logsMeta.value = {};
    }
  },
  { immediate: true },
);

async function copyWorkerLogs() {
  if (logsLines.value.length === 0) return;
  const ok = await copyTextToClipboard(logsLines.value.join('\n'));
  emit('flash', ok ? '运行日志已复制到剪贴板' : '复制日志失败', !ok);
}

function submitUpgrade() {
  if (!props.upgradeWorker) return;
  emit('confirm-upgrade', props.upgradeWorker, upgradeTarget.value, upgradeProxyPrefix.value, useMasterProxy.value);
}
</script>

<template>
  <!-- Worker Core Logs Modal -->
  <Dialog :open="logsShow" @update:open="(val) => emit('update:logsShow', val)">
    <DialogContent :aria-describedby="undefined" size="4xl">
      <DialogHeader>
        <div class="flex flex-wrap items-center justify-between gap-2.5">
          <div class="min-w-0">
            <DialogTitle class="truncate">
              内核运行日志 · {{ logsWorker?.name || logsWorker?.id }}
            </DialogTitle>
            <p class="text-xs text-fg-muted mt-0.5 font-mono">
              <span v-if="logsLoading && !logsLoaded">正在检测内核运行状态...</span>
              <template v-else>
                <span :title="logsMeta.xrayVersion || ''">
                  Xray: {{ logsMeta.xrayRunning ? '运行中' : '未运行'
                  }}<span v-if="formatCoreVersion(logsMeta.xrayVersion)">
                    ({{ formatCoreVersion(logsMeta.xrayVersion) }})
                  </span>
                </span>
                <span :title="logsMeta.singboxVersion || ''">
                  · sing-box: {{ logsMeta.singboxRunning ? '运行中' : '待命'
                  }}<span v-if="formatCoreVersion(logsMeta.singboxVersion)">
                    ({{ formatCoreVersion(logsMeta.singboxVersion) }})
                  </span>
                </span>
              </template>
            </p>
          </div>
          <div class="flex items-center gap-2 shrink-0">
            <button
              type="button"
              class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
              @click="copyWorkerLogs"
            >
              复制日志
            </button>
            <button
              type="button"
              class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50"
              :disabled="logsLoading"
              @click="refreshWorkerLogs()"
            >
              <RefreshCw class="h-3 w-3" :class="logsLoading ? 'animate-spin' : ''" />
              刷新
            </button>
          </div>
        </div>
      </DialogHeader>
      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
        <div class="space-y-2.5 text-xs">
          <div v-if="logsMeta.lastError" class="callout-danger font-mono break-words">
            最近异常: {{ logsMeta.lastError }}
          </div>
          <div
            v-if="logsMeta.lastCommandResult"
            :class="logsMeta.lastCommandResult.ok ? 'callout-success font-mono' : 'callout-danger font-mono'"
          >
            最近远控结果 [{{ logsMeta.lastCommandResult.action }}]: {{ logsMeta.lastCommandResult.message || (logsMeta.lastCommandResult.ok ? '成功' : '失败') }}
          </div>
          <pre
            class="max-h-[60vh] overflow-auto rounded-md modal-inset-surface text-fg p-3.5 font-mono text-xs leading-relaxed whitespace-pre"
          >{{ (logsLoading || !logsLoaded) && logsLines.length === 0 ? '正在拉取最新日志...' : logsLines.length > 0 ? logsLines.join('\n') : '暂无内核输出日志（若开启了 --dry-run 则不会启动子进程）' }}</pre>
        </div>
      </div>
      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:logsShow', false)">关闭</Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>

  <!-- Upgrade Core Modal -->
  <Dialog :open="upgradeShow" @update:open="(val) => emit('update:upgradeShow', val)">
    <DialogContent :aria-describedby="undefined" size="md">
      <DialogHeader>
        <DialogTitle>
          升级维护 · {{ upgradeWorker?.name }}
        </DialogTitle>
        <p class="text-xs text-fg-muted mt-0.5">
          拉取官方 Release 并按当前主机架构校验替换（支持内核、Worker 与分流规则库）
        </p>
      </DialogHeader>
      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
        <div class="space-y-3 text-xs">
          <div class="space-y-1">
            <span class="block text-fg-muted">选择目标组件</span>
            <Select
              :model-value="upgradeTarget"
              @update:model-value="(val) => { upgradeTarget = String(val) as typeof upgradeTarget; }"
            >
              <SelectTrigger size="sm">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem v-for="opt in UPGRADE_CORE_OPTIONS" :key="opt.value" :value="opt.value">
                  {{ opt.label }}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div class="modal-section-card rounded-md px-3.5 py-2.5 flex items-center justify-between gap-4">
            <div class="min-w-0">
              <p class="font-medium text-fg">经 Master 缓存中转下载</p>
              <p class="text-[11px] text-fg-muted mt-0.5">
                推荐国内机器开启；由 Master 代理缓存后带鉴权下发
              </p>
            </div>
            <Switch v-model="useMasterProxy" aria-label="经 Master 缓存中转下载" />
          </div>
          <label v-if="!useMasterProxy" class="block space-y-1">
            <span class="text-fg-muted">可选 GitHub 下载代理前缀（未使用 Master 中转时生效）</span>
            <input
              v-model="upgradeProxyPrefix"
              type="text"
              placeholder="如 https://gh-proxy.com/"
              class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
            />
          </label>
        </div>
      </div>
      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:upgradeShow', false)">
          {{ t('actions.cancel') }}
        </Button>
        <Button :disabled="commandBusy" type="button" variant="primary" @click="submitUpgrade">
          <Loader2 v-if="commandBusy" class="h-3.5 w-3.5 animate-spin shrink-0" />
          <span>下发升级</span>
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>

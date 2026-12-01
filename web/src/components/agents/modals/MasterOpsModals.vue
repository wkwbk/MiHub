<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { Loader2 } from '@lucide/vue';
import { request } from '@/lib/http.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import type { AgentConfig, ConfigPreviewData, HealthInfo, PendingImportSummary, WorkerInfo } from '../types.js';

const props = defineProps<{
  configShow: boolean;
  endpoint: string;
  token: string;
  hasToken: boolean;
  health: HealthInfo | null;
  previewShow: boolean;
  previewWorker: WorkerInfo | null;
}>();

const emit = defineEmits<{
  'update:configShow': [value: boolean];
  'update:endpoint': [value: string];
  'update:token': [value: string];
  'update:hasToken': [value: boolean];
  'update:health': [value: HealthInfo | null];
  'update:previewShow': [value: boolean];
  refresh: [];
  flash: [message: string, isError?: boolean];
}>();

const endpointModel = computed({
  get: () => props.endpoint,
  set: (v: string) => emit('update:endpoint', v),
});

const tokenModel = computed({
  get: () => props.token,
  set: (v: string) => emit('update:token', v),
});

const savingConfig = ref(false);
const testingHealth = ref(false);

const configPreviewLoading = ref(false);
const configPreviewTab = ref<'xray' | 'singbox'>('xray');
const configPreviewData = ref<ConfigPreviewData | null>(null);

const exportingState = ref(false);
const importingState = ref(false);
const importConfirmModalOpen = ref(false);
const stateFileInputRef = ref<HTMLInputElement | null>(null);
const pendingImportPayload = ref<Record<string, unknown> | null>(null);
const pendingImportSummary = ref<PendingImportSummary | null>(null);

async function saveConfig() {
  savingConfig.value = true;
  try {
    const res = await request<{ success: boolean; config: AgentConfig }>('/api/agent/config', {
      method: 'POST',
      body: JSON.stringify({
        enabled: true,
        endpoint: props.endpoint.trim(),
        token: props.token.trim(),
      }),
    });
    emit('update:hasToken', res.config.hasToken);
    emit('update:token', '');
    emit('update:configShow', false);
    emit('flash', 'Master Agent 配置已保存');
    emit('refresh');
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    savingConfig.value = false;
  }
}

async function testHealth() {
  testingHealth.value = true;
  try {
    const res = await request<HealthInfo>('/api/agent/health', {
      method: 'POST',
      body: JSON.stringify({
        endpoint: props.endpoint.trim(),
        token: props.token.trim(),
      }),
    });
    emit('update:health', res);
    if (res.success) {
      emit('flash', `连接成功：Master Agent v${res.version || ''}（在线主机 ${res.workersOnline ?? 0}/${res.workersTotal ?? 0}）`);
    } else {
      emit('flash', res.error || '健康检查失败', true);
    }
  } catch (err) {
    emit('update:health', null);
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    testingHealth.value = false;
  }
}

async function fetchConfigPreview() {
  const target = props.previewWorker;
  if (!target) return;
  configPreviewLoading.value = true;
  try {
    const res = await request<{
      success: boolean;
      workerName?: string;
      configVersion?: number;
      xrayConfig?: string;
      singboxConfig?: string;
      error?: string;
    }>(`/api/agent/workers/${encodeURIComponent(target.id)}/config-preview`);
    if (res.success) {
      configPreviewData.value = {
        workerName: res.workerName || target.name,
        configVersion: res.configVersion ?? target.configVersion,
        xrayConfig: res.xrayConfig || '',
        singboxConfig: res.singboxConfig || '',
      };
    } else {
      emit('flash', res.error || '获取配置预览失败', true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    configPreviewLoading.value = false;
  }
}

watch(
  () => [props.previewShow, props.previewWorker?.id] as const,
  ([open, workerId]) => {
    if (open && workerId) {
      configPreviewTab.value = 'xray';
      void fetchConfigPreview();
    }
  },
);

async function copyPreviewConfig() {
  if (!configPreviewData.value) return;
  const text =
    configPreviewTab.value === 'xray'
      ? configPreviewData.value.xrayConfig
      : configPreviewData.value.singboxConfig;
  if (!text) return;
  const ok = await copyTextToClipboard(text);
  emit('flash', ok ? '配置 JSON 已复制到剪贴板' : '复制配置失败', !ok);
}

async function exportMasterState() {
  exportingState.value = true;
  try {
    const res = await request<Record<string, unknown>>('/api/agent/state/export');
    const jsonText = JSON.stringify(res, null, 2);
    const now = new Date();
    const pad = (n: number) => String(n).padStart(2, '0');
    const stamp = `${now.getFullYear()}${pad(now.getMonth() + 1)}${pad(now.getDate())}-${pad(now.getHours())}${pad(now.getMinutes())}${pad(now.getSeconds())}`;
    const blob = new Blob([jsonText], { type: 'application/json;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const link = document.createElement('a');
    link.href = url;
    link.download = `master-state-${stamp}.json`;
    document.body.appendChild(link);
    link.click();
    document.body.removeChild(link);
    URL.revokeObjectURL(url);
    emit('flash', '已导出 Master Agent 状态备份文件');
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    exportingState.value = false;
  }
}

function triggerImport() {
  stateFileInputRef.value?.click();
}

async function handleImportStateFile(event: Event) {
  const input = event.target as HTMLInputElement | null;
  const file = input?.files?.[0];
  if (!file) return;
  try {
    const parsed = JSON.parse(await file.text()) as Record<string, unknown>;
    const candidate =
      parsed && typeof parsed === 'object' && parsed.state && typeof parsed.state === 'object'
        ? (parsed.state as Record<string, unknown>)
        : parsed;
    const workersMap = candidate?.workers;
    const inboundsMap = candidate?.inbounds;
    if (
      (!workersMap || typeof workersMap !== 'object' || Array.isArray(workersMap)) &&
      (!inboundsMap || typeof inboundsMap !== 'object' || Array.isArray(inboundsMap))
    ) {
      emit('flash', '备份文件格式无效：缺少 workers / inbounds 状态字段', true);
      if (input) input.value = '';
      return;
    }
    pendingImportPayload.value = parsed;
    pendingImportSummary.value = {
      filename: file.name,
      workersCount: workersMap && typeof workersMap === 'object' ? Object.keys(workersMap).length : 0,
      inboundsCount: inboundsMap && typeof inboundsMap === 'object' ? Object.keys(inboundsMap).length : 0,
      exportedAt: typeof parsed.exportedAt === 'string' ? parsed.exportedAt : undefined,
    };
    importConfirmModalOpen.value = true;
  } catch (err) {
    emit('flash', `解析备份 JSON 失败: ${err instanceof Error ? err.message : String(err)}`, true);
    if (input) input.value = '';
  }
}

async function confirmImportMasterState() {
  if (!pendingImportPayload.value) return;
  importingState.value = true;
  try {
    const res = await request<{ success: boolean; workersCount?: number; inboundsCount?: number; error?: string }>(
      '/api/agent/state/import',
      { method: 'POST', body: JSON.stringify(pendingImportPayload.value) },
    );
    if (res.success) {
      importConfirmModalOpen.value = false;
      pendingImportPayload.value = null;
      pendingImportSummary.value = null;
      if (stateFileInputRef.value) stateFileInputRef.value.value = '';
      emit('flash', `已恢复备份状态（主机 ${res.workersCount ?? 0} 台 / 入站 ${res.inboundsCount ?? 0} 条）`);
      emit('refresh');
    } else {
      emit('flash', res.error || '导入恢复失败', true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    importingState.value = false;
  }
}

defineExpose({
  exportMasterState,
  triggerImport,
  exportingState,
  importingState,
  importConfirmModalOpen,
});
</script>

<template>
  <input
    ref="stateFileInputRef"
    type="file"
    accept="application/json,.json"
    class="hidden"
    @change="handleImportStateFile"
  />

  <!-- Master Agent Connection Config Modal -->
  <Dialog :open="configShow" @update:open="(val) => emit('update:configShow', val)">
    <DialogContent :aria-describedby="undefined" size="md">
      <DialogHeader>
        <DialogTitle>Master Agent 连接设置</DialogTitle>
        <p class="text-xs text-fg-muted mt-0.5">配置控制面 Endpoint 与 Bearer Token（保存在 MiHub 服务端设置中）</p>
      </DialogHeader>
      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
        <div class="space-y-3 text-xs">
          <label class="block space-y-1">
            <span class="text-fg-muted">Master Agent 地址</span>
            <input
              v-model="endpointModel"
              type="text"
              placeholder="如 http://127.0.0.1:18080 或 Tunnel 域名"
              class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
            />
          </label>
          <label class="block space-y-1">
            <span class="text-fg-muted">Master Token</span>
            <input
              v-model="tokenModel"
              type="password"
              :placeholder="hasToken ? '已保存 Token（留空保持不变）' : 'Master Token（如 dev-master-token）'"
              class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
            />
          </label>
          <div class="flex items-center justify-between gap-2 pt-1">
            <span v-if="health?.success" class="badge-success">
              已连通 v{{ health.version }} · {{ health.workersOnline ?? 0 }}/{{ health.workersTotal ?? 0 }} 在线
            </span>
            <span v-else class="text-fg-muted">可先点击「测试连接」验证连通性</span>
            <button
              type="button"
              class="inline-flex h-8 px-3 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50"
              :disabled="testingHealth"
              @click="testHealth"
            >
              {{ testingHealth ? '测试中...' : '测试连接' }}
            </button>
          </div>
        </div>
      </div>
      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:configShow', false)">关闭</Button>
        <Button
          :disabled="savingConfig"
          type="button"
          variant="primary"
          @click="async () => { await saveConfig(); emit('update:configShow', false); }"
        >
          <Loader2 v-if="savingConfig" class="h-3.5 w-3.5 animate-spin shrink-0" />
          <span>保存并连接</span>
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>

  <!-- Raw Config JSON Preview Modal (Xray + sing-box) -->
  <Dialog :open="previewShow" @update:open="(val) => emit('update:previewShow', val)">
    <DialogContent :aria-describedby="undefined" size="4xl">
      <DialogHeader>
        <div class="flex flex-wrap items-center justify-between gap-3">
          <div>
            <DialogTitle>
              生成配置 JSON 预览 · {{ configPreviewData?.workerName || previewWorker?.name }}
            </DialogTitle>
            <p class="text-xs text-fg-muted mt-0.5 font-mono">
              当前目标配置版本 v{{ configPreviewData?.configVersion ?? previewWorker?.configVersion ?? 0 }}
            </p>
          </div>
          <div class="flex items-center gap-2">
            <Tabs :model-value="configPreviewTab" @update:model-value="(val) => { configPreviewTab = val as 'xray' | 'singbox'; }">
              <TabsList variant="modal">
                <TabsTrigger class="px-2.5" value="xray" variant="modal">Xray Config</TabsTrigger>
                <TabsTrigger class="px-2.5" value="singbox" variant="modal">sing-box Config</TabsTrigger>
              </TabsList>
            </Tabs>
            <button
              type="button"
              class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
              @click="copyPreviewConfig"
            >
              复制 JSON
            </button>
          </div>
        </div>
      </DialogHeader>
      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
        <pre
          class="max-h-[60vh] overflow-auto rounded-md modal-inset-surface text-fg p-3.5 font-mono text-xs leading-relaxed whitespace-pre"
        >{{
          configPreviewLoading
            ? '正在渲染最新配置 JSON...'
            : configPreviewTab === 'xray'
              ? configPreviewData?.xrayConfig || '// 无 Xray 配置内容'
              : configPreviewData?.singboxConfig || '// 当前主机暂无启用的 Hysteria2 / TUIC v5 入站，sing-box 保持按需待命'
        }}</pre>
      </div>
      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:previewShow', false)">关闭</Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>

  <!-- Import Master State Confirmation Modal -->
  <Dialog v-model:open="importConfirmModalOpen">
    <DialogContent :aria-describedby="undefined" size="md">
      <DialogHeader>
        <DialogTitle>导入恢复 Master 状态备份</DialogTitle>
      </DialogHeader>
      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
        <div class="space-y-3 text-xs">
          <div class="modal-section-card rounded-md p-3.5 space-y-1.5 font-mono">
            <div class="text-fg">文件名: {{ pendingImportSummary?.filename }}</div>
            <div class="text-fg-muted">
              包含主机: {{ pendingImportSummary?.workersCount ?? 0 }} 台 · 入站配置: {{ pendingImportSummary?.inboundsCount ?? 0 }} 条
            </div>
            <div v-if="pendingImportSummary?.exportedAt" class="text-fg-muted">
              导出时间: {{ pendingImportSummary.exportedAt }}
            </div>
          </div>
          <div class="callout-danger">
            警告：确认导入将整体覆盖当前 Master Agent 中的主机、入站、出站与路由配置，并在下次心跳推送新配置版本给所有在线主机。
          </div>
        </div>
      </div>
      <DialogFooter>
        <Button type="button" variant="secondary" @click="importConfirmModalOpen = false">取消</Button>
        <Button
          :disabled="importingState"
          type="button"
          variant="danger"
          @click="async () => { await confirmImportMasterState(); importConfirmModalOpen = false; }"
        >
          <Loader2 v-if="importingState" class="h-3.5 w-3.5 animate-spin shrink-0" />
          <span>确认覆盖并恢复</span>
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>

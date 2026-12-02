<script setup lang="ts">
import { ref, watch } from 'vue';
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
import type { ConfigPreviewData, WorkerInfo } from '../types.js';

const props = defineProps<{
  previewShow: boolean;
  previewWorker: WorkerInfo | null;
}>();

const emit = defineEmits<{
  'update:previewShow': [value: boolean];
  flash: [message: string, isError?: boolean];
}>();

const configPreviewLoading = ref(false);
const configPreviewTab = ref<'xray' | 'singbox'>('xray');
const configPreviewData = ref<ConfigPreviewData | null>(null);
let previewSeq = 0;

async function fetchConfigPreview(seq?: number) {
  const target = props.previewWorker;
  if (!target) return;
  const activeSeq = typeof seq === 'number' ? seq : ++previewSeq;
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
    if (activeSeq !== previewSeq) return;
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
    if (activeSeq === previewSeq) {
      emit('flash', err instanceof Error ? err.message : String(err), true);
    }
  } finally {
    if (activeSeq === previewSeq) {
      configPreviewLoading.value = false;
    }
  }
}

watch(
  () => [props.previewShow, props.previewWorker?.id] as const,
  ([open, workerId]) => {
    if (open && workerId) {
      configPreviewData.value = null;
      configPreviewTab.value = 'xray';
      configPreviewLoading.value = true;
      void fetchConfigPreview(++previewSeq);
    } else {
      previewSeq += 1;
      configPreviewLoading.value = false;
      configPreviewData.value = null;
    }
  },
  { immediate: true },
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
</script>

<template>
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
          <div class="flex flex-wrap items-center gap-2 max-w-full">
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
</template>

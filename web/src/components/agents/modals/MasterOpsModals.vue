<script lang="ts" setup>
import { computed, ref, watch } from 'vue';
import { Copy, X } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { fetchAgentWorkerConfigPreview } from '@/lib/agent-api.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import {
  Dialog,
  DialogBody,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import { formatShortConfigHash } from '../constants.js';
import type { ConfigPreviewData, WorkerInfo } from '../types.js';

const props = defineProps<{
  previewShow: boolean;
  previewWorker: WorkerInfo | null;
}>();

const emit = defineEmits<{
  'update:previewShow': [value: boolean];
  flash: [message: string, isError?: boolean];
}>();

const { t } = useI18n();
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
    const res = await fetchAgentWorkerConfigPreview<{
      success: boolean;
      workerName?: string;
      configHash?: string;
      xrayConfig?: string;
      singboxConfig?: string;
      error?: string;
    }>(target.id);
    if (activeSeq !== previewSeq) return;
    if (res.success) {
      configPreviewData.value = {
        workerName: res.workerName || target.name,
        configHash: res.configHash ?? target.configHash ?? '',
        xrayConfig: res.xrayConfig || '',
        singboxConfig: res.singboxConfig || '',
      };
    } else {
      emit('flash', res.error || t('agents.modals.masterOps.fetchFailed'), true);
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

const currentPreviewConfig = computed(() => {
  if (!configPreviewData.value) return '';
  return configPreviewTab.value === 'xray' ? configPreviewData.value.xrayConfig : configPreviewData.value.singboxConfig;
});

const canCopyPreview = computed(() => !configPreviewLoading.value && Boolean(currentPreviewConfig.value));

async function copyPreviewConfig() {
  const text = currentPreviewConfig.value;
  if (!text) return;
  const ok = await copyTextToClipboard(text);
  emit('flash', ok ? t('agents.modals.masterOps.copied') : t('agents.modals.masterOps.copyFailed'), !ok);
}
</script>

<template>
  <!-- Raw Config JSON Preview Modal (Xray + sing-box) -->
  <Dialog :open="previewShow" @update:open="(val) => emit('update:previewShow', val)">
    <DialogContent :aria-describedby="undefined" size="4xl">
      <DialogHeader>
        <div class="flex items-start justify-between gap-3">
          <div class="min-w-0">
            <DialogTitle class="truncate">
              {{
                t('agents.modals.masterOps.title', { name: configPreviewData?.workerName || previewWorker?.name || '' })
              }}
            </DialogTitle>
            <p class="text-xs text-fg-muted mt-0.5 font-mono">
              {{
                t('agents.modals.masterOps.targetHash', {
                  hash: formatShortConfigHash(configPreviewData?.configHash || previewWorker?.configHash) || '-',
                })
              }}
            </p>
          </div>
          <button
            :aria-label="t('agents.modals.masterOps.close')"
            class="flex h-8 w-8 shrink-0 items-center justify-center rounded-md border border-transparent text-fg-muted transition-colors hover:border-line hover:bg-hover hover:text-fg"
            type="button"
            @click="emit('update:previewShow', false)"
          >
            <X class="h-4 w-4" />
          </button>
        </div>
      </DialogHeader>
      <div class="shrink-0 px-0 pb-1.5 pt-0">
        <Tabs
          :model-value="configPreviewTab"
          @update:model-value="
            (val) => {
              configPreviewTab = val as 'xray' | 'singbox';
            }
          "
        >
          <TabsList class="flex w-full" variant="modal">
            <TabsTrigger class="px-2.5" value="xray" variant="modal">Xray Config</TabsTrigger>
            <TabsTrigger class="px-2.5" value="singbox" variant="modal">sing-box Config</TabsTrigger>
          </TabsList>
        </Tabs>
      </div>
      <DialogBody class="p-0 sm:p-0" horizontal viewport-class="max-h-[60vh]">
        <pre class="p-4 sm:p-5 font-mono text-xs leading-relaxed whitespace-pre text-fg">{{
          configPreviewLoading
            ? t('agents.modals.masterOps.rendering')
            : configPreviewTab === 'xray'
              ? configPreviewData?.xrayConfig || t('agents.modals.masterOps.noXrayConfig')
              : configPreviewData?.singboxConfig || t('agents.modals.masterOps.noSingboxConfig')
        }}</pre>
      </DialogBody>
      <DialogFooter>
        <Button :disabled="!canCopyPreview" type="button" variant="default" @click="copyPreviewConfig">
          <Copy class="h-4 w-4 shrink-0" />
          <span>{{ t('agents.modals.masterOps.copyJson') }}</span>
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>

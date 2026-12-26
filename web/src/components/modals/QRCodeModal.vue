<script lang="ts" setup>
import { useI18n } from '@/i18n/index.js';
import { nextTick, ref, watch } from 'vue';
import { Download } from '@lucide/vue';
import {
  Dialog,
  DialogBody,
  DialogCloseButton,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { ScrollArea } from '@/components/ui/scroll-area/index.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { downloadDataUrlFile } from '@/utils/import-file.js';
import { renderQrCodeToCanvas, sanitizeQrFilename } from '@/utils/qrcode.js';

const { t } = useI18n();

const { showToast } = useToastStore();

const props = withDefaults(
  defineProps<{
    show?: boolean;
    url: string;
    title?: string;
    subscription?: boolean;
  }>(),
  {
    show: false,
    // 默认值不能用 t()：defineProps 的对象字面量会被提升到模块级，
    // 此时 setup 作用域的 t 尚不存在。改由模板兜底。
    title: '',
    subscription: false,
  },
);

const emit = defineEmits<{
  'update:show': [value: boolean];
}>();

const canvasRef = ref<HTMLCanvasElement | null>(null);
let renderSeq = 0;

const generateQRCode = async () => {
  if (!props.url || !canvasRef.value) return;
  const seq = ++renderSeq;
  try {
    const rendered = await renderQrCodeToCanvas(canvasRef.value, props.url);
    if (!rendered || seq !== renderSeq) return;
  } catch (err) {
    if (seq !== renderSeq) return;
    // 生成失败时画布是空白的，必须告知用户，否则只会看到一个空框
    console.error('QR Code generation failed', err);
    showToast(t('qr.generateFailed'), 'error');
  }
};

watch(
  [() => props.show, () => props.url, canvasRef],
  async ([newShow, newUrl, canvas]) => {
    if (newShow && newUrl && canvas) {
      await nextTick();
      generateQRCode();
    }
  },
  { immediate: true },
);

const downloadQRCode = () => {
  if (!canvasRef.value) return;
  const baseName = sanitizeQrFilename(props.title || 'qrcode');
  downloadDataUrlFile(canvasRef.value.toDataURL('image/png'), `${baseName}.png`);
};
</script>

<template>
  <Dialog :open="show" @update:open="emit('update:show', $event)">
    <DialogContent :aria-describedby="undefined" size="sm">
      <DialogHeader>
        <div class="flex items-center justify-between gap-3">
          <DialogTitle class="truncate">
            {{ title || t('qr.title') }}
          </DialogTitle>
          <DialogCloseButton @click="emit('update:show', false)" />
        </div>
      </DialogHeader>
      <DialogBody>
        <div class="flex flex-col items-center gap-5 py-4">
          <div class="bg-white p-3 rounded-md border border-line shadow-none">
            <canvas ref="canvasRef" class="w-64 h-64 rounded-sm"></canvas>
          </div>

          <ScrollArea class="max-h-24 w-full">
            <p class="px-2 text-xs font-mono text-center text-fg-subtle break-all">
              {{ subscription ? t('qr.privateLinkHint') : url }}
            </p>
          </ScrollArea>
        </div>
      </DialogBody>
      <DialogFooter>
        <Button class="w-full sm:w-auto" type="button" variant="default" @click="downloadQRCode">
          <Download class="h-4 w-4 shrink-0" />
          <span>{{ t('qr.saveImage') }}</span>
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>

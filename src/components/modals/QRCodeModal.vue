<script setup lang="ts">
import { useI18n } from '@/i18n/index.js';
import { computed, nextTick, ref, watch } from 'vue';
import { Download } from '@lucide/vue';
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { shadowrocketQrPayload } from '@/core/domain/shadowrocket-links.js';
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
const importMode = ref('universal');
let renderSeq = 0;

const importModeOptions = computed(() => [
  { value: 'universal', label: t('qr.universal') },
  { value: 'shadowrocket-config', label: t('copyLink.shadowrocketConfig') },
  { value: 'shadowrocket-nodes', label: t('copyLink.shadowrocketNodes') },
]);

const payload = computed(() =>
  props.subscription ? shadowrocketQrPayload(props.url, importMode.value, props.title) : props.url,
);

const importHint = computed(() =>
  importMode.value === 'shadowrocket-config'
    ? t('qr.shadowrocketConfigHint')
    : importMode.value === 'shadowrocket-nodes'
      ? t('qr.shadowrocketNodesHint')
      : t('qr.universalHint'),
);

const generateQRCode = async () => {
  if (!props.url || !canvasRef.value) return;
  const seq = ++renderSeq;
  try {
    const rendered = await renderQrCodeToCanvas(canvasRef.value, payload.value);
    if (!rendered || seq !== renderSeq) return;
  } catch (err) {
    if (seq !== renderSeq) return;
    // 生成失败时画布是空白的，必须告知用户，否则只会看到一个空框
    console.error('QR Code generation failed', err);
    showToast(t('qr.generateFailed'), 'error');
  }
};

watch(
  () => [props.show, props.url, importMode.value],
  async ([newShow, newUrl]) => {
    if (newShow && newUrl) {
      await nextTick();
      generateQRCode();
    }
  },
  { immediate: true },
);

watch(
  () => [props.show, props.url],
  () => {
    importMode.value = 'universal';
  },
);

const downloadQRCode = () => {
  if (!canvasRef.value) return;
  const baseName = sanitizeQrFilename(props.title || 'qrcode');
  downloadDataUrlFile(
    canvasRef.value.toDataURL('image/png'),
    `${baseName}${props.subscription ? `-${importMode.value}` : ''}.png`,
  );
};
</script>

<template>
  <Dialog :open="show" @update:open="emit('update:show', $event)">
    <DialogContent :aria-describedby="undefined" size="sm">
      <DialogHeader>
        <DialogTitle class="truncate">
          {{ title || t('qr.title') }}
        </DialogTitle>
      </DialogHeader>
      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
        <div class="flex flex-col items-center gap-5 py-4">
          <div v-if="subscription" class="w-full space-y-1.5">
            <label class="block text-xs font-medium text-fg-muted" for="qr-import-mode">
              {{ t('qr.importMode') }}
            </label>
            <Select v-model="importMode">
              <SelectTrigger id="qr-import-mode" :aria-label="t('qr.importMode')" size="sm">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem v-for="opt in importModeOptions" :key="opt.value" :value="opt.value">
                  {{ opt.label }}
                </SelectItem>
              </SelectContent>
            </Select>
            <p class="text-xs text-fg-subtle leading-relaxed">{{ importHint }}</p>
          </div>

          <div class="bg-white p-3 rounded-md border border-line shadow-none">
            <canvas ref="canvasRef" class="w-64 h-64 rounded-sm"></canvas>
          </div>

          <p class="max-h-24 overflow-y-auto text-xs font-mono text-center text-fg-subtle max-w-xs break-all">
            {{ subscription ? t('qr.privateLinkHint') : url }}
          </p>

          <button
            class="flex items-center gap-2 px-5 py-2 bg-accent hover:opacity-90 text-accent-fg rounded-md text-xs font-medium transition-colors shadow-none"
            type="button"
            @click="downloadQRCode"
          >
            <Download class="h-4 w-4" />
            {{ t('qr.saveImage') }}
          </button>
        </div>
      </div>
      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)">
          {{ t('common.close') }}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>

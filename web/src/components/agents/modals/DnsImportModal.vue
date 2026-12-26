<script lang="ts" setup>
import { ref, watch } from 'vue';
import { FileUp, Loader2, Upload } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { importAgentCloudflareDns } from '@/lib/agent-api.js';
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
import { Switch } from '@/components/ui/switch/index.js';
import { Textarea } from '@/components/ui/textarea/index.js';
import { pickLocalFile } from '@/utils/import-file.js';
import type { DnsZone } from '../types.js';

const MAX_IMPORT_BYTES = 10 * 1024 * 1024;

const props = withDefaults(
  defineProps<{
    show: boolean;
    zone: DnsZone | null;
    providerId?: string;
  }>(),
  {
    providerId: '',
  },
);

const emit = defineEmits<{
  'update:show': [value: boolean];
  imported: [];
  flash: [message: string, isError?: boolean];
}>();

const { t } = useI18n();

const filename = ref('');
const content = ref('');
const proxied = ref(false);
const importing = ref(false);

watch(
  () => props.show,
  (open) => {
    if (!open) return;
    filename.value = '';
    content.value = '';
    proxied.value = false;
  },
  { immediate: true },
);

async function openFilePicker() {
  const [file] = await pickLocalFile({ accept: '.txt,.zone,.bind,text/plain', multiple: false });
  if (!file) return;
  if (file.size > MAX_IMPORT_BYTES) {
    emit('flash', t('agents.modals.cloudflare.importDnsFileTooLarge'), true);
    return;
  }
  try {
    content.value = await file.text();
    filename.value = file.name;
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : t('agents.modals.cloudflare.importDnsFailed'), true);
  }
}

async function handleSubmit() {
  if (!props.zone?.id || importing.value) return;
  if (!content.value.trim()) {
    emit('flash', t('agents.modals.cloudflare.importDnsEmptyError'), true);
    return;
  }

  importing.value = true;
  try {
    const res = await importAgentCloudflareDns<{
      success?: boolean;
      recsAdded?: number;
      totalRecordsParsed?: number;
      error?: string;
    }>(
      props.zone.id,
      {
        content: content.value,
        filename: filename.value || undefined,
        proxied: proxied.value,
      },
      props.providerId || undefined,
    );
    if (res && res.success === false) {
      emit('flash', res.error || t('agents.modals.cloudflare.importDnsFailed'), true);
      return;
    }
    emit(
      'flash',
      t('agents.modals.cloudflare.importDnsSuccess', {
        parsed: res.totalRecordsParsed ?? 0,
        added: res.recsAdded ?? 0,
      }),
    );
    emit('update:show', false);
    emit('imported');
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : t('agents.modals.cloudflare.importDnsFailed'), true);
  } finally {
    importing.value = false;
  }
}
</script>

<template>
  <Dialog :open="show" @update:open="(val) => emit('update:show', val)">
    <DialogContent :aria-describedby="undefined" data-testid="dns-import-modal" size="lg">
      <DialogHeader>
        <div class="flex items-center justify-between gap-3">
          <div class="flex items-center gap-2 min-w-0">
            <Upload class="h-4 w-4 text-fg shrink-0" />
            <DialogTitle class="truncate">
              {{ t('agents.modals.cloudflare.importDnsModalTitle') }}
            </DialogTitle>
          </div>
          <DialogCloseButton @click="emit('update:show', false)" />
        </div>
      </DialogHeader>

      <DialogBody>
        <div class="space-y-3.5 text-xs">
          <div
            v-if="zone"
            class="rounded-md border border-line/70 bg-inset/50 px-3 py-2 text-[11px] font-mono text-fg-muted"
          >
            {{ t('agents.modals.cloudflare.importDnsZoneTarget', { zone: zone.name }) }}
          </div>

          <div class="flex flex-wrap items-center gap-2">
            <button
              class="inline-flex h-8 px-3 items-center justify-center gap-1.5 rounded-md border border-line bg-surface text-xs font-medium text-fg hover:border-line-strong hover:bg-hover transition-colors cursor-pointer"
              data-testid="dns-import-file-btn"
              type="button"
              @click="openFilePicker"
            >
              <FileUp class="h-3.5 w-3.5 text-fg-muted" />
              {{ t('agents.modals.cloudflare.importDnsFileBtn') }}
            </button>
            <span v-if="filename" class="font-mono text-[11px] text-fg-muted break-all">
              {{ t('agents.modals.cloudflare.importDnsFileSelected', { name: filename }) }}
            </span>
          </div>

          <label class="flex flex-col gap-1.5">
            <span class="font-medium text-fg">{{ t('agents.modals.cloudflare.importDnsContentLabel') }}</span>
            <Textarea
              v-model="content"
              :placeholder="t('agents.modals.cloudflare.importDnsContentPlaceholder')"
              class="h-40 min-h-28 field-sizing-fixed resize-y text-xs font-mono"
              data-testid="dns-import-textarea"
            />
          </label>

          <label class="inline-flex items-center gap-2.5 cursor-pointer select-none">
            <Switch v-model="proxied" data-testid="dns-import-proxied-switch" />
            <span class="text-xs font-medium text-fg-muted">{{
              t('agents.modals.cloudflare.importDnsProxiedLabel')
            }}</span>
          </label>
        </div>
      </DialogBody>

      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)">
          {{ t('agents.modals.cloudflare.cancel') }}
        </Button>
        <Button :disabled="importing" data-testid="dns-import-submit" type="button" @click="handleSubmit">
          <Loader2 v-if="importing" class="h-3.5 w-3.5 animate-spin mr-1.5" />
          {{
            importing ? t('agents.modals.cloudflare.importingDnsBtn') : t('agents.modals.cloudflare.importDnsSubmitBtn')
          }}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>

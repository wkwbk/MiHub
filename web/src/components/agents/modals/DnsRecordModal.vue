<script lang="ts" setup>
import { computed, reactive, ref, watch } from 'vue';
import { Cloud, Loader2 } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { saveAgentCloudflareDns } from '@/lib/agent-api.js';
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
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import type { DnsRecord, DnsZone } from '../types.js';

const props = withDefaults(
  defineProps<{
    show: boolean;
    zone: DnsZone | null;
    providerId?: string;
    isCloudflareProvider?: boolean;
    editingRecord?: DnsRecord | null;
  }>(),
  {
    providerId: '',
    isCloudflareProvider: true,
    editingRecord: null,
  },
);

const emit = defineEmits<{
  'update:show': [value: boolean];
  saved: [];
  flash: [message: string, isError?: boolean];
}>();

const { t } = useI18n();

const saving = ref(false);

const recordForm = reactive({
  type: 'A' as 'A' | 'AAAA' | 'CNAME' | 'TXT',
  name: '',
  content: '',
  ttl: 1,
  proxied: false,
  comment: '',
});

const dnsTypeOptions = computed(() => [
  { value: 'A', label: 'A (IPv4)' },
  { value: 'AAAA', label: 'AAAA (IPv6)' },
  { value: 'CNAME', label: t('agents.modals.cloudflare.typeCname') },
  { value: 'TXT', label: t('agents.modals.cloudflare.typeTxt') },
]);

const minTtl = computed(() => (props.isCloudflareProvider ? 1 : 600));
const defaultTtl = computed(() => (props.isCloudflareProvider ? 1 : 600));

watch(
  () => [props.show, props.editingRecord, props.isCloudflareProvider] as const,
  ([open, rec]) => {
    if (!open) return;
    if (rec) {
      recordForm.type = (['A', 'AAAA', 'CNAME', 'TXT'].includes(rec.type) ? rec.type : 'A') as
        'A' | 'AAAA' | 'CNAME' | 'TXT';
      recordForm.name = rec.name;
      recordForm.content = rec.content;
      recordForm.ttl = rec.ttl || defaultTtl.value;
      recordForm.proxied = Boolean(rec.proxied);
      recordForm.comment = rec.comment || '';
    } else {
      recordForm.type = 'A';
      recordForm.name = props.zone ? props.zone.name : '';
      recordForm.content = '';
      recordForm.ttl = defaultTtl.value;
      recordForm.proxied = false;
      recordForm.comment = '';
    }
  },
  { immediate: true },
);

async function submitRecord() {
  const zone = props.zone;
  if (!zone) return;
  if (!recordForm.name.trim() || !recordForm.content.trim()) {
    emit('flash', t('agents.modals.cloudflare.recordFieldsRequired'), true);
    return;
  }
  saving.value = true;
  try {
    const cleanComment = recordForm.comment.replace(/[\r\n]+/g, ' ').trim();
    const isEdit = Boolean(props.editingRecord?.id);
    const payload: DnsRecord = {
      type: recordForm.type,
      name: recordForm.name.trim(),
      content: recordForm.content.trim(),
      ttl: Math.max(minTtl.value, Number(recordForm.ttl) || defaultTtl.value),
      ...(props.isCloudflareProvider && recordForm.type !== 'TXT' ? { proxied: recordForm.proxied } : {}),
      ...(props.isCloudflareProvider
        ? isEdit
          ? { comment: cleanComment }
          : cleanComment
            ? { comment: cleanComment }
            : {}
        : {}),
    };
    const res = await saveAgentCloudflareDns<{ success: boolean; error?: string }>(
      zone.id,
      isEdit ? props.editingRecord?.id : null,
      payload,
      props.providerId || undefined,
    );
    if (!res.success) {
      emit('flash', res.error || t('agents.modals.cloudflare.recordSaveFailed'), true);
      return;
    }
    emit('flash', isEdit ? t('agents.modals.cloudflare.recordUpdated') : t('agents.modals.cloudflare.recordCreated'));
    emit('saved');
    emit('update:show', false);
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    saving.value = false;
  }
}
</script>

<template>
  <Dialog :open="show" @update:open="(val) => emit('update:show', val)">
    <DialogContent :aria-describedby="undefined" size="md">
      <DialogHeader>
        <div class="flex items-center justify-between gap-3">
          <div class="flex items-center gap-2 min-w-0">
            <Cloud class="h-4 w-4 text-fg shrink-0" />
            <DialogTitle class="truncate">
              {{
                editingRecord?.id
                  ? t('agents.modals.cloudflare.editRecordTitle')
                  : t('agents.modals.cloudflare.createRecordTitle')
              }}
            </DialogTitle>
          </div>
          <DialogCloseButton @click="emit('update:show', false)" />
        </div>
      </DialogHeader>

      <DialogBody>
        <div class="space-y-3.5 text-xs">
          <div class="grid grid-cols-1 sm:grid-cols-12 gap-2.5">
            <label class="sm:col-span-5 flex flex-col gap-1.5">
              <span class="font-medium text-fg">{{ t('agents.modals.cloudflare.recordTypeLabel') }}</span>
              <Select
                :model-value="recordForm.type"
                @update:model-value="
                  (val) => {
                    recordForm.type = String(val) as typeof recordForm.type;
                  }
                "
              >
                <SelectTrigger size="sm">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem v-for="opt in dnsTypeOptions" :key="opt.value" :value="opt.value">
                    {{ opt.label }}
                  </SelectItem>
                </SelectContent>
              </Select>
            </label>

            <label class="sm:col-span-7 flex flex-col gap-1.5">
              <span class="font-medium text-fg">{{ t('agents.modals.cloudflare.recordTtlLabel') }}</span>
              <input
                v-model.number="recordForm.ttl"
                :min="minTtl"
                :placeholder="
                  isCloudflareProvider
                    ? t('agents.modals.cloudflare.ttlPlaceholder')
                    : t('agents.modals.cloudflare.ttlMin600Placeholder')
                "
                class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                type="number"
              />
            </label>
          </div>

          <label class="flex flex-col gap-1.5">
            <span class="font-medium text-fg">{{ t('agents.modals.cloudflare.recordNameLabel') }}</span>
            <input
              v-model="recordForm.name"
              :placeholder="t('agents.modals.cloudflare.recordNamePlaceholder')"
              class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
              type="text"
            />
          </label>

          <label class="flex flex-col gap-1.5">
            <span class="font-medium text-fg">{{ t('agents.modals.cloudflare.recordContentLabel') }}</span>
            <input
              v-model="recordForm.content"
              :placeholder="t('agents.modals.cloudflare.recordContentPlaceholder')"
              class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
              type="text"
            />
          </label>

          <label v-if="isCloudflareProvider" class="flex flex-col gap-1.5">
            <span class="font-medium text-fg">{{ t('agents.modals.cloudflare.recordCommentLabel') }}</span>
            <input
              v-model="recordForm.comment"
              :placeholder="t('agents.modals.cloudflare.recordCommentPlaceholder')"
              class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
              data-testid="dns-record-comment-input"
              maxlength="500"
              type="text"
            />
          </label>

          <label
            v-if="isCloudflareProvider && recordForm.type !== 'TXT'"
            class="inline-flex items-center gap-2.5 cursor-pointer select-none"
          >
            <Switch v-model="recordForm.proxied" />
            <span class="text-xs font-medium text-fg-muted">{{
              t('agents.modals.cloudflare.enableProxiedLabel')
            }}</span>
          </label>
          <p v-else-if="isCloudflareProvider" class="text-fg-muted">
            {{ t('agents.modals.cloudflare.txtNoProxyHint') }}
          </p>
        </div>
      </DialogBody>

      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)">
          {{ t('agents.modals.cloudflare.cancel') }}
        </Button>
        <Button :disabled="saving" data-testid="dns-modal-submit" type="button" @click="submitRecord">
          <Loader2 v-if="saving" class="h-3.5 w-3.5 animate-spin mr-1.5" />
          {{ saving ? t('agents.modals.cloudflare.savingRecord') : t('agents.modals.cloudflare.saveRecord') }}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>

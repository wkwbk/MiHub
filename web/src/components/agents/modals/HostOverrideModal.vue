<script lang="ts" setup>
import { computed, reactive, ref, watch } from 'vue';
import { Loader2 } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { saveAgentHost } from '@/lib/agent-api.js';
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
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Checkbox } from '@/components/ui/checkbox/index.js';
import { Textarea } from '@/components/ui/textarea/index.js';
import { FINGERPRINT_OPTIONS, HOST_SECURITY_OPTIONS, splitCommaList } from '../constants.js';
import type { HostOverrideSpec, InboundSpec, WorkerInfo } from '../types.js';

const props = defineProps<{
  show: boolean;
  editingHost: HostOverrideSpec | null;
  inbounds: InboundSpec[];
  workers: WorkerInfo[];
}>();

const emit = defineEmits<{
  'update:show': [value: boolean];
  saved: [message: string];
  flash: [message: string, isError?: boolean];
}>();

const { t } = useI18n();
const saving = ref(false);

const form = reactive({
  enabled: true,
  remark: '',
  inboundIds: [] as string[],
  address: '',
  port: 0,
  security: 'same' as 'same' | 'tls' | 'reality' | 'none',
  sni: '',
  host: '',
  path: '',
  alpn: '',
  fingerprint: '',
  allowInsecureMode: 'inherit' as 'inherit' | 'true' | 'false',
  tags: '',
  sortOrder: 0,
});

const INHERIT_FP_VALUE = '__inherit__';

const fingerprintSelectOptions = computed(() => [
  { value: '', label: t('agents.modals.hostOverride.fpInherit') },
  ...FINGERPRINT_OPTIONS,
]);

const allowInsecureOptions = computed(() => [
  { value: 'inherit', label: t('agents.modals.hostOverride.fpInherit') },
  { value: 'false', label: t('agents.modals.hostOverride.allowInsecureFalse') },
  { value: 'true', label: t('agents.modals.hostOverride.allowInsecureTrue') },
]);

const hostSecurityOptions = computed(() =>
  HOST_SECURITY_OPTIONS.map((opt) => ({
    value: opt.value,
    label:
      opt.value === 'same'
        ? t('agents.modals.hostOverride.secSame')
        : opt.value === 'tls'
          ? t('agents.modals.hostOverride.secTls')
          : opt.value === 'reality'
            ? t('agents.modals.hostOverride.secReality')
            : opt.value === 'none'
              ? t('agents.modals.hostOverride.secNone')
              : opt.label,
  })),
);

const assignableInbounds = computed(() => props.inbounds.filter((ib) => !String(ib.tag || '').startsWith('relay-in-')));

function workerName(workerId: string): string {
  return props.workers.find((w) => w.id === workerId)?.name || workerId;
}

function initForm() {
  const h = props.editingHost;
  if (h) {
    form.enabled = h.enabled !== false;
    form.remark = h.remark || '';
    form.inboundIds = [...(h.inboundIds || [])];
    form.address = h.address || '';
    form.port = Number(h.port || 0);
    form.security = (h.security || 'same') as typeof form.security;
    form.sni = h.sni || '';
    form.host = h.host || '';
    form.path = h.path || '';
    form.alpn = (h.alpn || []).join(',');
    form.fingerprint = h.fingerprint || '';
    form.allowInsecureMode = h.allowInsecure === true ? 'true' : h.allowInsecure === false ? 'false' : 'inherit';
    form.tags = (h.tags || []).join(', ');
    form.sortOrder = Number(h.sortOrder || 0);
    return;
  }

  form.enabled = true;
  form.remark = '';
  form.inboundIds = [];
  form.address = '';
  form.port = 0;
  form.security = 'same';
  form.sni = '';
  form.host = '';
  form.path = '';
  form.alpn = '';
  form.fingerprint = '';
  form.allowInsecureMode = 'inherit';
  form.tags = '';
  form.sortOrder = 0;
}

watch(
  () => props.show,
  (open) => {
    if (open) initForm();
  },
  { immediate: true },
);

function toggleInbound(id: string) {
  if (form.inboundIds.includes(id)) {
    form.inboundIds = form.inboundIds.filter((x) => x !== id);
  } else {
    form.inboundIds = [...form.inboundIds, id];
  }
}

async function submitHost() {
  if (!form.address.trim()) {
    emit('flash', t('agents.modals.hostOverride.addressRequired'), true);
    return;
  }
  saving.value = true;
  try {
    const payload: Record<string, unknown> = {
      enabled: form.enabled,
      remark: form.remark.trim(),
      inboundIds: form.inboundIds,
      address: form.address.trim(),
      port: Number(form.port) || 0,
      security: form.security,
      sni: form.sni.trim(),
      host: form.host.trim(),
      path: form.path.trim(),
      alpn: splitCommaList(form.alpn),
      fingerprint: form.fingerprint.trim(),
      tags: splitCommaList(form.tags),
      sortOrder: Number(form.sortOrder) || 0,
    };
    if (form.allowInsecureMode === 'true') payload.allowInsecure = true;
    else if (form.allowInsecureMode === 'false') payload.allowInsecure = false;

    const editId = props.editingHost?.id;
    const res = await saveAgentHost<{ success: boolean; error?: string }>(editId, payload);
    if (res.success) {
      emit('update:show', false);
      emit('saved', editId ? t('agents.modals.hostOverride.updated') : t('agents.modals.hostOverride.created'));
    } else {
      emit('flash', res.error || t('agents.modals.hostOverride.saveFailed'), true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    saving.value = false;
  }
}
</script>

<template>
  <Dialog :open="show" @update:open="(val) => emit('update:show', val)">
    <DialogContent :aria-describedby="undefined" size="2xl">
      <DialogHeader>
        <div class="flex items-start justify-between gap-3">
          <div class="min-w-0">
            <DialogTitle class="truncate">
              {{
                editingHost
                  ? t('agents.modals.hostOverride.editTitle', { remark: editingHost.remark })
                  : t('agents.modals.hostOverride.createTitle')
              }}
            </DialogTitle>
            <p class="text-xs text-fg-muted mt-0.5">
              {{ t('agents.modals.hostOverride.subtitle') }}
            </p>
          </div>
          <DialogCloseButton @click="emit('update:show', false)" />
        </div>
      </DialogHeader>

      <DialogBody flush>
        <div class="bezel-sections text-xs">
          <div class="space-y-4">
            <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">{{ t('agents.modals.hostOverride.enabledStatus') }}</span>
              <label class="inline-flex items-center gap-2.5 cursor-pointer select-none">
                <Switch v-model="form.enabled" class="shrink-0" />
                <span class="text-xs sm:text-sm font-medium text-fg-muted">{{
                  t('agents.modals.hostOverride.enableThis')
                }}</span>
              </label>
            </div>

            <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">{{ t('agents.modals.hostOverride.remark') }}</span>
              <input
                v-model="form.remark"
                :placeholder="t('agents.modals.hostOverride.remarkPlaceholder')"
                class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
                type="text"
              />
            </label>

            <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-start gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right pt-1.5">{{ t('agents.modals.hostOverride.addressList') }}</span>
              <div class="space-y-1">
                <Textarea
                  v-model="form.address"
                  :placeholder="t('agents.modals.hostOverride.addressPlaceholder')"
                  class="text-xs font-mono"
                  rows="3"
                />
                <span class="block text-[11px] text-fg-muted">
                  支持每行填写一个优选域名或 IP，开启自建节点的订阅组会自动使用这里的优选地址生成连接节点。
                </span>
              </div>
            </div>

            <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">{{ t('agents.modals.hostOverride.overridePort') }}</span>
                <input
                  v-model.number="form.port"
                  :placeholder="t('agents.modals.hostOverride.portPlaceholder')"
                  class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
                  max="65535"
                  min="0"
                  type="number"
                />
              </label>
              <label class="grid grid-cols-1 sm:grid-cols-[100px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">{{ t('agents.modals.hostOverride.securityMode') }}</span>
                <Select
                  :model-value="form.security"
                  @update:model-value="
                    (val) => {
                      form.security = String(val) as typeof form.security;
                    }
                  "
                >
                  <SelectTrigger size="sm">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem v-for="opt in hostSecurityOptions" :key="opt.value" :value="opt.value">
                      {{ opt.label }}
                    </SelectItem>
                  </SelectContent>
                </Select>
              </label>
            </div>

            <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">{{ t('agents.modals.hostOverride.sniOverride') }}</span>
                <input
                  v-model="form.sni"
                  :placeholder="t('agents.modals.hostOverride.sniPlaceholder')"
                  class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
                  type="text"
                />
              </label>
              <label class="grid grid-cols-1 sm:grid-cols-[100px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">{{ t('agents.modals.hostOverride.hostHeader') }}</span>
                <input
                  v-model="form.host"
                  class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
                  placeholder="WS/XHTTP Host"
                  type="text"
                />
              </label>
              <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">Path / Service</span>
                <input
                  v-model="form.path"
                  :placeholder="t('agents.modals.hostOverride.pathPlaceholder')"
                  class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
                  type="text"
                />
              </label>
              <label class="grid grid-cols-1 sm:grid-cols-[100px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">{{ t('agents.modals.hostOverride.utlsFingerprint') }}</span>
                <Select
                  :model-value="form.fingerprint || INHERIT_FP_VALUE"
                  @update:model-value="
                    (val) => {
                      form.fingerprint = val === INHERIT_FP_VALUE ? '' : String(val ?? '');
                    }
                  "
                >
                  <SelectTrigger size="sm">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem
                      v-for="opt in fingerprintSelectOptions"
                      :key="opt.value || INHERIT_FP_VALUE"
                      :value="opt.value || INHERIT_FP_VALUE"
                    >
                      {{ opt.label }}
                    </SelectItem>
                  </SelectContent>
                </Select>
              </label>
              <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">{{ t('agents.modals.hostOverride.alpnLabel') }}</span>
                <input
                  v-model="form.alpn"
                  :placeholder="t('agents.modals.hostOverride.alpnPlaceholder')"
                  class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
                  type="text"
                />
              </label>
              <label class="grid grid-cols-1 sm:grid-cols-[100px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">{{ t('agents.modals.hostOverride.certVerify') }}</span>
                <Select
                  :model-value="form.allowInsecureMode"
                  @update:model-value="
                    (val) => {
                      form.allowInsecureMode = String(val) as typeof form.allowInsecureMode;
                    }
                  "
                >
                  <SelectTrigger size="sm">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem v-for="opt in allowInsecureOptions" :key="opt.value" :value="opt.value">
                      {{ opt.label }}
                    </SelectItem>
                  </SelectContent>
                </Select>
              </label>
              <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">{{ t('agents.modals.hostOverride.extraTags') }}</span>
                <input
                  v-model="form.tags"
                  :placeholder="t('agents.modals.hostOverride.extraTagsPlaceholder')"
                  class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
                  type="text"
                />
              </label>
              <label class="grid grid-cols-1 sm:grid-cols-[100px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">{{ t('agents.modals.hostOverride.sortOrder') }}</span>
                <input
                  v-model.number="form.sortOrder"
                  class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg focus:border-line-strong focus:outline-none"
                  type="number"
                />
              </label>
            </div>
          </div>

          <div class="space-y-2">
            <div class="flex flex-wrap items-center justify-between gap-2">
              <span class="text-fg-muted font-medium">
                {{
                  t('agents.modals.hostOverride.bindInbounds', {
                    selected: form.inboundIds.length,
                    total: assignableInbounds.length,
                  })
                }}
              </span>
              <div class="flex items-center gap-1">
                <Button
                  size="xs"
                  type="button"
                  variant="ghost"
                  @click="form.inboundIds = assignableInbounds.map((ib) => ib.id)"
                >
                  {{ t('agents.modals.hostOverride.selectAll') }}
                </Button>
                <Button size="xs" type="button" variant="ghost" @click="form.inboundIds = []">
                  {{ t('agents.modals.hostOverride.clear') }}
                </Button>
              </div>
            </div>
            <ScrollArea class="max-h-44" content-class="grid grid-cols-1 sm:grid-cols-2 gap-2">
              <label
                v-for="ib in assignableInbounds"
                :key="ib.id"
                :class="
                  form.inboundIds.includes(ib.id)
                    ? 'border-line-strong bg-active/60'
                    : 'border-line bg-inset/40 hover:border-line-strong'
                "
                class="flex items-center justify-between gap-2 rounded-md border px-3 py-2 cursor-pointer transition-colors"
              >
                <div class="flex items-center gap-2 min-w-0">
                  <Checkbox :model-value="form.inboundIds.includes(ib.id)" @update:model-value="toggleInbound(ib.id)" />
                  <span class="font-medium text-fg truncate">{{ workerName(ib.workerId) }} · {{ ib.remark }}</span>
                </div>
                <span class="font-mono text-[11px] text-fg-muted uppercase shrink-0">
                  {{ ib.protocol }}:{{ ib.port }}
                </span>
              </label>
            </ScrollArea>
          </div>
        </div>
      </DialogBody>

      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)">
          {{ t('agents.modals.hostOverride.cancel') }}
        </Button>
        <Button :disabled="saving" type="button" variant="default" @click="submitHost">
          <Loader2 v-if="saving" class="h-3.5 w-3.5 animate-spin shrink-0" />
          <span>{{
            saving ? t('agents.modals.hostOverride.saving') : t('agents.modals.hostOverride.saveAndSync')
          }}</span>
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>

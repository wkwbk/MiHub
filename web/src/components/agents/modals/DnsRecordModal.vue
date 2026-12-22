<script lang="ts" setup>
import { computed, reactive, ref, watch } from 'vue';
import { Cloud, Link2, Loader2 } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { saveAgentCloudflareDns, upsertAgentCloudflareDns } from '@/lib/agent-api.js';
import { Dialog, DialogBody, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import { formatPublicHost } from '../constants.js';
import type { DnsRecord, DnsZone, WorkerInfo } from '../types.js';

const props = withDefaults(
  defineProps<{
    show: boolean;
    mode?: 'quick-bind' | 'record';
    zone: DnsZone | null;
    providerId?: string;
    workers: WorkerInfo[];
    hideIp?: boolean;
    isCloudflareProvider?: boolean;
    editingRecord?: DnsRecord | null;
    initialWorkerId?: string;
  }>(),
  {
    mode: 'record',
    providerId: '',
    hideIp: false,
    isCloudflareProvider: true,
    editingRecord: null,
    initialWorkerId: '',
  },
);

const emit = defineEmits<{
  'update:show': [value: boolean];
  saved: [];
  flash: [message: string, isError?: boolean];
}>();

const { t } = useI18n();

const bindWorkerId = ref('');
const bindSubdomain = ref('');
const bindProxied = ref(false);
const bindSyncWorkerHost = ref(true);
const bindEnableDdns = ref(false);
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

function resolveWorkerBindTarget(wk?: WorkerInfo | null): string {
  if (!wk) return '';
  return (wk.reportedPublicIpv4 || wk.reportedPublicIpv6 || wk.reportedPublicHost || wk.publicHost || '').trim();
}

const minTtl = computed(() => (props.isCloudflareProvider ? 1 : 600));
const defaultTtl = computed(() => (props.isCloudflareProvider ? 1 : 600));

const selectedBindWorker = computed(() => props.workers.find((w) => w.id === bindWorkerId.value) || null);
const selectedBindTargetHost = computed(() => resolveWorkerBindTarget(selectedBindWorker.value));
const selectedBindRecordType = computed(() => inferDnsRecordType(selectedBindTargetHost.value));
const isCnameBindTarget = computed(
  () => Boolean(selectedBindTargetHost.value) && selectedBindRecordType.value === 'CNAME',
);

const workerOptions = computed(() =>
  props.workers.map((wk) => {
    const rawHost = resolveWorkerBindTarget(wk);
    return {
      value: wk.id,
      label: `${wk.name} (${formatPublicHost(rawHost, props.hideIp)})`,
    };
  }),
);

function inferDnsRecordType(host: string): 'A' | 'AAAA' | 'CNAME' {
  const trimmed = host.trim();
  if (/^\d{1,3}(\.\d{1,3}){3}$/.test(trimmed)) return 'A';
  if (trimmed.includes(':')) return 'AAAA';
  return 'CNAME';
}

function syncQuickBindFieldsForWorker(workerId: string) {
  const matchedWk = props.workers.find((w) => w.id === workerId);
  const zoneName = props.zone?.name || '';
  const zoneLower = zoneName.toLowerCase();
  const targetLower = resolveWorkerBindTarget(matchedWk).toLowerCase();
  const wkPub = (matchedWk?.ddns?.recordName || matchedWk?.publicHost || '').trim().toLowerCase();
  if (zoneName && wkPub && wkPub !== targetLower) {
    if (wkPub === zoneLower) {
      bindSubdomain.value = '@';
    } else if (wkPub.endsWith(`.${zoneLower}`)) {
      bindSubdomain.value = wkPub.slice(0, wkPub.length - zoneName.length - 1);
    } else {
      bindSubdomain.value = '';
    }
  } else {
    bindSubdomain.value = '';
  }
  const targetHost = resolveWorkerBindTarget(matchedWk);
  const isCname = Boolean(targetHost) && inferDnsRecordType(targetHost) === 'CNAME';
  bindEnableDdns.value = isCname ? false : Boolean(matchedWk?.ddns?.enabled);
}

watch(
  () => [props.show, props.mode, props.editingRecord, props.initialWorkerId, props.isCloudflareProvider] as const,
  ([open, mode, rec, initialWid]) => {
    if (!open) return;
    if (mode === 'quick-bind') {
      const preferred =
        initialWid && props.workers.some((w) => w.id === initialWid) ? initialWid : props.workers[0]?.id || '';
      bindWorkerId.value = preferred;
      bindProxied.value = false;
      bindSyncWorkerHost.value = true;
      syncQuickBindFieldsForWorker(preferred);
      return;
    }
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

watch(bindWorkerId, (wid, prevWid) => {
  if (props.show && props.mode === 'quick-bind' && wid && wid !== prevWid) {
    syncQuickBindFieldsForWorker(wid);
  }
});

async function submitQuickBind() {
  const zone = props.zone;
  const wk = props.workers.find((w) => w.id === bindWorkerId.value);
  if (!zone) {
    emit('flash', t('agents.modals.cloudflare.zoneRequired'), true);
    return;
  }
  const targetHost = resolveWorkerBindTarget(wk);
  if (!wk || !targetHost) {
    emit('flash', t('agents.modals.cloudflare.workerHostMissing'), true);
    return;
  }
  const prefix = bindSubdomain.value.trim().replace(/\.+$/, '');
  const fullName =
    !prefix || prefix === '@' ? zone.name : prefix.endsWith(`.${zone.name}`) ? prefix : `${prefix}.${zone.name}`;
  const recType = inferDnsRecordType(targetHost);

  saving.value = true;
  try {
    const ddnsFlag = recType === 'CNAME' ? (wk.ddns?.enabled ? false : undefined) : bindEnableDdns.value;
    const res = await upsertAgentCloudflareDns<{
      success: boolean;
      action?: string;
      workerUpdated?: boolean;
      error?: string;
    }>(
      zone.id,
      {
        type: recType,
        name: fullName,
        content: targetHost,
        ttl: defaultTtl.value,
        ...(props.isCloudflareProvider ? { proxied: bindProxied.value } : {}),
        workerId: wk.id,
        syncWorkerPublicHost: bindSyncWorkerHost.value,
        ...(ddnsFlag !== undefined ? { enableDdns: ddnsFlag } : {}),
      },
      props.providerId || undefined,
    );
    if (!res.success) {
      emit('flash', res.error || t('agents.modals.cloudflare.bindFailed'), true);
      return;
    }
    if (res.workerUpdated) {
      emit(
        'flash',
        t('agents.modals.cloudflare.bindSuccessWithWorkerSync', {
          name: fullName,
          type: recType,
          worker: wk.name,
        }),
      );
    } else {
      emit('flash', t('agents.modals.cloudflare.bindSuccess', { name: fullName, type: recType, worker: wk.name }));
    }
    emit('saved');
    emit('update:show', false);
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    saving.value = false;
  }
}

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

function handleSubmit() {
  if (props.mode === 'quick-bind') {
    void submitQuickBind();
    return;
  }
  void submitRecord();
}
</script>

<template>
  <Dialog :open="show" @update:open="(val) => emit('update:show', val)">
    <DialogContent :aria-describedby="undefined" size="md">
      <DialogHeader>
        <div class="flex items-center gap-2">
          <Link2 v-if="mode === 'quick-bind'" class="h-4 w-4 text-fg" />
          <Cloud v-else class="h-4 w-4 text-fg" />
          <DialogTitle>
            {{
              mode === 'quick-bind'
                ? t('agents.modals.cloudflare.quickBindModalTitle')
                : editingRecord?.id
                  ? t('agents.modals.cloudflare.editRecordTitle')
                  : t('agents.modals.cloudflare.createRecordTitle')
            }}
          </DialogTitle>
          <SettingHelpTip v-if="mode === 'quick-bind'" :content="t('agents.modals.cloudflare.quickBindHint')" />
        </div>
      </DialogHeader>

      <DialogBody>
        <div v-if="mode === 'quick-bind'" class="space-y-3.5 text-xs">
          <label class="flex flex-col gap-1.5">
            <span class="font-medium text-fg">{{ t('agents.modals.cloudflare.bindWorkerLabel') }}</span>
            <Select
              :model-value="bindWorkerId || undefined"
              @update:model-value="(val) => (bindWorkerId = String(val ?? ''))"
            >
              <SelectTrigger size="sm">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem v-for="opt in workerOptions" :key="opt.value" :value="opt.value">
                  {{ opt.label }}
                </SelectItem>
              </SelectContent>
            </Select>
          </label>

          <label class="flex flex-col gap-1.5">
            <span class="font-medium text-fg">{{ t('agents.modals.cloudflare.bindSubdomainLabel') }}</span>
            <div class="flex items-center gap-1.5">
              <input
                v-model="bindSubdomain"
                :placeholder="t('agents.modals.cloudflare.bindSubdomainPlaceholder')"
                class="flex-1 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                type="text"
              />
              <span v-if="zone" class="text-[11px] font-mono text-fg-muted max-w-[40%] truncate shrink-0">
                .{{ zone.name }}
              </span>
            </div>
          </label>

          <div
            v-if="selectedBindTargetHost"
            class="rounded-md border border-line/70 bg-inset/50 px-3 py-2 text-[11px] font-mono text-fg-muted"
          >
            {{ t('agents.modals.cloudflare.quickBindTargetIpLabel') }}:
            <span class="text-fg font-semibold">{{ formatPublicHost(selectedBindTargetHost, props.hideIp) }}</span>
          </div>

          <div class="space-y-2">
            <div
              v-if="isCloudflareProvider"
              class="flex items-center justify-between gap-2 rounded-md border border-line bg-inset/30 px-3 py-2"
            >
              <span class="text-xs font-medium text-fg-muted">{{
                t('agents.modals.cloudflare.enableProxiedLabel')
              }}</span>
              <Switch v-model="bindProxied" class="shrink-0" />
            </div>
            <div class="flex items-center justify-between gap-2 rounded-md border border-line bg-inset/30 px-3 py-2">
              <span class="text-xs font-medium text-fg-muted">{{
                t('agents.modals.cloudflare.syncWorkerHostLabel')
              }}</span>
              <Switch v-model="bindSyncWorkerHost" class="shrink-0" data-testid="dns-quick-bind-sync-host-switch" />
            </div>
            <div
              :class="isCnameBindTarget ? 'opacity-60' : ''"
              class="flex items-center justify-between gap-2 rounded-md border border-line bg-inset/30 px-3 py-2"
            >
              <div class="flex items-center gap-1.5 min-w-0">
                <span class="text-xs font-medium text-fg-muted truncate">{{
                  t('agents.modals.cloudflare.enableDdnsLabel')
                }}</span>
                <SettingHelpTip :content="t('agents.modals.cloudflare.enableDdnsHint')" />
              </div>
              <Switch
                v-model="bindEnableDdns"
                :disabled="isCnameBindTarget"
                class="shrink-0"
                data-testid="dns-enable-ddns-switch"
              />
            </div>
            <p v-if="isCnameBindTarget" class="text-[11px] text-fg-subtle pl-1" data-testid="dns-ddns-cname-hint">
              {{ t('agents.modals.cloudflare.ddnsCnameUnsupportedHint') }}
            </p>
          </div>
        </div>

        <div v-else class="space-y-3.5 text-xs">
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
        <Button :disabled="saving" data-testid="dns-modal-submit" type="button" @click="handleSubmit">
          <Loader2 v-if="saving" class="h-3.5 w-3.5 animate-spin mr-1.5" />
          {{
            mode === 'quick-bind'
              ? saving
                ? t('agents.modals.cloudflare.binding')
                : t('agents.modals.cloudflare.bindNow')
              : saving
                ? t('agents.modals.cloudflare.savingRecord')
                : t('agents.modals.cloudflare.saveRecord')
          }}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>

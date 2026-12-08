<script lang="ts" setup>
import { computed, reactive, ref, watch } from 'vue';
import { useRouter } from 'vue-router';
import { Cloud, Globe, Loader2, Plus, RefreshCw, Send, ShieldCheck } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import {
  deleteAgentCloudflareDns,
  fetchAgentCerts,
  fetchAgentCloudflareConfig,
  fetchAgentCloudflareDns,
  fetchAgentCloudflareZones,
  issueAgentCert,
  pushAgentCert,
  saveAgentCloudflareDns,
} from '@/lib/agent-api.js';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Checkbox } from '@/components/ui/checkbox/index.js';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import { BLURRED_IP_CLASS, formatPublicHost } from '../constants.js';
import type { CloudflareDnsRecord, CloudflareZone, ManagedCertInfo, WorkerInfo } from '../types.js';
import { buildPanelPath } from '@/utils/panel-path.js';

const props = withDefaults(
  defineProps<{
    show: boolean;
    workers: WorkerInfo[];
    hideIp?: boolean;
    initialTab?: 'dns' | 'certs';
  }>(),
  {
    hideIp: false,
    initialTab: 'dns',
  },
);

const emit = defineEmits<{
  'update:show': [value: boolean];
  'refresh-workers': [];
  flash: [message: string, isError?: boolean];
}>();

const { t } = useI18n();
const router = useRouter();
type ModalTab = 'dns' | 'certs';

const activeTab = ref<ModalTab>('dns');
const hasCfToken = ref(false);
const loadingInitial = ref(false);
const statusLoaded = ref(false);
const certsLoaded = ref(false);
let loadSeq = 0;
let recordsLoadSeq = 0;

const zones = ref<CloudflareZone[]>([]);
const selectedZoneId = ref('');
const loadingZones = ref(false);
const records = ref<CloudflareDnsRecord[]>([]);
const loadingRecords = ref(false);
const busyRecordId = ref('');

// Quick host bind bar
const bindWorkerId = ref('');
const bindSubdomain = ref('');
const bindProxied = ref(false);
const bindingHost = ref(false);

// Manual add / edit DNS record form
const showRecordForm = ref(false);
const editingRecordId = ref('');
const savingRecord = ref(false);
const recordForm = reactive({
  type: 'A' as 'A' | 'AAAA' | 'CNAME' | 'TXT',
  name: '',
  content: '',
  ttl: 1,
  proxied: false,
});

// DNS-01 central certificates
const certs = ref<ManagedCertInfo[]>([]);
const loadingCerts = ref(false);
const issueDomain = ref('');
const issueEmail = ref('');
const issuingCert = ref(false);
const pushingCertDomain = ref('');
const pushTargetDomain = ref('');
const selectedPushWorkerIds = ref<string[]>([]);

const dnsTypeOptions = computed(() => [
  { value: 'A', label: 'A (IPv4)' },
  { value: 'AAAA', label: 'AAAA (IPv6)' },
  { value: 'CNAME', label: t('agents.modals.cloudflare.typeCname') },
  { value: 'TXT', label: t('agents.modals.cloudflare.typeTxt') },
]);

const zoneOptions = computed(() => zones.value.map((z) => ({ value: z.id, label: `${z.name} (${z.status})` })));

const selectedZone = computed(() => zones.value.find((z) => z.id === selectedZoneId.value) || null);

const workerOptions = computed(() =>
  props.workers.map((wk) => ({
    value: wk.id,
    label: `${wk.name} (${formatPublicHost(wk.publicHost, props.hideIp)})`,
  })),
);

const onlineWorkers = computed(() => props.workers.filter((w) => w.online));

function isIpRecord(rec: CloudflareDnsRecord): boolean {
  return rec.type === 'A' || rec.type === 'AAAA';
}

function inferDnsRecordType(host: string): 'A' | 'AAAA' | 'CNAME' {
  const trimmed = host.trim();
  if (/^\d{1,3}(\.\d{1,3}){3}$/.test(trimmed)) return 'A';
  if (trimmed.includes(':')) return 'AAAA';
  return 'CNAME';
}

function workerNameById(id: string): string {
  return props.workers.find((w) => w.id === id)?.name || id;
}

function getDaysBadgeClass(daysLeft: number): string {
  if (daysLeft <= 7) {
    return 'bg-status-danger-bg text-status-danger border border-status-danger-border';
  }
  if (daysLeft <= 30) {
    return 'bg-status-warning-bg text-status-warning border border-status-warning-border';
  }
  return 'bg-status-success-bg text-status-success border border-status-success-border';
}

async function loadCloudflareStatus(seq: number = loadSeq): Promise<boolean> {
  try {
    const res = await fetchAgentCloudflareConfig<{ success: boolean; hasToken: boolean }>();
    if (seq !== loadSeq) return false;
    hasCfToken.value = Boolean(res.hasToken);
    return hasCfToken.value;
  } catch {
    if (seq !== loadSeq) return false;
    hasCfToken.value = false;
    return false;
  }
}

async function loadZones(seq?: number) {
  const targetSeq = typeof seq === 'number' ? seq : loadSeq;
  if (!hasCfToken.value) {
    if (targetSeq === loadSeq) {
      zones.value = [];
      records.value = [];
    }
    return;
  }
  loadingZones.value = true;
  try {
    const res = await fetchAgentCloudflareZones<{ success: boolean; zones?: CloudflareZone[]; error?: string }>();
    if (targetSeq !== loadSeq) return;
    zones.value = Array.isArray(res.zones) ? res.zones : [];
    if (zones.value.length > 0 && !zones.value.some((z) => z.id === selectedZoneId.value)) {
      selectedZoneId.value = zones.value[0].id;
    }
    if (selectedZoneId.value) {
      await loadRecords(selectedZoneId.value, targetSeq);
    } else {
      records.value = [];
    }
  } catch (err) {
    if (targetSeq === loadSeq) {
      emit('flash', err instanceof Error ? err.message : String(err), true);
    }
  } finally {
    if (targetSeq === loadSeq) {
      loadingZones.value = false;
    }
  }
}

async function loadRecords(zoneId: string, seq?: number) {
  const targetSeq = typeof seq === 'number' ? seq : loadSeq;
  const reqSeq = ++recordsLoadSeq;
  if (!zoneId || !hasCfToken.value) {
    if (targetSeq === loadSeq && reqSeq === recordsLoadSeq && selectedZoneId.value === zoneId) {
      records.value = [];
    }
    if (targetSeq === loadSeq && reqSeq === recordsLoadSeq) {
      loadingRecords.value = false;
    }
    return;
  }
  loadingRecords.value = true;
  try {
    const res = await fetchAgentCloudflareDns<{ success: boolean; records?: CloudflareDnsRecord[]; error?: string }>(
      zoneId,
    );
    if (targetSeq !== loadSeq || reqSeq !== recordsLoadSeq || selectedZoneId.value !== zoneId) return;
    records.value = Array.isArray(res.records) ? res.records : [];
  } catch (err) {
    if (targetSeq === loadSeq && reqSeq === recordsLoadSeq && selectedZoneId.value === zoneId) {
      emit('flash', err instanceof Error ? err.message : String(err), true);
    }
  } finally {
    if (targetSeq === loadSeq && reqSeq === recordsLoadSeq) {
      loadingRecords.value = false;
    }
  }
}

async function loadMasterCerts(seq?: number) {
  const targetSeq = typeof seq === 'number' ? seq : loadSeq;
  loadingCerts.value = true;
  try {
    const res = await fetchAgentCerts<{ success: boolean; certs?: ManagedCertInfo[] }>();
    if (targetSeq !== loadSeq) return;
    certs.value = Array.isArray(res.certs) ? res.certs : [];
  } catch (err) {
    if (targetSeq === loadSeq) {
      emit('flash', err instanceof Error ? err.message : String(err), true);
    }
  } finally {
    if (targetSeq === loadSeq) {
      certsLoaded.value = true;
      loadingCerts.value = false;
    }
  }
}

async function initModal() {
  const seq = ++loadSeq;
  recordsLoadSeq += 1;
  activeTab.value = props.initialTab || 'dns';
  if (!bindWorkerId.value && props.workers.length > 0) {
    bindWorkerId.value = props.workers[0].id;
  }
  loadingInitial.value = true;
  statusLoaded.value = false;
  certsLoaded.value = false;
  hasCfToken.value = false;
  loadingZones.value = false;
  loadingRecords.value = false;
  zones.value = [];
  records.value = [];
  selectedZoneId.value = '';
  certs.value = [];
  try {
    const [configured] = await Promise.all([loadCloudflareStatus(seq), loadMasterCerts(seq)]);
    if (seq !== loadSeq) return;
    statusLoaded.value = true;
    if (configured) {
      void loadZones(seq);
    }
  } finally {
    if (seq === loadSeq) {
      loadingInitial.value = false;
    }
  }
}

watch(
  () => props.show,
  (open) => {
    if (open) {
      void initModal();
    } else {
      loadSeq += 1;
      recordsLoadSeq += 1;
      loadingInitial.value = false;
      statusLoaded.value = false;
      certsLoaded.value = false;
      hasCfToken.value = false;
      loadingZones.value = false;
      loadingRecords.value = false;
      loadingCerts.value = false;
      showRecordForm.value = false;
      editingRecordId.value = '';
      pushTargetDomain.value = '';
      zones.value = [];
      records.value = [];
      selectedZoneId.value = '';
      certs.value = [];
    }
  },
  { immediate: true },
);

function handleZoneSelect(zoneId: string) {
  if (!zoneId || zoneId === selectedZoneId.value) return;
  recordsLoadSeq += 1;
  selectedZoneId.value = zoneId;
  records.value = [];
  void loadRecords(zoneId);
}

function goToCloudflareSettings() {
  emit('update:show', false);
  void router.push({ path: buildPanelPath('/settings'), query: { tab: 'service', focus: 'cloudflare' } });
}

async function quickBindWorkerDns() {
  const zone = selectedZone.value;
  const wk = props.workers.find((w) => w.id === bindWorkerId.value);
  if (!zone) {
    emit('flash', t('agents.modals.cloudflare.zoneRequired'), true);
    return;
  }
  if (!wk || !wk.publicHost.trim()) {
    emit('flash', t('agents.modals.cloudflare.workerHostMissing'), true);
    return;
  }
  const prefix = bindSubdomain.value.trim().replace(/\.+$/, '');
  const fullName =
    !prefix || prefix === '@' ? zone.name : prefix.endsWith(`.${zone.name}`) ? prefix : `${prefix}.${zone.name}`;
  const recType = inferDnsRecordType(wk.publicHost);

  bindingHost.value = true;
  try {
    const res = await saveAgentCloudflareDns<{ success: boolean; error?: string }>(zone.id, null, {
      type: recType,
      name: fullName,
      content: wk.publicHost.trim(),
      ttl: 1,
      proxied: bindProxied.value,
    });
    if (res.success) {
      bindSubdomain.value = '';
      emit('flash', t('agents.modals.cloudflare.bindSuccess', { name: fullName, type: recType, worker: wk.name }));
      await loadRecords(zone.id);
    } else {
      emit('flash', res.error || t('agents.modals.cloudflare.bindFailed'), true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    bindingHost.value = false;
  }
}

function openCreateRecordForm() {
  editingRecordId.value = '';
  recordForm.type = 'A';
  recordForm.name = selectedZone.value ? selectedZone.value.name : '';
  recordForm.content = '';
  recordForm.ttl = 1;
  recordForm.proxied = false;
  showRecordForm.value = true;
}

function openEditRecordForm(rec: CloudflareDnsRecord) {
  editingRecordId.value = rec.id || '';
  recordForm.type = (['A', 'AAAA', 'CNAME', 'TXT'].includes(rec.type) ? rec.type : 'A') as
    'A' | 'AAAA' | 'CNAME' | 'TXT';
  recordForm.name = rec.name;
  recordForm.content = rec.content;
  recordForm.ttl = rec.ttl || 1;
  recordForm.proxied = Boolean(rec.proxied);
  showRecordForm.value = true;
}

async function saveDnsRecord() {
  const zoneId = selectedZoneId.value;
  if (!zoneId) return;
  if (!recordForm.name.trim() || !recordForm.content.trim()) {
    emit('flash', t('agents.modals.cloudflare.recordFieldsRequired'), true);
    return;
  }
  savingRecord.value = true;
  try {
    const payload: CloudflareDnsRecord = {
      type: recordForm.type,
      name: recordForm.name.trim(),
      content: recordForm.content.trim(),
      ttl: Number(recordForm.ttl) || 1,
      ...(recordForm.type !== 'TXT' ? { proxied: recordForm.proxied } : {}),
    };
    const isEdit = Boolean(editingRecordId.value);
    const res = await saveAgentCloudflareDns<{ success: boolean; error?: string }>(
      zoneId,
      isEdit ? editingRecordId.value : null,
      payload,
    );
    if (res.success) {
      showRecordForm.value = false;
      editingRecordId.value = '';
      emit('flash', isEdit ? t('agents.modals.cloudflare.recordUpdated') : t('agents.modals.cloudflare.recordCreated'));
      await loadRecords(zoneId);
    } else {
      emit('flash', res.error || t('agents.modals.cloudflare.recordSaveFailed'), true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    savingRecord.value = false;
  }
}

async function toggleRecordProxied(rec: CloudflareDnsRecord, nextProxied: boolean) {
  const zoneId = selectedZoneId.value;
  if (!zoneId || !rec.id || rec.type === 'TXT') return;
  busyRecordId.value = rec.id;
  try {
    const res = await saveAgentCloudflareDns<{ success: boolean; record?: CloudflareDnsRecord; error?: string }>(
      zoneId,
      rec.id,
      {
        type: rec.type,
        name: rec.name,
        content: rec.content,
        ttl: rec.ttl || 1,
        proxied: nextProxied,
      },
    );
    if (res.success) {
      rec.proxied = res.record?.proxied ?? nextProxied;
      emit(
        'flash',
        t('agents.modals.cloudflare.proxyToggled', {
          action: nextProxied
            ? t('agents.modals.cloudflare.proxyActionEnable')
            : t('agents.modals.cloudflare.proxyActionDisable'),
          name: rec.name,
        }),
      );
    } else {
      emit('flash', res.error || t('agents.modals.cloudflare.proxyToggleFailed'), true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    busyRecordId.value = '';
  }
}

async function deleteDnsRecord(rec: CloudflareDnsRecord) {
  const zoneId = selectedZoneId.value;
  if (!zoneId || !rec.id) return;
  busyRecordId.value = rec.id;
  try {
    await deleteAgentCloudflareDns(zoneId, rec.id);
    emit('flash', t('agents.modals.cloudflare.recordDeleted', { name: rec.name }));
    await loadRecords(zoneId);
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    busyRecordId.value = '';
  }
}

async function issueDns01Cert() {
  const domain = issueDomain.value.trim().toLowerCase();
  if (!domain) {
    emit('flash', t('agents.modals.cloudflare.certDomainRequired'), true);
    return;
  }
  issuingCert.value = true;
  try {
    const res = await issueAgentCert<{ success: boolean; cert?: ManagedCertInfo; error?: string }>({
      domain,
      email: issueEmail.value.trim() || undefined,
    });
    if (!res.success) {
      emit('flash', res.error || t('agents.modals.cloudflare.certIssueFailed'), true);
      return;
    }
    issueDomain.value = '';
    emit('flash', t('agents.modals.cloudflare.certIssueSuccess', { domain: res.cert?.domain || domain }));
    await loadMasterCerts();
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    issuingCert.value = false;
  }
}

function togglePushPanel(cert: ManagedCertInfo) {
  if (pushTargetDomain.value === cert.domain) {
    pushTargetDomain.value = '';
    return;
  }
  pushTargetDomain.value = cert.domain;
  if (cert.targetWorkerIds && cert.targetWorkerIds.length > 0) {
    selectedPushWorkerIds.value = [...cert.targetWorkerIds];
  } else {
    selectedPushWorkerIds.value = onlineWorkers.value.map((w) => w.id);
  }
}

function toggleWorkerSelection(workerId: string) {
  if (selectedPushWorkerIds.value.includes(workerId)) {
    selectedPushWorkerIds.value = selectedPushWorkerIds.value.filter((id) => id !== workerId);
  } else {
    selectedPushWorkerIds.value = [...selectedPushWorkerIds.value, workerId];
  }
}

async function pushCertToWorkers(domain: string, allOnline: boolean) {
  if (!allOnline && selectedPushWorkerIds.value.length === 0) {
    emit('flash', t('agents.modals.cloudflare.pushWorkerRequired'), true);
    return;
  }
  pushingCertDomain.value = domain;
  try {
    const res = await pushAgentCert<{ success: boolean; queuedCount?: number; error?: string }>(
      domain,
      allOnline ? { all: true } : { workerIds: selectedPushWorkerIds.value },
    );
    if (!res.success) {
      emit('flash', res.error || t('agents.modals.cloudflare.certPushFailed'), true);
      return;
    }
    pushTargetDomain.value = '';
    emit('flash', t('agents.modals.cloudflare.certPushSuccess', { count: res.queuedCount ?? 0, domain }));
    await loadMasterCerts();
    setTimeout(() => {
      emit('refresh-workers');
    }, 3000);
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    pushingCertDomain.value = '';
  }
}
</script>

<template>
  <Dialog :open="show" @update:open="(val) => emit('update:show', val)">
    <DialogContent :aria-describedby="undefined" size="4xl">
      <DialogHeader>
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="flex items-center gap-2">
            <Globe class="h-4 w-4 text-fg" />
            <div>
              <DialogTitle>{{ t('agents.modals.cloudflare.title') }}</DialogTitle>
              <p class="text-xs text-fg-muted mt-0.5">
                {{ t('agents.modals.cloudflare.subtitle') }}
              </p>
            </div>
          </div>
          <span
            v-if="loadingInitial || !statusLoaded"
            class="inline-flex items-center gap-1.5 px-2 py-0.5 rounded-md text-[11px] border bg-hover text-fg-muted border-line"
          >
            <Loader2 class="h-3 w-3 animate-spin" />
            {{ t('agents.modals.cloudflare.checkingToken') }}
          </span>
          <span
            v-else
            :class="
              hasCfToken
                ? 'bg-status-success-bg text-status-success border-status-success-border'
                : 'bg-hover text-fg-muted border-line'
            "
            class="px-2 py-0.5 rounded-md text-[11px] border"
          >
            {{ hasCfToken ? t('agents.modals.cloudflare.tokenReady') : t('agents.modals.cloudflare.tokenMissing') }}
          </span>
        </div>
      </DialogHeader>

      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
        <div class="space-y-4 text-xs">
          <!-- Tabs -->
          <Tabs
            :model-value="activeTab"
            @update:model-value="
              (val) => {
                activeTab = val as ModalTab;
              }
            "
          >
            <TabsList variant="modal">
              <TabsTrigger value="dns" variant="modal">
                <Cloud class="h-3.5 w-3.5" />
                {{ t('agents.modals.cloudflare.tabDns') }}
              </TabsTrigger>
              <TabsTrigger value="certs" variant="modal">
                <ShieldCheck class="h-3.5 w-3.5" />
                {{ t('agents.modals.cloudflare.tabCerts', { countSuffix: certsLoaded ? ` (${certs.length})` : '' }) }}
              </TabsTrigger>
            </TabsList>
          </Tabs>

          <div
            v-if="loadingInitial || !statusLoaded"
            class="modal-section-card rounded-md p-8 flex flex-col items-center justify-center gap-2 text-fg-muted"
            data-testid="cf-modal-loading"
          >
            <Loader2 class="h-5 w-5 animate-spin" />
            <span>{{ t('agents.modals.cloudflare.loadingInitial') }}</span>
          </div>

          <!-- TAB 1: DNS Management -->
          <div v-else-if="activeTab === 'dns'" class="space-y-4">
            <div
              v-if="!hasCfToken"
              class="modal-section-card rounded-md p-3.5 flex flex-wrap items-center justify-between gap-3"
            >
              <span class="text-fg-muted">{{ t('agents.modals.cloudflare.missingTokenDnsHint') }}</span>
              <button
                class="inline-flex h-8 px-3 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors"
                type="button"
                @click="goToCloudflareSettings"
              >
                {{ t('agents.modals.cloudflare.goConfigureToken') }}
              </button>
            </div>

            <template v-else>
              <!-- Zone Selector Toolbar -->
              <div class="flex flex-wrap items-center justify-between gap-2.5">
                <div class="flex items-center gap-2 w-full sm:flex-1 sm:min-w-55 sm:max-w-md">
                  <span class="text-fg-muted shrink-0">{{ t('agents.modals.cloudflare.zoneLabel') }}</span>
                  <Select
                    :disabled="loadingZones || zones.length === 0"
                    :model-value="selectedZoneId || undefined"
                    @update:model-value="(val) => handleZoneSelect(String(val ?? ''))"
                  >
                    <SelectTrigger size="sm">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem v-for="opt in zoneOptions" :key="opt.value" :value="opt.value">
                        {{ opt.label }}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                </div>
                <div class="flex items-center gap-2">
                  <button
                    :disabled="loadingZones || loadingRecords"
                    class="inline-flex h-8 px-3 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50"
                    type="button"
                    @click="loadZones()"
                  >
                    <RefreshCw :class="loadingZones || loadingRecords ? 'animate-spin' : ''" class="h-3.5 w-3.5" />
                    {{ t('agents.modals.cloudflare.refreshRecords') }}
                  </button>
                  <button
                    :disabled="!selectedZoneId"
                    class="inline-flex h-8 px-3 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors disabled:opacity-50"
                    type="button"
                    @click="openCreateRecordForm"
                  >
                    <Plus class="h-3.5 w-3.5" />
                    {{ t('agents.modals.cloudflare.addRecord') }}
                  </button>
                </div>
              </div>

              <!-- Quick Bind Host Bar -->
              <div class="modal-section-card rounded-md p-3.5 space-y-2.5">
                <div class="flex flex-wrap items-center justify-between gap-2">
                  <span class="font-semibold text-fg">{{ t('agents.modals.cloudflare.quickBindTitle') }}</span>
                  <span class="text-[11px] text-fg-muted">{{ t('agents.modals.cloudflare.quickBindHint') }}</span>
                </div>
                <div class="grid grid-cols-1 md:grid-cols-12 gap-2.5 items-center">
                  <div class="md:col-span-4">
                    <Select
                      :model-value="bindWorkerId || undefined"
                      @update:model-value="
                        (val) => {
                          bindWorkerId = String(val ?? '');
                        }
                      "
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
                  </div>
                  <div class="md:col-span-4 flex items-center gap-1">
                    <input
                      v-model="bindSubdomain"
                      :placeholder="t('agents.modals.cloudflare.bindSubdomainPlaceholder')"
                      class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                      type="text"
                    />
                    <span v-if="selectedZone" class="text-[11px] font-mono text-fg-muted max-w-[45%] truncate shrink-0">
                      .{{ selectedZone.name }}
                    </span>
                  </div>
                  <div class="md:col-span-2">
                    <label class="inline-flex items-center gap-2.5 cursor-pointer select-none">
                      <Switch v-model="bindProxied" />
                      <span class="text-xs sm:text-sm font-medium text-fg-muted whitespace-nowrap shrink-0">{{
                        t('agents.modals.cloudflare.proxiedLabel')
                      }}</span>
                    </label>
                  </div>
                  <button
                    :disabled="bindingHost || !selectedZoneId || workers.length === 0"
                    class="md:col-span-2 inline-flex h-8 px-3 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors disabled:opacity-50"
                    type="button"
                    @click="quickBindWorkerDns"
                  >
                    {{ bindingHost ? t('agents.modals.cloudflare.binding') : t('agents.modals.cloudflare.bindNow') }}
                  </button>
                </div>
              </div>

              <!-- Add / Edit Record Form -->
              <div v-if="showRecordForm" class="modal-section-card rounded-md p-3.5 space-y-3">
                <div class="flex flex-wrap items-center justify-between gap-2">
                  <span class="font-semibold text-fg">{{
                    editingRecordId
                      ? t('agents.modals.cloudflare.editRecordTitle')
                      : t('agents.modals.cloudflare.createRecordTitle')
                  }}</span>
                  <button
                    class="inline-flex h-7 px-2.5 items-center justify-center whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
                    type="button"
                    @click="
                      showRecordForm = false;
                      editingRecordId = '';
                    "
                  >
                    {{ t('agents.modals.cloudflare.cancel') }}
                  </button>
                </div>
                <div class="grid grid-cols-1 sm:grid-cols-12 gap-2.5 items-center">
                  <div class="sm:col-span-2">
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
                  </div>
                  <input
                    v-model="recordForm.name"
                    :placeholder="t('agents.modals.cloudflare.recordNamePlaceholder')"
                    class="sm:col-span-4 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                    type="text"
                  />
                  <input
                    v-model="recordForm.content"
                    :placeholder="t('agents.modals.cloudflare.recordContentPlaceholder')"
                    class="sm:col-span-4 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                    type="text"
                  />
                  <input
                    v-model.number="recordForm.ttl"
                    :placeholder="t('agents.modals.cloudflare.ttlPlaceholder')"
                    class="sm:col-span-2 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                    min="1"
                    type="number"
                  />
                </div>
                <div class="flex flex-wrap items-center justify-between gap-2">
                  <label
                    v-if="recordForm.type !== 'TXT'"
                    class="inline-flex items-center gap-2.5 cursor-pointer select-none"
                  >
                    <Switch v-model="recordForm.proxied" />
                    <span class="text-xs sm:text-sm font-medium text-fg-muted whitespace-nowrap shrink-0">{{
                      t('agents.modals.cloudflare.enableProxiedLabel')
                    }}</span>
                  </label>
                  <span v-else class="text-fg-muted">{{ t('agents.modals.cloudflare.txtNoProxyHint') }}</span>
                  <button
                    :disabled="savingRecord"
                    class="inline-flex h-8 px-4 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors disabled:opacity-50"
                    type="button"
                    @click="saveDnsRecord"
                  >
                    {{
                      savingRecord
                        ? t('agents.modals.cloudflare.savingRecord')
                        : t('agents.modals.cloudflare.saveRecord')
                    }}
                  </button>
                </div>
              </div>

              <!-- DNS Records Table -->
              <div class="modal-section-card rounded-md overflow-hidden">
                <div class="overflow-x-auto">
                  <div v-if="(loadingZones || loadingRecords) && records.length === 0" class="p-4 text-fg-muted">
                    {{ t('agents.modals.cloudflare.loadingRecords') }}
                  </div>
                  <div v-else-if="records.length === 0" class="p-4 text-fg-muted">
                    {{ t('agents.modals.cloudflare.emptyRecords') }}
                  </div>
                  <table v-else class="w-full text-left border-collapse">
                    <thead>
                      <tr class="border-b border-line bg-inset/50 text-fg-muted">
                        <th class="py-2 px-3 font-medium">{{ t('agents.modals.cloudflare.colType') }}</th>
                        <th class="py-2 px-3 font-medium">{{ t('agents.modals.cloudflare.colName') }}</th>
                        <th class="py-2 px-3 font-medium">{{ t('agents.modals.cloudflare.colContent') }}</th>
                        <th class="py-2 px-3 font-medium">TTL</th>
                        <th class="py-2 px-3 font-medium">{{ t('agents.modals.cloudflare.colProxied') }}</th>
                        <th class="py-2 px-3 font-medium text-right">{{ t('agents.modals.cloudflare.colActions') }}</th>
                      </tr>
                    </thead>
                    <tbody>
                      <tr
                        v-for="rec in records"
                        :key="rec.id || `${rec.type}-${rec.name}`"
                        class="border-b border-line/50 last:border-0 hover:bg-hover/40 transition-colors"
                      >
                        <td class="py-2.5 px-3">
                          <span
                            class="px-1.5 py-0.5 rounded-md border border-line bg-hover font-mono text-[11px] text-fg"
                          >
                            {{ rec.type }}
                          </span>
                        </td>
                        <td class="py-2.5 px-3 font-mono text-fg">{{ rec.name }}</td>
                        <td
                          :title="hideIp && isIpRecord(rec) ? t('agents.modals.cloudflare.maskedIpTitle') : rec.content"
                          class="py-2.5 px-3 font-mono text-fg-muted max-w-55 truncate"
                        >
                          <span :class="hideIp && isIpRecord(rec) ? BLURRED_IP_CLASS : ''" class="inline-block">{{
                            rec.content
                          }}</span>
                        </td>
                        <td class="py-2.5 px-3 font-mono text-fg-muted">
                          {{ rec.ttl === 1 ? 'Auto' : rec.ttl }}
                        </td>
                        <td class="py-2.5 px-3">
                          <Switch
                            v-if="rec.type !== 'TXT'"
                            :disabled="busyRecordId === rec.id"
                            :model-value="Boolean(rec.proxied)"
                            @update:model-value="(val) => toggleRecordProxied(rec, Boolean(val))"
                          />
                          <span v-else class="text-fg-muted">-</span>
                        </td>
                        <td class="py-2.5 px-3 text-right whitespace-nowrap space-x-1.5">
                          <button
                            class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
                            type="button"
                            @click="openEditRecordForm(rec)"
                          >
                            {{ t('agents.modals.cloudflare.editAction') }}
                          </button>
                          <button
                            :disabled="busyRecordId === rec.id"
                            class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-status-danger hover:border-status-danger-border hover:bg-status-danger-bg transition-colors disabled:opacity-50"
                            type="button"
                            @click="deleteDnsRecord(rec)"
                          >
                            {{ t('agents.modals.cloudflare.deleteAction') }}
                          </button>
                        </td>
                      </tr>
                    </tbody>
                  </table>
                </div>
              </div>
            </template>
          </div>

          <!-- TAB 2: DNS-01 Certificates -->
          <div v-else class="space-y-4">
            <div class="modal-section-card rounded-md p-3.5 space-y-2.5">
              <div class="flex flex-wrap items-center justify-between gap-2">
                <span class="font-semibold text-fg">{{ t('agents.modals.cloudflare.issueCertTitle') }}</span>
                <span class="text-[11px] text-fg-muted">{{ t('agents.modals.cloudflare.issueCertHint') }}</span>
              </div>
              <div class="grid grid-cols-1 sm:grid-cols-12 gap-2.5">
                <input
                  v-model="issueDomain"
                  :placeholder="t('agents.modals.cloudflare.issueDomainPlaceholder')"
                  class="sm:col-span-5 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                  type="text"
                />
                <input
                  v-model="issueEmail"
                  :placeholder="t('agents.modals.cloudflare.issueEmailPlaceholder')"
                  class="sm:col-span-4 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
                  type="email"
                />
                <button
                  :disabled="issuingCert || !hasCfToken"
                  class="sm:col-span-3 inline-flex h-8 px-3 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors disabled:opacity-50"
                  type="button"
                  @click="issueDns01Cert"
                >
                  {{
                    issuingCert ? t('agents.modals.cloudflare.issuingCert') : t('agents.modals.cloudflare.issueCertBtn')
                  }}
                </button>
              </div>
              <div v-if="!hasCfToken" class="callout-warning flex flex-wrap items-center justify-between gap-2">
                <span>{{ t('agents.modals.cloudflare.missingTokenCertHint') }}</span>
                <button
                  class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line-strong bg-surface text-xs font-semibold text-fg hover:bg-hover transition-colors"
                  type="button"
                  @click="goToCloudflareSettings"
                >
                  {{ t('agents.modals.cloudflare.goConfigureToken') }}
                </button>
              </div>
            </div>

            <div class="space-y-2">
              <div class="flex flex-wrap items-center justify-between gap-2">
                <h4 class="font-semibold text-fg">{{ t('agents.modals.cloudflare.managedCertsTitle') }}</h4>
                <button
                  :disabled="loadingCerts"
                  class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50"
                  type="button"
                  @click="loadMasterCerts()"
                >
                  <RefreshCw :class="loadingCerts ? 'animate-spin' : ''" class="h-3 w-3" />
                  {{ t('agents.modals.cloudflare.refreshCerts') }}
                </button>
              </div>

              <div
                v-if="(loadingCerts || !certsLoaded) && certs.length === 0"
                class="modal-section-card rounded-md p-4 text-fg-muted"
              >
                {{ t('agents.modals.cloudflare.loadingCerts') }}
              </div>

              <div v-else-if="certs.length === 0" class="modal-section-card rounded-md p-4 text-fg-muted">
                {{ t('agents.modals.cloudflare.emptyCertsPrefix') }}
                <code class="px-1 py-0.5 rounded bg-hover">./certs/</code>
                {{ t('agents.modals.cloudflare.emptyCertsSuffix') }}
              </div>

              <div v-else class="space-y-2.5">
                <div v-for="c in certs" :key="c.domain" class="modal-section-card rounded-md p-3.5 space-y-2.5">
                  <div class="flex flex-wrap items-center justify-between gap-2">
                    <div class="flex flex-wrap items-center gap-2">
                      <span class="font-mono font-semibold text-fg">{{ c.domain }}</span>
                      <span :class="getDaysBadgeClass(c.daysLeft)" class="px-2 py-0.5 rounded-md text-[11px]">
                        {{ t('agents.modals.cloudflare.daysLeftBadge', { days: c.daysLeft }) }}
                      </span>
                      <span v-if="c.issuer" class="text-[11px] text-fg-muted font-mono">
                        {{ c.issuer }}
                      </span>
                      <span v-if="c.targetWorkerIds && c.targetWorkerIds.length > 0" class="text-[11px] text-fg-muted">
                        {{
                          t('agents.modals.cloudflare.boundWorkers', {
                            names: c.targetWorkerIds.map(workerNameById).join(', '),
                          })
                        }}
                      </span>
                    </div>
                    <button
                      class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors"
                      type="button"
                      @click="togglePushPanel(c)"
                    >
                      <Send class="h-3 w-3" />
                      {{
                        pushTargetDomain === c.domain
                          ? t('agents.modals.cloudflare.collapsePush')
                          : t('agents.modals.cloudflare.pushToWorkers')
                      }}
                    </button>
                  </div>

                  <!-- Push Target Selector -->
                  <div v-if="pushTargetDomain === c.domain" class="rounded-md modal-inset-surface p-3.5 space-y-2.5">
                    <div class="flex flex-wrap items-center justify-between gap-2">
                      <span class="text-fg-muted">{{ t('agents.modals.cloudflare.pushTargetsHint') }}</span>
                      <button
                        :disabled="pushingCertDomain === c.domain || onlineWorkers.length === 0"
                        class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors disabled:opacity-50"
                        type="button"
                        @click="pushCertToWorkers(c.domain, true)"
                      >
                        {{ t('agents.modals.cloudflare.pushAllOnline', { count: onlineWorkers.length }) }}
                      </button>
                    </div>
                    <div class="flex flex-wrap gap-2">
                      <label
                        v-for="wk in workers"
                        :key="wk.id"
                        class="inline-flex h-7 items-center gap-1.5 px-2.5 rounded-md border border-line bg-surface cursor-pointer select-none"
                      >
                        <Checkbox
                          :model-value="selectedPushWorkerIds.includes(wk.id)"
                          @update:model-value="toggleWorkerSelection(wk.id)"
                        />
                        <span class="text-fg">{{ wk.name }}</span>
                        <span :class="wk.online ? 'text-status-success' : 'text-fg-muted'" class="text-[10px]">
                          ({{
                            wk.online ? t('agents.modals.cloudflare.online') : t('agents.modals.cloudflare.offline')
                          }})
                        </span>
                      </label>
                    </div>
                    <div class="flex justify-end">
                      <button
                        :disabled="pushingCertDomain === c.domain || selectedPushWorkerIds.length === 0"
                        class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors disabled:opacity-50"
                        type="button"
                        @click="pushCertToWorkers(c.domain, false)"
                      >
                        {{
                          pushingCertDomain === c.domain
                            ? t('agents.modals.cloudflare.pushing')
                            : t('agents.modals.cloudflare.pushSelected', { count: selectedPushWorkerIds.length })
                        }}
                      </button>
                    </div>
                  </div>
                </div>
              </div>
            </div>
          </div>
        </div>
      </div>

      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)">
          {{ t('agents.modals.cloudflare.close') }}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>

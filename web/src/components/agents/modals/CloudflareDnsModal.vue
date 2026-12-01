<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue';
import { Cloud, Globe, KeyRound, Plus, RefreshCw, Send, ShieldCheck, Trash2 } from '@lucide/vue';
import { request } from '@/lib/http.js';
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Checkbox } from '@/components/ui/checkbox/index.js';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import { MASKED_IP_TEXT, formatPublicHost } from '../constants.js';
import type { CloudflareDnsRecord, CloudflareZone, ManagedCertInfo, WorkerInfo } from '../types.js';

const props = withDefaults(
  defineProps<{
    show: boolean;
    workers: WorkerInfo[];
    hideIp?: boolean;
    initialTab?: 'dns' | 'certs' | 'credentials';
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

type ModalTab = 'dns' | 'certs' | 'credentials';

const activeTab = ref<ModalTab>('dns');
const hasCfToken = ref(false);
const cfTokenInput = ref('');
const savingToken = ref(false);
const loadingInitial = ref(false);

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

const DNS_TYPE_OPTIONS = [
  { value: 'A', label: 'A (IPv4)' },
  { value: 'AAAA', label: 'AAAA (IPv6)' },
  { value: 'CNAME', label: 'CNAME (别名)' },
  { value: 'TXT', label: 'TXT (文本)' },
];

const zoneOptions = computed(() =>
  zones.value.map((z) => ({ value: z.id, label: `${z.name} (${z.status})` })),
);

const selectedZone = computed(() => zones.value.find((z) => z.id === selectedZoneId.value) || null);

const workerOptions = computed(() =>
  props.workers.map((wk) => ({
    value: wk.id,
    label: `${wk.name} (${formatPublicHost(wk.publicHost, props.hideIp)})`,
  })),
);

const onlineWorkers = computed(() => props.workers.filter((w) => w.online));

function formatRecordContent(rec: CloudflareDnsRecord): string {
  if (props.hideIp && (rec.type === 'A' || rec.type === 'AAAA')) {
    return MASKED_IP_TEXT;
  }
  return rec.content;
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

async function loadCloudflareStatus(): Promise<boolean> {
  try {
    const res = await request<{ success: boolean; hasToken: boolean }>('/api/agent/cloudflare/config');
    hasCfToken.value = Boolean(res.hasToken);
    return hasCfToken.value;
  } catch {
    hasCfToken.value = false;
    return false;
  }
}

async function loadZones() {
  if (!hasCfToken.value) {
    zones.value = [];
    records.value = [];
    return;
  }
  loadingZones.value = true;
  try {
    const res = await request<{ success: boolean; zones?: CloudflareZone[]; error?: string }>(
      '/api/agent/cloudflare/zones',
    );
    zones.value = Array.isArray(res.zones) ? res.zones : [];
    if (zones.value.length > 0 && !zones.value.some((z) => z.id === selectedZoneId.value)) {
      selectedZoneId.value = zones.value[0].id;
    }
    if (selectedZoneId.value) {
      await loadRecords(selectedZoneId.value);
    } else {
      records.value = [];
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    loadingZones.value = false;
  }
}

async function loadRecords(zoneId: string) {
  if (!zoneId || !hasCfToken.value) {
    records.value = [];
    return;
  }
  loadingRecords.value = true;
  try {
    const res = await request<{ success: boolean; records?: CloudflareDnsRecord[]; error?: string }>(
      `/api/agent/cloudflare/zones/${encodeURIComponent(zoneId)}/dns`,
    );
    records.value = Array.isArray(res.records) ? res.records : [];
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    loadingRecords.value = false;
  }
}

async function loadMasterCerts() {
  loadingCerts.value = true;
  try {
    const res = await request<{ success: boolean; certs?: ManagedCertInfo[] }>('/api/agent/certs');
    certs.value = Array.isArray(res.certs) ? res.certs : [];
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    loadingCerts.value = false;
  }
}

async function initModal() {
  activeTab.value = props.initialTab || 'dns';
  if (!bindWorkerId.value && props.workers.length > 0) {
    bindWorkerId.value = props.workers[0].id;
  }
  loadingInitial.value = true;
  try {
    const configured = await loadCloudflareStatus();
    if (!configured && props.initialTab === 'dns') {
      activeTab.value = 'credentials';
    }
    await Promise.all([configured ? loadZones() : Promise.resolve(), loadMasterCerts()]);
  } finally {
    loadingInitial.value = false;
  }
}

watch(
  () => props.show,
  (open) => {
    if (open) {
      void initModal();
    } else {
      showRecordForm.value = false;
      editingRecordId.value = '';
      pushTargetDomain.value = '';
    }
  },
);

watch(selectedZoneId, (newId, oldId) => {
  if (props.show && newId && newId !== oldId) {
    void loadRecords(newId);
  }
});

async function saveCloudflareToken() {
  const token = cfTokenInput.value.trim();
  if (!token) {
    emit('flash', '请输入 Cloudflare API Token', true);
    return;
  }
  savingToken.value = true;
  try {
    const res = await request<{ success: boolean; hasToken: boolean; error?: string }>(
      '/api/agent/cloudflare/config',
      { method: 'POST', body: JSON.stringify({ token }) },
    );
    if (!res.success) {
      emit('flash', res.error || 'Token 校验失败', true);
      return;
    }
    hasCfToken.value = Boolean(res.hasToken);
    cfTokenInput.value = '';
    emit('flash', 'Cloudflare API Token 校验成功并已安全保存至 Master Agent');
    await loadZones();
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    savingToken.value = false;
  }
}

async function clearCloudflareToken() {
  savingToken.value = true;
  try {
    await request('/api/agent/cloudflare/config', {
      method: 'POST',
      body: JSON.stringify({ clear: true }),
    });
    hasCfToken.value = false;
    zones.value = [];
    records.value = [];
    selectedZoneId.value = '';
    emit('flash', '已清除 Master Agent 本地保存的 Cloudflare Token');
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    savingToken.value = false;
  }
}

async function quickBindWorkerDns() {
  const zone = selectedZone.value;
  const wk = props.workers.find((w) => w.id === bindWorkerId.value);
  if (!zone) {
    emit('flash', '请先选择 Cloudflare 域名 (Zone)', true);
    return;
  }
  if (!wk || !wk.publicHost.trim()) {
    emit('flash', '所选主机缺少公网地址 (publicHost)', true);
    return;
  }
  const prefix = bindSubdomain.value.trim().replace(/\.+$/, '');
  const fullName = !prefix || prefix === '@' ? zone.name : prefix.endsWith(`.${zone.name}`) ? prefix : `${prefix}.${zone.name}`;
  const recType = inferDnsRecordType(wk.publicHost);

  bindingHost.value = true;
  try {
    const res = await request<{ success: boolean; error?: string }>(
      `/api/agent/cloudflare/zones/${encodeURIComponent(zone.id)}/dns`,
      {
        method: 'POST',
        body: JSON.stringify({
          type: recType,
          name: fullName,
          content: wk.publicHost.trim(),
          ttl: 1,
          proxied: bindProxied.value,
        }),
      },
    );
    if (res.success) {
      bindSubdomain.value = '';
      emit('flash', `已绑定 ${fullName} (${recType}) → ${wk.name}`);
      await loadRecords(zone.id);
    } else {
      emit('flash', res.error || '绑定 DNS 记录失败', true);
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
    | 'A'
    | 'AAAA'
    | 'CNAME'
    | 'TXT';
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
    emit('flash', '请填写完整的记录名称与目标内容', true);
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
    const url = isEdit
      ? `/api/agent/cloudflare/zones/${encodeURIComponent(zoneId)}/dns/${encodeURIComponent(editingRecordId.value)}`
      : `/api/agent/cloudflare/zones/${encodeURIComponent(zoneId)}/dns`;
    const res = await request<{ success: boolean; error?: string }>(url, {
      method: isEdit ? 'PUT' : 'POST',
      body: JSON.stringify(payload),
    });
    if (res.success) {
      showRecordForm.value = false;
      editingRecordId.value = '';
      emit('flash', isEdit ? '已更新 DNS 记录' : '已创建 DNS 记录');
      await loadRecords(zoneId);
    } else {
      emit('flash', res.error || '保存 DNS 记录失败', true);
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
    const res = await request<{ success: boolean; record?: CloudflareDnsRecord; error?: string }>(
      `/api/agent/cloudflare/zones/${encodeURIComponent(zoneId)}/dns/${encodeURIComponent(rec.id)}`,
      {
        method: 'PUT',
        body: JSON.stringify({
          type: rec.type,
          name: rec.name,
          content: rec.content,
          ttl: rec.ttl || 1,
          proxied: nextProxied,
        }),
      },
    );
    if (res.success) {
      rec.proxied = res.record?.proxied ?? nextProxied;
      emit('flash', `已${nextProxied ? '开启' : '关闭'}「${rec.name}」的 Cloudflare 小黄云代理`);
    } else {
      emit('flash', res.error || '更新代理状态失败', true);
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
    await request(
      `/api/agent/cloudflare/zones/${encodeURIComponent(zoneId)}/dns/${encodeURIComponent(rec.id)}`,
      { method: 'DELETE' },
    );
    emit('flash', `已删除 DNS 记录 ${rec.name}`);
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
    emit('flash', '请输入需要签发的域名或泛域名（如 *.example.com）', true);
    return;
  }
  issuingCert.value = true;
  try {
    const res = await request<{ success: boolean; cert?: ManagedCertInfo; error?: string }>('/api/agent/certs', {
      method: 'POST',
      body: JSON.stringify({
        domain,
        email: issueEmail.value.trim() || undefined,
      }),
    });
    if (!res.success) {
      emit('flash', res.error || 'DNS-01 证书签发失败', true);
      return;
    }
    issueDomain.value = '';
    emit('flash', `DNS-01 证书签发成功：${res.cert?.domain || domain}，可立即分发至主机`);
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
    emit('flash', '请至少选择一台目标主机', true);
    return;
  }
  pushingCertDomain.value = domain;
  try {
    const res = await request<{ success: boolean; queuedCount?: number; error?: string }>(
      `/api/agent/certs/${encodeURIComponent(domain)}/push`,
      {
        method: 'POST',
        body: JSON.stringify(allOnline ? { all: true } : { workerIds: selectedPushWorkerIds.value }),
      },
    );
    if (!res.success) {
      emit('flash', res.error || '分发证书失败', true);
      return;
    }
    pushTargetDomain.value = '';
    emit('flash', `已向 ${res.queuedCount ?? 0} 台主机下发证书 ${domain}，将在下次心跳（约 5 秒内）安装并热重载`);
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
              <DialogTitle>Cloudflare 域名与 DNS-01 集中证书中心</DialogTitle>
              <p class="text-xs text-fg-muted mt-0.5">
                CF API Token 仅保存在 Master Agent 本地，不向边缘主机或前端暴露
              </p>
            </div>
          </div>
          <span
            class="px-2 py-0.5 rounded-md text-[11px] border"
            :class="
              hasCfToken
                ? 'bg-status-success-bg text-status-success border-status-success-border'
                : 'bg-hover text-fg-muted border-line'
            "
          >
            {{ hasCfToken ? 'CF 凭据已就绪' : 'CF 凭据未配置' }}
          </span>
        </div>
      </DialogHeader>

      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
        <div class="space-y-4 text-xs">
        <!-- Tabs -->
        <Tabs :model-value="activeTab" @update:model-value="(val) => { activeTab = val as ModalTab; }">
          <TabsList variant="modal">
            <TabsTrigger value="dns" variant="modal">
              <Cloud class="h-3.5 w-3.5" />
              DNS 管理
            </TabsTrigger>
            <TabsTrigger value="certs" variant="modal">
              <ShieldCheck class="h-3.5 w-3.5" />
              DNS-01 证书 ({{ certs.length }})
            </TabsTrigger>
            <TabsTrigger value="credentials" variant="modal">
              <KeyRound class="h-3.5 w-3.5" />
              CF 凭据设置
            </TabsTrigger>
          </TabsList>
        </Tabs>

        <!-- TAB 1: DNS Management -->
        <div v-if="activeTab === 'dns'" class="space-y-4">
          <div
            v-if="!hasCfToken && !loadingInitial"
            class="modal-section-card rounded-md p-3.5 flex flex-wrap items-center justify-between gap-3"
          >
            <span class="text-fg-muted">尚未配置 Cloudflare API Token，请先完成凭据校验与保存。</span>
            <button
              type="button"
              class="inline-flex h-8 px-3 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors"
              @click="activeTab = 'credentials'"
            >
              前往配置 CF 凭据
            </button>
          </div>

          <template v-else>
            <!-- Zone Selector Toolbar -->
            <div class="flex flex-wrap items-center justify-between gap-2.5">
              <div class="flex items-center gap-2 flex-1 min-w-[220px] max-w-md">
                <span class="text-fg-muted shrink-0">域名 Zone</span>
                <Select
                  :model-value="selectedZoneId || undefined"
                  :disabled="loadingZones || zones.length === 0"
                  @update:model-value="(val) => { selectedZoneId = String(val ?? ''); }"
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
                  type="button"
                  class="inline-flex h-8 px-3 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50"
                  :disabled="loadingZones || loadingRecords"
                  @click="loadZones"
                >
                  <RefreshCw class="h-3.5 w-3.5" :class="loadingZones || loadingRecords ? 'animate-spin' : ''" />
                  刷新记录
                </button>
                <button
                  type="button"
                  class="inline-flex h-8 px-3 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors disabled:opacity-50"
                  :disabled="!selectedZoneId"
                  @click="openCreateRecordForm"
                >
                  <Plus class="h-3.5 w-3.5" />
                  添加记录
                </button>
              </div>
            </div>

            <!-- Quick Bind Host Bar -->
            <div class="modal-section-card rounded-md p-3.5 space-y-2.5">
              <div class="flex flex-wrap items-center justify-between gap-2">
                <span class="font-semibold text-fg">一键绑定主机 DNS 解析</span>
                <span class="text-[11px] text-fg-muted">自动根据主机公网地址创建 A / AAAA / CNAME 记录</span>
              </div>
              <div class="grid grid-cols-1 md:grid-cols-12 gap-2.5 items-center">
                <div class="md:col-span-4">
                  <Select
                    :model-value="bindWorkerId || undefined"
                    @update:model-value="(val) => { bindWorkerId = String(val ?? ''); }"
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
                    type="text"
                    placeholder="前缀如 us1（留空为根域名 @）"
                    class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                  />
                  <span v-if="selectedZone" class="text-[11px] font-mono text-fg-muted shrink-0">
                    .{{ selectedZone.name }}
                  </span>
                </div>
                <div class="md:col-span-2">
                  <label class="inline-flex items-center gap-2.5 cursor-pointer select-none">
                    <Switch v-model="bindProxied" />
                    <span class="text-xs sm:text-sm font-medium text-fg-muted whitespace-nowrap shrink-0">小黄云</span>
                  </label>
                </div>
                <button
                  type="button"
                  class="md:col-span-2 inline-flex h-8 px-3 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors disabled:opacity-50"
                  :disabled="bindingHost || !selectedZoneId || workers.length === 0"
                  @click="quickBindWorkerDns"
                >
                  {{ bindingHost ? '绑定中...' : '一键绑定' }}
                </button>
              </div>
            </div>

            <!-- Add / Edit Record Form -->
            <div v-if="showRecordForm" class="modal-section-card rounded-md p-3.5 space-y-3">
              <div class="flex items-center justify-between">
                <span class="font-semibold text-fg">{{ editingRecordId ? '编辑 DNS 记录' : '新增 DNS 记录' }}</span>
                <button
                  type="button"
                  class="inline-flex h-7 px-2.5 items-center justify-center whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
                  @click="showRecordForm = false; editingRecordId = ''"
                >
                  取消
                </button>
              </div>
              <div class="grid grid-cols-1 sm:grid-cols-12 gap-2.5 items-center">
                <div class="sm:col-span-2">
                  <Select
                    :model-value="recordForm.type"
                    @update:model-value="(val) => { recordForm.type = String(val) as typeof recordForm.type; }"
                  >
                    <SelectTrigger size="sm">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem v-for="opt in DNS_TYPE_OPTIONS" :key="opt.value" :value="opt.value">
                        {{ opt.label }}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                </div>
                <input
                  v-model="recordForm.name"
                  type="text"
                  placeholder="记录名称（如 sub.example.com）"
                  class="sm:col-span-4 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                />
                <input
                  v-model="recordForm.content"
                  type="text"
                  placeholder="记录值（IP / 目标域名 / TXT）"
                  class="sm:col-span-4 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                />
                <input
                  v-model.number="recordForm.ttl"
                  type="number"
                  min="1"
                  placeholder="TTL (1=自动)"
                  class="sm:col-span-2 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                />
              </div>
              <div class="flex flex-wrap items-center justify-between gap-2">
                <label v-if="recordForm.type !== 'TXT'" class="inline-flex items-center gap-2.5 cursor-pointer select-none">
                  <Switch v-model="recordForm.proxied" />
                  <span class="text-xs sm:text-sm font-medium text-fg-muted whitespace-nowrap shrink-0">开启 Cloudflare 代理（小黄云）</span>
                </label>
                <span v-else class="text-fg-muted">TXT 记录不支持小黄云代理</span>
                <button
                  type="button"
                  class="inline-flex h-8 px-4 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors disabled:opacity-50"
                  :disabled="savingRecord"
                  @click="saveDnsRecord"
                >
                  {{ savingRecord ? '保存中...' : '保存记录' }}
                </button>
              </div>
            </div>

            <!-- DNS Records Table -->
            <div class="modal-section-card rounded-md overflow-hidden">
              <div class="overflow-x-auto">
                <div v-if="loadingRecords && records.length === 0" class="p-4 text-fg-muted">
                  正在拉取 Cloudflare DNS 记录...
                </div>
                <div v-else-if="records.length === 0" class="p-4 text-fg-muted">
                  当前域名下暂无 A / AAAA / CNAME / TXT 记录。
                </div>
                <table v-else class="w-full text-left border-collapse">
                  <thead>
                    <tr class="border-b border-line bg-inset/50 text-fg-muted">
                      <th class="py-2 px-3 font-medium">类型</th>
                      <th class="py-2 px-3 font-medium">名称</th>
                      <th class="py-2 px-3 font-medium">内容</th>
                      <th class="py-2 px-3 font-medium">TTL</th>
                      <th class="py-2 px-3 font-medium">小黄云</th>
                      <th class="py-2 px-3 font-medium text-right">操作</th>
                    </tr>
                  </thead>
                  <tbody>
                    <tr v-for="rec in records" :key="rec.id || `${rec.type}-${rec.name}`" class="border-b border-line/50 last:border-0 hover:bg-hover/40 transition-colors">
                      <td class="py-2.5 px-3">
                        <span class="px-1.5 py-0.5 rounded-md border border-line bg-hover font-mono text-[11px] text-fg">
                          {{ rec.type }}
                        </span>
                      </td>
                      <td class="py-2.5 px-3 font-mono text-fg">{{ rec.name }}</td>
                      <td class="py-2.5 px-3 font-mono text-fg-muted max-w-[220px] truncate" :title="hideIp && (rec.type === 'A' || rec.type === 'AAAA') ? '已隐藏 IP' : rec.content">
                        {{ formatRecordContent(rec) }}
                      </td>
                      <td class="py-2.5 px-3 font-mono text-fg-muted">
                        {{ rec.ttl === 1 ? 'Auto' : rec.ttl }}
                      </td>
                      <td class="py-2.5 px-3">
                        <Switch
                          v-if="rec.type !== 'TXT'"
                          :model-value="Boolean(rec.proxied)"
                          :disabled="busyRecordId === rec.id"
                          @update:model-value="(val) => toggleRecordProxied(rec, Boolean(val))"
                        />
                        <span v-else class="text-fg-muted">-</span>
                      </td>
                      <td class="py-2.5 px-3 text-right whitespace-nowrap space-x-1.5">
                        <button
                          type="button"
                          class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
                          @click="openEditRecordForm(rec)"
                        >
                          编辑
                        </button>
                        <button
                          type="button"
                          class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-status-danger hover:border-status-danger-border hover:bg-status-danger-bg transition-colors disabled:opacity-50"
                          :disabled="busyRecordId === rec.id"
                          @click="deleteDnsRecord(rec)"
                        >
                          删除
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
        <div v-else-if="activeTab === 'certs'" class="space-y-4">
          <div class="modal-section-card rounded-md p-3.5 space-y-2.5">
            <div class="flex flex-wrap items-center justify-between gap-2">
              <span class="font-semibold text-fg">一键签发 ACME DNS-01 证书（支持泛域名）</span>
              <span class="text-[11px] text-fg-muted">无需开放 80 端口，不受小黄云代理与 NAT 限制</span>
            </div>
            <div class="grid grid-cols-1 sm:grid-cols-12 gap-2.5">
              <input
                v-model="issueDomain"
                type="text"
                placeholder="域名或泛域名，如 *.example.com"
                class="sm:col-span-5 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
              />
              <input
                v-model="issueEmail"
                type="email"
                placeholder="ACME 通知邮箱（可选）"
                class="sm:col-span-4 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
              />
              <button
                type="button"
                class="sm:col-span-3 inline-flex h-8 px-3 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors disabled:opacity-50"
                :disabled="issuingCert || !hasCfToken"
                @click="issueDns01Cert"
              >
                {{ issuingCert ? '签发中（约 20s）...' : '一键签发 DNS-01 证书' }}
              </button>
            </div>
            <div v-if="!hasCfToken" class="callout-warning">
              请先在「CF 凭据设置」中保存有效的 Cloudflare API Token，再签发 DNS-01 证书。
            </div>
          </div>

          <div class="space-y-2">
            <div class="flex items-center justify-between">
              <h4 class="font-semibold text-fg">Master 托管证书列表（自动每 12h 巡检续期并重新分发）</h4>
              <button
                type="button"
                class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50"
                :disabled="loadingCerts"
                @click="loadMasterCerts"
              >
                <RefreshCw class="h-3 w-3" :class="loadingCerts ? 'animate-spin' : ''" />
                刷新
              </button>
            </div>

            <div v-if="certs.length === 0" class="modal-section-card rounded-md p-4 text-fg-muted">
              暂无 Master 集中签发的 DNS-01 证书。签发后可一键推送到任意节点（写入 <code class="px-1 py-0.5 rounded bg-hover">./certs/</code> 并热重载）。
            </div>

            <div v-else class="space-y-2.5">
              <div
                v-for="c in certs"
                :key="c.domain"
                class="modal-section-card rounded-md p-3.5 space-y-2.5"
              >
                <div class="flex flex-wrap items-center justify-between gap-2">
                  <div class="flex flex-wrap items-center gap-2">
                    <span class="font-mono font-semibold text-fg">{{ c.domain }}</span>
                    <span class="px-2 py-0.5 rounded-md text-[11px]" :class="getDaysBadgeClass(c.daysLeft)">
                      剩余 {{ c.daysLeft }} 天
                    </span>
                    <span v-if="c.issuer" class="text-[11px] text-fg-muted font-mono">
                      {{ c.issuer }}
                    </span>
                    <span
                      v-if="c.targetWorkerIds && c.targetWorkerIds.length > 0"
                      class="text-[11px] text-fg-muted"
                    >
                      · 已绑定 {{ c.targetWorkerIds.map(workerNameById).join(', ') }}
                    </span>
                  </div>
                  <button
                    type="button"
                    class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors"
                    @click="togglePushPanel(c)"
                  >
                    <Send class="h-3 w-3" />
                    {{ pushTargetDomain === c.domain ? '收起分发' : '分发至主机' }}
                  </button>
                </div>

                <!-- Push Target Selector -->
                <div
                  v-if="pushTargetDomain === c.domain"
                  class="rounded-md modal-inset-surface p-3.5 space-y-2.5"
                >
                  <div class="flex flex-wrap items-center justify-between gap-2">
                    <span class="text-fg-muted">选择目标主机（仅分发证书与私钥 PEM，不下发 CF Token）：</span>
                    <button
                      type="button"
                      class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors disabled:opacity-50"
                      :disabled="pushingCertDomain === c.domain || onlineWorkers.length === 0"
                      @click="pushCertToWorkers(c.domain, true)"
                    >
                      一键分发至全部在线主机 ({{ onlineWorkers.length }})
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
                      <span class="text-[10px]" :class="wk.online ? 'text-status-success' : 'text-fg-muted'">
                        ({{ wk.online ? '在线' : '离线' }})
                      </span>
                    </label>
                  </div>
                  <div class="flex justify-end">
                    <button
                      type="button"
                      class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors disabled:opacity-50"
                      :disabled="pushingCertDomain === c.domain || selectedPushWorkerIds.length === 0"
                      @click="pushCertToWorkers(c.domain, false)"
                    >
                      {{ pushingCertDomain === c.domain ? '下发中...' : `推送至所选 (${selectedPushWorkerIds.length})` }}
                    </button>
                  </div>
                </div>
              </div>
            </div>
          </div>
        </div>

        <!-- TAB 3: Cloudflare Credentials -->
        <div v-else class="space-y-4">
          <div class="modal-section-card rounded-md p-3.5 space-y-2">
            <h4 class="font-semibold text-fg">安全与最小权限说明</h4>
            <ul class="list-disc pl-4 space-y-1 text-fg-muted">
              <li>
                请在 Cloudflare 控制台创建自定义 API Token，仅授予
                <code class="px-1 py-0.5 rounded bg-hover text-fg">Zone:Read</code> +
                <code class="px-1 py-0.5 rounded bg-hover text-fg">DNS:Edit</code> 权限。
              </li>
              <li>
                该 Token 仅保存在 Master Agent 本地状态文件中，绝不下发至边缘 Worker，也不存储在 MiSub D1 或浏览器端，且保存后永不回显明文。
              </li>
            </ul>
          </div>

          <div class="space-y-3">
            <label class="block space-y-1">
              <span class="text-fg-muted">Cloudflare API Token</span>
              <input
                v-model="cfTokenInput"
                type="password"
                autocomplete="off"
                :placeholder="hasCfToken ? '已保存有效 Token（如需更换请重新输入，留空不回显）' : '粘贴具有 Zone:Read + DNS:Edit 权限的 API Token'"
                class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
              />
            </label>
            <div class="flex flex-wrap items-center justify-between gap-2">
              <button
                v-if="hasCfToken"
                type="button"
                class="inline-flex h-8 px-3 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-status-danger-border bg-transparent text-xs font-medium text-status-danger hover:bg-status-danger-bg transition-colors disabled:opacity-50"
                :disabled="savingToken"
                @click="clearCloudflareToken"
              >
                <Trash2 class="h-3.5 w-3.5" />
                清除已保存凭据
              </button>
              <span v-else />
              <button
                type="button"
                class="inline-flex h-8 px-4 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors disabled:opacity-50"
                :disabled="savingToken"
                @click="saveCloudflareToken"
              >
                {{ savingToken ? '校验并保存中...' : '测试并保存' }}
              </button>
            </div>
          </div>
        </div>
        </div>
      </div>

      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)">关闭</Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>

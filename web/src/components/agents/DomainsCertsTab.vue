<script lang="ts" setup>
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import { useRouter } from 'vue-router';
import {
  AlertTriangle,
  Cloud,
  KeyRound,
  Link2,
  Loader2,
  Plus,
  RefreshCw,
  Search,
  Send,
  ShieldCheck,
  Trash2,
  Upload,
} from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { confirmAction } from '@/composables/useConfirm.js';
import {
  deleteAgentCert,
  deleteAgentCloudflareDns,
  fetchAgentCerts,
  fetchAgentCloudflareDns,
  fetchAgentCloudflareZones,
  fetchAgentDnsProviders,
  issueWorkerCert,
  renewAgentCert,
  saveAgentCloudflareDns,
} from '@/lib/agent-api.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { DropdownMenuItem } from '@/components/ui/dropdown-menu/index.js';
import MoreActionsMenu from '@/components/shared/MoreActionsMenu.vue';
import CertEditorModal from './modals/CertEditorModal.vue';
import CertPushModal from './modals/CertPushModal.vue';
import DnsProvidersModal from './modals/DnsProvidersModal.vue';
import DnsRecordModal from './modals/DnsRecordModal.vue';
import { BLURRED_IP_CLASS } from './constants.js';
import type { CloudflareDnsRecord, CloudflareZone, DnsProviderInfo, ManagedCertInfo, WorkerInfo } from './types.js';
import { buildPanelPath } from '@/utils/panel-path.js';

type DomainsSubTab = 'dns' | 'certs';
type CertKind = 'dns' | 'custom' | 'worker';
type CertFilter = 'all' | CertKind;

interface UnifiedCertRow {
  id: string;
  kind: CertKind;
  domain: string;
  domains: string[];
  issuer: string;
  notAfter?: string;
  daysLeft: number;
  autoRenew: boolean;
  dnsProviderId?: string;
  dnsProviderName?: string;
  lastError?: string;
  targetWorkerIds: string[];
  workerOnlyWorkerId?: string;
  workerOnlyEmail?: string;
  rawManagedCert?: ManagedCertInfo;
}

const props = withDefaults(
  defineProps<{
    workers: WorkerInfo[];
    hideIp?: boolean;
    subTab?: DomainsSubTab;
  }>(),
  {
    hideIp: false,
    subTab: 'certs',
  },
);

const emit = defineEmits<{
  'update:subTab': [value: DomainsSubTab];
  'refresh-workers': [];
  flash: [message: string, isError?: boolean];
}>();

const { t } = useI18n();
const router = useRouter();

const activeTab = ref<DomainsSubTab>(props.subTab);

watch(
  () => props.subTab,
  (val) => {
    if (val && val !== activeTab.value) {
      activeTab.value = val;
    }
  },
);

function setActiveTab(target: DomainsSubTab) {
  activeTab.value = target;
  emit('update:subTab', target);
}

function subTabBtnClass(target: DomainsSubTab): string {
  return activeTab.value === target ? 'bg-surface text-fg font-semibold shadow-xs' : 'text-fg-muted hover:text-fg';
}

const dnsProviders = ref<DnsProviderInfo[]>([]);
const selectedProviderId = ref('');
const hasCfToken = computed(() => dnsProviders.value.length > 0);
const loadingInitial = ref(true);
const statusLoaded = ref(false);
const certsLoaded = ref(false);
let loadSeq = 0;
let recordsLoadSeq = 0;
let unmounted = false;
let delayedWorkerRefreshTimer: ReturnType<typeof setTimeout> | null = null;

// DNS records state
const zones = ref<CloudflareZone[]>([]);
const selectedZoneId = ref('');
const loadingZones = ref(false);
const records = ref<CloudflareDnsRecord[]>([]);
const loadingRecords = ref(false);
const busyRecordId = ref('');

// Certificate state & filters
const certs = ref<ManagedCertInfo[]>([]);
const loadingCerts = ref(false);
const searchQuery = ref('');
const certFilter = ref<CertFilter>('all');
const busyCertDomain = ref('');

// Modal state
const certEditorOpen = ref(false);
const certEditorMode = ref<'auto' | 'custom'>('auto');
const certReplaceDomain = ref('');

const certPushOpen = ref(false);
const certPushTarget = ref<ManagedCertInfo | null>(null);

const dnsModalOpen = ref(false);
const dnsModalMode = ref<'quick-bind' | 'record'>('record');
const editingDnsRecord = ref<CloudflareDnsRecord | null>(null);

const dnsProvidersModalOpen = ref(false);

const providerOptions = computed(() =>
  dnsProviders.value.map((p) => ({
    value: p.id,
    label: `${p.name}${p.isDefault ? ` (${t('agents.modals.cloudflare.providerDefaultBadge')})` : ''}`,
  })),
);

const activeProviderId = computed(() => selectedProviderId.value || undefined);

const zoneOptions = computed(() => zones.value.map((z) => ({ value: z.id, label: `${z.name} (${z.status})` })));

const selectedZone = computed(() => zones.value.find((z) => z.id === selectedZoneId.value) || null);

const unifiedCerts = computed<UnifiedCertRow[]>(() => {
  const rows: UnifiedCertRow[] = [];
  const masterCoveredDomains = new Set<string>();

  for (const c of certs.value) {
    const kind: CertKind = c.method === 'custom' ? 'custom' : 'dns';
    const domainList = c.domains && c.domains.length > 0 ? c.domains : [c.domain];
    masterCoveredDomains.add(c.domain);
    for (const d of domainList) {
      masterCoveredDomains.add(d);
    }
    rows.push({
      id: `master:${c.domain}`,
      kind,
      domain: c.domain,
      domains: domainList,
      issuer: c.issuer || '',
      notAfter: c.notAfter,
      daysLeft: c.daysLeft,
      autoRenew: typeof c.autoRenew === 'boolean' ? c.autoRenew : kind !== 'custom',
      dnsProviderId: c.dnsProviderId,
      dnsProviderName: c.dnsProviderName,
      lastError: c.lastError,
      targetWorkerIds: c.targetWorkerIds ? [...c.targetWorkerIds] : [],
      rawManagedCert: c,
    });
  }

  const workerCertMap = new Map<string, UnifiedCertRow>();
  for (const wk of props.workers) {
    for (const wc of wk.certs || []) {
      if (masterCoveredDomains.has(wc.domain)) {
        continue;
      }
      const existing = workerCertMap.get(wc.domain);
      if (existing) {
        if (!existing.targetWorkerIds.includes(wk.id)) {
          existing.targetWorkerIds.push(wk.id);
        }
        continue;
      }
      const domainList = wc.dnsNames && wc.dnsNames.length > 0 ? wc.dnsNames : [wc.domain];
      workerCertMap.set(wc.domain, {
        id: `worker:${wc.domain}`,
        kind: 'worker',
        domain: wc.domain,
        domains: domainList,
        issuer: wc.issuer || '',
        notAfter: wc.notAfter,
        daysLeft: wc.daysLeft,
        autoRenew: true,
        targetWorkerIds: [wk.id],
        workerOnlyWorkerId: wk.id,
      });
    }
  }

  const workerRows = Array.from(workerCertMap.values()).sort((a, b) => a.domain.localeCompare(b.domain));
  return [...rows, ...workerRows];
});

const filteredCerts = computed(() => {
  const q = searchQuery.value.trim().toLowerCase();
  return unifiedCerts.value.filter((row) => {
    if (certFilter.value !== 'all' && row.kind !== certFilter.value) {
      return false;
    }
    if (!q) return true;
    const workerNames = row.targetWorkerIds.map(workerNameById).join(' ');
    const hay =
      `${row.domain} ${row.domains.join(' ')} ${row.issuer} ${row.dnsProviderName || ''} ${workerNames}`.toLowerCase();
    return hay.includes(q);
  });
});

const certFilterCounts = computed(() => ({
  all: unifiedCerts.value.length,
  dns: unifiedCerts.value.filter((r) => r.kind === 'dns').length,
  custom: unifiedCerts.value.filter((r) => r.kind === 'custom').length,
  worker: unifiedCerts.value.filter((r) => r.kind === 'worker').length,
}));

function isIpRecord(rec: CloudflareDnsRecord): boolean {
  return rec.type === 'A' || rec.type === 'AAAA';
}

function workerNameById(id: string): string {
  return props.workers.find((w) => w.id === id)?.name || id;
}

function formatExpiryDate(iso?: string): string {
  if (!iso) return '';
  const idx = iso.indexOf('T');
  return idx > 0 ? iso.slice(0, idx) : iso;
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

function getKindBadgeClass(kind: CertKind): string {
  if (kind === 'dns') {
    return 'bg-status-success-bg/70 text-status-success border border-status-success-border';
  }
  if (kind === 'custom') {
    return 'bg-active text-fg border border-line-strong';
  }
  return 'bg-hover text-fg-muted border border-line';
}

function getKindLabel(kind: CertKind): string {
  if (kind === 'dns') return t('agents.modals.cloudflare.methodDns');
  if (kind === 'custom') return t('agents.modals.cloudflare.methodCustom');
  return t('agents.modals.cloudflare.methodWorkerLocal');
}

function scheduleDelayedWorkerRefresh() {
  if (delayedWorkerRefreshTimer) {
    clearTimeout(delayedWorkerRefreshTimer);
  }
  delayedWorkerRefreshTimer = setTimeout(() => {
    delayedWorkerRefreshTimer = null;
    if (!unmounted) {
      emit('refresh-workers');
    }
  }, 3000);
}

function reconcileSelectedProvider() {
  const list = dnsProviders.value;
  if (list.length === 0) {
    selectedProviderId.value = '';
    return;
  }
  if (selectedProviderId.value && list.some((p) => p.id === selectedProviderId.value)) {
    return;
  }
  const def = list.find((p) => p.isDefault) || list[0];
  selectedProviderId.value = def.id;
}

async function loadDnsProviders(seq: number = loadSeq): Promise<boolean> {
  try {
    const res = await fetchAgentDnsProviders<{ success: boolean; providers?: DnsProviderInfo[] }>();
    if (seq !== loadSeq || unmounted) return false;
    dnsProviders.value = Array.isArray(res.providers) ? res.providers : [];
    reconcileSelectedProvider();
    return dnsProviders.value.length > 0;
  } catch {
    if (seq !== loadSeq || unmounted) return false;
    dnsProviders.value = [];
    selectedProviderId.value = '';
    return false;
  }
}

async function loadZones(seq?: number) {
  const targetSeq = typeof seq === 'number' ? seq : loadSeq;
  if (!hasCfToken.value) {
    if (targetSeq === loadSeq && !unmounted) {
      zones.value = [];
      records.value = [];
    }
    return;
  }
  const providerId = activeProviderId.value;
  loadingZones.value = true;
  try {
    const res = await fetchAgentCloudflareZones<{ success: boolean; zones?: CloudflareZone[]; error?: string }>(
      providerId,
    );
    if (targetSeq !== loadSeq || unmounted || providerId !== activeProviderId.value) return;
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
    if (targetSeq === loadSeq && !unmounted && providerId === activeProviderId.value) {
      emit('flash', err instanceof Error ? err.message : String(err), true);
    }
  } finally {
    if (targetSeq === loadSeq && !unmounted) {
      loadingZones.value = false;
    }
  }
}

async function loadRecords(zoneId: string, seq?: number) {
  const targetSeq = typeof seq === 'number' ? seq : loadSeq;
  const reqSeq = ++recordsLoadSeq;
  const providerId = activeProviderId.value;
  if (!zoneId || !hasCfToken.value) {
    if (targetSeq === loadSeq && reqSeq === recordsLoadSeq && !unmounted && selectedZoneId.value === zoneId) {
      records.value = [];
    }
    if (targetSeq === loadSeq && reqSeq === recordsLoadSeq && !unmounted) {
      loadingRecords.value = false;
    }
    return;
  }
  loadingRecords.value = true;
  try {
    const res = await fetchAgentCloudflareDns<{ success: boolean; records?: CloudflareDnsRecord[]; error?: string }>(
      zoneId,
      providerId,
    );
    if (
      targetSeq !== loadSeq ||
      reqSeq !== recordsLoadSeq ||
      unmounted ||
      selectedZoneId.value !== zoneId ||
      providerId !== activeProviderId.value
    ) {
      return;
    }
    records.value = Array.isArray(res.records) ? res.records : [];
  } catch (err) {
    if (
      targetSeq === loadSeq &&
      reqSeq === recordsLoadSeq &&
      !unmounted &&
      selectedZoneId.value === zoneId &&
      providerId === activeProviderId.value
    ) {
      emit('flash', err instanceof Error ? err.message : String(err), true);
    }
  } finally {
    if (targetSeq === loadSeq && reqSeq === recordsLoadSeq && !unmounted) {
      loadingRecords.value = false;
    }
  }
}

async function loadMasterCerts(seq?: number) {
  const targetSeq = typeof seq === 'number' ? seq : loadSeq;
  loadingCerts.value = true;
  try {
    const res = await fetchAgentCerts<{ success: boolean; certs?: ManagedCertInfo[] }>();
    if (targetSeq !== loadSeq || unmounted) return;
    certs.value = Array.isArray(res.certs) ? res.certs : [];
  } catch (err) {
    if (targetSeq === loadSeq && !unmounted) {
      emit('flash', err instanceof Error ? err.message : String(err), true);
    }
  } finally {
    if (targetSeq === loadSeq && !unmounted) {
      certsLoaded.value = true;
      loadingCerts.value = false;
    }
  }
}

async function initTab() {
  const seq = ++loadSeq;
  recordsLoadSeq += 1;
  loadingInitial.value = true;
  statusLoaded.value = false;
  certsLoaded.value = false;
  dnsProviders.value = [];
  selectedProviderId.value = '';
  loadingZones.value = false;
  loadingRecords.value = false;
  zones.value = [];
  records.value = [];
  selectedZoneId.value = '';
  certs.value = [];
  try {
    const [configured] = await Promise.all([loadDnsProviders(seq), loadMasterCerts(seq)]);
    if (seq !== loadSeq || unmounted) return;
    statusLoaded.value = true;
    if (configured) {
      void loadZones(seq);
    }
  } finally {
    if (seq === loadSeq && !unmounted) {
      loadingInitial.value = false;
    }
  }
}

onMounted(() => {
  unmounted = false;
  void initTab();
});

onUnmounted(() => {
  unmounted = true;
  loadSeq += 1;
  recordsLoadSeq += 1;
  if (delayedWorkerRefreshTimer) {
    clearTimeout(delayedWorkerRefreshTimer);
    delayedWorkerRefreshTimer = null;
  }
});

defineExpose({
  refresh: initTab,
});

function handleProviderSelect(providerId: string) {
  if (!providerId || providerId === selectedProviderId.value) return;
  recordsLoadSeq += 1;
  selectedProviderId.value = providerId;
  selectedZoneId.value = '';
  zones.value = [];
  records.value = [];
  void loadZones();
}

function handleZoneSelect(zoneId: string) {
  if (!zoneId || zoneId === selectedZoneId.value) return;
  recordsLoadSeq += 1;
  selectedZoneId.value = zoneId;
  records.value = [];
  void loadRecords(zoneId);
}

async function handleProvidersChanged() {
  const seq = loadSeq;
  const prevProviderId = selectedProviderId.value;
  const ok = await loadDnsProviders(seq);
  if (seq !== loadSeq || unmounted) return;
  void loadMasterCerts(seq);
  if (!ok) {
    zones.value = [];
    records.value = [];
    selectedZoneId.value = '';
    return;
  }
  if (selectedProviderId.value !== prevProviderId || zones.value.length === 0) {
    selectedZoneId.value = '';
    zones.value = [];
    records.value = [];
    void loadZones(seq);
  }
}

function goToCloudflareSettings() {
  void router.push({ path: buildPanelPath('/settings'), query: { tab: 'service', focus: 'cloudflare' } });
}

function openAddCertModal(mode: 'auto' | 'custom' = 'auto') {
  certReplaceDomain.value = '';
  certEditorMode.value = mode;
  certEditorOpen.value = true;
}

function openReplaceCertModal(domain: string) {
  certReplaceDomain.value = domain;
  certEditorMode.value = 'custom';
  certEditorOpen.value = true;
}

function openPushModal(cert?: ManagedCertInfo) {
  if (!cert) return;
  certPushTarget.value = cert;
  certPushOpen.value = true;
}

function openQuickBindModal() {
  editingDnsRecord.value = null;
  dnsModalMode.value = 'quick-bind';
  dnsModalOpen.value = true;
}

function openCreateRecordModal() {
  editingDnsRecord.value = null;
  dnsModalMode.value = 'record';
  dnsModalOpen.value = true;
}

function openEditRecordModal(rec: CloudflareDnsRecord) {
  editingDnsRecord.value = rec;
  dnsModalMode.value = 'record';
  dnsModalOpen.value = true;
}

async function handleCertSaved(savedCert?: ManagedCertInfo | null) {
  await loadMasterCerts();
  if ((savedCert?.targetWorkerIds?.length ?? 0) > 0) {
    scheduleDelayedWorkerRefresh();
  }
}

function handleCertPushed() {
  void loadMasterCerts();
  scheduleDelayedWorkerRefresh();
}

function handleWorkerCertIssued() {
  scheduleDelayedWorkerRefresh();
}

async function handleRenewCert(domain: string) {
  busyCertDomain.value = domain;
  try {
    const res = await renewAgentCert<{ success: boolean; queuedCount?: number; error?: string }>(domain);
    if (!res.success) {
      emit('flash', res.error || t('agents.modals.cloudflare.renewFailed'), true);
      await loadMasterCerts();
      return;
    }
    emit('flash', t('agents.modals.cloudflare.renewSuccess', { domain }));
    await loadMasterCerts();
    if ((res.queuedCount ?? 0) > 0) {
      scheduleDelayedWorkerRefresh();
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
    await loadMasterCerts();
  } finally {
    busyCertDomain.value = '';
  }
}

async function handleDeleteCert(domain: string) {
  const confirmed = await confirmAction({
    title: t('agents.modals.cloudflare.deleteConfirmTitle'),
    message: t('agents.modals.cloudflare.deleteConfirmMessage', { domain }),
    confirmText: t('agents.modals.cloudflare.deleteAction'),
    cancelText: t('agents.modals.cloudflare.cancel'),
    variant: 'danger',
  });
  if (!confirmed) return;

  busyCertDomain.value = domain;
  try {
    await deleteAgentCert(domain);
    emit('flash', t('agents.modals.cloudflare.deleteCertSuccess', { domain }));
    await loadMasterCerts();
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : t('agents.modals.cloudflare.deleteCertFailed'), true);
  } finally {
    busyCertDomain.value = '';
  }
}

async function handleReissueWorkerCert(row: UnifiedCertRow) {
  if (!row.workerOnlyWorkerId) return;
  busyCertDomain.value = row.domain;
  try {
    const res = await issueWorkerCert<{ success: boolean; error?: string }>(row.workerOnlyWorkerId, {
      domain: row.domain,
    });
    if (!res.success) {
      emit('flash', res.error || t('agents.modals.cloudflare.httpIssueFailed'), true);
      return;
    }
    emit(
      'flash',
      t('agents.modals.cloudflare.httpIssueQueued', {
        worker: workerNameById(row.workerOnlyWorkerId),
        domain: row.domain,
      }),
    );
    scheduleDelayedWorkerRefresh();
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    busyCertDomain.value = '';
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
      activeProviderId.value,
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
    await deleteAgentCloudflareDns(zoneId, rec.id, activeProviderId.value);
    emit('flash', t('agents.modals.cloudflare.recordDeleted', { name: rec.name }));
    await loadRecords(zoneId);
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    busyRecordId.value = '';
  }
}

function handleTopRefresh() {
  if (activeTab.value === 'certs') {
    void loadMasterCerts();
    emit('refresh-workers');
    return;
  }
  if (hasCfToken.value) {
    void loadZones();
  } else {
    void initTab();
  }
}
</script>

<template>
  <div class="space-y-4 text-xs">
    <!-- Top Sub-tab Switcher & Contextual Toolbar -->
    <div class="rounded-md border border-line bg-surface card-shadow p-3.5 sm:p-4 space-y-3">
      <div
        :class="!(loadingInitial || !statusLoaded) ? 'border-b border-line pb-3' : ''"
        class="flex flex-wrap items-center justify-between gap-2.5"
      >
        <div
          class="flex w-full sm:inline-flex sm:w-auto max-w-full items-center gap-1 overflow-x-auto no-scrollbar rounded-md border border-line bg-inset p-0.5"
          data-testid="domains-subtabs"
        >
          <button
            :class="subTabBtnClass('certs')"
            class="inline-flex h-7 flex-1 sm:flex-none px-3 items-center justify-center gap-1.5 whitespace-nowrap shrink-0 rounded-sm text-xs font-medium transition-colors cursor-pointer"
            type="button"
            @click="setActiveTab('certs')"
          >
            <ShieldCheck class="h-3.5 w-3.5 shrink-0" />
            {{
              t('agents.modals.cloudflare.tabCerts', { countSuffix: certsLoaded ? ` (${unifiedCerts.length})` : '' })
            }}
          </button>
          <button
            :class="subTabBtnClass('dns')"
            class="inline-flex h-7 flex-1 sm:flex-none px-3 items-center justify-center gap-1.5 whitespace-nowrap shrink-0 rounded-sm text-xs font-medium transition-colors cursor-pointer"
            type="button"
            @click="setActiveTab('dns')"
          >
            <Cloud class="h-3.5 w-3.5 shrink-0" />
            {{ t('agents.modals.cloudflare.tabDns') }}
          </button>
        </div>

        <div class="flex items-center gap-2 ml-auto">
          <span
            v-if="loadingInitial || !statusLoaded"
            class="inline-flex items-center gap-1.5 px-2 py-0.5 rounded-md text-[11px] border bg-hover text-fg-muted border-line"
          >
            <Loader2 class="h-3 w-3 animate-spin" />
            {{ t('agents.modals.cloudflare.checkingToken') }}
          </span>
          <span
            v-else-if="activeTab === 'dns'"
            :class="
              hasCfToken
                ? 'bg-status-success-bg text-status-success border-status-success-border'
                : 'bg-hover text-fg-muted border-line'
            "
            class="px-2 py-0.5 rounded-md text-[11px] border"
          >
            {{ hasCfToken ? t('agents.modals.cloudflare.tokenReady') : t('agents.modals.cloudflare.tokenMissing') }}
          </span>

          <button
            v-if="!(loadingInitial || !statusLoaded)"
            class="inline-flex h-8 px-2.5 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors cursor-pointer"
            data-testid="manage-dns-providers-btn"
            type="button"
            @click="dnsProvidersModalOpen = true"
          >
            <KeyRound class="h-3.5 w-3.5" />
            <span class="hidden sm:inline">{{
              dnsProviders.length > 0
                ? t('agents.modals.cloudflare.providersCountBtn', { count: dnsProviders.length })
                : t('agents.modals.cloudflare.manageProvidersBtn')
            }}</span>
          </button>

          <button
            v-if="!(loadingInitial || !statusLoaded)"
            :aria-label="t('agents.modals.cloudflare.refreshCerts')"
            :disabled="loadingCerts || loadingZones || loadingRecords"
            class="inline-flex h-8 px-2.5 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50 cursor-pointer"
            type="button"
            @click="handleTopRefresh"
          >
            <RefreshCw
              :class="loadingCerts || loadingZones || loadingRecords ? 'animate-spin' : ''"
              class="h-3.5 w-3.5"
            />
            <span class="hidden sm:inline">{{ t('agents.modals.cloudflare.refreshCerts') }}</span>
          </button>

          <button
            v-if="!(loadingInitial || !statusLoaded) && activeTab === 'certs'"
            class="inline-flex h-8 px-3 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors cursor-pointer"
            data-testid="add-cert-btn"
            type="button"
            @click="openAddCertModal('auto')"
          >
            <Plus class="h-3.5 w-3.5" />
            {{ t('agents.modals.cloudflare.addCertBtn') }}
          </button>
        </div>
      </div>

      <template v-if="!(loadingInitial || !statusLoaded)">
        <!-- SUB-TAB TOOLBAR: TLS Certificates -->
        <div v-if="activeTab === 'certs'" class="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-2.5">
          <div class="relative w-full sm:w-64">
            <Search class="h-3.5 w-3.5 text-fg-muted absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
            <input
              v-model="searchQuery"
              :placeholder="t('agents.modals.cloudflare.searchCertPlaceholder')"
              class="w-full h-8 pl-8 pr-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
              type="text"
            />
          </div>

          <div
            v-if="unifiedCerts.length > 0"
            class="flex items-center gap-1 overflow-x-auto no-scrollbar"
            data-testid="cert-source-filters"
          >
            <button
              v-for="item in [
                { key: 'all' as const, label: t('agents.modals.cloudflare.filterAll'), count: certFilterCounts.all },
                { key: 'dns' as const, label: t('agents.modals.cloudflare.methodDns'), count: certFilterCounts.dns },
                {
                  key: 'custom' as const,
                  label: t('agents.modals.cloudflare.methodCustom'),
                  count: certFilterCounts.custom,
                },
                ...(certFilterCounts.worker > 0
                  ? [
                      {
                        key: 'worker' as const,
                        label: t('agents.modals.cloudflare.methodWorkerLocal'),
                        count: certFilterCounts.worker,
                      },
                    ]
                  : []),
              ]"
              :key="item.key"
              :class="
                certFilter === item.key
                  ? 'border-line-strong bg-active text-fg font-semibold'
                  : 'border-line bg-transparent text-fg-muted hover:text-fg hover:bg-hover'
              "
              class="inline-flex h-7 px-2.5 items-center gap-1 whitespace-nowrap rounded-md border text-[11px] transition-colors cursor-pointer"
              type="button"
              @click="certFilter = item.key"
            >
              <span>{{ item.label }}</span>
              <span class="font-mono text-fg-subtle">{{ item.count }}</span>
            </button>
          </div>
        </div>

        <!-- SUB-TAB TOOLBAR: DNS Records -->
        <template v-else>
          <div v-if="!hasCfToken" class="flex flex-wrap items-center justify-between gap-3">
            <span class="text-fg-muted">{{ t('agents.modals.cloudflare.missingTokenDnsHint') }}</span>
            <div class="flex flex-wrap items-center gap-2">
              <button
                class="inline-flex h-8 px-3 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors cursor-pointer"
                type="button"
                @click="dnsProvidersModalOpen = true"
              >
                <KeyRound class="h-3.5 w-3.5" />
                {{ t('agents.modals.cloudflare.addProviderBtn') }}
              </button>
              <button
                class="inline-flex h-8 px-3 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors cursor-pointer"
                type="button"
                @click="goToCloudflareSettings"
              >
                {{ t('agents.modals.cloudflare.goConfigureToken') }}
              </button>
            </div>
          </div>

          <div v-else class="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-2.5">
            <div class="flex flex-wrap items-center gap-2.5 w-full sm:flex-1">
              <div v-if="dnsProviders.length > 1" class="flex items-center gap-2 w-full sm:w-52">
                <span class="text-fg-muted shrink-0">{{ t('agents.modals.cloudflare.providerLabel') }}</span>
                <Select
                  :model-value="selectedProviderId || undefined"
                  @update:model-value="(val) => handleProviderSelect(String(val ?? ''))"
                >
                  <SelectTrigger data-testid="dns-provider-select" size="sm">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem v-for="opt in providerOptions" :key="opt.value" :value="opt.value">
                      {{ opt.label }}
                    </SelectItem>
                  </SelectContent>
                </Select>
              </div>

              <div class="flex items-center gap-2 w-full sm:flex-1 sm:min-w-52 sm:max-w-md">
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
            </div>
            <div class="flex flex-wrap items-center gap-2">
              <button
                :disabled="!selectedZoneId || workers.length === 0"
                class="inline-flex h-8 px-3 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50 cursor-pointer"
                data-testid="dns-quick-bind-btn"
                type="button"
                @click="openQuickBindModal"
              >
                <Link2 class="h-3.5 w-3.5" />
                {{ t('agents.modals.cloudflare.quickBindBtn') }}
              </button>
              <button
                :disabled="!selectedZoneId"
                class="inline-flex h-8 px-3 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors disabled:opacity-50 cursor-pointer"
                data-testid="dns-add-record-btn"
                type="button"
                @click="openCreateRecordModal"
              >
                <Plus class="h-3.5 w-3.5" />
                {{ t('agents.modals.cloudflare.addRecord') }}
              </button>
            </div>
          </div>
        </template>
      </template>
    </div>

    <!-- Loading State -->
    <div
      v-if="loadingInitial || !statusLoaded"
      class="rounded-md border border-line bg-surface card-shadow p-8 flex flex-col items-center justify-center gap-2 text-fg-muted"
      data-testid="domains-certs-loading"
    >
      <Loader2 class="h-5 w-5 animate-spin" />
      <span>{{ t('agents.modals.cloudflare.loadingInitial') }}</span>
    </div>

    <!-- SUB-TAB 1: TLS Certificates (List-First NPM Layout) -->
    <div v-else-if="activeTab === 'certs'" class="space-y-3">
      <div
        v-if="(loadingCerts || !certsLoaded) && unifiedCerts.length === 0"
        class="rounded-md border border-line bg-surface card-shadow p-6 text-center text-fg-muted"
      >
        {{ t('agents.modals.cloudflare.loadingCerts') }}
      </div>

      <!-- Empty State -->
      <div
        v-else-if="unifiedCerts.length === 0"
        class="rounded-md border border-line bg-surface card-shadow py-12 px-4 flex flex-col items-center justify-center text-center gap-3"
      >
        <div class="h-10 w-10 rounded-full border border-line bg-inset flex items-center justify-center text-fg-muted">
          <ShieldCheck class="h-5 w-5" />
        </div>
        <p class="max-w-lg text-xs text-fg-muted leading-relaxed">
          {{ t('agents.modals.cloudflare.emptyCertsPrefix') }}<code class="px-1 py-0.5 rounded bg-hover">./certs/</code
          >{{ t('agents.modals.cloudflare.emptyCertsSuffix') }}
        </p>
        <div class="flex flex-wrap items-center justify-center gap-2">
          <button
            class="inline-flex h-8 px-3.5 items-center gap-1.5 rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors cursor-pointer"
            type="button"
            @click="openAddCertModal('auto')"
          >
            <Plus class="h-3.5 w-3.5" />
            {{ t('agents.modals.cloudflare.addCertBtn') }}
          </button>
          <button
            class="inline-flex h-8 px-3 items-center gap-1.5 rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors cursor-pointer"
            type="button"
            @click="openAddCertModal('custom')"
          >
            <Upload class="h-3.5 w-3.5" />
            {{ t('agents.modals.cloudflare.modeCustom') }}
          </button>
        </div>
      </div>

      <!-- No Search Matches -->
      <div
        v-else-if="filteredCerts.length === 0"
        class="rounded-md border border-line bg-surface card-shadow p-6 text-center text-fg-muted"
      >
        {{ t('agents.modals.cloudflare.emptySearchCerts') }}
      </div>

      <template v-else>
        <!-- Desktop Table -->
        <div class="hidden md:block rounded-md border border-line bg-surface card-shadow overflow-hidden">
          <div class="overflow-x-auto">
            <table class="w-full text-left border-collapse">
              <thead>
                <tr class="border-b border-line bg-inset/60 text-[11px] text-fg-muted">
                  <th class="py-2.5 px-3 font-medium">{{ t('agents.modals.cloudflare.colDomain') }}</th>
                  <th class="py-2.5 px-3 font-medium">{{ t('agents.modals.cloudflare.colSource') }}</th>
                  <th class="py-2.5 px-3 font-medium whitespace-nowrap">
                    {{ t('agents.modals.cloudflare.colExpiry') }}
                  </th>
                  <th class="py-2.5 px-3 font-medium">{{ t('agents.modals.cloudflare.colDeployed') }}</th>
                  <th class="py-2.5 px-3 font-medium text-right whitespace-nowrap">
                    {{ t('agents.modals.cloudflare.colActions') }}
                  </th>
                </tr>
              </thead>
              <tbody>
                <tr
                  v-for="row in filteredCerts"
                  :key="row.id"
                  class="border-b border-line/60 last:border-b-0 hover:bg-hover/40 transition-colors"
                >
                  <td class="py-2.5 px-3 align-top">
                    <div class="flex flex-col gap-1">
                      <span class="font-mono font-semibold text-fg">{{ row.domain }}</span>
                      <div v-if="row.domains.length > 1" class="flex flex-wrap gap-1">
                        <span
                          v-for="san in row.domains.slice(1, 3)"
                          :key="san"
                          class="px-1.5 py-0.5 rounded border border-line bg-inset/60 font-mono text-[10px] text-fg-muted"
                        >
                          {{ san }}
                        </span>
                        <span
                          v-if="row.domains.length > 3"
                          class="px-1.5 py-0.5 rounded border border-line bg-inset/60 font-mono text-[10px] text-fg-subtle"
                        >
                          +{{ row.domains.length - 3 }}
                        </span>
                      </div>
                      <p v-if="row.lastError" class="inline-flex items-center gap-1 text-[11px] text-status-danger">
                        <AlertTriangle class="h-3 w-3 shrink-0" />
                        <span>{{ t('agents.modals.cloudflare.lastErrorLabel') }}: {{ row.lastError }}</span>
                      </p>
                    </div>
                  </td>

                  <td class="py-2.5 px-3 align-top">
                    <div class="flex flex-col gap-1">
                      <div class="flex flex-wrap items-center gap-1.5">
                        <span :class="getKindBadgeClass(row.kind)" class="px-2 py-0.5 rounded-md text-[11px] w-fit">
                          {{ getKindLabel(row.kind) }}
                        </span>
                        <span
                          v-if="row.dnsProviderName"
                          class="px-1.5 py-0.5 rounded border border-line bg-inset/60 text-[10px] text-fg-muted"
                        >
                          {{ row.dnsProviderName }}
                        </span>
                        <span class="text-[10px] text-fg-subtle">
                          {{
                            row.autoRenew
                              ? t('agents.modals.cloudflare.autoRenewOn')
                              : t('agents.modals.cloudflare.autoRenewOff')
                          }}
                        </span>
                      </div>
                      <span class="font-mono text-[11px] text-fg-muted">
                        {{ row.issuer || t('agents.modals.cloudflare.unknownIssuer') }}
                      </span>
                    </div>
                  </td>

                  <td class="py-2.5 px-3 align-top whitespace-nowrap">
                    <div class="flex flex-col gap-1">
                      <span :class="getDaysBadgeClass(row.daysLeft)" class="px-2 py-0.5 rounded-md text-[11px] w-fit">
                        {{ t('agents.modals.cloudflare.daysLeftBadge', { days: row.daysLeft }) }}
                      </span>
                      <span v-if="row.notAfter" class="font-mono text-[11px] text-fg-muted">
                        {{ formatExpiryDate(row.notAfter) }}
                      </span>
                    </div>
                  </td>

                  <td class="py-2.5 px-3 align-top">
                    <div v-if="row.targetWorkerIds.length > 0" class="flex flex-wrap gap-1">
                      <span
                        v-for="wid in row.targetWorkerIds"
                        :key="wid"
                        class="px-1.5 py-0.5 rounded border border-line bg-inset/60 text-fg text-[11px]"
                      >
                        {{ workerNameById(wid) }}
                      </span>
                    </div>
                    <span v-else class="text-fg-subtle">{{ t('agents.modals.cloudflare.noWorkersBound') }}</span>
                  </td>

                  <td class="py-2.5 px-3 align-top text-right whitespace-nowrap">
                    <div v-if="row.kind !== 'worker'" class="inline-flex items-center gap-1.5">
                      <button
                        :disabled="busyCertDomain === row.domain"
                        class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors disabled:opacity-50 cursor-pointer"
                        type="button"
                        @click="openPushModal(row.rawManagedCert)"
                      >
                        <Send class="h-3 w-3" />
                        {{ t('agents.modals.cloudflare.pushToWorkers') }}
                      </button>

                      <MoreActionsMenu menu-width-class="w-36" trigger-class="h-7 w-7 border-line">
                        <template #menu>
                          <DropdownMenuItem
                            v-if="row.kind === 'dns'"
                            :disabled="busyCertDomain === row.domain"
                            @select="handleRenewCert(row.domain)"
                          >
                            <RefreshCw class="h-3.5 w-3.5" />
                            {{
                              busyCertDomain === row.domain
                                ? t('agents.modals.cloudflare.renewingCert')
                                : t('agents.modals.cloudflare.renewAction')
                            }}
                          </DropdownMenuItem>
                          <DropdownMenuItem v-if="row.kind === 'custom'" @select="openReplaceCertModal(row.domain)">
                            <Upload class="h-3.5 w-3.5" />
                            {{ t('agents.modals.cloudflare.replaceAction') }}
                          </DropdownMenuItem>
                          <DropdownMenuItem variant="destructive" @select="handleDeleteCert(row.domain)">
                            <Trash2 class="h-3.5 w-3.5" />
                            {{ t('agents.modals.cloudflare.deleteAction') }}
                          </DropdownMenuItem>
                        </template>
                      </MoreActionsMenu>
                    </div>

                    <button
                      v-else
                      :disabled="busyCertDomain === row.domain"
                      class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50 cursor-pointer"
                      type="button"
                      @click="handleReissueWorkerCert(row)"
                    >
                      <RefreshCw :class="busyCertDomain === row.domain ? 'animate-spin' : ''" class="h-3 w-3" />
                      {{ t('agents.modals.cloudflare.reissueHttpAction') }}
                    </button>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>

        <!-- Mobile Cards -->
        <div class="md:hidden space-y-2.5">
          <div
            v-for="row in filteredCerts"
            :key="row.id"
            class="rounded-md border border-line bg-surface card-shadow p-3.5 space-y-2.5"
          >
            <div class="flex items-start justify-between gap-2">
              <div class="min-w-0 space-y-1">
                <div class="font-mono font-semibold text-fg break-all">{{ row.domain }}</div>
                <div v-if="row.domains.length > 1" class="flex flex-wrap gap-1">
                  <span
                    v-for="san in row.domains.slice(1)"
                    :key="san"
                    class="px-1.5 py-0.5 rounded border border-line bg-inset/60 font-mono text-[10px] text-fg-muted"
                  >
                    {{ san }}
                  </span>
                </div>
              </div>
              <span :class="getDaysBadgeClass(row.daysLeft)" class="px-2 py-0.5 rounded-md text-[11px] shrink-0">
                {{ t('agents.modals.cloudflare.daysLeftBadge', { days: row.daysLeft }) }}
              </span>
            </div>

            <div class="flex flex-wrap items-center gap-1.5 text-[11px]">
              <span :class="getKindBadgeClass(row.kind)" class="px-2 py-0.5 rounded-md">
                {{ getKindLabel(row.kind) }}
              </span>
              <span
                v-if="row.dnsProviderName"
                class="px-1.5 py-0.5 rounded border border-line bg-inset/60 text-[10px] text-fg-muted"
              >
                {{ row.dnsProviderName }}
              </span>
              <span class="font-mono text-fg-muted">
                {{ row.issuer || t('agents.modals.cloudflare.unknownIssuer') }}
              </span>
              <span v-if="row.notAfter" class="font-mono text-fg-subtle"> · {{ formatExpiryDate(row.notAfter) }} </span>
            </div>

            <div v-if="row.targetWorkerIds.length > 0" class="flex flex-wrap items-center gap-1">
              <span
                v-for="wid in row.targetWorkerIds"
                :key="wid"
                class="px-1.5 py-0.5 rounded border border-line bg-inset/60 text-fg text-[11px]"
              >
                {{ workerNameById(wid) }}
              </span>
            </div>

            <div v-if="row.lastError" class="callout-warning text-[11px]">
              {{ t('agents.modals.cloudflare.lastErrorLabel') }}: {{ row.lastError }}
            </div>

            <div class="flex flex-wrap items-center justify-end gap-2 pt-1 border-t border-line/60">
              <template v-if="row.kind !== 'worker'">
                <button
                  :disabled="busyCertDomain === row.domain"
                  class="inline-flex h-7 px-2.5 items-center justify-center gap-1 rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors disabled:opacity-50 cursor-pointer"
                  type="button"
                  @click="openPushModal(row.rawManagedCert)"
                >
                  <Send class="h-3 w-3" />
                  {{ t('agents.modals.cloudflare.pushToWorkers') }}
                </button>
                <button
                  v-if="row.kind === 'dns'"
                  :disabled="busyCertDomain === row.domain"
                  class="inline-flex h-7 px-2.5 items-center justify-center gap-1 rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50 cursor-pointer"
                  type="button"
                  @click="handleRenewCert(row.domain)"
                >
                  {{ t('agents.modals.cloudflare.renewAction') }}
                </button>
                <button
                  v-else
                  class="inline-flex h-7 px-2.5 items-center justify-center gap-1 rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors cursor-pointer"
                  type="button"
                  @click="openReplaceCertModal(row.domain)"
                >
                  {{ t('agents.modals.cloudflare.replaceAction') }}
                </button>
                <button
                  :disabled="busyCertDomain === row.domain"
                  class="inline-flex h-7 px-2.5 items-center justify-center gap-1 rounded-md border border-line bg-transparent text-xs font-medium text-status-danger hover:border-status-danger-border hover:bg-status-danger-bg transition-colors disabled:opacity-50 cursor-pointer"
                  type="button"
                  @click="handleDeleteCert(row.domain)"
                >
                  {{ t('agents.modals.cloudflare.deleteAction') }}
                </button>
              </template>
              <button
                v-else
                :disabled="busyCertDomain === row.domain"
                class="inline-flex h-7 px-2.5 items-center justify-center gap-1 rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50 cursor-pointer"
                type="button"
                @click="handleReissueWorkerCert(row)"
              >
                {{ t('agents.modals.cloudflare.reissueHttpAction') }}
              </button>
            </div>
          </div>
        </div>
      </template>
    </div>

    <!-- SUB-TAB 2: DNS Records (List-First Layout) -->
    <template v-else>
      <div v-if="hasCfToken" class="space-y-3">
        <div
          v-if="(loadingZones || loadingRecords) && records.length === 0"
          class="rounded-md border border-line bg-surface card-shadow p-4 text-fg-muted"
        >
          {{ t('agents.modals.cloudflare.loadingRecords') }}
        </div>
        <div
          v-else-if="records.length === 0"
          class="rounded-md border border-line bg-surface card-shadow p-4 text-fg-muted"
        >
          {{ t('agents.modals.cloudflare.emptyRecords') }}
        </div>
        <template v-else>
          <!-- Desktop DNS Table -->
          <div class="hidden md:block rounded-md border border-line bg-surface card-shadow overflow-hidden">
            <div class="overflow-x-auto">
              <table class="w-full text-left border-collapse">
                <thead>
                  <tr class="border-b border-line bg-inset/60 text-[11px] text-fg-muted">
                    <th class="py-2.5 px-3 font-medium">{{ t('agents.modals.cloudflare.colType') }}</th>
                    <th class="py-2.5 px-3 font-medium">{{ t('agents.modals.cloudflare.colName') }}</th>
                    <th class="py-2.5 px-3 font-medium">{{ t('agents.modals.cloudflare.colContent') }}</th>
                    <th class="py-2.5 px-3 font-medium">TTL</th>
                    <th class="py-2.5 px-3 font-medium">{{ t('agents.modals.cloudflare.colProxied') }}</th>
                    <th class="py-2.5 px-3 font-medium text-right">{{ t('agents.modals.cloudflare.colActions') }}</th>
                  </tr>
                </thead>
                <tbody>
                  <tr
                    v-for="rec in records"
                    :key="rec.id || `${rec.type}-${rec.name}`"
                    class="border-b border-line/60 last:border-b-0 hover:bg-hover/40 transition-colors"
                  >
                    <td class="py-2.5 px-3">
                      <span class="px-1.5 py-0.5 rounded-md border border-line bg-hover font-mono text-[11px] text-fg">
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
                        class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors cursor-pointer"
                        type="button"
                        @click="openEditRecordModal(rec)"
                      >
                        {{ t('agents.modals.cloudflare.editAction') }}
                      </button>
                      <button
                        :disabled="busyRecordId === rec.id"
                        class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-status-danger hover:border-status-danger-border hover:bg-status-danger-bg transition-colors disabled:opacity-50 cursor-pointer"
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

          <!-- Mobile DNS Cards -->
          <div class="md:hidden space-y-2.5">
            <div
              v-for="rec in records"
              :key="rec.id || `${rec.type}-${rec.name}`"
              class="rounded-md border border-line bg-surface card-shadow p-3.5 space-y-2"
            >
              <div class="flex items-center justify-between gap-2">
                <div class="flex items-center gap-2 min-w-0">
                  <span
                    class="px-1.5 py-0.5 rounded-md border border-line bg-hover font-mono text-[11px] text-fg shrink-0"
                  >
                    {{ rec.type }}
                  </span>
                  <span class="font-mono font-medium text-fg truncate">{{ rec.name }}</span>
                </div>
                <Switch
                  v-if="rec.type !== 'TXT'"
                  :disabled="busyRecordId === rec.id"
                  :model-value="Boolean(rec.proxied)"
                  @update:model-value="(val) => toggleRecordProxied(rec, Boolean(val))"
                />
              </div>

              <div class="flex items-center justify-between gap-2 text-[11px]">
                <span
                  :class="hideIp && isIpRecord(rec) ? BLURRED_IP_CLASS : ''"
                  class="font-mono text-fg-muted break-all"
                >
                  {{ rec.content }}
                </span>
                <span class="font-mono text-fg-subtle shrink-0">TTL: {{ rec.ttl === 1 ? 'Auto' : rec.ttl }}</span>
              </div>

              <div class="flex items-center justify-end gap-2 pt-1 border-t border-line/60">
                <button
                  class="inline-flex h-7 px-2.5 items-center justify-center rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors cursor-pointer"
                  type="button"
                  @click="openEditRecordModal(rec)"
                >
                  {{ t('agents.modals.cloudflare.editAction') }}
                </button>
                <button
                  :disabled="busyRecordId === rec.id"
                  class="inline-flex h-7 px-2.5 items-center justify-center rounded-md border border-line bg-transparent text-xs font-medium text-status-danger hover:border-status-danger-border hover:bg-status-danger-bg transition-colors disabled:opacity-50 cursor-pointer"
                  type="button"
                  @click="deleteDnsRecord(rec)"
                >
                  {{ t('agents.modals.cloudflare.deleteAction') }}
                </button>
              </div>
            </div>
          </div>
        </template>
      </div>
    </template>

    <CertEditorModal
      v-model:show="certEditorOpen"
      :dns-providers="dnsProviders"
      :has-cf-token="hasCfToken"
      :hide-ip="hideIp"
      :mode="certEditorMode"
      :replace-domain="certReplaceDomain"
      :workers="workers"
      @flash="(msg, isErr) => emit('flash', msg, isErr)"
      @go-settings="goToCloudflareSettings"
      @manage-providers="dnsProvidersModalOpen = true"
      @saved="handleCertSaved"
      @worker-issued="handleWorkerCertIssued"
    />

    <CertPushModal
      v-model:show="certPushOpen"
      :cert="certPushTarget"
      :workers="workers"
      @flash="(msg, isErr) => emit('flash', msg, isErr)"
      @pushed="handleCertPushed"
    />

    <DnsRecordModal
      v-model:show="dnsModalOpen"
      :editing-record="editingDnsRecord"
      :hide-ip="hideIp"
      :mode="dnsModalMode"
      :provider-id="activeProviderId"
      :workers="workers"
      :zone="selectedZone"
      @flash="(msg, isErr) => emit('flash', msg, isErr)"
      @saved="selectedZoneId && loadRecords(selectedZoneId)"
    />

    <DnsProvidersModal
      v-model:show="dnsProvidersModalOpen"
      :providers="dnsProviders"
      @changed="handleProvidersChanged"
      @flash="(msg, isErr) => emit('flash', msg, isErr)"
    />
  </div>
</template>

<script lang="ts" setup>
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import {
  Check,
  Cloud,
  Download,
  KeyRound,
  Link2,
  Loader2,
  Plus,
  RefreshCw,
  Search,
  ShieldCheck,
  SlidersHorizontal,
  Upload,
} from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { confirmAction } from '@/composables/useConfirm.js';
import {
  batchAgentCloudflareDns,
  deleteAgentCert,
  deleteAgentCloudflareDns,
  exportAgentCloudflareDns,
  fetchAgentCerts,
  fetchAgentCloudflareDns,
  fetchAgentCloudflareZones,
  fetchAgentDnsProviders,
  issueAgentWorkerCert,
  patchAgentCert,
  renewAgentCert,
  saveAgentCloudflareDns,
} from '@/lib/agent-api.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu/index.js';
import CertEditorModal from './modals/CertEditorModal.vue';
import CertPushModal from './modals/CertPushModal.vue';
import DnsImportModal from './modals/DnsImportModal.vue';
import DnsProvidersModal from './modals/DnsProvidersModal.vue';
import DnsRecordModal from './modals/DnsRecordModal.vue';
import CertsListSection from './domains-certs/CertsListSection.vue';
import DnsRecordsSection from './domains-certs/DnsRecordsSection.vue';
import {
  formatCertIssuer,
  formatCertKeyType,
  getDnsProviderTypeLabelKey,
  isSupportedCertKeyType,
  type CertFilter,
  type CertKind,
  type DomainsSubTab,
  type UnifiedCertRow,
} from './domains-certs/types.js';
import { PROXYABLE_DNS_TYPES, useDnsRecordsTable } from './composables/useDnsRecordsTable.js';
import type { CloudflareDnsRecord, CloudflareZone, DnsProviderInfo, ManagedCertInfo, WorkerInfo } from './types.js';

const props = withDefaults(
  defineProps<{
    workers: WorkerInfo[];
    hideIp?: boolean;
    liveConnected?: boolean;
    subTab?: DomainsSubTab;
    pendingQuickBindRequest?: { workerId: string; seq: number } | null;
  }>(),
  {
    hideIp: false,
    liveConnected: false,
    subTab: 'certs',
    pendingQuickBindRequest: null,
  },
);

const emit = defineEmits<{
  'update:subTab': [value: DomainsSubTab];
  'refresh-workers': [];
  flash: [message: string, isError?: boolean];
}>();

const { t } = useI18n();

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
const batchBusy = ref(false);
const dnsImportModalOpen = ref(false);
const exportingDns = ref(false);

const {
  selectedDnsIds,
  dnsSearchQuery,
  dnsTypeFilter,
  dnsProxyFilter,
  dnsSortKey,
  dnsSortDir,
  dnsVisibleColumns,
  hasActiveDnsFilter,
  dnsTypeCounts,
  filteredDnsRecords,
  selectableDnsIds,
  selectedDnsRecords,
  allDnsSelected,
  someDnsSelected,
  pruneDnsSelection,
  clearDnsSelection,
  resetDnsFilters,
  toggleDnsSort,
  getDnsAriaSort,
  toggleDnsColumn,
  resetDnsColumns,
  isDnsRowSelected,
  toggleSelectAllDns,
  toggleDnsSelection,
  handleDnsRowClick,
  formatDnsTimestamp,
} = useDnsRecordsTable(records, batchBusy);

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
const quickBindWorkerId = ref('');
const handledQuickBindSeq = ref(0);

const dnsProvidersModalOpen = ref(false);

const providerOptions = computed(() =>
  dnsProviders.value.map((p) => ({
    value: p.id,
    label: `${p.name} · ${t(getDnsProviderTypeLabelKey(p.type))}${p.isDefault ? ` (${t('agents.modals.cloudflare.providerDefaultBadge')})` : ''}`,
  })),
);

const activeProviderId = computed(() => selectedProviderId.value || undefined);

const activeProviderType = computed(() => {
  const found = dnsProviders.value.find((p) => p.id === selectedProviderId.value);
  return (found?.type || 'cloudflare').toLowerCase();
});

const isCloudflareProvider = computed(() => activeProviderType.value === 'cloudflare');

const zoneOptions = computed(() => zones.value.map((z) => ({ value: z.id, label: `${z.name} (${z.status})` })));

const selectedZone = computed(() => zones.value.find((z) => z.id === selectedZoneId.value) || null);

const ttlPresets = computed(() => [
  { value: 1, label: t('agents.modals.cloudflare.ttlAuto') },
  { value: 60, label: t('agents.modals.cloudflare.ttl1m') },
  { value: 300, label: t('agents.modals.cloudflare.ttl5m') },
  { value: 600, label: t('agents.modals.cloudflare.ttl10m') },
  { value: 3600, label: t('agents.modals.cloudflare.ttl1h') },
]);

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
      keyType: c.keyType,
      issuer: c.issuer || '',
      notAfter: c.notAfter,
      daysLeft: c.daysLeft,
      autoRenew: typeof c.autoRenew === 'boolean' ? c.autoRenew : kind !== 'custom',
      autoSyncNewWorkers: Boolean(c.autoSyncNewWorkers),
      usedByPanelTls: Boolean(c.usedByPanelTls),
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
        keyType: wc.keyType,
        issuer: wc.issuer || '',
        notAfter: wc.notAfter,
        daysLeft: wc.daysLeft,
        autoRenew: true,
        autoSyncNewWorkers: false,
        usedByPanelTls: false,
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
    const hay = `${row.domain} ${row.domains.join(' ')} ${row.keyType || ''} ${formatCertKeyType(row.keyType)} ${row.issuer} ${formatCertIssuer(row.issuer)} ${row.dnsProviderName || ''} ${workerNames}`.toLowerCase();
    return hay.includes(q);
  });
});

const certFilterCounts = computed(() => ({
  all: unifiedCerts.value.length,
  dns: unifiedCerts.value.filter((r) => r.kind === 'dns').length,
  custom: unifiedCerts.value.filter((r) => r.kind === 'custom').length,
  worker: unifiedCerts.value.filter((r) => r.kind === 'worker').length,
}));

function workerNameById(id: string): string {
  return props.workers.find((w) => w.id === id)?.name || id;
}

function scheduleDelayedWorkerRefresh() {
  if (delayedWorkerRefreshTimer) {
    clearTimeout(delayedWorkerRefreshTimer);
    delayedWorkerRefreshTimer = null;
  }
  if (props.liveConnected) {
    return;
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
      clearDnsSelection();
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
    pruneDnsSelection();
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
  openQuickBindForWorker: (workerId: string) => {
    setActiveTab('dns');
    openQuickBindModal(workerId);
  },
});

watch(
  () => [props.pendingQuickBindRequest, statusLoaded.value, loadingZones.value] as const,
  ([req, loaded, zonesLoading]) => {
    if (!req || req.seq === handledQuickBindSeq.value || !loaded || zonesLoading) return;
    handledQuickBindSeq.value = req.seq;
    setActiveTab('dns');
    openQuickBindModal(req.workerId);
  },
  { immediate: true },
);

function handleProviderSelect(providerId: string) {
  if (!providerId || providerId === selectedProviderId.value) return;
  recordsLoadSeq += 1;
  selectedProviderId.value = providerId;
  selectedZoneId.value = '';
  zones.value = [];
  records.value = [];
  clearDnsSelection();
  resetDnsFilters();
  dnsSortKey.value = null;
  void loadZones();
}

function handleZoneSelect(zoneId: string) {
  if (!zoneId || zoneId === selectedZoneId.value) return;
  recordsLoadSeq += 1;
  selectedZoneId.value = zoneId;
  records.value = [];
  clearDnsSelection();
  resetDnsFilters();
  dnsSortKey.value = null;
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

function openQuickBindModal(workerId = '') {
  if (!hasCfToken.value) {
    dnsProvidersModalOpen.value = true;
    emit('flash', t('agents.modals.cloudflare.missingTokenDnsHint'), true);
    return;
  }
  quickBindWorkerId.value = workerId;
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

async function patchCertPolicy(
  row: UnifiedCertRow,
  payload: { autoRenew?: boolean; autoSyncNewWorkers?: boolean },
  successMessage: string,
  fallbackErrorMessage: string,
) {
  if (row.kind === 'worker') return;
  busyCertDomain.value = row.domain;
  try {
    const res = await patchAgentCert<{ success?: boolean; cert?: ManagedCertInfo; error?: string }>(row.domain, payload);
    if (res && res.success === false) {
      emit('flash', res.error || fallbackErrorMessage, true);
      return;
    }
    const updated = certs.value.find((c) => c.domain === row.domain);
    if (updated) {
      if (payload.autoSyncNewWorkers !== undefined) {
        updated.autoSyncNewWorkers = res?.cert?.autoSyncNewWorkers ?? payload.autoSyncNewWorkers;
      }
      if (payload.autoRenew !== undefined) {
        updated.autoRenew = res?.cert?.autoRenew ?? payload.autoRenew;
      }
    }
    emit('flash', successMessage);
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : fallbackErrorMessage, true);
  } finally {
    busyCertDomain.value = '';
  }
}

async function handleToggleAutoSyncNewWorkers(row: UnifiedCertRow, nextVal: boolean) {
  await patchCertPolicy(
    row,
    { autoSyncNewWorkers: nextVal },
    nextVal
      ? t('agents.modals.cloudflare.autoSyncEnabledFlash', { domain: row.domain })
      : t('agents.modals.cloudflare.autoSyncDisabledFlash', { domain: row.domain }),
    t('agents.modals.cloudflare.autoSyncPolicyFailed'),
  );
}

async function handleToggleAutoRenew(row: UnifiedCertRow, nextVal: boolean) {
  if (row.kind !== 'dns') return;
  await patchCertPolicy(
    row,
    { autoRenew: nextVal },
    nextVal
      ? t('agents.modals.cloudflare.autoRenewEnabledFlash', { domain: row.domain })
      : t('agents.modals.cloudflare.autoRenewDisabledFlash', { domain: row.domain }),
    t('agents.modals.cloudflare.autoRenewPolicyFailed'),
  );
}

async function handleReissueWorkerCert(row: UnifiedCertRow) {
  if (!row.workerOnlyWorkerId) return;
  busyCertDomain.value = row.domain;
  try {
    const res = await issueAgentWorkerCert<{ success: boolean; error?: string }>(row.workerOnlyWorkerId, {
      domain: row.domain,
      ...(isSupportedCertKeyType(row.keyType) ? { keyType: row.keyType } : {}),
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
        ...(rec.comment !== undefined ? { comment: rec.comment } : {}),
      },
      activeProviderId.value,
    );
    if (res.success) {
      rec.proxied = res.record?.proxied ?? nextProxied;
      rec.modified_on = res.record?.modified_on ?? rec.modified_on;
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

async function handleExportDns() {
  const zoneId = selectedZoneId.value;
  if (!zoneId || exportingDns.value) return;

  exportingDns.value = true;
  try {
    const res = await exportAgentCloudflareDns<{ success?: boolean; content?: string; error?: string }>(
      zoneId,
      activeProviderId.value,
    );
    if (res && res.success === false) {
      emit('flash', res.error || t('agents.modals.cloudflare.exportDnsFailed'), true);
      return;
    }
    const content = typeof res.content === 'string' ? res.content : '';
    const safeZone = (selectedZone.value?.name || zoneId).replace(/[^a-zA-Z0-9._-]+/g, '_');
    const blob = new Blob([content], { type: 'text/plain;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const link = document.createElement('a');
    link.href = url;
    link.download = `${safeZone}.txt`;
    document.body.appendChild(link);
    link.click();
    document.body.removeChild(link);
    URL.revokeObjectURL(url);
    emit(
      'flash',
      t('agents.modals.cloudflare.exportDnsSuccess', {
        zone: selectedZone.value?.name || zoneId,
      }),
    );
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : t('agents.modals.cloudflare.exportDnsFailed'), true);
  } finally {
    exportingDns.value = false;
  }
}

async function handleBatchProxy(nextProxied: boolean) {
  const zoneId = selectedZoneId.value;
  if (!zoneId || batchBusy.value || selectedDnsRecords.value.length === 0) return;

  const targets = selectedDnsRecords.value.filter((r) => r.id && PROXYABLE_DNS_TYPES.has((r.type || '').toUpperCase()));
  const skipped = selectedDnsRecords.value.length - targets.length;
  if (targets.length === 0) {
    emit('flash', t('agents.modals.cloudflare.batchNoProxyableSelected'), true);
    return;
  }

  batchBusy.value = true;
  try {
    const res = await batchAgentCloudflareDns<{ success?: boolean; error?: string }>(
      zoneId,
      {
        action: nextProxied ? 'proxy_on' : 'proxy_off',
        ids: targets.map((r) => String(r.id)),
      },
      activeProviderId.value,
    );
    if (res && res.success === false) {
      emit('flash', res.error || t('agents.modals.cloudflare.batchDnsFailed'), true);
      return;
    }
    const skippedSuffix = skipped > 0 ? t('agents.modals.cloudflare.batchProxySkippedSuffix', { skipped }) : '';
    emit(
      'flash',
      t(
        nextProxied ? 'agents.modals.cloudflare.batchProxyOnSuccess' : 'agents.modals.cloudflare.batchProxyOffSuccess',
        {
          count: targets.length,
          skipped: skippedSuffix,
        },
      ),
    );
    clearDnsSelection();
    await loadRecords(zoneId);
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : t('agents.modals.cloudflare.batchDnsFailed'), true);
  } finally {
    batchBusy.value = false;
  }
}

async function handleBatchSetTtl(ttl: number) {
  const zoneId = selectedZoneId.value;
  if (!zoneId || batchBusy.value || selectedDnsRecords.value.length === 0) return;

  const targets =
    ttl === 1
      ? selectedDnsRecords.value.filter((r) => Boolean(r.id))
      : selectedDnsRecords.value.filter((r) => Boolean(r.id) && !r.proxied);
  const skipped = selectedDnsRecords.value.length - targets.length;
  if (targets.length === 0) {
    emit('flash', t('agents.modals.cloudflare.batchNoTtlEditableSelected'), true);
    return;
  }

  const presetLabel = ttlPresets.value.find((p) => p.value === ttl)?.label ?? String(ttl);
  batchBusy.value = true;
  try {
    const res = await batchAgentCloudflareDns<{ success?: boolean; error?: string }>(
      zoneId,
      {
        action: 'set_ttl',
        ids: targets.map((r) => String(r.id)),
        ttl,
      },
      activeProviderId.value,
    );
    if (res && res.success === false) {
      emit('flash', res.error || t('agents.modals.cloudflare.batchDnsFailed'), true);
      return;
    }
    const skippedSuffix = skipped > 0 ? t('agents.modals.cloudflare.batchTtlSkippedSuffix', { skipped }) : '';
    emit(
      'flash',
      t('agents.modals.cloudflare.batchTtlSuccess', {
        count: targets.length,
        ttl: presetLabel,
        skipped: skippedSuffix,
      }),
    );
    clearDnsSelection();
    await loadRecords(zoneId);
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : t('agents.modals.cloudflare.batchDnsFailed'), true);
  } finally {
    batchBusy.value = false;
  }
}

async function handleBatchDeleteDns() {
  const zoneId = selectedZoneId.value;
  const targets = selectedDnsRecords.value.filter((r) => Boolean(r.id));
  if (!zoneId || batchBusy.value || targets.length === 0) return;

  const confirmed = await confirmAction({
    title: t('agents.modals.cloudflare.batchDeleteConfirmTitle'),
    message: t('agents.modals.cloudflare.batchDeleteConfirmMessage', { count: targets.length }),
    confirmText: t('agents.modals.cloudflare.batchDeleteDns'),
    cancelText: t('agents.modals.cloudflare.cancel'),
    variant: 'danger',
  });
  if (!confirmed) return;

  batchBusy.value = true;
  try {
    const res = await batchAgentCloudflareDns<{ success?: boolean; error?: string }>(
      zoneId,
      {
        action: 'delete',
        ids: targets.map((r) => String(r.id)),
      },
      activeProviderId.value,
    );
    if (res && res.success === false) {
      emit('flash', res.error || t('agents.modals.cloudflare.batchDnsFailed'), true);
      if (!isCloudflareProvider.value) {
        clearDnsSelection();
        await loadRecords(zoneId);
      }
      return;
    }
    emit('flash', t('agents.modals.cloudflare.batchDeleteSuccess', { count: targets.length }));
    clearDnsSelection();
    await loadRecords(zoneId);
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : t('agents.modals.cloudflare.batchDnsFailed'), true);
    if (!isCloudflareProvider.value) {
      clearDnsSelection();
      await loadRecords(zoneId);
    }
  } finally {
    batchBusy.value = false;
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
        class="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-2.5"
      >
        <Tabs
          :model-value="activeTab"
          class="w-full sm:w-auto"
          @update:model-value="(val) => setActiveTab(String(val) as DomainsSubTab)"
        >
          <TabsList class="grid w-full grid-cols-2 sm:inline-flex sm:w-auto" data-testid="domains-subtabs">
            <TabsTrigger value="certs">
              <ShieldCheck class="h-3.5 w-3.5 shrink-0" />
              {{
                t('agents.modals.cloudflare.tabCerts', { countSuffix: certsLoaded ? ` (${unifiedCerts.length})` : '' })
              }}
            </TabsTrigger>
            <TabsTrigger value="dns">
              <Cloud class="h-3.5 w-3.5 shrink-0" />
              {{ t('agents.modals.cloudflare.tabDns') }}
            </TabsTrigger>
          </TabsList>
        </Tabs>

        <div v-if="!(loadingInitial || !statusLoaded)" class="flex items-center justify-end gap-2">
          <button
            class="inline-flex h-8 px-2.5 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors cursor-pointer"
            data-testid="manage-dns-providers-btn"
            type="button"
            @click="dnsProvidersModalOpen = true"
          >
            <KeyRound class="h-3.5 w-3.5" />
            <span>{{
              dnsProviders.length > 0
                ? t('agents.modals.cloudflare.providersCountBtn', { count: dnsProviders.length })
                : t('agents.modals.cloudflare.manageProvidersBtn')
            }}</span>
          </button>

          <button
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
        </div>
      </div>

      <template v-if="!(loadingInitial || !statusLoaded)">
        <!-- SUB-TAB TOOLBAR: TLS Certificates -->
        <div v-if="activeTab === 'certs'" class="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-2.5">
          <div class="flex flex-col sm:flex-row sm:items-center gap-2.5 min-w-0 flex-1">
            <div class="relative w-full sm:w-64 shrink-0">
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

          <div class="flex items-center justify-end gap-2 shrink-0">
            <button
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

        <!-- SUB-TAB TOOLBAR: DNS Records -->
        <template v-else>
          <div v-if="!hasCfToken" class="flex flex-wrap items-center justify-between gap-3">
            <span class="text-fg-muted">{{ t('agents.modals.cloudflare.missingTokenDnsHint') }}</span>
            <button
              class="inline-flex h-8 px-3 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors cursor-pointer"
              type="button"
              @click="dnsProvidersModalOpen = true"
            >
              <KeyRound class="h-3.5 w-3.5" />
              {{ t('agents.modals.cloudflare.addProviderBtn') }}
            </button>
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
                v-if="isCloudflareProvider"
                :disabled="!selectedZoneId"
                class="inline-flex h-8 px-2.5 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50 cursor-pointer"
                data-testid="dns-import-btn"
                type="button"
                @click="dnsImportModalOpen = true"
              >
                <Upload class="h-3.5 w-3.5" />
                {{ t('agents.modals.cloudflare.importDnsBtn') }}
              </button>
              <button
                v-if="isCloudflareProvider"
                :disabled="!selectedZoneId || exportingDns"
                class="inline-flex h-8 px-2.5 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50 cursor-pointer"
                data-testid="dns-export-btn"
                type="button"
                @click="handleExportDns"
              >
                <Loader2 v-if="exportingDns" class="h-3.5 w-3.5 animate-spin" />
                <Download v-else class="h-3.5 w-3.5" />
                {{
                  exportingDns
                    ? t('agents.modals.cloudflare.exportingDnsBtn')
                    : t('agents.modals.cloudflare.exportDnsBtn')
                }}
              </button>
              <button
                :disabled="!selectedZoneId || workers.length === 0"
                class="inline-flex h-8 px-3 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50 cursor-pointer"
                data-testid="dns-quick-bind-btn"
                type="button"
                @click="openQuickBindModal()"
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

          <div
            v-if="hasCfToken && records.length > 0"
            class="flex flex-col lg:flex-row lg:items-center lg:justify-between gap-2.5 pt-2.5 border-t border-line/70"
          >
            <div class="relative w-full lg:w-64">
              <Search
                class="h-3.5 w-3.5 text-fg-muted absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none"
              />
              <input
                v-model="dnsSearchQuery"
                :placeholder="
                  isCloudflareProvider
                    ? t('agents.modals.cloudflare.searchDnsPlaceholder')
                    : t('agents.modals.cloudflare.searchDnsPlaceholderBasic')
                "
                class="w-full h-8 pl-8 pr-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
                data-testid="dns-search-input"
                type="text"
              />
            </div>

            <div class="flex flex-wrap items-center gap-2">
              <div class="flex items-center gap-1 overflow-x-auto no-scrollbar" data-testid="dns-type-filters">
                <button
                  v-for="item in [
                    {
                      key: 'all' as const,
                      label: t('agents.modals.cloudflare.dnsFilterTypeAll'),
                      count: dnsTypeCounts.all,
                    },
                    { key: 'A' as const, label: 'A', count: dnsTypeCounts.A },
                    { key: 'AAAA' as const, label: 'AAAA', count: dnsTypeCounts.AAAA },
                    { key: 'CNAME' as const, label: 'CNAME', count: dnsTypeCounts.CNAME },
                    { key: 'TXT' as const, label: 'TXT', count: dnsTypeCounts.TXT },
                  ]"
                  :key="item.key"
                  :class="
                    dnsTypeFilter === item.key
                      ? 'border-line-strong bg-active text-fg font-semibold'
                      : 'border-line bg-transparent text-fg-muted hover:text-fg hover:bg-hover'
                  "
                  :data-testid="`dns-type-filter-${item.key}`"
                  class="inline-flex h-7 px-2.5 items-center gap-1 whitespace-nowrap rounded-md border text-[11px] transition-colors cursor-pointer"
                  type="button"
                  @click="dnsTypeFilter = item.key"
                >
                  <span>{{ item.label }}</span>
                  <span class="font-mono text-fg-subtle">{{ item.count }}</span>
                </button>
              </div>

              <div
                v-if="isCloudflareProvider"
                class="flex items-center gap-1 overflow-x-auto no-scrollbar"
                data-testid="dns-proxy-filters"
              >
                <button
                  v-for="item in [
                    { key: 'all' as const, label: t('agents.modals.cloudflare.dnsFilterProxyAll') },
                    { key: 'proxied' as const, label: t('agents.modals.cloudflare.dnsFilterProxiedOnly') },
                    { key: 'dns-only' as const, label: t('agents.modals.cloudflare.dnsFilterDnsOnly') },
                  ]"
                  :key="item.key"
                  :class="
                    dnsProxyFilter === item.key
                      ? 'border-line-strong bg-active text-fg font-semibold'
                      : 'border-line bg-transparent text-fg-muted hover:text-fg hover:bg-hover'
                  "
                  :data-testid="`dns-proxy-filter-${item.key}`"
                  class="inline-flex h-7 px-2.5 items-center whitespace-nowrap rounded-md border text-[11px] transition-colors cursor-pointer"
                  type="button"
                  @click="dnsProxyFilter = item.key"
                >
                  {{ item.label }}
                </button>
              </div>

              <div v-if="hasActiveDnsFilter" class="flex items-center gap-2 text-[11px] text-fg-muted">
                <span>
                  {{
                    t('agents.modals.cloudflare.dnsFilterCount', {
                      shown: filteredDnsRecords.length,
                      total: records.length,
                    })
                  }}
                </span>
                <button
                  class="inline-flex h-7 px-2 items-center whitespace-nowrap rounded-md border border-line bg-transparent text-[11px] font-medium text-fg hover:border-line-strong hover:bg-hover transition-colors cursor-pointer"
                  data-testid="dns-filter-reset"
                  type="button"
                  @click="resetDnsFilters"
                >
                  {{ t('agents.modals.cloudflare.dnsFilterReset') }}
                </button>
              </div>

              <DropdownMenu v-if="isCloudflareProvider">
                <DropdownMenuTrigger as-child>
                  <button
                    class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-[11px] font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors cursor-pointer"
                    data-testid="dns-columns-trigger"
                    type="button"
                  >
                    <SlidersHorizontal class="h-3 w-3" />
                    {{ t('agents.modals.cloudflare.dnsColumnsBtn') }}
                  </button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end" class="w-48" data-testid="dns-columns-menu">
                  <DropdownMenuItem data-testid="dns-col-toggle-tags" @select.prevent="toggleDnsColumn('tags')">
                    <Check
                      :class="dnsVisibleColumns.tags ? 'opacity-100 text-accent' : 'opacity-0'"
                      class="h-3.5 w-3.5 shrink-0"
                    />
                    <span class="flex-1">{{ t('agents.modals.cloudflare.colTags') }}</span>
                    <span class="text-[10px] text-fg-subtle">{{ t('agents.modals.cloudflare.dnsTagsPaidHint') }}</span>
                  </DropdownMenuItem>
                  <DropdownMenuItem data-testid="dns-col-toggle-comment" @select.prevent="toggleDnsColumn('comment')">
                    <Check
                      :class="dnsVisibleColumns.comment ? 'opacity-100 text-accent' : 'opacity-0'"
                      class="h-3.5 w-3.5 shrink-0"
                    />
                    <span>{{ t('agents.modals.cloudflare.colComment') }}</span>
                  </DropdownMenuItem>
                  <DropdownMenuItem
                    data-testid="dns-col-toggle-createdOn"
                    @select.prevent="toggleDnsColumn('createdOn')"
                  >
                    <Check
                      :class="dnsVisibleColumns.createdOn ? 'opacity-100 text-accent' : 'opacity-0'"
                      class="h-3.5 w-3.5 shrink-0"
                    />
                    <span>{{ t('agents.modals.cloudflare.colCreatedOn') }}</span>
                  </DropdownMenuItem>
                  <DropdownMenuItem
                    data-testid="dns-col-toggle-modifiedOn"
                    @select.prevent="toggleDnsColumn('modifiedOn')"
                  >
                    <Check
                      :class="dnsVisibleColumns.modifiedOn ? 'opacity-100 text-accent' : 'opacity-0'"
                      class="h-3.5 w-3.5 shrink-0"
                    />
                    <span>{{ t('agents.modals.cloudflare.colModifiedOn') }}</span>
                  </DropdownMenuItem>
                  <DropdownMenuSeparator />
                  <DropdownMenuItem data-testid="dns-col-reset" @select="resetDnsColumns">
                    <span>{{ t('agents.modals.cloudflare.dnsColumnsReset') }}</span>
                  </DropdownMenuItem>
                </DropdownMenuContent>
              </DropdownMenu>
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
    <CertsListSection
      v-else-if="activeTab === 'certs'"
      :busy-cert-domain="busyCertDomain"
      :certs-loaded="certsLoaded"
      :filtered-certs="filteredCerts"
      :loading-certs="loadingCerts"
      :unified-certs="unifiedCerts"
      :workers="workers"
      @add-cert="openAddCertModal"
      @delete-cert="handleDeleteCert"
      @push-cert="openPushModal"
      @reissue-worker-cert="handleReissueWorkerCert"
      @renew-cert="handleRenewCert"
      @replace-cert="openReplaceCertModal"
      @toggle-auto-renew="handleToggleAutoRenew"
      @toggle-auto-sync="handleToggleAutoSyncNewWorkers"
    />

    <!-- SUB-TAB 2: DNS Records (List-First Layout) -->
    <DnsRecordsSection
      v-else
      :all-dns-selected="allDnsSelected"
      :batch-busy="batchBusy"
      :busy-record-id="busyRecordId"
      :dns-sort-dir="dnsSortDir"
      :dns-sort-key="dnsSortKey"
      :dns-visible-columns="dnsVisibleColumns"
      :filtered-dns-records="filteredDnsRecords"
      :format-dns-timestamp="formatDnsTimestamp"
      :get-dns-aria-sort="getDnsAriaSort"
      :has-cf-token="hasCfToken"
      :hide-ip="hideIp"
      :is-cloudflare-provider="isCloudflareProvider"
      :is-dns-row-selected="isDnsRowSelected"
      :loading-records="loadingRecords"
      :loading-zones="loadingZones"
      :records="records"
      :selectable-dns-ids="selectableDnsIds"
      :selected-dns-ids="selectedDnsIds"
      :some-dns-selected="someDnsSelected"
      :ttl-presets="ttlPresets"
      @batch-delete="handleBatchDeleteDns"
      @batch-proxy="handleBatchProxy"
      @batch-set-ttl="handleBatchSetTtl"
      @clear-selection="clearDnsSelection"
      @delete-record="deleteDnsRecord"
      @edit-record="openEditRecordModal"
      @reset-filters="resetDnsFilters"
      @row-click="handleDnsRowClick"
      @toggle-record-proxied="toggleRecordProxied"
      @toggle-row-selection="toggleDnsSelection"
      @toggle-select-all="toggleSelectAllDns"
      @toggle-sort="toggleDnsSort"
    />

    <CertEditorModal
      v-model:show="certEditorOpen"
      :dns-providers="dnsProviders"
      :has-cf-token="hasCfToken"
      :hide-ip="hideIp"
      :mode="certEditorMode"
      :replace-domain="certReplaceDomain"
      :workers="workers"
      @flash="(msg, isErr) => emit('flash', msg, isErr)"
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
      :initial-worker-id="quickBindWorkerId"
      :is-cloudflare-provider="isCloudflareProvider"
      :mode="dnsModalMode"
      :provider-id="activeProviderId"
      :workers="workers"
      :zone="selectedZone"
      @flash="(msg, isErr) => emit('flash', msg, isErr)"
      @saved="
        selectedZoneId && loadRecords(selectedZoneId);
        emit('refresh-workers');
      "
    />

    <DnsProvidersModal
      v-model:show="dnsProvidersModalOpen"
      :providers="dnsProviders"
      @changed="handleProvidersChanged"
      @flash="(msg, isErr) => emit('flash', msg, isErr)"
    />

    <DnsImportModal
      v-model:show="dnsImportModalOpen"
      :provider-id="activeProviderId"
      :zone="selectedZone"
      @flash="(msg, isErr) => emit('flash', msg, isErr)"
      @imported="selectedZoneId && loadRecords(selectedZoneId)"
    />
  </div>
</template>

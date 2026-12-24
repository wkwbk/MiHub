import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import { useRouter } from 'vue-router';
import { useI18n } from '@/i18n/index.js';
import { buildPanelPath } from '@/utils/panel-path.js';
import { confirmAction } from '@/composables/useConfirm.js';
import { useLazyModals } from '@/composables/useLazyModal.js';
import {
  batchAgentCloudflareDns,
  deleteAgentCert,
  deleteAgentCloudflareDns,
  exportAgentCloudflareDns,
  fetchAgentCerts,
  fetchAgentCloudflareDns,
  fetchAgentDnsProviders,
  fetchAgentDnsZones,
  issueAgentWorkerCert,
  patchAgentCert,
  renewAgentCert,
  saveAgentCloudflareDns,
} from '@/lib/agent-api.js';
import {
  formatCertIssuer,
  formatCertKeyType,
  getDnsProviderTypeLabelKey,
  isSupportedCertKeyType,
  type CertFilter,
  type CertKind,
  type DomainsSubTab,
  type UnifiedCertRow,
} from './types.js';
import { PROXYABLE_DNS_TYPES, useDnsRecordsTable } from '../composables/useDnsRecordsTable.js';
import type { DnsProviderInfo, DnsRecord, DnsZone, ManagedCertInfo, WorkerInfo } from '../types.js';

export interface DomainsCertsTabProps {
  workers: WorkerInfo[];
  hideIp: boolean;
  liveConnected: boolean;
  subTab: DomainsSubTab;
}

export interface DomainsCertsTabEmit {
  (event: 'update:subTab', value: DomainsSubTab): void;
  (event: 'refresh-workers'): void;
  (event: 'flash', message: string, isError?: boolean): void;
}

export function useDomainsCertsTab(props: DomainsCertsTabProps, emit: DomainsCertsTabEmit) {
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
  const hasDnsProviders = computed(() => dnsProviders.value.length > 0);
  const loadingInitial = ref(true);
  const statusLoaded = ref(false);
  const certsLoaded = ref(false);
  let loadSeq = 0;
  let recordsLoadSeq = 0;
  let unmounted = false;
  let delayedWorkerRefreshTimer: ReturnType<typeof setTimeout> | null = null;

  // DNS records state
  const zones = ref<DnsZone[]>([]);
  const selectedZoneId = ref('');
  const loadingZones = ref(false);
  const records = ref<DnsRecord[]>([]);
  const loadingRecords = ref(false);
  const busyRecordId = ref('');
  const batchBusy = ref(false);
  const dnsImportModalOpen = ref(false);
  const exportingDns = ref(false);

  const dnsTable = useDnsRecordsTable(records, batchBusy);
  const {
    dnsSortKey,
    pruneDnsSelection,
    clearDnsSelection,
    resetDnsFilters,
    selectedDnsRecords,
  } = dnsTable;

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
  const editingDnsRecord = ref<DnsRecord | null>(null);
  const quickBindModalOpen = ref(false);

  const mountedModals = useLazyModals({
    certEditor: certEditorOpen,
    certPush: certPushOpen,
    dnsRecord: dnsModalOpen,
    quickBind: quickBindModalOpen,
    dnsImport: dnsImportModalOpen,
  });

  const router = useRouter();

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

  const showSubToolbar = computed(
    () =>
      !(loadingInitial.value || !statusLoaded.value) &&
      (activeTab.value === 'certs' ? unifiedCerts.value.length > 0 : hasDnsProviders.value),
  );

  const filteredCerts = computed(() => {
    const q = searchQuery.value.trim().toLowerCase();
    return unifiedCerts.value.filter((row) => {
      if (certFilter.value !== 'all' && row.kind !== certFilter.value) {
        return false;
      }
      if (!q) return true;
      const workerNames = row.targetWorkerIds.map(workerNameById).join(' ');
      const hay =
        `${row.domain} ${row.domains.join(' ')} ${row.keyType || ''} ${formatCertKeyType(row.keyType)} ${row.issuer} ${formatCertIssuer(row.issuer)} ${row.dnsProviderName || ''} ${workerNames}`.toLowerCase();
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

  async function loadZones(seq?: number, preferredZoneId?: string) {
    const targetSeq = typeof seq === 'number' ? seq : loadSeq;
    if (!hasDnsProviders.value) {
      if (targetSeq === loadSeq && !unmounted) {
        zones.value = [];
        records.value = [];
      }
      return;
    }
    const providerId = activeProviderId.value;
    loadingZones.value = true;
    try {
      const res = await fetchAgentDnsZones<{ success: boolean; zones?: DnsZone[]; error?: string }>(providerId);
      if (targetSeq !== loadSeq || unmounted || providerId !== activeProviderId.value) return;
      zones.value = Array.isArray(res.zones) ? res.zones : [];
      if (preferredZoneId && zones.value.some((z) => z.id === preferredZoneId)) {
        selectedZoneId.value = preferredZoneId;
      } else if (zones.value.length > 0 && !zones.value.some((z) => z.id === selectedZoneId.value)) {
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
    if (!zoneId || !hasDnsProviders.value) {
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
      const res = await fetchAgentCloudflareDns<{ success: boolean; records?: DnsRecord[]; error?: string }>(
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
        reqSeq !== recordsLoadSeq &&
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

  function openDnsProviderSettings() {
    certEditorOpen.value = false;
    const path = buildPanelPath('/settings');
    if (router) {
      void router.push({ path, query: { tab: 'service', focus: 'dns' } });
    } else if (typeof window !== 'undefined') {
      window.location.assign(`${path}?tab=service&focus=dns`);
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

  function openQuickBindModal() {
    quickBindModalOpen.value = true;
  }

  function handleQuickBindSaved(payload: { providerId: string; zoneId: string; recordName: string; workerId: string }) {
    if (payload.providerId && payload.providerId !== selectedProviderId.value) {
      recordsLoadSeq += 1;
      selectedProviderId.value = payload.providerId;
      selectedZoneId.value = '';
      zones.value = [];
      records.value = [];
      clearDnsSelection();
      resetDnsFilters();
      dnsSortKey.value = null;
      void loadZones(undefined, payload.zoneId);
    } else if (payload.zoneId && payload.zoneId !== selectedZoneId.value) {
      handleZoneSelect(payload.zoneId);
    } else if (selectedZoneId.value) {
      void loadRecords(selectedZoneId.value);
    }
    emit('refresh-workers');
  }

  function openCreateRecordModal() {
    editingDnsRecord.value = null;
    dnsModalOpen.value = true;
  }

  function openEditRecordModal(rec: DnsRecord) {
    editingDnsRecord.value = rec;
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
      const res = await patchAgentCert<{ success?: boolean; cert?: ManagedCertInfo; error?: string }>(
        row.domain,
        payload,
      );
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

  async function toggleRecordProxied(rec: DnsRecord, nextProxied: boolean) {
    const zoneId = selectedZoneId.value;
    if (!zoneId || !rec.id || rec.type === 'TXT') return;
    busyRecordId.value = rec.id;
    try {
      const res = await saveAgentCloudflareDns<{ success: boolean; record?: DnsRecord; error?: string }>(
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

  async function deleteDnsRecord(rec: DnsRecord) {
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
    if (hasDnsProviders.value) {
      void loadZones();
    } else {
      void initTab();
    }
  }

  return {
    t,
    activeTab,
    setActiveTab,
    dnsProviders,
    selectedProviderId,
    hasDnsProviders,
    loadingInitial,
    statusLoaded,
    certsLoaded,
    zones,
    selectedZoneId,
    loadingZones,
    records,
    loadingRecords,
    busyRecordId,
    batchBusy,
    dnsImportModalOpen,
    exportingDns,
    ...dnsTable,
    certs,
    loadingCerts,
    searchQuery,
    certFilter,
    busyCertDomain,
    certEditorOpen,
    certEditorMode,
    certReplaceDomain,
    certPushOpen,
    certPushTarget,
    dnsModalOpen,
    editingDnsRecord,
    quickBindModalOpen,
    mountedModals,
    providerOptions,
    activeProviderId,
    isCloudflareProvider,
    zoneOptions,
    selectedZone,
    ttlPresets,
    unifiedCerts,
    showSubToolbar,
    filteredCerts,
    certFilterCounts,
    loadRecords,
    refresh: initTab,
    refreshDnsRecords: async () => {
      if (hasDnsProviders.value && selectedZoneId.value) {
        await loadRecords(selectedZoneId.value);
      }
    },
    handleProviderSelect,
    handleZoneSelect,
    openDnsProviderSettings,
    openAddCertModal,
    openReplaceCertModal,
    openPushModal,
    openQuickBindModal,
    handleQuickBindSaved,
    openCreateRecordModal,
    openEditRecordModal,
    handleCertSaved,
    handleCertPushed,
    handleWorkerCertIssued,
    handleRenewCert,
    handleDeleteCert,
    handleToggleAutoSyncNewWorkers,
    handleToggleAutoRenew,
    handleReissueWorkerCert,
    toggleRecordProxied,
    deleteDnsRecord,
    handleExportDns,
    handleBatchProxy,
    handleBatchSetTtl,
    handleBatchDeleteDns,
    handleTopRefresh,
  };
}

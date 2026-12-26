import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import { useRouter } from 'vue-router';
import { useI18n } from '@/i18n/index.js';
import { useSwrCache } from '@/composables/useSwrCache.js';
import { QUERY_KEYS } from '@/lib/query-client.js';
import { buildPanelPath } from '@/utils/panel-path.js';
import { useLazyModals } from '@/composables/useLazyModal.js';
import type { DomainsSubTab } from './types.js';
import { useAgentCertsTab } from './useAgentCertsTab.js';
import { useAgentDnsTab } from './useAgentDnsTab.js';
import type { DnsProviderInfo, DnsRecord, DnsZone, ManagedCertInfo, WorkerInfo } from '../types.js';

interface DomainsCertsCacheSnapshot {
  dnsProviders: DnsProviderInfo[];
  selectedProviderId: string;
  certs: ManagedCertInfo[];
  zones: DnsZone[];
  selectedZoneId: string;
  records: DnsRecord[];
}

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

  const loadingInitial = ref(true);
  const statusLoaded = ref(false);
  let loadSeq = 0;
  let unmounted = false;
  let delayedWorkerRefreshTimer: ReturnType<typeof setTimeout> | null = null;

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

  const flash = (_event: 'flash', message: string, isError?: boolean) =>
    isError === undefined ? emit('flash', message) : emit('flash', message, isError);
  const getLoadSeq = () => loadSeq;
  const isUnmounted = () => unmounted;

  const dns = useAgentDnsTab({ t, emit: flash, getLoadSeq, isUnmounted });
  const certsTab = useAgentCertsTab({
    t,
    getWorkers: () => props.workers,
    emit: flash,
    getLoadSeq,
    isUnmounted,
    scheduleDelayedWorkerRefresh,
  });

  const mountedModals = useLazyModals({
    certEditor: certsTab.certEditorOpen,
    certPush: certsTab.certPushOpen,
    dnsRecord: dns.dnsModalOpen,
    quickBind: dns.quickBindModalOpen,
    dnsImport: dns.dnsImportModalOpen,
  });

  const showSubToolbar = computed(
    () =>
      !(loadingInitial.value || !statusLoaded.value) &&
      (activeTab.value === 'certs' ? certsTab.unifiedCerts.value.length > 0 : dns.hasDnsProviders.value),
  );

  const swr = useSwrCache<DomainsCertsCacheSnapshot>(QUERY_KEYS.agentDomainsCerts);
  const initialCache = swr.read();

  if (initialCache) {
    dns.dnsProviders.value = initialCache.dnsProviders;
    dns.selectedProviderId.value = initialCache.selectedProviderId;
    certsTab.certs.value = initialCache.certs;
    certsTab.certsLoaded.value = true;
    dns.zones.value = initialCache.zones;
    dns.selectedZoneId.value = initialCache.selectedZoneId;
    dns.records.value = initialCache.records;
    loadingInitial.value = false;
    statusLoaded.value = true;
  }

  function syncCacheSnapshot() {
    if (!statusLoaded.value) return;
    swr.write({
      dnsProviders: dns.dnsProviders.value,
      selectedProviderId: dns.selectedProviderId.value,
      certs: certsTab.certs.value,
      zones: dns.zones.value,
      selectedZoneId: dns.selectedZoneId.value,
      records: dns.records.value,
    });
  }

  async function initTab() {
    const seq = ++loadSeq;
    loadingInitial.value = true;
    statusLoaded.value = false;
    dns.resetDnsState();
    certsTab.resetCertsState();
    try {
      const [configured] = await Promise.all([dns.loadDnsProviders(seq), certsTab.loadMasterCerts(seq)]);
      if (seq !== loadSeq || unmounted) return;
      statusLoaded.value = true;
      syncCacheSnapshot();
      if (configured) {
        void dns.loadZones(seq).then(() => {
          if (seq === loadSeq && !unmounted) {
            syncCacheSnapshot();
          }
        });
      }
    } finally {
      if (seq === loadSeq && !unmounted) {
        loadingInitial.value = false;
      }
    }
  }

  async function revalidateInBackground() {
    const seq = ++loadSeq;
    const [configured] = await Promise.all([
      dns.loadDnsProviders(seq),
      certsTab.loadMasterCerts(seq, { silent: true }),
    ]);
    if (seq !== loadSeq || unmounted) return;
    statusLoaded.value = true;
    if (configured) {
      await dns.loadZones(seq, undefined, { silent: true });
    }
    if (seq === loadSeq && !unmounted) {
      syncCacheSnapshot();
    }
  }

  onMounted(() => {
    unmounted = false;
    if (!initialCache) {
      void initTab();
      return;
    }
    if (!swr.isFresh()) {
      void revalidateInBackground();
    }
  });

  onUnmounted(() => {
    unmounted = true;
    syncCacheSnapshot();
    loadSeq += 1;
    dns.bumpRecordsLoadSeq();
    if (delayedWorkerRefreshTimer) {
      clearTimeout(delayedWorkerRefreshTimer);
      delayedWorkerRefreshTimer = null;
    }
  });

  function openDnsProviderSettings() {
    certsTab.certEditorOpen.value = false;
    const path = buildPanelPath('/settings');
    if (router) {
      void router.push({ path, query: { tab: 'service', focus: 'dns' } });
    } else if (typeof window !== 'undefined') {
      window.location.assign(`${path}?tab=service&focus=dns`);
    }
  }

  function handleQuickBindSaved(payload: { providerId: string; zoneId: string; recordName: string; workerId: string }) {
    dns.applyQuickBindSaved(payload);
    emit('refresh-workers');
  }

  function handleTopRefresh() {
    if (activeTab.value === 'certs') {
      void certsTab.loadMasterCerts();
      emit('refresh-workers');
      return;
    }
    if (dns.hasDnsProviders.value) {
      void dns.loadZones();
    } else {
      void initTab();
    }
  }

  return {
    t,
    activeTab,
    setActiveTab,
    dnsProviders: dns.dnsProviders,
    selectedProviderId: dns.selectedProviderId,
    hasDnsProviders: dns.hasDnsProviders,
    loadingInitial,
    statusLoaded,
    certsLoaded: certsTab.certsLoaded,
    zones: dns.zones,
    selectedZoneId: dns.selectedZoneId,
    loadingZones: dns.loadingZones,
    records: dns.records,
    loadingRecords: dns.loadingRecords,
    busyRecordId: dns.busyRecordId,
    batchBusy: dns.batchBusy,
    dnsImportModalOpen: dns.dnsImportModalOpen,
    exportingDns: dns.exportingDns,
    ...dns.dnsTable,
    certs: certsTab.certs,
    loadingCerts: certsTab.loadingCerts,
    searchQuery: certsTab.searchQuery,
    certFilter: certsTab.certFilter,
    busyCertDomain: certsTab.busyCertDomain,
    certEditorOpen: certsTab.certEditorOpen,
    certEditorMode: certsTab.certEditorMode,
    certReplaceDomain: certsTab.certReplaceDomain,
    certPushOpen: certsTab.certPushOpen,
    certPushTarget: certsTab.certPushTarget,
    dnsModalOpen: dns.dnsModalOpen,
    editingDnsRecord: dns.editingDnsRecord,
    quickBindModalOpen: dns.quickBindModalOpen,
    mountedModals,
    providerOptions: dns.providerOptions,
    activeProviderId: dns.activeProviderId,
    isCloudflareProvider: dns.isCloudflareProvider,
    zoneOptions: dns.zoneOptions,
    selectedZone: dns.selectedZone,
    ttlPresets: dns.ttlPresets,
    unifiedCerts: certsTab.unifiedCerts,
    showSubToolbar,
    filteredCerts: certsTab.filteredCerts,
    certFilterCounts: certsTab.certFilterCounts,
    loadRecords: dns.loadRecords,
    refresh: initTab,
    refreshDnsRecords: dns.refreshDnsRecords,
    handleProviderSelect: dns.handleProviderSelect,
    handleZoneSelect: dns.handleZoneSelect,
    openDnsProviderSettings,
    openAddCertModal: certsTab.openAddCertModal,
    openReplaceCertModal: certsTab.openReplaceCertModal,
    openPushModal: certsTab.openPushModal,
    openQuickBindModal: dns.openQuickBindModal,
    handleQuickBindSaved,
    openCreateRecordModal: dns.openCreateRecordModal,
    openEditRecordModal: dns.openEditRecordModal,
    handleCertSaved: certsTab.handleCertSaved,
    handleCertPushed: certsTab.handleCertPushed,
    handleWorkerCertIssued: certsTab.handleWorkerCertIssued,
    handleRenewCert: certsTab.handleRenewCert,
    handleDeleteCert: certsTab.handleDeleteCert,
    handleToggleAutoSyncNewWorkers: certsTab.handleToggleAutoSyncNewWorkers,
    handleToggleAutoRenew: certsTab.handleToggleAutoRenew,
    handleReissueWorkerCert: certsTab.handleReissueWorkerCert,
    toggleRecordProxied: dns.toggleRecordProxied,
    deleteDnsRecord: dns.deleteDnsRecord,
    handleExportDns: dns.handleExportDns,
    handleBatchProxy: dns.handleBatchProxy,
    handleBatchSetTtl: dns.handleBatchSetTtl,
    handleBatchDeleteDns: dns.handleBatchDeleteDns,
    handleTopRefresh,
  };
}

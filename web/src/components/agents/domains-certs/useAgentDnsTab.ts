import { computed, ref } from 'vue';
import { confirmAction } from '@/composables/useConfirm.js';
import {
  batchAgentCloudflareDns,
  deleteAgentCloudflareDns,
  exportAgentCloudflareDns,
  fetchAgentCloudflareDns,
  fetchAgentDnsProviders,
  fetchAgentDnsZones,
  saveAgentCloudflareDns,
} from '@/lib/agent-api.js';
import { getDnsProviderTypeLabelKey } from './types.js';
import { PROXYABLE_DNS_TYPES, useDnsRecordsTable } from '../composables/useDnsRecordsTable.js';
import type { DnsProviderInfo, DnsRecord, DnsZone } from '../types.js';

export interface UseAgentDnsTabContext {
  t: (key: string, params?: Record<string, unknown>) => string;
  emit: (event: 'flash', message: string, isError?: boolean) => void;
  getLoadSeq: () => number;
  isUnmounted: () => boolean;
}

export function useAgentDnsTab(ctx: UseAgentDnsTabContext) {
  const { t, emit, getLoadSeq, isUnmounted } = ctx;

  const dnsProviders = ref<DnsProviderInfo[]>([]);
  const selectedProviderId = ref('');
  const hasDnsProviders = computed(() => dnsProviders.value.length > 0);
  let recordsLoadSeq = 0;

  const zones = ref<DnsZone[]>([]);
  const selectedZoneId = ref('');
  const loadingZones = ref(false);
  const records = ref<DnsRecord[]>([]);
  const loadingRecords = ref(false);
  const busyRecordId = ref('');
  const batchBusy = ref(false);
  const dnsImportModalOpen = ref(false);
  const exportingDns = ref(false);

  const dnsModalOpen = ref(false);
  const editingDnsRecord = ref<DnsRecord | null>(null);
  const quickBindModalOpen = ref(false);

  const dnsTable = useDnsRecordsTable(records, batchBusy);
  const { dnsSortKey, pruneDnsSelection, clearDnsSelection, resetDnsFilters, selectedDnsRecords, setDnsPage } =
    dnsTable;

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

  function bumpRecordsLoadSeq() {
    recordsLoadSeq += 1;
  }

  function resetDnsState() {
    bumpRecordsLoadSeq();
    dnsProviders.value = [];
    selectedProviderId.value = '';
    loadingZones.value = false;
    loadingRecords.value = false;
    zones.value = [];
    records.value = [];
    selectedZoneId.value = '';
    setDnsPage(1);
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

  async function loadDnsProviders(seq: number = getLoadSeq()): Promise<boolean> {
    try {
      const res = await fetchAgentDnsProviders<{ success: boolean; providers?: DnsProviderInfo[] }>();
      if (seq !== getLoadSeq() || isUnmounted()) return false;
      dnsProviders.value = Array.isArray(res.providers) ? res.providers : [];
      reconcileSelectedProvider();
      return dnsProviders.value.length > 0;
    } catch {
      if (seq !== getLoadSeq() || isUnmounted()) return false;
      dnsProviders.value = [];
      selectedProviderId.value = '';
      return false;
    }
  }

  async function loadRecords(zoneId: string, seq?: number, opts: { silent?: boolean } = {}) {
    const targetSeq = typeof seq === 'number' ? seq : getLoadSeq();
    const reqSeq = ++recordsLoadSeq;
    const providerId = activeProviderId.value;
    if (!zoneId || !hasDnsProviders.value) {
      if (
        targetSeq === getLoadSeq() &&
        reqSeq === recordsLoadSeq &&
        !isUnmounted() &&
        selectedZoneId.value === zoneId
      ) {
        records.value = [];
        clearDnsSelection();
      }
      if (targetSeq === getLoadSeq() && reqSeq === recordsLoadSeq && !isUnmounted() && !opts.silent) {
        loadingRecords.value = false;
      }
      return;
    }
    if (!opts.silent) {
      loadingRecords.value = true;
    }
    try {
      const res = await fetchAgentCloudflareDns<{ success: boolean; records?: DnsRecord[]; error?: string }>(
        zoneId,
        providerId,
      );
      if (
        targetSeq !== getLoadSeq() ||
        reqSeq !== recordsLoadSeq ||
        isUnmounted() ||
        selectedZoneId.value !== zoneId ||
        providerId !== activeProviderId.value
      ) {
        return;
      }
      records.value = Array.isArray(res.records) ? res.records : [];
      pruneDnsSelection();
    } catch (err) {
      if (
        !opts.silent &&
        targetSeq === getLoadSeq() &&
        reqSeq === recordsLoadSeq &&
        !isUnmounted() &&
        selectedZoneId.value === zoneId &&
        providerId === activeProviderId.value
      ) {
        emit('flash', err instanceof Error ? err.message : String(err), true);
      }
    } finally {
      if (targetSeq === getLoadSeq() && reqSeq === recordsLoadSeq && !isUnmounted() && !opts.silent) {
        loadingRecords.value = false;
      }
    }
  }

  async function loadZones(seq?: number, preferredZoneId?: string, opts: { silent?: boolean } = {}) {
    const targetSeq = typeof seq === 'number' ? seq : getLoadSeq();
    if (!hasDnsProviders.value) {
      if (targetSeq === getLoadSeq() && !isUnmounted()) {
        zones.value = [];
        records.value = [];
      }
      return;
    }
    const providerId = activeProviderId.value;
    if (!opts.silent) {
      loadingZones.value = true;
    }
    try {
      const res = await fetchAgentDnsZones<{ success: boolean; zones?: DnsZone[]; error?: string }>(providerId);
      if (targetSeq !== getLoadSeq() || isUnmounted() || providerId !== activeProviderId.value) return;
      zones.value = Array.isArray(res.zones) ? res.zones : [];
      if (preferredZoneId && zones.value.some((z) => z.id === preferredZoneId)) {
        selectedZoneId.value = preferredZoneId;
      } else if (zones.value.length > 0 && !zones.value.some((z) => z.id === selectedZoneId.value)) {
        selectedZoneId.value = zones.value[0].id;
      }
      if (selectedZoneId.value) {
        await loadRecords(selectedZoneId.value, targetSeq, opts);
      } else {
        records.value = [];
      }
    } catch (err) {
      if (!opts.silent && targetSeq === getLoadSeq() && !isUnmounted() && providerId === activeProviderId.value) {
        emit('flash', err instanceof Error ? err.message : String(err), true);
      }
    } finally {
      if (targetSeq === getLoadSeq() && !isUnmounted() && !opts.silent) {
        loadingZones.value = false;
      }
    }
  }

  function handleProviderSelect(providerId: string) {
    if (!providerId || providerId === selectedProviderId.value) return;
    bumpRecordsLoadSeq();
    selectedProviderId.value = providerId;
    selectedZoneId.value = '';
    zones.value = [];
    records.value = [];
    clearDnsSelection();
    resetDnsFilters();
    setDnsPage(1);
    dnsSortKey.value = null;
    void loadZones();
  }

  function handleZoneSelect(zoneId: string) {
    if (!zoneId || zoneId === selectedZoneId.value) return;
    bumpRecordsLoadSeq();
    selectedZoneId.value = zoneId;
    records.value = [];
    clearDnsSelection();
    resetDnsFilters();
    setDnsPage(1);
    dnsSortKey.value = null;
    void loadRecords(zoneId);
  }

  function openQuickBindModal() {
    quickBindModalOpen.value = true;
  }

  function applyQuickBindSaved(payload: { providerId: string; zoneId: string; recordName: string; workerId: string }) {
    if (payload.providerId && payload.providerId !== selectedProviderId.value) {
      bumpRecordsLoadSeq();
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
  }

  function openCreateRecordModal() {
    editingDnsRecord.value = null;
    dnsModalOpen.value = true;
  }

  function openEditRecordModal(rec: DnsRecord) {
    editingDnsRecord.value = rec;
    dnsModalOpen.value = true;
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

    const targets = selectedDnsRecords.value.filter(
      (r) => r.id && PROXYABLE_DNS_TYPES.has((r.type || '').toUpperCase()),
    );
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
          nextProxied
            ? 'agents.modals.cloudflare.batchProxyOnSuccess'
            : 'agents.modals.cloudflare.batchProxyOffSuccess',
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

  async function refreshDnsRecords() {
    if (hasDnsProviders.value && selectedZoneId.value) {
      await loadRecords(selectedZoneId.value);
    }
  }

  return {
    dnsProviders,
    selectedProviderId,
    hasDnsProviders,
    zones,
    selectedZoneId,
    loadingZones,
    records,
    loadingRecords,
    busyRecordId,
    batchBusy,
    dnsImportModalOpen,
    exportingDns,
    dnsModalOpen,
    editingDnsRecord,
    quickBindModalOpen,
    dnsTable,
    providerOptions,
    activeProviderId,
    isCloudflareProvider,
    zoneOptions,
    selectedZone,
    ttlPresets,
    bumpRecordsLoadSeq,
    resetDnsState,
    loadDnsProviders,
    loadZones,
    loadRecords,
    refreshDnsRecords,
    handleProviderSelect,
    handleZoneSelect,
    openQuickBindModal,
    applyQuickBindSaved,
    openCreateRecordModal,
    openEditRecordModal,
    toggleRecordProxied,
    deleteDnsRecord,
    handleExportDns,
    handleBatchProxy,
    handleBatchSetTtl,
    handleBatchDeleteDns,
  };
}

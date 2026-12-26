import { computed, ref } from 'vue';
import { confirmAction } from '@/composables/useConfirm.js';
import {
  deleteAgentCert,
  fetchAgentCerts,
  issueAgentWorkerCert,
  patchAgentCert,
  renewAgentCert,
} from '@/lib/agent-api.js';
import {
  formatCertIssuer,
  formatCertKeyType,
  isSupportedCertKeyType,
  type CertFilter,
  type CertKind,
  type UnifiedCertRow,
} from './types.js';
import type { ManagedCertInfo, WorkerInfo } from '../types.js';

export interface UseAgentCertsTabContext {
  t: (key: string, params?: Record<string, unknown>) => string;
  getWorkers: () => WorkerInfo[];
  emit: (event: 'flash', message: string, isError?: boolean) => void;
  getLoadSeq: () => number;
  isUnmounted: () => boolean;
  scheduleDelayedWorkerRefresh: () => void;
}

export function useAgentCertsTab(ctx: UseAgentCertsTabContext) {
  const { t, getWorkers, emit, getLoadSeq, isUnmounted, scheduleDelayedWorkerRefresh } = ctx;

  const certs = ref<ManagedCertInfo[]>([]);
  const loadingCerts = ref(false);
  const certsLoaded = ref(false);
  const searchQuery = ref('');
  const certFilter = ref<CertFilter>('all');
  const busyCertDomain = ref('');

  const certEditorOpen = ref(false);
  const certEditorMode = ref<'auto' | 'custom'>('auto');
  const certReplaceDomain = ref('');
  const certPushOpen = ref(false);
  const certPushTarget = ref<ManagedCertInfo | null>(null);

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
    for (const wk of getWorkers()) {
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

  function workerNameById(id: string): string {
    return getWorkers().find((w) => w.id === id)?.name || id;
  }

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

  function resetCertsState() {
    certsLoaded.value = false;
    certs.value = [];
  }

  async function loadMasterCerts(seq?: number, opts: { silent?: boolean } = {}) {
    const targetSeq = typeof seq === 'number' ? seq : getLoadSeq();
    if (!opts.silent) {
      loadingCerts.value = true;
    }
    try {
      const res = await fetchAgentCerts<{ success: boolean; certs?: ManagedCertInfo[] }>();
      if (targetSeq !== getLoadSeq() || isUnmounted()) return;
      certs.value = Array.isArray(res.certs) ? res.certs : [];
    } catch (err) {
      if (!opts.silent && targetSeq === getLoadSeq() && !isUnmounted()) {
        emit('flash', err instanceof Error ? err.message : String(err), true);
      }
    } finally {
      if (targetSeq === getLoadSeq() && !isUnmounted()) {
        certsLoaded.value = true;
        if (!opts.silent) {
          loadingCerts.value = false;
        }
      }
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

  return {
    certs,
    loadingCerts,
    certsLoaded,
    searchQuery,
    certFilter,
    busyCertDomain,
    certEditorOpen,
    certEditorMode,
    certReplaceDomain,
    certPushOpen,
    certPushTarget,
    unifiedCerts,
    filteredCerts,
    certFilterCounts,
    resetCertsState,
    loadMasterCerts,
    openAddCertModal,
    openReplaceCertModal,
    openPushModal,
    handleCertSaved,
    handleCertPushed,
    handleWorkerCertIssued,
    handleRenewCert,
    handleDeleteCert,
    handleToggleAutoSyncNewWorkers,
    handleToggleAutoRenew,
    handleReissueWorkerCert,
  };
}

<script lang="ts" setup>
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import {
  AlertTriangle,
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  Check,
  ChevronDown,
  Cloud,
  Download,
  KeyRound,
  Link2,
  Loader2,
  Minus,
  Plus,
  RefreshCw,
  Search,
  Send,
  ShieldCheck,
  SlidersHorizontal,
  Trash2,
  Upload,
} from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { confirmAction } from '@/composables/useConfirm.js';
import { readPreference, writePreference } from '@/utils/local-preference.js';
import {
  batchAgentCloudflareDns,
  deleteAgentCert,
  deleteAgentCloudflareDns,
  exportAgentCloudflareDns,
  fetchAgentCerts,
  fetchAgentCloudflareDns,
  fetchAgentCloudflareZones,
  fetchAgentDnsProviders,
  issueWorkerCert,
  patchAgentCert,
  renewAgentCert,
  saveAgentCloudflareDns,
} from '@/lib/agent-api.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu/index.js';
import MoreActionsMenu from '@/components/shared/MoreActionsMenu.vue';
import CertEditorModal from './modals/CertEditorModal.vue';
import CertPushModal from './modals/CertPushModal.vue';
import DnsImportModal from './modals/DnsImportModal.vue';
import DnsProvidersModal from './modals/DnsProvidersModal.vue';
import DnsRecordModal from './modals/DnsRecordModal.vue';
import { BLURRED_IP_CLASS } from './constants.js';
import type { CloudflareDnsRecord, CloudflareZone, DnsProviderInfo, ManagedCertInfo, WorkerInfo } from './types.js';

type DomainsSubTab = 'dns' | 'certs';
type CertKind = 'dns' | 'custom' | 'worker';
type CertFilter = 'all' | CertKind;
type DnsTypeFilter = 'all' | 'A' | 'AAAA' | 'CNAME' | 'TXT';
type DnsProxyFilter = 'all' | 'proxied' | 'dns-only';
type DnsSortKey = 'name' | 'type' | 'content' | 'proxied' | 'ttl' | 'comment' | 'createdOn' | 'modifiedOn';
type DnsOptionalColumn = 'tags' | 'comment' | 'createdOn' | 'modifiedOn';
type DnsVisibleColumns = Record<DnsOptionalColumn, boolean>;

interface UnifiedCertRow {
  id: string;
  kind: CertKind;
  domain: string;
  domains: string[];
  issuer: string;
  notAfter?: string;
  daysLeft: number;
  autoRenew: boolean;
  autoSyncNewWorkers: boolean;
  usedByPanelTls: boolean;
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
    pendingQuickBindRequest?: { workerId: string; seq: number } | null;
  }>(),
  {
    hideIp: false,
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
const selectedDnsIds = ref<string[]>([]);
const lastClickedDnsIndex = ref<number | null>(null);
const batchBusy = ref(false);
const dnsSearchQuery = ref('');
const dnsTypeFilter = ref<DnsTypeFilter>('all');
const dnsProxyFilter = ref<DnsProxyFilter>('all');
const dnsSortKey = ref<DnsSortKey | null>(null);
const dnsSortDir = ref<'asc' | 'desc'>('asc');
const dnsImportModalOpen = ref(false);
const exportingDns = ref(false);

const PROXYABLE_DNS_TYPES = new Set(['A', 'AAAA', 'CNAME']);
const DNS_NATURAL_COLLATOR = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' });
const DNS_COLUMNS_PREF_KEY = 'mihub_cf_dns_visible_columns';
const DEFAULT_DNS_VISIBLE_COLUMNS: DnsVisibleColumns = {
  tags: false,
  comment: true,
  createdOn: false,
  modifiedOn: false,
};

function parseDnsVisibleColumns(raw: unknown): DnsVisibleColumns | undefined {
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return undefined;
  const obj = raw as Record<string, unknown>;
  return {
    tags: typeof obj.tags === 'boolean' ? obj.tags : DEFAULT_DNS_VISIBLE_COLUMNS.tags,
    comment: typeof obj.comment === 'boolean' ? obj.comment : DEFAULT_DNS_VISIBLE_COLUMNS.comment,
    createdOn: typeof obj.createdOn === 'boolean' ? obj.createdOn : DEFAULT_DNS_VISIBLE_COLUMNS.createdOn,
    modifiedOn: typeof obj.modifiedOn === 'boolean' ? obj.modifiedOn : DEFAULT_DNS_VISIBLE_COLUMNS.modifiedOn,
  };
}

const dnsVisibleColumns = ref<DnsVisibleColumns>(
  readPreference(DNS_COLUMNS_PREF_KEY, parseDnsVisibleColumns, { ...DEFAULT_DNS_VISIBLE_COLUMNS }),
);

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
    label: `${p.name}${p.isDefault ? ` (${t('agents.modals.cloudflare.providerDefaultBadge')})` : ''}`,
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

const hasActiveDnsFilter = computed(
  () => Boolean(dnsSearchQuery.value.trim()) || dnsTypeFilter.value !== 'all' || dnsProxyFilter.value !== 'all',
);

const dnsTypeCounts = computed(() => {
  const counts: Record<DnsTypeFilter, number> = {
    all: records.value.length,
    A: 0,
    AAAA: 0,
    CNAME: 0,
    TXT: 0,
  };
  for (const r of records.value) {
    const tName = (r.type || '').toUpperCase();
    if (tName === 'A' || tName === 'AAAA' || tName === 'CNAME' || tName === 'TXT') {
      counts[tName] += 1;
    }
  }
  return counts;
});

function getDnsProxyRank(rec: CloudflareDnsRecord): number {
  if ((rec.type || '').toUpperCase() === 'TXT') return -1;
  return rec.proxied ? 2 : 1;
}

function compareDnsRecords(
  a: CloudflareDnsRecord,
  b: CloudflareDnsRecord,
  key: DnsSortKey,
  dir: 'asc' | 'desc',
): number {
  let cmp = 0;
  switch (key) {
    case 'name':
      cmp = DNS_NATURAL_COLLATOR.compare(a.name || '', b.name || '');
      break;
    case 'type':
      cmp = (a.type || '').localeCompare(b.type || '');
      break;
    case 'content':
      cmp = DNS_NATURAL_COLLATOR.compare(a.content || '', b.content || '');
      break;
    case 'proxied':
      cmp = getDnsProxyRank(a) - getDnsProxyRank(b);
      break;
    case 'ttl':
      cmp = (a.ttl || 1) - (b.ttl || 1);
      break;
    case 'comment':
      cmp = DNS_NATURAL_COLLATOR.compare(a.comment || '', b.comment || '');
      break;
    case 'createdOn':
      cmp = (Date.parse(a.created_on || '') || 0) - (Date.parse(b.created_on || '') || 0);
      break;
    case 'modifiedOn':
      cmp = (Date.parse(a.modified_on || '') || 0) - (Date.parse(b.modified_on || '') || 0);
      break;
  }
  return dir === 'desc' ? -cmp : cmp;
}

const filteredDnsRecords = computed(() => {
  const q = dnsSearchQuery.value.trim().toLowerCase();
  const typeF = dnsTypeFilter.value;
  const proxyF = dnsProxyFilter.value;

  const matched = records.value.filter((rec) => {
    const recType = (rec.type || '').toUpperCase();
    if (typeF !== 'all' && recType !== typeF) return false;
    if (proxyF === 'proxied' && !rec.proxied) return false;
    if (proxyF === 'dns-only' && Boolean(rec.proxied)) return false;
    if (q) {
      const hit =
        (rec.name || '').toLowerCase().includes(q) ||
        (rec.content || '').toLowerCase().includes(q) ||
        recType.toLowerCase().includes(q) ||
        (rec.comment || '').toLowerCase().includes(q) ||
        (rec.tags || []).some((tag) => tag.toLowerCase().includes(q));
      if (!hit) return false;
    }
    return true;
  });

  if (!dnsSortKey.value) return matched;
  const sortKey = dnsSortKey.value;
  const sortDir = dnsSortDir.value;
  return [...matched].sort((a, b) => compareDnsRecords(a, b, sortKey, sortDir));
});

const selectableDnsIds = computed(() => filteredDnsRecords.value.map((r) => String(r.id || '')).filter(Boolean));

const selectedDnsIdSet = computed(() => new Set(selectedDnsIds.value));

const selectedDnsRecords = computed(() =>
  filteredDnsRecords.value.filter((r) => r.id && selectedDnsIdSet.value.has(r.id)),
);

const allDnsSelected = computed(
  () => selectableDnsIds.value.length > 0 && selectableDnsIds.value.every((id) => selectedDnsIdSet.value.has(id)),
);

const someDnsSelected = computed(() => selectedDnsIds.value.length > 0 && !allDnsSelected.value);

watch([dnsSearchQuery, dnsTypeFilter, dnsProxyFilter], () => {
  pruneDnsSelection();
  lastClickedDnsIndex.value = null;
});

watch([dnsSortKey, dnsSortDir], () => {
  lastClickedDnsIndex.value = null;
});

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

async function handleToggleAutoSyncNewWorkers(row: UnifiedCertRow, nextVal: boolean) {
  if (row.kind === 'worker') return;
  busyCertDomain.value = row.domain;
  try {
    const res = await patchAgentCert<{ success?: boolean; cert?: ManagedCertInfo; error?: string }>(row.domain, {
      autoSyncNewWorkers: nextVal,
    });
    if (res && res.success === false) {
      emit('flash', res.error || t('agents.modals.cloudflare.autoSyncPolicyFailed'), true);
      return;
    }
    const updated = certs.value.find((c) => c.domain === row.domain);
    if (updated) {
      updated.autoSyncNewWorkers = res?.cert?.autoSyncNewWorkers ?? nextVal;
    }
    emit(
      'flash',
      nextVal
        ? t('agents.modals.cloudflare.autoSyncEnabledFlash', { domain: row.domain })
        : t('agents.modals.cloudflare.autoSyncDisabledFlash', { domain: row.domain }),
    );
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : t('agents.modals.cloudflare.autoSyncPolicyFailed'), true);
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

function clearDnsSelection() {
  selectedDnsIds.value = [];
  lastClickedDnsIndex.value = null;
}

function resetDnsFilters() {
  dnsSearchQuery.value = '';
  dnsTypeFilter.value = 'all';
  dnsProxyFilter.value = 'all';
}

function toggleDnsSort(key: DnsSortKey) {
  if (dnsSortKey.value !== key) {
    dnsSortKey.value = key;
    dnsSortDir.value = 'asc';
    return;
  }
  if (dnsSortDir.value === 'asc') {
    dnsSortDir.value = 'desc';
    return;
  }
  dnsSortKey.value = null;
  dnsSortDir.value = 'asc';
}

function getDnsAriaSort(key: DnsSortKey): 'ascending' | 'descending' | 'none' {
  if (dnsSortKey.value !== key) return 'none';
  return dnsSortDir.value === 'asc' ? 'ascending' : 'descending';
}

function toggleDnsColumn(col: DnsOptionalColumn) {
  const next: DnsVisibleColumns = {
    ...dnsVisibleColumns.value,
    [col]: !dnsVisibleColumns.value[col],
  };
  dnsVisibleColumns.value = next;
  writePreference(DNS_COLUMNS_PREF_KEY, next);
  if (!next[col] && dnsSortKey.value === col) {
    dnsSortKey.value = null;
  }
}

function resetDnsColumns() {
  dnsVisibleColumns.value = { ...DEFAULT_DNS_VISIBLE_COLUMNS };
  writePreference(DNS_COLUMNS_PREF_KEY, dnsVisibleColumns.value);
  if (dnsSortKey.value === 'createdOn' || dnsSortKey.value === 'modifiedOn') {
    dnsSortKey.value = null;
  }
}

function formatDnsTimestamp(iso?: string): string {
  if (!iso) return '-';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '-';
  const yyyy = d.getFullYear();
  const mm = String(d.getMonth() + 1).padStart(2, '0');
  const dd = String(d.getDate()).padStart(2, '0');
  const hh = String(d.getHours()).padStart(2, '0');
  const mi = String(d.getMinutes()).padStart(2, '0');
  return `${yyyy}-${mm}-${dd} ${hh}:${mi}`;
}

function pruneDnsSelection() {
  const valid = new Set(selectableDnsIds.value);
  selectedDnsIds.value = selectedDnsIds.value.filter((id) => valid.has(id));
  if (
    filteredDnsRecords.value.length === 0 ||
    (lastClickedDnsIndex.value !== null && lastClickedDnsIndex.value >= filteredDnsRecords.value.length)
  ) {
    lastClickedDnsIndex.value = null;
  }
}

function isDnsRowSelected(rec: CloudflareDnsRecord): boolean {
  return Boolean(rec.id && selectedDnsIdSet.value.has(rec.id));
}

function toggleSelectAllDns() {
  selectedDnsIds.value = allDnsSelected.value ? [] : [...selectableDnsIds.value];
  lastClickedDnsIndex.value = null;
}

function toggleDnsSelection(index: number, rec: CloudflareDnsRecord, shiftKey: boolean) {
  const rowId = String(rec.id || '');
  if (!rowId) return;

  const list = filteredDnsRecords.value;
  const nextSet = new Set(selectedDnsIds.value);
  const anchorIdx = lastClickedDnsIndex.value;
  if (shiftKey && anchorIdx !== null && anchorIdx >= 0 && anchorIdx < list.length) {
    const anchorId = String(list[anchorIdx]?.id || '');
    const targetChecked = anchorId ? nextSet.has(anchorId) : !nextSet.has(rowId);
    const start = Math.min(anchorIdx, index);
    const end = Math.max(anchorIdx, index);
    for (let i = start; i <= end; i += 1) {
      const id = String(list[i]?.id || '');
      if (!id) continue;
      if (targetChecked) {
        nextSet.add(id);
      } else {
        nextSet.delete(id);
      }
    }
    selectedDnsIds.value = [...nextSet];
    return;
  }

  if (nextSet.has(rowId)) {
    nextSet.delete(rowId);
  } else {
    nextSet.add(rowId);
  }
  selectedDnsIds.value = [...nextSet];
  lastClickedDnsIndex.value = index;
}

function handleDnsRowClick(index: number, rec: CloudflareDnsRecord, event: MouseEvent) {
  if (!event.shiftKey || batchBusy.value) return;
  const target = event.target as HTMLElement | null;
  if (target?.closest('button, a, input, select, [role="switch"], [role="checkbox"]')) return;
  toggleDnsSelection(index, rec, true);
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
      return;
    }
    emit('flash', t('agents.modals.cloudflare.batchDeleteSuccess', { count: targets.length }));
    clearDnsSelection();
    await loadRecords(zoneId);
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : t('agents.modals.cloudflare.batchDnsFailed'), true);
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

          <button
            v-if="activeTab === 'certs'"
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
                :placeholder="t('agents.modals.cloudflare.searchDnsPlaceholder')"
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

              <DropdownMenu>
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
                        <span
                          v-if="row.usedByPanelTls"
                          class="px-1.5 py-0.5 rounded border border-status-warning-border bg-status-warning-bg text-[10px] text-status-warning"
                          data-testid="cert-panel-tls-badge"
                        >
                          {{ t('agents.modals.cloudflare.usedByPanelTlsBadge') }}
                        </span>
                        <span class="text-[10px] text-fg-subtle">
                          {{
                            row.autoRenew
                              ? t('agents.modals.cloudflare.autoRenewOn')
                              : t('agents.modals.cloudflare.autoRenewOff')
                          }}
                        </span>
                      </div>
                      <div class="flex flex-wrap items-center gap-2">
                        <span class="font-mono text-[11px] text-fg-muted">
                          {{ row.issuer || t('agents.modals.cloudflare.unknownIssuer') }}
                        </span>
                        <label
                          v-if="row.kind !== 'worker'"
                          class="inline-flex items-center gap-1.5 text-[11px] text-fg-muted cursor-pointer select-none"
                        >
                          <Switch
                            :disabled="busyCertDomain === row.domain"
                            :model-value="row.autoSyncNewWorkers"
                            data-testid="cert-auto-sync-toggle"
                            @update:model-value="(v) => handleToggleAutoSyncNewWorkers(row, Boolean(v))"
                          />
                          <span>{{ t('agents.modals.cloudflare.autoSyncNewWorkersShort') }}</span>
                        </label>
                      </div>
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
                          <DropdownMenuItem
                            :disabled="busyCertDomain === row.domain || row.usedByPanelTls"
                            :title="row.usedByPanelTls ? t('agents.modals.cloudflare.usedByPanelTlsDeleteHint') : undefined"
                            variant="destructive"
                            @select="handleDeleteCert(row.domain)"
                          >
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
              <span v-if="row.dnsProviderName" class="px-1.5 py-0.5 rounded border border-line bg-inset/60 text-[10px] text-fg-muted">
                {{ row.dnsProviderName }}
              </span>
              <span
                v-if="row.usedByPanelTls"
                class="px-1.5 py-0.5 rounded border border-status-warning-border bg-status-warning-bg text-[10px] text-status-warning"
              >
                {{ t('agents.modals.cloudflare.usedByPanelTlsBadge') }}
              </span>
              <span class="font-mono text-fg-muted">
                {{ row.issuer || t('agents.modals.cloudflare.unknownIssuer') }}
              </span>
              <span v-if="row.notAfter" class="font-mono text-fg-subtle"> · {{ formatExpiryDate(row.notAfter) }} </span>
            </div>

            <label
              v-if="row.kind !== 'worker'"
              class="inline-flex items-center gap-1.5 text-[11px] text-fg-muted cursor-pointer select-none"
            >
              <Switch
                :disabled="busyCertDomain === row.domain"
                :model-value="row.autoSyncNewWorkers"
                @update:model-value="(v) => handleToggleAutoSyncNewWorkers(row, Boolean(v))"
              />
              <span>{{ t('agents.modals.cloudflare.autoSyncNewWorkersShort') }}</span>
            </label>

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
                  :disabled="busyCertDomain === row.domain || row.usedByPanelTls"
                  :title="row.usedByPanelTls ? t('agents.modals.cloudflare.usedByPanelTlsDeleteHint') : undefined"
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
        <div
          v-else-if="filteredDnsRecords.length === 0"
          class="rounded-md border border-line bg-surface card-shadow p-6 flex flex-col items-center justify-center gap-2.5 text-fg-muted"
          data-testid="dns-empty-filtered"
        >
          <span>{{ t('agents.modals.cloudflare.emptyFilteredRecords') }}</span>
          <button
            class="inline-flex h-7 px-3 items-center justify-center rounded-md border border-line bg-transparent text-xs font-medium text-fg hover:border-line-strong hover:bg-hover transition-colors cursor-pointer"
            type="button"
            @click="resetDnsFilters"
          >
            {{ t('agents.modals.cloudflare.dnsFilterReset') }}
          </button>
        </div>
        <div v-else class="rounded-md border border-line bg-surface card-shadow overflow-hidden">
          <div
            v-if="selectedDnsIds.length > 0"
            class="flex flex-wrap items-center justify-between gap-2 px-3 py-2 border-b border-line bg-inset/70"
            data-testid="dns-batch-bar"
          >
            <div class="flex items-center gap-2">
              <span class="font-semibold text-fg" data-testid="dns-batch-count">
                {{ t('agents.modals.cloudflare.selectedDnsCount', { count: selectedDnsIds.length }) }}
              </span>
              <span class="hidden sm:inline text-[11px] text-fg-subtle">
                {{ t('agents.modals.cloudflare.shiftSelectHint') }}
              </span>
            </div>

            <div class="flex flex-wrap items-center gap-1.5">
              <button
                v-if="isCloudflareProvider"
                :disabled="batchBusy"
                class="inline-flex h-7 px-2.5 items-center justify-center whitespace-nowrap rounded-md border border-line bg-surface text-xs font-medium text-fg hover:border-line-strong hover:bg-hover transition-colors disabled:opacity-50 cursor-pointer"
                data-testid="dns-batch-proxy-on"
                type="button"
                @click="handleBatchProxy(true)"
              >
                {{ t('agents.modals.cloudflare.batchProxyOn') }}
              </button>
              <button
                v-if="isCloudflareProvider"
                :disabled="batchBusy"
                class="inline-flex h-7 px-2.5 items-center justify-center whitespace-nowrap rounded-md border border-line bg-surface text-xs font-medium text-fg hover:border-line-strong hover:bg-hover transition-colors disabled:opacity-50 cursor-pointer"
                data-testid="dns-batch-proxy-off"
                type="button"
                @click="handleBatchProxy(false)"
              >
                {{ t('agents.modals.cloudflare.batchProxyOff') }}
              </button>

              <DropdownMenu>
                <DropdownMenuTrigger as-child>
                  <button
                    :disabled="batchBusy"
                    class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-surface text-xs font-medium text-fg hover:border-line-strong hover:bg-hover transition-colors disabled:opacity-50 cursor-pointer"
                    data-testid="dns-batch-ttl-trigger"
                    type="button"
                  >
                    {{ t('agents.modals.cloudflare.batchSetTtl') }}
                    <ChevronDown class="h-3 w-3 text-fg-muted" />
                  </button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end" data-testid="dns-batch-ttl-menu">
                  <DropdownMenuItem
                    v-for="preset in ttlPresets"
                    :key="preset.value"
                    :data-testid="`dns-batch-ttl-${preset.value}`"
                    @select="handleBatchSetTtl(preset.value)"
                  >
                    {{ preset.label }}
                  </DropdownMenuItem>
                </DropdownMenuContent>
              </DropdownMenu>

              <button
                :disabled="batchBusy"
                class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-status-danger hover:border-status-danger-border hover:bg-status-danger-bg transition-colors disabled:opacity-50 cursor-pointer"
                data-testid="dns-batch-delete"
                type="button"
                @click="handleBatchDeleteDns"
              >
                <Loader2 v-if="batchBusy" class="h-3 w-3 animate-spin" />
                {{
                  batchBusy
                    ? t('agents.modals.cloudflare.batchDnsProcessing')
                    : t('agents.modals.cloudflare.batchDeleteDns')
                }}
              </button>
              <button
                :disabled="batchBusy"
                class="inline-flex h-7 px-2 items-center justify-center whitespace-nowrap rounded-md border border-transparent text-xs font-medium text-fg-muted hover:text-fg hover:bg-hover transition-colors disabled:opacity-50 cursor-pointer"
                data-testid="dns-batch-clear"
                type="button"
                @click="clearDnsSelection"
              >
                {{ t('agents.modals.cloudflare.clearDnsSelection') }}
              </button>
            </div>
          </div>

          <div class="overflow-x-auto">
            <table class="w-full text-left border-collapse" data-testid="dns-records-table">
              <thead>
                <tr class="border-b border-line bg-inset/60 text-[11px] text-fg-muted">
                  <th class="py-2 pl-3 pr-1 w-8">
                    <button
                      :aria-checked="allDnsSelected ? 'true' : someDnsSelected ? 'mixed' : 'false'"
                      :aria-label="t('agents.modals.cloudflare.selectAllDnsAria')"
                      :class="
                        allDnsSelected || someDnsSelected
                          ? 'border-accent bg-accent text-accent-fg'
                          : 'border-line-strong bg-inset text-transparent hover:border-fg-muted'
                      "
                      :disabled="selectableDnsIds.length === 0 || batchBusy"
                      class="flex h-4 w-4 shrink-0 items-center justify-center rounded border transition-colors cursor-pointer disabled:opacity-50"
                      data-testid="dns-select-all-checkbox"
                      role="checkbox"
                      type="button"
                      @click="toggleSelectAllDns"
                    >
                      <Minus v-if="someDnsSelected" class="h-3 w-3" />
                      <Check v-else class="h-3 w-3" />
                    </button>
                  </th>
                  <th :aria-sort="getDnsAriaSort('name')" class="py-2 px-3 font-medium whitespace-nowrap">
                    <button
                      :aria-label="
                        t('agents.modals.cloudflare.sortColumnAria', { column: t('agents.modals.cloudflare.colName') })
                      "
                      class="inline-flex items-center gap-1 hover:text-fg transition-colors cursor-pointer"
                      data-testid="dns-sort-name"
                      type="button"
                      @click="toggleDnsSort('name')"
                    >
                      <span>{{ t('agents.modals.cloudflare.colName') }}</span>
                      <ArrowUp v-if="dnsSortKey === 'name' && dnsSortDir === 'asc'" class="h-3 w-3 text-fg" />
                      <ArrowDown v-else-if="dnsSortKey === 'name' && dnsSortDir === 'desc'" class="h-3 w-3 text-fg" />
                      <ArrowUpDown v-else class="h-3 w-3 opacity-50" />
                    </button>
                  </th>
                  <th :aria-sort="getDnsAriaSort('type')" class="py-2 px-3 font-medium whitespace-nowrap">
                    <button
                      :aria-label="
                        t('agents.modals.cloudflare.sortColumnAria', { column: t('agents.modals.cloudflare.colType') })
                      "
                      class="inline-flex items-center gap-1 hover:text-fg transition-colors cursor-pointer"
                      data-testid="dns-sort-type"
                      type="button"
                      @click="toggleDnsSort('type')"
                    >
                      <span>{{ t('agents.modals.cloudflare.colType') }}</span>
                      <ArrowUp v-if="dnsSortKey === 'type' && dnsSortDir === 'asc'" class="h-3 w-3 text-fg" />
                      <ArrowDown v-else-if="dnsSortKey === 'type' && dnsSortDir === 'desc'" class="h-3 w-3 text-fg" />
                      <ArrowUpDown v-else class="h-3 w-3 opacity-50" />
                    </button>
                  </th>
                  <th :aria-sort="getDnsAriaSort('content')" class="py-2 px-3 font-medium whitespace-nowrap">
                    <button
                      :aria-label="
                        t('agents.modals.cloudflare.sortColumnAria', {
                          column: t('agents.modals.cloudflare.colContent'),
                        })
                      "
                      class="inline-flex items-center gap-1 hover:text-fg transition-colors cursor-pointer"
                      data-testid="dns-sort-content"
                      type="button"
                      @click="toggleDnsSort('content')"
                    >
                      <span>{{ t('agents.modals.cloudflare.colContent') }}</span>
                      <ArrowUp v-if="dnsSortKey === 'content' && dnsSortDir === 'asc'" class="h-3 w-3 text-fg" />
                      <ArrowDown
                        v-else-if="dnsSortKey === 'content' && dnsSortDir === 'desc'"
                        class="h-3 w-3 text-fg"
                      />
                      <ArrowUpDown v-else class="h-3 w-3 opacity-50" />
                    </button>
                  </th>
                  <th :aria-sort="getDnsAriaSort('proxied')" class="py-2 px-3 font-medium whitespace-nowrap">
                    <button
                      :aria-label="
                        t('agents.modals.cloudflare.sortColumnAria', {
                          column: t('agents.modals.cloudflare.colProxied'),
                        })
                      "
                      class="inline-flex items-center gap-1 hover:text-fg transition-colors cursor-pointer"
                      data-testid="dns-sort-proxied"
                      type="button"
                      @click="toggleDnsSort('proxied')"
                    >
                      <span>{{ t('agents.modals.cloudflare.colProxied') }}</span>
                      <ArrowUp v-if="dnsSortKey === 'proxied' && dnsSortDir === 'asc'" class="h-3 w-3 text-fg" />
                      <ArrowDown
                        v-else-if="dnsSortKey === 'proxied' && dnsSortDir === 'desc'"
                        class="h-3 w-3 text-fg"
                      />
                      <ArrowUpDown v-else class="h-3 w-3 opacity-50" />
                    </button>
                  </th>
                  <th :aria-sort="getDnsAriaSort('ttl')" class="py-2 px-3 font-medium whitespace-nowrap">
                    <button
                      :aria-label="t('agents.modals.cloudflare.sortColumnAria', { column: 'TTL' })"
                      class="inline-flex items-center gap-1 hover:text-fg transition-colors cursor-pointer"
                      data-testid="dns-sort-ttl"
                      type="button"
                      @click="toggleDnsSort('ttl')"
                    >
                      <span>TTL</span>
                      <ArrowUp v-if="dnsSortKey === 'ttl' && dnsSortDir === 'asc'" class="h-3 w-3 text-fg" />
                      <ArrowDown v-else-if="dnsSortKey === 'ttl' && dnsSortDir === 'desc'" class="h-3 w-3 text-fg" />
                      <ArrowUpDown v-else class="h-3 w-3 opacity-50" />
                    </button>
                  </th>
                  <th v-if="dnsVisibleColumns.tags" class="py-2 px-3 font-medium whitespace-nowrap">
                    {{ t('agents.modals.cloudflare.colTags') }}
                  </th>
                  <th
                    v-if="dnsVisibleColumns.comment"
                    :aria-sort="getDnsAriaSort('comment')"
                    class="py-2 px-3 font-medium whitespace-nowrap"
                  >
                    <button
                      :aria-label="
                        t('agents.modals.cloudflare.sortColumnAria', {
                          column: t('agents.modals.cloudflare.colComment'),
                        })
                      "
                      class="inline-flex items-center gap-1 hover:text-fg transition-colors cursor-pointer"
                      data-testid="dns-sort-comment"
                      type="button"
                      @click="toggleDnsSort('comment')"
                    >
                      <span>{{ t('agents.modals.cloudflare.colComment') }}</span>
                      <ArrowUp v-if="dnsSortKey === 'comment' && dnsSortDir === 'asc'" class="h-3 w-3 text-fg" />
                      <ArrowDown
                        v-else-if="dnsSortKey === 'comment' && dnsSortDir === 'desc'"
                        class="h-3 w-3 text-fg"
                      />
                      <ArrowUpDown v-else class="h-3 w-3 opacity-50" />
                    </button>
                  </th>
                  <th
                    v-if="dnsVisibleColumns.createdOn"
                    :aria-sort="getDnsAriaSort('createdOn')"
                    class="py-2 px-3 font-medium whitespace-nowrap"
                  >
                    <button
                      :aria-label="
                        t('agents.modals.cloudflare.sortColumnAria', {
                          column: t('agents.modals.cloudflare.colCreatedOn'),
                        })
                      "
                      class="inline-flex items-center gap-1 hover:text-fg transition-colors cursor-pointer"
                      data-testid="dns-sort-createdOn"
                      type="button"
                      @click="toggleDnsSort('createdOn')"
                    >
                      <span>{{ t('agents.modals.cloudflare.colCreatedOn') }}</span>
                      <ArrowUp v-if="dnsSortKey === 'createdOn' && dnsSortDir === 'asc'" class="h-3 w-3 text-fg" />
                      <ArrowDown
                        v-else-if="dnsSortKey === 'createdOn' && dnsSortDir === 'desc'"
                        class="h-3 w-3 text-fg"
                      />
                      <ArrowUpDown v-else class="h-3 w-3 opacity-50" />
                    </button>
                  </th>
                  <th
                    v-if="dnsVisibleColumns.modifiedOn"
                    :aria-sort="getDnsAriaSort('modifiedOn')"
                    class="py-2 px-3 font-medium whitespace-nowrap"
                  >
                    <button
                      :aria-label="
                        t('agents.modals.cloudflare.sortColumnAria', {
                          column: t('agents.modals.cloudflare.colModifiedOn'),
                        })
                      "
                      class="inline-flex items-center gap-1 hover:text-fg transition-colors cursor-pointer"
                      data-testid="dns-sort-modifiedOn"
                      type="button"
                      @click="toggleDnsSort('modifiedOn')"
                    >
                      <span>{{ t('agents.modals.cloudflare.colModifiedOn') }}</span>
                      <ArrowUp v-if="dnsSortKey === 'modifiedOn' && dnsSortDir === 'asc'" class="h-3 w-3 text-fg" />
                      <ArrowDown
                        v-else-if="dnsSortKey === 'modifiedOn' && dnsSortDir === 'desc'"
                        class="h-3 w-3 text-fg"
                      />
                      <ArrowUpDown v-else class="h-3 w-3 opacity-50" />
                    </button>
                  </th>
                  <th class="py-2 px-3 font-medium text-right whitespace-nowrap">
                    {{ t('agents.modals.cloudflare.colActions') }}
                  </th>
                </tr>
              </thead>
              <tbody>
                <tr
                  v-for="(rec, idx) in filteredDnsRecords"
                  :key="rec.id || `${rec.type}-${rec.name}`"
                  :class="[
                    'border-b border-line/60 last:border-b-0 transition-colors',
                    isDnsRowSelected(rec) ? 'bg-accent/5' : 'hover:bg-hover/40',
                  ]"
                  :data-testid="rec.id ? `dns-record-row-${rec.id}` : undefined"
                  @click="(e) => handleDnsRowClick(idx, rec, e)"
                  @mousedown="
                    (e) => {
                      if (e.shiftKey) e.preventDefault();
                    }
                  "
                >
                  <td class="py-2 pl-3 pr-1 whitespace-nowrap">
                    <button
                      :aria-checked="isDnsRowSelected(rec)"
                      :aria-label="t('agents.modals.cloudflare.selectDnsRowAria', { name: rec.name })"
                      :class="
                        isDnsRowSelected(rec)
                          ? 'border-accent bg-accent text-accent-fg'
                          : 'border-line-strong bg-inset text-transparent hover:border-fg-muted'
                      "
                      :data-testid="rec.id ? `dns-row-checkbox-${rec.id}` : undefined"
                      :disabled="!rec.id || batchBusy"
                      class="flex h-4 w-4 shrink-0 items-center justify-center rounded border transition-colors cursor-pointer disabled:opacity-50"
                      role="checkbox"
                      type="button"
                      @click.stop="toggleDnsSelection(idx, rec, $event.shiftKey)"
                    >
                      <Check class="h-3 w-3" />
                    </button>
                  </td>
                  <td class="py-2 px-3 font-mono text-fg whitespace-nowrap">{{ rec.name }}</td>
                  <td class="py-2 px-3 whitespace-nowrap">
                    <span class="px-1.5 py-0.5 rounded-md border border-line bg-hover font-mono text-[11px] text-fg">
                      {{ rec.type }}
                    </span>
                  </td>
                  <td
                    :title="hideIp && isIpRecord(rec) ? t('agents.modals.cloudflare.maskedIpTitle') : rec.content"
                    class="py-2 px-3 font-mono text-fg-muted max-w-55 truncate whitespace-nowrap"
                  >
                    <span :class="hideIp && isIpRecord(rec) ? BLURRED_IP_CLASS : ''" class="inline-block">{{
                      rec.content
                    }}</span>
                  </td>
                  <td class="py-2 px-3 whitespace-nowrap">
                    <Switch
                      v-if="isCloudflareProvider && rec.type !== 'TXT'"
                      :disabled="busyRecordId === rec.id || batchBusy"
                      :model-value="Boolean(rec.proxied)"
                      @update:model-value="(val) => toggleRecordProxied(rec, Boolean(val))"
                    />
                    <span v-else class="text-fg-muted">-</span>
                  </td>
                  <td class="py-2 px-3 font-mono text-fg-muted whitespace-nowrap">
                    {{ rec.ttl === 1 ? 'Auto' : rec.ttl }}
                  </td>
                  <td v-if="dnsVisibleColumns.tags" class="py-2 px-3 whitespace-nowrap">
                    <div v-if="rec.tags && rec.tags.length > 0" class="flex flex-wrap gap-1">
                      <span
                        v-for="tag in rec.tags"
                        :key="tag"
                        class="px-1.5 py-0.5 rounded border border-line bg-inset/60 font-mono text-[10px] text-fg-muted"
                      >
                        {{ tag }}
                      </span>
                    </div>
                    <span v-else class="text-fg-muted">-</span>
                  </td>
                  <td
                    v-if="dnsVisibleColumns.comment"
                    :title="rec.comment || ''"
                    class="py-2 px-3 text-fg-muted max-w-48 truncate whitespace-nowrap"
                  >
                    {{ rec.comment || '-' }}
                  </td>
                  <td
                    v-if="dnsVisibleColumns.createdOn"
                    :title="rec.created_on || ''"
                    class="py-2 px-3 font-mono text-fg-muted whitespace-nowrap"
                  >
                    {{ formatDnsTimestamp(rec.created_on) }}
                  </td>
                  <td
                    v-if="dnsVisibleColumns.modifiedOn"
                    :title="rec.modified_on || ''"
                    class="py-2 px-3 font-mono text-fg-muted whitespace-nowrap"
                  >
                    {{ formatDnsTimestamp(rec.modified_on) }}
                  </td>
                  <td class="py-2 px-3 text-right whitespace-nowrap space-x-1.5">
                    <button
                      :disabled="batchBusy"
                      class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50 cursor-pointer"
                      type="button"
                      @click="openEditRecordModal(rec)"
                    >
                      {{ t('agents.modals.cloudflare.editAction') }}
                    </button>
                    <button
                      :disabled="busyRecordId === rec.id || batchBusy"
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

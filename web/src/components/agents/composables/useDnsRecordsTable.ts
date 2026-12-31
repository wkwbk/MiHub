import { computed, ref, watch, type Ref } from 'vue';
import { readPreference, readRawPreference, writePreference, writeRawPreference } from '@/utils/local-preference.js';
import type { DnsRecord } from '../types.js';

export type DnsTypeFilter = 'all' | 'A' | 'AAAA' | 'CNAME' | 'TXT';
export type DnsProxyFilter = 'all' | 'proxied' | 'dns-only';
export type DnsSortKey = 'name' | 'type' | 'content' | 'proxied' | 'ttl' | 'comment' | 'createdOn' | 'modifiedOn';
export type DnsOptionalColumn = 'tags' | 'comment' | 'createdOn' | 'modifiedOn';
export type DnsVisibleColumns = Record<DnsOptionalColumn, boolean>;

export const DNS_PAGE_SIZE_OPTIONS = [25, 50, 100] as const;
export const DEFAULT_DNS_PAGE_SIZE = 25;
const DNS_PAGE_SIZE_PREF_KEY = 'mihub_cf_dns_page_size';

function parseDnsPageSize(raw: unknown): number {
  const parsed = typeof raw === 'number' ? raw : parseInt(String(raw ?? ''), 10);
  return DNS_PAGE_SIZE_OPTIONS.includes(parsed as (typeof DNS_PAGE_SIZE_OPTIONS)[number])
    ? parsed
    : DEFAULT_DNS_PAGE_SIZE;
}

export const PROXYABLE_DNS_TYPES = new Set(['A', 'AAAA', 'CNAME']);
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

function getDnsProxyRank(rec: DnsRecord): number {
  if ((rec.type || '').toUpperCase() === 'TXT') return -1;
  return rec.proxied ? 2 : 1;
}

export function compareDnsRecords(a: DnsRecord, b: DnsRecord, key: DnsSortKey, dir: 'asc' | 'desc'): number {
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

export function formatDnsTimestamp(iso?: string): string {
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

export function useDnsRecordsTable(records: Ref<DnsRecord[]>, batchBusy: Ref<boolean>) {
  const selectedDnsIds = ref<string[]>([]);
  const lastClickedDnsIndex = ref<number | null>(null);
  const dnsSearchQuery = ref('');
  const dnsTypeFilter = ref<DnsTypeFilter>('all');
  const dnsProxyFilter = ref<DnsProxyFilter>('all');
  const dnsSortKey = ref<DnsSortKey | null>(null);
  const dnsSortDir = ref<'asc' | 'desc'>('asc');
  const dnsVisibleColumns = ref<DnsVisibleColumns>(
    readPreference(DNS_COLUMNS_PREF_KEY, parseDnsVisibleColumns, { ...DEFAULT_DNS_VISIBLE_COLUMNS }),
  );
  const dnsCurrentPage = ref(1);
  const dnsPageSize = ref<number>(parseDnsPageSize(readRawPreference(DNS_PAGE_SIZE_PREF_KEY)));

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

  const dnsTotalPages = computed(() => Math.max(1, Math.ceil(filteredDnsRecords.value.length / dnsPageSize.value)));

  const paginatedDnsRecords = computed<DnsRecord[]>(() => {
    const safePage = Math.min(Math.max(dnsCurrentPage.value, 1), dnsTotalPages.value);
    const start = (safePage - 1) * dnsPageSize.value;
    return filteredDnsRecords.value.slice(start, start + dnsPageSize.value);
  });

  const allFilteredSelectableIds = computed(() =>
    filteredDnsRecords.value.map((r) => String(r.id || '')).filter(Boolean),
  );
  const selectableDnsIds = computed(() => paginatedDnsRecords.value.map((r) => String(r.id || '')).filter(Boolean));
  const selectedDnsIdSet = computed(() => new Set(selectedDnsIds.value));
  const selectedDnsRecords = computed(() =>
    filteredDnsRecords.value.filter((r) => r.id && selectedDnsIdSet.value.has(r.id)),
  );
  const allDnsSelected = computed(
    () => selectableDnsIds.value.length > 0 && selectableDnsIds.value.every((id) => selectedDnsIdSet.value.has(id)),
  );
  const someDnsSelected = computed(
    () => selectableDnsIds.value.some((id) => selectedDnsIdSet.value.has(id)) && !allDnsSelected.value,
  );

  function setDnsPage(page: number) {
    const clamped = Math.min(Math.max(Math.trunc(page) || 1, 1), dnsTotalPages.value);
    if (clamped !== dnsCurrentPage.value) {
      dnsCurrentPage.value = clamped;
      lastClickedDnsIndex.value = null;
    }
  }

  function setDnsPageSize(size: number) {
    const normalized = parseDnsPageSize(size);
    dnsPageSize.value = normalized;
    writeRawPreference(DNS_PAGE_SIZE_PREF_KEY, String(normalized));
    dnsCurrentPage.value = 1;
    lastClickedDnsIndex.value = null;
  }

  function pruneDnsSelection() {
    const valid = new Set(allFilteredSelectableIds.value);
    selectedDnsIds.value = selectedDnsIds.value.filter((id) => valid.has(id));
    if (
      paginatedDnsRecords.value.length === 0 ||
      (lastClickedDnsIndex.value !== null && lastClickedDnsIndex.value >= paginatedDnsRecords.value.length)
    ) {
      lastClickedDnsIndex.value = null;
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
    dnsCurrentPage.value = 1;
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

  function isDnsRowSelected(rec: DnsRecord): boolean {
    return Boolean(rec.id && selectedDnsIdSet.value.has(rec.id));
  }

  function toggleSelectAllDns() {
    const pageIds = selectableDnsIds.value;
    if (allDnsSelected.value) {
      const pageSet = new Set(pageIds);
      selectedDnsIds.value = selectedDnsIds.value.filter((id) => !pageSet.has(id));
    } else {
      const next = new Set(selectedDnsIds.value);
      for (const id of pageIds) {
        next.add(id);
      }
      selectedDnsIds.value = [...next];
    }
    lastClickedDnsIndex.value = null;
  }

  function toggleDnsSelection(index: number, rec: DnsRecord, shiftKey: boolean) {
    const rowId = String(rec.id || '');
    if (!rowId) return;

    const list = paginatedDnsRecords.value;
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

  function handleDnsRowClick(index: number, rec: DnsRecord, event: MouseEvent) {
    if (!event.shiftKey || batchBusy.value) return;
    const target = event.target as HTMLElement | null;
    if (target?.closest('button, a, input, select, [role="switch"], [role="checkbox"]')) return;
    toggleDnsSelection(index, rec, true);
  }

  watch([dnsSearchQuery, dnsTypeFilter, dnsProxyFilter], () => {
    dnsCurrentPage.value = 1;
    pruneDnsSelection();
    lastClickedDnsIndex.value = null;
  });

  watch(dnsTotalPages, (nextTotal) => {
    if (dnsCurrentPage.value > nextTotal) {
      dnsCurrentPage.value = nextTotal;
    }
  });

  watch([dnsSortKey, dnsSortDir], () => {
    lastClickedDnsIndex.value = null;
  });

  return {
    selectedDnsIds,
    dnsSearchQuery,
    dnsTypeFilter,
    dnsProxyFilter,
    dnsSortKey,
    dnsSortDir,
    dnsVisibleColumns,
    dnsCurrentPage,
    dnsPageSize,
    dnsTotalPages,
    hasActiveDnsFilter,
    dnsTypeCounts,
    filteredDnsRecords,
    paginatedDnsRecords,
    selectableDnsIds,
    selectedDnsRecords,
    allDnsSelected,
    someDnsSelected,
    setDnsPage,
    setDnsPageSize,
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
  };
}

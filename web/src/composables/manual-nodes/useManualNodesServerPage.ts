import { computed, getCurrentInstance, onUnmounted, ref, watch, type ComputedRef, type Ref } from 'vue';
import { fetchManualNodesPage, type ManualNodesPageData, type ManualNodesPageFacets } from '@/lib/api/resources.js';
import { QUERY_KEYS } from '@/lib/query-client.js';
import type { StoreResourceItem } from '@/queries/useAppDataQueries.js';
import { useSwrCache } from '@/composables/useSwrCache.js';
import { formatInspectCountryDisplay } from '@/composables/manual-nodes/country-display.js';
import type { NodeAttributeFilters, NodeAttributeOptions } from '@/composables/manual-nodes/filters.js';
import { hydrateItemTags } from '@/utils/tags.js';

export interface UseManualNodesServerPageOptions {
  enabled: boolean;
  itemsPerPage: Ref<number>;
  searchTerm: Ref<string>;
  activeTagFilters: Ref<string[]>;
  attrFilters: Ref<Required<NodeAttributeFilters>>;
  storeNodesById: ComputedRef<Map<string, StoreResourceItem>>;
  onErrorToast: (message: string) => void;
}

export function useManualNodesServerPage(options: UseManualNodesServerPageOptions) {
  const swr = useSwrCache<ManualNodesPageData>();

  const pageItems = ref<StoreResourceItem[]>([]);
  const totalCount = ref(0);
  const filteredCount = ref(0);
  const totalPages = ref(1);
  const currentPage = ref(1);
  const tags = ref<string[]>([]);
  const facets = ref<ManualNodesPageFacets>({ protocols: [], networks: [], countries: [] });
  const hasLoaded = ref(false);
  const isLoading = ref(false);
  const debouncedSearchTerm = ref('');

  let requestSeq = 0;
  let skipNextWatch = false;
  let searchDebounceTimer: ReturnType<typeof setTimeout> | null = null;

  if (options.enabled && getCurrentInstance()) {
    onUnmounted(() => {
      if (searchDebounceTimer !== null) {
        clearTimeout(searchDebounceTimer);
        searchDebounceTimer = null;
      }
    });
  }

  function buildParams() {
    return {
      page: currentPage.value,
      pageSize: options.itemsPerPage.value,
      q: debouncedSearchTerm.value,
      tags: options.activeTagFilters.value,
      protocol: options.attrFilters.value.protocol,
      country: options.attrFilters.value.country,
      network: options.attrFilters.value.network,
    };
  }

  function applyPageData(data: ManualNodesPageData): void {
    pageItems.value = (data.items || []).map((item) => hydrateItemTags({ ...item, isUpdating: false }));
    totalCount.value = Number(data.total) || 0;
    filteredCount.value = Number(data.filteredTotal) || 0;
    totalPages.value = Math.max(1, Number(data.totalPages) || 1);
    const clampedPage = Math.max(1, Number(data.page) || 1);
    if (currentPage.value !== clampedPage) {
      skipNextWatch = true;
      currentPage.value = clampedPage;
    }
    tags.value = Array.isArray(data.tags) ? data.tags : [];
    facets.value = data.facets || { protocols: [], networks: [], countries: [] };
    hasLoaded.value = true;
  }

  if (options.enabled) {
    const initialCached = swr.read(QUERY_KEYS.manualNodesPage(buildParams()));
    if (initialCached) {
      applyPageData(initialCached);
    }

    watch(options.searchTerm, (next) => {
      if (searchDebounceTimer !== null) {
        clearTimeout(searchDebounceTimer);
        searchDebounceTimer = null;
      }
      const trimmed = next.trim();
      if (!trimmed) {
        debouncedSearchTerm.value = '';
        return;
      }
      searchDebounceTimer = setTimeout(() => {
        debouncedSearchTerm.value = trimmed;
        searchDebounceTimer = null;
      }, 200);
    });

    const buildFilterKey = () =>
      JSON.stringify([
        options.itemsPerPage.value,
        options.activeTagFilters.value,
        options.attrFilters.value.protocol,
        options.attrFilters.value.country,
        options.attrFilters.value.network,
        debouncedSearchTerm.value,
      ]);

    let prevFilterKey = buildFilterKey();
    watch(
      [
        currentPage,
        options.itemsPerPage,
        options.activeTagFilters,
        () => options.attrFilters.value.protocol,
        () => options.attrFilters.value.country,
        () => options.attrFilters.value.network,
        debouncedSearchTerm,
      ],
      () => {
        if (skipNextWatch) {
          skipNextWatch = false;
          return;
        }
        const nextFilterKey = buildFilterKey();
        if (nextFilterKey !== prevFilterKey) {
          prevFilterKey = nextFilterKey;
          if (currentPage.value !== 1) {
            currentPage.value = 1;
            return;
          }
        }
        void loadPage();
      },
    );
  }

  async function loadPage(opts: { force?: boolean; silent?: boolean } = {}): Promise<boolean> {
    if (!options.enabled) return true;
    const params = buildParams();
    const queryKey = QUERY_KEYS.manualNodesPage(params);
    const cached = swr.read(queryKey);
    const isFresh = swr.isFresh(queryKey);

    let isSilentFetch = Boolean(opts.silent);
    if (!opts.force && cached) {
      applyPageData(cached);
      if (isFresh) {
        return true;
      }
      isSilentFetch = true;
    }

    const seq = ++requestSeq;
    if (!isSilentFetch) {
      isLoading.value = true;
    }
    try {
      const res = await fetchManualNodesPage(params);
      if (seq !== requestSeq) return false;
      if (res.success && res.data) {
        swr.write(res.data, queryKey);
        const clampedPage = Math.max(1, Number(res.data.page) || 1);
        if (clampedPage !== params.page) {
          swr.write(res.data, QUERY_KEYS.manualNodesPage({ ...params, page: clampedPage }));
        }
        applyPageData(res.data);
        return true;
      }
      hasLoaded.value = true;
      if (!res.success && res.error && !isSilentFetch) {
        options.onErrorToast(res.error);
      }
      return false;
    } finally {
      if (seq === requestSeq) {
        isLoading.value = false;
      }
    }
  }

  function changePage(page: number | string): void {
    let parsed = parseInt(String(page), 10);
    if (Number.isNaN(parsed)) parsed = 1;
    if (parsed < 1) parsed = 1;
    if (parsed > totalPages.value) parsed = totalPages.value;
    currentPage.value = parsed;
  }

  function invalidateAndReload(opts: { resetToFirstPage?: boolean } = {}): void {
    if (!options.enabled) return;
    swr.invalidate(QUERY_KEYS.manualNodesRoot);
    if (opts.resetToFirstPage && currentPage.value !== 1) {
      currentPage.value = 1;
      return;
    }
    void loadPage({ force: true });
  }

  const overlaidPageItems = computed<StoreResourceItem[]>(() => {
    const byId = options.storeNodesById.value;
    return pageItems.value.map((item) => {
      const live = item.id ? byId.get(item.id) : undefined;
      if (!live) return item;
      return {
        ...item,
        ...(live.probe !== undefined ? { probe: live.probe } : {}),
        ...(live.network !== undefined ? { network: live.network } : {}),
      };
    });
  });

  const attributeOptions = computed<NodeAttributeOptions>(() => ({
    protocols: facets.value.protocols || [],
    networks: facets.value.networks || [],
    countries: (facets.value.countries || []).map((c) => {
      const { name } = formatInspectCountryDisplay({ countryCode: c.value });
      return {
        value: c.value,
        label: name || c.value,
        count: c.count,
      };
    }),
  }));

  const isInitialLoading = computed(() => !hasLoaded.value);
  const isPageFetching = computed(() => hasLoaded.value && isLoading.value);

  return {
    paginatedItems: overlaidPageItems,
    totalCount,
    filteredCount,
    totalPages,
    currentPage,
    tags,
    attributeOptions,
    isInitialLoading,
    isPageFetching,
    changePage,
    loadPage,
    invalidateAndReload,
  };
}

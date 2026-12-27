import { computed, getCurrentInstance, onUnmounted, ref, watch, type ComputedRef, type Ref } from 'vue';
import type { ManualNodesPageData, ManualNodesPageFacets, ManualNodesPageParams } from '@/lib/api/resources.js';
import { TIMING } from '@/constants/timing.js';
import { QUERY_KEYS, resolveComponentQueryClient } from '@/lib/query-client.js';
import type { StoreResourceItem } from '@/queries/useAppDataQueries.js';
import { fetchManualNodesPageOrThrow, useManualNodesPageQuery } from '@/queries/useManualNodesQueries.js';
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
  const queryClient = resolveComponentQueryClient();

  const currentPage = ref(1);
  const debouncedSearchTerm = ref('');
  const queryEnabled = ref(false);
  const isSilentRevalidate = ref(false);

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

  const queryParams = computed(() => ({
    page: currentPage.value,
    pageSize: options.itemsPerPage.value,
    q: debouncedSearchTerm.value,
    tags: options.activeTagFilters.value,
    protocol: options.attrFilters.value.protocol,
    country: options.attrFilters.value.country,
    network: options.attrFilters.value.network,
  }));

  const pageQuery = useManualNodesPageQuery(queryParams, {
    enabled: computed(() => options.enabled && queryEnabled.value),
    queryClient,
  });

  const activeData = computed<ManualNodesPageData | undefined>(() => {
    if (!options.enabled) return undefined;
    if (pageQuery.data.value !== undefined) return pageQuery.data.value;
    return queryClient.getQueryData<ManualNodesPageData>(QUERY_KEYS.manualNodesPage(queryParams.value));
  });

  function syncClampedPageAndMirror(data: ManualNodesPageData, params: ManualNodesPageParams): void {
    const clampedPage = Math.max(1, Number(data.page) || 1);
    if (clampedPage !== params.page) {
      queryClient.setQueryData(QUERY_KEYS.manualNodesPage({ ...params, page: clampedPage }), data);
      if (currentPage.value !== clampedPage) {
        skipNextWatch = true;
        currentPage.value = clampedPage;
      }
    }
  }

  if (options.enabled) {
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
    const params = { ...queryParams.value };
    const queryKey = QUERY_KEYS.manualNodesPage(params);
    const cached = queryClient.getQueryData<ManualNodesPageData>(queryKey);
    const state = queryClient.getQueryState(queryKey);
    const isFresh = Boolean(
      cached && state && !state.isInvalidated && Date.now() - state.dataUpdatedAt < TIMING.CACHE_TTL_MS,
    );

    if (!opts.force && cached && isFresh) {
      queryEnabled.value = true;
      syncClampedPageAndMirror(cached, params);
      return true;
    }

    const silentFetch = Boolean(opts.silent) || (!opts.force && Boolean(cached));
    isSilentRevalidate.value = silentFetch;
    queryEnabled.value = true;

    try {
      const data = await queryClient.fetchQuery({
        queryKey,
        staleTime: 0,
        queryFn: () => fetchManualNodesPageOrThrow(params),
      });
      syncClampedPageAndMirror(data, params);
      return true;
    } catch (err) {
      if (!silentFetch) {
        const message = err instanceof Error ? err.message : 'Failed to load manual nodes';
        options.onErrorToast(message);
      }
      return false;
    } finally {
      isSilentRevalidate.value = false;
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
    void queryClient.invalidateQueries({ queryKey: QUERY_KEYS.manualNodesRoot, refetchType: 'none' });
    if (opts.resetToFirstPage && currentPage.value !== 1) {
      currentPage.value = 1;
      return;
    }
    void loadPage({ force: true });
  }

  const pageItems = computed<StoreResourceItem[]>(() =>
    (activeData.value?.items || []).map((item) => hydrateItemTags({ ...item, isUpdating: false })),
  );
  const totalCount = computed(() => Number(activeData.value?.total) || 0);
  const filteredCount = computed(() => Number(activeData.value?.filteredTotal) || 0);
  const totalPages = computed(() => Math.max(1, Number(activeData.value?.totalPages) || 1));
  const tags = computed<string[]>(() => (Array.isArray(activeData.value?.tags) ? activeData.value.tags : []));
  const facets = computed<ManualNodesPageFacets>(
    () => activeData.value?.facets || { protocols: [], networks: [], countries: [] },
  );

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

  const hasLoaded = computed(() => options.enabled && (activeData.value !== undefined || pageQuery.isFetched.value));
  const isInitialLoading = computed(() => (options.enabled ? !hasLoaded.value : false));
  const isPageFetching = computed(() => hasLoaded.value && pageQuery.isFetching.value && !isSilentRevalidate.value);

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

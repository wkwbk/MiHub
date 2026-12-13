import { computed, ref, type Ref, watch } from 'vue';
import { DEFAULT_LIST_PAGE_SIZE, normalizeListPageSize } from '@/constants/pagination.js';
import {
  type FilterableManualNode,
  filterManualNodes,
  type NodeAttributeFilters,
  type NodeInspectMap,
} from '@/composables/manual-nodes/filters.js';
import type { StoreResourceItem } from '@/queries/useAppDataQueries.js';

export interface UseManualNodeSearchPaginationOptions<T extends FilterableManualNode = StoreResourceItem> {
  manualNodes: Ref<T[]>;
  paginatedManualNodes: Ref<T[]>;
  initialSearchTerm: Ref<string>;
  activeTagFilters?: Ref<string[]>;
  attrFilters?: Ref<NodeAttributeFilters>;
  nodeInspectMap?: Ref<NodeInspectMap>;
  itemsPerPage?: Ref<number>;
  onBasePageChange?: (page: number) => void;
  onSearchTermChange?: (value: string) => void;
}

export function useManualNodeSearchPagination<T extends FilterableManualNode = StoreResourceItem>(
  options: UseManualNodeSearchPaginationOptions<T>,
) {
  const {
    manualNodes,
    paginatedManualNodes,
    initialSearchTerm,
    activeTagFilters,
    attrFilters,
    nodeInspectMap,
    itemsPerPage,
    onBasePageChange,
    onSearchTermChange,
  } = options;

  const localSearchTerm = ref(initialSearchTerm.value || '');
  const currentSearchPage = ref(1);

  const resolvedPageSize = computed(() =>
    normalizeListPageSize(itemsPerPage ? itemsPerPage.value : DEFAULT_LIST_PAGE_SIZE, DEFAULT_LIST_PAGE_SIZE),
  );

  const hasActiveAttrFilters = computed(() => {
    const f = attrFilters?.value;
    return Boolean(f && (f.protocol || f.country || f.network));
  });

  const useLocalPagination = computed(() => Boolean(localSearchTerm.value) || hasActiveAttrFilters.value);

  watch(initialSearchTerm, (value) => {
    const normalized = value || '';
    if (normalized !== localSearchTerm.value) {
      localSearchTerm.value = normalized;
    }
  });

  watch(localSearchTerm, (value) => {
    currentSearchPage.value = 1;
    if (typeof onSearchTermChange === 'function') {
      onSearchTermChange(value);
    }
  });

  watch(
    () => [attrFilters?.value?.protocol, attrFilters?.value?.country, attrFilters?.value?.network],
    () => {
      currentSearchPage.value = 1;
    },
  );

  watch(resolvedPageSize, () => {
    currentSearchPage.value = 1;
  });

  const filteredNodes = computed(() => {
    return filterManualNodes(
      manualNodes.value || [],
      localSearchTerm.value,
      activeTagFilters?.value || [],
      attrFilters?.value || null,
      nodeInspectMap?.value || null,
    );
  });

  const totalSearchPages = computed(() => {
    if (resolvedPageSize.value === -1) return 1;
    const total = Math.ceil(filteredNodes.value.length / resolvedPageSize.value);
    return total > 0 ? total : 1;
  });

  watch(totalSearchPages, (nextTotal) => {
    if (currentSearchPage.value > nextTotal) {
      currentSearchPage.value = nextTotal;
    }
  });

  const paginatedNodes = computed(() => {
    if (!useLocalPagination.value) {
      return paginatedManualNodes.value || [];
    }

    if (resolvedPageSize.value === -1) {
      return filteredNodes.value;
    }

    const safeSearchPage = Math.min(Math.max(currentSearchPage.value, 1), totalSearchPages.value);
    const start = (safeSearchPage - 1) * resolvedPageSize.value;
    const end = start + resolvedPageSize.value;
    return filteredNodes.value.slice(start, end);
  });

  function handlePageChange(page: number | string): void {
    const parsed = parseInt(String(page), 10);
    if (Number.isNaN(parsed)) return;

    if (useLocalPagination.value) {
      const clamped = Math.min(Math.max(parsed, 1), totalSearchPages.value);
      currentSearchPage.value = clamped;
      return;
    }

    if (typeof onBasePageChange === 'function') {
      onBasePageChange(parsed);
    }
  }

  return {
    localSearchTerm,
    filteredNodes,
    paginatedNodes,
    currentSearchPage,
    totalSearchPages,
    useLocalPagination,
    handlePageChange,
  };
}

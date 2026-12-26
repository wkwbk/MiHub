import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { useManualNodes } from '@/composables/useManualNodes.js';
import { QUERY_KEYS, resolvePiniaQueryClient } from '@/lib/query-client.js';

const { apiGetMock } = vi.hoisted(() => ({
  apiGetMock: vi.fn(),
}));

vi.mock('@/lib/http.js', () => ({
  api: {
    get: apiGetMock,
    post: vi.fn(),
    patch: vi.fn(),
    del: vi.fn(),
  },
  request: vi.fn(),
  APIError: class APIError extends Error {},
}));

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({ showToast: vi.fn() }),
}));

function createDeferred() {
  let resolve;
  let reject;
  const promise = new Promise((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

describe('useManualNodes serverPagination mode (GET /api/nodes)', () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    localStorage.clear();
    apiGetMock.mockReset();
  });

  afterEach(() => {
    vi.useRealTimers();
    localStorage.clear();
  });

  it('fetches paginated nodes from GET /api/nodes and updates counts, tags, facets, and pages', async () => {
    apiGetMock.mockImplementation(async (url) => {
      const parsed = new URL(String(url), 'http://localhost');
      const page = Number(parsed.searchParams.get('page') || 1);
      const pageSize = Number(parsed.searchParams.get('pageSize') || 24);
      const protocol = parsed.searchParams.get('protocol') || '';
      if (protocol === 'vless') {
        return {
          success: true,
          data: {
            items: [{ id: 'n-vless', name: 'VLESS Node', url: 'vless://u@1.1.1.1:443', enabled: true, tags: ['US'] }],
            total: 80,
            filteredTotal: 16,
            page: 1,
            pageSize,
            totalPages: 1,
            tags: ['US', 'HK'],
            facets: {
              protocols: [
                { value: 'vless', label: 'VLESS', count: 16 },
                { value: 'hysteria2', label: 'HY2', count: 26 },
              ],
              networks: [{ value: 'direct', count: 57 }],
              countries: [{ value: 'US', count: 41 }],
            },
          },
        };
      }
      return {
        success: true,
        data: {
          items: [
            {
              id: `n-p${page}`,
              name: `Node Page ${page}`,
              url: `ss://pass@${page}.1.1.1:443`,
              enabled: true,
              tags: ['US'],
            },
          ],
          total: 80,
          filteredTotal: 80,
          page,
          pageSize,
          totalPages: 4,
          tags: ['US', 'HK'],
          facets: {
            protocols: [
              { value: 'vless', label: 'VLESS', count: 16 },
              { value: 'hysteria2', label: 'HY2', count: 26 },
            ],
            networks: [{ value: 'direct', count: 57 }],
            countries: [{ value: 'US', count: 41 }],
          },
        },
      };
    });

    const manual = useManualNodes({ serverPagination: true });
    expect(manual.isInitialLoading.value).toBe(true);

    await manual.refreshNodesPage();
    expect(manual.isInitialLoading.value).toBe(false);
    expect(manual.manualNodesTotalCount.value).toBe(80);
    expect(manual.filteredManualNodesCount.value).toBe(80);
    expect(manual.manualNodesTotalPages.value).toBe(4);
    expect(manual.paginatedManualNodes.value[0].id).toBe('n-p1');
    expect(manual.effectiveManualNodeTags.value).toEqual(['US', 'HK']);
    expect(manual.serverAttributeOptions.value.countries[0]).toMatchObject({ value: 'US', count: 41 });

    manual.changeManualNodesPage(2);
    await flushPromises();
    expect(apiGetMock).toHaveBeenLastCalledWith('/api/nodes?page=2&pageSize=24');
    expect(manual.paginatedManualNodes.value[0].id).toBe('n-p2');

    // Changing filter from page 2 resets back to page 1 in a single request
    manual.toggleProtocolFilter('vless');
    await flushPromises();
    expect(manual.manualNodesCurrentPage.value).toBe(1);
    expect(apiGetMock).toHaveBeenLastCalledWith('/api/nodes?page=1&pageSize=24&protocol=vless');
    expect(manual.filteredManualNodesCount.value).toBe(16);
    expect(manual.paginatedManualNodes.value[0].id).toBe('n-vless');
  });

  it('drops stale out-of-order server responses when newer filters arrive', async () => {
    const req1 = createDeferred();
    const req2 = createDeferred();
    let callCount = 0;
    apiGetMock.mockImplementation(() => {
      callCount += 1;
      return callCount === 1 ? req1.promise : req2.promise;
    });

    const manual = useManualNodes({ serverPagination: true });
    const firstPromise = manual.refreshNodesPage();
    manual.toggleNetworkFilter('cdn');
    await Promise.resolve();

    req2.resolve({
      success: true,
      data: {
        items: [{ id: 'fresh-cdn', name: 'CDN Node', url: 'vless://u@2.2.2.2:443', enabled: true, tags: [] }],
        total: 10,
        filteredTotal: 3,
        page: 1,
        pageSize: 24,
        totalPages: 1,
        tags: [],
        facets: { protocols: [], networks: [{ value: 'cdn', count: 3 }], countries: [] },
      },
    });
    await flushPromises();

    req1.resolve({
      success: true,
      data: {
        items: [{ id: 'stale-all', name: 'Stale Node', url: 'vless://u@1.1.1.1:443', enabled: true, tags: [] }],
        total: 10,
        filteredTotal: 10,
        page: 1,
        pageSize: 24,
        totalPages: 1,
        tags: [],
        facets: { protocols: [], networks: [], countries: [] },
      },
    });
    await firstPromise;
    await flushPromises();

    expect(manual.paginatedManualNodes.value[0].id).toBe('fresh-cdn');
    expect(manual.filteredManualNodesCount.value).toBe(3);
  });

  it('hydrates synchronously from Vue Query cache on warm remount (0 skeleton) and runs silent SWR when invalidated', async () => {
    let callCount = 0;
    apiGetMock.mockImplementation(async () => {
      callCount += 1;
      return {
        success: true,
        data: {
          items: [
            {
              id: `node-v${callCount}`,
              name: `Node V${callCount}`,
              url: `ss://pass@${callCount}.1.1.1:443`,
              enabled: true,
              tags: ['US'],
            },
          ],
          total: 1,
          filteredTotal: 1,
          page: 1,
          pageSize: 24,
          totalPages: 1,
          tags: ['US'],
          facets: { protocols: [], networks: [], countries: [] },
        },
      };
    });

    // Cold mount
    const first = useManualNodes({ serverPagination: true });
    expect(first.isInitialLoading.value).toBe(true);
    await first.refreshNodesPage();
    expect(first.isInitialLoading.value).toBe(false);
    expect(first.paginatedManualNodes.value[0].id).toBe('node-v1');
    expect(callCount).toBe(1);

    // Warm remount within TTL under the same Pinia/QueryClient -> synchronous hydration, 0 skeleton, 0 extra request
    const warm = useManualNodes({ serverPagination: true });
    expect(warm.isInitialLoading.value).toBe(false);
    expect(warm.paginatedManualNodes.value[0].id).toBe('node-v1');
    await warm.refreshNodesPage();
    expect(callCount).toBe(1);

    // Invalidate cache (simulating external stale/TTL expiry) -> still 0 skeleton, silent SWR updates in background
    const queryClient = resolvePiniaQueryClient();
    await queryClient.invalidateQueries({ queryKey: QUERY_KEYS.manualNodesRoot, refetchType: 'none' });

    const staleReturn = useManualNodes({ serverPagination: true });
    expect(staleReturn.isInitialLoading.value).toBe(false);
    expect(staleReturn.paginatedManualNodes.value[0].id).toBe('node-v1');

    const bgPromise = staleReturn.refreshNodesPage();
    expect(staleReturn.isInitialLoading.value).toBe(false);
    expect(staleReturn.isPageFetching.value).toBe(false);
    await bgPromise;
    expect(callCount).toBe(2);
    expect(staleReturn.paginatedManualNodes.value[0].id).toBe('node-v2');
  });
});

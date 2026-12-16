import { defineComponent, h } from 'vue';
import { flushPromises, mount } from '@vue/test-utils';
import { VueQueryPlugin } from '@tanstack/vue-query';
import { createPinia, setActivePinia } from 'pinia';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { bindPiniaQueryClient, createAppQueryClient, QUERY_KEYS } from '@/lib/query-client.js';
import {
  fetchAppDataWithQueryClient,
  saveSettingsWithQueryClient,
  syncAppDataSnapshotToCache,
} from '@/queries/useAppDataQueries.js';
import { useDataStore } from '@/stores/useDataStore.js';

const { showToast, MockAPIError, apiGetMock, apiPostMock, apiPatchMock, apiDelMock } = vi.hoisted(() => ({
  showToast: vi.fn(),
  MockAPIError: class APIError extends Error {
    constructor(message, status = 500, data = null) {
      super(message);
      this.name = 'APIError';
      this.status = status;
      this.data = data;
    }
  },
  apiGetMock: vi.fn(),
  apiPostMock: vi.fn(),
  apiPatchMock: vi.fn(),
  apiDelMock: vi.fn(),
}));

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({ showToast }),
}));

vi.mock('@/lib/http.js', () => ({
  api: {
    get: apiGetMock,
    post: apiPostMock,
    put: vi.fn(),
    del: apiDelMock,
    patch: apiPatchMock,
  },
  APIError: MockAPIError,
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

describe('useDataStore 并发控制与 TanStack Query 双源一致性', () => {
  let pinia;
  let queryClient;

  beforeEach(() => {
    pinia = createPinia();
    setActivePinia(pinia);
    queryClient = createAppQueryClient();
    bindPiniaQueryClient(pinia, queryClient);
    localStorage.clear();
    sessionStorage.clear();
    showToast.mockReset();
    apiGetMock.mockReset();
    apiPostMock.mockReset();
    apiPatchMock.mockReset();
    apiDelMock.mockReset();
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('连续两次 patchRecord 同一字段时第 1 次成功第 2 次失败不回滚第 1 次且同步缓存', async () => {
    const store = useDataStore();
    store.hydrateFromData({
      resources: [
        {
          id: 'sub-1',
          name: 'Initial',
          url: 'https://sub1.example.com/sub',
          enabled: true,
          tags: [],
          configVersion: 1,
        },
      ],
      profiles: [],
      ruleTemplates: [],
      config: {},
    });

    const patch1 = createDeferred();
    const patch2 = createDeferred();
    apiPatchMock.mockReturnValueOnce(patch1.promise).mockReturnValueOnce(patch2.promise);

    const p1 = store.patchSubscription('sub-1', { name: 'Committed' });
    const p2 = store.patchSubscription('sub-1', { name: 'Broken' });

    expect(store.subscriptions[0].name).toBe('Broken');

    patch1.resolve({
      success: true,
      data: {
        id: 'sub-1',
        name: 'Committed',
        url: 'https://sub1.example.com/sub',
        enabled: true,
        tags: [],
        configVersion: 2,
      },
    });
    const res1 = await p1;
    expect(res1.ok).toBe(true);

    patch2.reject(new Error('network error'));
    const res2 = await p2;
    expect(res2.ok).toBe(false);

    expect(store.subscriptions[0].name).toBe('Committed');
    const cached = queryClient.getQueryData(QUERY_KEYS.appData);
    expect(cached.resources[0].name).toBe('Committed');
  });

  it('连续两次 patchRecord 不同字段时第 1 次成功第 2 次失败只回滚第 2 次字段且同步缓存', async () => {
    const store = useDataStore();
    store.hydrateFromData({
      resources: [
        {
          id: 'sub-1',
          name: 'Initial',
          url: 'https://sub1.example.com/sub',
          enabled: true,
          tags: [],
          configVersion: 1,
        },
      ],
      profiles: [],
      ruleTemplates: [],
      config: {},
    });

    const patch1 = createDeferred();
    const patch2 = createDeferred();
    apiPatchMock.mockReturnValueOnce(patch1.promise).mockReturnValueOnce(patch2.promise);

    const p1 = store.patchSubscription('sub-1', { enabled: false });
    const p2 = store.patchSubscription('sub-1', { name: 'Broken' });

    patch1.resolve({
      success: true,
      data: {
        id: 'sub-1',
        name: 'Initial',
        url: 'https://sub1.example.com/sub',
        enabled: false,
        tags: [],
        configVersion: 2,
      },
    });
    await p1;

    patch2.reject(new Error('save failed'));
    await p2;

    expect(store.subscriptions[0].enabled).toBe(false);
    expect(store.subscriptions[0].name).toBe('Initial');
    const cached = queryClient.getQueryData(QUERY_KEYS.appData);
    expect(cached.resources[0].enabled).toBe(false);
    expect(cached.resources[0].name).toBe('Initial');
  });

  it('patch 与 delete 并发（patch 先发、delete 后发）不复活已删除记录且缓存一致', async () => {
    const store = useDataStore();
    store.hydrateFromData({
      resources: [
        {
          id: 'sub-1',
          name: 'Initial',
          url: 'https://sub1.example.com/sub',
          enabled: true,
          tags: [],
          configVersion: 1,
        },
      ],
      profiles: [{ id: 'p-1', name: 'Profile 1', subscriptions: ['sub-1'], manualNodes: [], subProfiles: [] }],
      ruleTemplates: [],
      config: {},
    });

    const patchDeferred = createDeferred();
    const delDeferred = createDeferred();
    apiPatchMock.mockReturnValueOnce(patchDeferred.promise);
    apiDelMock.mockReturnValueOnce(delDeferred.promise);

    const patchPromise = store.patchSubscription('sub-1', { name: 'Edited' });
    const deletePromise = store.deleteSubscriptionRecord('sub-1');

    expect(store.subscriptions).toHaveLength(0);
    expect(apiDelMock).not.toHaveBeenCalled();

    patchDeferred.resolve({
      success: true,
      data: {
        id: 'sub-1',
        name: 'Edited',
        url: 'https://sub1.example.com/sub',
        enabled: true,
        tags: [],
        configVersion: 2,
      },
    });
    const patchResult = await patchPromise;
    expect(patchResult.ok).toBe(true);
    expect(store.subscriptions).toHaveLength(0);

    await flushPromises();
    expect(apiDelMock).toHaveBeenCalledTimes(1);

    delDeferred.resolve({ success: true, data: { id: 'sub-1' } });
    const delResult = await deletePromise;
    expect(delResult.ok).toBe(true);
    expect(store.subscriptions).toHaveLength(0);

    const cached = queryClient.getQueryData(QUERY_KEYS.appData);
    expect(cached.resources).toHaveLength(0);
  });

  it('delete 与 patch 并发（delete 先发、patch 后发）不复活已删除记录', async () => {
    const store = useDataStore();
    store.hydrateFromData({
      resources: [
        {
          id: 'sub-1',
          name: 'Initial',
          url: 'https://sub1.example.com/sub',
          enabled: true,
          tags: [],
          configVersion: 1,
        },
      ],
      profiles: [],
      ruleTemplates: [],
      config: {},
    });

    const delDeferred = createDeferred();
    const patchDeferred = createDeferred();
    apiDelMock.mockReturnValueOnce(delDeferred.promise);
    apiPatchMock.mockReturnValueOnce(patchDeferred.promise);

    const deletePromise = store.deleteSubscriptionRecord('sub-1');
    const patchPromise = store.patchSubscription('sub-1', { name: 'Resurrected' });

    expect(store.subscriptions).toHaveLength(0);

    delDeferred.resolve({ success: true, data: { id: 'sub-1' } });
    await deletePromise;

    patchDeferred.resolve({
      success: true,
      data: {
        id: 'sub-1',
        name: 'Resurrected',
        url: 'https://sub1.example.com/sub',
        enabled: true,
        tags: [],
        configVersion: 2,
      },
    });
    await patchPromise;

    expect(store.subscriptions).toHaveLength(0);
    const cached = queryClient.getQueryData(QUERY_KEYS.appData);
    expect(cached.resources).toHaveLength(0);
  });

  it('fetchAppDataWithQueryClient 在存在活跃观察者且 forceRefresh=true 时只发 1 次请求并存入规范化缓存', async () => {
    apiGetMock
      .mockResolvedValueOnce({
        resources: [{ id: 's1', name: 'Sub 1', url: 'https://a.example.com/sub', enabled: true, isUpdating: true }],
        profiles: [{ id: 'p1', name: 'P1', subscriptions: ['s1'], manualNodes: [], subProfiles: [] }],
        ruleTemplates: [],
        config: { siteName: 'Before' },
      })
      .mockResolvedValueOnce({
        resources: [{ id: 's2', name: 'Sub 2', url: 'https://b.example.com/sub', enabled: true, isUpdating: true }],
        profiles: [{ id: 'p2', name: 'P2', subscriptions: ['s2'], manualNodes: [], subProfiles: [] }],
        ruleTemplates: [],
        config: { siteName: 'After' },
      });

    const first = await fetchAppDataWithQueryClient(queryClient);
    expect(apiGetMock).toHaveBeenCalledTimes(1);
    expect(first.data?.config?.siteName).toBe('Before');

    const result = await fetchAppDataWithQueryClient(queryClient, { forceRefresh: true });

    expect(apiGetMock).toHaveBeenCalledTimes(2);
    expect(result.fromCache).toBe(false);
    expect(result.data?.resources?.[0]).toMatchObject({
      id: 's2',
      tags: [],
      isUpdating: false,
    });
    expect(result.data?.profiles?.[0]?.tags).toEqual([]);
    expect(result.data?.config?.siteName).toBe('After');

    const cached = queryClient.getQueryData(QUERY_KEYS.appData);
    expect(cached).toEqual(result.data);
  });

  it('applySubscriptionRuntimeUpdatesBatch updates multiple subscriptions in one pass', () => {
    const dataStore = useDataStore();
    dataStore.overwriteSubscriptions([
      { id: 'sub-1', name: 'Sub 1', url: 'https://a.example/sub', enabled: true, nodeCount: 0 },
      { id: 'sub-2', name: 'Sub 2', url: 'https://b.example/sub', enabled: true, nodeCount: 0 },
    ]);

    dataStore.applySubscriptionRuntimeUpdatesBatch({
      'sub-1': { nodeCount: 15, lastError: null },
      'sub-2': { nodeCount: 0, lastError: 'timeout' },
    });

    expect(dataStore.subscriptions[0].nodeCount).toBe(15);
    expect(dataStore.subscriptions[0].lastError).toBeNull();
    expect(dataStore.subscriptions[1].lastError).toBe('timeout');
  });

  it('handles caching, preferencesOnly header, and rollbacks via useAppDataQueries', async () => {
    sessionStorage.clear();
    localStorage.clear();
    apiGetMock.mockResolvedValueOnce({
      resources: [{ id: 's1', name: 'Airport 1', url: 'https://a.example.com/sub', enabled: true }],
      profiles: [{ id: 'p1', name: 'Default', subscriptions: ['s1'], manualNodes: [] }],
      ruleTemplates: [],
      config: { siteName: 'Before', profileToken: 'sub' },
    });

    const first = await fetchAppDataWithQueryClient(queryClient);
    expect(apiGetMock).toHaveBeenCalledTimes(1);
    expect(first.fromCache).toBe(false);

    const second = await fetchAppDataWithQueryClient(queryClient);
    expect(apiGetMock).toHaveBeenCalledTimes(1);
    expect(second.fromCache).toBe(true);

    syncAppDataSnapshotToCache(queryClient, {
      resources: [{ id: 's1', name: 'Synced Airport 1', url: 'https://a.example.com/sub', enabled: true, tags: [] }],
    });
    const syncedSnapshot = queryClient.getQueryData(QUERY_KEYS.appData);
    expect(syncedSnapshot.resources[0].name).toBe('Synced Airport 1');

    apiPatchMock.mockResolvedValueOnce({ success: true });
    await saveSettingsWithQueryClient(queryClient, { siteName: 'After' }, {
      preferencesOnly: true,
      currentConfig: syncedSnapshot.config,
    });
    expect(apiPatchMock).toHaveBeenLastCalledWith(
      '/api/settings',
      { siteName: 'After' },
      { headers: { 'X-MiHub-Save-Scope': 'preferences' } },
    );

    const updatedCache = queryClient.getQueryData(QUERY_KEYS.appData);
    expect(updatedCache.config.siteName).toBe('After');

    apiPatchMock.mockRejectedValueOnce(new MockAPIError('Failed settings', 500));
    await expect(
      saveSettingsWithQueryClient(queryClient, { siteName: 'Broken' }, {
        currentConfig: updatedCache.config,
      }),
    ).rejects.toThrow('Failed settings');
    expect(queryClient.getQueryData(QUERY_KEYS.appData).config.siteName).toBe('After');
  });
});

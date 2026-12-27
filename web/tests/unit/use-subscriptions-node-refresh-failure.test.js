import { beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
  subscriptionsRef: { value: [] },
  applySubscriptionRuntimeUpdate: vi.fn((id, patch) => {
    const target = mocks.subscriptionsRef.value.find((s) => s.id === id);
    if (target) Object.assign(target, patch);
  }),
  applySubscriptionRuntimeUpdatesBatch: vi.fn((patches) => {
    for (const [id, patch] of Object.entries(patches)) {
      const target = mocks.subscriptionsRef.value.find((s) => s.id === id);
      if (target) Object.assign(target, patch);
    }
  }),
  showToast: vi.fn(),
  fetchNodeCount: vi.fn(),
  batchUpdateNodes: vi.fn(),
  handleError: vi.fn(),
}));

vi.mock('pinia', async (importOriginal) => {
  const actual = await importOriginal();
  return {
    ...actual,
    storeToRefs: () => ({
      subscriptions: mocks.subscriptionsRef,
    }),
  };
});

vi.mock('@/stores/useSettingsStore.js', () => ({
  useSettingsStore: () => ({
    config: {},
    updateConfig: vi.fn(),
  }),
}));

vi.mock('@/stores/useDataStore', () => ({
  useDataStore: () => ({
    applySubscriptionRuntimeUpdate: mocks.applySubscriptionRuntimeUpdate,
    applySubscriptionRuntimeUpdatesBatch: mocks.applySubscriptionRuntimeUpdatesBatch,
  }),
}));

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({
    showToast: mocks.showToast,
  }),
}));

vi.mock('@/lib/api/resources.js', () => ({
  fetchNodeCount: mocks.fetchNodeCount,
  batchUpdateNodes: mocks.batchUpdateNodes,
}));

vi.mock('@/utils/error-handler.js', () => ({
  handleError: mocks.handleError,
}));

describe('useSubscriptions manual node refresh failures', () => {
  beforeEach(async () => {
    vi.resetModules();
    await import('../setup/i18n-preload.js');
    mocks.subscriptionsRef.value = [];
    mocks.applySubscriptionRuntimeUpdate.mockClear();
    mocks.applySubscriptionRuntimeUpdatesBatch.mockClear();
    mocks.showToast.mockReset();
    mocks.fetchNodeCount.mockReset();
    mocks.batchUpdateNodes.mockReset();
    mocks.handleError.mockReset();
  });

  it('clears stale node count and traffic when protective node cache is disabled', async () => {
    const errorSpy = vi.spyOn(console, 'error').mockImplementation(() => {});
    mocks.subscriptionsRef.value = [
      {
        id: 'sub-1',
        name: 'Airport',
        url: 'https://airport.example/sub',
        enabled: true,
        enableNodeCache: false,
        nodeCount: 86,
        userInfo: { upload: 1, download: 2, total: 100, expire: 999 },
      },
    ];
    mocks.fetchNodeCount.mockResolvedValue({
      success: false,
      error: 'HTTP 403: Forbidden',
      errorType: 'server',
      status: 403,
    });

    const { useSubscriptions } = await import('@/composables/useSubscriptions.js');
    const { handleUpdateNodeCount } = useSubscriptions();

    try {
      await handleUpdateNodeCount('sub-1');

      expect(mocks.subscriptionsRef.value[0].nodeCount).toBe(0);
      expect(mocks.subscriptionsRef.value[0].userInfo).toBeNull();
      expect(mocks.subscriptionsRef.value[0].lastError).toBe('HTTP 403: Forbidden');
      expect(errorSpy).toHaveBeenCalledWith('[handleUpdateNodeCount] Failed for Airport:', 'HTTP 403: Forbidden');
      expect(mocks.fetchNodeCount).toHaveBeenCalledWith(
        'https://airport.example/sub',
        undefined,
        false,
        undefined,
        expect.objectContaining({
          subscriptionId: 'sub-1',
          persist: true,
        }),
      );
      expect(mocks.applySubscriptionRuntimeUpdate).toHaveBeenCalledWith('sub-1', {
        lastError: 'HTTP 403: Forbidden',
        nodeCount: 0,
        userInfo: null,
      });
    } finally {
      errorSpy.mockRestore();
    }
  });

  it('keeps stale node count and traffic when protective node cache is enabled', async () => {
    const errorSpy = vi.spyOn(console, 'error').mockImplementation(() => {});
    const oldUserInfo = { upload: 1, download: 2, total: 100, expire: 999 };
    mocks.subscriptionsRef.value = [
      {
        id: 'sub-1',
        name: 'Airport',
        url: 'https://airport.example/sub',
        enabled: true,
        enableNodeCache: true,
        nodeCount: 86,
        userInfo: oldUserInfo,
      },
    ];
    mocks.fetchNodeCount.mockResolvedValue({
      success: false,
      error: 'HTTP 403: Forbidden',
      errorType: 'server',
      status: 403,
    });

    const { useSubscriptions } = await import('@/composables/useSubscriptions.js');
    const { handleUpdateNodeCount } = useSubscriptions();

    try {
      await handleUpdateNodeCount('sub-1');

      expect(mocks.subscriptionsRef.value[0].nodeCount).toBe(86);
      expect(mocks.subscriptionsRef.value[0].userInfo).toBe(oldUserInfo);
      expect(mocks.subscriptionsRef.value[0].lastError).toBe('HTTP 403: Forbidden');
      expect(errorSpy).toHaveBeenCalledWith('[handleUpdateNodeCount] Failed for Airport:', 'HTTP 403: Forbidden');
      expect(mocks.applySubscriptionRuntimeUpdate).toHaveBeenCalledWith('sub-1', {
        lastError: 'HTTP 403: Forbidden',
      });
    } finally {
      errorSpy.mockRestore();
    }
  });

  it('clears isUpdating even when runtime update replaces the subscription object reference', async () => {
    mocks.subscriptionsRef.value = [
      {
        id: 'sub-ref',
        name: 'Ref Airport',
        url: 'https://airport.example/ref',
        enabled: true,
        nodeCount: 1,
      },
    ];
    let resolveFetch;
    mocks.fetchNodeCount.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          resolveFetch = resolve;
        }),
    );

    const { useSubscriptions } = await import('@/composables/useSubscriptions.js');
    const { subscriptions, handleUpdateNodeCount } = useSubscriptions();

    const updatePromise = handleUpdateNodeCount('sub-ref');
    expect(subscriptions.value[0].isUpdating).toBe(true);

    // Simulate store replacing the object reference mid-flight
    mocks.subscriptionsRef.value = [{ ...mocks.subscriptionsRef.value[0], name: 'Replaced Ref' }];

    resolveFetch({ success: true, data: { nodeCount: 12 } });
    await expect(updatePromise).resolves.toBe(true);
    expect(subscriptions.value[0].isUpdating).toBe(false);
    expect(subscriptions.value[0].nodeCount).toBe(12);
  });

  it('syncs nodeCacheUpdatedAt and nodeCacheCount on single-card refresh success', async () => {
    mocks.subscriptionsRef.value = [
      {
        id: 'sub-cache-ok',
        name: 'Cache Airport',
        url: 'https://airport.example/sub',
        enabled: true,
        enableNodeCache: true,
        nodeCount: 0,
      },
    ];
    mocks.fetchNodeCount.mockResolvedValue({
      success: true,
      data: {
        nodeCount: 20,
        lastUpdate: '2026-12-08T00:00:00.000Z',
        nodeCacheUpdatedAt: '2026-12-08T00:00:00.000Z',
        nodeCacheCount: 20,
      },
    });

    const { useSubscriptions } = await import('@/composables/useSubscriptions.js');
    const { handleUpdateNodeCount } = useSubscriptions();

    await expect(handleUpdateNodeCount('sub-cache-ok')).resolves.toBe(true);
    expect(mocks.subscriptionsRef.value[0].nodeCount).toBe(20);
    expect(mocks.subscriptionsRef.value[0].lastUpdate).toBe('2026-12-08T00:00:00.000Z');
    expect(mocks.subscriptionsRef.value[0].nodeCacheUpdatedAt).toBe('2026-12-08T00:00:00.000Z');
    expect(mocks.subscriptionsRef.value[0].nodeCacheCount).toBe(20);
    expect(mocks.subscriptionsRef.value[0].lastError).toBeNull();
  });

  it('shows a warning toast and syncs fallback cache metadata when protectiveCache is used on single-card failure', async () => {
    const errorSpy = vi.spyOn(console, 'error').mockImplementation(() => {});
    const oldUserInfo = { upload: 1, download: 2, total: 100, expire: 999 };
    mocks.subscriptionsRef.value = [
      {
        id: 'sub-cache-fallback',
        name: 'Fallback Airport',
        url: 'https://airport.example/sub',
        enabled: true,
        enableNodeCache: true,
        nodeCount: 20,
        userInfo: oldUserInfo,
      },
    ];
    mocks.fetchNodeCount.mockResolvedValue({
      success: false,
      error: 'HTTP 502: Bad Gateway',
      errorType: 'server',
      status: 502,
      data: {
        success: false,
        error: 'HTTP 502: Bad Gateway',
        protectiveCache: true,
        lastUpdate: '2026-12-08T06:00:00.000Z',
        nodeCacheUpdatedAt: '2026-12-08T00:00:00.000Z',
        nodeCacheCount: 20,
      },
    });

    const { useSubscriptions } = await import('@/composables/useSubscriptions.js');
    const { handleUpdateNodeCount } = useSubscriptions();

    try {
      await expect(handleUpdateNodeCount('sub-cache-fallback')).resolves.toBe(false);

      expect(mocks.showToast).toHaveBeenCalledWith(
        'Fallback Airport failed, using cached nodes: HTTP 502: Bad Gateway',
        'warning',
      );
      expect(mocks.subscriptionsRef.value[0].nodeCount).toBe(20);
      expect(mocks.subscriptionsRef.value[0].userInfo).toBe(oldUserInfo);
      expect(mocks.subscriptionsRef.value[0].lastError).toBe('HTTP 502: Bad Gateway');
      expect(mocks.subscriptionsRef.value[0].lastUpdate).toBe('2026-12-08T06:00:00.000Z');
      expect(mocks.subscriptionsRef.value[0].nodeCacheUpdatedAt).toBe('2026-12-08T00:00:00.000Z');
      expect(mocks.subscriptionsRef.value[0].nodeCacheCount).toBe(20);
    } finally {
      errorSpy.mockRestore();
    }
  });

  it('syncs nodeCacheUpdatedAt and nodeCacheCount in batchUpdateAllSubscriptions for both success and protective fallback', async () => {
    mocks.subscriptionsRef.value = [
      {
        id: 'sub-ok',
        name: 'Healthy Sub',
        url: 'https://healthy.example/sub',
        enabled: true,
        autoUpdate: true,
        enableNodeCache: true,
        nodeCount: 5,
      },
      {
        id: 'sub-fallback',
        name: 'Fallback Sub',
        url: 'https://fallback.example/sub',
        enabled: true,
        autoUpdate: true,
        enableNodeCache: true,
        nodeCount: 15,
        userInfo: { upload: 1, download: 1, total: 100, expire: 999 },
      },
    ];
    mocks.batchUpdateNodes.mockResolvedValue({
      success: true,
      results: [
        {
          subscriptionId: 'sub-ok',
          success: true,
          nodeCount: 18,
          userInfo: { upload: 2, download: 3, total: 100, expire: 999 },
          lastUpdated: '2026-12-08T06:00:00.000Z',
          nodeCacheUpdatedAt: '2026-12-08T06:00:00.000Z',
          nodeCacheCount: 18,
        },
        {
          subscriptionId: 'sub-fallback',
          success: false,
          protectiveCache: true,
          nodeCount: 15,
          error: 'HTTP 502: Bad Gateway',
          lastUpdated: '2026-12-08T06:00:00.000Z',
          nodeCacheUpdatedAt: '2026-12-08T00:00:00.000Z',
          nodeCacheCount: 15,
        },
      ],
    });

    const { useSubscriptions } = await import('@/composables/useSubscriptions.js');
    const { batchUpdateAllSubscriptions } = useSubscriptions();

    await batchUpdateAllSubscriptions();

    expect(mocks.subscriptionsRef.value[0].nodeCount).toBe(18);
    expect(mocks.subscriptionsRef.value[0].lastUpdate).toBe('2026-12-08T06:00:00.000Z');
    expect(mocks.subscriptionsRef.value[0].nodeCacheUpdatedAt).toBe('2026-12-08T06:00:00.000Z');
    expect(mocks.subscriptionsRef.value[0].nodeCacheCount).toBe(18);
    expect(mocks.subscriptionsRef.value[0].lastError).toBeNull();

    expect(mocks.subscriptionsRef.value[1].nodeCount).toBe(15);
    expect(mocks.subscriptionsRef.value[1].lastError).toBe('HTTP 502: Bad Gateway');
    expect(mocks.subscriptionsRef.value[1].lastUpdate).toBe('2026-12-08T06:00:00.000Z');
    expect(mocks.subscriptionsRef.value[1].nodeCacheUpdatedAt).toBe('2026-12-08T00:00:00.000Z');
    expect(mocks.subscriptionsRef.value[1].nodeCacheCount).toBe(15);
  });
});

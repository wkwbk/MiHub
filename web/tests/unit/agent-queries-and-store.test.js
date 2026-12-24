import { beforeEach, describe, expect, it, vi } from 'vitest';
import { createPinia, setActivePinia } from 'pinia';
import { API_ENDPOINTS } from '@/constants/api-endpoints.js';
import { fetchAgentConfig, fetchProbeCores } from '@/lib/agent-api.js';
import { api } from '@/lib/http.js';
import { useAgentStore } from '@/stores/useAgentStore.js';
import { useDataStore } from '@/stores/useDataStore.js';

const showToastMock = vi.hoisted(() => vi.fn());

vi.mock('@/lib/agent-api.js', () => ({
  fetchAgentConfig: vi.fn(),
  fetchProbeCores: vi.fn(),
}));

vi.mock('@/lib/http.js', () => ({
  APIError: class APIError extends Error {},
  request: vi.fn(),
  api: {
    get: vi.fn(),
    post: vi.fn(),
    patch: vi.fn(),
    put: vi.fn(),
    del: vi.fn(),
  },
}));

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({ showToast: showToastMock }),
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

describe('TanStack Query store convergence', () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    vi.clearAllMocks();
  });

  it('deduplicates concurrent loadConfig calls via TanStack Query and supports cache/force reload', async () => {
    const deferred = createDeferred();
    fetchAgentConfig.mockReturnValueOnce(deferred.promise);

    const store = useAgentStore();
    const p1 = store.loadConfig();
    const p2 = store.loadConfig();

    expect(fetchAgentConfig).toHaveBeenCalledTimes(1);
    deferred.resolve({
      success: true,
      config: {
        endpoint: 'https://agent.example.com:8443',
        hasToken: true,
        workerToken: 'tok-1',
        githubProxy: 'https://ghproxy.example.com/',
      },
    });

    await Promise.all([p1, p2]);
    expect(store.configLoaded).toBe(true);
    expect(store.endpoint).toBe('https://agent.example.com:8443');
    expect(store.hasToken).toBe(true);
    expect(store.githubProxy).toBe('https://ghproxy.example.com/');

    // Cached call without force does not trigger HTTP
    await store.loadConfig(false);
    expect(fetchAgentConfig).toHaveBeenCalledTimes(1);

    // Forced call invalidates and refetches
    fetchAgentConfig.mockResolvedValueOnce({
      success: true,
      config: {
        endpoint: 'https://agent2.example.com:8443',
        hasToken: false,
      },
    });
    await store.loadConfig(true);
    expect(fetchAgentConfig).toHaveBeenCalledTimes(2);
    expect(store.endpoint).toBe('https://agent2.example.com:8443');
  });

  it('deduplicates concurrent refreshProbeCores calls, skips caching failures, and clears on invalidate/clearCachedData', async () => {
    const deferred = createDeferred();
    fetchProbeCores.mockReturnValueOnce(deferred.promise);

    const store = useAgentStore();
    const p1 = store.refreshProbeCores();
    const p2 = store.refreshProbeCores();

    expect(store.isLoadingProbeCores).toBe(true);
    expect(fetchProbeCores).toHaveBeenCalledTimes(1);

    deferred.resolve({
      success: true,
      engines: {
        'sing-box': { detected: { Engine: 'sing-box', Path: '/usr/bin/sing-box' } },
        xray: { detected: {} },
        mihomo: { detected: { Path: '/usr/bin/mihomo' } },
      },
    });

    const [res1, res2] = await Promise.all([p1, p2]);
    expect(res1).toEqual(['sing-box', 'mihomo']);
    expect(res2).toEqual(['sing-box', 'mihomo']);
    expect(store.isLoadingProbeCores).toBe(false);
    expect(store.hasLoadedProbeCores).toBe(true);

    // Non-forced call uses state/query cache
    const cached = await store.refreshProbeCores(false);
    expect(cached).toEqual(['sing-box', 'mihomo']);
    expect(fetchProbeCores).toHaveBeenCalledTimes(1);

    // Invalidating marks cores stale and refetches on next call
    store.invalidateProbeCores();
    expect(store.hasLoadedProbeCores).toBe(false);
    fetchProbeCores.mockResolvedValueOnce({ success: false });
    const failedFallback = await store.refreshProbeCores(false);
    expect(failedFallback).toEqual([]);
    expect(store.hasLoadedProbeCores).toBe(false);
    expect(fetchProbeCores).toHaveBeenCalledTimes(2);

    // Failed responses are not cached, so next non-forced call retries
    fetchProbeCores.mockResolvedValueOnce({
      success: true,
      engines: {
        xray: { detected: { Engine: 'xray' } },
      },
    });
    const recovered = await store.refreshProbeCores(false);
    expect(recovered).toEqual(['xray']);
    expect(store.hasLoadedProbeCores).toBe(true);
    expect(fetchProbeCores).toHaveBeenCalledTimes(3);

    // clearCachedData removes query cache
    store.clearCachedData();
    expect(store.hasLoadedProbeCores).toBe(false);
    fetchProbeCores.mockResolvedValueOnce({
      success: true,
      engines: {
        'sing-box': { detected: { Engine: 'sing-box' } },
      },
    });
    await store.refreshProbeCores(false);
    expect(fetchProbeCores).toHaveBeenCalledTimes(4);
  });

  it('deduplicates concurrent ensureRuleTemplatesLoaded calls through TanStack Query', async () => {
    const store = useDataStore();
    store.hydrateFromData({ resources: [], profiles: [], config: {} });

    const deferred = createDeferred();
    api.get.mockImplementation((url) => {
      if (url === API_ENDPOINTS.RULE_TEMPLATES) {
        return deferred.promise;
      }
      return Promise.resolve({ success: true, data: [] });
    });

    const p1 = store.ensureRuleTemplatesLoaded();
    const p2 = store.ensureRuleTemplatesLoaded();

    expect(store.isLoadingRuleTemplates).toBe(true);
    expect(api.get).toHaveBeenCalledTimes(1);
    expect(api.get).toHaveBeenCalledWith(API_ENDPOINTS.RULE_TEMPLATES);

    deferred.resolve({
      success: true,
      data: [{ id: 'tpl-1', name: 'Default', type: 'ini', content: '[Rule]\nFINAL,DIRECT' }],
    });

    const [r1, r2] = await Promise.all([p1, p2]);
    expect(r1).toHaveLength(1);
    expect(r2).toHaveLength(1);
    expect(store.isLoadingRuleTemplates).toBe(false);
    expect(store.hasLoadedRuleTemplates).toBe(true);
    expect(store.ruleTemplates[0].id).toBe('tpl-1');
  });
});

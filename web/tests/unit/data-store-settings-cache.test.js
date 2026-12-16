import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createPinia, setActivePinia } from 'pinia';
import { useDataStore } from '@/stores/useDataStore.js';
import { useSettingsStore } from '@/stores/useSettingsStore.js';
import { DEFAULT_SETTINGS } from '@/constants/default-settings.js';

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

function createStore() {
  setActivePinia(createPinia());
  return useDataStore();
}

describe('Data store settings cache', () => {
  beforeEach(() => {
    sessionStorage.clear();
    vi.useFakeTimers();
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
    sessionStorage.clear();
  });

  it('shares one in-flight fetch result across concurrent fetchData calls', async () => {
    let resolveRequest;
    const responseData = { resources: [], profiles: [], ruleTemplates: [], config: {} };
    const fetchMock = vi.fn(
      () =>
        new Promise((resolve) => {
          resolveRequest = () => resolve(jsonResponse(responseData));
        }),
    );
    vi.stubGlobal('fetch', fetchMock);

    const dataStore = createStore();
    const first = dataStore.fetchData();
    const second = dataStore.fetchData();
    expect(fetchMock).toHaveBeenCalledTimes(1);
    resolveRequest();
    const [firstResult, secondResult] = await Promise.all([first, second]);
    expect(firstResult).toBe(true);
    expect(secondResult).toBe(true);
    expect(dataStore.profiles).toEqual([]);
  });

  it('updates the in-memory query cache config after saving settings without writing sessionStorage', async () => {
    const initialData = {
      resources: [],
      profiles: [],
      ruleTemplates: [],
      config: {
        siteName: 'old site',
        enablePublicPage: false,
        templateConfig: 'https://example.com/old.ini',
      },
    };
    const nextSettings = {
      siteName: 'new site',
      enablePublicPage: true,
      templateConfig: 'https://example.com/new.ini',
    };

    vi.stubGlobal(
      'fetch',
      vi.fn(async (url) => {
        if (url === '/api/settings') {
          return jsonResponse({ success: true });
        }
        throw new Error(`Unexpected request: ${url}`);
      }),
    );

    const dataStore = createStore();
    expect(dataStore.hydrateFromData(initialData)).toBe(true);

    await dataStore.saveSettings(nextSettings);

    expect(sessionStorage.getItem('mihub_data_cache')).toBeNull();

    // Same Pinia / Vue Query session reuses updated in-memory query cache
    await dataStore.fetchData(false);

    const settingsStore = useSettingsStore();
    expect(settingsStore.config.siteName).toBe('new site');
    expect(settingsStore.config.enablePublicPage).toBe(true);
    expect(settingsStore.config.templateConfig).toBe('https://example.com/new.ini');
  });

  it('clearCachedData resets settingsStore.config to DEFAULT_SETTINGS instead of empty object', () => {
    const dataStore = createStore();
    const settingsStore = useSettingsStore();
    settingsStore.updateConfig({ fileName: 'CustomName' });

    dataStore.clearCachedData();

    expect(settingsStore.config.fileName).toBe(DEFAULT_SETTINGS.fileName);
    expect(settingsStore.config.customPage).toBeDefined();
  });
});

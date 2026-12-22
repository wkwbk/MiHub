import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { nextTick } from 'vue';
import { createPinia, setActivePinia } from 'pinia';
import { DEFAULT_SETTINGS } from '@/constants/default-settings.js';
import { QUERY_KEYS, resolvePiniaQueryClient } from '@/lib/query-client.js';
import { DEFAULT_PANEL_BASE_PATH, setPanelBasePath } from '@/utils/panel-path.js';
import {
  AGENT_HUB_ACTIVE_TAB_STORAGE_KEY,
  ALL_WORKSPACE_TAB_STORAGE_KEYS,
  DASHBOARD_ACTIVE_TAB_STORAGE_KEY,
  LOGS_CENTER_ACTIVE_TAB_STORAGE_KEY,
  SETTINGS_ACTIVE_TAB_STORAGE_KEY,
  SUBSCRIPTION_HUB_ACTIVE_TAB_STORAGE_KEY,
} from '@/utils/workspace-tab-memory.js';

const apiMocks = vi.hoisted(() => ({
  fetchInitialData: vi.fn(),
  fetchPublicConfig: vi.fn(),
  login: vi.fn(),
  logoutSession: vi.fn(),
}));

vi.mock('@/lib/api/auth.js', () => apiMocks);
vi.mock('@/lib/api/resources.js', () => apiMocks);
vi.mock('@/lib/api/settings.js', () => apiMocks);
vi.mock('@/router', () => ({
  default: { push: vi.fn() },
}));
vi.mock('@/utils/error-handler.js', () => ({
  handleError: vi.fn(),
}));

class FakeWebSocket {
  static instances = [];

  constructor(url) {
    this.url = url;
    this.closed = false;
    this.onmessage = null;
    this.onerror = null;
    this.onclose = null;
    FakeWebSocket.instances.push(this);
  }

  emit(event, data) {
    if (typeof this.onmessage === 'function') {
      this.onmessage({ data: JSON.stringify({ event, data }) });
    }
  }

  close() {
    this.closed = true;
  }
}

describe('logout and 401 full memory and query cache cleanup', () => {
  const originalWebSocket = globalThis.WebSocket;

  beforeEach(() => {
    setActivePinia(createPinia());
    sessionStorage.clear();
    FakeWebSocket.instances = [];
    globalThis.WebSocket = FakeWebSocket;
    vi.clearAllMocks();
  });

  afterEach(async () => {
    const { useAgentStore } = await import('@/stores/useAgentStore.js');
    useAgentStore().stopEventStream();
    globalThis.WebSocket = originalWebSocket;
    sessionStorage.clear();
    setPanelBasePath(DEFAULT_PANEL_BASE_PATH);
  });

  async function seedAuthenticatedState() {
    const { useSessionStore } = await import('@/stores/useSessionStore.js');
    const { useDataStore } = await import('@/stores/useDataStore.js');
    const { useAgentStore } = await import('@/stores/useAgentStore.js');
    const { useSettingsStore } = await import('@/stores/useSettingsStore.js');

    const sessionStore = useSessionStore();
    const dataStore = useDataStore();
    const agentStore = useAgentStore();
    const settingsStore = useSettingsStore();
    const queryClient = resolvePiniaQueryClient();

    apiMocks.fetchPublicConfig.mockResolvedValue({
      success: true,
      data: {
        enablePublicPage: true,
        hasCustomPanelPath: false,
        isLoginPath: false,
        turnstile: { siteKey: '', enableForGuestbook: false, enableForLogin: false },
        customPage: {},
      },
    });
    apiMocks.fetchInitialData.mockResolvedValue({
      success: true,
      data: {
        resources: [{ id: 'sub-1', name: 'Airport', url: 'https://sub.example/feed', enabled: true, tags: [] }],
        profiles: [{ id: 'prof-1', name: 'Daily', enabled: true, tags: [] }],
        ruleTemplates: [{ id: 'tpl-1', name: 'Rule' }],
        config: { siteName: 'SecretPanel', panelBasePath: '/admin-secret' },
      },
    });

    await sessionStore.checkSession();

    agentStore.endpoint = 'https://master.example.com:18080';
    agentStore.configLoaded = true;
    agentStore.hasLoaded = true;
    agentStore.activeMainTab = 'inbounds';
    agentStore.workers = [{ id: 'w-1', name: 'Node-1', online: true }];
    agentStore.availableProbeCores = ['sing-box'];
    agentStore.hasLoadedProbeCores = true;
    agentStore.resourcesDirty = true;
    await nextTick();

    const es = FakeWebSocket.instances[FakeWebSocket.instances.length - 1];
    expect(es).toBeDefined();
    es.emit('ready', { seq: 1, workers: [{ id: 'w-1', name: 'Node-1', online: true }] });
    expect(agentStore.streamStatus).toBe('connected');
    expect(agentStore.workersLoaded).toBe(true);

    // Populate secondary queries outside appData/settings/ruleTemplates
    queryClient.setQueryData(QUERY_KEYS.analyticsEvents({ profileId: 'prof-1' }), { items: [{ id: 'log-1' }], total: 1 });
    queryClient.setQueryData(QUERY_KEYS.webdavRemoteFiles, [{ name: 'backup.json', path: '/MiHub/backup.json' }]);
    queryClient.setQueryData(QUERY_KEYS.r2RemoteFiles, [{ name: 'r2-backup.json', path: 'MiHub/r2-backup.json' }]);

    sessionStorage.setItem(DASHBOARD_ACTIVE_TAB_STORAGE_KEY, 'analytics');
    sessionStorage.setItem(SUBSCRIPTION_HUB_ACTIVE_TAB_STORAGE_KEY, 'profiles');
    sessionStorage.setItem(AGENT_HUB_ACTIVE_TAB_STORAGE_KEY, 'domains');
    sessionStorage.setItem(LOGS_CENTER_ACTIVE_TAB_STORAGE_KEY, 'audit');
    sessionStorage.setItem(SETTINGS_ACTIVE_TAB_STORAGE_KEY, 'system');

    expect(dataStore.subscriptions).toHaveLength(1);
    expect(dataStore.profiles).toHaveLength(1);
    expect(dataStore.ruleTemplates).toHaveLength(1);
    expect(dataStore.hasDataLoaded).toBe(true);
    expect(settingsStore.config.siteName).toBe('SecretPanel');
    expect(settingsStore.config.panelBasePath).toBe('/admin-secret');
    expect(sessionStorage.getItem('mihub_data_cache')).toBeNull();
    expect(queryClient.getQueryData(QUERY_KEYS.appData)).toBeDefined();
    expect(queryClient.getQueryData(QUERY_KEYS.analyticsEvents({ profileId: 'prof-1' }))).toBeDefined();
    expect(queryClient.getQueryData(QUERY_KEYS.webdavRemoteFiles)).toBeDefined();
    expect(queryClient.getQueryData(QUERY_KEYS.r2RemoteFiles)).toBeDefined();

    return { sessionStore, dataStore, agentStore, settingsStore, queryClient };
  }

  it('wipes all stores, flags, sessionStorage, and unrelated TanStack Query caches on logout()', async () => {
    const { sessionStore, dataStore, agentStore, settingsStore, queryClient } = await seedAuthenticatedState();
    apiMocks.logoutSession.mockResolvedValue({ success: true });

    await sessionStore.logout();

    expect(sessionStore.sessionState).toBe('loggedOut');
    expect(sessionStore.initialData).toBeNull();
    expect(dataStore.subscriptions).toEqual([]);
    expect(dataStore.profiles).toEqual([]);
    expect(dataStore.ruleTemplates).toEqual([]);
    expect(dataStore.lastUpdated).toBeNull();
    expect(dataStore.hasDataLoaded).toBe(false);
    expect(agentStore.hasLoaded).toBe(false);
    expect(agentStore.workersLoaded).toBe(false);
    expect(agentStore.configLoaded).toBe(false);
    expect(agentStore.workers).toEqual([]);
    expect(agentStore.activeMainTab).toBe('hosts');
    expect(agentStore.availableProbeCores).toBeNull();
    expect(agentStore.hasLoadedProbeCores).toBe(false);
    expect(agentStore.streamStatus).toBe('paused');
    expect(agentStore.resourcesDirty).toBe(false);
    expect(FakeWebSocket.instances[0].closed).toBe(true);
    expect(settingsStore.config).toEqual(DEFAULT_SETTINGS);
    expect(sessionStorage.getItem('mihub_data_cache')).toBeNull();
    expect(queryClient.getQueryData(QUERY_KEYS.appData)).toBeUndefined();
    expect(queryClient.getQueryData(QUERY_KEYS.analyticsEvents({ profileId: 'prof-1' }))).toBeUndefined();
    expect(queryClient.getQueryData(QUERY_KEYS.webdavRemoteFiles)).toBeUndefined();
    expect(queryClient.getQueryData(QUERY_KEYS.r2RemoteFiles)).toBeUndefined();
    for (const key of ALL_WORKSPACE_TAB_STORAGE_KEYS) {
      expect(sessionStorage.getItem(key)).toBeNull();
    }
  });

  it('wipes all stores and TanStack Query caches on handleUnauthorized()', async () => {
    const { sessionStore, dataStore, agentStore, settingsStore, queryClient } = await seedAuthenticatedState();

    const handled = await sessionStore.handleUnauthorized();

    expect(handled).toBe(true);
    expect(sessionStore.sessionState).toBe('loggedOut');
    expect(sessionStore.initialData).toBeNull();
    expect(dataStore.subscriptions).toEqual([]);
    expect(dataStore.profiles).toEqual([]);
    expect(dataStore.lastUpdated).toBeNull();
    expect(dataStore.hasDataLoaded).toBe(false);
    expect(agentStore.hasLoaded).toBe(false);
    expect(agentStore.workersLoaded).toBe(false);
    expect(agentStore.configLoaded).toBe(false);
    expect(agentStore.workers).toEqual([]);
    expect(agentStore.availableProbeCores).toBeNull();
    expect(agentStore.hasLoadedProbeCores).toBe(false);
    expect(agentStore.streamStatus).toBe('paused');
    expect(agentStore.resourcesDirty).toBe(false);
    expect(FakeWebSocket.instances[0].closed).toBe(true);
    expect(settingsStore.config).toEqual(DEFAULT_SETTINGS);
    expect(sessionStorage.getItem('mihub_data_cache')).toBeNull();
    expect(queryClient.getQueryData(QUERY_KEYS.analyticsEvents({ profileId: 'prof-1' }))).toBeUndefined();
    expect(queryClient.getQueryData(QUERY_KEYS.webdavRemoteFiles)).toBeUndefined();
    expect(queryClient.getQueryData(QUERY_KEYS.r2RemoteFiles)).toBeUndefined();
    for (const key of ALL_WORKSPACE_TAB_STORAGE_KEYS) {
      expect(sessionStorage.getItem(key)).toBeNull();
    }
  });
});

import { beforeEach, describe, expect, it, vi } from 'vitest';
import { createPinia, setActivePinia } from 'pinia';
import { defineComponent, isReactive } from 'vue';
import { QueryClient } from '@tanstack/vue-query';
import { APIError, api } from '@/lib/http.js';
import { bindPiniaQueryClient } from '@/lib/query-client.js';
import { useDataStore } from '@/stores/useDataStore.js';
import { useSettingsStore } from '@/stores/useSettingsStore.js';
import { useVersionStore } from '@/stores/useVersionStore.js';
import { DEFAULT_SETTINGS } from '@/constants/default-settings.js';
import { closeContextMenu, openContextMenu, useContextMenuState } from '@/composables/useContextMenu.js';

describe('Batch 1 audit regressions', () => {
  beforeEach(() => {
    const pinia = createPinia();
    setActivePinia(pinia);
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    bindPiniaQueryClient(pinia, qc);
    vi.restoreAllMocks();
  });

  it('dataStore.saveSettings recovers latest settings on 409 VERSION_CONFLICT', async () => {
    const serverLatest = { fileName: 'ServerLatest', configVersion: 7 };
    vi.spyOn(api, 'patch').mockRejectedValueOnce(
      new APIError('Version conflict', 409, {
        success: false,
        code: 'VERSION_CONFLICT',
        data: serverLatest,
      }),
    );

    const dataStore = useDataStore();
    const settingsStore = useSettingsStore();
    settingsStore.updateConfig({ fileName: 'LocalEdit', configVersion: 5 });

    await expect(dataStore.saveSettings({ fileName: 'LocalEdit' }, { silent: true })).rejects.toThrow('Version conflict');
    expect(settingsStore.config.fileName).toBe('ServerLatest');
    expect(settingsStore.config.configVersion).toBe(7);
  });

  it('clearCachedData resets settingsStore.config to DEFAULT_SETTINGS instead of empty object', () => {
    const dataStore = useDataStore();
    const settingsStore = useSettingsStore();
    settingsStore.updateConfig({ fileName: 'CustomName' });

    dataStore.clearCachedData();

    expect(settingsStore.config.fileName).toBe(DEFAULT_SETTINGS.fileName);
    expect(settingsStore.config.customPage).toBeDefined();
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

  it('openContextMenu marks component icons as raw so Vue does not proxy components', () => {
    const FakeIcon = defineComponent({ name: 'FakeIcon', render: () => null });
    const evt = new MouseEvent('contextmenu', { clientX: 10, clientY: 20 });

    openContextMenu(evt, [{ label: 'Test', icon: FakeIcon, action: () => {} }]);
    const state = useContextMenuState();

    expect(state.open).toBe(true);
    expect(state.items).toHaveLength(1);
    const first = state.items[0];
    expect(first.type).not.toBe('separator');
    if (first.type !== 'separator') {
      expect(isReactive(first.icon)).toBe(false);
    }
    closeContextMenu();
  });

  it('useVersionStore does not cache failed release checks in Vue Query', async () => {
    const getSpy = vi
      .spyOn(api, 'get')
      .mockRejectedValueOnce(new Error('network down'))
      .mockResolvedValueOnce({ tag_name: 'v9.9.9', body: 'notes' });

    const versionStore = useVersionStore();
    await versionStore.checkVersion(true);
    expect(versionStore.latestRelease).toBeNull();

    await versionStore.checkVersion(true);
    expect(getSpy).toHaveBeenCalledTimes(2);
    expect(versionStore.latestRelease?.tag_name).toBe('v9.9.9');
  });
});

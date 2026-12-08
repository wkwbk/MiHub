import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createPinia, setActivePinia } from 'pinia';
import { useSettingsLogic } from '@/composables/useSettingsLogic.js';
import { bindPiniaQueryClient, createAppQueryClient, QUERY_KEYS } from '@/lib/query-client.js';
import { useSettingsStore } from '@/stores/useSettingsStore.js';
import { useSessionStore } from '@/stores/useSessionStore.js';
import { DEFAULT_PANEL_BASE_PATH, setPanelBasePath } from '@/utils/panel-path.js';

const { fetchSettings, saveSettings, resetSettings, showToast } = vi.hoisted(() => ({
  fetchSettings: vi.fn(),
  saveSettings: vi.fn(),
  resetSettings: vi.fn(),
  showToast: vi.fn(),
}));

vi.mock('@/lib/api.js', () => ({
  fetchSettings,
  saveSettings,
  resetSettings,
}));

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({ showToast }),
}));

vi.mock('@/composables/useBackupLogic.js', () => ({
  useBackupLogic: () => ({
    exportBackup: vi.fn(),
    importBackup: vi.fn(),
  }),
}));

describe('useSettingsLogic externalApi normalization', () => {
  beforeEach(() => {
    fetchSettings.mockReset();
    saveSettings.mockReset();
    resetSettings.mockReset();
    showToast.mockReset();
  });

  afterEach(() => {
    setPanelBasePath(DEFAULT_PANEL_BASE_PATH);
  });

  it('hydrates missing externalApi defaults when loading settings', async () => {
    fetchSettings.mockResolvedValue({
      success: true,
      data: {
        storageType: 'sqlite',
        externalApi: { enabled: true },
      },
    });

    const { settings, loadSettings } = useSettingsLogic();
    await loadSettings({ force: true });

    expect(settings.value.externalApi.enabled).toBe(true);
    expect(settings.value.externalApi.tokens).toEqual([{ name: 'default', token: '' }]);
  });

  it('updates state and caches without reloading the page after saving settings', async () => {
    saveSettings.mockResolvedValue({
      success: true,
      data: {
        storageType: 'sqlite',
        fileName: 'MiHub-Updated',
        panelBasePath: '/secret-portal',
      },
    });
    const reload = vi.fn();
    const originalReload = window.location.reload;
    window.location.reload = reload;

    const pinia = createPinia();
    setActivePinia(pinia);
    const queryClient = createAppQueryClient();
    bindPiniaQueryClient(pinia, queryClient);

    try {
      const { settings, handleSave } = useSettingsLogic();
      settings.value.fileName = 'MiHub-Updated';

      expect(await handleSave()).toBe(true);
      expect(reload).not.toHaveBeenCalled();
      expect(showToast).toHaveBeenCalledWith(expect.any(String), 'success');
      expect(useSettingsStore().config.fileName).toBe('MiHub-Updated');
      expect(useSessionStore().subscriptionConfig.panelBasePath).toBe('/secret-portal');
      expect(queryClient.getQueryData(QUERY_KEYS.settings)?.fileName).toBe('MiHub-Updated');
    } finally {
      window.location.reload = originalReload;
    }
  });

  it('reuses cached settings across repeated loadSettings calls when Pinia is active', async () => {
    const pinia = createPinia();
    setActivePinia(pinia);
    const queryClient = createAppQueryClient();
    bindPiniaQueryClient(pinia, queryClient);

    fetchSettings.mockResolvedValue({
      success: true,
      data: {
        storageType: 'sqlite',
        fileName: 'CachedSite',
      },
    });

    const first = useSettingsLogic();
    await first.loadSettings();
    expect(first.settings.value.fileName).toBe('CachedSite');
    expect(fetchSettings).toHaveBeenCalledTimes(1);

    const second = useSettingsLogic();
    await second.loadSettings();
    expect(second.settings.value.fileName).toBe('CachedSite');
    expect(fetchSettings).toHaveBeenCalledTimes(1);

    await second.loadSettings({ force: true });
    expect(fetchSettings).toHaveBeenCalledTimes(2);
  });

  it('normalizes blank token names before saving', async () => {
    saveSettings.mockResolvedValue({ success: true });
    const originalReload = window.location.reload;
    window.location.reload = vi.fn();

    try {
      const { settings, handleSave } = useSettingsLogic();
      settings.value.externalApi = {
        enabled: true,
        tokens: [{ name: '   ', token: 'abc123' }],
      };

      const result = await handleSave();

      expect(result).toBe(true);
      expect(saveSettings).toHaveBeenCalledTimes(1);
      expect(saveSettings.mock.calls[0][0].externalApi).toEqual({
        enabled: true,
        tokens: [{ name: 'token-1', token: 'abc123' }],
      });
    } finally {
      window.location.reload = originalReload;
    }
  });

  it('preserves redacted externalApi token metadata (id, hasToken, tokenPreview) when loading settings', async () => {
    fetchSettings.mockResolvedValue({
      success: true,
      data: {
        storageType: 'sqlite',
        externalApi: {
          enabled: true,
          tokens: [{ id: 'tok-1', name: 'automation', token: '', hasToken: true, tokenPreview: 'abcd****wxyz' }],
        },
      },
    });

    const { settings, loadSettings } = useSettingsLogic();
    await loadSettings({ force: true });

    expect(settings.value.externalApi.tokens).toEqual([
      { id: 'tok-1', name: 'automation', token: '', hasToken: true, tokenPreview: 'abcd****wxyz' },
    ]);
  });

  it('tracks hasChanges accurately across edits, reverts, disguise updates, and saves', async () => {
    fetchSettings.mockResolvedValue({
      success: true,
      data: {
        storageType: 'sqlite',
        fileName: 'MiHub',
        disguise: { pageType: 'default', redirectUrl: '' },
      },
    });
    saveSettings.mockResolvedValue({
      success: true,
      data: {
        storageType: 'sqlite',
        fileName: 'MiHub-Next',
        disguise: { pageType: 'redirect', redirectUrl: 'https://example.com' },
      },
    });

    const { settings, disguiseConfig, hasChanges, loadSettings, handleSave } = useSettingsLogic();
    await loadSettings({ force: true });

    // Clean immediately after load; handleSave should no-op
    expect(hasChanges.value).toBe(false);
    expect(await handleSave()).toBe(false);
    expect(saveSettings).not.toHaveBeenCalled();

    // Editing a setting marks dirty
    settings.value = { ...settings.value, fileName: 'MiHub-Edited' };
    expect(hasChanges.value).toBe(true);

    // Reverting back to the original value clears dirty state
    settings.value = { ...settings.value, fileName: 'MiHub' };
    expect(hasChanges.value).toBe(false);

    // Editing disguiseConfig marks dirty, reverting clears it
    disguiseConfig.value = { pageType: 'redirect', redirectUrl: 'https://example.com' };
    expect(hasChanges.value).toBe(true);
    disguiseConfig.value = { pageType: 'default', redirectUrl: '' };
    expect(hasChanges.value).toBe(false);

    // Editing and saving resets dirty state back to false
    settings.value = { ...settings.value, fileName: 'MiHub-Next' };
    disguiseConfig.value = { pageType: 'redirect', redirectUrl: 'https://example.com' };
    expect(hasChanges.value).toBe(true);
    expect(await handleSave()).toBe(true);
    expect(saveSettings).toHaveBeenCalledTimes(1);
    expect(hasChanges.value).toBe(false);
  });
});

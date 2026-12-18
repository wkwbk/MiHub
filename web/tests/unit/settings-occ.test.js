import { describe, it, expect, vi, beforeEach } from 'vitest';
import { flushPromises } from '@vue/test-utils';
import { defineComponent, nextTick } from 'vue';
import { createPinia, setActivePinia } from 'pinia';
import { QueryClient } from '@tanstack/vue-query';
import { bindPiniaQueryClient, QUERY_KEYS } from '@/lib/query-client.js';
import { DEFAULT_SETTINGS } from '@/constants/default-settings.js';
import { useDataStore } from '@/stores/useDataStore.js';
import { useSettingsStore } from '@/stores/useSettingsStore.js';
import { useSettingsLogic } from '@/composables/useSettingsLogic.js';
import BasicSettings from '@/components/settings/sections/BasicSettings.vue';
import WebdavBackupSettings from '@/components/settings/sections/WebdavBackupSettings.vue';
import TwoFactorSettingsCard from '@/components/settings/sections/TwoFactorSettingsCard.vue';
import { mountWithPlugins } from '../helpers/mount.js';
import { PASSIVE_SELECT_STUBS, SwitchStub } from '../helpers/stubs.js';

const { MockAPIError, getMock, postMock, patchMock, requestMock, showToastMock, confirmActionMock } = vi.hoisted(
  () => ({
    MockAPIError: class APIError extends Error {
      constructor(message, status = 500, data = null) {
        super(message);
        this.name = 'APIError';
        this.status = status;
        this.data = data;
      }
    },
    getMock: vi.fn(),
    postMock: vi.fn(),
    patchMock: vi.fn(),
    requestMock: vi.fn(),
    showToastMock: vi.fn(),
    confirmActionMock: vi.fn(),
  }),
);

vi.mock('qrcode', () => ({
  default: { toDataURL: vi.fn(async () => 'data:image/png;base64,MOCKQR') },
}));

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({ showToast: showToastMock }),
}));

vi.mock('@/composables/useConfirm.js', () => ({
  confirmAction: (...args) => confirmActionMock(...args),
}));

vi.mock('@/lib/http.js', () => ({
  APIError: MockAPIError,
  request: (...args) => requestMock(...args),
  api: {
    patch: patchMock,
    get: getMock,
    post: postMock,
    put: vi.fn(),
    delete: vi.fn(),
  },
}));

import { saveSettingsWithQueryClient } from '@/queries/useAppDataQueries.js';

describe('saveSettingsWithQueryClient OCC configVersion', () => {
  beforeEach(() => {
    getMock.mockReset();
    postMock.mockReset();
    patchMock.mockReset();
    requestMock.mockReset();
    showToastMock.mockReset();
    confirmActionMock.mockReset();
    confirmActionMock.mockResolvedValue(true);
  });

  it('forwards configVersion from currentConfig and updates cached version on success', async () => {
    const qc = new QueryClient();
    qc.setQueryData(QUERY_KEYS.settings, { fileName: 'Old', configVersion: 3 });
    qc.setQueryData(QUERY_KEYS.appData, {
      resources: [],
      profiles: [],
      ruleTemplates: [],
      config: { fileName: 'Old', configVersion: 3 },
    });

    patchMock.mockResolvedValue({
      success: true,
      configVersion: 4,
      data: { fileName: 'New', configVersion: 4 },
    });

    const res = await saveSettingsWithQueryClient(
      qc,
      { fileName: 'New' },
      { currentConfig: { fileName: 'Old', configVersion: 3 } },
    );

    expect(patchMock).toHaveBeenCalledWith('/api/settings', { fileName: 'New', configVersion: 3 }, {});
    expect(res.configVersion).toBe(4);
    expect(qc.getQueryData(QUERY_KEYS.settings)).toMatchObject({ fileName: 'New', configVersion: 4 });
    expect(qc.getQueryData(QUERY_KEYS.appData)).toMatchObject({
      config: { fileName: 'New', configVersion: 4 },
    });
  });

  it('rolls back optimistic update and syncs latest server data on 409 VERSION_CONFLICT', async () => {
    const qc = new QueryClient();
    const invalidateSpy = vi.spyOn(qc, 'invalidateQueries');
    qc.setQueryData(QUERY_KEYS.settings, { fileName: 'Local', configVersion: 2 });
    qc.setQueryData(QUERY_KEYS.appData, {
      resources: [],
      profiles: [],
      ruleTemplates: [],
      config: { fileName: 'Local', configVersion: 2 },
    });

    const conflictErr = Object.assign(new Error('系统设置已被其他会话修改，请刷新后重试'), {
      status: 409,
      data: {
        success: false,
        code: 'VERSION_CONFLICT',
        configVersion: 5,
        data: { fileName: 'RemoteLatest', configVersion: 5 },
      },
    });
    patchMock.mockRejectedValue(conflictErr);

    await expect(
      saveSettingsWithQueryClient(
        qc,
        { fileName: 'StaleEdit' },
        { currentConfig: { fileName: 'Local', configVersion: 2 } },
      ),
    ).rejects.toThrow('系统设置已被其他会话修改');

    expect(qc.getQueryData(QUERY_KEYS.settings)).toMatchObject({ fileName: 'RemoteLatest', configVersion: 5 });
    expect(qc.getQueryData(QUERY_KEYS.appData)).toMatchObject({
      config: { fileName: 'RemoteLatest', configVersion: 5 },
    });
    expect(invalidateSpy).toHaveBeenCalledWith({ queryKey: QUERY_KEYS.settings });
    expect(invalidateSpy).toHaveBeenCalledWith({ queryKey: QUERY_KEYS.appData });
  });

  it('dataStore.saveSettings recovers latest settings on 409 VERSION_CONFLICT', async () => {
    const pinia = createPinia();
    setActivePinia(pinia);
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    bindPiniaQueryClient(pinia, qc);

    const serverLatest = { fileName: 'ServerLatest', configVersion: 7 };
    patchMock.mockRejectedValueOnce(
      new MockAPIError('Version conflict', 409, {
        success: false,
        code: 'VERSION_CONFLICT',
        data: serverLatest,
      }),
    );

    const dataStore = useDataStore();
    const settingsStore = useSettingsStore();
    settingsStore.updateConfig({ fileName: 'LocalEdit', configVersion: 5 });

    await expect(dataStore.saveSettings({ fileName: 'LocalEdit' }, { silent: true })).rejects.toThrow(
      'Version conflict',
    );
    expect(settingsStore.config.fileName).toBe('ServerLatest');
    expect(settingsStore.config.configVersion).toBe(7);
  });

  it('syncPersistedSettings updates baseline configVersion, preserves unsaved edits, and syncs store/cache', async () => {
    const serverSettings = {
      ...structuredClone(DEFAULT_SETTINGS),
      configVersion: 7,
      fileName: 'SavedName',
      myToken: 'old-token',
      tokenAutoRotate: { enabled: true, intervalDays: 3, lastRotatedAt: null },
      webdavBackup: { ...DEFAULT_SETTINGS.webdavBackup, enabled: true, retentionCount: 5 },
    };
    getMock.mockResolvedValue(serverSettings);
    patchMock.mockResolvedValue({
      success: true,
      data: {
        ...serverSettings,
        configVersion: 10,
        webdavBackup: { ...serverSettings.webdavBackup, retentionCount: 12 },
      },
    });

    const Host = defineComponent({
      setup() {
        return useSettingsLogic();
      },
      template: '<div />',
    });
    const { wrapper, pinia, queryClient: qc } = mountWithPlugins(Host, { queryClient: true });
    bindPiniaQueryClient(pinia, qc);

    await wrapper.vm.loadSettings({ force: true });
    expect(wrapper.vm.hasChanges).toBe(false);
    expect(wrapper.vm.settings.configVersion).toBe(7);

    wrapper.vm.syncPersistedSettings({
      myToken: 'rotated-token',
      tokenAutoRotate: { lastRotatedAt: '2026-12-15T10:00:00Z' },
      configVersion: 8,
    });
    await nextTick();

    expect(wrapper.vm.hasChanges).toBe(false);
    expect(wrapper.vm.settings.configVersion).toBe(8);
    expect(wrapper.vm.settings.myToken).toBe('rotated-token');
    expect(useSettingsStore().config.configVersion).toBe(8);
    expect(qc.getQueryData(QUERY_KEYS.settings)).toMatchObject({ configVersion: 8, myToken: 'rotated-token' });

    wrapper.vm.settings.webdavBackup = { ...wrapper.vm.settings.webdavBackup, retentionCount: 12 };
    await nextTick();
    wrapper.vm.syncPersistedSettings({
      webdavBackup: {
        lastBackupAt: '2026-12-15T11:00:00Z',
        lastBackupStatus: 'success',
        lastBackupMessage: 'done',
        lastBackupFile: 'bak.json',
      },
      configVersion: 9,
    });
    await nextTick();

    expect(wrapper.vm.hasChanges).toBe(true);
    expect(wrapper.vm.settings.configVersion).toBe(9);
    expect(wrapper.vm.settings.webdavBackup.retentionCount).toBe(12);
    expect(wrapper.vm.settings.webdavBackup.lastBackupFile).toBe('bak.json');

    await wrapper.vm.handleSave();
    expect(patchMock).toHaveBeenCalledWith(
      '/api/settings',
      expect.objectContaining({ configVersion: 9, webdavBackup: expect.objectContaining({ retentionCount: 12 }) }),
      {},
    );
  });

  it('BasicSettings, WebdavBackupSettings, and TwoFactorSettingsCard propagate configVersion via inject without dirtying Settings', async () => {
    const serverSettings = {
      ...structuredClone(DEFAULT_SETTINGS),
      configVersion: 3,
      myToken: 'tok-v3',
      tokenAutoRotate: { enabled: true, intervalDays: 2, lastRotatedAt: null },
      webdavBackup: { ...DEFAULT_SETTINGS.webdavBackup, enabled: true, endpoint: 'https://dav.example.com' },
    };
    getMock.mockImplementation(async (url) => {
      if (url === '/api/settings') return serverSettings;
      if (url === '/api/backup/webdav/list') return { success: true, data: [] };
      return { success: true, data: [] };
    });
    postMock.mockImplementation(async (url) => {
      if (url === '/api/settings/rotate-token') {
        return {
          success: true,
          data: { myToken: 'tok-v4', rotatedAt: '2026-12-15T12:00:00Z', notifyQueued: false, configVersion: 4 },
        };
      }
      if (url === '/api/backup/webdav/run') {
        return {
          success: true,
          timestamp: '2026-12-15T12:05:00Z',
          file: 'bak-v5.json',
          message: 'OK',
          configVersion: 5,
        };
      }
      return { success: true };
    });
    requestMock.mockImplementation(async (url) => {
      if (url === '/api/auth/2fa/status') return { success: true, enabled: false, recoveryCodesRemaining: 0 };
      if (url === '/api/auth/2fa/setup') {
        return {
          success: true,
          secret: 'JBSWY3DPEHPK3PXP',
          otpauthUri: 'otpauth://totp/MiHub?secret=JBSWY3DPEHPK3PXP',
          configVersion: 6,
        };
      }
      if (url === '/api/auth/2fa/enable')
        return { success: true, enabled: true, recoveryCodes: ['ABCD-1234'], configVersion: 7 };
      return { success: true };
    });

    const Host = defineComponent({
      components: { BasicSettings, WebdavBackupSettings, TwoFactorSettingsCard },
      setup() {
        return useSettingsLogic();
      },
      template: `
        <div>
          <BasicSettings :settings="settings" :disguise-config="disguiseConfig" @update:settings="settings = $event" @update:disguise-config="disguiseConfig = $event" />
          <WebdavBackupSettings :settings="settings" @update:settings="settings = $event" />
          <TwoFactorSettingsCard />
        </div>
      `,
    });

    const {
      wrapper,
      pinia,
      queryClient: qc,
    } = mountWithPlugins(Host, {
      queryClient: true,
      stubs: { ...PASSIVE_SELECT_STUBS, Switch: SwitchStub, SettingHelpTip: true },
    });
    bindPiniaQueryClient(pinia, qc);

    await wrapper.vm.loadSettings({ force: true });
    await flushPromises();
    expect(wrapper.vm.hasChanges).toBe(false);

    await wrapper.get('[data-testid="rotate-mytoken-now-btn"]').trigger('click');
    await flushPromises();
    expect(wrapper.vm.settings.myToken).toBe('tok-v4');
    expect(wrapper.vm.settings.configVersion).toBe(4);
    expect(wrapper.vm.hasChanges).toBe(false);

    await wrapper
      .findAll('button')
      .find((b) => b.text().trim() === '立即备份')
      .trigger('click');
    await flushPromises();
    expect(wrapper.vm.settings.webdavBackup.lastBackupFile).toBe('bak-v5.json');
    expect(wrapper.vm.settings.configVersion).toBe(5);
    expect(wrapper.vm.hasChanges).toBe(false);

    await wrapper.get('[data-testid="two-factor-enable-switch"]').trigger('click');
    await flushPromises();
    expect(wrapper.vm.settings.configVersion).toBe(6);

    await wrapper.find('input[placeholder="123456"]').setValue('123456');
    await wrapper
      .findAll('button')
      .find((b) => b.text().trim() === '确认并启用')
      .trigger('click');
    await flushPromises();
    expect(wrapper.vm.settings.configVersion).toBe(7);
    expect(wrapper.vm.hasChanges).toBe(false);
  });
});

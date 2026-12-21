import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises } from '@vue/test-utils';
import { i18n, setLocale } from '@/i18n/index.js';
import WebdavBackupSettings from '@/components/settings/sections/WebdavBackupSettings.vue';
import R2BackupSettings from '@/components/settings/sections/R2BackupSettings.vue';
import { DEFAULT_SETTINGS } from '@/constants/default-settings.js';
import { QUERY_KEYS } from '@/lib/query-client.js';
import { downloadDataUrlFile, downloadJsonFile } from '@/utils/import-file.js';
import { DEFAULT_PANEL_BASE_PATH, setPanelBasePath } from '@/utils/panel-path.js';
import { mountWithPlugins } from '../helpers/mount.js';
import { SwitchStub } from '../helpers/stubs.js';

const { showToast, confirmAction, backupApi } = vi.hoisted(() => ({
  showToast: vi.fn(),
  confirmAction: vi.fn(),
  backupApi: {
    testWebdavConnection: vi.fn(),
    runWebdavBackup: vi.fn(),
    runWebdavSqliteBackup: vi.fn(),
    listWebdavBackups: vi.fn(),
    downloadWebdavBackup: vi.fn(),
    restoreWebdavBackup: vi.fn(),
    deleteWebdavBackup: vi.fn(),
    testR2Connection: vi.fn(),
    runR2Backup: vi.fn(),
    runR2SqliteBackup: vi.fn(),
    listR2Backups: vi.fn(),
    downloadR2Backup: vi.fn(),
    restoreR2Backup: vi.fn(),
    deleteR2Backup: vi.fn(),
  },
}));

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({ showToast }),
}));

vi.mock('@/composables/useConfirm.js', () => ({
  confirmAction: (...args) => confirmAction(...args),
}));

vi.mock('@/lib/api/backup.js', () => ({
  testWebdavConnection: (...args) => backupApi.testWebdavConnection(...args),
  runWebdavBackup: (...args) => backupApi.runWebdavBackup(...args),
  runWebdavSqliteBackup: (...args) => backupApi.runWebdavSqliteBackup(...args),
  listWebdavBackups: (...args) => backupApi.listWebdavBackups(...args),
  downloadWebdavBackup: (...args) => backupApi.downloadWebdavBackup(...args),
  restoreWebdavBackup: (...args) => backupApi.restoreWebdavBackup(...args),
  deleteWebdavBackup: (...args) => backupApi.deleteWebdavBackup(...args),
  testR2Connection: (...args) => backupApi.testR2Connection(...args),
  runR2Backup: (...args) => backupApi.runR2Backup(...args),
  runR2SqliteBackup: (...args) => backupApi.runR2SqliteBackup(...args),
  listR2Backups: (...args) => backupApi.listR2Backups(...args),
  downloadR2Backup: (...args) => backupApi.downloadR2Backup(...args),
  restoreR2Backup: (...args) => backupApi.restoreR2Backup(...args),
  deleteR2Backup: (...args) => backupApi.deleteR2Backup(...args),
}));

const PROVIDERS = [
  {
    name: 'WebDAV',
    providerLabel: 'WebDAV',
    Component: WebdavBackupSettings,
    settingsKey: 'webdavBackup',
    remoteQueryKey: QUERY_KEYS.webdavRemoteFiles,
    inputField: 'endpoint',
    initialInput: 'https://dav.example.com/dav',
    nextInput: 'https://dav2.example.com/dav',
    validConfig: { endpoint: 'https://dav.example.com/dav' },
    errorMessage: '认证失败 401',
    jsonPath: '/MiHub/mihub-backup-2026-12-03.json',
    sqlitePath: '/MiHub/mihub-backup-2026-12-03.db.gz',
    standaloneSqlitePath: '/MiHub/mihub-backup-2026-12-03-04.db.gz',
    validationCases: [
      {
        overrides: { endpoint: 'ftp://invalid.example/dav' },
        expectedToastKey: 'settings.webdavInvalidEndpoint',
      },
    ],
    extraRemoteProps: {},
    testConnection: backupApi.testWebdavConnection,
    runBackup: backupApi.runWebdavBackup,
    runSqliteBackup: backupApi.runWebdavSqliteBackup,
    listBackups: backupApi.listWebdavBackups,
    downloadBackup: backupApi.downloadWebdavBackup,
    restoreBackup: backupApi.restoreWebdavBackup,
    deleteBackup: backupApi.deleteWebdavBackup,
  },
  {
    name: 'Cloudflare R2',
    providerLabel: 'Cloudflare R2',
    Component: R2BackupSettings,
    settingsKey: 'r2Backup',
    remoteQueryKey: QUERY_KEYS.r2RemoteFiles,
    inputField: 'accountId',
    initialInput: 'acct-1',
    nextInput: 'acct-2',
    validConfig: {
      accountId: '0123456789abcdef',
      bucket: 'mihub-backup',
      accessKeyId: 'ak',
      secretAccessKey: 'sk',
    },
    errorMessage: 'AccessDenied',
    jsonPath: 'MiHub/mihub-backup-2026-12-03.json',
    sqlitePath: 'MiHub/mihub-backup-2026-12-03.db.gz',
    standaloneSqlitePath: 'MiHub/mihub-backup-2026-12-03-04.db.gz',
    validationCases: [
      {
        overrides: { accountId: '', endpoint: '', bucket: '' },
        expectedToastKey: 'settings.r2MissingEndpointOrAccount',
      },
      {
        overrides: { accountId: 'abcdef123456', bucket: '' },
        expectedToastKey: 'settings.r2MissingBucket',
      },
    ],
    extraRemoteProps: { size: 2048, sqliteSize: 4096, lastModified: '2026-12-03T02:00:00.000Z' },
    testConnection: backupApi.testR2Connection,
    runBackup: backupApi.runR2Backup,
    runSqliteBackup: backupApi.runR2SqliteBackup,
    listBackups: backupApi.listR2Backups,
    downloadBackup: backupApi.downloadR2Backup,
    restoreBackup: backupApi.restoreR2Backup,
    deleteBackup: backupApi.deleteR2Backup,
  },
];

function mountProvider(provider, overrides = {}) {
  const settings = Object.freeze({
    cronSecret: 'cron-123',
    [provider.settingsKey]: Object.freeze({
      ...DEFAULT_SETTINGS[provider.settingsKey],
      enabled: true,
      ...overrides,
    }),
  });

  const mounted = mountWithPlugins(provider.Component, {
    pinia: false,
    queryClient: true,
    props: {
      settings,
      'onUpdate:settings': (next) => {
        mounted.wrapper.setProps({ settings: next });
      },
    },
    stubs: {
      Switch: SwitchStub,
      Select: true,
    },
  });

  return { ...mounted, initialSettings: settings };
}

function findButtonByText(wrapper, text) {
  const btn = wrapper.findAll('button').find((b) => b.text().trim() === text);
  if (!btn) {
    throw new Error(`Button "${text}" not found`);
  }
  return btn;
}

describe('Remote backup settings (WebDAV & Cloudflare R2)', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    Object.values(backupApi).forEach((fn) => fn.mockReset());
    setLocale('zh-CN');
    confirmAction.mockResolvedValue(true);
    setPanelBasePath(DEFAULT_PANEL_BASE_PATH);
  });

  afterEach(() => {
    vi.clearAllTimers();
    vi.useRealTimers();
    vi.unstubAllGlobals();
    setPanelBasePath(DEFAULT_PANEL_BASE_PATH);
  });

  describe.each(PROVIDERS)('$name', (provider) => {
    it('validates configuration before calling testConnection mutation', async () => {
      for (const testCase of provider.validationCases) {
        const { wrapper } = mountProvider(provider, testCase.overrides);
        await findButtonByText(wrapper, i18n.t('settings.remoteBackup.testConnection')).trigger('click');
        await flushPromises();

        expect(provider.testConnection).not.toHaveBeenCalled();
        expect(showToast).toHaveBeenCalledWith(i18n.t(testCase.expectedToastKey), 'error');
      }
    });

    it('runs connection test mutation on valid config and extracts error messages', async () => {
      provider.testConnection.mockRejectedValueOnce({ data: { error: provider.errorMessage } });
      const { wrapper } = mountProvider(provider, provider.validConfig);

      await findButtonByText(wrapper, i18n.t('settings.remoteBackup.testConnection')).trigger('click');
      await flushPromises();

      expect(provider.testConnection).toHaveBeenCalledTimes(1);
      expect(showToast).toHaveBeenCalledWith(expect.stringContaining(provider.errorMessage), 'error');
    });

    it('emits immutable update:settings without mutating frozen props on input & backup', async () => {
      provider.runBackup.mockResolvedValueOnce({
        success: true,
        timestamp: '2026-12-03T02:00:00.000Z',
        message: '已上传',
        file: provider.jsonPath,
      });
      provider.listBackups.mockResolvedValueOnce({ success: true, data: [] });

      const { wrapper, initialSettings } = mountProvider(provider, {
        [provider.inputField]: provider.initialInput,
        bucket: 'bkt-1',
      });
      await wrapper.find('input').setValue(provider.nextInput);
      await flushPromises();
      expect(initialSettings[provider.settingsKey][provider.inputField]).toBe(provider.initialInput);
      expect(wrapper.props('settings')[provider.settingsKey][provider.inputField]).toBe(provider.nextInput);

      await findButtonByText(wrapper, i18n.t('settings.remoteBackup.runBackup')).trigger('click');
      await flushPromises();

      expect(provider.runBackup).toHaveBeenCalledWith({
        scope: 'dataOnly',
        includeAgentState: false,
        includeSqliteBackup: false,
      });
      expect(wrapper.props('settings')[provider.settingsKey].lastBackupFile).toBe(provider.jsonPath);
      expect(wrapper.props('settings')[provider.settingsKey].lastBackupStatus).toBe('success');
    });

    it('collapses configuration fields when disabled and expands them when enabled', async () => {
      const { wrapper } = mountProvider(provider, { enabled: false });
      expect(wrapper.findAll('input')).toHaveLength(0);

      await wrapper
        .find(`button[aria-label="${i18n.t('settings.remoteBackup.enable', { provider: provider.providerLabel })}"]`)
        .trigger('click');
      await flushPromises();
      expect(wrapper.props('settings')[provider.settingsKey].enabled).toBe(true);
      expect(wrapper.findAll('input').length).toBeGreaterThan(0);
    });

    it('passes live unsaved scope toggles to runBackup and supports standalone SQLite upload', async () => {
      provider.runBackup.mockResolvedValueOnce({
        success: true,
        timestamp: '2026-12-03T03:00:00.000Z',
        message: '已上传',
        file: provider.jsonPath,
        sqliteFile: provider.sqlitePath,
      });
      provider.runSqliteBackup.mockResolvedValueOnce({
        success: true,
        timestamp: '2026-12-03T04:00:00.000Z',
        message: 'SQLite 已上传',
        file: provider.standaloneSqlitePath,
        kind: 'sqlite',
      });

      const { wrapper } = mountProvider(provider, { backupScope: 'dataOnly', includeAgentState: false });
      await wrapper.find(`button[aria-label="${i18n.t('settings.remoteBackup.includeSettings')}"]`).trigger('click');
      await wrapper.find(`button[aria-label="${i18n.t('settings.remoteBackup.includeAgentState')}"]`).trigger('click');
      await wrapper
        .find(`button[aria-label="${i18n.t('settings.remoteBackup.includeSqliteBackup')}"]`)
        .trigger('click');
      await flushPromises();

      await findButtonByText(wrapper, i18n.t('settings.remoteBackup.runBackup')).trigger('click');
      await flushPromises();
      expect(provider.runBackup).toHaveBeenCalledWith({
        scope: 'dataAndSettings',
        includeAgentState: true,
        includeSqliteBackup: true,
      });

      await findButtonByText(wrapper, i18n.t('settings.remoteBackup.backupSqliteNow')).trigger('click');
      await flushPromises();
      expect(provider.runSqliteBackup).toHaveBeenCalledTimes(1);
      expect(wrapper.props('settings')[provider.settingsKey].lastBackupFile).toBe(provider.standaloneSqlitePath);
    });

    it('loads, restores, downloads, and deletes remote JSON and SQLite backup files cleanly', async () => {
      const remoteList = [
        {
          name: 'mihub-backup-2026-12-03.json',
          path: provider.jsonPath,
          kind: 'json',
          ...(provider.extraRemoteProps.size ? { size: provider.extraRemoteProps.size } : {}),
        },
        {
          name: 'mihub-backup-2026-12-03.db.gz',
          path: provider.sqlitePath,
          kind: 'sqlite',
          ...(provider.extraRemoteProps.sqliteSize ? { size: provider.extraRemoteProps.sqliteSize } : {}),
        },
      ];
      provider.listBackups.mockResolvedValue({ success: true, data: remoteList });
      provider.deleteBackup.mockResolvedValue({ success: true });
      provider.restoreBackup.mockResolvedValueOnce({ success: true });
      provider.downloadBackup.mockResolvedValueOnce({
        blob: new Blob(['sqlite-gz']),
        filename: 'mihub-backup-2026-12-03.db.gz',
      });

      const createObjectURL = vi.fn(() => 'blob:remote-mock');
      const revokeObjectURL = vi.fn();
      const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {});
      vi.stubGlobal('URL', { createObjectURL, revokeObjectURL });

      try {
        const { wrapper, queryClient } = mountProvider(provider, {
          [provider.inputField]: provider.initialInput,
          bucket: 'bkt-1',
        });

        await findButtonByText(wrapper, i18n.t('settings.remoteBackup.loadRemote')).trigger('click');
        await vi.waitFor(() => {
          expect(wrapper.text()).toContain('mihub-backup-2026-12-03.json');
          expect(wrapper.text()).toContain('mihub-backup-2026-12-03.db.gz');
        });
        if (provider.extraRemoteProps.size) {
          expect(wrapper.text()).toContain('2.0 KB');
          expect(wrapper.text()).toContain('4.0 KB');
        }

        const restoreButtons = wrapper
          .findAll('button')
          .filter((b) => b.text().trim() === i18n.t('settings.remoteBackup.restore'));
        const downloadButtons = wrapper
          .findAll('button')
          .filter((b) => b.text().trim() === i18n.t('settings.remoteBackup.download'));
        expect(restoreButtons).toHaveLength(1);
        expect(downloadButtons).toHaveLength(2);

        await downloadButtons[1].trigger('click');
        await flushPromises();
        expect(provider.downloadBackup).toHaveBeenCalledWith(provider.sqlitePath);
        expect(clickSpy).toHaveBeenCalledTimes(1);

        await findButtonByText(wrapper, i18n.t('settings.remoteBackup.delete')).trigger('click');
        await flushPromises();
        expect(provider.deleteBackup).toHaveBeenCalledWith(provider.jsonPath);
        expect(wrapper.text()).not.toContain('mihub-backup-2026-12-03.json');
        expect(wrapper.text()).toContain('mihub-backup-2026-12-03.db.gz');

        queryClient.setQueryData(provider.remoteQueryKey, remoteList);
        queryClient.setQueryData(QUERY_KEYS.appData, { resources: [{ id: 'old' }] });
        await flushPromises();
        vi.useFakeTimers();
        await findButtonByText(wrapper, i18n.t('settings.remoteBackup.restore')).trigger('click');
        await flushPromises();
        expect(provider.restoreBackup).toHaveBeenCalledWith(provider.jsonPath);
        expect(queryClient.getQueryData(QUERY_KEYS.appData)).toBeUndefined();
        expect(queryClient.getQueryData(provider.remoteQueryKey)).toBeUndefined();
      } finally {
        clickSpy.mockRestore();
        vi.unstubAllGlobals();
      }
    });
  });

  it('centralizes JSON and DataURL download triggers cleanly', () => {
    const createObjectURL = vi.fn(() => 'blob:mock-url');
    const revokeObjectURL = vi.fn();
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {});
    vi.stubGlobal('URL', { createObjectURL, revokeObjectURL });

    try {
      downloadJsonFile({ ok: true }, 'test.json');
      expect(createObjectURL).toHaveBeenCalledTimes(1);
      expect(clickSpy).toHaveBeenCalledTimes(1);
      expect(revokeObjectURL).toHaveBeenCalledWith('blob:mock-url');

      downloadDataUrlFile('data:image/png;base64,AA==', 'qr.png');
      expect(clickSpy).toHaveBeenCalledTimes(2);
    } finally {
      clickSpy.mockRestore();
      vi.unstubAllGlobals();
    }
  });

  it('navigates via location.replace when R2 restore changes panelBasePath and reloads when unchanged', async () => {
    vi.useFakeTimers();
    const replaceMock = vi.fn();
    const reloadMock = vi.fn();
    vi.stubGlobal('location', {
      pathname: '/panel/settings',
      search: '?tab=backup',
      hash: '',
      replace: replaceMock,
      reload: reloadMock,
    });

    const r2Provider = PROVIDERS[1];
    backupApi.listR2Backups.mockResolvedValue({
      success: true,
      data: [{ name: 'backup.json', path: r2Provider.jsonPath, kind: 'json' }],
    });
    backupApi.restoreR2Backup
      .mockResolvedValueOnce({ success: true, panelBasePath: '/m-restored' })
      .mockResolvedValueOnce({ success: true, panelBasePath: '/panel' });

    const { wrapper } = mountProvider(r2Provider, r2Provider.validConfig);
    await findButtonByText(wrapper, i18n.t('settings.remoteBackup.loadRemote')).trigger('click');
    await flushPromises();

    await findButtonByText(wrapper, i18n.t('settings.remoteBackup.restore')).trigger('click');
    await flushPromises();
    await vi.advanceTimersByTimeAsync(800);
    expect(replaceMock).toHaveBeenCalledWith('/m-restored/settings?tab=backup');
    expect(reloadMock).not.toHaveBeenCalled();

    await findButtonByText(wrapper, i18n.t('settings.remoteBackup.restore')).trigger('click');
    await flushPromises();
    await vi.advanceTimersByTimeAsync(800);
    expect(reloadMock).toHaveBeenCalledTimes(1);
  });
});

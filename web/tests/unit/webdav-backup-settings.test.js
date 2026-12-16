import { beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query';
import { createI18n, i18n, setLocale } from '@/i18n/index.js';
import WebdavBackupSettings from '@/components/settings/sections/WebdavBackupSettings.vue';
import { DEFAULT_SETTINGS } from '@/constants/default-settings.js';
import { QUERY_KEYS } from '@/lib/query-client.js';
import { downloadDataUrlFile, downloadJsonFile } from '@/utils/import-file.js';

const showToast = vi.fn();
const confirmAction = vi.fn();
const testWebdavConnection = vi.fn();
const runWebdavBackup = vi.fn();
const runWebdavSqliteBackup = vi.fn();
const listWebdavBackups = vi.fn();
const downloadWebdavBackup = vi.fn();
const restoreWebdavBackup = vi.fn();
const deleteWebdavBackup = vi.fn();

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({ showToast }),
}));

vi.mock('@/composables/useConfirm.js', () => ({
  confirmAction: (...args) => confirmAction(...args),
}));

vi.mock('@/lib/api.js', () => ({
  testWebdavConnection: (...args) => testWebdavConnection(...args),
  runWebdavBackup: (...args) => runWebdavBackup(...args),
  runWebdavSqliteBackup: (...args) => runWebdavSqliteBackup(...args),
  listWebdavBackups: (...args) => listWebdavBackups(...args),
  downloadWebdavBackup: (...args) => downloadWebdavBackup(...args),
  restoreWebdavBackup: (...args) => restoreWebdavBackup(...args),
  deleteWebdavBackup: (...args) => deleteWebdavBackup(...args),
}));

function mountWebdav(webdavOverrides = {}) {
  const queryClient = new QueryClient({
    defaultOptions: {
      queries: { retry: false },
      mutations: { retry: false },
    },
  });
  const settings = Object.freeze({
    cronSecret: 'cron-123',
    webdavBackup: Object.freeze({
      ...DEFAULT_SETTINGS.webdavBackup,
      enabled: true,
      ...webdavOverrides,
    }),
  });

  const wrapper = mount(WebdavBackupSettings, {
    props: {
      settings,
      'onUpdate:settings': (next) => {
        wrapper.setProps({ settings: next });
      },
    },
    global: {
      plugins: [createI18n({ initialLocale: 'zh-CN' }), [VueQueryPlugin, { queryClient }]],
      stubs: {
        Switch: {
          props: ['modelValue', 'disabled'],
          emits: ['update:modelValue'],
          template:
            '<button type="button" class="switch-stub" :disabled="disabled" @click="!disabled && $emit(\'update:modelValue\', !modelValue)" />',
        },
        Select: true,
      },
    },
  });

  return { wrapper, queryClient, initialSettings: settings };
}

function findButtonByText(wrapper, text) {
  const btn = wrapper.findAll('button').find((b) => b.text().trim() === text);
  if (!btn) {
    throw new Error(`Button "${text}" not found`);
  }
  return btn;
}

describe('WebdavBackupSettings governance & TanStack Query integration', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    listWebdavBackups.mockReset();
    runWebdavSqliteBackup.mockReset();
    downloadWebdavBackup.mockReset();
    deleteWebdavBackup.mockReset();
    setLocale('zh-CN');
    confirmAction.mockResolvedValue(true);
  });

  it('validates endpoint with HttpUrlStringSchema before calling testConnection mutation', async () => {
    const { wrapper } = mountWebdav({ endpoint: 'ftp://invalid.example/dav' });

    await findButtonByText(wrapper, i18n.t('settings.remoteBackup.testConnection')).trigger('click');
    await flushPromises();

    expect(testWebdavConnection).not.toHaveBeenCalled();
    expect(showToast).toHaveBeenCalledWith(i18n.t('settings.webdavInvalidEndpoint'), 'error');
  });

  it('runs WebDAV connection test mutation on valid endpoint and extracts error messages', async () => {
    testWebdavConnection.mockRejectedValueOnce({ data: { error: '认证失败 401' } });
    const { wrapper } = mountWebdav({ endpoint: 'https://dav.example.com/dav' });

    await findButtonByText(wrapper, i18n.t('settings.remoteBackup.testConnection')).trigger('click');
    await flushPromises();

    expect(testWebdavConnection).toHaveBeenCalledTimes(1);
    expect(showToast).toHaveBeenCalledWith(expect.stringContaining('认证失败 401'), 'error');
  });

  it('emits immutable update:settings without mutating frozen props on input & backup', async () => {
    runWebdavBackup.mockResolvedValueOnce({
      success: true,
      timestamp: '2026-11-26T00:00:00.000Z',
      message: '已备份',
      file: '/MiHub/backup.json',
    });
    listWebdavBackups.mockResolvedValueOnce({ success: true, data: [] });

    const { wrapper, initialSettings } = mountWebdav({ endpoint: 'https://dav.example.com/dav' });
    await wrapper.find('input').setValue('https://dav2.example.com/dav');
    await flushPromises();
    expect(initialSettings.webdavBackup.endpoint).toBe('https://dav.example.com/dav');
    expect(wrapper.props('settings').webdavBackup.endpoint).toBe('https://dav2.example.com/dav');

    await findButtonByText(wrapper, i18n.t('settings.remoteBackup.runBackup')).trigger('click');
    await flushPromises();

    expect(runWebdavBackup).toHaveBeenCalledWith({
      scope: 'dataOnly',
      includeAgentState: false,
      includeSqliteBackup: false,
    });
    expect(wrapper.props('settings').webdavBackup.lastBackupFile).toBe('/MiHub/backup.json');
    expect(wrapper.props('settings').webdavBackup.lastBackupStatus).toBe('success');
  });

  it('collapses configuration fields when disabled and expands them when enabled', async () => {
    const { wrapper } = mountWebdav({ enabled: false });
    expect(wrapper.findAll('input')).toHaveLength(0);

    await wrapper.find(`button[aria-label="${i18n.t('settings.remoteBackup.enable', { provider: 'WebDAV' })}"]`).trigger('click');
    await flushPromises();
    expect(wrapper.props('settings').webdavBackup.enabled).toBe(true);
    expect(wrapper.findAll('input').length).toBeGreaterThan(0);
  });

  it('toggles all 3 scope switches, passes live unsaved toggles to runWebdavBackup, and supports standalone SQLite upload', async () => {
    runWebdavBackup.mockResolvedValueOnce({
      success: true,
      timestamp: '2026-12-03T03:00:00.000Z',
      message: '已上传',
      file: '/MiHub/mihub-backup-2026-12-03.json',
      sqliteFile: '/MiHub/mihub-backup-2026-12-03.db.gz',
    });
    runWebdavSqliteBackup.mockResolvedValueOnce({
      success: true,
      timestamp: '2026-12-03T04:00:00.000Z',
      message: 'SQLite 已上传',
      file: '/MiHub/mihub-backup-2026-12-03-04.db.gz',
      kind: 'sqlite',
    });

    const { wrapper } = mountWebdav({ backupScope: 'dataOnly', includeAgentState: false });
    const includeSettingsSwitch = wrapper.find(`button[aria-label="${i18n.t('settings.remoteBackup.includeSettings')}"]`);
    const includeAgentSwitch = wrapper.find(`button[aria-label="${i18n.t('settings.remoteBackup.includeAgentState')}"]`);
    const includeSqliteSwitch = wrapper.find(`button[aria-label="${i18n.t('settings.remoteBackup.includeSqliteBackup')}"]`);

    await includeSettingsSwitch.trigger('click');
    await includeAgentSwitch.trigger('click');
    await includeSqliteSwitch.trigger('click');
    await flushPromises();

    await findButtonByText(wrapper, i18n.t('settings.remoteBackup.runBackup')).trigger('click');
    await flushPromises();
    expect(runWebdavBackup).toHaveBeenCalledWith({
      scope: 'dataAndSettings',
      includeAgentState: true,
      includeSqliteBackup: true,
    });

    await findButtonByText(wrapper, i18n.t('settings.remoteBackup.backupSqliteNow')).trigger('click');
    await flushPromises();
    expect(runWebdavSqliteBackup).toHaveBeenCalledTimes(1);
    expect(wrapper.props('settings').webdavBackup.lastBackupFile).toBe('/MiHub/mihub-backup-2026-12-03-04.db.gz');
  });

  it('loads, restores, downloads, and deletes remote JSON and SQLite WebDAV backup files cleanly', async () => {
    const remoteList = [
      {
        name: 'mihub-backup-2026-12-03.json',
        path: '/MiHub/mihub-backup-2026-12-03.json',
        kind: 'json',
      },
      {
        name: 'mihub-backup-2026-12-03.db.gz',
        path: '/MiHub/mihub-backup-2026-12-03.db.gz',
        kind: 'sqlite',
      },
    ];
    listWebdavBackups.mockResolvedValue({ success: true, data: remoteList });
    deleteWebdavBackup.mockResolvedValue({ success: true });
    restoreWebdavBackup.mockResolvedValueOnce({ success: true });
    downloadWebdavBackup.mockResolvedValueOnce({
      blob: new Blob(['sqlite-gz']),
      filename: 'mihub-backup-2026-12-03.db.gz',
    });

    const createObjectURL = vi.fn(() => 'blob:wd-mock');
    const revokeObjectURL = vi.fn();
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {});
    vi.stubGlobal('URL', { createObjectURL, revokeObjectURL });

    try {
      const { wrapper, queryClient } = mountWebdav({ endpoint: 'https://dav.example.com/dav' });

      await findButtonByText(wrapper, i18n.t('settings.remoteBackup.loadRemote')).trigger('click');
      await vi.waitFor(() => {
        expect(wrapper.text()).toContain('mihub-backup-2026-12-03.json');
        expect(wrapper.text()).toContain('mihub-backup-2026-12-03.db.gz');
      });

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
      expect(downloadWebdavBackup).toHaveBeenCalledWith('/MiHub/mihub-backup-2026-12-03.db.gz');
      expect(clickSpy).toHaveBeenCalledTimes(1);

      await findButtonByText(wrapper, i18n.t('settings.remoteBackup.delete')).trigger('click');
      await flushPromises();
      expect(deleteWebdavBackup).toHaveBeenCalledWith('/MiHub/mihub-backup-2026-12-03.json');
      expect(wrapper.text()).not.toContain('mihub-backup-2026-12-03.json');
      expect(wrapper.text()).toContain('mihub-backup-2026-12-03.db.gz');

      queryClient.setQueryData(QUERY_KEYS.webdavRemoteFiles, remoteList);
      queryClient.setQueryData(QUERY_KEYS.appData, { resources: [{ id: 'old' }] });
      await flushPromises();
      await findButtonByText(wrapper, i18n.t('settings.remoteBackup.restore')).trigger('click');
      await flushPromises();
      expect(restoreWebdavBackup).toHaveBeenCalledWith('/MiHub/mihub-backup-2026-12-03.json');
      expect(queryClient.getQueryData(QUERY_KEYS.appData)).toBeUndefined();
      expect(queryClient.getQueryData(QUERY_KEYS.webdavRemoteFiles)).toBeUndefined();
    } finally {
      clickSpy.mockRestore();
      vi.unstubAllGlobals();
    }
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
});

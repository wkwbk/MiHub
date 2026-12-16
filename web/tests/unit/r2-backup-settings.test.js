import { beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query';
import { createI18n, i18n, setLocale } from '@/i18n/index.js';
import R2BackupSettings from '@/components/settings/sections/R2BackupSettings.vue';
import { DEFAULT_SETTINGS } from '@/constants/default-settings.js';
import { QUERY_KEYS } from '@/lib/query-client.js';

const showToast = vi.fn();
const confirmAction = vi.fn();
const testR2Connection = vi.fn();
const runR2Backup = vi.fn();
const runR2SqliteBackup = vi.fn();
const listR2Backups = vi.fn();
const downloadR2Backup = vi.fn();
const restoreR2Backup = vi.fn();
const deleteR2Backup = vi.fn();

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({ showToast }),
}));

vi.mock('@/composables/useConfirm.js', () => ({
  confirmAction: (...args) => confirmAction(...args),
}));

vi.mock('@/lib/api.js', () => ({
  testR2Connection: (...args) => testR2Connection(...args),
  runR2Backup: (...args) => runR2Backup(...args),
  runR2SqliteBackup: (...args) => runR2SqliteBackup(...args),
  listR2Backups: (...args) => listR2Backups(...args),
  downloadR2Backup: (...args) => downloadR2Backup(...args),
  restoreR2Backup: (...args) => restoreR2Backup(...args),
  deleteR2Backup: (...args) => deleteR2Backup(...args),
}));

function mountR2(r2Overrides = {}) {
  const queryClient = new QueryClient({
    defaultOptions: {
      queries: { retry: false },
      mutations: { retry: false },
    },
  });
  const settings = Object.freeze({
    cronSecret: 'cron-123',
    r2Backup: Object.freeze({
      ...DEFAULT_SETTINGS.r2Backup,
      enabled: true,
      ...r2Overrides,
    }),
  });

  const wrapper = mount(R2BackupSettings, {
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

describe('R2BackupSettings governance & TanStack Query integration', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    listR2Backups.mockReset();
    runR2SqliteBackup.mockReset();
    downloadR2Backup.mockReset();
    setLocale('zh-CN');
    confirmAction.mockResolvedValue(true);
  });

  it('validates Account ID / endpoint and bucket before calling testR2Connection', async () => {
    const { wrapper } = mountR2({ accountId: '', endpoint: '', bucket: '' });

    await findButtonByText(wrapper, i18n.t('settings.remoteBackup.testConnection')).trigger('click');
    await flushPromises();
    expect(testR2Connection).not.toHaveBeenCalled();
    expect(showToast).toHaveBeenCalledWith(i18n.t('settings.r2MissingEndpointOrAccount'), 'error');

    const { wrapper: wrapperNoBucket } = mountR2({ accountId: 'abcdef123456', bucket: '' });
    await findButtonByText(wrapperNoBucket, i18n.t('settings.remoteBackup.testConnection')).trigger('click');
    await flushPromises();
    expect(testR2Connection).not.toHaveBeenCalled();
    expect(showToast).toHaveBeenCalledWith(i18n.t('settings.r2MissingBucket'), 'error');
  });

  it('runs R2 connection test mutation on valid config and extracts error messages', async () => {
    testR2Connection.mockRejectedValueOnce({ data: { error: 'AccessDenied' } });
    const { wrapper } = mountR2({
      accountId: '0123456789abcdef',
      bucket: 'mihub-backup',
      accessKeyId: 'ak',
      secretAccessKey: 'sk',
    });

    await findButtonByText(wrapper, i18n.t('settings.remoteBackup.testConnection')).trigger('click');
    await flushPromises();

    expect(testR2Connection).toHaveBeenCalledTimes(1);
    expect(showToast).toHaveBeenCalledWith(expect.stringContaining('AccessDenied'), 'error');
  });

  it('emits immutable update:settings without mutating frozen props on input & backup', async () => {
    runR2Backup.mockResolvedValueOnce({
      success: true,
      timestamp: '2026-12-03T02:00:00.000Z',
      message: '已上传到 R2',
      file: 'MiHub/mihub-backup-2026-12-03.json',
    });

    const { wrapper, initialSettings } = mountR2({ accountId: 'acct-1', bucket: 'bkt-1' });
    await wrapper.find('input').setValue('acct-2');
    await flushPromises();
    expect(initialSettings.r2Backup.accountId).toBe('acct-1');
    expect(wrapper.props('settings').r2Backup.accountId).toBe('acct-2');

    await findButtonByText(wrapper, i18n.t('settings.remoteBackup.runBackup')).trigger('click');
    await flushPromises();

    expect(runR2Backup).toHaveBeenCalledWith({
      scope: 'dataOnly',
      includeAgentState: false,
      includeSqliteBackup: false,
    });
    expect(wrapper.props('settings').r2Backup.lastBackupFile).toBe('MiHub/mihub-backup-2026-12-03.json');
    expect(wrapper.props('settings').r2Backup.lastBackupStatus).toBe('success');
  });

  it('collapses configuration fields when disabled and expands them when enabled', async () => {
    const { wrapper } = mountR2({ enabled: false });
    expect(wrapper.findAll('input')).toHaveLength(0);

    await wrapper.find(`button[aria-label="${i18n.t('settings.remoteBackup.enable', { provider: 'Cloudflare R2' })}"]`).trigger('click');
    await flushPromises();
    expect(wrapper.props('settings').r2Backup.enabled).toBe(true);
    expect(wrapper.findAll('input').length).toBeGreaterThan(0);
  });

  it('passes unsaved includeSettings, includeAgentState, and includeSqliteBackup toggles and supports standalone SQLite upload', async () => {
    runR2Backup.mockResolvedValueOnce({
      success: true,
      timestamp: '2026-12-03T03:00:00.000Z',
      message: '已上传',
      file: 'MiHub/mihub-backup-2026-12-03.json',
      sqliteFile: 'MiHub/mihub-backup-2026-12-03.db.gz',
    });
    runR2SqliteBackup.mockResolvedValueOnce({
      success: true,
      timestamp: '2026-12-03T04:00:00.000Z',
      message: 'SQLite 已上传',
      file: 'MiHub/mihub-backup-2026-12-03-04.db.gz',
      kind: 'sqlite',
    });

    const { wrapper } = mountR2({ backupScope: 'dataOnly' });
    const includeSettingsSwitch = wrapper.find(`button[aria-label="${i18n.t('settings.remoteBackup.includeSettings')}"]`);
    const includeAgentSwitch = wrapper.find(`button[aria-label="${i18n.t('settings.remoteBackup.includeAgentState')}"]`);
    const includeSqliteSwitch = wrapper.find(`button[aria-label="${i18n.t('settings.remoteBackup.includeSqliteBackup')}"]`);

    await includeSettingsSwitch.trigger('click');
    await includeAgentSwitch.trigger('click');
    await includeSqliteSwitch.trigger('click');
    await flushPromises();

    await findButtonByText(wrapper, i18n.t('settings.remoteBackup.runBackup')).trigger('click');
    await flushPromises();
    expect(runR2Backup).toHaveBeenCalledWith({
      scope: 'dataAndSettings',
      includeAgentState: true,
      includeSqliteBackup: true,
    });

    await findButtonByText(wrapper, i18n.t('settings.remoteBackup.backupSqliteNow')).trigger('click');
    await flushPromises();
    expect(runR2SqliteBackup).toHaveBeenCalledTimes(1);
    expect(wrapper.props('settings').r2Backup.lastBackupFile).toBe('MiHub/mihub-backup-2026-12-03-04.db.gz');
  });

  it('loads, restores, downloads, and deletes remote JSON and SQLite R2 backup files cleanly', async () => {
    const remoteList = [
      {
        name: 'mihub-backup-2026-12-03.json',
        path: 'MiHub/mihub-backup-2026-12-03.json',
        kind: 'json',
        size: 2048,
        lastModified: '2026-12-03T02:00:00.000Z',
      },
      {
        name: 'mihub-backup-2026-12-03.db.gz',
        path: 'MiHub/mihub-backup-2026-12-03.db.gz',
        kind: 'sqlite',
        size: 4096,
        lastModified: '2026-12-03T02:05:00.000Z',
      },
    ];
    listR2Backups.mockResolvedValue({ success: true, data: remoteList });
    deleteR2Backup.mockResolvedValue({ success: true });
    restoreR2Backup.mockResolvedValueOnce({ success: true });
    downloadR2Backup.mockResolvedValueOnce({
      blob: new Blob(['sqlite-gz']),
      filename: 'mihub-backup-2026-12-03.db.gz',
    });

    const createObjectURL = vi.fn(() => 'blob:r2-mock');
    const revokeObjectURL = vi.fn();
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {});
    vi.stubGlobal('URL', { createObjectURL, revokeObjectURL });

    try {
      const { wrapper, queryClient } = mountR2({ accountId: 'acct-1', bucket: 'bkt-1' });

      await findButtonByText(wrapper, i18n.t('settings.remoteBackup.loadRemote')).trigger('click');
      await vi.waitFor(() => {
        expect(wrapper.text()).toContain('mihub-backup-2026-12-03.json');
        expect(wrapper.text()).toContain('mihub-backup-2026-12-03.db.gz');
      });
      expect(wrapper.text()).toContain('2.0 KB');
      expect(wrapper.text()).toContain('4.0 KB');
      // Only JSON file has Restore button; SQLite file has Download + Delete only.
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
      expect(downloadR2Backup).toHaveBeenCalledWith('MiHub/mihub-backup-2026-12-03.db.gz');
      expect(clickSpy).toHaveBeenCalledTimes(1);

      await findButtonByText(wrapper, i18n.t('settings.remoteBackup.delete')).trigger('click');
      await flushPromises();
      expect(deleteR2Backup).toHaveBeenCalledWith('MiHub/mihub-backup-2026-12-03.json');
      expect(wrapper.text()).not.toContain('mihub-backup-2026-12-03.json');
      expect(wrapper.text()).toContain('mihub-backup-2026-12-03.db.gz');

      queryClient.setQueryData(QUERY_KEYS.r2RemoteFiles, remoteList);
      queryClient.setQueryData(QUERY_KEYS.appData, { resources: [{ id: 'old' }] });
      await flushPromises();
      await findButtonByText(wrapper, i18n.t('settings.remoteBackup.restore')).trigger('click');
      await flushPromises();
      expect(restoreR2Backup).toHaveBeenCalledWith('MiHub/mihub-backup-2026-12-03.json');
      expect(queryClient.getQueryData(QUERY_KEYS.appData)).toBeUndefined();
      expect(queryClient.getQueryData(QUERY_KEYS.r2RemoteFiles)).toBeUndefined();
    } finally {
      clickSpy.mockRestore();
      vi.unstubAllGlobals();
    }
  });
});

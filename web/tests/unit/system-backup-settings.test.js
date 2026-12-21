import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises } from '@vue/test-utils';
import SystemSettings from '@/components/settings/sections/SystemSettings.vue';
import { useBackupLogic } from '@/composables/useBackupLogic.js';
import { DEFAULT_SETTINGS } from '@/constants/default-settings.js';
import { setLocale } from '@/i18n/index.js';
import { DEFAULT_PANEL_BASE_PATH, setPanelBasePath } from '@/utils/panel-path.js';
import { mountWithPlugins } from '../helpers/mount.js';
import { TeleportStub } from '../helpers/stubs.js';

const {
  mockRequest,
  mockDownloadJsonFile,
  mockDownloadBlobFile,
  mockDownloadLocalSqliteBackup,
  mockRestoreLocalBackup,
  mockPickAndReadJsonFile,
  mockShowToast,
} = vi.hoisted(() => ({
  mockRequest: vi.fn(),
  mockDownloadJsonFile: vi.fn(),
  mockDownloadBlobFile: vi.fn(),
  mockDownloadLocalSqliteBackup: vi.fn(),
  mockRestoreLocalBackup: vi.fn(),
  mockPickAndReadJsonFile: vi.fn(),
  mockShowToast: vi.fn(),
}));

vi.mock('@/lib/http.js', () => ({
  request: (...args) => mockRequest(...args),
}));

vi.mock('@/lib/api/backup.js', async (importOriginal) => {
  const actual = await importOriginal();
  return {
    ...actual,
    restoreLocalBackup: (...args) => mockRestoreLocalBackup(...args),
    downloadLocalSqliteBackup: (...args) => mockDownloadLocalSqliteBackup(...args),
  };
});

vi.mock('@/utils/import-file.js', async (importOriginal) => {
  const actual = await importOriginal();
  return {
    ...actual,
    pickAndReadJsonFile: (...args) => mockPickAndReadJsonFile(...args),
    downloadJsonFile: (...args) => mockDownloadJsonFile(...args),
    downloadBlobFile: (...args) => mockDownloadBlobFile(...args),
  };
});

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({ showToast: mockShowToast }),
}));

describe('SystemSettings backup restore and migration UX', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    setLocale('zh-CN');
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
    setPanelBasePath(DEFAULT_PANEL_BASE_PATH);
    document.body.innerHTML = '';
  });

  it('auto-detects encrypted backup on import and keeps modal open with inline error on wrong password', async () => {
    const encryptedEnvelope = {
      encrypted: true,
      format: 'mihub-backup-v3',
      kdf: 'argon2id',
      cipher: 'aes-256-gcm',
      salt: 'AAAA',
      nonce: 'BBBB',
      ciphertext: 'CCCC',
    };
    mockPickAndReadJsonFile.mockResolvedValueOnce({
      file: { name: 'mihub-backup-encrypted-test.json' },
      data: encryptedEnvelope,
    });
    mockRestoreLocalBackup.mockRejectedValueOnce(new Error('备份密码错误或文件已损坏'));

    const { wrapper } = mountWithPlugins(SystemSettings, {
      props: {
        settings: { ...DEFAULT_SETTINGS, storageType: 'sqlite' },
        exportBackup: vi.fn(),
        handleReset: vi.fn(),
      },
      stubs: { Teleport: TeleportStub },
    });
    await flushPromises();

    await wrapper.get('[data-testid="import-panel-backup-btn"]').trigger('click');
    await flushPromises();

    expect(wrapper.find('[data-testid="backup-import-dialog"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="backup-import-password"]').exists()).toBe(true);

    await wrapper.get('[data-testid="backup-import-password"]').setValue('wrong-pw');
    await wrapper.get('[data-testid="backup-import-confirm-btn"]').trigger('click');
    await flushPromises();

    expect(mockRestoreLocalBackup).toHaveBeenCalledWith(encryptedEnvelope, {
      scope: 'full',
      password: 'wrong-pw',
    });
    expect(wrapper.find('[data-testid="backup-import-dialog"]').exists()).toBe(true);
    expect(wrapper.get('[data-testid="backup-import-error"]').text()).toContain('备份密码错误或文件已损坏');
  });

  it('exports Agent Hub state backup from SystemSettings Backup & Restore card', async () => {
    const stateSnapshot = { workers: { w1: { name: 'node-1' } }, inbounds: {} };
    mockRequest.mockImplementation(async (url) =>
      url === '/api/agent/state/export' ? stateSnapshot : { success: false },
    );

    const { wrapper } = mountWithPlugins(SystemSettings, {
      props: {
        settings: { storageType: 'sqlite', externalApi: { enabled: false, tokens: [] } },
        exportBackup: vi.fn(),
        handleReset: vi.fn(),
      },
      stubs: { Teleport: TeleportStub },
    });

    await wrapper.get('[data-testid="export-agent-state-btn"]').trigger('click');
    await flushPromises();

    expect(mockRequest).toHaveBeenCalledWith('/api/agent/state/export');
    expect(mockDownloadJsonFile).toHaveBeenCalledWith(
      stateSnapshot,
      expect.stringMatching(/^master-state-\d{8}-\d{6}\.json$/),
    );
    expect(mockShowToast).toHaveBeenCalledWith('已导出 Master Agent 状态备份文件', 'success');
  });

  it('supports encrypted/plaintext full backup dialog and SQLite hot backup download', async () => {
    const exportBackup = vi.fn().mockResolvedValue(true);
    mockDownloadLocalSqliteBackup.mockResolvedValueOnce({
      blob: new Blob(['sqlite-gz']),
      filename: 'mihub-backup-2026-12-03.db.gz',
    });

    const { wrapper } = mountWithPlugins(SystemSettings, {
      props: {
        settings: { storageType: 'sqlite', externalApi: { enabled: false, tokens: [] } },
        exportBackup,
        handleReset: vi.fn(),
      },
      stubs: { Teleport: TeleportStub },
    });

    expect(wrapper.find('[data-testid="local-export-include-settings"]').exists()).toBe(false);

    await wrapper.get('[data-testid="export-panel-backup-btn"]').trigger('click');
    await flushPromises();
    await wrapper.get('[data-testid="backup-export-password"]').setValue('MyStrongPass!9');
    await wrapper.get('[data-testid="backup-export-password-confirm"]').setValue('MyStrongPass!9');
    await wrapper.get('[data-testid="backup-export-confirm-btn"]').trigger('click');
    await flushPromises();

    expect(exportBackup).toHaveBeenLastCalledWith({
      scope: 'full',
      encrypted: true,
      password: 'MyStrongPass!9',
      includeAccessLogs: false,
    });

    await wrapper.get('[data-testid="export-panel-backup-btn"]').trigger('click');
    await flushPromises();
    await wrapper.get('[data-testid="backup-export-format-plaintext"]').trigger('click');
    await flushPromises();
    expect(wrapper.get('[data-testid="backup-export-plaintext-warning"]').text()).toContain(
      '明文备份包含所有管理员凭据',
    );
    await wrapper.get('[data-testid="backup-export-confirm-btn"]').trigger('click');
    await flushPromises();

    expect(exportBackup).toHaveBeenLastCalledWith({ scope: 'full', encrypted: false, includeAccessLogs: false });

    await wrapper.get('[data-testid="download-sqlite-backup-btn"]').trigger('click');
    await flushPromises();
    expect(mockDownloadLocalSqliteBackup).toHaveBeenCalledTimes(1);
    expect(mockDownloadBlobFile).toHaveBeenCalledWith(expect.any(Blob), 'mihub-backup-2026-12-03.db.gz');
    expect(mockShowToast).toHaveBeenCalledWith('已开始下载 SQLite 全库热备份', 'success');
  });

  it('redirects via location.replace after local backup restore when panelBasePath changes', async () => {
    vi.useFakeTimers();
    const replaceMock = vi.fn();
    const reloadMock = vi.fn();
    vi.stubGlobal('location', {
      pathname: '/panel/settings',
      search: '',
      hash: '',
      replace: replaceMock,
      reload: reloadMock,
    });
    setPanelBasePath('/panel');
    mockRestoreLocalBackup.mockResolvedValueOnce({ success: true, panelBasePath: '/m-restored' });

    const { restoreBackupPayload } = useBackupLogic();
    await restoreBackupPayload({ version: 3, type: 'mihub-backup', data: {} }, { scope: 'full' });
    await vi.advanceTimersByTimeAsync(800);

    expect(replaceMock).toHaveBeenCalledWith('/m-restored/settings');
    expect(reloadMock).not.toHaveBeenCalled();
  });
});

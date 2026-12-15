import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { createI18n } from '@/i18n/index.js';
import NotificationChannelsCard from '@/components/settings/sections/ServiceSettings/NotificationChannelsCard.vue';
import AgentDnsProvidersCard from '@/components/settings/sections/ServiceSettings/AgentDnsProvidersCard.vue';
import SystemSettings from '@/components/settings/sections/SystemSettings.vue';
import { DEFAULT_SETTINGS } from '@/constants/default-settings.js';

const {
  mockRequest,
  mockApiPost,
  mockShowToast,
  mockDownloadJsonFile,
  mockDownloadBlobFile,
  mockDownloadLocalSqliteBackup,
} = vi.hoisted(() => ({
  mockRequest: vi.fn(),
  mockApiPost: vi.fn(),
  mockShowToast: vi.fn(),
  mockDownloadJsonFile: vi.fn(),
  mockDownloadBlobFile: vi.fn(),
  mockDownloadLocalSqliteBackup: vi.fn(),
}));

vi.mock('@/lib/api.js', async (importOriginal) => {
  const actual = await importOriginal();
  return {
    ...actual,
    downloadLocalSqliteBackup: (...args) => mockDownloadLocalSqliteBackup(...args),
  };
});

vi.mock('@/lib/http.js', () => {
  class APIError extends Error {
    constructor(message, status = 500, data = null) {
      super(message);
      this.name = 'APIError';
      this.status = status;
      this.data = data;
    }
  }

  return {
    APIError,
    request: (...args) => mockRequest(...args),
    api: {
      post: (...args) => mockApiPost(...args),
    },
  };
});

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({
    showToast: mockShowToast,
  }),
}));

vi.mock('@/utils/import-file.js', async (importOriginal) => {
  const actual = await importOriginal();
  return {
    ...actual,
    downloadJsonFile: (...args) => mockDownloadJsonFile(...args),
    downloadBlobFile: (...args) => mockDownloadBlobFile(...args),
  };
});

const mountedWrappers = [];

function mountWithPlugins(Component, props = {}) {
  const pinia = createPinia();
  setActivePinia(pinia);
  const wrapper = mount(Component, {
    props,
    global: {
      plugins: [pinia, createI18n({ initialLocale: 'zh-CN' })],
      stubs: {
        Teleport: true,
      },
    },
  });
  mountedWrappers.push(wrapper);
  return wrapper;
}

describe('Agent Hub settings migration into Settings', () => {
  beforeEach(() => {
    mockRequest.mockReset();
    mockApiPost.mockReset();
    mockShowToast.mockReset();
    mockDownloadJsonFile.mockReset();
  });

  afterEach(() => {
    while (mountedWrappers.length > 0) {
      mountedWrappers.pop()?.unmount();
    }
    document.body.innerHTML = '';
  });

  it('configures Agent alert routing and triggers channel test via unified NotificationChannelsCard', async () => {
    mockApiPost.mockResolvedValue({ success: true, message: '测试成功，消息已发送。' });

    const initialSettings = {
      notifications: {
        ...structuredClone(DEFAULT_SETTINGS.notifications),
        telegram: {
          enabled: true,
          botToken: '123:abc',
          chatId: '10001',
          hasBotToken: true,
        },
        agentAlerts: {
          enabled: false,
          telegramChatIdOverride: '',
          events: {
            workerOffline: true,
            coreError: true,
            certExpiring: true,
            quotaWarning: true,
            maxIpAlert: true,
          },
        },
      },
    };

    const wrapper = mountWithPlugins(NotificationChannelsCard, {
      settings: initialSettings,
      'onUpdate:settings': (next) => wrapper.setProps({ settings: next }),
    });
    await flushPromises();

    // Switch to Agent alerts tab
    await wrapper.get('[data-testid="notify-events-tab-agent"]').trigger('mousedown', { button: 0, ctrlKey: false });
    await flushPromises();

    await wrapper.get('[data-testid="notify-agent-enable-switch"]').trigger('click');
    await flushPromises();
    expect(wrapper.props('settings').notifications.agentAlerts.enabled).toBe(true);

    await wrapper.get('#agent-alert-chat-override').setValue('-100123456');
    await flushPromises();
    expect(wrapper.props('settings').notifications.agentAlerts.telegramChatIdOverride).toBe('-100123456');

    await wrapper.get('[data-testid="notify-test-agent-chat-btn"]').trigger('click');
    await flushPromises();

    expect(mockApiPost).toHaveBeenCalledWith('/api/test-notification', {
      channel: 'telegram',
      botToken: '123:abc',
      chatId: '-100123456',
    });
    expect(wrapper.text()).toContain('测试成功，消息已发送。');
  });

  it('lists multi-provider credentials and opens DnsProvidersModal via AgentDnsProvidersCard', async () => {
    let providerList = [
      {
        id: 'ali-1',
        name: 'Aliyun Prod',
        type: 'aliyun',
        hasToken: true,
        isDefault: true,
        accessKeyHint: 'LTAI••88',
        tokenHint: 'sec••99',
      },
      {
        id: 'dp-1',
        name: 'DNSPod Backup',
        type: 'dnspod',
        hasToken: true,
        isDefault: false,
        tokenHint: '123••45',
      },
    ];
    mockRequest.mockImplementation(async (url, init) => {
      if (url === '/api/agent/dns-providers' && !init) {
        return { success: true, providers: providerList };
      }
      if (url === '/api/agent/dns-providers' && init?.method === 'POST') {
        const created = {
          id: 'cf-1',
          name: 'Cloudflare Edge',
          type: 'cloudflare',
          hasToken: true,
          isDefault: false,
          tokenHint: 'tok••xy',
        };
        providerList = [...providerList, created];
        return { success: true, provider: created };
      }
      return { success: true };
    });

    const wrapper = mountWithPlugins(AgentDnsProvidersCard, {
      highlightedFocusId: 'setting-agent-dns',
    });
    await flushPromises();

    expect(mockRequest).toHaveBeenCalledWith('/api/agent/dns-providers');
    expect(wrapper.find('#setting-agent-dns').classes()).toContain('ring-1');
    expect(wrapper.text()).toContain('Aliyun Prod');
    expect(wrapper.text()).toContain('LTAI••88 · sec••99');
    expect(wrapper.text()).toContain('DNSPod Backup');
    expect(wrapper.find('[data-testid="agent-dns-manage-btn"]').text()).toContain('DNS 凭据 (2)');

    await wrapper.get('[data-testid="agent-dns-manage-btn"]').trigger('click');
    await flushPromises();

    expect(wrapper.get('[data-testid="dns-providers-list"]').text()).toContain('Aliyun Prod');
    await wrapper.get('[data-testid="dns-provider-add-btn"]').trigger('click');
    await flushPromises();

    await wrapper.get('[data-testid="dns-provider-name-input"]').setValue('Cloudflare Edge');
    await wrapper.get('[data-testid="dns-provider-token-input"]').setValue('cf-token-xyz');
    await wrapper.get('[data-testid="dns-provider-submit-btn"]').trigger('click');
    await flushPromises();

    expect(mockRequest).toHaveBeenCalledWith('/api/agent/dns-providers', {
      method: 'POST',
      body: JSON.stringify({
        name: 'Cloudflare Edge',
        type: 'cloudflare',
        isDefault: false,
        apiToken: 'cf-token-xyz',
      }),
    });
    expect(mockShowToast).toHaveBeenCalledWith('已添加 DNS 凭据「Cloudflare Edge」', 'success');
    expect(wrapper.find('[data-testid="agent-dns-manage-btn"]').text()).toContain('DNS 凭据 (3)');
  });

  it('exports Agent Hub state backup from SystemSettings Backup & Restore card', async () => {
    const stateSnapshot = { workers: { w1: { name: 'node-1' } }, inbounds: {} };
    mockRequest.mockImplementation(async (url) => {
      if (url === '/api/agent/state/export') return stateSnapshot;
      return { success: false };
    });

    const wrapper = mountWithPlugins(SystemSettings, {
      settings: {
        storageType: 'sqlite',
        externalApi: { enabled: false, tokens: [] },
      },
      exportBackup: vi.fn(),
      importBackup: vi.fn(),
      handleReset: vi.fn(),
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

  it('supports encrypted/plaintext full backup dialog and SQLite hot backup download in SystemSettings', async () => {
    const exportBackup = vi.fn().mockResolvedValue(true);
    mockDownloadLocalSqliteBackup.mockResolvedValueOnce({
      blob: new Blob(['sqlite-gz']),
      filename: 'mihub-backup-2026-12-03.db.gz',
    });

    const wrapper = mountWithPlugins(SystemSettings, {
      settings: {
        storageType: 'sqlite',
        externalApi: { enabled: false, tokens: [] },
      },
      exportBackup,
      importBackup: vi.fn(),
      handleReset: vi.fn(),
    });

    expect(wrapper.find('[data-testid="local-export-include-settings"]').exists()).toBe(false);

    await wrapper.get('[data-testid="export-panel-backup-btn"]').trigger('click');
    await flushPromises();
    expect(wrapper.find('[data-testid="backup-export-dialog"]').exists()).toBe(true);

    // Defaults to encrypted format with password + confirmation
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

    // Switching to plaintext reveals Bitwarden security warning
    await wrapper.get('[data-testid="export-panel-backup-btn"]').trigger('click');
    await flushPromises();
    await wrapper.get('[data-testid="backup-export-format-plaintext"]').trigger('click');
    await flushPromises();
    expect(wrapper.get('[data-testid="backup-export-plaintext-warning"]').text()).toContain('明文备份包含所有管理员凭据');
    await wrapper.get('[data-testid="backup-export-confirm-btn"]').trigger('click');
    await flushPromises();

    expect(exportBackup).toHaveBeenLastCalledWith({
      scope: 'full',
      encrypted: false,
      includeAccessLogs: false,
    });

    await wrapper.get('[data-testid="download-sqlite-backup-btn"]').trigger('click');
    await flushPromises();
    expect(mockDownloadLocalSqliteBackup).toHaveBeenCalledTimes(1);
    expect(mockDownloadBlobFile).toHaveBeenCalledWith(expect.any(Blob), 'mihub-backup-2026-12-03.db.gz');
    expect(mockShowToast).toHaveBeenCalledWith('已开始下载 SQLite 全库热备份', 'success');
  });

  it('keeps AgentHubView top bar compact with domain/certs as a standalone tab & core manager inside Master popover', async () => {
    const { readFile } = await import('node:fs/promises');
    const source = await readFile('src/views/AgentHubView.vue', 'utf8');

    expect(source).not.toContain('NotifySettingsModal');
    expect(source).not.toContain('exportMasterState');
    expect(source).not.toContain('告警通知设置');
    expect(source).not.toContain('DiagnosticsModal');
    expect(source).not.toContain("t('agents.hub.diagnostics')");
    expect(source).not.toContain('MoreActionsMenu');
    expect(source).toContain("id: 'domains'");
    expect(source).toContain("t('agents.hub.domainCerts')");
    expect(source).toContain('<TooltipContent side="bottom"');
    expect(source).toContain('<TooltipContent align="end" side="bottom"');

    const popoverBlock = source.match(/<PopoverContent[\s\S]*?<\/PopoverContent>/)?.[0] || '';
    const zhI18n = createI18n({ initialLocale: 'zh-CN' });
    expect(popoverBlock).toContain('data-testid="agent-hub-core-manager-btn"');
    expect(popoverBlock).toContain("t('agents.hub.coreManager')");
    expect(zhI18n.t('agents.hub.domainCerts')).toBe('域名与证书');
    expect(zhI18n.t('agents.hub.coreManager')).toBe('探测内核管理');
  });
});

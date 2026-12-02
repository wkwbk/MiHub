import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { createI18n } from '@/i18n/index.js';
import AgentNotifyCard from '@/components/settings/sections/ServiceSettings/AgentNotifyCard.vue';
import AgentCloudflareCard from '@/components/settings/sections/ServiceSettings/AgentCloudflareCard.vue';
import SystemSettings from '@/components/settings/sections/SystemSettings.vue';

const { mockRequest, mockShowToast, mockDownloadJsonFile } = vi.hoisted(() => ({
  mockRequest: vi.fn(),
  mockShowToast: vi.fn(),
  mockDownloadJsonFile: vi.fn(),
}));

vi.mock('@/lib/http.js', () => ({
  request: (...args) => mockRequest(...args),
}));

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
    mockShowToast.mockReset();
    mockDownloadJsonFile.mockReset();
  });

  afterEach(() => {
    while (mountedWrappers.length > 0) {
      mountedWrappers.pop()?.unmount();
    }
    document.body.innerHTML = '';
  });

  it('loads, saves, and tests Agent notify config via AgentNotifyCard', async () => {
    mockRequest.mockImplementation(async (url, init) => {
      if (url === '/api/agent/notify/config' && !init) {
        return {
          success: true,
          config: {
            enabled: true,
            telegramChatId: '-100123',
            webhookUrl: 'https://hooks.example.com/alert',
            hasTelegramToken: true,
            hasWebhookSecret: false,
            events: {
              workerOffline: true,
              coreError: false,
              certExpiring: true,
              quotaWarning: true,
              maxIpAlert: false,
            },
          },
        };
      }
      if (url === '/api/agent/notify/config' && init?.method === 'POST') {
        return {
          success: true,
          config: {
            enabled: true,
            telegramChatId: '-100123',
            webhookUrl: 'https://hooks.example.com/alert',
            hasTelegramToken: true,
            hasWebhookSecret: false,
          },
        };
      }
      if (url === '/api/agent/notify/test') {
        return { success: true, message: '测试消息已发出' };
      }
      return { success: true };
    });

    const wrapper = mountWithPlugins(AgentNotifyCard);
    await flushPromises();

    expect(mockRequest).toHaveBeenCalledWith('/api/agent/notify/config');
    expect(wrapper.get('#agent-notify-tg-chat').element.value).toBe('-100123');

    await wrapper.get('[data-testid="agent-notify-save-btn"]').trigger('click');
    await flushPromises();

    expect(mockRequest).toHaveBeenCalledWith(
      '/api/agent/notify/config',
      expect.objectContaining({
        method: 'POST',
      }),
    );
    expect(mockShowToast).toHaveBeenCalledWith('告警通知配置已保存', 'success');

    await wrapper.get('[data-testid="agent-notify-test-btn"]').trigger('click');
    await flushPromises();

    expect(mockRequest).toHaveBeenCalledWith('/api/agent/notify/test', { method: 'POST' });
    expect(mockShowToast).toHaveBeenCalledWith('测试消息已发出', 'success');
  });

  it('loads, saves, and clears Cloudflare API token via AgentCloudflareCard', async () => {
    mockRequest.mockImplementation(async (url, init) => {
      if (url === '/api/agent/cloudflare/config' && !init) {
        return { success: true, hasToken: false };
      }
      if (url === '/api/agent/cloudflare/config' && init?.method === 'POST') {
        const body = JSON.parse(init.body);
        return { success: true, hasToken: !body.clear };
      }
      return { success: true };
    });

    const wrapper = mountWithPlugins(AgentCloudflareCard, {
      highlightedFocusId: 'setting-agent-cloudflare',
    });
    await flushPromises();

    expect(mockRequest).toHaveBeenCalledWith('/api/agent/cloudflare/config');
    expect(wrapper.find('#setting-agent-cloudflare').classes()).toContain('ring-1');

    const input = wrapper.get('input[type="password"]');
    await input.setValue('cf-token-xyz');
    await wrapper.get('[data-testid="agent-cloudflare-save-btn"]').trigger('click');
    await flushPromises();

    expect(mockRequest).toHaveBeenCalledWith('/api/agent/cloudflare/config', {
      method: 'POST',
      body: JSON.stringify({ token: 'cf-token-xyz' }),
    });
    expect(mockShowToast).toHaveBeenCalledWith('Cloudflare API Token 校验成功并已安全保存至 Master Agent', 'success');

    await wrapper.get('[data-testid="agent-cloudflare-clear-btn"]').trigger('click');
    await flushPromises();

    expect(mockRequest).toHaveBeenCalledWith('/api/agent/cloudflare/config', {
      method: 'POST',
      body: JSON.stringify({ clear: true }),
    });
    expect(mockShowToast).toHaveBeenCalledWith('已清除 Master Agent 本地保存的 Cloudflare Token', 'success');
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
    expect(mockDownloadJsonFile).toHaveBeenCalledWith(stateSnapshot, expect.stringMatching(/^master-state-\d{8}-\d{6}\.json$/));
    expect(mockShowToast).toHaveBeenCalledWith('已导出 Master Agent 状态备份文件', 'success');
  });

  it('keeps AgentHubView top bar compact with domain/certs & diagnostics tucked into dropdown', async () => {
    const { readFile } = await import('node:fs/promises');
    const source = await readFile('src/views/AgentHubView.vue', 'utf8');

    expect(source).not.toContain('NotifySettingsModal');
    expect(source).not.toContain('exportMasterState');
    expect(source).not.toContain('告警通知设置');

    const dropdownBlock = source.match(/<DropdownMenuContent[\s\S]*?<\/DropdownMenuContent>/)?.[0] || '';
    expect(dropdownBlock).toContain('域名与证书');
    expect(dropdownBlock).toContain('高级诊断');
  });
});

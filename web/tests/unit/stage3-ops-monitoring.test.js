import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { createI18n } from '@/i18n/index.js';
import { getDashboardHealthItems } from '@/utils/dashboard-health.js';
import DiagnosticsModal from '@/components/agents/modals/DiagnosticsModal.vue';
import RealityScannerModal from '@/components/agents/modals/RealityScannerModal.vue';
import UserListTab from '@/components/agents/UserListTab.vue';
import TelegramBotCard from '@/components/settings/sections/ServiceSettings/TelegramBotCard.vue';

const { requestMock, showToastMock } = vi.hoisted(() => ({
  requestMock: vi.fn(),
  showToastMock: vi.fn(),
}));

vi.mock('@/lib/http.js', () => ({
  request: (...args) => requestMock(...args),
}));

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({ showToast: showToastMock }),
}));

const PassThroughStub = {
  template: '<div><slot /></div>',
};

const SwitchStub = {
  props: ['modelValue', 'disabled'],
  emits: ['update:modelValue'],
  template:
    '<input type="checkbox" :checked="Boolean(modelValue)" :disabled="disabled" @change="$emit(\'update:modelValue\', $event.target.checked)" />',
};

const MoreActionsMenuStub = {
  template: '<div><slot name="menu" :close="() => {}" /></div>',
};

describe('Stage 3 Ops Monitoring & User Control Suite', () => {
  beforeEach(() => {
    requestMock.mockReset();
    showToastMock.mockReset();
    document.body.innerHTML = '';
  });

  afterEach(() => {
    vi.clearAllMocks();
  });

  it('surfaces Agent Hub health items for offline workers, core errors, expiring certs, and backup errors', () => {
    const items = getDashboardHealthItems({
      subscriptions: [{ id: 's1', enabled: true, nodeCount: 2 }],
      profiles: [{ id: 'p1', enabled: true }],
      settings: { myToken: 'tok-123' },
      workers: [
        { id: 'w-off', name: 'Node-Offline', online: false },
        { id: 'w-err', name: 'Node-Err', online: true, lastError: 'xray start failed' },
      ],
      managedCerts: [
        { domain: 'expiring.example.com', daysLeft: 5 },
        { domain: 'healthy.example.com', daysLeft: 60 },
      ],
      backupFailedTargets: ['WebDAV'],
    });

    const ids = items.map((i) => i.id);
    expect(ids).toContain('agent-offline-workers');
    expect(ids).toContain('agent-core-errors');
    expect(ids).toContain('agent-expiring-certs');
    expect(ids).toContain('backup-errors');
  });

  it('DiagnosticsModal maps loaded agent node shareLinks to real agent node IDs when probing', async () => {
    requestMock.mockResolvedValue({
      success: true,
      probeCore: 'sing-box',
      results: [{ id: 'agent:ib-1:c-1', url: 'vless://uuid@1.2.3.4:443#n1', ok: true, latencyMs: 42 }],
    });

    const i18n = createI18n({ initialLocale: 'zh-CN' });
    const wrapper = mount(DiagnosticsModal, {
      attachTo: document.body,
      props: {
        show: true,
        inbounds: [
          {
            id: 'ib-1',
            workerId: 'wk-1',
            tag: 'vless-443',
            protocol: 'vless',
            port: 443,
            listen: '0.0.0.0',
            enable: true,
            clients: [
              {
                id: 'c-1',
                email: 'alice',
                enable: true,
                expiryTime: 0,
                totalGB: 0,
                up: 0,
                down: 0,
                subSync: true,
                shareLink: 'vless://uuid@1.2.3.4:443#n1',
              },
            ],
            streamSettings: { network: 'tcp', security: 'none' },
          },
          {
            id: 'ib-wg',
            workerId: 'wk-1',
            tag: 'wg-51820',
            protocol: 'wireguard',
            port: 51820,
            listen: '0.0.0.0',
            enabled: true,
            clients: [],
            shareLink: 'wireguard://priv@1.2.3.4:51820#wg1',
            streamSettings: { network: 'udp', security: 'none' },
          },
        ],
      },
      global: {
        plugins: [i18n],
        stubs: {
          Dialog: PassThroughStub,
          DialogContent: PassThroughStub,
          DialogHeader: PassThroughStub,
          DialogTitle: PassThroughStub,
          DialogFooter: PassThroughStub,
          Teleport: true,
        },
      },
    });
    await flushPromises();

    const loadBtn = wrapper.findAll('button').find((b) => b.text().includes('载入'));
    expect(loadBtn).toBeTruthy();
    await loadBtn.trigger('click');
    await flushPromises();

    const probeBtn = wrapper.findAll('button').find((b) => b.text().includes('开始探测'));
    expect(probeBtn).toBeTruthy();
    await probeBtn.trigger('click');
    await flushPromises();

    expect(requestMock).toHaveBeenCalledTimes(1);
    const [, opts] = requestMock.mock.calls[0];
    const body = JSON.parse(opts.body);
    expect(body.targets).toEqual([
      { id: 'agent:ib-1:c-1', url: 'vless://uuid@1.2.3.4:443#n1' },
      { id: 'agent:ib-wg', url: 'wireguard://priv@1.2.3.4:51820#wg1' },
    ]);
    wrapper.unmount();
  });

  it('RealityScannerModal forwards workerId and displays execution source badge', async () => {
    requestMock.mockResolvedValue({
      success: true,
      executedOn: 'worker',
      results: [{ target: 'www.apple.com', feasible: true, latencyMs: 12, certChainBytes: 4200, certValid: true }],
      filteredCloudflare: 0,
    });

    const wrapper = mount(RealityScannerModal, {
      attachTo: document.body,
      props: {
        show: true,
        workerId: 'wk-tokyo',
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          Dialog: PassThroughStub,
          DialogContent: PassThroughStub,
          DialogHeader: PassThroughStub,
          DialogTitle: PassThroughStub,
          DialogFooter: PassThroughStub,
          Teleport: true,
        },
      },
    });
    await flushPromises();

    expect(requestMock).toHaveBeenCalledWith('/api/agent/xray/reality-scan', expect.any(Object));
    const payload = JSON.parse(requestMock.mock.calls[0][1].body);
    expect(payload.workerId).toBe('wk-tokyo');
    expect(wrapper.get('[data-testid="reality-scan-executed-on"]').text()).toContain('Worker');
    wrapper.unmount();
  });

  it('UserListTab displays online IPs badge and invokes kickAgentUser', async () => {
    requestMock.mockResolvedValue({ success: true, kickedWorkers: 1 });

    const wrapper = mount(UserListTab, {
      attachTo: document.body,
      props: {
        workers: [{ id: 'wk-1', name: 'Tokyo', publicHost: '198.51.100.1', online: true }],
        inbounds: [],
        users: [
          {
            id: 'usr-1',
            email: 'alice@example.com',
            enable: true,
            expiryTime: 0,
            totalGB: 0,
            up: 1024,
            down: 2048,
            subSync: true,
            online: true,
            onlineWorkers: ['Tokyo'],
            onlineIps: ['198.51.100.1', '203.0.113.2'],
            maxOnlineIps: 2,
            maxIpAction: 'disable',
            inboundIds: [],
            links: [],
            createdAt: '2026-01-01T00:00:00Z',
          },
        ],
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          Switch: SwitchStub,
          MoreActionsMenu: MoreActionsMenuStub,
          Dialog: PassThroughStub,
          DialogContent: PassThroughStub,
          DialogHeader: PassThroughStub,
          DialogTitle: PassThroughStub,
          DialogFooter: PassThroughStub,
          Teleport: true,
        },
      },
    });
    await flushPromises();

    const ipBadge = wrapper.get('[data-testid="user-online-ips-badge"]');
    expect(ipBadge.text()).toContain('2 IP');
    expect(ipBadge.attributes('title')).toContain('198.51.100.1, 203.0.113.2');

    await wrapper.get('[data-testid="user-kick-btn"]').trigger('click');
    await flushPromises();

    expect(requestMock).toHaveBeenCalledWith(
      '/api/agent/users/usr-1/kick',
      expect.objectContaining({ method: 'POST' }),
    );
    wrapper.unmount();
  });

  it('TelegramBotCard toggles pollingMode switch cleanly', async () => {
    const wrapper = mount(TelegramBotCard, {
      attachTo: document.body,
      props: {
        settings: {
          telegramPushConfig: {
            enabled: true,
            useSharedBot: true,
            pollingMode: false,
            allowedUserIds: [],
          },
        },
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          Switch: SwitchStub,
        },
      },
    });
    await flushPromises();

    const sw = wrapper.get('[data-testid="telegram-polling-mode-switch"]');
    await sw.setValue(true);
    await flushPromises();

    const emitted = wrapper.emitted('update:settings');
    expect(emitted).toBeTruthy();
    expect(emitted[0][0].telegramPushConfig.pollingMode).toBe(true);
    wrapper.unmount();
  });
});

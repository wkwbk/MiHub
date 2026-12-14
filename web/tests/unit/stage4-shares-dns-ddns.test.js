import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { VueQueryPlugin } from '@tanstack/vue-query';
import { createI18n, setLocale } from '@/i18n/index.js';
import { appQueryClient, createAppQueryClient } from '@/lib/query-client.js';
import LogModal from '@/components/modals/LogModal.vue';
import ProfileSharesModal from '@/components/modals/ProfileSharesModal.vue';
import DnsProvidersModal from '@/components/agents/modals/DnsProvidersModal.vue';
import DnsRecordModal from '@/components/agents/modals/DnsRecordModal.vue';
import HostTelemetryBar from '@/components/agents/HostTelemetryBar.vue';
import { Select } from '@/components/ui/select/index.js';

const { requestMock, apiGetMock, apiPostMock, apiPatchMock, apiDelMock, showToastMock } = vi.hoisted(() => ({
  requestMock: vi.fn(),
  apiGetMock: vi.fn(),
  apiPostMock: vi.fn(),
  apiPatchMock: vi.fn(),
  apiDelMock: vi.fn(),
  showToastMock: vi.fn(),
}));

vi.mock('@/lib/http.js', () => ({
  request: (...args) => requestMock(...args),
  api: {
    get: (...args) => apiGetMock(...args),
    post: (...args) => apiPostMock(...args),
    patch: (...args) => apiPatchMock(...args),
    del: (...args) => apiDelMock(...args),
  },
  APIError: class APIError extends Error {
    constructor(message, status = 500, data = null) {
      super(message);
      this.status = status;
      this.data = data;
    }
  },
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

describe('Stage 4 Shares, Multi-DNS Providers, and Worker DDNS Suite', () => {
  beforeEach(() => {
    setLocale('zh-CN');
    appQueryClient.clear();
    requestMock.mockReset();
    apiGetMock.mockReset();
    apiPostMock.mockReset();
    apiPatchMock.mockReset();
    apiDelMock.mockReset();
    showToastMock.mockReset();
    document.body.innerHTML = '';
    Object.defineProperty(navigator, 'clipboard', {
      value: { writeText: vi.fn().mockResolvedValue(undefined) },
      configurable: true,
    });
  });

  afterEach(() => {
    setActivePinia(undefined);
    vi.clearAllMocks();
  });

  it('LogModal filters access logs by shareId via logs-share-filter and renders share badges', async () => {
    apiGetMock.mockResolvedValue({
      data: [
        {
          id: 'l-main',
          profileId: 'p1',
          profileName: 'VIP',
          timestamp: Date.now(),
          status: 'success',
          clientIp: '1.1.1.1',
          userAgent: 'Clash',
        },
        {
          id: 'l-sh1',
          profileId: 'p1',
          profileName: 'VIP',
          shareId: 'shr_1',
          shareRemark: 'Alice-Phone',
          timestamp: Date.now() - 1000,
          status: 'success',
          clientIp: '2.2.2.2',
          userAgent: 'Shadowrocket',
        },
      ],
    });

    const wrapper = mount(LogModal, {
      attachTo: document.body,
      props: { show: false },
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
    await wrapper.setProps({ show: true });
    await flushPromises();

    expect(wrapper.findAll('[data-testid="log-share-badge"]').length).toBe(1);
    const select = wrapper
      .findAllComponents(Select)
      .find((s) => s.find('[data-testid="logs-share-filter"]').exists());
    await select.vm.$emit('update:modelValue', 'shr_1');
    await flushPromises();

    expect(wrapper.findAll('li').length).toBe(1);
    expect(wrapper.text()).toContain('Alice-Phone');

    await select.vm.$emit('update:modelValue', '__main__');
    await flushPromises();
    expect(wrapper.findAll('[data-testid="log-share-badge"]').length).toBe(0);
    wrapper.unmount();
  });

  it('ProfileSharesModal supports IP list/kick, clean expired, batch disable, and Sink shortlink creation', async () => {
    const pinia = createPinia();
    setActivePinia(pinia);
    const queryClient = createAppQueryClient();

    apiGetMock.mockImplementation(async (url) => {
      if (url.includes('/ips')) {
        return {
          success: true,
          data: [{ shareId: 'shr_1', ipKey: '198.51.100.8', firstSeenAt: 1000, lastSeenAt: 2000, hitCount: 3 }],
        };
      }
      return {
        success: true,
        data: [
          {
            id: 'shr_1',
            profileId: 'prof-1',
            token: 'sh_one',
            remark: 'Friend',
            displayName: '',
            enabled: true,
            burnAfterRead: false,
            maxUses: 10,
            usedCount: 1,
            graceSeconds: 60,
            expireMode: 'never',
            expireDurationSec: 0,
            expiresAt: null,
            firstUsedAt: null,
            passcode: '',
            lockedTarget: '',
            hideTrafficInfo: false,
            clientPolicy: 'inherit',
            allowedClients: [],
            maxUniqueIps: 2,
            ipWindowHours: 24,
            failAction: 'disguise',
            lastUsedAt: null,
            lastUsedIp: '',
            lastUsedUa: '',
            createdAt: 1000,
            updatedAt: 1000,
            activeIpCount: 1,
            status: 'active',
          },
        ],
      };
    });
    apiPostMock.mockImplementation(async (url) => {
      if (url === '/api/shortlink/create') {
        return { success: true, shortUrl: 'https://s.example.com/abc', slug: 'abc' };
      }
      return { success: true, count: 1, affectedIds: ['shr_1'] };
    });

    const wrapper = mount(ProfileSharesModal, {
      attachTo: document.body,
      props: {
        show: true,
        profile: { id: 'prof-1', name: '主力订阅', linkId: 'main' },
        profileToken: 'sub',
      },
      global: {
        plugins: [pinia, [VueQueryPlugin, { queryClient }], createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          Dialog: PassThroughStub,
          DialogContent: PassThroughStub,
          DialogHeader: PassThroughStub,
          DialogTitle: PassThroughStub,
          Switch: SwitchStub,
          Teleport: true,
        },
      },
    });
    await flushPromises();

    // Expand IPs panel and kick IP
    await wrapper.get('[data-testid="share-ips-toggle-btn"]').trigger('click');
    await flushPromises();
    expect(wrapper.get('[data-testid="share-ips-panel"]').text()).toContain('198.51.100.8');

    await wrapper.get('[data-testid="share-ip-kick-btn"]').trigger('click');
    await flushPromises();
    expect(apiPostMock).toHaveBeenCalledWith('/api/profiles/prof-1/shares/shr_1/ips/kick', {
      ipKey: '198.51.100.8',
    });

    // Generate Sink shortlink
    await wrapper.get('[data-testid="share-shortlink-btn"]').trigger('click');
    await flushPromises();
    expect(apiPostMock).toHaveBeenCalledWith(
      '/api/shortlink/create',
      expect.objectContaining({ profileId: 'prof-1', shareId: 'shr_1', saveToProfile: false }),
      expect.any(Object),
    );
    expect(wrapper.text()).toContain('https://s.example.com/abc');

    // Clean expired + batch disable
    await wrapper.get('[data-testid="shares-clean-expired-btn"]').trigger('click');
    await flushPromises();
    expect(apiPostMock).toHaveBeenCalledWith('/api/profiles/prof-1/shares/batch', { action: 'clean_expired' });

    const cb = wrapper.get('[role="checkbox"]');
    await cb.trigger('click');
    await flushPromises();
    await wrapper.get('[data-testid="shares-batch-disable-btn"]').trigger('click');
    await flushPromises();
    expect(apiPostMock).toHaveBeenCalledWith('/api/profiles/prof-1/shares/batch', {
      action: 'disable',
      ids: ['shr_1'],
    });
    wrapper.unmount();
  });

  it('DnsProvidersModal submits Aliyun AccessKey credentials and renders provider type badge', async () => {
    requestMock.mockResolvedValue({
      success: true,
      provider: { id: 'ali-1', name: 'AliDNS', type: 'aliyun', isDefault: false, hasToken: true },
    });

    const wrapper = mount(DnsProvidersModal, {
      attachTo: document.body,
      props: {
        show: true,
        providers: [
          { id: 'cf-1', name: 'Main CF', type: 'cloudflare', isDefault: true, hasToken: true, tokenHint: 'tok••12' },
          { id: 'dp-1', name: 'DNSPod', type: 'dnspod', isDefault: false, hasToken: true, tokenHint: 'dp••99' },
        ],
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          Dialog: PassThroughStub,
          DialogContent: PassThroughStub,
          DialogHeader: PassThroughStub,
          DialogTitle: PassThroughStub,
          DialogFooter: PassThroughStub,
          Switch: SwitchStub,
          Teleport: true,
        },
      },
    });
    await flushPromises();

    const badges = wrapper.findAll('[data-testid="dns-provider-type-badge"]').map((n) => n.text());
    expect(badges[0]).toContain('Cloudflare');
    expect(badges[1]).toContain('DNSPod');

    await wrapper.get('[data-testid="dns-provider-add-btn"]').trigger('click');
    await flushPromises();
    const typeSelect = wrapper
      .findAllComponents(Select)
      .find((s) => s.find('[data-testid="dns-provider-type-select"]').exists());
    await typeSelect.vm.$emit('update:modelValue', 'aliyun');
    await flushPromises();
    await wrapper.get('[data-testid="dns-provider-name-input"]').setValue('AliDNS');
    await wrapper.get('[data-testid="dns-provider-ak-id-input"]').setValue('LTAI5tTest');
    await wrapper.get('[data-testid="dns-provider-ak-secret-input"]').setValue('SecretVal123');
    await wrapper.get('[data-testid="dns-provider-submit-btn"]').trigger('click');
    await flushPromises();

    expect(requestMock).toHaveBeenCalledWith(
      '/api/agent/dns-providers',
      expect.objectContaining({
        method: 'POST',
        body: JSON.stringify({
          name: 'AliDNS',
          type: 'aliyun',
          isDefault: false,
          accessKeyId: 'LTAI5tTest',
          accessKeySecret: 'SecretVal123',
        }),
      }),
    );
    wrapper.unmount();
  });

  it('DnsRecordModal forwards enableDdns and HostTelemetryBar triggers manual DDNS sync', async () => {
    requestMock.mockResolvedValue({ success: true, action: 'updated', workerUpdated: true });

    const modalWrapper = mount(DnsRecordModal, {
      attachTo: document.body,
      props: {
        show: true,
        mode: 'quick-bind',
        zone: { id: 'z1', name: 'example.com', status: 'active' },
        workers: [{ id: 'wk-1', name: 'Home', publicHost: '198.51.100.9', online: true }],
        initialWorkerId: 'wk-1',
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          Dialog: PassThroughStub,
          DialogContent: PassThroughStub,
          DialogHeader: PassThroughStub,
          DialogTitle: PassThroughStub,
          DialogFooter: PassThroughStub,
          Switch: SwitchStub,
          Teleport: true,
        },
      },
    });
    await flushPromises();

    await modalWrapper.get('input[type="text"]').setValue('home');
    await modalWrapper.get('[data-testid="dns-enable-ddns-switch"]').setValue(true);
    await flushPromises();

    const saveBtn = modalWrapper.findAll('button').find((b) => b.text().includes('绑定') || b.text().includes('保存') || b.text().includes('更新'));
    expect(saveBtn).toBeTruthy();
    await saveBtn.trigger('click');
    await flushPromises();

    expect(requestMock).toHaveBeenCalledWith(
      '/api/agent/cloudflare/zones/z1/dns/upsert',
      expect.objectContaining({ method: 'POST' }),
    );
    const upsertBody = JSON.parse(requestMock.mock.calls[0][1].body);
    expect(upsertBody.enableDdns).toBe(true);
    modalWrapper.unmount();

    requestMock.mockReset();
    requestMock.mockResolvedValue({
      success: true,
      ddns: { enabled: true, recordName: 'home.example.com', lastSyncedIp: '203.0.113.77' },
    });

    const barWrapper = mount(HostTelemetryBar, {
      attachTo: document.body,
      props: {
        commandBusy: false,
        hideIp: false,
        worker: {
          id: 'wk-1',
          name: 'Home',
          publicHost: '198.51.100.9',
          os: 'linux',
          arch: 'amd64',
          version: '1.0.0',
          xrayInstalled: true,
          xrayRunning: true,
          dryRun: false,
          configVersion: 1,
          appliedVersion: 1,
          inboundsCount: 1,
          online: true,
          lastSeen: new Date().toISOString(),
          ddns: {
            enabled: true,
            recordName: 'home.example.com',
            lastSyncedIp: '198.51.100.9',
          },
        },
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
      },
    });
    await flushPromises();

    const badge = barWrapper.get('[data-testid="worker-ddns-badge"]');
    expect(badge.text()).toContain('home.example.com');
    await barWrapper.get('[data-testid="worker-ddns-sync-btn"]').trigger('click');
    await flushPromises();

    expect(requestMock).toHaveBeenCalledWith(
      '/api/agent/workers/wk-1/ddns/sync',
      expect.objectContaining({ method: 'POST' }),
    );
    expect(barWrapper.emitted('ddns-synced')).toBeTruthy();
    barWrapper.unmount();
  });
});

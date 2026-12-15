import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { VueQueryPlugin } from '@tanstack/vue-query';
import { createI18n, setLocale } from '@/i18n/index.js';
import { createAppQueryClient } from '@/lib/query-client.js';
import SelfHostedSourceSelector from '@/components/modals/ProfileModal/SelfHostedSourceSelector.vue';
import ProfileSharesModal from '@/components/modals/ProfileSharesModal.vue';
import ProfileCard from '@/components/profiles/ProfileCard.vue';
import InboundListTab from '@/components/agents/InboundListTab.vue';
import OwnerIdentityCard from '@/components/settings/sections/OwnerIdentityCard.vue';
import { getDashboardHealthItems } from '@/utils/dashboard-health.js';

const { apiGetMock, apiPostMock, apiPatchMock, apiDelMock, showToastMock } = vi.hoisted(() => ({
  apiGetMock: vi.fn(),
  apiPostMock: vi.fn(),
  apiPatchMock: vi.fn(),
  apiDelMock: vi.fn(),
  showToastMock: vi.fn(),
}));

vi.mock('@/lib/http.js', () => ({
  api: {
    get: apiGetMock,
    post: apiPostMock,
    patch: apiPatchMock,
    del: apiDelMock,
    delete: apiDelMock,
    put: vi.fn(),
  },
  request: vi.fn(),
  APIError: class APIError extends Error {
    constructor(message, status = 500) {
      super(message);
      this.status = status;
    }
  },
}));

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({
    showToast: showToastMock,
  }),
}));

describe('Phase 4 Dual-Mode Progressive Frontend UI', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    setLocale('zh-CN');
  });

  afterEach(() => {
    vi.useRealTimers();
    document.body.innerHTML = '';
  });

  it('SelfHostedSourceSelector toggles modes, advanced tagMatchMode, and renders live match preview', async () => {
    vi.useFakeTimers();
    apiPostMock.mockResolvedValue({
      success: true,
      data: {
        matchedWorkers: [
          { id: 'wk-1', name: 'Tokyo-1', online: true, inboundCount: 1 },
          { id: 'wk-2', name: 'SG-Offline', online: false, inboundCount: 1, skippedByOffline: true },
        ],
        matchedInbounds: [
          {
            id: 'ib-1',
            workerId: 'wk-1',
            workerName: 'Tokyo-1',
            workerOnline: true,
            remark: 'JP-VLESS',
            protocol: 'vless',
            core: 'xray',
            port: 443,
            hostOverrideCount: 1,
            variantCount: 2,
          },
          {
            id: 'ib-2',
            workerId: 'wk-2',
            workerName: 'SG-Offline',
            workerOnline: false,
            remark: 'SG-HY2',
            protocol: 'hysteria2',
            core: 'sing-box',
            port: 8443,
            hostOverrideCount: 0,
            variantCount: 0,
            skippedByOffline: true,
          },
        ],
        summary: {
          totalWorkers: 2,
          onlineWorkers: 1,
          offlineWorkers: 1,
          totalInbounds: 2,
          activeInbounds: 1,
          skippedOfflineInbounds: 1,
          totalVariants: 2,
          estimatedNodeCount: 2,
        },
      },
    });

    const wrapper = mount(SelfHostedSourceSelector, {
      props: {
        modelValue: { enabled: true, mode: 'selector', tagMatchMode: 'any', skipOfflineWorkers: true },
        workers: [{ id: 'wk-1', name: 'Tokyo-1', group: 'JP', region: 'JP', tags: ['cn2', 'streaming'], online: true }],
        inbounds: [
          { id: 'ib-1', workerId: 'wk-1', remark: 'JP-VLESS', protocol: 'vless', core: 'xray', port: 443, tags: ['fast'], enabled: true },
        ],
      },
      global: { plugins: [createPinia(), createI18n({ initialLocale: 'zh-CN' })] },
    });

    vi.advanceTimersByTime(300);
    await flushPromises();

    expect(apiPostMock).toHaveBeenCalledWith(
      '/api/profiles/preview-self-hosted-source',
      expect.objectContaining({
        selfHostedSource: expect.objectContaining({ enabled: true, mode: 'selector' }),
      }),
    );
    expect(wrapper.get('[data-testid="self-hosted-live-preview"]').text()).toContain('2 台服务器');
    expect(wrapper.get('[data-testid="self-hosted-live-preview"]').text()).toContain('离线跳过 1 个入站');

    expect(wrapper.find('[data-testid="self-hosted-advanced-panel"]').exists()).toBe(false);
    await wrapper.get('[data-testid="self-hosted-advanced-toggle"]').trigger('click');
    expect(wrapper.find('[data-testid="self-hosted-advanced-panel"]').exists()).toBe(true);
    wrapper.unmount();
  });

  it('ProfileSharesModal defaults to members tab for self-hosted profiles and shows temporary-share security warning with quick switch', async () => {
    const pinia = createPinia();
    setActivePinia(pinia);
    const queryClient = createAppQueryClient();

    apiGetMock.mockImplementation(async (url) => {
      if (url.includes('/members')) {
        return { success: true, data: [] };
      }
      return { success: true, data: [] };
    });

    const wrapper = mount(ProfileSharesModal, {
      attachTo: document.body,
      props: {
        show: true,
        profile: {
          id: 'prof-sh',
          name: '自建主力',
          enabled: true,
          isPublic: false,
          downloadCount: 0,
          subscriptions: [],
          manualNodes: [],
          subProfiles: [],
          selfHostedSource: { enabled: true, mode: 'all' },
          memberCount: 0,
        },
        profileToken: 'sub',
      },
      global: {
        plugins: [pinia, [VueQueryPlugin, { queryClient }], createI18n({ initialLocale: 'zh-CN' })],
      },
    });

    await flushPromises();
    expect(document.body.querySelector('[data-testid="profile-members-tab"]')).not.toBeNull();

    // Switch to temporary share tab
    const tempTabBtn = document.body.querySelector('[data-testid="profile-shares-tab-temporary"]');
    tempTabBtn?.dispatchEvent(new MouseEvent('mousedown', { bubbles: true, button: 0 }));
    tempTabBtn?.dispatchEvent(new MouseEvent('click', { bubbles: true }));
    await flushPromises();

    const warning = document.body.querySelector('[data-testid="temporary-share-self-hosted-warning"]');
    expect(warning).not.toBeNull();
    expect(warning?.textContent).toContain('不会自动回收自建节点连接权限');

    // Quick-switch back to distribution members tab
    const switchBtn = document.body.querySelector('[data-testid="temporary-share-switch-to-members-btn"]');
    switchBtn?.dispatchEvent(new MouseEvent('click', { bubbles: true }));
    await flushPromises();
    expect(document.body.querySelector('[data-testid="profile-members-tab"]')).not.toBeNull();

    wrapper.unmount();
  });

  it('ProfileCard keeps personal minimalist layout when memberCount=0 and shows member + self-hosted badges when active', () => {
    const pinia = createPinia();
    setActivePinia(pinia);

    const personalCard = mount(ProfileCard, {
      props: {
        profile: {
          id: 'p-personal',
          name: '自用订阅',
          enabled: true,
          isPublic: false,
          downloadCount: 3,
          subscriptions: ['s1'],
          manualNodes: ['n1'],
          subProfiles: [],
          selfHostedSource: { enabled: true, mode: 'all' },
          selfHostedNodeCount: 4,
          memberCount: 0,
        },
      },
      global: { plugins: [pinia, createI18n({ initialLocale: 'zh-CN' })] },
    });

    expect(personalCard.find('[data-testid="profile-member-count-badge"]').exists()).toBe(false);
    expect(personalCard.get('[data-testid="profile-self-hosted-badge"]').text()).toContain('自建 4');
    personalCard.unmount();

    const multiCard = mount(ProfileCard, {
      props: {
        profile: {
          id: 'p-team',
          name: '家庭共享',
          enabled: true,
          isPublic: false,
          downloadCount: 10,
          subscriptions: ['s1'],
          manualNodes: [],
          subProfiles: [],
          selfHostedSource: { enabled: true, mode: 'all' },
          selfHostedNodeCount: 2,
          memberCount: 3,
        },
      },
      global: { plugins: [pinia, createI18n({ initialLocale: 'zh-CN' })] },
    });

    expect(multiCard.get('[data-testid="profile-member-count-badge"]').text()).toContain('成员 3');
    multiCard.unmount();
  });

  it('InboundListTab displays inbound tags and referencedProfiles reverse lookup count', () => {
    const wrapper = mount(InboundListTab, {
      props: {
        workers: [{ id: 'wk-1', name: 'JP-1', publicHost: '1.2.3.4', os: 'linux', arch: 'amd64', version: '1.0', xrayInstalled: true, xrayRunning: true, dryRun: false, configVersion: 1, appliedVersion: 1, inboundsCount: 1, online: true, lastSeen: '' }],
        inbounds: [
          {
            id: 'ib-1',
            workerId: 'wk-1',
            core: 'xray',
            tag: 'vless-in',
            remark: 'JP-Reality',
            tags: ['cn2', 'streaming'],
            protocol: 'vless',
            listen: '0.0.0.0',
            port: 443,
            enabled: true,
            streamSettings: { network: 'tcp', security: 'reality' },
            sniffing: { enabled: true, destOverride: ['http', 'tls'] },
            clients: [],
            referencedProfiles: [
              { id: 'prof-1', name: '主力订阅' },
              { id: 'prof-2', name: '家人共享' },
            ],
            createdAt: '',
          },
        ],
      },
      global: { plugins: [createPinia(), createI18n({ initialLocale: 'zh-CN' })] },
    });

    expect(wrapper.text()).toContain('cn2');
    expect(wrapper.text()).toContain('streaming');
    expect(wrapper.get('[data-testid="inbound-referenced-profiles-trigger"]').text()).toContain('被 2 个订阅组引用');
    wrapper.unmount();
  });

  it('OwnerIdentityCard loads usr_owner on expand and reveals credentials', async () => {
    apiGetMock.mockResolvedValue({
      success: true,
      data: [
        {
          member: {
            id: 'usr_owner',
            email: 'owner',
            isOwner: true,
            uuid: '11111111-2222-3333-4444-555555555555',
            password: 'owner-secret-password',
            enable: true,
          },
          profiles: [],
          needsProfileAssignment: false,
        },
      ],
    });

    const wrapper = mount(OwnerIdentityCard, {
      global: { plugins: [createPinia(), createI18n({ initialLocale: 'zh-CN' })] },
    });

    expect(wrapper.find('[data-testid="owner-identity-panel"]').exists()).toBe(false);
    await wrapper.get('[data-testid="owner-identity-toggle-btn"]').trigger('click');
    await flushPromises();

    expect(apiGetMock).toHaveBeenCalledWith('/api/members?includeOwner=1');
    expect(wrapper.get('[data-testid="owner-identity-panel"]').text()).not.toContain('owner-secret-password');
    await wrapper.get('[data-testid="owner-identity-reveal-btn"]').trigger('click');
    expect(wrapper.get('[data-testid="owner-identity-panel"]').text()).toContain('11111111-2222-3333-4444-555555555555');
    expect(wrapper.get('[data-testid="owner-identity-panel"]').text()).toContain('owner-secret-password');
    wrapper.unmount();
  });

  it('dashboard-health links agent issues to /hosts instead of defunct /agents', () => {
    const items = getDashboardHealthItems({
      subscriptions: [],
      profiles: [],
      workers: [
        { id: 'wk-1', name: 'Offline-JP', online: false },
        { id: 'wk-2', name: 'Err-SG', online: true, lastError: 'xray failed' },
      ],
      managedCerts: [{ domain: 'node.example.com', daysLeft: 3 }],
    });

    const routes = items.filter((i) => i.id.startsWith('agent-')).map((i) => i.actionRoute);
    expect(routes.length).toBe(3);
    for (const r of routes) {
      expect(r).toContain('/hosts');
      expect(r).not.toContain('/agents');
    }
  });
});

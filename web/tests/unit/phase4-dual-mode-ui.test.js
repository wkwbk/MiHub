import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { VueQueryPlugin } from '@tanstack/vue-query';
import { createI18n, setLocale } from '@/i18n/index.js';
import { createAppQueryClient } from '@/lib/query-client.js';
import fs from 'node:fs';
import path from 'node:path';
import SelfHostedSourceSelector from '@/components/modals/ProfileModal/SelfHostedSourceSelector.vue';
import ProfileSharesModal from '@/components/modals/ProfileSharesModal.vue';
import CopyLinkModal from '@/components/modals/CopyLinkModal.vue';
import SubscriptionSimulateModal from '@/components/modals/SubscriptionSimulateModal.vue';
import ProfileCard from '@/components/profiles/ProfileCard.vue';
import InboundListTab from '@/components/agents/InboundListTab.vue';
import BasicSettings from '@/components/settings/sections/BasicSettings.vue';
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
    expect(document.body.querySelector('[data-testid="profile-shares-tab-members"]')?.textContent).toContain('关联用户');
    expect(document.body.querySelector('[data-testid="profile-shares-tab-temporary"]')?.textContent).toContain('临时分享');

    // Switch to temporary share tab
    const tempTabBtn = document.body.querySelector('[data-testid="profile-shares-tab-temporary"]');
    tempTabBtn?.dispatchEvent(new MouseEvent('mousedown', { bubbles: true, button: 0 }));
    tempTabBtn?.dispatchEvent(new MouseEvent('click', { bubbles: true }));
    await flushPromises();

    const warning = document.body.querySelector('[data-testid="temporary-share-self-hosted-warning"]');
    expect(warning).not.toBeNull();
    expect(warning?.textContent).toContain('如需包含自建节点，请通过「关联用户」复制用户专属链接');

    // Quick-switch back to associated users tab
    const switchBtn = document.body.querySelector('[data-testid="temporary-share-switch-to-members-btn"]');
    switchBtn?.dispatchEvent(new MouseEvent('click', { bubbles: true }));
    await flushPromises();
    expect(document.body.querySelector('[data-testid="profile-members-tab"]')).not.toBeNull();

    wrapper.unmount();
  });

  it('CopyLinkModal shows self-hosted bare-link warning and SubscriptionSimulateModal skips anonymous auth notice cleanly', async () => {
    const pinia = createPinia();
    setActivePinia(pinia);

    const copyWrapper = mount(CopyLinkModal, {
      attachTo: document.body,
      props: {
        show: true,
        profile: {
          id: 'prof-sh',
          name: '自建主力',
          linkId: 'sh-main',
          enabled: true,
          isPublic: false,
          selfHostedSource: { enabled: true, mode: 'all' },
        },
        token: 'sub',
      },
      global: { plugins: [pinia, createI18n({ initialLocale: 'zh-CN' })] },
    });
    await flushPromises();

    const notice = document.body.querySelector('[data-testid="copy-link-self-hosted-notice"]');
    expect(notice).not.toBeNull();
    expect(notice?.textContent).toContain('如需包含自建节点，请通过「关联用户」复制用户专属链接');
    document.body.querySelector('[data-testid="copy-link-switch-to-users-btn"]')?.dispatchEvent(new MouseEvent('click', { bubbles: true }));
    expect(copyWrapper.emitted('open-shares')).toBeTruthy();
    copyWrapper.unmount();
    document.body.innerHTML = '';

    apiGetMock.mockResolvedValue({ success: true, data: [] });
    apiPostMock.mockResolvedValue({
      success: true,
      detectedTarget: 'nodes',
      isMetaCore: false,
      totalNodes: 1,
      skippedAuthSelfHostedCount: 2,
      selfHostedSkippedReason: 'no_user_selected',
      resolvedIdentity: {
        memberId: '',
        displayName: '',
        isMemberShare: false,
        anonymous: true,
      },
      compatibility: { totalNodes: 1, supportedNodes: 1, droppedNodes: 0, warnings: [], dropped: [] },
      headers: {},
      preview: 'vless://airport@example.com:443#Airport',
    });

    const simWrapper = mount(SubscriptionSimulateModal, {
      attachTo: document.body,
      props: {
        show: true,
        profile: { id: 'prof-sh', name: '自建主力', linkId: 'sh-main', enabled: true },
      },
      global: { plugins: [pinia, createI18n({ initialLocale: 'zh-CN' })] },
    });
    await flushPromises();

    expect(document.body.querySelector('[data-testid="simulate-member-select"]')?.textContent).toContain('不指定用户（仅裸链）');
    expect(document.body.querySelector('[data-testid="simulate-resolved-identity"]')?.textContent).toContain('订阅组裸链（未指定用户）');
    const simNotice = document.body.querySelector('[data-testid="simulate-skipped-self-hosted-notice"]');
    expect(simNotice).not.toBeNull();
    expect(simNotice?.textContent).toContain('已跳过 2 个需要认证的自建节点');
    simWrapper.unmount();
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

    expect(multiCard.get('[data-testid="profile-member-count-badge"]').text()).toContain('用户 3');
    multiCard.unmount();
  });

  it('InboundListTab displays inbound tags and referencedProfiles reverse lookup count', () => {
    const wrapper = mount(InboundListTab, {
      props: {
        workers: [{ id: 'wk-1', name: 'JP-1', publicHost: '1.2.3.4', os: 'linux', arch: 'amd64', version: '1.0', cores: { xray: { installed: true, running: true } }, dryRun: false, configVersion: 1, appliedVersion: 1, inboundsCount: 1, online: true, lastSeen: '' }],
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

  it('OwnerIdentityCard is completely removed from filesystem and BasicSettings', () => {
    const ownerCardPath = path.resolve(process.cwd(), 'src/components/settings/sections/OwnerIdentityCard.vue');
    expect(fs.existsSync(ownerCardPath)).toBe(false);
    const basicSettingsPath = path.resolve(process.cwd(), 'src/components/settings/sections/BasicSettings.vue');
    const basicContent = fs.readFileSync(basicSettingsPath, 'utf8');
    expect(basicContent).not.toContain('OwnerIdentityCard');
    expect(BasicSettings).toBeTruthy();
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

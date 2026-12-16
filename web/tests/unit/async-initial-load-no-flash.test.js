import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { DOMWrapper, flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { createI18n } from '@/i18n/index.js';
import { appQueryClient } from '@/lib/query-client.js';
import { useDataStore } from '@/stores/useDataStore.js';
import DomainsCertsTab from '@/components/agents/DomainsCertsTab.vue';
import NetDiagModal from '@/components/agents/modals/NetDiagModal.vue';
import WorkerLogsModal from '@/components/agents/modals/WorkerLogsModal.vue';
import MasterOpsModals from '@/components/agents/modals/MasterOpsModals.vue';
import AgentDnsProvidersCard from '@/components/settings/sections/ServiceSettings/AgentDnsProvidersCard.vue';
import TwoFactorSettingsCard from '@/components/settings/sections/TwoFactorSettingsCard.vue';
import RuleTemplateManager from '@/components/settings/sections/ServiceSettings/RuleTemplateManager.vue';
import TransformSelector from '@/components/forms/TransformSelector.vue';
import AgentHubView from '@/views/AgentHubView.vue';
import PublicProfilesView from '@/views/PublicProfilesView.vue';
import ProfilePanel from '@/components/profiles/ProfilePanel.vue';
import SubscriptionPanel from '@/components/subscriptions/SubscriptionPanel.vue';
import NodeTable from '@/components/nodes/ManualNodePanel/NodeTable.vue';
import {
  createManualNodePanelContext,
  MANUAL_NODE_PANEL_CTX,
} from '@/components/nodes/ManualNodePanel/context.js';
import EmptyState from '@/components/ui/EmptyState.vue';

const { mockRequest, mockApiGet, mockPush, mockShowToast } = vi.hoisted(() => ({
  mockRequest: vi.fn(),
  mockApiGet: vi.fn(),
  mockPush: vi.fn(),
  mockShowToast: vi.fn(),
}));

vi.mock('vue-router', async () => {
  const actual = await vi.importActual('vue-router');
  return {
    ...actual,
    useRouter: () => ({ push: mockPush, replace: vi.fn() }),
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
      get: (...args) => mockApiGet(...args),
      post: vi.fn(async () => ({ success: true, data: [] })),
      put: vi.fn(async () => ({ success: true, data: [] })),
      patch: vi.fn(async () => ({ success: true, data: [] })),
      del: vi.fn(async () => ({ success: true, data: [] })),
    },
  };
});

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({
    showToast: mockShowToast,
  }),
}));

function createDeferred() {
  let resolve;
  let reject;
  const promise = new Promise((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}


function mountWithPlugins(Component, options = {}) {
  const pinia = options.pinia || createPinia();
  setActivePinia(pinia);
  const wrapper = mount(Component, {
    props: options.props || {},
    global: {
      plugins: [pinia, createI18n({ initialLocale: options.locale || 'zh-CN' })],
      provide: options.provide,
      stubs: {
        Teleport: true,
        ...options.stubs,
      },
    },
  });
  return { wrapper, pinia };
}

function mountDialogWithPlugins(Component, options = {}) {
  const pinia = options.pinia || createPinia();
  setActivePinia(pinia);
  const wrapper = mount(Component, {
    attachTo: document.body,
    props: options.props || {},
    global: {
      plugins: [pinia, createI18n({ initialLocale: options.locale || 'zh-CN' })],
      stubs: options.stubs,
    },
  });
  return { wrapper, body: new DOMWrapper(document.body), pinia };
}

describe('Async initial load no-flash guards', () => {
  beforeEach(() => {
    appQueryClient.clear();
    mockRequest.mockReset();
    mockApiGet.mockReset();
    mockPush.mockReset();
    mockShowToast.mockReset();
  });

  afterEach(async () => {
    await vi.dynamicImportSettled();
    appQueryClient.clear();
    document.body.innerHTML = '';
    vi.clearAllMocks();
  });

  it('DomainsCertsTab shows loading state until token check settles and avoids flashing DNS UI or empty state', async () => {
    const configDeferred = createDeferred();
    const certsDeferred = createDeferred();
    const zonesDeferred = createDeferred();
    const dnsDeferred = createDeferred();

    mockRequest.mockImplementation((url) => {
      if (url === '/api/agent/dns-providers') return configDeferred.promise;
      if (url === '/api/agent/certs') return certsDeferred.promise;
      if (url.startsWith('/api/agent/dns/zones/') && url.includes('/dns')) return dnsDeferred.promise;
      if (url.startsWith('/api/agent/dns/zones')) return zonesDeferred.promise;
      return Promise.resolve({ success: true });
    });

    const { wrapper } = mountWithPlugins(DomainsCertsTab, {
      props: {
        workers: [{ id: 'w1', name: 'HK-1', publicHost: '1.2.3.4', online: true }],
      },
    });
    await flushPromises();

    // Pending initial load: must NOT flash empty cert UI, unconfigured prompt, status pill, or count "(0)"
    expect(wrapper.find('[data-testid="domains-certs-loading"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="manage-dns-providers-btn"]').exists()).toBe(false);
    expect(wrapper.text()).not.toContain('DNS 凭据已就绪');
    expect(wrapper.text()).not.toContain('DNS 凭据未配置');
    expect(wrapper.text()).not.toContain('尚未配置 DNS API 凭据');
    expect(wrapper.text()).not.toContain('暂无 TLS 证书');
    expect(wrapper.text()).not.toContain('TLS 证书 (0)');

    // Resolve unconfigured token + empty certs (lands on TLS 证书 list cleanly)
    configDeferred.resolve({ success: true, providers: [] });
    certsDeferred.resolve({ success: true, certs: [] });
    await flushPromises();

    expect(wrapper.find('[data-testid="domains-certs-loading"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="manage-dns-providers-btn"]').text()).toContain('DNS 凭据');
    expect(wrapper.text()).toContain('TLS 证书 (0)');
    expect(wrapper.text()).toContain('暂无 TLS 证书');

    // Switch to DNS 解析 sub-tab while token is still unconfigured
    const dnsTab = wrapper.findAll('[data-testid="domains-subtabs"] [role="tab"]')[1];
    await dnsTab.trigger('mousedown', { button: 0, ctrlKey: false });
    await dnsTab.trigger('click');
    await flushPromises();
    expect(wrapper.text()).toContain('尚未配置 DNS API 凭据');
    expect(wrapper.text()).toContain('添加 DNS 凭据');
    expect(wrapper.text()).not.toContain('前往设置配置 DNS 凭据');

    // Refresh with configured token while zones fetch is still pending
    const config2 = createDeferred();
    const certs2 = createDeferred();
    mockRequest.mockImplementation((url) => {
      if (url === '/api/agent/dns-providers') return config2.promise;
      if (url === '/api/agent/certs') return certs2.promise;
      if (url.startsWith('/api/agent/dns/zones/') && url.includes('/dns')) return dnsDeferred.promise;
      if (url.startsWith('/api/agent/dns/zones')) return zonesDeferred.promise;
      return Promise.resolve({ success: true });
    });

    void wrapper.vm.refresh();
    await wrapper.vm.$nextTick();
    expect(wrapper.find('[data-testid="domains-certs-loading"]').exists()).toBe(true);

    config2.resolve({
      success: true,
      providers: [
        { id: 'cf-default', name: 'Cloudflare', type: 'cloudflare', isDefault: true, hasToken: true, tokenHint: '••1' },
      ],
    });
    certs2.resolve({ success: true, certs: [] });
    await flushPromises();

    // Zones still pending: table must show loading instead of "当前域名下暂无" and no CF status badge
    expect(wrapper.find('[data-testid="manage-dns-providers-btn"]').text()).toContain('DNS 凭据 (1)');
    expect(wrapper.text()).not.toContain('DNS 凭据已就绪');
    expect(wrapper.text()).toContain('正在拉取 DNS 记录');
    expect(wrapper.text()).not.toContain('当前域名下暂无 A / AAAA / CNAME / TXT 记录');

    zonesDeferred.resolve({ success: true, zones: [{ id: 'z1', name: 'example.com', status: 'active' }] });
    await flushPromises();
    expect(wrapper.text()).toContain('正在拉取 DNS 记录');
    expect(wrapper.text()).not.toContain('当前域名下暂无');

    dnsDeferred.resolve({ success: true, records: [] });
    await flushPromises();
    expect(wrapper.text()).toContain('当前域名下暂无 A / AAAA / CNAME / TXT 记录');
  });

  it('AgentDnsProvidersCard and TwoFactorSettingsCard show loading placeholders while initial status is pending', async () => {
    const cfDeferred = createDeferred();
    const twoFactorDeferred = createDeferred();

    mockRequest.mockImplementation((url) => {
      if (url === '/api/agent/dns-providers') return cfDeferred.promise;
      if (url === '/api/auth/2fa/status') return twoFactorDeferred.promise;
      return Promise.resolve({ success: true });
    });

    const { wrapper: cfWrapper } = mountWithPlugins(AgentDnsProvidersCard);
    expect(cfWrapper.find('[data-testid="agent-dns-loading"]').exists()).toBe(true);
    expect(cfWrapper.text()).not.toContain('尚未配置任何 DNS 服务商凭据');
    expect(cfWrapper.text()).not.toContain('管理 DNS 凭据');

    cfDeferred.resolve({
      success: true,
      providers: [
        { id: 'cf-1', name: 'Main CF', type: 'cloudflare', hasToken: true, isDefault: true, tokenHint: 'tok••12' },
      ],
    });
    await flushPromises();
    expect(cfWrapper.find('[data-testid="agent-dns-loading"]').exists()).toBe(false);
    expect(cfWrapper.text()).toContain('Main CF');
    expect(cfWrapper.text()).toContain('Cloudflare');
    expect(cfWrapper.text()).toContain('DNS 凭据 (1)');

    const { wrapper: tfaWrapper } = mountWithPlugins(TwoFactorSettingsCard);
    expect(tfaWrapper.find('[data-testid="two-factor-loading"]').exists()).toBe(true);
    expect(tfaWrapper.text()).not.toContain('未开启');
    expect(tfaWrapper.text()).not.toContain('开启两步验证');

    twoFactorDeferred.resolve({ success: true, enabled: true, recoveryCodesRemaining: 5 });
    await flushPromises();
    expect(tfaWrapper.find('[data-testid="two-factor-loading"]').exists()).toBe(false);
    expect(tfaWrapper.text()).toContain('已开启');
    expect(tfaWrapper.text()).toContain('关闭两步验证');
  });

  it('AgentHubView and HostSidebar show connecting/loading state instead of Master unready or empty node notice', async () => {
    const configDeferred = createDeferred();
    const workersDeferred = createDeferred();

    mockRequest.mockImplementation((url) => {
      if (url === '/api/agent/config') return configDeferred.promise;
      if (url === '/api/agent/workers') return workersDeferred.promise;
      if (url === '/api/agent/health') {
        return Promise.resolve({ success: true, version: '1.0.0', workersOnline: 0, workersTotal: 0 });
      }
      return Promise.resolve({ success: true });
    });

    const { wrapper } = mountWithPlugins(AgentHubView, {
      stubs: {
        QRCodeModal: true,
        InboundListTab: true,
        HostOverridesTab: true,
        GlobalOutboundsTab: true,
        RoutingProfilesTab: true,
        InboundEditorModal: true,
        InboundTemplateModal: true,
        HostOverrideModal: true,
        GlobalOutboundModal: true,
        RoutingProfileEditorModal: true,
        BalancerEditorModal: true,
        OnboardHostModal: true,
        WorkerLogsModal: true,
        MasterOpsModals: true,
        DomainsCertsTab: true,
        NetDiagModal: true,
      },
    });

    expect(wrapper.find('[data-testid="agent-hub-header-loading"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="host-sidebar-loading"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="agent-hub-loading"]').exists()).toBe(false);
    expect(wrapper.text()).toContain('连接 Master 中');
    expect(wrapper.text()).toContain('正在加载服务器列表');
    expect(wrapper.text()).not.toContain('Master 未就绪');
    expect(wrapper.text()).not.toContain('尚未发现已接入服务器');
    expect(wrapper.text()).not.toContain('暂无注册的服务器');

    configDeferred.resolve({ success: true, config: { endpoint: 'http://127.0.0.1:18080', hasToken: true } });
    await flushPromises();
    expect(wrapper.find('[data-testid="agent-hub-header-loading"]').exists()).toBe(true);
    expect(wrapper.text()).not.toContain('尚未发现已接入服务器');
    expect(wrapper.text()).not.toContain('暂无注册的服务器');

    workersDeferred.resolve({ success: true, workers: [] });
    await flushPromises();
    expect(wrapper.find('[data-testid="agent-hub-header-loading"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="host-sidebar-loading"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="agent-hub-loading"]').exists()).toBe(false);
    expect(wrapper.text()).toContain('Master');
    expect(wrapper.text()).not.toContain('Master 未就绪');
    expect(wrapper.text()).toContain('暂无注册的服务器');
  });

  it('NetDiagModal clears stale worker data and shows loading on worker switch', async () => {
    const workerA = { id: 'wa', name: 'Worker-A', online: true, configVersion: 1 };
    const workerB = { id: 'wb', name: 'Worker-B', online: true, configVersion: 2 };
    const netdiagDeferredB = createDeferred();

    mockRequest.mockImplementation((url) => {
      if (url === '/api/agent/workers/wa/netdiag') {
        return Promise.resolve({
          success: true,
          latest: {
            testedAt: '2026-01-01T00:00:00Z',
            results: [{ carrier: 'CT', name: 'A-Node', target: '1.1.1.1', avgMs: 22, lossPct: 0 }],
          },
          history: [],
          trafficHistory: [{ hour: '2026-01-01T00:00:00Z', up: 1024, down: 2048 }],
        });
      }
      if (url === '/api/agent/workers/wb/netdiag') return netdiagDeferredB.promise;
      return Promise.resolve({ success: true });
    });

    const { wrapper, body } = mountDialogWithPlugins(NetDiagModal, {
      props: { show: true, worker: workerA },
    });
    await flushPromises();
    expect(body.text()).toContain('A-Node');

    await wrapper.setProps({ worker: workerB });
    await wrapper.vm.$nextTick();
    expect(body.find('[data-testid="netdiag-routes-loading"]').exists()).toBe(true);
    expect(body.find('[data-testid="netdiag-traffic-loading"]').exists()).toBe(true);
    expect(body.text()).not.toContain('A-Node');
    expect(body.text()).not.toContain('暂无三网检测记录');
  });

  it('NetDiagModal skips blind 6.5s timer when liveConnected=true and reacts immediately to WS netDiag & failed command pushes', async () => {
    vi.useFakeTimers();
    try {
      const initialTestedAt = '2026-01-01T00:00:00Z';
      const updatedTestedAt = '2026-01-01T00:05:00Z';
      let currentLatest = {
        testedAt: initialTestedAt,
        results: [{ carrier: 'CT', name: 'Old-Node', target: '1.1.1.1', avgMs: 30, lossPct: 0 }],
      };

      mockRequest.mockImplementation((url) => {
        if (url === '/api/agent/workers/wa/netdiag') {
          return Promise.resolve({
            success: true,
            latest: currentLatest,
            history: [],
            trafficHistory: [],
          });
        }
        if (url === '/api/agent/workers/wa/command') {
          return Promise.resolve({
            success: true,
            command: { id: 'cmd-nd-1', action: 'run_netdiag' },
          });
        }
        return Promise.resolve({ success: true });
      });

      const workerBase = {
        id: 'wa',
        name: 'Worker-A',
        online: true,
        configVersion: 1,
        netDiag: currentLatest,
      };
      const { wrapper, body } = mountDialogWithPlugins(NetDiagModal, {
        props: { show: true, worker: workerBase, liveConnected: true },
      });
      await flushPromises();
      expect(body.text()).toContain('Old-Node');

      // 1. Trigger netdiag with liveConnected=true -> no blind 6500ms /netdiag poll
      mockRequest.mockClear();
      const triggerBtn = body.findAll('button').find((b) => b.text().includes('立即检测三网回程'));
      expect(triggerBtn).toBeDefined();
      await triggerBtn.trigger('click');
      await flushPromises();

      await vi.advanceTimersByTimeAsync(7000);
      await flushPromises();
      expect(mockRequest.mock.calls.map(([url]) => url)).toEqual(['/api/agent/workers/wa/command']);

      // 2. Simulate WS push arriving with newer netDiag.testedAt -> updates latest immediately and fetches history
      const pushedLatest = {
        testedAt: updatedTestedAt,
        results: [{ carrier: 'CT', name: 'Live-WS-Node', target: '2.2.2.2', avgMs: 12, lossPct: 0 }],
      };
      currentLatest = pushedLatest;
      await wrapper.setProps({
        worker: {
          ...workerBase,
          netDiag: pushedLatest,
          lastCommandResult: {
            id: 'cmd-nd-1',
            action: 'run_netdiag',
            ok: true,
            finishedAt: updatedTestedAt,
          },
        },
      });
      await flushPromises();
      expect(body.text()).toContain('Live-WS-Node');
      expect(mockRequest.mock.calls.map(([url]) => url)).toContain('/api/agent/workers/wa/netdiag');

      // 3. Trigger again and receive failed lastCommandResult matching command id -> emits error flash
      mockRequest.mockImplementation((url) => {
        if (url === '/api/agent/workers/wa/command') {
          return Promise.resolve({
            success: true,
            command: { id: 'cmd-nd-2', action: 'run_netdiag' },
          });
        }
        return Promise.resolve({ success: true, latest: pushedLatest, history: [], trafficHistory: [] });
      });
      await triggerBtn.trigger('click');
      await flushPromises();

      await wrapper.setProps({
        worker: {
          ...workerBase,
          netDiag: pushedLatest,
          lastCommandResult: {
            id: 'cmd-nd-2',
            action: 'run_netdiag',
            ok: false,
            message: 'probe binary missing',
            finishedAt: '2026-01-01T00:06:00Z',
          },
        },
      });
      await flushPromises();
      expect(wrapper.emitted('flash')).toEqual(
        expect.arrayContaining([['probe binary missing', true]]),
      );
    } finally {
      vi.useRealTimers();
    }
  });

  it('WorkerLogsModal clears stale worker logs and shows loading on worker switch', async () => {
    const workerA = { id: 'wa', name: 'Worker-A', online: true, configVersion: 1 };
    const workerB = { id: 'wb', name: 'Worker-B', online: true, configVersion: 2 };
    const logsDeferredB = createDeferred();

    mockRequest.mockImplementation((url) => {
      if (url === '/api/agent/workers/wa/logs') {
        return Promise.resolve({ success: true, cores: { xray: { installed: true, running: true } }, lines: ['log line A'] });
      }
      if (url === '/api/agent/workers/wb/logs') return logsDeferredB.promise;
      return Promise.resolve({ success: true });
    });

    const { wrapper, body } = mountDialogWithPlugins(WorkerLogsModal, {
      props: {
        logsShow: true,
        logsWorker: workerA,
        upgradeShow: false,
        upgradeWorker: null,
        commandBusy: false,
      },
    });
    await flushPromises();
    expect(body.text()).toContain('log line A');

    await wrapper.setProps({ logsWorker: workerB });
    await wrapper.vm.$nextTick();
    expect(body.text()).toContain('正在检测内核运行状态');
    expect(body.text()).toContain('正在拉取最新日志');
    expect(body.text()).not.toContain('log line A');
  });

  it('MasterOpsModals clears stale worker preview config and shows loading on worker switch', async () => {
    const workerA = { id: 'wa', name: 'Worker-A', online: true, configVersion: 1 };
    const workerB = { id: 'wb', name: 'Worker-B', online: true, configVersion: 2 };
    const previewDeferredB = createDeferred();

    mockRequest.mockImplementation((url) => {
      if (url === '/api/agent/workers/wa/config-preview') {
        return Promise.resolve({ success: true, workerName: 'Worker-A', configVersion: 1, xrayConfig: '{"a":1}' });
      }
      if (url === '/api/agent/workers/wb/config-preview') return previewDeferredB.promise;
      return Promise.resolve({ success: true });
    });

    const { wrapper, body } = mountDialogWithPlugins(MasterOpsModals, {
      props: { previewShow: true, previewWorker: workerA },
    });
    await flushPromises();
    expect(body.text()).toContain('{"a":1}');

    await wrapper.setProps({ previewWorker: workerB });
    await wrapper.vm.$nextTick();
    expect(body.text()).toContain('正在渲染最新配置 JSON');
    expect(body.text()).not.toContain('{"a":1}');
  });

  it('PublicProfilesView gates auxiliary resource sections until loaded so disabled sections never flash defaults', async () => {
    const clientsDeferred = createDeferred();
    const coresDeferred = createDeferred();
    const linksDeferred = createDeferred();

    mockApiGet.mockImplementation((url) => {
      if (url === '/api/public/profiles') {
        return Promise.resolve({
          success: true,
          data: [{ id: 'p1', name: 'Public-1', enabled: true }],
          config: { defaultLocale: 'zh-CN' },
        });
      }
      if (url === '/api/clients') return clientsDeferred.promise;
      if (url === '/api/public/cores') return coresDeferred.promise;
      if (url === '/api/public/links') return linksDeferred.promise;
      return Promise.resolve({ success: true, data: [] });
    });

    const { wrapper } = mountWithPlugins(PublicProfilesView, {
      stubs: {
        ProfileGrid: true,
        AnnouncementCard: true,
        GuestbookModal: true,
        QuickImportModal: true,
        NodePreviewModal: true,
      },
    });
    await flushPromises();

    expect(wrapper.text()).not.toContain('Clash Verge Rev');
    expect(wrapper.text()).not.toContain('Xray-core');
    expect(wrapper.text()).not.toContain('常用网站与网络工具');

    clientsDeferred.resolve({ success: true, data: { enabled: false, items: [] } });
    coresDeferred.resolve({ success: true, data: { enabled: false, items: [] } });
    linksDeferred.resolve({ success: true, data: { enabled: false, items: [] } });
    await flushPromises();
    await vi.dynamicImportSettled();

    expect(wrapper.text()).not.toContain('Clash Verge Rev');
    expect(wrapper.text()).not.toContain('Xray-core');
    expect(wrapper.text()).not.toContain('常用网站与网络工具');
  });

  it('TransformSelector and RuleTemplateManager wait for lazy-loaded rule templates before warning or showing empty box', async () => {
    const templatesDeferred = createDeferred();
    mockApiGet.mockImplementation((url) => {
      if (url === '/api/rule-templates') return templatesDeferred.promise;
      return Promise.resolve({ success: true, data: [] });
    });

    const pinia = createPinia();
    setActivePinia(pinia);
    const dataStore = useDataStore();
    dataStore.lastUpdated = new Date();
    dataStore.hasLoadedRuleTemplates = false;
    dataStore.ruleTemplates = [];

    const { wrapper: selectorWrapper } = mountWithPlugins(TransformSelector, {
      pinia,
      props: { modelValue: 'custom:my-tpl', type: 'config' },
    });
    const { wrapper: managerWrapper } = mountWithPlugins(RuleTemplateManager, {
      pinia,
    });

    expect(selectorWrapper.text()).not.toContain('当前引用的自定义规则模板不存在或已停用');
    expect(managerWrapper.find('[data-testid="rule-templates-loading"]').exists()).toBe(true);
    expect(managerWrapper.text()).not.toContain('暂无自定义规则模板');

    templatesDeferred.resolve({
      success: true,
      data: [{ id: 'my-tpl', name: 'My Template', description: '', type: 'ini', content: '[custom]', enabled: true }],
    });
    await flushPromises();

    expect(selectorWrapper.text()).not.toContain('当前引用的自定义规则模板不存在或已停用');
    expect(managerWrapper.find('[data-testid="rule-templates-loading"]').exists()).toBe(false);
    expect(managerWrapper.text()).toContain('My Template');
  });

  it('ProfilePanel, SubscriptionPanel, and NodeTable show loading state instead of EmptyState while dataStore.isLoading is true', () => {
    const pinia = createPinia();
    setActivePinia(pinia);
    const dataStore = useDataStore();
    dataStore.isLoading = true;

    const { wrapper: profileWrapper } = mountWithPlugins(ProfilePanel, {
      pinia,
      props: { profiles: [] },
      stubs: { draggable: true },
    });
    expect(profileWrapper.find('[data-testid="profile-panel-initial-loading"]').exists()).toBe(true);
    expect(profileWrapper.findComponent(EmptyState).exists()).toBe(false);

    const { wrapper: subWrapper } = mountWithPlugins(SubscriptionPanel, {
      pinia,
      props: { subscriptions: [] },
      stubs: { draggable: true },
    });
    expect(subWrapper.find('[data-testid="subscription-panel-initial-loading"]').exists()).toBe(true);
    expect(subWrapper.findComponent(EmptyState).exists()).toBe(false);

    const { wrapper: nodeWrapper } = mountWithPlugins(NodeTable, {
      pinia,
      provide: {
        [MANUAL_NODE_PANEL_CTX]: createManualNodePanelContext({
          manualNodes: [],
          selectedNodeIds: new Set(),
        }),
      },
      stubs: { draggable: true },
    });
    expect(nodeWrapper.find('[data-testid="node-table-initial-loading"]').exists()).toBe(true);
    expect(nodeWrapper.findComponent(EmptyState).exists()).toBe(false);
  });
});

// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { nextTick } from 'vue';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { createI18n } from '@/i18n/index.js';
import DomainsCertsTab from '@/components/agents/DomainsCertsTab.vue';
import AgentHubView from '@/views/AgentHubView.vue';
import { useAgentStore } from '@/stores/useAgentStore.js';

const { mockRequest, mockPush, mockShowToast } = vi.hoisted(() => ({
  mockRequest: vi.fn(),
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

vi.mock('@/lib/http.js', () => ({
  APIError: class APIError extends Error {},
  request: (...args) => mockRequest(...args),
}));

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({ showToast: mockShowToast }),
}));

class FakeEventSource {
  constructor() {
    this.listeners = new Map();
    this.onerror = null;
  }
  addEventListener() {}
  removeEventListener() {}
  close() {}
}

const PassThroughStub = { template: '<div><slot /></div>' };

const InboundListTabStub = {
  props: ['inbounds', 'workers', 'filterWorkerId'],
  emits: ['create', 'edit', 'clone', 'flash', 'refresh', 'update:filterWorkerId', 'deploy-template', 'view-users'],
  template: '<button data-testid="trigger-create-inbound" @click="$emit(\'create\')">Create Inbound</button>',
};

const InboundEditorModalStub = {
  props: ['show', 'workers'],
  emits: ['update:show', 'flash', 'saved', 'refresh-workers', 'open-cloudflare-certs'],
  template:
    '<button v-if="show" data-testid="trigger-open-cf-certs" @click="$emit(\'open-cloudflare-certs\')">Open Certs</button>',
};

const activateTab = async (tabButton) => {
  await tabButton.trigger('mousedown', { button: 0, ctrlKey: false });
  await tabButton.trigger('click');
  await flushPromises();
  await nextTick();
};

const mountedWrappers = [];

function createDefaultRouter({ hasCfToken = true } = {}) {
  return (url) => {
    if (url === '/api/agent/config') {
      return Promise.resolve({
        success: true,
        config: { enabled: true, endpoint: 'http://127.0.0.1:18080', hasToken: true },
      });
    }
    if (url === '/api/agent/workers') {
      return Promise.resolve({
        success: true,
        workers: [{ id: 'w-1', name: 'Tokyo-01', publicHost: '1.2.3.4', online: true }],
      });
    }
    if (url === '/api/agent/inbounds') return Promise.resolve({ success: true, inbounds: [] });
    if (url === '/api/agent/users') return Promise.resolve({ success: true, users: [] });
    if (url === '/api/agent/hosts') return Promise.resolve({ success: true, hosts: [] });
    if (url === '/api/agent/outbounds') return Promise.resolve({ success: true, outbounds: [] });
    if (url === '/api/agent/routing-profiles') return Promise.resolve({ success: true, profiles: [] });
    if (url === '/api/agent/balancers') return Promise.resolve({ success: true, balancers: [] });
    if (url === '/api/agent/observatory') {
      return Promise.resolve({ success: true, observatory: { enabled: false } });
    }
    if (url === '/api/agent/health') {
      return Promise.resolve({ success: true, version: '1.0.0', workersOnline: 1, workersTotal: 1 });
    }
    if (url.endsWith('/outbounds')) return Promise.resolve({ success: true, outbounds: [] });
    if (url === '/api/agent/cloudflare/config') {
      return Promise.resolve({ success: true, hasToken: hasCfToken });
    }
    if (url === '/api/agent/cloudflare/zones') {
      return Promise.resolve({
        success: true,
        zones: [{ id: 'zone-1', name: 'example.com', status: 'active' }],
      });
    }
    if (url === '/api/agent/cloudflare/zones/zone-1/dns') {
      return Promise.resolve({
        success: true,
        records: [{ id: 'rec-1', type: 'A', name: 'node1.example.com', content: '1.2.3.4', ttl: 1, proxied: false }],
      });
    }
    if (url === '/api/agent/certs') {
      return Promise.resolve({
        success: true,
        certs: [{ domain: 'example.com', daysLeft: 60, issuer: "Let's Encrypt", targetWorkerIds: ['w-1'] }],
      });
    }
    return Promise.resolve({ success: true });
  };
}

describe('DomainsCertsTab 与 AgentHubView 域名与证书顶栏 Tab', () => {
  const originalEventSource = globalThis.EventSource;

  beforeEach(() => {
    setActivePinia(createPinia());
    globalThis.EventSource = FakeEventSource;
    mockRequest.mockReset();
    mockRequest.mockImplementation(createDefaultRouter());
    mockPush.mockReset();
    mockShowToast.mockReset();
  });

  afterEach(() => {
    while (mountedWrappers.length > 0) {
      mountedWrappers.pop()?.unmount();
    }
    globalThis.EventSource = originalEventSource;
    vi.clearAllMocks();
  });

  it('DomainsCertsTab 支持在 dns 与 certs 子 Tab 间切换并保留数据，且未配置 Token 时跳转系统设置', async () => {
    const wrapper = mount(DomainsCertsTab, {
      props: {
        workers: [{ id: 'w-1', name: 'Tokyo-01', publicHost: '1.2.3.4', online: true }],
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        stubs: { Teleport: true },
      },
    });
    mountedWrappers.push(wrapper);

    await flushPromises();
    expect(wrapper.text()).toContain('node1.example.com');
    expect(wrapper.text()).toContain('DNS-01 证书 (1)');

    const configCallsBefore = mockRequest.mock.calls.filter(([u]) => u === '/api/agent/cloudflare/config').length;
    const zonesCallsBefore = mockRequest.mock.calls.filter(([u]) => u === '/api/agent/cloudflare/zones').length;

    const subTabBtns = wrapper.findAll('[data-testid="domains-subtabs"] button');
    await subTabBtns[1].trigger('click');
    await nextTick();

    expect(wrapper.emitted('update:subTab')).toEqual([['certs']]);
    expect(wrapper.text()).toContain('example.com');
    expect(wrapper.text()).toContain("Let's Encrypt");

    await subTabBtns[0].trigger('click');
    await nextTick();
    expect(wrapper.emitted('update:subTab')).toEqual([['certs'], ['dns']]);
    expect(wrapper.text()).toContain('node1.example.com');

    // 切换子 Tab 不应重复拉取 config / zones
    expect(mockRequest.mock.calls.filter(([u]) => u === '/api/agent/cloudflare/config').length).toBe(configCallsBefore);
    expect(mockRequest.mock.calls.filter(([u]) => u === '/api/agent/cloudflare/zones').length).toBe(zonesCallsBefore);

    // 验证未配置 Token 跳转系统设置 Cloudflare 锚点
    mockRequest.mockImplementation(createDefaultRouter({ hasCfToken: false }));
    const wrapperNoToken = mount(DomainsCertsTab, {
      props: { workers: [] },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        stubs: { Teleport: true },
      },
    });
    mountedWrappers.push(wrapperNoToken);
    await flushPromises();

    const goConfigBtn = wrapperNoToken.findAll('button').find((b) => b.text().includes('前往设置配置 CF 凭据'));
    expect(goConfigBtn).toBeDefined();
    await goConfigBtn.trigger('click');
    expect(mockPush).toHaveBeenCalledWith({
      path: expect.stringContaining('/settings'),
      query: { tab: 'service', focus: 'cloudflare' },
    });
  });

  it('AgentHubView 将域名与证书渲染为独立顶栏 Tab，支持懒加载、切页保活与从入站弹窗跳转至 certs 子 Tab', async () => {
    const pinia = createPinia();
    setActivePinia(pinia);
    const agentStore = useAgentStore();

    const wrapper = mount(AgentHubView, {
      global: {
        plugins: [pinia, createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          Teleport: true,
          TooltipProvider: PassThroughStub,
          Tooltip: PassThroughStub,
          TooltipTrigger: PassThroughStub,
          TooltipContent: PassThroughStub,
          DropdownMenu: PassThroughStub,
          DropdownMenuTrigger: PassThroughStub,
          DropdownMenuContent: PassThroughStub,
          DropdownMenuItem: PassThroughStub,
          Popover: PassThroughStub,
          PopoverTrigger: PassThroughStub,
          PopoverContent: PassThroughStub,
          HostSidebar: true,
          HostTelemetryBar: true,
          HostOverviewCard: true,
          InboundListTab: InboundListTabStub,
          UserListTab: true,
          HostOverridesTab: true,
          GlobalOutboundsTab: true,
          RoutingProfilesTab: true,
          InboundEditorModal: InboundEditorModalStub,
          InboundTemplateModal: true,
          UserEditorModal: true,
          HostOverrideModal: true,
          GlobalOutboundModal: true,
          RoutingProfileEditorModal: true,
          BalancerEditorModal: true,
          CoreManagerModal: true,
          DiagnosticsModal: true,
          OnboardHostModal: true,
          WorkerLogsModal: true,
          MasterOpsModals: true,
          NetDiagModal: true,
          QRCodeModal: true,
        },
      },
    });
    mountedWrappers.push(wrapper);

    await flushPromises();
    await nextTick();

    // 在 hosts Tab 时不会提前请求 Cloudflare 与证书接口
    expect(mockRequest.mock.calls.some(([u]) => u === '/api/agent/cloudflare/config')).toBe(false);
    expect(mockRequest.mock.calls.some(([u]) => u === '/api/agent/certs')).toBe(false);

    const tabs = wrapper.findAll('[role="tab"]');
    const domainsTabBtn = tabs.find((b) => b.text().includes('域名与证书'));
    const hostsTabBtn = tabs.find((b) => b.text().includes('主机'));
    const inboundsTabBtn = tabs.find((b) => b.text().includes('入站'));
    expect(domainsTabBtn).toBeDefined();
    expect(domainsTabBtn.text().trim()).toBe('域名与证书');

    // 点击顶栏 Tab 后才懒挂载 DomainsCertsTab 并请求接口
    await activateTab(domainsTabBtn);
    await flushPromises();
    await nextTick();

    expect(agentStore.activeMainTab).toBe('domains');
    expect(mockRequest.mock.calls.filter(([u]) => u === '/api/agent/cloudflare/config')).toHaveLength(1);
    expect(wrapper.text()).toContain('node1.example.com');

    // 切到其他 Tab 再切回，DOM 保活且不重复拉取 Cloudflare 配置
    await activateTab(hostsTabBtn);
    expect(agentStore.activeMainTab).toBe('hosts');
    await activateTab(domainsTabBtn);
    expect(agentStore.activeMainTab).toBe('domains');
    expect(mockRequest.mock.calls.filter(([u]) => u === '/api/agent/cloudflare/config')).toHaveLength(1);
    expect(wrapper.text()).toContain('node1.example.com');

    // 从入站编辑器触发 open-cloudflare-certs 时，直接切换到 domains 主 Tab + certs 子 Tab
    await activateTab(inboundsTabBtn);
    await wrapper.get('[data-testid="trigger-create-inbound"]').trigger('click');
    await flushPromises();
    await nextTick();
    await wrapper.get('[data-testid="trigger-open-cf-certs"]').trigger('click');
    await flushPromises();
    await nextTick();

    expect(agentStore.activeMainTab).toBe('domains');
    expect(agentStore.activeDomainsSubTab).toBe('certs');
    expect(wrapper.text()).toContain('Master 托管证书列表');
  });
});

// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { nextTick } from 'vue';
import { DOMWrapper, flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { createI18n } from '@/i18n/index.js';
import DomainsCertsTab from '@/components/agents/DomainsCertsTab.vue';
import AgentHubView from '@/views/AgentHubView.vue';
import { useAgentStore } from '@/stores/useAgentStore.js';
import { resetOverlayStack } from '@/components/ui/overlay-stack.js';

const { mockRequest, mockPush, mockShowToast, mockConfirmAction } = vi.hoisted(() => ({
  mockRequest: vi.fn(),
  mockPush: vi.fn(),
  mockShowToast: vi.fn(),
  mockConfirmAction: vi.fn(),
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

vi.mock('@/composables/useConfirm.js', () => ({
  confirmAction: (...args) => mockConfirmAction(...args),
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

const activateTab = async (tabButtonOrEl) => {
  const target = typeof tabButtonOrEl?.trigger === 'function' ? tabButtonOrEl : new DOMWrapper(tabButtonOrEl);
  await target.trigger('mousedown', { button: 0, ctrlKey: false });
  await target.trigger('click');
  await flushPromises();
  await nextTick();
};

const mountedWrappers = [];

const SAMPLE_WORKERS = [
  {
    id: 'w-1',
    name: 'Tokyo-01',
    publicHost: '1.2.3.4',
    online: true,
    certs: [
      {
        domain: 'local.example.org',
        dnsNames: ['local.example.org'],
        certFile: './certs/local.example.org/fullchain.pem',
        keyFile: './certs/local.example.org/privkey.pem',
        issuer: "Let's Encrypt",
        daysLeft: 45,
      },
    ],
  },
  {
    id: 'w-2',
    name: 'SG-02',
    publicHost: '5.6.7.8',
    online: false,
  },
];

const SAMPLE_CERTS = [
  {
    domain: 'example.com',
    domains: ['example.com', '*.example.com'],
    email: 'ops@example.com',
    issuer: "Let's Encrypt",
    notAfter: '2027-03-01T00:00:00Z',
    daysLeft: 60,
    method: 'dns-01',
    dnsProviderId: 'cf-1',
    dnsProviderName: '主账号 CF',
    autoRenew: true,
    lastError: 'cf timeout once',
    targetWorkerIds: ['w-1'],
  },
  {
    domain: 'custom.example.net',
    domains: ['custom.example.net'],
    issuer: 'ZeroSSL RSA',
    notAfter: '2027-06-01T00:00:00Z',
    daysLeft: 120,
    method: 'custom',
    autoRenew: false,
    targetWorkerIds: [],
  },
];

function createDefaultRouter({ hasCfToken = true, providers, certs = SAMPLE_CERTS } = {}) {
  const providerList = (
    providers ??
    (hasCfToken
      ? [
          {
            id: 'cf-1',
            name: '主账号 CF',
            type: 'cloudflare',
            isDefault: true,
            hasToken: true,
            tokenHint: 'tok••••11',
          },
        ]
      : [])
  ).map((p) => ({ ...p }));

  return (url, init) => {
    if (url === '/api/agent/config') {
      return Promise.resolve({
        success: true,
        config: { enabled: true, endpoint: 'http://127.0.0.1:18080', hasToken: true },
      });
    }
    if (url === '/api/agent/workers') {
      return Promise.resolve({ success: true, workers: SAMPLE_WORKERS });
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
      return Promise.resolve({ success: true, version: '1.0.0', workersOnline: 1, workersTotal: 2 });
    }
    if (url.endsWith('/outbounds')) return Promise.resolve({ success: true, outbounds: [] });
    if (url === '/api/agent/dns-providers') {
      if (init?.method === 'POST') {
        const body = JSON.parse(init.body || '{}');
        const created = {
          id: `cf-${providerList.length + 1}`,
          name: body.name || 'New CF',
          type: 'cloudflare',
          isDefault: Boolean(body.isDefault) || providerList.length === 0,
          hasToken: true,
          tokenHint: 'new••••99',
        };
        if (created.isDefault) {
          providerList.forEach((p) => {
            p.isDefault = false;
          });
        }
        providerList.push(created);
        return Promise.resolve({ success: true, provider: created, verified: true, status: 'active' });
      }
      return Promise.resolve({ success: true, providers: providerList.map((p) => ({ ...p })) });
    }
    if (url.startsWith('/api/agent/dns-providers/')) {
      const rest = url.slice('/api/agent/dns-providers/'.length);
      if (rest.endsWith('/test') && init?.method === 'POST') {
        return Promise.resolve({ success: true, zoneCount: 2, zones: ['example.com', 'example.org'] });
      }
      const id = decodeURIComponent(rest);
      if (init?.method === 'PUT') {
        const body = JSON.parse(init.body || '{}');
        const target = providerList.find((p) => p.id === id);
        if (target) {
          if (body.name) target.name = body.name;
          if (body.isDefault === true) {
            providerList.forEach((p) => {
              p.isDefault = p.id === id;
            });
          }
        }
        return Promise.resolve({ success: true, provider: target ? { ...target } : null });
      }
      if (init?.method === 'DELETE') {
        const idx = providerList.findIndex((p) => p.id === id);
        if (idx >= 0) providerList.splice(idx, 1);
        if (providerList.length > 0 && !providerList.some((p) => p.isDefault)) {
          providerList[0].isDefault = true;
        }
        return Promise.resolve({ success: true, id, detachedCerts: 0 });
      }
    }
    if (url === '/api/agent/cloudflare/config') {
      return Promise.resolve({ success: true, hasToken: providerList.length > 0 });
    }
    if (url.startsWith('/api/agent/cloudflare/zones/') && url.includes('/dns')) {
      if (!init?.method || init.method === 'GET') {
        const records = url.includes('providerId=cf-2')
          ? [{ id: 'rec-2', type: 'A', name: 'team.example.org', content: '9.9.9.9', ttl: 1, proxied: false }]
          : [{ id: 'rec-1', type: 'A', name: 'node1.example.com', content: '1.2.3.4', ttl: 1, proxied: false }];
        return Promise.resolve({ success: true, records });
      }
      return Promise.resolve({ success: true });
    }
    if (url.startsWith('/api/agent/cloudflare/zones')) {
      const zones = url.includes('providerId=cf-2')
        ? [{ id: 'zone-2', name: 'team.example.org', status: 'active' }]
        : [{ id: 'zone-1', name: 'example.com', status: 'active' }];
      return Promise.resolve({ success: true, zones });
    }
    if (url === '/api/agent/certs') {
      return Promise.resolve({ success: true, certs });
    }
    if (url === '/api/agent/certs/upload') {
      return Promise.resolve({
        success: true,
        cert: { domain: 'uploaded.example.com', method: 'custom', autoRenew: false, daysLeft: 90 },
      });
    }
    if (url.endsWith('/push')) {
      return Promise.resolve({ success: true, queuedCount: 1 });
    }
    if (url.endsWith('/renew')) {
      return Promise.resolve({ success: true, cert: certs[0], queuedCount: 1 });
    }
    return Promise.resolve({ success: true });
  };
}

describe('DomainsCertsTab 与 AgentHubView NPM 风格域名与证书管理', () => {
  const originalEventSource = globalThis.EventSource;

  beforeEach(() => {
    setActivePinia(createPinia());
    globalThis.EventSource = FakeEventSource;
    mockRequest.mockReset();
    mockRequest.mockImplementation(createDefaultRouter());
    mockPush.mockReset();
    mockShowToast.mockReset();
    mockConfirmAction.mockReset();
    mockConfirmAction.mockResolvedValue(true);
  });

  afterEach(() => {
    while (mountedWrappers.length > 0) {
      mountedWrappers.pop()?.unmount();
    }
    resetOverlayStack();
    document.body.innerHTML = '';
    globalThis.EventSource = originalEventSource;
    vi.restoreAllMocks();
    vi.clearAllMocks();
  });

  it('默认展示 TLS 证书列表并支持来源筛选、SAN 展示与上次续期报错回显，不再常驻表单', async () => {
    const wrapper = mount(DomainsCertsTab, {
      props: { workers: SAMPLE_WORKERS },
      attachTo: document.body,
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
      },
    });
    mountedWrappers.push(wrapper);

    await flushPromises();
    await nextTick();

    // 默认子 Tab 为 TLS 证书，主视图直接展示证书资产与列表（无常驻大表单）
    expect(wrapper.text()).toContain('TLS 证书 (3)');
    expect(wrapper.text()).toContain('example.com');
    expect(wrapper.text()).toContain('*.example.com');
    expect(wrapper.text()).toContain('cf timeout once');
    expect(wrapper.text()).toContain('custom.example.net');
    expect(wrapper.text()).toContain('local.example.org');
    expect(wrapper.text()).toContain('DNS 验证');
    expect(wrapper.text()).toContain('主账号 CF');
    expect(wrapper.text()).toContain('自定义证书');
    expect(wrapper.text()).toContain('节点本地');
    expect(wrapper.text()).not.toContain('一键绑定主机 DNS 解析');

    // 来源筛选生效
    const filterButtons = wrapper.findAll('[data-testid="cert-source-filters"] button');
    await filterButtons.find((b) => b.text().includes('自定义证书')).trigger('click');
    await nextTick();
    expect(wrapper.text()).toContain('custom.example.net');
    expect(wrapper.text()).not.toContain('local.example.org');
  });

  it('支持通过添加证书弹窗完成多域名 SAN DNS 验证、HTTP 验证与自定义 PEM 上传', async () => {
    const wrapper = mount(DomainsCertsTab, {
      props: { workers: SAMPLE_WORKERS },
      attachTo: document.body,
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
      },
    });
    mountedWrappers.push(wrapper);

    await flushPromises();
    await nextTick();

    // 1. 打开添加证书弹窗 -> 多域名 SAN DNS 验证签发
    await wrapper.get('[data-testid="add-cert-btn"]').trigger('click');
    await flushPromises();
    await nextTick();

    const domainsInput = document.body.querySelector('[data-testid="cert-dns-domains-input"]');
    expect(domainsInput).not.toBeNull();
    domainsInput.value = 'app.example.com, *.app.example.com';
    domainsInput.dispatchEvent(new Event('input'));
    await nextTick();

    await document.body.querySelector('[data-testid="cert-editor-submit"]').click();
    await flushPromises();

    expect(mockRequest).toHaveBeenCalledWith('/api/agent/certs', {
      method: 'POST',
      body: JSON.stringify({
        domain: 'app.example.com',
        domains: ['app.example.com', '*.app.example.com'],
        dnsProviderId: 'cf-1',
      }),
    });

    // 2. HTTP 验证节点本地签发
    await wrapper.get('[data-testid="add-cert-btn"]').trigger('click');
    await flushPromises();
    await nextTick();

    const methodBtns = [...document.body.querySelectorAll('[data-testid="cert-challenge-methods"] button')];
    methodBtns[1].click();
    await nextTick();

    const httpInput = document.body.querySelector('[data-testid="cert-http-domain-input"]');
    httpInput.value = 'http-node.example.com';
    httpInput.dispatchEvent(new Event('input'));
    await nextTick();

    await document.body.querySelector('[data-testid="cert-editor-submit"]').click();
    await flushPromises();

    expect(mockRequest).toHaveBeenCalledWith('/api/agent/workers/w-1/certs/issue', {
      method: 'POST',
      body: JSON.stringify({ domain: 'http-node.example.com' }),
    });

    // 3. 自定义证书 PEM 上传
    await wrapper.get('[data-testid="add-cert-btn"]').trigger('click');
    await flushPromises();
    await nextTick();

    const modeTabs = [...document.body.querySelectorAll('[data-testid="cert-editor-modes"] [role="tab"]')];
    await activateTab(modeTabs[1]);

    const pemInput = document.body.querySelector('[data-testid="cert-custom-pem-input"]');
    const keyInput = document.body.querySelector('[data-testid="cert-custom-key-input"]');
    pemInput.value = '-----BEGIN CERTIFICATE-----\nCERT\n-----END CERTIFICATE-----';
    pemInput.dispatchEvent(new Event('input'));
    keyInput.value = '-----BEGIN PRIVATE KEY-----\nKEY\n-----END PRIVATE KEY-----';
    keyInput.dispatchEvent(new Event('input'));
    await nextTick();

    await document.body.querySelector('[data-testid="cert-editor-submit"]').click();
    await flushPromises();

    expect(mockRequest).toHaveBeenCalledWith('/api/agent/certs/upload', {
      method: 'POST',
      body: JSON.stringify({
        certPem: '-----BEGIN CERTIFICATE-----\nCERT\n-----END CERTIFICATE-----',
        keyPem: '-----BEGIN PRIVATE KEY-----\nKEY\n-----END PRIVATE KEY-----',
      }),
    });
  });

  it('支持证书分发弹窗、立即续期、确认删除与 DNS 解析列表弹窗交互', async () => {
    const wrapper = mount(DomainsCertsTab, {
      props: { workers: SAMPLE_WORKERS },
      attachTo: document.body,
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
      },
    });
    mountedWrappers.push(wrapper);

    await flushPromises();
    await nextTick();

    // 打开分发弹窗并提交推送所选主机
    const pushBtn = wrapper.findAll('button').find((b) => b.text().trim() === '分发');
    await pushBtn.trigger('click');
    await flushPromises();
    await nextTick();

    await document.body.querySelector('[data-testid="cert-push-submit"]').click();
    await flushPromises();

    expect(mockRequest).toHaveBeenCalledWith('/api/agent/certs/example.com/push', {
      method: 'POST',
      body: JSON.stringify({ workerIds: ['w-1'] }),
    });

    // 移动端行按钮触发立即续期与删除
    const renewBtn = wrapper.findAll('.md\\:hidden button').find((b) => b.text().trim() === '立即续期');
    await renewBtn.trigger('click');
    await flushPromises();
    expect(mockRequest).toHaveBeenCalledWith('/api/agent/certs/example.com/renew', {
      method: 'POST',
      body: JSON.stringify({}),
    });

    const delBtn = wrapper.findAll('.md\\:hidden button').find((b) => b.text().trim() === '删除');
    await delBtn.trigger('click');
    await flushPromises();
    expect(mockConfirmAction).toHaveBeenCalledTimes(1);
    expect(mockRequest).toHaveBeenCalledWith('/api/agent/certs/example.com', { method: 'DELETE' });

    // 切换至 DNS 解析子 Tab 并验证统一紧凑表格列表与快捷绑定弹窗（无冗余 CF 状态徽标）
    await activateTab(wrapper.findAll('[data-testid="domains-subtabs"] [role="tab"]')[1]);

    expect(wrapper.text()).not.toContain('CF 凭据已就绪');
    expect(wrapper.find('[data-testid="dns-records-table"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="dns-records-table"]').text()).toContain('node1.example.com');
    await wrapper.get('[data-testid="dns-quick-bind-btn"]').trigger('click');
    await flushPromises();
    await nextTick();

    await document.body.querySelector('[data-testid="dns-modal-submit"]').click();
    await flushPromises();

    expect(mockRequest).toHaveBeenCalledWith('/api/agent/cloudflare/zones/zone-1/dns?providerId=cf-1', {
      method: 'POST',
      body: JSON.stringify({
        type: 'A',
        name: 'example.com',
        content: '1.2.3.4',
        ttl: 1,
        proxied: false,
      }),
    });
  });

  it('支持多 Cloudflare 凭据管理、弹窗内嵌管理并按凭据签发与切换 DNS 解析', async () => {
    const wrapper = mount(DomainsCertsTab, {
      props: { workers: SAMPLE_WORKERS },
      attachTo: document.body,
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
      },
    });
    mountedWrappers.push(wrapper);

    await flushPromises();
    await nextTick();

    // 1. 打开凭据管理弹窗，测试现有凭据并添加第二个 Cloudflare 账号
    await wrapper.get('[data-testid="manage-dns-providers-btn"]').trigger('click');
    await flushPromises();
    await nextTick();

    expect(document.body.textContent).toContain('主账号 CF');
    expect(document.body.textContent).toContain('tok••••11');

    document.body.querySelector('[data-testid="dns-provider-test-btn"]').click();
    await flushPromises();
    expect(mockRequest).toHaveBeenCalledWith('/api/agent/dns-providers/cf-1/test', {
      method: 'POST',
      body: JSON.stringify({}),
    });

    document.body.querySelector('[data-testid="dns-provider-add-btn"]').click();
    await nextTick();

    const nameInput = document.body.querySelector('[data-testid="dns-provider-name-input"]');
    const tokenInput = document.body.querySelector('[data-testid="dns-provider-token-input"]');
    nameInput.value = 'Team CF';
    nameInput.dispatchEvent(new Event('input'));
    tokenInput.value = 'cf-team-secret-token-8888';
    tokenInput.dispatchEvent(new Event('input'));
    await nextTick();

    document.body.querySelector('[data-testid="dns-provider-submit-btn"]').click();
    await flushPromises();
    await nextTick();

    expect(mockRequest).toHaveBeenCalledWith('/api/agent/dns-providers', {
      method: 'POST',
      body: JSON.stringify({
        name: 'Team CF',
        type: 'cloudflare',
        isDefault: false,
        apiToken: 'cf-team-secret-token-8888',
      }),
    });

    // 将第二个凭据设为默认
    document.body.querySelector('[data-testid="dns-provider-default-btn"]').click();
    await flushPromises();
    await nextTick();
    expect(mockRequest).toHaveBeenCalledWith('/api/agent/dns-providers/cf-2', {
      method: 'PUT',
      body: JSON.stringify({ isDefault: true }),
    });

    // 关闭凭据弹窗
    const closeBtn = [...document.body.querySelectorAll('button')].find((b) => b.textContent?.trim() === '关闭');
    closeBtn.click();
    await nextTick();

    // 2. 通过添加证书弹窗发起签发（默认使用新的默认凭据 cf-2，不再重复显示内联管理入口）
    await wrapper.get('[data-testid="add-cert-btn"]').trigger('click');
    await flushPromises();
    await nextTick();

    expect(document.body.querySelector('[data-testid="cert-manage-providers-btn"]')).toBeNull();
    const domainsInput = document.body.querySelector('[data-testid="cert-dns-domains-input"]');
    domainsInput.value = 'team.example.org';
    domainsInput.dispatchEvent(new Event('input'));
    await nextTick();

    document.body.querySelector('[data-testid="cert-editor-submit"]').click();
    await flushPromises();
    expect(mockRequest).toHaveBeenCalledWith('/api/agent/certs', {
      method: 'POST',
      body: JSON.stringify({
        domain: 'team.example.org',
        domains: ['team.example.org'],
        dnsProviderId: 'cf-2',
      }),
    });

    // 3. 多凭据状态下 DNS 解析子 Tab 展示凭据切换器并按选定凭据查询 Zone
    await activateTab(wrapper.findAll('[data-testid="domains-subtabs"] [role="tab"]')[1]);

    const providerSelectTrigger = wrapper.get('[data-testid="dns-provider-select"]');
    await providerSelectTrigger.trigger('pointerdown', { button: 0, ctrlKey: false });
    await flushPromises();
    await nextTick();
    const teamOption = [...document.body.querySelectorAll('[role="option"]')].find((el) =>
      el.textContent?.includes('Team CF'),
    );
    expect(teamOption).toBeDefined();
    teamOption.click();
    await flushPromises();
    await nextTick();

    expect(mockRequest).toHaveBeenCalledWith('/api/agent/cloudflare/zones?providerId=cf-2');
    expect(wrapper.text()).toContain('team.example.org');

    // 删除 cf-2 后回退到 cf-1
    await wrapper.get('[data-testid="manage-dns-providers-btn"]').trigger('click');
    await flushPromises();
    await nextTick();
    const teamRow = [...document.body.querySelectorAll('[data-testid="dns-providers-list"] > div')].find((row) =>
      row.textContent?.includes('Team CF'),
    );
    expect(teamRow).toBeDefined();
    teamRow.querySelector('[data-testid="dns-provider-delete-btn"]').click();
    await flushPromises();
    expect(mockRequest).toHaveBeenCalledWith('/api/agent/dns-providers/cf-2', { method: 'DELETE' });
  });

  it('未配置 CF 凭据时可在当前页及签发弹窗内叠加添加 Cloudflare 凭据（无需跳转系统设置）', async () => {
    mockRequest.mockImplementation(createDefaultRouter({ hasCfToken: false, certs: [] }));

    const wrapper = mount(DomainsCertsTab, {
      props: { workers: [] },
      attachTo: document.body,
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
      },
    });
    mountedWrappers.push(wrapper);

    await flushPromises();
    await nextTick();

    // 1. 添加证书弹窗内未配置凭据时显示「添加 Cloudflare 凭据」，可叠加弹窗添加并自动选中返回
    await wrapper.get('[data-testid="add-cert-btn"]').trigger('click');
    await flushPromises();
    await nextTick();

    const certAddProvBtn = document.body.querySelector('[data-testid="cert-add-provider-btn"]');
    expect(certAddProvBtn).not.toBeNull();
    certAddProvBtn.click();
    await flushPromises();
    await nextTick();

    const nameInput = document.body.querySelector('[data-testid="dns-provider-name-input"]');
    const tokenInput = document.body.querySelector('[data-testid="dns-provider-token-input"]');
    nameInput.value = 'Stacked CF';
    nameInput.dispatchEvent(new Event('input'));
    tokenInput.value = 'cf-stacked-token-7777';
    tokenInput.dispatchEvent(new Event('input'));
    await nextTick();

    document.body.querySelector('[data-testid="dns-provider-submit-btn"]').click();
    await flushPromises();
    await nextTick();

    const innerCloseBtn = [...document.body.querySelectorAll('[role="dialog"] button')]
      .reverse()
      .find((b) => b.textContent?.trim() === '关闭');
    innerCloseBtn.click();
    await nextTick();

    expect(document.body.querySelector('[data-testid="cert-provider-select"]')).not.toBeNull();
    const cancelBtn = [...document.body.querySelectorAll('[role="dialog"] button')].find(
      (b) => b.textContent?.trim() === '取消',
    );
    cancelBtn.click();
    await nextTick();

    // 2. 删除回到空状态后切换到 DNS 解析子 Tab，仅保留就地「添加 Cloudflare 凭据」按钮，无系统设置跳转按钮
    mockRequest.mockImplementation(createDefaultRouter({ hasCfToken: false, certs: [] }));
    await wrapper.vm.refresh();
    await flushPromises();
    await activateTab(wrapper.findAll('[data-testid="domains-subtabs"] [role="tab"]')[1]);

    expect(wrapper.findAll('button').some((b) => b.text().includes('前往设置配置 CF 凭据'))).toBe(false);
    const addProvBtn = wrapper.findAll('button').find((b) => b.text().includes('添加 Cloudflare 凭据'));
    expect(addProvBtn).toBeDefined();
    await addProvBtn.trigger('click');
    await flushPromises();
    await nextTick();
    expect(document.body.querySelector('[data-testid="dns-provider-form"]')).not.toBeNull();
  });

  it('AgentHubView 将域名与证书渲染为独立顶栏 Tab，支持懒加载、切页保活与从入站弹窗跳转至 certs 子 Tab', async () => {
    const pinia = createPinia();
    setActivePinia(pinia);
    const agentStore = useAgentStore();

    const wrapper = mount(AgentHubView, {
      attachTo: document.body,
      global: {
        plugins: [pinia, createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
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
    expect(mockRequest.mock.calls.some(([u]) => u === '/api/agent/dns-providers')).toBe(false);
    expect(mockRequest.mock.calls.some(([u]) => u === '/api/agent/certs')).toBe(false);

    const tabs = wrapper.findAll('[role="tab"]');
    const domainsTabBtn = tabs.find((b) => b.text().includes('域名与证书'));
    const hostsTabBtn = tabs.find((b) => b.text().includes('主机'));
    const inboundsTabBtn = tabs.find((b) => b.text().includes('入站'));
    expect(domainsTabBtn).toBeDefined();
    expect(domainsTabBtn.text().trim()).toBe('域名与证书');

    // 点击顶栏 Tab 后懒挂载 DomainsCertsTab，默认停留在 TLS 证书子 Tab
    await activateTab(domainsTabBtn);
    await flushPromises();
    await nextTick();

    expect(agentStore.activeMainTab).toBe('domains');
    expect(agentStore.activeDomainsSubTab).toBe('certs');
    expect(mockRequest.mock.calls.filter(([u]) => u === '/api/agent/dns-providers')).toHaveLength(1);
    expect(wrapper.text()).toContain('custom.example.net');

    // 切到其他 Tab 再切回，DOM 保活且不重复拉取 Cloudflare 凭据
    await activateTab(hostsTabBtn);
    expect(agentStore.activeMainTab).toBe('hosts');
    await activateTab(domainsTabBtn);
    expect(agentStore.activeMainTab).toBe('domains');
    expect(mockRequest.mock.calls.filter(([u]) => u === '/api/agent/dns-providers')).toHaveLength(1);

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
    expect(wrapper.text()).toContain('添加证书');
  });
});

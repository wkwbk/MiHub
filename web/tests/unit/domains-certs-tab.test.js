import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createPinia, getActivePinia, setActivePinia } from 'pinia';
import { nextTick } from 'vue';
import { DOMWrapper, flushPromises } from '@vue/test-utils';
import DomainsCertsTab from '@/components/agents/DomainsCertsTab.vue';
import AgentHubView from '@/views/AgentHubView.vue';
import { useAgentStore } from '@/stores/useAgentStore.js';
import { resetOverlayStack } from '@/components/ui/overlay-stack.js';
import { mountWithPlugins } from '../helpers/mount.js';
import { OVERLAY_STUBS } from '../helpers/stubs.js';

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
vi.mock('@/components/agents/InboundListTab.vue', () => ({
  default: { name: 'InboundListTab', template: '<div />' },
}));
vi.mock('@/components/agents/HostOverridesTab.vue', () => ({
  default: { name: 'HostOverridesTab', template: '<div />' },
}));
vi.mock('@/components/agents/GlobalOutboundsTab.vue', () => ({
  default: { name: 'GlobalOutboundsTab', template: '<div />' },
}));
vi.mock('@/components/agents/RoutingProfilesTab.vue', () => ({
  default: { name: 'RoutingProfilesTab', template: '<div />' },
}));
vi.mock('@/components/agents/BalancersPanel.vue', () => ({
  default: { name: 'BalancersPanel', template: '<div />' },
}));
vi.mock('@/components/agents/modals/InboundEditorModal.vue', () => ({
  default: { name: 'InboundEditorModal', template: '<div />' },
}));

class FakeWebSocket {
  constructor() {
    this.onmessage = null;
    this.onerror = null;
    this.onclose = null;
  }
  close() {}
}

const mountDomainsTab = (workers = SAMPLE_WORKERS, extraProps = {}) =>
  mountWithPlugins(DomainsCertsTab, {
    pinia: false,
    attachTo: document.body,
    props: { workers, ...extraProps },
  }).wrapper;

const selectDropdownOption = async (wrapper, triggerTestId, optionText) => {
  await wrapper.get(`[data-testid="${triggerTestId}"]`).trigger('pointerdown', { button: 0, ctrlKey: false });
  await flushPromises();
  await nextTick();
  const option = [...document.body.querySelectorAll('[role="option"]')].find((el) =>
    el.textContent?.includes(optionText),
  );
  expect(option).toBeDefined();
  option.click();
  await flushPromises();
  await nextTick();
};

const openOverflowMenu = async (wrapper, triggerTestId) => {
  const trigger = wrapper.get(`[data-testid="${triggerTestId}"]`);
  await trigger.trigger('pointerdown', { button: 0, ctrlKey: false });
  await trigger.trigger('click');
  await flushPromises();
  await nextTick();
};

const clickOverflowMenuItem = async (wrapper, triggerTestId, itemTestId) => {
  await openOverflowMenu(wrapper, triggerTestId);
  const item = document.body.querySelector(`[data-testid="${itemTestId}"]`);
  expect(item).not.toBeNull();
  await new DOMWrapper(item).trigger('click');
  await flushPromises();
  await nextTick();
};

const activateTab = async (tabButtonOrEl) => {
  const target = typeof tabButtonOrEl?.trigger === 'function' ? tabButtonOrEl : new DOMWrapper(tabButtonOrEl);
  await target.trigger('mousedown', { button: 0, ctrlKey: false });
  await target.trigger('click');
  await flushPromises();
  await nextTick();
};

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
        keyType: 'ecdsa384',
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
    keyType: 'ecdsa256',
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
    keyType: 'rsa2048',
    issuer: 'ZeroSSL RSA',
    notAfter: '2027-06-01T00:00:00Z',
    daysLeft: 120,
    method: 'custom',
    autoRenew: false,
    targetWorkerIds: [],
  },
];

function createDefaultRouter({ hasDnsProviders = true, providers, certs = SAMPLE_CERTS, dnsRecords } = {}) {
  const dnsRecordList = Array.isArray(dnsRecords) ? dnsRecords.map((r) => ({ ...r })) : null;
  const providerList = (
    providers ??
    (hasDnsProviders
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
    if (url.startsWith('/api/agent/dns/zones/') && url.includes('/dns/export')) {
      return Promise.resolve({
        success: true,
        content: 'example.com.\t1\tIN\tA\t1.2.3.4\n',
      });
    }
    if (url.startsWith('/api/agent/dns/zones/') && url.includes('/dns/import')) {
      if (init?.method === 'POST') {
        const body = JSON.parse(init.body || '{}');
        if (dnsRecordList) {
          dnsRecordList.push({
            id: `rec-imp-${dnsRecordList.length + 1}`,
            type: 'A',
            name: 'www.example.com',
            content: '9.9.9.9',
            ttl: 300,
            proxied: Boolean(body.proxied),
          });
        }
        return Promise.resolve({
          success: true,
          recsAdded: 2,
          totalRecordsParsed: 2,
        });
      }
    }
    if (url.startsWith('/api/agent/dns/zones/') && url.includes('/dns/batch')) {
      if (init?.method === 'POST') {
        const body = JSON.parse(init.body || '{}');
        const ids = Array.isArray(body.ids) ? body.ids : [];
        if (dnsRecordList) {
          if (body.action === 'delete') {
            for (let i = dnsRecordList.length - 1; i >= 0; i -= 1) {
              if (ids.includes(dnsRecordList[i].id)) dnsRecordList.splice(i, 1);
            }
          } else if (body.action === 'proxy_on' || body.action === 'proxy_off') {
            const nextProxied = body.action === 'proxy_on';
            dnsRecordList.forEach((rec) => {
              if (ids.includes(rec.id)) rec.proxied = nextProxied;
            });
          } else if (body.action === 'set_ttl') {
            dnsRecordList.forEach((rec) => {
              if (ids.includes(rec.id)) rec.ttl = body.ttl;
            });
          }
        }
        return Promise.resolve({ success: true, action: body.action, processed: ids.length });
      }
    }
    if (url.startsWith('/api/agent/dns/zones/') && url.includes('/dns')) {
      if (!init?.method || init.method === 'GET') {
        if (dnsRecordList) {
          return Promise.resolve({ success: true, records: dnsRecordList.map((r) => ({ ...r })) });
        }
        const records = url.includes('providerId=cf-2')
          ? [{ id: 'rec-2', type: 'A', name: 'team.example.org', content: '9.9.9.9', ttl: 1, proxied: false }]
          : [{ id: 'rec-1', type: 'A', name: 'node1.example.com', content: '1.2.3.4', ttl: 1, proxied: false }];
        return Promise.resolve({ success: true, records });
      }
      if (init.method === 'PUT') {
        const body = JSON.parse(init.body || '{}');
        const idPart = url.split('/dns/').pop()?.split('?')[0] || '';
        const target = dnsRecordList?.find((r) => r.id === idPart);
        if (target) {
          Object.assign(target, body);
        }
        return Promise.resolve({ success: true, record: target ? { ...target } : body });
      }
      if (init.method === 'POST') {
        const body = JSON.parse(init.body || '{}');
        const created = { id: `rec-${(dnsRecordList?.length ?? 0) + 10}`, ...body };
        dnsRecordList?.push(created);
        return Promise.resolve({ success: true, record: created });
      }
      return Promise.resolve({ success: true });
    }
    if (url.startsWith('/api/agent/dns/zones')) {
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
  const originalWebSocket = globalThis.WebSocket;

  beforeEach(() => {
    sessionStorage.clear();
    setActivePinia(createPinia());
    globalThis.WebSocket = FakeWebSocket;
    mockRequest.mockReset();
    mockRequest.mockImplementation(createDefaultRouter());
    mockPush.mockReset();
    mockShowToast.mockReset();
    mockConfirmAction.mockReset();
    mockConfirmAction.mockResolvedValue(true);
    localStorage.removeItem('mihub_cf_dns_visible_columns');
  });

  afterEach(() => {
    if (getActivePinia()) {
      useAgentStore().stopEventStream();
    }
    resetOverlayStack();
    sessionStorage.clear();
    globalThis.WebSocket = originalWebSocket;
    vi.restoreAllMocks();
    vi.clearAllMocks();
  });

  it('默认展示 TLS 证书列表并支持来源筛选、SAN 展示与上次续期报错回显，不再常驻表单', async () => {
    const wrapper = mountDomainsTab();

    await flushPromises();
    await nextTick();

    // 默认子 Tab 为 TLS 证书，主视图直接展示证书资产与列表（无常驻大表单）
    expect(wrapper.text()).toContain('TLS 证书');
    expect(wrapper.text()).not.toContain('TLS 证书 (3)');
    expect(wrapper.text()).toContain('example.com');
    expect(wrapper.text()).toContain('*.example.com');
    expect(wrapper.text()).toContain('cf timeout once');
    expect(wrapper.text()).toContain('custom.example.net');
    expect(wrapper.text()).toContain('local.example.org');
    expect(wrapper.text()).toContain('DNS 验证');
    expect(wrapper.text()).toContain('主账号 CF');
    expect(wrapper.text()).toContain('自定义证书');
    expect(wrapper.text()).toContain('节点本地');
    expect(wrapper.text()).not.toContain('一键绑定服务器 DNS 解析');

    // 来源筛选生效
    const filterButtons = wrapper.findAll('[data-testid="cert-source-filters"] button');
    await filterButtons.find((b) => b.text().includes('自定义证书')).trigger('click');
    await nextTick();
    expect(wrapper.text()).toContain('custom.example.net');
    expect(wrapper.text()).not.toContain('local.example.org');
  });

  it('支持通过添加证书弹窗完成多域名 SAN DNS 验证、HTTP 验证与自定义 PEM 上传', async () => {
    const wrapper = mountDomainsTab();

    await flushPromises();
    await nextTick();

    // 1. 打开添加证书弹窗 -> 多域名 SAN DNS 验证签发
    await wrapper.get('[data-testid="add-cert-btn"]').trigger('click');
    await vi.dynamicImportSettled();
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
        keyType: 'ecdsa256',
        autoRenew: true,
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
      body: JSON.stringify({ domain: 'http-node.example.com', keyType: 'ecdsa256' }),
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
    const wrapper = mountDomainsTab();

    await flushPromises();
    await nextTick();

    // 打开分发弹窗并提交推送所选主机
    const pushBtn = wrapper.findAll('button').find((b) => b.text().trim() === '分发');
    await pushBtn.trigger('click');
    await vi.dynamicImportSettled();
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

    // 切换至 DNS 解析模式并验证统一紧凑表格列表与快捷绑定弹窗（无冗余 CF 状态徽标）
    await wrapper.setProps({ subTab: 'dns' });
    await flushPromises();
    await nextTick();

    expect(wrapper.text()).not.toContain('DNS 凭据已就绪');
    expect(wrapper.find('[data-testid="dns-records-table"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="dns-records-table"]').text()).toContain('node1.example.com');
    await wrapper.get('[data-testid="dns-quick-bind-btn"]').trigger('click');
    await vi.dynamicImportSettled();
    await flushPromises();
    await nextTick();

    await document.body.querySelector('[data-testid="dns-modal-submit"]').click();
    await flushPromises();

    expect(mockRequest).toHaveBeenCalledWith('/api/agent/dns/zones/zone-1/dns/upsert?providerId=cf-1', {
      method: 'POST',
      body: JSON.stringify({
        type: 'A',
        name: 'example.com',
        content: '1.2.3.4',
        ttl: 1,
        proxied: false,
        workerId: 'w-1',
        syncWorkerPublicHost: true,
        enableDdns: false,
      }),
    });
  });

  it('支持多 Cloudflare 凭据切换、按凭据签发证书，并通过设置页单一入口管理凭据', async () => {
    mockRequest.mockImplementation(
      createDefaultRouter({
        providers: [
          {
            id: 'cf-1',
            name: '主账号 CF',
            type: 'cloudflare',
            isDefault: false,
            hasToken: true,
            tokenHint: 'tok••••11',
          },
          {
            id: 'cf-2',
            name: 'Team CF',
            type: 'cloudflare',
            isDefault: true,
            hasToken: true,
            tokenHint: 'tok••••22',
          },
        ],
      }),
    );

    const wrapper = mountDomainsTab();

    await flushPromises();
    await nextTick();

    // 1. 右上角更多菜单中的凭据入口直接跳转系统设置页的 DNS 服务商凭据锚点（不再页内重复弹窗）
    await openOverflowMenu(wrapper, 'certs-more-actions-trigger');
    const manageProvidersItem = document.body.querySelector('[data-testid="manage-dns-providers-btn"]');
    expect(manageProvidersItem).not.toBeNull();
    expect(manageProvidersItem.textContent).toContain('DNS 凭据 (2)');
    await new DOMWrapper(manageProvidersItem).trigger('click');
    await flushPromises();
    await nextTick();
    expect(mockPush).toHaveBeenCalledWith({
      path: '/panel/settings',
      query: { tab: 'service', focus: 'dns' },
    });

    // 2. 通过添加证书弹窗发起签发（默认使用默认凭据 cf-2，不再重复显示内联管理入口）
    await wrapper.get('[data-testid="add-cert-btn"]').trigger('click');
    await vi.dynamicImportSettled();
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
        keyType: 'ecdsa256',
        autoRenew: true,
      }),
    });

    // 3. 多凭据状态下 DNS 解析模式展示凭据切换器并按选定凭据查询 Zone
    await wrapper.setProps({ subTab: 'dns' });
    await flushPromises();
    await nextTick();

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

    expect(mockRequest).toHaveBeenCalledWith('/api/agent/dns/zones?providerId=cf-2');
    expect(wrapper.text()).toContain('team.example.org');
  });

  it('未配置 DNS 凭据时在签发弹窗与 DNS 空状态均只保留单一设置跳转入口', async () => {
    mockRequest.mockImplementation(createDefaultRouter({ hasDnsProviders: false, certs: [] }));

    const wrapper = mountDomainsTab([]);

    await flushPromises();
    await nextTick();

    // 1. 0 张证书时不渲染顶部搜索栏和重复添加按钮，仅在空状态展示单一添加证书按钮
    expect(wrapper.findAll('[data-testid="add-cert-btn"]')).toHaveLength(1);
    expect(wrapper.find('input[type="text"]').exists()).toBe(false);

    // 添加证书弹窗内未配置 DNS 凭据时：收起不可提交的 DNS 表单与提交按钮，支持一键切换 HTTP / 自定义模式，或前往设置配置
    await wrapper.get('[data-testid="add-cert-btn"]').trigger('click');
    await vi.dynamicImportSettled();
    await flushPromises();
    await nextTick();

    expect(document.body.querySelector('[data-testid="cert-dns-unconfigured-card"]')).not.toBeNull();
    expect(document.body.querySelector('[data-testid="cert-dns-domains-input"]')).toBeNull();
    expect(document.body.querySelector('[data-testid="cert-editor-submit"]')).toBeNull();

    document.body.querySelector('[data-testid="cert-switch-http-btn"]').click();
    await nextTick();
    expect(document.body.querySelector('[data-testid="cert-http-domain-input"]')).not.toBeNull();
    expect(document.body.querySelector('[data-testid="cert-editor-submit"]')).not.toBeNull();

    const dnsMethodBtn = document.body.querySelector('[data-testid="cert-challenge-methods"] button');
    dnsMethodBtn.click();
    await nextTick();
    document.body.querySelector('[data-testid="cert-switch-custom-btn"]').click();
    await nextTick();
    expect(document.body.querySelector('[data-testid="cert-custom-pem-input"]')).not.toBeNull();

    const autoModeTab = document.body.querySelector('[data-testid="cert-editor-modes"] [role="tab"]');
    await activateTab(autoModeTab);

    const certAddProvBtn = document.body.querySelector('[data-testid="cert-add-provider-btn"]');
    expect(certAddProvBtn).not.toBeNull();
    expect(certAddProvBtn.textContent).toContain('前往设置配置 DNS 凭据');
    certAddProvBtn.click();
    await flushPromises();
    await nextTick();
    expect(mockPush).toHaveBeenCalledWith({
      path: '/panel/settings',
      query: { tab: 'service', focus: 'dns' },
    });

    // 2. 切换到 DNS 解析模式空状态时顶部栏固定展示「配置 DNS 凭据」，下方仅展示居中空状态
    mockPush.mockClear();
    await wrapper.setProps({ subTab: 'dns' });
    await flushPromises();
    await nextTick();

    expect(wrapper.find('[data-testid="dns-empty-unconfigured"]').exists()).toBe(true);
    const topManageBtn = wrapper.get('[data-testid="manage-dns-providers-btn"]');
    expect(topManageBtn.text()).toContain('配置 DNS 凭据');
    await topManageBtn.trigger('click');
    expect(mockPush).toHaveBeenCalledWith({
      path: '/panel/settings',
      query: { tab: 'service', focus: 'dns' },
    });
  });

  it('AgentHubView 将 TLS 证书与 DNS 解析渲染为独立顶栏 Tab 并支持懒加载与共享缓存保活', async () => {
    const { wrapper } = mountWithPlugins(AgentHubView, {
      attachTo: document.body,
      stubs: {
        ...OVERLAY_STUBS,
        HostSidebar: true,
        HostTelemetryBar: true,
        HostOverviewCard: true,
        InboundListTab: true,
        HostOverridesTab: true,
        GlobalOutboundsTab: true,
        RoutingProfilesTab: true,
        BalancersPanel: true,
        InboundEditorModal: true,
        InboundTemplateModal: true,
        HostOverrideModal: true,
        GlobalOutboundModal: true,
        RoutingProfileEditorModal: true,
        BalancerEditorModal: true,
        OnboardHostModal: true,
        WorkerLogsModal: true,
        MasterOpsModals: true,
        HostNetDiagCard: true,
        QRCodeModal: true,
      },
    });
    const agentStore = useAgentStore();

    await flushPromises();
    await nextTick();

    // 在 hosts Tab 时不会提前请求 Cloudflare 与证书接口
    expect(mockRequest.mock.calls.some(([u]) => u === '/api/agent/dns-providers')).toBe(false);
    expect(mockRequest.mock.calls.some(([u]) => u === '/api/agent/certs')).toBe(false);

    const tabs = wrapper.findAll('[role="tab"]');
    const certsTabBtn = tabs.find((b) => b.text().includes('TLS 证书'));
    const dnsTabBtn = tabs.find((b) => b.text().includes('DNS 解析'));
    const hostsTabBtn = tabs.find((b) => b.text().includes('服务器'));
    expect(certsTabBtn).toBeDefined();
    expect(certsTabBtn.text().trim()).toBe('TLS 证书');
    expect(dnsTabBtn).toBeDefined();
    expect(dnsTabBtn.text().trim()).toBe('DNS 解析');
    expect(hostsTabBtn).toBeDefined();
    expect(hostsTabBtn.text().trim()).toBe('服务器');

    // 点击顶栏 TLS 证书 Tab 后懒挂载 DomainsCertsTab
    await activateTab(certsTabBtn);
    await flushPromises();
    await nextTick();

    expect(agentStore.activeMainTab).toBe('certs');
    expect(mockRequest.mock.calls.filter(([u]) => u === '/api/agent/dns-providers')).toHaveLength(1);
    expect(wrapper.text()).toContain('custom.example.net');

    // 切到 DNS 解析 Tab 时共享同一挂载实例与 SWR 缓存，不重复拉取凭据
    await activateTab(dnsTabBtn);
    expect(agentStore.activeMainTab).toBe('dns');
    expect(wrapper.find('[data-testid="dns-records-table"]').exists()).toBe(true);
    expect(mockRequest.mock.calls.filter(([u]) => u === '/api/agent/dns-providers')).toHaveLength(1);

    // 切到其他 Tab 再切回，SWR 缓存生效不重复拉取 Cloudflare 凭据
    await activateTab(hostsTabBtn);
    expect(agentStore.activeMainTab).toBe('hosts');
    await activateTab(certsTabBtn);
    expect(agentStore.activeMainTab).toBe('certs');
    expect(mockRequest.mock.calls.filter(([u]) => u === '/api/agent/dns-providers')).toHaveLength(1);
  });

  it('支持 Checkbox 多选、Shift 区间连选/反选及批量 DNS 操作', async () => {
    const sampleDnsRecords = [
      { id: 'rec-0', type: 'A', name: 'r0.example.com', content: '1.1.1.0', ttl: 1, proxied: false },
      { id: 'rec-1', type: 'A', name: 'r1.example.com', content: '1.1.1.1', ttl: 1, proxied: false },
      { id: 'rec-2', type: 'AAAA', name: 'r2.example.com', content: '2001:db8::2', ttl: 1, proxied: true },
      { id: 'rec-3', type: 'TXT', name: '_txt.example.com', content: 'v=spf1 ~all', ttl: 120, proxied: false },
      { id: 'rec-4', type: 'CNAME', name: 'r4.example.com', content: 'target.example.com', ttl: 1, proxied: false },
    ];
    mockRequest.mockImplementation(createDefaultRouter({ dnsRecords: sampleDnsRecords }));

    const wrapper = mountDomainsTab();

    await flushPromises();
    await nextTick();

    // 切换到 DNS 解析模式
    await wrapper.setProps({ subTab: 'dns' });
    await flushPromises();
    await nextTick();
    expect(wrapper.find('[data-testid="dns-batch-bar"]').exists()).toBe(false);

    // 1. 先点第 1 行 checkbox，再 Shift+Click 第 4 行行体，选中 [1..4]，保留第 0 行未选中
    await wrapper.get('[data-testid="dns-row-checkbox-rec-1"]').trigger('click');
    expect(wrapper.get('[data-testid="dns-batch-count"]').text()).toBe('已选 1 条');

    await wrapper.get('[data-testid="dns-record-row-rec-4"]').trigger('click', { shiftKey: true });
    expect(wrapper.get('[data-testid="dns-batch-count"]').text()).toBe('已选 4 条');
    expect(wrapper.get('[data-testid="dns-row-checkbox-rec-0"]').attributes('aria-checked')).toBe('false');
    expect(wrapper.get('[data-testid="dns-row-checkbox-rec-1"]').attributes('aria-checked')).toBe('true');
    expect(wrapper.get('[data-testid="dns-row-checkbox-rec-2"]').attributes('aria-checked')).toBe('true');
    expect(wrapper.get('[data-testid="dns-row-checkbox-rec-3"]').attributes('aria-checked')).toBe('true');
    expect(wrapper.get('[data-testid="dns-row-checkbox-rec-4"]').attributes('aria-checked')).toBe('true');

    // 2. 批量开启代理：自动跳过 TXT (rec-3)
    await wrapper.get('[data-testid="dns-batch-proxy-on"]').trigger('click');
    await flushPromises();
    await nextTick();

    expect(mockRequest).toHaveBeenCalledWith('/api/agent/dns/zones/zone-1/dns/batch?providerId=cf-1', {
      method: 'POST',
      body: JSON.stringify({
        action: 'proxy_on',
        ids: ['rec-1', 'rec-2', 'rec-4'],
      }),
    });
    const flashEvents = wrapper.emitted('flash') || [];
    expect(flashEvents[flashEvents.length - 1]).toEqual([
      '已为 3 条记录开启 Cloudflare 代理（已跳过 1 条不支持代理的记录）',
    ]);
    expect(wrapper.find('[data-testid="dns-batch-bar"]').exists()).toBe(false);

    // 3. 全选后反选 rec-1，再 Shift+Click rec-4 checkbox，取消选中 [1..4]，仅保留 rec-0
    await wrapper.get('[data-testid="dns-select-all-checkbox"]').trigger('click');
    expect(wrapper.get('[data-testid="dns-batch-count"]').text()).toBe('已选 5 条');

    await wrapper.get('[data-testid="dns-row-checkbox-rec-1"]').trigger('click');
    await wrapper.get('[data-testid="dns-row-checkbox-rec-4"]').trigger('click', { shiftKey: true });
    expect(wrapper.get('[data-testid="dns-batch-count"]').text()).toBe('已选 1 条');
    expect(wrapper.get('[data-testid="dns-row-checkbox-rec-0"]').attributes('aria-checked')).toBe('true');
    expect(wrapper.get('[data-testid="dns-row-checkbox-rec-1"]').attributes('aria-checked')).toBe('false');
    expect(wrapper.get('[data-testid="dns-row-checkbox-rec-2"]').attributes('aria-checked')).toBe('false');
    expect(wrapper.get('[data-testid="dns-row-checkbox-rec-3"]').attributes('aria-checked')).toBe('false');
    expect(wrapper.get('[data-testid="dns-row-checkbox-rec-4"]').attributes('aria-checked')).toBe('false');

    await wrapper.get('[data-testid="dns-batch-clear"]').trigger('click');
    expect(wrapper.find('[data-testid="dns-batch-bar"]').exists()).toBe(false);

    const selectBatchTtlOption = async (ttlValue) => {
      const ttlTrigger = wrapper.get('[data-testid="dns-batch-ttl-trigger"]');
      await ttlTrigger.trigger('pointerdown', { button: 0, ctrlKey: false });
      await ttlTrigger.trigger('click');
      await flushPromises();
      await nextTick();
      const item = document.body.querySelector(`[data-testid="dns-batch-ttl-${ttlValue}"]`);
      expect(item).not.toBeNull();
      await new DOMWrapper(item).trigger('click');
      await flushPromises();
      await nextTick();
    };

    // 4. 仅选中已代理记录时修改非 Auto TTL：提示跳过而不发请求
    await wrapper.get('[data-testid="dns-row-checkbox-rec-1"]').trigger('click');
    await wrapper.get('[data-testid="dns-row-checkbox-rec-2"]').trigger('click');
    await selectBatchTtlOption(300);
    const afterAllProxiedTtl = wrapper.emitted('flash') || [];
    expect(afterAllProxiedTtl[afterAllProxiedTtl.length - 1][1]).toBe(true);
    expect(
      mockRequest.mock.calls.filter(([u, o]) => u.includes('/dns/batch') && o?.body?.includes('"set_ttl"')),
    ).toHaveLength(0);

    // 5. 混合选中已代理 (rec-2) 与未代理 (rec-3)，设置 TTL 300：仅更新 rec-3 并提示跳过 1 条
    await wrapper.get('[data-testid="dns-row-checkbox-rec-1"]').trigger('click');
    await wrapper.get('[data-testid="dns-row-checkbox-rec-3"]').trigger('click');
    await selectBatchTtlOption(300);

    expect(mockRequest).toHaveBeenCalledWith('/api/agent/dns/zones/zone-1/dns/batch?providerId=cf-1', {
      method: 'POST',
      body: JSON.stringify({
        action: 'set_ttl',
        ids: ['rec-3'],
        ttl: 300,
      }),
    });

    // 6. 批量删除需二次确认并清除对应行
    await wrapper.get('[data-testid="dns-row-checkbox-rec-0"]').trigger('click');
    await wrapper.get('[data-testid="dns-row-checkbox-rec-3"]').trigger('click');
    await wrapper.get('[data-testid="dns-batch-delete"]').trigger('click');
    await flushPromises();
    await nextTick();

    expect(mockConfirmAction).toHaveBeenCalledWith(
      expect.objectContaining({
        variant: 'danger',
      }),
    );
    expect(mockRequest).toHaveBeenCalledWith('/api/agent/dns/zones/zone-1/dns/batch?providerId=cf-1', {
      method: 'POST',
      body: JSON.stringify({
        action: 'delete',
        ids: ['rec-0', 'rec-3'],
      }),
    });
    expect(wrapper.find('[data-testid="dns-record-row-rec-0"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="dns-record-row-rec-3"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="dns-record-row-rec-1"]').exists()).toBe(true);
  });

  it('支持 DNS 搜索筛选、表头排序、官方列顺序对齐与 BIND 导入导出', async () => {
    const sampleDnsRecords = [
      { id: 'rec-a', type: 'A', name: 'beta.example.com', content: '2.2.2.2', ttl: 300, proxied: false },
      { id: 'rec-b', type: 'AAAA', name: 'alpha.example.com', content: '2001:db8::1', ttl: 1, proxied: true },
      { id: 'rec-c', type: 'TXT', name: '_acme.example.com', content: 'v=spf1 ~all', ttl: 120, proxied: false },
      { id: 'rec-d', type: 'CNAME', name: 'cdn.example.com', content: 'edge.example.net', ttl: 1, proxied: true },
    ];
    mockRequest.mockImplementation(createDefaultRouter({ dnsRecords: sampleDnsRecords }));

    const wrapper = mountDomainsTab();

    await flushPromises();
    await nextTick();

    await wrapper.setProps({ subTab: 'dns' });
    await flushPromises();
    await nextTick();

    // 1. 验证表头列顺序和名称与 Cloudflare 官方对齐：名称 | 类型 | 内容 | 代理状态 | TTL | 注释 | 操作
    const headerTexts = wrapper
      .findAll('[data-testid="dns-records-table"] thead th')
      .slice(1)
      .map((th) => th.text().trim());
    expect(headerTexts).toEqual(['名称', '类型', '内容', '代理状态', 'TTL', '注释', '操作']);

    const visibleRowIds = () =>
      wrapper
        .findAll('[data-testid^="dns-record-row-"]')
        .map((tr) => tr.attributes('data-testid')?.replace('dns-record-row-', ''));

    // 2. 验证表头点击排序：asc -> desc -> none
    expect(visibleRowIds()).toEqual(['rec-a', 'rec-b', 'rec-c', 'rec-d']);

    await wrapper.get('[data-testid="dns-sort-name"]').trigger('click');
    expect(visibleRowIds()).toEqual(['rec-c', 'rec-b', 'rec-a', 'rec-d']);

    await wrapper.get('[data-testid="dns-sort-name"]').trigger('click');
    expect(visibleRowIds()).toEqual(['rec-d', 'rec-a', 'rec-b', 'rec-c']);

    await wrapper.get('[data-testid="dns-sort-name"]').trigger('click');
    expect(visibleRowIds()).toEqual(['rec-a', 'rec-b', 'rec-c', 'rec-d']);

    await wrapper.get('[data-testid="dns-sort-ttl"]').trigger('click');
    expect(visibleRowIds().slice(2)).toEqual(['rec-c', 'rec-a']); // TTL 120, 300 排在 TTL 1 (Auto) 之后

    // 3. 验证类型筛选、代理状态筛选、Shift 仅选当前筛选行与搜索/重置
    await selectDropdownOption(wrapper, 'dns-type-select', 'TXT');
    expect(visibleRowIds()).toEqual(['rec-c']);

    await selectDropdownOption(wrapper, 'dns-type-select', '全部类型');
    await selectDropdownOption(wrapper, 'dns-proxy-select', '已代理');
    expect(visibleRowIds()).toEqual(['rec-b', 'rec-d']);

    await wrapper.get('[data-testid="dns-row-checkbox-rec-b"]').trigger('click');
    await wrapper.get('[data-testid="dns-row-checkbox-rec-d"]').trigger('click', { shiftKey: true });
    expect(wrapper.get('[data-testid="dns-batch-count"]').text()).toBe('已选 2 条');

    await wrapper.get('[data-testid="dns-search-input"]').setValue('no-such-host');
    expect(wrapper.find('[data-testid="dns-empty-filtered"]').exists()).toBe(true);

    await wrapper.get('[data-testid="dns-filter-reset"]').trigger('click');
    expect(wrapper.find('[data-testid="dns-empty-filtered"]').exists()).toBe(false);
    expect(visibleRowIds()).toHaveLength(4);

    // 4. 验证 BIND 导出
    const origCreateObjectURL = URL.createObjectURL;
    const origRevokeObjectURL = URL.revokeObjectURL;
    const mockCreateObjectURL = vi.fn(() => 'blob:dns-export');
    const mockRevokeObjectURL = vi.fn();
    URL.createObjectURL = mockCreateObjectURL;
    URL.revokeObjectURL = mockRevokeObjectURL;
    const anchorClickSpy = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {});
    try {
      await clickOverflowMenuItem(wrapper, 'dns-more-actions-trigger', 'dns-export-btn');
      expect(mockRequest).toHaveBeenCalledWith('/api/agent/dns/zones/zone-1/dns/export?providerId=cf-1');
      expect(mockCreateObjectURL).toHaveBeenCalledTimes(1);
      expect(anchorClickSpy).toHaveBeenCalledTimes(1);
      expect(mockRevokeObjectURL).toHaveBeenCalledWith('blob:dns-export');
    } finally {
      URL.createObjectURL = origCreateObjectURL;
      URL.revokeObjectURL = origRevokeObjectURL;
      anchorClickSpy.mockRestore();
    }

    // 5. 验证 BIND 导入弹窗
    await clickOverflowMenuItem(wrapper, 'dns-more-actions-trigger', 'dns-import-btn');
    await vi.dynamicImportSettled();
    await flushPromises();
    await nextTick();

    const textarea = document.body.querySelector('[data-testid="dns-import-textarea"]');
    expect(textarea).not.toBeNull();
    await new DOMWrapper(textarea).setValue('www 300 IN A 9.9.9.9\n');

    const proxiedSwitch = document.body.querySelector('[data-testid="dns-import-proxied-switch"]');
    expect(proxiedSwitch).not.toBeNull();
    await new DOMWrapper(proxiedSwitch).trigger('click');

    const importSubmit = document.body.querySelector('[data-testid="dns-import-submit"]');
    await new DOMWrapper(importSubmit).trigger('click');
    await flushPromises();
    await nextTick();

    expect(mockRequest).toHaveBeenCalledWith('/api/agent/dns/zones/zone-1/dns/import?providerId=cf-1', {
      method: 'POST',
      body: JSON.stringify({
        content: 'www 300 IN A 9.9.9.9\n',
        proxied: true,
      }),
    });
    expect(wrapper.get('[data-testid="dns-records-table"]').text()).toContain('www.example.com');
  });

  it('支持 DNS 注释读写、标签与时间戳展示及显示列开关持久化', async () => {
    const sampleDnsRecords = [
      {
        id: 'rec-1',
        type: 'A',
        name: 'app.example.com',
        content: '1.1.1.1',
        ttl: 1,
        proxied: true,
        comment: 'Origin ingress',
        tags: ['env:prod'],
        created_on: '2026-02-10T08:00:00Z',
        modified_on: '2026-03-01T12:30:00Z',
      },
      {
        id: 'rec-2',
        type: 'A',
        name: 'backup.example.com',
        content: '2.2.2.2',
        ttl: 300,
        proxied: false,
        comment: 'Edge standby',
        created_on: '2026-01-05T08:00:00Z',
        modified_on: '2026-01-10T09:00:00Z',
      },
    ];
    mockRequest.mockImplementation(createDefaultRouter({ dnsRecords: sampleDnsRecords }));

    const wrapper = mountDomainsTab();

    await flushPromises();
    await nextTick();
    await wrapper.setProps({ subTab: 'dns' });
    await flushPromises();
    await nextTick();

    const getHeaderTexts = () =>
      wrapper
        .findAll('[data-testid="dns-records-table"] thead th')
        .slice(1)
        .map((th) => th.text().trim());

    // 1. 默认开启注释列，隐藏标签与时间戳列
    expect(getHeaderTexts()).toEqual(['名称', '类型', '内容', '代理状态', 'TTL', '注释', '操作']);
    expect(wrapper.get('[data-testid="dns-records-table"]').text()).toContain('Origin ingress');
    expect(wrapper.get('[data-testid="dns-records-table"]').text()).not.toContain('env:prod');

    // 2. 搜索可匹配注释与标签
    await wrapper.get('[data-testid="dns-search-input"]').setValue('env:prod');
    expect(wrapper.findAll('[data-testid^="dns-record-row-"]')).toHaveLength(1);
    expect(wrapper.find('[data-testid="dns-record-row-rec-1"]').exists()).toBe(true);
    await wrapper.get('[data-testid="dns-filter-reset"]').trigger('click');

    // 3. 通过「显示列」下拉开启标签、已创建、已修改，并持久化到 localStorage
    const colTrigger = wrapper.get('[data-testid="dns-columns-trigger"]');
    await colTrigger.trigger('pointerdown', { button: 0, ctrlKey: false });
    await colTrigger.trigger('click');
    await flushPromises();
    await nextTick();

    for (const key of ['tags', 'createdOn', 'modifiedOn']) {
      const item = document.body.querySelector(`[data-testid="dns-col-toggle-${key}"]`);
      expect(item).not.toBeNull();
      await new DOMWrapper(item).trigger('click');
      await flushPromises();
      await nextTick();
    }

    expect(getHeaderTexts()).toEqual([
      '名称',
      '类型',
      '内容',
      '代理状态',
      'TTL',
      '标签',
      '注释',
      '已创建',
      '已修改',
      '操作',
    ]);
    expect(wrapper.get('[data-testid="dns-records-table"]').text()).toContain('env:prod');
    expect(JSON.parse(localStorage.getItem('mihub_cf_dns_visible_columns') || '{}')).toEqual({
      tags: true,
      comment: true,
      createdOn: true,
      modifiedOn: true,
    });

    // 4. 按已创建排序：较早时间的 rec-2 排到 rec-1 之前
    await wrapper.get('[data-testid="dns-sort-createdOn"]').trigger('click');
    const sortedIds = wrapper
      .findAll('[data-testid^="dns-record-row-"]')
      .map((tr) => tr.attributes('data-testid')?.replace('dns-record-row-', ''));
    expect(sortedIds).toEqual(['rec-2', 'rec-1']);

    // 5. 切换单行代理开关时保留注释字段不丢失
    await wrapper.get('[data-testid="dns-record-row-rec-1"] [role="switch"]').trigger('click');
    await flushPromises();
    expect(mockRequest).toHaveBeenCalledWith('/api/agent/dns/zones/zone-1/dns/rec-1?providerId=cf-1', {
      method: 'PUT',
      body: JSON.stringify({
        type: 'A',
        name: 'app.example.com',
        content: '1.1.1.1',
        ttl: 1,
        proxied: false,
        comment: 'Origin ingress',
      }),
    });

    // 6. 打开编辑弹窗：回显注释、修改注释并提交保存
    const rec1Buttons = wrapper.findAll('[data-testid="dns-record-row-rec-1"] button');
    const editBtn = rec1Buttons.find((btn) => btn.text().trim() === '编辑');
    expect(editBtn).toBeDefined();
    await editBtn.trigger('click');
    await vi.dynamicImportSettled();
    await flushPromises();
    await nextTick();

    const commentInput = document.body.querySelector('[data-testid="dns-record-comment-input"]');
    expect(commentInput).not.toBeNull();
    expect(commentInput.value).toBe('Origin ingress');
    await new DOMWrapper(commentInput).setValue('Updated note');
    await document.body.querySelector('[data-testid="dns-modal-submit"]').click();
    await flushPromises();
    await nextTick();

    expect(mockRequest).toHaveBeenCalledWith('/api/agent/dns/zones/zone-1/dns/rec-1?providerId=cf-1', {
      method: 'PUT',
      body: JSON.stringify({
        type: 'A',
        name: 'app.example.com',
        content: '1.1.1.1',
        ttl: 1,
        proxied: false,
        comment: 'Updated note',
      }),
    });
    expect(wrapper.get('[data-testid="dns-records-table"]').text()).toContain('Updated note');
  });

  it('支持证书密钥类型选择（ECDSA P-384 / RSA 2048）、列表算法徽标展示与节点续期透传', async () => {
    const wrapper = mountDomainsTab();

    await flushPromises();
    await nextTick();

    // 1. 证书列表展示密钥算法徽标
    const badgeTexts = wrapper.findAll('[data-testid="cert-key-type-badge"]').map((el) => el.text().trim());
    expect(badgeTexts).toContain('ECDSA P-256');
    expect(badgeTexts).toContain('RSA 2048');
    expect(badgeTexts).toContain('ECDSA P-384');

    // 2. DNS-01 选择 ECDSA P-384
    await wrapper.get('[data-testid="add-cert-btn"]').trigger('click');
    await flushPromises();
    await nextTick();

    const keyTypeSelect = document.body.querySelector('[data-testid="cert-key-type-select"]');
    expect(keyTypeSelect).not.toBeNull();
    await new DOMWrapper(keyTypeSelect).trigger('pointerdown', { button: 0, ctrlKey: false });
    await flushPromises();
    await nextTick();

    const p384Option = [...document.body.querySelectorAll('[role="option"]')].find((el) =>
      el.textContent?.includes('ECDSA P-384'),
    );
    expect(p384Option).toBeDefined();
    p384Option.click();
    await flushPromises();
    await nextTick();

    const domainsInput = document.body.querySelector('[data-testid="cert-dns-domains-input"]');
    domainsInput.value = 'p384.example.com';
    domainsInput.dispatchEvent(new Event('input'));
    await nextTick();

    await document.body.querySelector('[data-testid="cert-editor-submit"]').click();
    await flushPromises();

    expect(mockRequest).toHaveBeenCalledWith('/api/agent/certs', {
      method: 'POST',
      body: JSON.stringify({
        domain: 'p384.example.com',
        domains: ['p384.example.com'],
        dnsProviderId: 'cf-1',
        keyType: 'ecdsa384',
        autoRenew: true,
      }),
    });

    // 3. HTTP-01 选择 RSA 2048
    await wrapper.get('[data-testid="add-cert-btn"]').trigger('click');
    await flushPromises();
    await nextTick();

    const methodBtns = [...document.body.querySelectorAll('[data-testid="cert-challenge-methods"] button')];
    methodBtns[1].click();
    await nextTick();

    const httpKeyTypeSelect = document.body.querySelector('[data-testid="cert-key-type-select"]');
    await new DOMWrapper(httpKeyTypeSelect).trigger('pointerdown', { button: 0, ctrlKey: false });
    await flushPromises();
    await nextTick();

    const rsaOption = [...document.body.querySelectorAll('[role="option"]')].find((el) =>
      el.textContent?.includes('RSA 2048'),
    );
    expect(rsaOption).toBeDefined();
    rsaOption.click();
    await flushPromises();
    await nextTick();

    const httpInput = document.body.querySelector('[data-testid="cert-http-domain-input"]');
    httpInput.value = 'rsa-node.example.com';
    httpInput.dispatchEvent(new Event('input'));
    await nextTick();

    await document.body.querySelector('[data-testid="cert-editor-submit"]').click();
    await flushPromises();

    expect(mockRequest).toHaveBeenCalledWith('/api/agent/workers/w-1/certs/issue', {
      method: 'POST',
      body: JSON.stringify({
        domain: 'rsa-node.example.com',
        keyType: 'rsa2048',
      }),
    });

    // 4. 节点本地证书重新签发保留原密钥类型 ecdsa384
    const reissueBtn = wrapper.findAll('button').find((b) => b.text().trim() === '重新申请');
    expect(reissueBtn).toBeDefined();
    await reissueBtn.trigger('click');
    await flushPromises();

    expect(mockRequest).toHaveBeenCalledWith('/api/agent/workers/w-1/certs/issue', {
      method: 'POST',
      body: JSON.stringify({
        domain: 'local.example.org',
        keyType: 'ecdsa384',
      }),
    });
  });

  it("将 YE2 格式化为 Let's Encrypt (YE2) 并支持搜索，且将新机自动同步开关归位到分发主机列", async () => {
    mockRequest.mockImplementation(
      createDefaultRouter({
        certs: [
          {
            domain: 'cusa.ijg.cc',
            domains: ['cusa.ijg.cc', '*.cusa.ijg.cc'],
            keyType: 'ecdsa256',
            issuer: 'YE2',
            notAfter: '2027-03-14T00:00:00Z',
            daysLeft: 89,
            method: 'dns-01',
            dnsProviderId: 'cf-1',
            dnsProviderName: 'Cloudflare',
            autoRenew: true,
            autoSyncNewWorkers: false,
            targetWorkerIds: [],
          },
          {
            domain: 'custom.example.net',
            domains: ['custom.example.net'],
            keyType: 'rsa2048',
            issuer: 'ZeroSSL RSA',
            notAfter: '2027-06-01T00:00:00Z',
            daysLeft: 120,
            method: 'custom',
            autoRenew: false,
            targetWorkerIds: [],
          },
        ],
      }),
    );

    const wrapper = mountDomainsTab([]);

    await flushPromises();
    await nextTick();

    const firstRowCells = wrapper.findAll('tbody tr').at(0)?.findAll('td') ?? [];
    expect(firstRowCells.length).toBe(5);
    // 第 2 列（来源 / 颁发者）展示格式化后的颁发者，不含新机自动同步开关
    expect(firstRowCells[1].text()).toContain("Let's Encrypt (YE2)");
    expect(firstRowCells[1].find('[data-testid="cert-auto-sync-toggle"]').exists()).toBe(false);
    // 第 4 列（分发主机）承载新机自动同步开关
    expect(firstRowCells[3].find('[data-testid="cert-auto-sync-toggle"]').exists()).toBe(true);

    // 搜索 "Let's Encrypt" 能匹配到原始 issuer 为 "YE2" 的证书
    const searchInput = wrapper.get('input[placeholder*="搜索域名"]');
    await searchInput.setValue("Let's Encrypt");
    await nextTick();

    expect(wrapper.findAll('tbody tr')).toHaveLength(1);
    expect(wrapper.text()).toContain('cusa.ijg.cc');
    expect(wrapper.text()).not.toContain('custom.example.net');
  });

  it('在服务器详情页点击绑定域名时原地弹出 QuickBindDnsModal（不跳 Tab），并可选择第二个主域名完成绑定', async () => {
    const baseRouter = createDefaultRouter();
    mockRequest.mockImplementation((url, init) => {
      if (url === '/api/agent/dns/zones?providerId=cf-1') {
        return Promise.resolve({
          success: true,
          zones: [
            { id: 'zone-1', name: 'example.com', status: 'active' },
            { id: 'zone-2', name: 'second.org', status: 'active' },
          ],
        });
      }
      if (url === '/api/agent/dns/zones/zone-2/dns/upsert?providerId=cf-1') {
        return Promise.resolve({
          success: true,
          action: 'created',
          workerUpdated: true,
          publicHost: 'jp1.second.org',
        });
      }
      if (url.includes('/metrics-history')) {
        return Promise.resolve({ success: true, samples: [] });
      }
      return baseRouter(url, init);
    });

    const { wrapper } = mountWithPlugins(AgentHubView, {
      attachTo: document.body,
      stubs: {
        ...OVERLAY_STUBS,
        HostSidebar: true,
        HostOverviewCard: true,
        MoreActionsMenu: true,
        MetricsSparkChart: true,
        InboundListTab: true,
        HostOverridesTab: true,
        GlobalOutboundsTab: true,
        RoutingProfilesTab: true,
        BalancersPanel: true,
        InboundEditorModal: true,
        InboundTemplateModal: true,
        HostOverrideModal: true,
        GlobalOutboundModal: true,
        RoutingProfileEditorModal: true,
        BalancerEditorModal: true,
        OnboardHostModal: true,
        WorkerLogsModal: true,
        MasterOpsModals: true,
        HostNetDiagCard: true,
        QRCodeModal: true,
      },
    });
    const agentStore = useAgentStore();

    await flushPromises();
    await nextTick();

    agentStore.selectedWorkerId = 'w-1';
    agentStore.hostDetailOpen = true;
    await vi.dynamicImportSettled();
    await flushPromises();
    await nextTick();

    await wrapper.get('[data-testid="host-quick-bind-dns-btn"]').trigger('click');
    await flushPromises();
    await nextTick();

    // 停留在 hosts Tab，不会强行跳去 domains Tab
    expect(agentStore.activeMainTab).toBe('hosts');
    const zoneTrigger = document.body.querySelector('[data-testid="quick-bind-zone-select"]');
    expect(zoneTrigger).not.toBeNull();

    // 选择第二个域名 second.org
    await new DOMWrapper(zoneTrigger).trigger('pointerdown', { button: 0, ctrlKey: false });
    await flushPromises();
    await nextTick();
    const secondZoneOption = [...document.body.querySelectorAll('[role="option"]')].find((el) =>
      el.textContent?.includes('second.org'),
    );
    expect(secondZoneOption).toBeDefined();
    secondZoneOption.click();
    await flushPromises();
    await nextTick();

    const subInput = document.body.querySelector('[data-testid="quick-bind-subdomain-input"]');
    subInput.value = 'jp1';
    subInput.dispatchEvent(new Event('input'));
    await nextTick();

    const workersCallsBefore = mockRequest.mock.calls.filter(([u]) => u === '/api/agent/workers').length;
    await document.body.querySelector('[data-testid="dns-modal-submit"]').click();
    await flushPromises();

    expect(mockRequest).toHaveBeenCalledWith('/api/agent/dns/zones/zone-2/dns/upsert?providerId=cf-1', {
      method: 'POST',
      body: JSON.stringify({
        type: 'A',
        name: 'jp1.second.org',
        content: '1.2.3.4',
        ttl: 1,
        proxied: false,
        workerId: 'w-1',
        syncWorkerPublicHost: true,
        enableDdns: false,
      }),
    });
    expect(mockRequest.mock.calls.filter(([u]) => u === '/api/agent/workers').length).toBeGreaterThan(
      workersCallsBefore,
    );
    expect(agentStore.activeMainTab).toBe('hosts');
  });

  it('支持 DNS 列表 Cloudflare 风格分页（25/50/100）、跨页保留选中及每页条数持久化', async () => {
    localStorage.removeItem('mihub_cf_dns_page_size');
    const manyRecords = Array.from({ length: 60 }, (_, idx) => ({
      id: `rec-${idx + 1}`,
      type: 'A',
      name: `node-${idx + 1}.example.com`,
      content: `10.0.0.${(idx % 250) + 1}`,
      ttl: 1,
      proxied: false,
    }));
    mockRequest.mockImplementation(createDefaultRouter({ dnsRecords: manyRecords }));

    const wrapper = mountDomainsTab(SAMPLE_WORKERS, { subTab: 'dns' });
    await flushPromises();
    await nextTick();

    const visibleRowIds = () =>
      wrapper
        .findAll('[data-testid^="dns-record-row-"]')
        .map((tr) => tr.attributes('data-testid')?.replace('dns-record-row-', ''));

    // 默认每页 25 条，显示第 1-25 条，且分页条使用分割线通栏而非嵌套 bezel-card
    expect(visibleRowIds()).toHaveLength(25);
    expect(visibleRowIds()[0]).toBe('rec-1');
    expect(visibleRowIds()[24]).toBe('rec-25');
    expect(wrapper.get('[data-testid="pagination-range-summary"]').text()).toBe('显示 1 - 25 / 共 60 条');
    expect(wrapper.get('[data-testid="panel-pagination"]').classes()).not.toContain('bezel-card');

    // 全选当前页（25 条），翻到第 2 页后仍保留已选 25 条，且第 2 页展示 rec-26..rec-50
    await wrapper.get('[data-testid="dns-select-all-checkbox"]').trigger('click');
    expect(wrapper.get('[data-testid="dns-batch-count"]').text()).toBe('已选 25 条');

    await wrapper.get('button[aria-label="下一页"]').trigger('click');
    await flushPromises();
    await nextTick();

    expect(visibleRowIds()).toHaveLength(25);
    expect(visibleRowIds()[0]).toBe('rec-26');
    expect(visibleRowIds()[24]).toBe('rec-50');
    expect(wrapper.get('[data-testid="pagination-range-summary"]').text()).toBe('显示 26 - 50 / 共 60 条');
    expect(wrapper.get('[data-testid="dns-batch-count"]').text()).toBe('已选 25 条');

    // 切换每页 50 条后回到第 1 页并持久化至 localStorage
    await selectDropdownOption(wrapper, 'pagination-page-size-select', '50');
    expect(visibleRowIds()).toHaveLength(50);
    expect(visibleRowIds()[0]).toBe('rec-1');
    expect(wrapper.get('[data-testid="pagination-range-summary"]').text()).toBe('显示 1 - 50 / 共 60 条');
    expect(localStorage.getItem('mihub_cf_dns_page_size')).toBe('50');
  });
});

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises } from '@vue/test-utils';
import { nextTick } from 'vue';
import { setLocale } from '@/i18n/index.js';
import DnsRecordModal from '@/components/agents/modals/DnsRecordModal.vue';
import QuickBindDnsModal from '@/components/agents/modals/QuickBindDnsModal.vue';
import DnsProvidersModal from '@/components/agents/modals/DnsProvidersModal.vue';
import DnsRecordsSection from '@/components/agents/domains-certs/DnsRecordsSection.vue';
import DomainsCertsTab from '@/components/agents/DomainsCertsTab.vue';
import CertEditorModal from '@/components/agents/modals/CertEditorModal.vue';
import CertPushModal from '@/components/agents/modals/CertPushModal.vue';
import AgentDnsProvidersCard from '@/components/settings/sections/ServiceSettings/AgentDnsProvidersCard.vue';
import { Select } from '@/components/ui/select/index.js';
import { mountWithPlugins } from '../helpers/mount.js';
import {
  ButtonStub,
  CheckboxStub,
  DIALOG_STUBS,
  PASSIVE_SELECT_STUBS,
  PassThroughStub,
  SwitchStub,
  TeleportStub,
} from '../helpers/stubs.js';

const { requestMock, showToastMock, confirmActionMock, pushMock } = vi.hoisted(() => ({
  requestMock: vi.fn(),
  showToastMock: vi.fn(),
  confirmActionMock: vi.fn(),
  pushMock: vi.fn(),
}));

vi.mock('vue-router', async () => {
  const actual = await vi.importActual('vue-router');
  return {
    ...actual,
    useRouter: () => ({ push: pushMock, replace: vi.fn() }),
  };
});

vi.mock('@/lib/http.js', () => ({
  request: (...args) => requestMock(...args),
  downloadProtectedFile: vi.fn(),
}));

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({ showToast: showToastMock }),
}));

vi.mock('@/composables/useConfirm.js', () => ({
  confirmAction: (...args) => confirmActionMock(...args),
}));

const modalStubs = {
  ...DIALOG_STUBS,
  ...PASSIVE_SELECT_STUBS,
  Switch: SwitchStub,
  Checkbox: CheckboxStub,
  Button: ButtonStub,
  Teleport: TeleportStub,
};

describe('DNS, DDNS, and Managed Certs UI', () => {
  beforeEach(() => {
    setLocale('zh-CN');
    requestMock.mockReset();
    showToastMock.mockReset();
    confirmActionMock.mockReset();
    confirmActionMock.mockResolvedValue(true);
    document.body.innerHTML = '';
  });

  afterEach(() => {
    vi.clearAllMocks();
  });

  it('QuickBindDnsModal uses reportedPublicHost and posts upsert with syncWorkerPublicHost', async () => {
    requestMock.mockResolvedValue({
      success: true,
      action: 'updated',
      workerUpdated: true,
      publicHost: 'us1.example.com',
      record: { id: 'r1', type: 'A', name: 'us1.example.com', content: '198.51.100.77', ttl: 1, proxied: false },
    });

    const { wrapper } = mountWithPlugins(QuickBindDnsModal, {
      pinia: false,
      props: {
        show: true,
        initialProviders: [{ id: 'cf-1', name: 'CF', type: 'cloudflare', isDefault: true, hasToken: true }],
        initialProviderId: 'cf-1',
        initialZones: [{ id: 'zone-1', name: 'example.com', status: 'active' }],
        initialZoneId: 'zone-1',
        initialWorkerId: 'wk-2',
        workers: [
          { id: 'wk-1', name: 'JP-01', publicHost: '203.0.113.1' },
          { id: 'wk-2', name: 'US-02', publicHost: 'old.example.com', reportedPublicHost: '198.51.100.77' },
        ],
      },
      stubs: modalStubs,
    });
    await flushPromises();

    expect(wrapper.text()).toContain('198.51.100.77');
    await wrapper.get('[data-testid="quick-bind-subdomain-input"]').setValue('us1');
    await wrapper.get('[data-testid="dns-modal-submit"]').trigger('click');
    await flushPromises();

    expect(requestMock).toHaveBeenCalledTimes(1);
    const [url, opts] = requestMock.mock.calls[0];
    expect(url).toBe('/api/agent/dns/zones/zone-1/dns/upsert?providerId=cf-1');
    expect(opts.method).toBe('POST');
    expect(JSON.parse(opts.body)).toEqual({
      type: 'A',
      name: 'us1.example.com',
      content: '198.51.100.77',
      ttl: 1,
      proxied: false,
      workerId: 'wk-2',
      syncWorkerPublicHost: true,
      enableDdns: false,
    });
  });

  it('QuickBindDnsModal & DnsRecordModal hide CF controls on non-CF providers, forward enableDdns, enforce TTL=600, and lock DDNS on CNAME', async () => {
    requestMock.mockResolvedValue({ success: true, action: 'created', workerUpdated: false });

    const { wrapper: quickCfOff } = mountWithPlugins(QuickBindDnsModal, {
      pinia: false,
      props: {
        show: true,
        initialProviders: [{ id: 'ali-1', name: 'AliDNS', type: 'aliyun', isDefault: true, hasToken: true }],
        initialProviderId: 'ali-1',
        initialZones: [{ id: 'example.com', name: 'example.com', status: 'active' }],
        initialZoneId: 'example.com',
        workers: [{ id: 'wk-1', name: 'Home', publicHost: '198.51.100.9', online: true }],
        initialWorkerId: 'wk-1',
      },
      stubs: modalStubs,
    });
    await flushPromises();

    expect(quickCfOff.text()).not.toContain('小黄云');
    await quickCfOff.get('[data-testid="quick-bind-subdomain-input"]').setValue('ali');
    await quickCfOff.get('[data-testid="dns-enable-ddns-switch"]').trigger('click');
    await quickCfOff.get('[data-testid="dns-modal-submit"]').trigger('click');
    await flushPromises();

    const upsertPayload = JSON.parse(requestMock.mock.calls[0][1].body);
    expect(upsertPayload).not.toHaveProperty('proxied');
    expect(upsertPayload.enableDdns).toBe(true);

    requestMock.mockReset();
    requestMock.mockResolvedValue({ success: true });
    const { wrapper: recordWrapper } = mountWithPlugins(DnsRecordModal, {
      pinia: false,
      props: {
        show: true,
        isCloudflareProvider: false,
        providerId: 'ali-1',
        zone: { id: 'example.com', name: 'example.com', status: 'active' },
      },
      stubs: modalStubs,
    });
    await flushPromises();

    const ttlInput = recordWrapper.get('input[type="number"]');
    expect(Number(ttlInput.element.value)).toBe(600);
    expect(ttlInput.attributes('min')).toBe('600');
    expect(recordWrapper.find('[data-testid="dns-record-comment-input"]').exists()).toBe(false);

    const textInputs = recordWrapper.findAll('input[type="text"]');
    await textInputs[0].setValue('ali.example.com');
    await textInputs[1].setValue('198.51.100.10');
    await recordWrapper.get('[data-testid="dns-modal-submit"]').trigger('click');
    await flushPromises();

    const saveCall = requestMock.mock.calls.find(
      ([url]) => url === '/api/agent/dns/zones/example.com/dns?providerId=ali-1',
    );
    expect(saveCall).toBeTruthy();
    expect(JSON.parse(saveCall[1].body)).not.toHaveProperty('proxied');
    expect(JSON.parse(saveCall[1].body)).not.toHaveProperty('comment');

    requestMock.mockReset();
    requestMock.mockResolvedValue({ success: true, action: 'updated', workerUpdated: true });
    const { wrapper: ddnsLockWrapper } = mountWithPlugins(QuickBindDnsModal, {
      pinia: false,
      props: {
        show: true,
        initialProviders: [{ id: 'ali-1', name: 'AliDNS', type: 'aliyun', isDefault: true, hasToken: true }],
        initialProviderId: 'ali-1',
        initialZones: [{ id: 'example.com', name: 'example.com', status: 'active' }],
        initialZoneId: 'example.com',
        workers: [
          {
            id: 'wk-1',
            name: 'IP-Node',
            publicHost: 'edge1.example.com',
            reportedPublicHost: 'stale-cname.example.net',
            reportedPublicIpv4: '198.51.100.10',
            ddns: { enabled: true, recordName: 'edge1.example.com' },
          },
          { id: 'wk-2', name: 'CNAME-Node', publicHost: 'origin.example.net' },
        ],
        initialWorkerId: 'wk-1',
      },
      stubs: modalStubs,
    });
    await flushPromises();

    expect(ddnsLockWrapper.text()).toContain('198.51.100.10');
    expect(ddnsLockWrapper.get('[data-testid="quick-bind-subdomain-input"]').element.value).toBe('edge1');
    const ddnsSwitch = ddnsLockWrapper.get('[data-testid="dns-enable-ddns-switch"]');
    expect(ddnsSwitch.attributes('aria-checked')).toBe('true');

    const workerSelect = ddnsLockWrapper
      .findAllComponents(PASSIVE_SELECT_STUBS.Select)
      .find((c) => c.find('[data-testid="quick-bind-worker-select"]').exists());
    await workerSelect.vm.$emit('update:modelValue', 'wk-2');
    await nextTick();
    expect(ddnsLockWrapper.find('[data-testid="dns-ddns-cname-hint"]').exists()).toBe(true);
    expect(ddnsSwitch.attributes('disabled')).toBeDefined();
    expect(ddnsSwitch.attributes('aria-checked')).toBe('false');

    await workerSelect.vm.$emit('update:modelValue', 'wk-1');
    await nextTick();
    await ddnsSwitch.trigger('click');
    await nextTick();
    await ddnsLockWrapper.get('[data-testid="dns-modal-submit"]').trigger('click');
    await flushPromises();

    expect(JSON.parse(requestMock.mock.calls[0][1].body)).toEqual({
      type: 'A',
      name: 'edge1.example.com',
      content: '198.51.100.10',
      ttl: 600,
      workerId: 'wk-1',
      syncWorkerPublicHost: true,
      enableDdns: false,
    });
  });

  it('QuickBindDnsModal loads multiple providers/zones, switches zone/provider with race guard, preserves user prefix, and matches worker domain', async () => {
    let resolveCfZones;
    requestMock.mockImplementation((url) => {
      if (url === '/api/agent/dns-providers') {
        return Promise.resolve({
          success: true,
          providers: [
            { id: 'cf-1', name: 'CF Main', type: 'cloudflare', isDefault: true, hasToken: true },
            { id: 'ali-1', name: 'Aliyun', type: 'aliyun', isDefault: false, hasToken: true },
          ],
        });
      }
      if (url === '/api/agent/dns/zones?providerId=cf-1') {
        return new Promise((resolve) => {
          resolveCfZones = resolve;
        });
      }
      if (url === '/api/agent/dns/zones?providerId=ali-1') {
        return Promise.resolve({
          success: true,
          zones: [
            { id: 'ali-z1', name: 'first.com', status: 'active' },
            { id: 'ali-z2', name: 'second.net', status: 'active' },
          ],
        });
      }
      if (url.includes('/dns/upsert')) {
        return Promise.resolve({ success: true, action: 'created', workerUpdated: true });
      }
      return Promise.resolve({ success: true });
    });

    const { wrapper } = mountWithPlugins(QuickBindDnsModal, {
      pinia: false,
      props: {
        show: true,
        initialWorkerId: 'wk-1',
        workers: [
          {
            id: 'wk-1',
            name: 'HK-01',
            publicHost: 'hk1.second.net',
            reportedPublicIpv4: '203.0.113.88',
          },
        ],
      },
      stubs: modalStubs,
    });
    await flushPromises();

    // While cf-1 zones are still pending, switch to ali-1
    const providerSelect = wrapper
      .findAllComponents(PASSIVE_SELECT_STUBS.Select)
      .find((c) => c.find('[data-testid="quick-bind-provider-select"]').exists());
    await providerSelect.vm.$emit('update:modelValue', 'ali-1');
    await flushPromises();

    // Now resolve stale cf-1 zones; must be ignored and ali-1 zones remain active
    resolveCfZones({
      success: true,
      zones: [{ id: 'cf-z1', name: 'stale.cf', status: 'active' }],
    });
    await flushPromises();

    expect(wrapper.text()).not.toContain('stale.cf');
    expect(wrapper.find('[data-testid="quick-bind-proxied-switch"]').exists()).toBe(false);
    // Longest-suffix match against wk-1 publicHost ('hk1.second.net') selects 'second.net' and prefills 'hk1'
    const zoneSelect = wrapper
      .findAllComponents(PASSIVE_SELECT_STUBS.Select)
      .find((c) => c.find('[data-testid="quick-bind-zone-select"]').exists());
    expect(zoneSelect.props('modelValue')).toBe('ali-z2');
    const subInput = wrapper.get('[data-testid="quick-bind-subdomain-input"]');
    expect(subInput.element.value).toBe('hk1');

    // User edits prefix, then switches zone -> user-typed prefix must be preserved
    await subInput.setValue('custom-node');
    await zoneSelect.vm.$emit('update:modelValue', 'ali-z1');
    await nextTick();
    expect(subInput.element.value).toBe('custom-node');
    expect(wrapper.get('[data-testid="quick-bind-preview"]').text()).toContain('custom-node.first.com');

    await wrapper.get('[data-testid="dns-modal-submit"]').trigger('click');
    await flushPromises();

    expect(requestMock).toHaveBeenLastCalledWith('/api/agent/dns/zones/ali-z1/dns/upsert?providerId=ali-1', {
      method: 'POST',
      body: JSON.stringify({
        type: 'A',
        name: 'custom-node.first.com',
        content: '203.0.113.88',
        ttl: 600,
        workerId: 'wk-1',
        syncWorkerPublicHost: true,
        enableDdns: false,
      }),
    });
    expect(wrapper.emitted('saved')?.[0]).toEqual([
      {
        providerId: 'ali-1',
        zoneId: 'ali-z1',
        recordName: 'custom-node.first.com',
        workerId: 'wk-1',
      },
    ]);
  });

  it('QuickBindDnsModal selects worker ddns providerId and zoneId by default when opening from server details', async () => {
    requestMock.mockImplementation((url) => {
      if (url === '/api/agent/dns-providers') {
        return Promise.resolve({
          success: true,
          providers: [
            { id: 'cf-1', name: 'CF Default', type: 'cloudflare', isDefault: true, hasToken: true },
            { id: 'cf-2', name: 'CF Secondary', type: 'cloudflare', isDefault: false, hasToken: true },
          ],
        });
      }
      if (url === '/api/agent/dns/zones?providerId=cf-2') {
        return Promise.resolve({
          success: true,
          zones: [
            { id: 'z-a', name: 'alpha.com', status: 'active' },
            { id: 'z-b', name: 'beta.org', status: 'active' },
          ],
        });
      }
      return Promise.resolve({ success: true });
    });

    const { wrapper } = mountWithPlugins(QuickBindDnsModal, {
      pinia: false,
      props: {
        show: true,
        initialWorkerId: 'wk-ddns',
        workers: [
          {
            id: 'wk-ddns',
            name: 'SG-01',
            publicHost: 'sg.beta.org',
            reportedPublicIpv4: '198.51.100.50',
            ddns: { enabled: true, providerId: 'cf-2', zoneId: 'z-b', recordName: 'sg.beta.org' },
          },
        ],
      },
      stubs: modalStubs,
    });
    await flushPromises();

    const selects = wrapper.findAllComponents(PASSIVE_SELECT_STUBS.Select);
    const providerSelect = selects.find((c) => c.find('[data-testid="quick-bind-provider-select"]').exists());
    const zoneSelect = selects.find((c) => c.find('[data-testid="quick-bind-zone-select"]').exists());
    expect(providerSelect.props('modelValue')).toBe('cf-2');
    expect(zoneSelect.props('modelValue')).toBe('z-b');
    expect(wrapper.get('[data-testid="quick-bind-subdomain-input"]').element.value).toBe('sg');
  });

  it('DnsProvidersModal submits Aliyun AK, validates DNSPod token format, locks active default, and reports detached resources', async () => {
    requestMock.mockResolvedValue({
      success: true,
      provider: { id: 'ali-1', name: 'AliDNS', type: 'aliyun', isDefault: false, hasToken: true },
      detachedCerts: 1,
      detachedDdnsWorkers: 2,
    });

    const { wrapper } = mountWithPlugins(DnsProvidersModal, {
      attachTo: document.body,
      pinia: false,
      props: {
        show: true,
        providers: [
          { id: 'cf-1', name: 'Main CF', type: 'cloudflare', isDefault: true, hasToken: true, tokenHint: 'tok••12' },
          { id: 'dp-1', name: 'DNSPod', type: 'dnspod', isDefault: false, hasToken: true, tokenHint: 'dp••99' },
        ],
      },
      stubs: { ...DIALOG_STUBS, Switch: SwitchStub, Teleport: TeleportStub },
    });
    await flushPromises();

    expect(wrapper.findAll('[data-testid="dns-provider-type-badge"]').map((n) => n.text())).toEqual([
      expect.stringContaining('Cloudflare'),
      expect.stringContaining('DNSPod'),
    ]);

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

    requestMock.mockClear();
    const editButtons = wrapper.findAll('button').filter((b) => b.text().trim() === '编辑');
    await editButtons[1].trigger('click');
    await nextTick();
    await wrapper.get('[data-testid="dns-provider-token-input"]').setValue('invalid-without-comma');
    await wrapper.get('[data-testid="dns-provider-submit-btn"]').trigger('click');
    await flushPromises();
    expect(requestMock).not.toHaveBeenCalled();
    expect(wrapper.emitted('flash')?.pop()).toEqual(['DNSPod 凭据格式须为 ID,Token（逗号两侧不能为空）', true]);

    await wrapper.get('[data-testid="dns-provider-token-input"]').setValue('12345,secret-tok');
    await wrapper.get('[data-testid="dns-provider-submit-btn"]').trigger('click');
    await flushPromises();
    expect(requestMock).toHaveBeenCalledWith('/api/agent/dns-providers/dp-1', {
      method: 'PUT',
      body: JSON.stringify({ name: 'DNSPod', isDefault: false, apiToken: '12345,secret-tok' }),
    });

    await editButtons[0].trigger('click');
    await nextTick();
    const formSwitches = wrapper.get('[data-testid="dns-provider-form"]').findAllComponents(SwitchStub);
    expect(formSwitches[0].props('disabled')).toBe(true);
    await wrapper.get('[data-testid="dns-provider-submit-btn"]').trigger('click');
    await flushPromises();
    expect(requestMock).toHaveBeenLastCalledWith('/api/agent/dns-providers/cf-1', {
      method: 'PUT',
      body: JSON.stringify({ name: 'Main CF' }),
    });

    await wrapper.findAll('[data-testid="dns-provider-delete-btn"]')[1].trigger('click');
    await flushPromises();
    expect(wrapper.emitted('flash')?.pop()[0]).toContain('已解除 1 张证书关联，已停用 2 台服务器 DDNS');
  });

  it('AgentDnsProvidersCard lists credentials and adds providers via DnsProvidersModal', async () => {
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
      { id: 'dp-1', name: 'DNSPod Backup', type: 'dnspod', hasToken: true, isDefault: false, tokenHint: '123••45' },
    ];
    requestMock.mockImplementation(async (url, init) => {
      if (url === '/api/agent/dns-providers' && !init) return { success: true, providers: providerList };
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

    const { wrapper } = mountWithPlugins(AgentDnsProvidersCard, {
      props: { highlightedFocusId: 'setting-agent-dns' },
      stubs: { Teleport: TeleportStub },
    });
    await flushPromises();

    expect(wrapper.find('#setting-agent-dns').classes()).toContain('ring-1');
    expect(wrapper.text()).toContain('LTAI••88 · sec••99');
    expect(wrapper.find('[data-testid="agent-dns-manage-btn"]').text()).toContain('DNS 凭据 (2)');

    await wrapper.get('[data-testid="agent-dns-manage-btn"]').trigger('click');
    await flushPromises();
    await wrapper.get('[data-testid="dns-provider-add-btn"]').trigger('click');
    await flushPromises();
    await wrapper.get('[data-testid="dns-provider-name-input"]').setValue('Cloudflare Edge');
    await wrapper.get('[data-testid="dns-provider-token-input"]').setValue('cf-token-xyz');
    await wrapper.get('[data-testid="dns-provider-submit-btn"]').trigger('click');
    await flushPromises();

    expect(mockShowToastOrExpect(wrapper)).toBe(true);
    expect(wrapper.find('[data-testid="agent-dns-manage-btn"]').text()).toContain('DNS 凭据 (3)');

    requestMock.mockImplementation(async (url) => {
      if (url === '/api/agent/dns-providers') return { success: true, providers: [] };
      return { success: true };
    });
    const { wrapper: emptyCard } = mountWithPlugins(AgentDnsProvidersCard, {
      stubs: { Teleport: TeleportStub },
    });
    await flushPromises();
    expect(emptyCard.find('[data-testid="agent-dns-add-btn"]').exists()).toBe(true);
    expect(emptyCard.find('[data-testid="agent-dns-manage-btn"]').exists()).toBe(false);
  });

  it('DnsRecordsSection & DomainsCertsTab gate CF controls on non-CF providers and handle missing-provider quick-bind', async () => {
    const sampleRec = {
      id: 'ali-r1',
      type: 'A',
      name: 'ali.example.com',
      content: '198.51.100.9',
      ttl: 600,
      comment: 'should-stay-hidden',
      tags: ['cf-tag'],
    };

    const { wrapper: section } = mountWithPlugins(DnsRecordsSection, {
      pinia: false,
      props: {
        hasDnsProviders: true,
        loadingZones: false,
        loadingRecords: false,
        records: [sampleRec],
        filteredDnsRecords: [sampleRec],
        selectedDnsIds: ['ali-r1'],
        selectableDnsIds: ['ali-r1'],
        allDnsSelected: true,
        someDnsSelected: false,
        isCloudflareProvider: false,
        batchBusy: false,
        busyRecordId: '',
        hideIp: false,
        ttlPresets: [{ value: 600, label: '600s' }],
        dnsSortKey: null,
        dnsSortDir: 'asc',
        dnsVisibleColumns: { tags: true, comment: true, createdOn: true, modifiedOn: true },
        getDnsAriaSort: () => 'none',
        isDnsRowSelected: () => true,
        formatDnsTimestamp: () => '2026-01-01',
      },
    });
    expect(section.find('[data-testid="dns-batch-bar"]').exists()).toBe(true);
    expect(section.find('[data-testid="dns-batch-proxy-on"]').exists()).toBe(false);
    expect(section.find('[data-testid="dns-batch-ttl-trigger"]').exists()).toBe(false);
    expect(section.find('[data-testid="dns-batch-delete"]').exists()).toBe(true);
    expect(section.find('[data-testid="dns-sort-proxied"]').exists()).toBe(false);
    expect(section.text()).not.toContain('cf-tag');
    expect(section.text()).not.toContain('should-stay-hidden');

    requestMock.mockImplementation(async (url, init) => {
      if (url === '/api/agent/dns-providers') {
        return {
          success: true,
          providers: [{ id: 'ali-1', name: 'AliDNS', type: 'aliyun', isDefault: true, hasToken: true }],
        };
      }
      if (url === '/api/agent/certs' && (!init || !init.method)) {
        return {
          success: true,
          certs: [
            { domain: 'ali.example.com', method: 'dns-01', autoRenew: true, autoSyncNewWorkers: false, daysLeft: 80 },
          ],
        };
      }
      if (url.startsWith('/api/agent/dns/zones/example.com/dns')) return { success: true, records: [sampleRec] };
      if (url.startsWith('/api/agent/dns/zones'))
        return { success: true, zones: [{ id: 'example.com', name: 'example.com', status: 'active' }] };
      if (url === '/api/agent/certs/ali.example.com' && init?.method === 'PATCH') {
        return { success: true, cert: { domain: 'ali.example.com', method: 'dns-01', autoRenew: false, daysLeft: 80 } };
      }
      return { success: true };
    });

    const { wrapper: tab } = mountWithPlugins(DomainsCertsTab, {
      pinia: false,
      props: { workers: [{ id: 'w-1', name: 'JP', publicHost: '1.2.3.4', online: true }] },
      stubs: modalStubs,
    });
    await flushPromises();

    await tab.get('[data-testid="cert-auto-renew-toggle"]').trigger('click');
    await flushPromises();
    expect(requestMock).toHaveBeenCalledWith('/api/agent/certs/ali.example.com', {
      method: 'PATCH',
      body: JSON.stringify({ autoRenew: false }),
    });

    await tab.setProps({ subTab: 'dns' });
    await flushPromises();
    expect(tab.find('[data-testid="dns-columns-trigger"]').exists()).toBe(false);
    expect(tab.get('[data-testid="dns-search-input"]').attributes('placeholder')).toBe('搜索名称或记录内容...');

    requestMock.mockImplementation(async (url) => {
      if (url === '/api/agent/dns-providers') return { success: true, providers: [] };
      return { success: true };
    });
    const { wrapper: emptyQuickBind } = mountWithPlugins(QuickBindDnsModal, {
      pinia: false,
      props: {
        show: true,
        workers: [{ id: 'w-1', name: 'JP', publicHost: '1.2.3.4', online: true }],
        initialWorkerId: 'w-1',
      },
      stubs: modalStubs,
    });
    await flushPromises();

    expect(emptyQuickBind.find('[data-testid="quick-bind-no-providers"]').exists()).toBe(true);
    expect(emptyQuickBind.text()).toContain('尚未配置 DNS API 凭据');
    await emptyQuickBind.get('[data-testid="quick-bind-manage-providers-btn"]').trigger('click');
    expect(emptyQuickBind.emitted('update:show')?.[0]).toEqual([false]);
    expect(emptyQuickBind.emitted('manage-providers')).toHaveLength(1);
  });

  it('CertEditorModal & CertPushModal include offline workers in Push All and respect autoRenew checkbox', async () => {
    requestMock.mockResolvedValue({ success: true, cert: { domain: 'example.com' }, queuedCount: 2 });
    const offlineWorkers = [
      { id: 'w-1', name: 'Node1', publicHost: '1.1.1.1', online: false },
      { id: 'w-2', name: 'Node2', publicHost: '2.2.2.2', online: false },
    ];

    const { wrapper: editor } = mountWithPlugins(CertEditorModal, {
      pinia: false,
      props: {
        show: true,
        mode: 'auto',
        workers: offlineWorkers,
        dnsProviders: [{ id: 'cf-1', name: 'CF', type: 'cloudflare', isDefault: true, hasToken: true }],
      },
      stubs: {
        ...modalStubs,
        Tabs: { props: ['modelValue'], template: '<div><slot /></div>' },
        TabsList: PassThroughStub,
        TabsTrigger: { props: ['value', 'disabled'], template: '<button :disabled="disabled"><slot /></button>' },
      },
    });

    const pushAllBtn = editor.findAll('button').find((b) => b.text().includes('全部服务器 (2)'));
    expect(pushAllBtn.attributes('disabled')).toBeUndefined();

    await editor.get('[data-testid="cert-dns-domains-input"]').setValue('example.com');
    await editor.get('[data-testid="cert-auto-renew-checkbox"]').setValue(false);
    await editor.get('[data-testid="cert-editor-submit"]').trigger('click');
    await flushPromises();
    expect(JSON.parse(requestMock.mock.calls[0][1].body).autoRenew).toBe(false);

    const { wrapper: pushModal } = mountWithPlugins(CertPushModal, {
      pinia: false,
      props: {
        show: true,
        cert: { domain: 'example.com', daysLeft: 90, targetWorkerIds: [] },
        workers: offlineWorkers,
      },
      stubs: modalStubs,
    });

    const pushBtn = pushModal.findAll('button').find((b) => b.text().includes('一键分发至全部服务器 (2)'));
    expect(pushBtn.attributes('disabled')).toBeUndefined();
    await pushBtn.trigger('click');
    await flushPromises();
    expect(requestMock).toHaveBeenLastCalledWith('/api/agent/certs/example.com/push', {
      method: 'POST',
      body: JSON.stringify({ all: true }),
    });
  });
});

function mockShowToastOrExpect() {
  expect(showToastMock).toHaveBeenCalledWith('已添加 DNS 凭据「Cloudflare Edge」', 'success');
  return true;
}

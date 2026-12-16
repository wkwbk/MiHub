import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { nextTick } from 'vue';
import { createI18n } from '@/i18n/index.js';
import DnsRecordModal from '@/components/agents/modals/DnsRecordModal.vue';
import HostTelemetryBar from '@/components/agents/HostTelemetryBar.vue';
import DnsRecordsSection from '@/components/agents/domains-certs/DnsRecordsSection.vue';
import DomainsCertsTab from '@/components/agents/DomainsCertsTab.vue';
import DnsProvidersModal from '@/components/agents/modals/DnsProvidersModal.vue';
import CertEditorModal from '@/components/agents/modals/CertEditorModal.vue';
import CertPushModal from '@/components/agents/modals/CertPushModal.vue';
import SelfHostedSourceSelector from '@/components/modals/ProfileModal/SelfHostedSourceSelector.vue';
import ProfileMembersTab from '@/components/modals/ProfileSharesModal/ProfileMembersTab.vue';

const { mockRequest, mockApiPost, mockApiGet, mockApiPatch, mockApiDel, mockShowToast, mockConfirmAction } = vi.hoisted(
  () => ({
    mockRequest: vi.fn(),
    mockApiPost: vi.fn(),
    mockApiGet: vi.fn(),
    mockApiPatch: vi.fn(),
    mockApiDel: vi.fn(),
    mockShowToast: vi.fn(),
    mockConfirmAction: vi.fn(),
  }),
);

vi.mock('@/lib/http.js', () => ({
  request: (...args) => mockRequest(...args),
  downloadProtectedFile: vi.fn(),
  api: {
    get: (...args) => mockApiGet(...args),
    post: (...args) => mockApiPost(...args),
    patch: (...args) => mockApiPatch(...args),
    del: (...args) => mockApiDel(...args),
    put: vi.fn(),
  },
}));

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({ showToast: mockShowToast }),
}));

vi.mock('@/composables/useConfirm.js', () => ({
  confirmAction: (...args) => mockConfirmAction(...args),
}));

const PassThroughStub = { template: '<div><slot /></div>' };
const SelectStub = {
  props: ['modelValue', 'disabled'],
  emits: ['update:modelValue'],
  template: '<div class="select-stub"><slot /></div>',
};
const SwitchStub = {
  props: ['modelValue', 'disabled'],
  emits: ['update:modelValue'],
  template:
    '<input type="checkbox" :checked="Boolean(modelValue)" :disabled="Boolean(disabled)" @change="!disabled && $emit(\'update:modelValue\', $event.target.checked)" />',
};
const CheckboxStub = {
  props: ['modelValue', 'disabled'],
  emits: ['update:modelValue'],
  template:
    '<input type="checkbox" :checked="Boolean(modelValue)" :disabled="Boolean(disabled)" @change="!disabled && $emit(\'update:modelValue\', $event.target.checked)" />',
};

const commonStubs = {
  Dialog: PassThroughStub,
  DialogContent: PassThroughStub,
  DialogHeader: PassThroughStub,
  DialogTitle: PassThroughStub,
  DialogFooter: PassThroughStub,
  Select: SelectStub,
  SelectTrigger: PassThroughStub,
  SelectValue: PassThroughStub,
  SelectContent: PassThroughStub,
  SelectItem: { props: ['value'], template: '<div><slot /></div>' },
  Switch: SwitchStub,
  Checkbox: CheckboxStub,
  Teleport: true,
};

const mounted = [];

describe('DNS, DDNS, Certs, Previewer, and Members alignment refactors', () => {
  beforeEach(() => {
    mockRequest.mockReset();
    mockApiPost.mockReset();
    mockApiGet.mockReset();
    mockApiPatch.mockReset();
    mockApiDel.mockReset();
    mockShowToast.mockReset();
    mockConfirmAction.mockReset();
    mockConfirmAction.mockResolvedValue(true);
  });

  afterEach(() => {
    while (mounted.length > 0) {
      mounted.pop()?.unmount();
    }
    document.body.innerHTML = '';
  });

  it('DnsRecordModal enforces Aliyun/DNSPod TTL=600, prefers reportedPublicIpv4, locks DDNS on CNAME, and sends enableDdns: false on toggle off', async () => {
    mockRequest.mockResolvedValue({ success: true, action: 'updated', workerUpdated: true });

    const recordModal = mount(DnsRecordModal, {
      props: {
        show: true,
        mode: 'record',
        isCloudflareProvider: false,
        providerId: 'ali-1',
        zone: { id: 'example.com', name: 'example.com', status: 'active' },
        workers: [],
      },
      global: { plugins: [createI18n({ initialLocale: 'zh-CN' })], stubs: commonStubs },
    });
    mounted.push(recordModal);
    await flushPromises();

    const ttlInput = recordModal.get('input[type="number"]');
    expect(Number(ttlInput.element.value)).toBe(600);
    expect(ttlInput.attributes('min')).toBe('600');
    expect(ttlInput.attributes('placeholder')).toContain('≥600');

    const workers = [
      {
        id: 'wk-1',
        name: 'IP-Node',
        publicHost: 'edge1.example.com',
        reportedPublicHost: 'stale-cname.example.net',
        reportedPublicIpv4: '198.51.100.10',
        ddns: { enabled: true, recordName: 'edge1.example.com' },
      },
      {
        id: 'wk-2',
        name: 'CNAME-Node',
        publicHost: 'origin.example.net',
      },
    ];

    const quickWrapper = mount(DnsRecordModal, {
      props: {
        show: true,
        mode: 'quick-bind',
        isCloudflareProvider: false,
        providerId: 'ali-1',
        zone: { id: 'example.com', name: 'example.com', status: 'active' },
        workers,
        initialWorkerId: 'wk-1',
      },
      global: { plugins: [createI18n({ initialLocale: 'zh-CN' })], stubs: commonStubs },
    });
    mounted.push(quickWrapper);
    await flushPromises();

    expect(quickWrapper.text()).toContain('198.51.100.10');
    expect(quickWrapper.get('input[type="text"]').element.value).toBe('edge1');
    const ddnsSwitch = quickWrapper.get('[data-testid="dns-enable-ddns-switch"]');
    expect(ddnsSwitch.element.checked).toBe(true);
    expect(ddnsSwitch.attributes('disabled')).toBeUndefined();

    // Switch worker to CNAME-Node -> disables DDNS switch & shows CNAME hint
    const workerSelect = quickWrapper.findComponent(SelectStub);
    await workerSelect.vm.$emit('update:modelValue', 'wk-2');
    await nextTick();
    expect(quickWrapper.find('[data-testid="dns-ddns-cname-hint"]').exists()).toBe(true);
    expect(ddnsSwitch.attributes('disabled')).toBeDefined();
    expect(ddnsSwitch.element.checked).toBe(false);

    // Switch back to wk-1, turn DDNS OFF explicitly, submit -> sends enableDdns: false and ttl: 600
    await workerSelect.vm.$emit('update:modelValue', 'wk-1');
    await nextTick();
    await ddnsSwitch.setValue(false);
    await nextTick();
    await quickWrapper.get('[data-testid="dns-modal-submit"]').trigger('click');
    await flushPromises();

    const body = JSON.parse(mockRequest.mock.calls[0][1].body);
    expect(body).toEqual({
      type: 'A',
      name: 'edge1.example.com',
      content: '198.51.100.10',
      ttl: 600,
      workerId: 'wk-1',
      syncWorkerPublicHost: true,
      enableDdns: false,
    });
  });

  it('HostTelemetryBar renders IPv6 DDNS address and disables DDNS via PUT /ddns', async () => {
    mockRequest.mockResolvedValue({ success: true, ddns: { enabled: false } });

    const wrapper = mount(HostTelemetryBar, {
      props: {
        commandBusy: false,
        hideIp: false,
        worker: {
          id: 'wk-v6',
          name: 'V6-Only',
          publicHost: 'v6.example.com',
          os: 'linux',
          arch: 'amd64',
          version: '1.0.0',
          cores: { xray: { installed: true, running: true } },
          dryRun: false,
          configVersion: 1,
          appliedVersion: 1,
          inboundsCount: 0,
          online: true,
          lastSeen: new Date().toISOString(),
          ddns: {
            enabled: true,
            providerId: 'dp-1',
            zoneId: 'example.com',
            recordName: 'v6.example.com',
            ttl: 600,
            lastSyncedIpv6: '2001:db8::1',
          },
        },
      },
      global: { plugins: [createI18n({ initialLocale: 'zh-CN' })] },
    });
    mounted.push(wrapper);
    await flushPromises();

    const badge = wrapper.get('[data-testid="worker-ddns-badge"]');
    expect(badge.text()).toContain('2001:db8::1');

    await wrapper.get('[data-testid="worker-ddns-disable-btn"]').trigger('click');
    await flushPromises();

    expect(mockConfirmAction).toHaveBeenCalledTimes(1);
    expect(mockRequest).toHaveBeenCalledWith('/api/agent/workers/wk-v6/ddns', {
      method: 'PUT',
      body: JSON.stringify({
        enabled: false,
        providerId: 'dp-1',
        zoneId: 'example.com',
        recordName: 'v6.example.com',
        ttl: 600,
        lastSyncedIpv6: '2001:db8::1',
      }),
    });
    expect(wrapper.emitted('ddns-synced')).toBeTruthy();
  });

  it('DnsRecordsSection & DomainsCertsTab gate CF columns on Aliyun, handle missing-provider quick-bind, and toggle autoRenew', async () => {
    const sampleRec = {
      id: 'ali-r1',
      type: 'A',
      name: 'ali.example.com',
      content: '198.51.100.9',
      ttl: 600,
      comment: 'should-stay-hidden',
      tags: ['cf-tag'],
    };

    const section = mount(DnsRecordsSection, {
      props: {
        hasCfToken: true,
        loadingZones: false,
        loadingRecords: false,
        records: [sampleRec],
        filteredDnsRecords: [sampleRec],
        selectedDnsIds: [],
        selectableDnsIds: ['ali-r1'],
        allDnsSelected: false,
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
        isDnsRowSelected: () => false,
        formatDnsTimestamp: () => '2026-01-01',
      },
      global: { plugins: [createI18n({ initialLocale: 'zh-CN' })] },
    });
    mounted.push(section);

    expect(section.find('[data-testid="dns-sort-proxied"]').exists()).toBe(false);
    expect(section.find('[data-testid="dns-sort-comment"]').exists()).toBe(false);
    expect(section.find('[data-testid="dns-sort-createdOn"]').exists()).toBe(false);
    expect(section.find('[data-testid="dns-sort-modifiedOn"]').exists()).toBe(false);
    expect(section.text()).not.toContain('cf-tag');
    expect(section.text()).not.toContain('should-stay-hidden');

    // DomainsCertsTab with Aliyun provider + 1 DNS cert
    mockRequest.mockImplementation(async (url, init) => {
      if (url === '/api/agent/dns-providers') {
        return { success: true, providers: [{ id: 'ali-1', name: 'AliDNS', type: 'aliyun', isDefault: true, hasToken: true }] };
      }
      if (url === '/api/agent/certs' && (!init || !init.method)) {
        return {
          success: true,
          certs: [{ domain: 'ali.example.com', method: 'dns-01', autoRenew: true, autoSyncNewWorkers: false, daysLeft: 80 }],
        };
      }
      if (url.startsWith('/api/agent/dns/zones/example.com/dns')) {
        return { success: true, records: [sampleRec] };
      }
      if (url.startsWith('/api/agent/dns/zones')) {
        return { success: true, zones: [{ id: 'example.com', name: 'example.com', status: 'active' }] };
      }
      if (url === '/api/agent/certs/ali.example.com' && init?.method === 'PATCH') {
        return { success: true, cert: { domain: 'ali.example.com', method: 'dns-01', autoRenew: false, daysLeft: 80 } };
      }
      return { success: true };
    });

    const tab = mount(DomainsCertsTab, {
      props: { workers: [{ id: 'w-1', name: 'JP', publicHost: '1.2.3.4', online: true }] },
      global: { plugins: [createI18n({ initialLocale: 'zh-CN' })], stubs: commonStubs },
    });
    mounted.push(tab);
    await flushPromises();

    await tab.get('[data-testid="cert-auto-renew-toggle"]').setValue(false);
    await flushPromises();
    expect(mockRequest).toHaveBeenCalledWith('/api/agent/certs/ali.example.com', {
      method: 'PATCH',
      body: JSON.stringify({ autoRenew: false }),
    });

    // Switch to DNS subtab
    tab.vm.setActiveTab('dns');
    await flushPromises();
    expect(tab.find('[data-testid="dns-columns-trigger"]').exists()).toBe(false);
    expect(tab.get('[data-testid="dns-search-input"]').attributes('placeholder')).toBe('搜索名称或记录内容...');

    // DomainsCertsTab without providers: openQuickBindForWorker flashes error & opens DnsProvidersModal
    mockRequest.mockImplementation(async (url) => {
      if (url === '/api/agent/dns-providers') return { success: true, providers: [] };
      if (url === '/api/agent/certs') return { success: true, certs: [] };
      return { success: true };
    });
    const emptyTab = mount(DomainsCertsTab, {
      props: { workers: [{ id: 'w-1', name: 'JP', publicHost: '1.2.3.4', online: true }] },
      global: { plugins: [createI18n({ initialLocale: 'zh-CN' })], stubs: commonStubs },
    });
    mounted.push(emptyTab);
    await flushPromises();

    emptyTab.vm.openQuickBindForWorker('w-1');
    await nextTick();
    expect(emptyTab.emitted('flash')?.some(([msg, isErr]) => isErr && msg.includes('尚未配置 DNS API 凭据'))).toBe(true);
    expect(emptyTab.find('[data-testid="dns-provider-form"]').exists()).toBe(true);
  });

  it('DnsProvidersModal validates DNSPod token format, locks active default toggle, omits type on edit, and reports detached resources', async () => {
    mockRequest.mockResolvedValue({ success: true, detachedCerts: 1, detachedDdnsWorkers: 2 });

    const wrapper = mount(DnsProvidersModal, {
      props: {
        show: true,
        providers: [
          { id: 'cf-1', name: 'Main CF', type: 'cloudflare', isDefault: true, hasToken: true, tokenHint: 'tok••1' },
          { id: 'dp-1', name: 'Main DP', type: 'dnspod', isDefault: false, hasToken: true, tokenHint: '123••ab' },
        ],
      },
      global: { plugins: [createI18n({ initialLocale: 'zh-CN' })], stubs: commonStubs },
    });
    mounted.push(wrapper);
    await flushPromises();

    // Edit dp-1 with invalid DNSPod token format
    const editButtons = wrapper.findAll('button').filter((b) => b.text().trim() === '编辑');
    await editButtons[1].trigger('click');
    await nextTick();
    await wrapper.get('[data-testid="dns-provider-token-input"]').setValue('invalid-without-comma');
    await wrapper.get('[data-testid="dns-provider-submit-btn"]').trigger('click');
    await flushPromises();
    expect(mockRequest).not.toHaveBeenCalled();
    expect(wrapper.emitted('flash')?.pop()).toEqual(['DNSPod 凭据格式须为 ID,Token（逗号两侧不能为空）', true]);

    // Valid edit omits `type`
    await wrapper.get('[data-testid="dns-provider-token-input"]').setValue('12345,secret-tok');
    await wrapper.get('[data-testid="dns-provider-submit-btn"]').trigger('click');
    await flushPromises();
    expect(mockRequest).toHaveBeenCalledWith('/api/agent/dns-providers/dp-1', {
      method: 'PUT',
      body: JSON.stringify({ name: 'Main DP', isDefault: false, apiToken: '12345,secret-tok' }),
    });

    // Edit default cf-1: default switch disabled & omits isDefault on PUT
    await editButtons[0].trigger('click');
    await nextTick();
    const formSwitches = wrapper.get('[data-testid="dns-provider-form"]').findAllComponents(SwitchStub);
    expect(formSwitches[0].props('disabled')).toBe(true);
    await wrapper.get('[data-testid="dns-provider-submit-btn"]').trigger('click');
    await flushPromises();
    expect(mockRequest).toHaveBeenLastCalledWith('/api/agent/dns-providers/cf-1', {
      method: 'PUT',
      body: JSON.stringify({ name: 'Main CF' }),
    });

    // Delete with detached counts
    await wrapper.findAll('[data-testid="dns-provider-delete-btn"]')[1].trigger('click');
    await flushPromises();
    expect(wrapper.emitted('flash')?.pop()[0]).toContain('已解除 1 张证书关联，已停用 2 台服务器 DDNS');
  });

  it('CertEditorModal & CertPushModal include offline workers in Push All and respect autoRenew checkbox', async () => {
    mockRequest.mockResolvedValue({ success: true, cert: { domain: 'example.com' }, queuedCount: 2 });

    const offlineWorkers = [
      { id: 'w-1', name: 'Node1', publicHost: '1.1.1.1', online: true },
      { id: 'w-2', name: 'Node2', publicHost: '2.2.2.2', online: false },
    ];

    const editor = mount(CertEditorModal, {
      props: {
        show: true,
        mode: 'auto',
        workers: [{ ...offlineWorkers[0], online: false }, offlineWorkers[1]],
        dnsProviders: [{ id: 'cf-1', name: 'CF', type: 'cloudflare', isDefault: true, hasToken: true }],
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          ...commonStubs,
          Tabs: { props: ['modelValue'], template: '<div><slot /></div>' },
          TabsList: PassThroughStub,
          TabsTrigger: { props: ['value', 'disabled'], template: '<button :disabled="disabled"><slot /></button>' },
        },
      },
    });
    mounted.push(editor);

    const pushAllBtn = editor.findAll('button').find((b) => b.text().includes('全部服务器 (2)'));
    expect(pushAllBtn).toBeTruthy();
    expect(pushAllBtn.attributes('disabled')).toBeUndefined();

    await editor.get('[data-testid="cert-dns-domains-input"]').setValue('example.com');
    await editor.get('[data-testid="cert-auto-renew-checkbox"]').setValue(false);
    await editor.get('[data-testid="cert-editor-submit"]').trigger('click');
    await flushPromises();

    const issueBody = JSON.parse(mockRequest.mock.calls[0][1].body);
    expect(issueBody.autoRenew).toBe(false);

    const pushModal = mount(CertPushModal, {
      props: {
        show: true,
        cert: { domain: 'example.com', daysLeft: 90, targetWorkerIds: [] },
        workers: [{ ...offlineWorkers[0], online: false }, offlineWorkers[1]],
      },
      global: { plugins: [createI18n({ initialLocale: 'zh-CN' })], stubs: commonStubs },
    });
    mounted.push(pushModal);

    const pushBtn = pushModal.findAll('button').find((b) => b.text().includes('一键分发至全部服务器 (2)'));
    expect(pushBtn).toBeTruthy();
    expect(pushBtn.attributes('disabled')).toBeUndefined();
    await pushBtn.trigger('click');
    await flushPromises();
    expect(mockRequest).toHaveBeenLastCalledWith('/api/agent/certs/example.com/push', {
      method: 'POST',
      body: JSON.stringify({ all: true }),
    });
  });

  it('SelfHostedSourceSelector renders per-inbound estimatedNodeCount and accurate override_only label', async () => {
    mockApiPost.mockResolvedValue({
      success: true,
      data: {
        matchedWorkers: [{ id: 'w-1', name: 'JP', online: true, inboundCount: 1 }],
        matchedInbounds: [
          {
            id: 'ib-1',
            workerId: 'w-1',
            workerName: 'JP',
            workerOnline: true,
            remark: 'VLESS',
            protocol: 'vless',
            core: 'xray',
            port: 443,
            hostOverrideCount: 2,
            variantCount: 3,
            estimatedNodeCount: 1,
          },
        ],
        summary: {
          totalWorkers: 1,
          onlineWorkers: 1,
          offlineWorkers: 0,
          totalInbounds: 1,
          activeInbounds: 1,
          skippedOfflineInbounds: 0,
          totalVariants: 3,
          estimatedNodeCount: 1,
        },
      },
    });

    const wrapper = mount(SelfHostedSourceSelector, {
      props: {
        modelValue: { enabled: true, mode: 'all', hostOverrideMode: 'direct_only' },
        workers: [{ id: 'w-1', name: 'JP', publicHost: '1.1.1.1', online: true }],
        inbounds: [],
      },
      global: { plugins: [createI18n({ initialLocale: 'zh-CN' })], stubs: commonStubs },
    });
    mounted.push(wrapper);

    const refreshBtn = wrapper.findAll('button').find((b) => b.text().includes('刷新预览'));
    expect(refreshBtn).toBeTruthy();
    await refreshBtn.trigger('click');
    await flushPromises();
    expect(wrapper.get('[data-testid="self-hosted-live-preview"]').text()).toContain('1 个节点');
    expect(wrapper.get('[data-testid="self-hosted-live-preview"]').text()).not.toContain('3 个节点');

    await wrapper.get('[data-testid="self-hosted-advanced-toggle"]').trigger('click');
    await flushPromises();
    expect(wrapper.text()).toContain('仅输出优选域名（无优选时跳过该入站）');
  });

  it('ProfileMembersTab reads res.userDeleted to distinguish deleted vs retained user account toast', async () => {
    const memberList = [
      {
        profileId: 'prof-1',
        memberId: 'm-1',
        member: {
          id: 'm-1',
          email: 'alice',
          enable: true,
          up: 0,
          down: 0,
          totalGB: 0,
          expiryTime: 0,
          inboundIds: [],
        },
      },
    ];
    mockApiGet.mockImplementation(async (url) => {
      if (url.includes('/members') && url.includes('/profiles/')) {
        return { success: true, data: memberList };
      }
      return { success: true, data: [] };
    });

    const wrapper = mount(ProfileMembersTab, {
      props: {
        profile: { id: 'prof-1', name: 'Main Profile' },
        profileToken: 'sub',
        active: true,
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          ...commonStubs,
          ConfirmPopover: {
            props: ['title', 'confirmText'],
            emits: ['confirm'],
            template:
              '<div><slot name="description" /><button type="button" data-testid="remove-confirm-btn" @click="$emit(\'confirm\')" /></div>',
          },
        },
      },
    });
    mounted.push(wrapper);
    await flushPromises();

    // Case 1: deleteUser checkbox checked, user retained because linked elsewhere
    mockApiDel.mockResolvedValueOnce({ success: true, userDeleted: false });
    await wrapper.findComponent(CheckboxStub).setValue(true);
    await wrapper.get('[data-testid="remove-confirm-btn"]').trigger('click');
    await flushPromises();
    expect(mockShowToast).toHaveBeenLastCalledWith(
      '已从该订阅组移出用户（该用户仍关联其他订阅组，账号已保留）',
      'success',
    );

    // Case 2: userDeleted === true
    mockApiDel.mockResolvedValueOnce({ success: true, userDeleted: true });
    await wrapper.findComponent(CheckboxStub).setValue(true);
    await wrapper.get('[data-testid="remove-confirm-btn"]').trigger('click');
    await flushPromises();
    expect(mockShowToast).toHaveBeenLastCalledWith('已移出并清理用户账号', 'success');
  });
});

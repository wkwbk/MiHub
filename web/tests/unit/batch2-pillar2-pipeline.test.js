import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia } from 'pinia';
import { createI18n } from '@/i18n/index.js';
import OnboardHostModal from '@/components/agents/modals/OnboardHostModal.vue';
import DnsRecordModal from '@/components/agents/modals/DnsRecordModal.vue';
import InboundEditorModal from '@/components/agents/modals/InboundEditorModal.vue';
import PanelTlsSettingsCard from '@/components/settings/sections/PanelTlsSettingsCard.vue';
import { Select } from '@/components/ui/select/index.js';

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

const ButtonStub = {
  props: ['disabled', 'type', 'variant'],
  emits: ['click'],
  template:
    '<button :type="type || \'button\'" :disabled="disabled" @click="$emit(\'click\', $event)"><slot /></button>',
};

const SwitchStub = {
  props: ['modelValue', 'disabled'],
  emits: ['update:modelValue'],
  template:
    '<input type="checkbox" :checked="Boolean(modelValue)" :disabled="disabled" @change="$emit(\'update:modelValue\', $event.target.checked)" />',
};

describe('Batch 2 Pillar 2 host/DNS/cert/panel-TLS pipeline', () => {
  beforeEach(() => {
    requestMock.mockReset();
    showToastMock.mockReset();
    document.body.innerHTML = '';
  });

  afterEach(() => {
    vi.clearAllMocks();
  });

  it('OnboardHostModal injects githubProxy prefix/flags, pull proxy, and tlsInsecure flags', async () => {
    const wrapper = mount(OnboardHostModal, {
      attachTo: document.body,
      props: {
        show: true,
        endpoint: 'https://panel.example.com',
        hasToken: true,
        tempToken: 'wk-secret-token',
        githubProxy: 'https://ghfast.top',
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          Teleport: true,
        },
      },
    });
    await flushPromises();

    let snippet = wrapper.get('pre').text();
    expect(snippet).toContain(
      'curl -fsSL https://ghfast.top/https://raw.githubusercontent.com/wkwbk/MiHub/main/deploy/scripts/mihub-worker.sh',
    );
    expect(snippet).toContain('--github-proxy "https://ghfast.top"');

    await wrapper.get('[data-testid="onboard-pull-proxy-input"]').setValue('socks5://127.0.0.1:7890');
    await wrapper.get('[data-testid="onboard-tls-insecure-switch"]').trigger('click');
    await flushPromises();

    snippet = wrapper.get('pre').text();
    expect(snippet).toContain('--proxy "socks5://127.0.0.1:7890"');
    expect(snippet).toContain('--tls-insecure');
    wrapper.unmount();
  });

  it('OnboardHostModal shows WebSocket wait-online banner when a new worker connects and supports Pull worker editing', async () => {
    const workersRef = [
      { id: 'wk-existing', name: 'Existing', publicHost: '1.1.1.1', online: true, connectionMode: 'pull' },
    ];
    const wrapper = mount(OnboardHostModal, {
      props: {
        show: true,
        endpoint: 'https://panel.example.com',
        hasToken: true,
        workers: workersRef,
        streamStatus: 'connected',
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          Dialog: PassThroughStub,
          DialogContent: PassThroughStub,
          DialogHeader: PassThroughStub,
          DialogTitle: PassThroughStub,
          DialogFooter: PassThroughStub,
          Tabs: PassThroughStub,
          TabsList: PassThroughStub,
          TabsTrigger: PassThroughStub,
          Switch: SwitchStub,
          Button: ButtonStub,
          SettingHelpTip: true,
        },
      },
    });
    await flushPromises();

    const waitBar = wrapper.get('[data-testid="onboard-wait-online-bar"]');
    expect(waitBar.text()).toContain('WebSocket 实时监听中');
    expect(wrapper.find('[data-testid="onboard-view-online-host-btn"]').exists()).toBe(false);

    // Simulate WebSocket reporting a new worker online
    await wrapper.setProps({
      workers: [
        ...workersRef,
        { id: 'wk-new', name: 'SG-01', publicHost: '203.0.113.88', online: true, connectionMode: 'pull' },
      ],
    });
    await flushPromises();

    expect(wrapper.get('[data-testid="onboard-wait-online-bar"]').text()).toContain('SG-01');
    await wrapper.get('[data-testid="onboard-view-online-host-btn"]').trigger('click');
    expect(wrapper.emitted('select-worker')?.[0]).toEqual(['wk-new']);
    wrapper.unmount();

    // Edit Pull worker metadata
    requestMock.mockResolvedValueOnce({
      success: true,
      worker: { id: 'wk-new', name: 'SG-Updated', region: 'SG', tags: ['Default', 'Prod'], publicHost: 'sg.example.com' },
    });
    const editWrapper = mount(OnboardHostModal, {
      props: {
        show: true,
        endpoint: 'https://panel.example.com',
        hasToken: true,
        tags: ['Prod', 'Staging'],
        editingWorker: {
          id: 'wk-new',
          name: 'SG-01',
          region: 'SG',
          tags: ['Default'],
          publicHost: '203.0.113.88',
          connectionMode: 'pull',
          online: true,
        },
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          Dialog: PassThroughStub,
          DialogContent: PassThroughStub,
          DialogHeader: PassThroughStub,
          DialogTitle: PassThroughStub,
          DialogFooter: PassThroughStub,
          Tabs: PassThroughStub,
          TabsList: PassThroughStub,
          TabsTrigger: PassThroughStub,
          Switch: SwitchStub,
          Button: ButtonStub,
          SettingHelpTip: true,
        },
      },
    });
    await flushPromises();

    const tagsCombo = editWrapper.get('[data-testid="onboard-pull-tags-input"] input[role="combobox"]');
    await tagsCombo.setValue('Prod');
    await tagsCombo.trigger('keydown', { key: 'Enter' });
    await editWrapper.get('[data-testid="onboard-save-pull-btn"]').trigger('click');
    await flushPromises();

    expect(requestMock).toHaveBeenCalledWith(
      '/api/agent/workers/wk-new',
      expect.objectContaining({
        method: 'PUT',
      }),
    );
    const patchBody = JSON.parse(requestMock.mock.calls[0][1].body);
    expect(patchBody.tags).toEqual(['Default', 'Prod']);
    expect(patchBody.group).toBeUndefined();
    editWrapper.unmount();
  });

  it('DnsRecordModal quick-bind uses reportedPublicHost and posts upsert with syncWorkerPublicHost', async () => {
    requestMock.mockResolvedValue({
      success: true,
      action: 'updated',
      workerUpdated: true,
      publicHost: 'us1.example.com',
      record: { id: 'r1', type: 'A', name: 'us1.example.com', content: '198.51.100.77', ttl: 1, proxied: false },
    });

    const wrapper = mount(DnsRecordModal, {
      props: {
        show: true,
        mode: 'quick-bind',
        zone: { id: 'zone-1', name: 'example.com', status: 'active' },
        initialWorkerId: 'wk-2',
        workers: [
          { id: 'wk-1', name: 'JP-01', publicHost: '203.0.113.1' },
          {
            id: 'wk-2',
            name: 'US-02',
            publicHost: 'old.example.com',
            reportedPublicHost: '198.51.100.77',
          },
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
          Select: PassThroughStub,
          SelectTrigger: PassThroughStub,
          SelectValue: PassThroughStub,
          SelectContent: PassThroughStub,
          SelectItem: PassThroughStub,
          Switch: SwitchStub,
          Button: ButtonStub,
        },
      },
    });
    await flushPromises();

    expect(wrapper.text()).toContain('198.51.100.77');
    await wrapper.get('input[placeholder*="前缀"]').setValue('us1');
    await wrapper.get('[data-testid="dns-modal-submit"]').trigger('click');
    await flushPromises();

    expect(requestMock).toHaveBeenCalledTimes(1);
    const [url, opts] = requestMock.mock.calls[0];
    expect(url).toBe('/api/agent/dns/zones/zone-1/dns/upsert');
    expect(opts.method).toBe('POST');
    const body = JSON.parse(opts.body);
    expect(body).toEqual({
      type: 'A',
      name: 'us1.example.com',
      content: '198.51.100.77',
      ttl: 1,
      proxied: false,
      workerId: 'wk-2',
      syncWorkerPublicHost: true,
      enableDdns: false,
    });
    wrapper.unmount();
  });

  it('InboundEditorModal lists Master managed certs and submits managedCertDomain when selected', async () => {
    requestMock.mockImplementation(async (url) => {
      if (url === '/api/agent/certs') {
        return {
          success: true,
          certs: [
            {
              domain: '*.edge.example.com',
              domains: ['*.edge.example.com', 'edge.example.com'],
              daysLeft: 65,
              method: 'dns-01',
              autoRenew: true,
              autoSyncNewWorkers: true,
            },
          ],
        };
      }
      if (url === '/api/agent/inbounds') {
        return { success: true, inbound: { id: 'ib-new' }, syncedCount: 1 };
      }
      return { success: true };
    });

    const SelectStub = {
      props: ['modelValue'],
      emits: ['update:modelValue'],
      template:
        '<select :value="modelValue" @change="$emit(\'update:modelValue\', $event.target.value)"><slot /></select>',
    };
    const SelectItemStub = {
      props: ['value'],
      template: '<option :value="value"><slot /></option>',
    };

    const wrapper = mount(InboundEditorModal, {
      props: {
        show: true,
        editingInbound: null,
        workers: [{ id: 'wk-1', name: 'Tokyo', publicHost: 'edge.example.com', online: true, cores: { xray: { installed: true, running: false } } }],
        defaultWorkerId: 'wk-1',
        inboundsCount: 0,
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          Dialog: PassThroughStub,
          DialogContent: PassThroughStub,
          DialogHeader: PassThroughStub,
          DialogTitle: PassThroughStub,
          DialogFooter: PassThroughStub,
          Tabs: {
            props: ['modelValue'],
            template: '<div><slot /></div>',
          },
          TabsList: PassThroughStub,
          TabsTrigger: {
            props: ['value'],
            template: '<button type="button" @click="$parent.$parent?.$emit?.(\'update:modelValue\', value)"><slot /></button>',
          },
          Select: SelectStub,
          SelectGroup: PassThroughStub,
          SelectLabel: PassThroughStub,
          SelectTrigger: PassThroughStub,
          SelectValue: PassThroughStub,
          SelectContent: PassThroughStub,
          SelectItem: SelectItemStub,
          Switch: SwitchStub,
          Button: ButtonStub,
          InboundFallbacksEditor: true,
          InboundSockoptSection: true,
          RealityScannerModal: true,
        },
      },
    });
    await flushPromises();

    // Switch to network tab via tab trigger button containing "传输"
    const netTabBtn = wrapper.findAll('button').find((b) => b.text().includes('传输'));
    expect(netTabBtn).toBeTruthy();
    await netTabBtn.trigger('click');
    await flushPromises();

    // Switch security to tls (default for vless may be reality)
    const selects = wrapper.findAll('select');
    const secSelect = selects.find((s) => s.html().includes('value="tls"'));
    if (secSelect) {
      await secSelect.setValue('tls');
      await flushPromises();
    }

    const certSelect = wrapper.findAll('select').find((s) => s.html().includes('master:*.edge.example.com'));
    expect(certSelect).toBeTruthy();
    await certSelect.setValue('master:*.edge.example.com');
    await flushPromises();

    const saveBtn = wrapper.findAll('button').find((b) => b.text().includes('保存并同步'));
    expect(saveBtn).toBeTruthy();
    await saveBtn.trigger('click');
    await flushPromises();

    const postCall = requestMock.mock.calls.find(([u, o]) => u === '/api/agent/inbounds' && o?.method === 'POST');
    expect(postCall).toBeTruthy();
    const sent = JSON.parse(postCall[1].body);
    expect(sent.managedCertDomain).toBe('*.edge.example.com');
    expect(sent.shareHost).toBe('edge.example.com');
    expect(sent.streamSettings.security).toBe('tls');
    expect(sent.streamSettings.tlsSettings.certFile).toContain('_wildcard.edge.example.com/fullchain.pem');
    expect(sent.streamSettings.tlsSettings.serverName).toBe('edge.example.com');
    wrapper.unmount();
  });

  it('PanelTlsSettingsCard selects Master managed cert and submits managedCertDomain', async () => {
    requestMock.mockImplementation(async (url, opts) => {
      if (url === '/api/system/tls' && (!opts || opts.method !== 'PUT')) {
        return {
          success: true,
          tls: {
            enabled: false,
            active: false,
            source: 'none',
            managedByEnv: false,
            disabledByEnv: false,
            desktopMode: false,
            listenAddr: '0.0.0.0:18080',
            certFile: '',
            keyFile: '',
            restartRequired: false,
          },
          managedCerts: [
            {
              domain: 'panel.example.com',
              daysLeft: 80,
              certFile: '/data/certs/panel.example.com/fullchain.pem',
              keyFile: '/data/certs/panel.example.com/privkey.pem',
            },
          ],
        };
      }
      if (url === '/api/system/tls/test') {
        return {
          success: true,
          certInfo: {
            subject: 'panel.example.com',
            issuer: 'ZeroSSL',
            notBefore: '2026-01-01T00:00:00Z',
            notAfter: '2026-04-01T00:00:00Z',
            daysLeft: 80,
            fingerprintSha256: 'AA:BB',
          },
        };
      }
      if (url === '/api/system/tls' && opts?.method === 'PUT') {
        return {
          success: true,
          restartRequired: true,
          tls: {
            enabled: true,
            active: false,
            source: 'db',
            managedByEnv: false,
            disabledByEnv: false,
            desktopMode: false,
            listenAddr: '0.0.0.0:18080',
            certFile: '/data/certs/panel.example.com/fullchain.pem',
            keyFile: '/data/certs/panel.example.com/privkey.pem',
            restartRequired: true,
          },
        };
      }
      return { success: true };
    });

    const wrapper = mount(PanelTlsSettingsCard, {
      attachTo: document.body,
      global: {
        plugins: [createPinia(), createI18n({ initialLocale: 'zh-CN' })],
        stubs: { Teleport: true },
      },
    });
    await flushPromises();

    const selectComp = wrapper
      .findAllComponents(Select)
      .find((s) => s.find('[data-testid="panel-tls-managed-cert-select"]').exists());
    await selectComp.vm.$emit('update:modelValue', 'panel.example.com');
    await flushPromises();

    expect(wrapper.get('[data-testid="panel-tls-cert-input"]').element.value).toBe(
      '/data/certs/panel.example.com/fullchain.pem',
    );

    await wrapper.get('[data-testid="panel-tls-verify-btn"]').trigger('click');
    await flushPromises();
    const testCall = requestMock.mock.calls.find(([u]) => u === '/api/system/tls/test');
    expect(JSON.parse(testCall[1].body).managedCertDomain).toBe('panel.example.com');

    await wrapper.get('[data-testid="panel-tls-save-btn"]').trigger('click');
    await flushPromises();
    const saveCall = requestMock.mock.calls.find(([u, o]) => u === '/api/system/tls' && o?.method === 'PUT');
    expect(JSON.parse(saveCall[1].body)).toEqual({
      enabled: true,
      certFile: '/data/certs/panel.example.com/fullchain.pem',
      keyFile: '/data/certs/panel.example.com/privkey.pem',
      managedCertDomain: 'panel.example.com',
    });
    wrapper.unmount();
  });
});

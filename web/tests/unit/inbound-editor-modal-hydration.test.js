import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { nextTick, defineComponent } from 'vue';
import { flushPromises, mount } from '@vue/test-utils';
import { createI18n } from '@/i18n/index.js';
import InboundEditorModal from '@/components/agents/modals/InboundEditorModal.vue';
import InboundTemplateModal from '@/components/agents/modals/InboundTemplateModal.vue';
import { useInboundEditorForm } from '@/components/agents/modals/inbound-editor/useInboundEditorForm.js';
import {
  ButtonStub,
  CheckboxStub,
  DIALOG_STUBS,
  NATIVE_SELECT_STUBS,
  SwitchStub,
  TABS_STUBS,
} from '../helpers/stubs.js';

const requestMock = vi.hoisted(() => vi.fn());

vi.mock('@/lib/http.js', () => ({
  request: (...args) => requestMock(...args),
}));

const PassThroughStub = {
  template: '<div><slot /></div>',
};

function mountInboundModal(props) {
  return mount(InboundEditorModal, {
    props,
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
        Select: PassThroughStub,
        SelectGroup: PassThroughStub,
        SelectLabel: PassThroughStub,
        SelectTrigger: PassThroughStub,
        SelectValue: PassThroughStub,
        SelectContent: PassThroughStub,
        SelectItem: PassThroughStub,
        Switch: true,
        Button: ButtonStub,
        InboundFallbacksEditor: true,
        InboundSockoptSection: true,
        RealityScannerModal: true,
      },
    },
  });
}

describe('InboundEditorModal edit hydration guard', () => {
  beforeEach(() => {
    requestMock.mockReset();
    requestMock.mockResolvedValue({ success: true, inbound: { id: 'ib-1' } });
  });

  afterEach(() => {
    vi.clearAllMocks();
  });

  it('does not let protocol watcher overwrite hysteria2 ALPN or allowInsecure when editing', async () => {
    const wrapper = mountInboundModal({
      show: false,
      editingInbound: {
        id: 'ib-hy2',
        workerId: 'wk-1',
        tag: 'hy2-tag',
        remark: 'My Hysteria2',
        protocol: 'hysteria2',
        port: 8443,
        listen: '0.0.0.0',
        enabled: true,
        streamSettings: {
          network: 'udp',
          security: 'tls',
          tlsSettings: {
            serverName: 'edge.example.com',
            alpn: ['h3', 'h2'],
            certFile: '',
            keyFile: '',
            allowInsecure: false,
          },
        },
        hysteria2Settings: {
          upMbps: 100,
          downMbps: 200,
        },
      },
      workers: [{ id: 'wk-1', name: 'Worker 1', publicHost: 'edge.example.com', online: true }],
      defaultWorkerId: 'wk-1',
      inboundsCount: 1,
    });

    await wrapper.setProps({ show: true });
    await nextTick();
    await flushPromises();

    const saveBtn = wrapper.findAll('button').find((b) => b.text().includes('保存并同步节点'));
    expect(saveBtn).toBeTruthy();
    await saveBtn.trigger('click');
    await flushPromises();

    const saveCalls = requestMock.mock.calls.filter(([u]) => u === '/api/agent/inbounds/ib-hy2');
    expect(saveCalls).toHaveLength(1);
    const [url, options] = saveCalls[0];
    expect(url).toBe('/api/agent/inbounds/ib-hy2');
    const submitted = JSON.parse(options.body);
    expect(submitted.protocol).toBe('hysteria2');
    expect(submitted.streamSettings.network).toBe('udp');
    expect(submitted.streamSettings.security).toBe('tls');
    expect(submitted.streamSettings.tlsSettings.alpn).toEqual(['h3', 'h2']);
    expect(submitted.streamSettings.tlsSettings.allowInsecure).toBe(false);
  });

  it('preserves custom anytls ALPN and allowInsecure=false when mounted open immediately', async () => {
    const wrapper = mountInboundModal({
      show: true,
      editingInbound: {
        id: 'ib-anytls',
        workerId: 'wk-1',
        tag: 'anytls-tag',
        remark: 'AnyTLS Custom',
        protocol: 'anytls',
        port: 10443,
        listen: '0.0.0.0',
        enabled: true,
        streamSettings: {
          network: 'tcp',
          security: 'tls',
          tlsSettings: {
            serverName: 'anytls.example.com',
            alpn: ['http/1.1'],
            certFile: '',
            keyFile: '',
            allowInsecure: false,
          },
        },
      },
      workers: [{ id: 'wk-1', name: 'Worker 1', publicHost: 'anytls.example.com', online: true }],
      defaultWorkerId: 'wk-1',
      inboundsCount: 1,
    });

    await nextTick();
    await flushPromises();

    const saveBtn = wrapper.findAll('button').find((b) => b.text().includes('保存并同步节点'));
    expect(saveBtn).toBeTruthy();
    await saveBtn.trigger('click');
    await flushPromises();

    const saveCalls = requestMock.mock.calls.filter(([u]) => String(u).startsWith('/api/agent/inbounds'));
    expect(saveCalls).toHaveLength(1);
    const submitted = JSON.parse(saveCalls[0][1].body);
    expect(submitted.protocol).toBe('anytls');
    expect(submitted.streamSettings.tlsSettings.alpn).toEqual(['http/1.1']);
    expect(submitted.streamSettings.tlsSettings.allowInsecure).toBe(false);
  });

  it('fills node.<apex> for wildcard-only certs and apex only when included in dnsNames', () => {
    const mountEditor = (certs) => {
      let captured;
      const Harness = defineComponent({
        setup() {
          captured = useInboundEditorForm(
            {
              show: true,
              editingInbound: null,
              workers: [{ id: 'wk-1', name: 'Edge-1', publicHost: '1.2.3.4', online: true, certs }],
              defaultWorkerId: 'wk-1',
              inboundsCount: 0,
            },
            { onClose: vi.fn(), onSaved: vi.fn(), onRefreshWorkers: vi.fn(), onFlash: vi.fn() },
          );
          return () => null;
        },
      });
      const wrapper = mount(Harness, { global: { plugins: [createI18n({ initialLocale: 'zh-CN' })] } });
      return { editor: captured, wrapper };
    };

    const wildOnly = mountEditor([
      {
        domain: '*.example.com',
        dnsNames: ['*.example.com'],
        certFile: '/certs/wild/fullchain.pem',
        keyFile: '/certs/wild/privkey.pem',
        daysLeft: 60,
      },
    ]);
    wildOnly.editor.handleTlsCertSelect('*.example.com');
    expect(wildOnly.editor.form.tlsServerName).toBe('node.example.com');
    wildOnly.wrapper.unmount();

    const wildPlusApex = mountEditor([
      {
        domain: '*.example.com',
        dnsNames: ['*.example.com', 'example.com'],
        certFile: '/certs/wild/fullchain.pem',
        keyFile: '/certs/wild/privkey.pem',
        daysLeft: 60,
      },
    ]);
    wildPlusApex.editor.handleTlsCertSelect('*.example.com');
    expect(wildPlusApex.editor.form.tlsServerName).toBe('example.com');
    wildPlusApex.wrapper.unmount();
  });

  it('matches secondary exact and wildcard SANs in InboundTemplateModal preflight', async () => {
    const wrapper = mount(InboundTemplateModal, {
      props: {
        show: true,
        defaultWorkerIds: ['wk-1'],
        workers: [
          {
            id: 'wk-1',
            name: 'Edge-SAN',
            publicHost: '198.51.100.1',
            online: true,
            certs: [
              {
                domain: 'primary.example.com',
                dnsNames: ['primary.example.com', 'alt.example.com', '*.edge.example.com'],
                certFile: '/certs/san/fullchain.pem',
                keyFile: '/certs/san/privkey.pem',
                daysLeft: 60,
              },
            ],
          },
        ],
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        stubs: { ...DIALOG_STUBS, Button: ButtonStub, Checkbox: CheckboxStub },
      },
    });

    await nextTick();
    const checkboxes = wrapper.findAll('input[type="checkbox"]');
    await checkboxes[checkboxes.length - 2].setValue(true);
    await nextTick();

    const sniInput = wrapper.findAll('input[type="text"]')[0];
    await sniInput.setValue('alt.example.com');
    await nextTick();
    expect(wrapper.text()).toContain('证书预检通过');

    await sniInput.setValue('jp.edge.example.com');
    await nextTick();
    expect(wrapper.text()).toContain('证书预检通过');

    await sniInput.setValue('other.invalid');
    await nextTick();
    expect(wrapper.text()).toContain('不匹配域名 other.invalid');
  });

  it('lists Master managed certs and submits managedCertDomain when selected', async () => {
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
      if (url === '/api/agent/inbounds') return { success: true, inbound: { id: 'ib-new' }, syncedCount: 1 };
      return { success: true };
    });

    const wrapper = mount(InboundEditorModal, {
      props: {
        show: true,
        editingInbound: null,
        workers: [
          {
            id: 'wk-1',
            name: 'Tokyo',
            publicHost: 'edge.example.com',
            online: true,
            cores: { xray: { installed: true, running: false } },
          },
        ],
        defaultWorkerId: 'wk-1',
        inboundsCount: 0,
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          ...DIALOG_STUBS,
          ...TABS_STUBS,
          ...NATIVE_SELECT_STUBS,
          SelectGroup: { template: '<div><slot /></div>' },
          SelectLabel: { template: '<div><slot /></div>' },
          Switch: SwitchStub,
          Button: ButtonStub,
          InboundFallbacksEditor: true,
          InboundSockoptSection: true,
          RealityScannerModal: true,
        },
      },
    });
    await flushPromises();

    await wrapper
      .findAll('button')
      .find((b) => b.text().includes('传输'))
      .trigger('click');
    await flushPromises();

    const secSelect = wrapper.findAll('select').find((s) => s.html().includes('value="tls"'));
    if (secSelect) {
      await secSelect.setValue('tls');
      await flushPromises();
    }

    const certSelect = wrapper.findAll('select').find((s) => s.html().includes('master:*.edge.example.com'));
    expect(certSelect).toBeTruthy();
    await certSelect.setValue('master:*.edge.example.com');
    await flushPromises();

    await wrapper
      .findAll('button')
      .find((b) => b.text().includes('保存并同步'))
      .trigger('click');
    await flushPromises();

    const postCall = requestMock.mock.calls.find(([u, o]) => u === '/api/agent/inbounds' && o?.method === 'POST');
    expect(postCall).toBeTruthy();
    const sent = JSON.parse(postCall[1].body);
    expect(sent.managedCertDomain).toBe('*.edge.example.com');
    expect(sent.shareHost).toBe('edge.example.com');
    expect(sent.streamSettings.security).toBe('tls');
    expect(sent.streamSettings.tlsSettings.certFile).toContain('_wildcard.edge.example.com/fullchain.pem');
    expect(sent.streamSettings.tlsSettings.serverName).toBe('edge.example.com');
  });
});

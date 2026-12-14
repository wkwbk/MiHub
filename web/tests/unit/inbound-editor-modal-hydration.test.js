import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { nextTick } from 'vue';
import { flushPromises, mount } from '@vue/test-utils';
import { createI18n } from '@/i18n/index.js';
import InboundEditorModal from '@/components/agents/modals/InboundEditorModal.vue';

const requestMock = vi.hoisted(() => vi.fn());

vi.mock('@/lib/http.js', () => ({
  request: (...args) => requestMock(...args),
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
});

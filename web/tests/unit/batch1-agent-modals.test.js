import { beforeEach, describe, expect, it, vi } from 'vitest';
import { defineComponent, nextTick } from 'vue';
import { flushPromises, mount } from '@vue/test-utils';
import { createI18n, setLocale } from '@/i18n/index.js';
import { useInboundEditorForm } from '@/components/agents/modals/inbound-editor/useInboundEditorForm.js';
import InboundTemplateModal from '@/components/agents/modals/InboundTemplateModal.vue';
import GlobalOutboundModal from '@/components/agents/modals/GlobalOutboundModal.vue';

const saveAgentOutboundMock = vi.hoisted(() => vi.fn());

vi.mock('@/lib/agent-api.js', async (importOriginal) => {
  const actual = await importOriginal();
  return {
    ...actual,
    saveAgentOutbound: (...args) => saveAgentOutboundMock(...args),
    deployAgentInboundTemplate: vi.fn(),
  };
});

const PassThroughStub = {
  template: '<div><slot /></div>',
};

const ButtonStub = {
  props: ['disabled', 'type', 'variant'],
  emits: ['click'],
  template:
    '<button :type="type || \'button\'" :disabled="disabled" @click="$emit(\'click\', $event)"><slot /></button>',
};

const CheckboxStub = {
  props: ['modelValue'],
  emits: ['update:modelValue'],
  template:
    '<input type="checkbox" :checked="Boolean(modelValue)" @change="$emit(\'update:modelValue\', $event.target.checked)" />',
};

describe('Batch 1 Agent modal regressions', () => {
  beforeEach(() => {
    setLocale('zh-CN');
    saveAgentOutboundMock.mockReset();
    saveAgentOutboundMock.mockResolvedValue({ success: true });
  });

  it('fills node.<apex> for wildcard-only certs and apex only when included in dnsNames', () => {
    const onFlash = vi.fn();
    const mountEditor = (certs) => {
      let captured;
      const Harness = defineComponent({
        setup() {
          captured = useInboundEditorForm(
            {
              show: true,
              editingInbound: null,
              workers: [
                {
                  id: 'wk-1',
                  name: 'Edge-1',
                  publicHost: '1.2.3.4',
                  online: true,
                  certs,
                },
              ],
              defaultWorkerId: 'wk-1',
              inboundsCount: 0,
            },
            {
              onClose: vi.fn(),
              onSaved: vi.fn(),
              onRefreshWorkers: vi.fn(),
              onFlash,
            },
          );
          return () => null;
        },
      });
      const wrapper = mount(Harness, {
        global: {
          plugins: [createI18n({ initialLocale: 'zh-CN' })],
        },
      });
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
    try {
      wildOnly.editor.handleTlsCertSelect('*.example.com');
      expect(wildOnly.editor.form.tlsServerName).toBe('node.example.com');
    } finally {
      wildOnly.wrapper.unmount();
    }

    const wildPlusApex = mountEditor([
      {
        domain: '*.example.com',
        dnsNames: ['*.example.com', 'example.com'],
        certFile: '/certs/wild/fullchain.pem',
        keyFile: '/certs/wild/privkey.pem',
        daysLeft: 60,
      },
    ]);
    try {
      wildPlusApex.editor.handleTlsCertSelect('*.example.com');
      expect(wildPlusApex.editor.form.tlsServerName).toBe('example.com');
    } finally {
      wildPlusApex.wrapper.unmount();
    }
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
        stubs: {
          Dialog: PassThroughStub,
          DialogContent: PassThroughStub,
          DialogHeader: PassThroughStub,
          DialogTitle: PassThroughStub,
          DialogFooter: PassThroughStub,
          Button: ButtonStub,
          Checkbox: CheckboxStub,
        },
      },
    });

    await nextTick();
    // Enable cert-required ws-tls-cf preset (5th preset checkbox after worker checkboxes: 1 worker + presets)
    const checkboxes = wrapper.findAll('input[type="checkbox"]');
    const wsTlsCheckbox = checkboxes[checkboxes.length - 2];
    await wsTlsCheckbox.setValue(true);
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

  it('preserves dual-stack WireGuard addresses when editing and saving GlobalOutboundModal', async () => {
    const wrapper = mount(GlobalOutboundModal, {
      props: {
        show: true,
        workers: [{ id: 'wk-1', name: 'Edge-1', publicHost: '1.2.3.4', online: true }],
        editingOutbound: {
          id: 'gob-wg',
          tag: 'warp',
          remark: 'WARP Dual Stack',
          protocol: 'wireguard',
          applyAllWorkers: true,
          workerIds: [],
          enabled: true,
          settings: {
            secretKey: 'wg-priv-key',
            address: ['172.16.0.2/32', '2606:4700:110:8a36::2/128'],
            peers: [
              {
                publicKey: 'bmXOC+F1FxEMF9dyiK2H5/1SUtzH0JuVo51h2wPfgyo=',
                endpoint: 'engage.cloudflareclient.com:2408',
              },
            ],
            reserved: [1, 2, 3],
          },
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
          Select: PassThroughStub,
          SelectTrigger: PassThroughStub,
          SelectValue: PassThroughStub,
          SelectContent: PassThroughStub,
          SelectItem: PassThroughStub,
          Switch: true,
          Checkbox: CheckboxStub,
          Button: ButtonStub,
        },
      },
    });

    await nextTick();
    const saveBtn = wrapper.findAll('button').find((b) => b.text().includes('保存并同步服务器'));
    expect(saveBtn).toBeTruthy();
    await saveBtn.trigger('click');
    await flushPromises();

    expect(saveAgentOutboundMock).toHaveBeenCalledTimes(1);
    const [, submittedBody] = saveAgentOutboundMock.mock.calls[0];
    expect(submittedBody.localAddress).toBe('172.16.0.2/32, 2606:4700:110:8a36::2/128');
  });
});

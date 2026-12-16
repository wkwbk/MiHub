import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { createI18n } from '@/i18n/index.js';
import RealityScannerModal from '@/components/agents/modals/RealityScannerModal.vue';

const scanMock = vi.hoisted(() => vi.fn());

vi.mock('@/lib/agent-api.js', () => ({
  scanAgentRealityTargets: (...args) => scanMock(...args),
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

function mountModal(props = { show: true }) {
  return mount(RealityScannerModal, {
    props,
    global: {
      plugins: [createI18n({ initialLocale: 'zh-CN' })],
      stubs: {
        Dialog: PassThroughStub,
        DialogContent: PassThroughStub,
        DialogHeader: PassThroughStub,
        DialogTitle: PassThroughStub,
        DialogFooter: PassThroughStub,
        Button: ButtonStub,
      },
    },
  });
}

describe('RealityScannerModal Cloudflare exclusion', () => {
  beforeEach(() => {
    scanMock.mockReset();
  });

  afterEach(() => {
    vi.clearAllMocks();
  });

  it('hides cloudflare rows and displays excluded count notice alongside valid candidates', async () => {
    scanMock.mockResolvedValue({
      success: true,
      filteredCloudflare: 2,
      results: [
        {
          target: 'www.apple.com:443',
          host: 'www.apple.com',
          ip: '17.253.144.10',
          port: 443,
          feasible: true,
          tls13: true,
          tlsVersion: '1.3',
          h2: true,
          alpn: 'h2',
          x25519: true,
          curveID: 'X25519',
          certValid: true,
          certChainValid: true,
          certChainBytes: 4200,
          certSubject: 'www.apple.com',
          latencyMs: 25,
        },
        {
          target: 'www.cloudflare.com:443',
          host: 'www.cloudflare.com',
          port: 443,
          feasible: false,
          cloudflare: true,
          tls13: false,
          h2: false,
          x25519: false,
          certValid: false,
          certChainValid: false,
          certChainBytes: 0,
          latencyMs: 0,
        },
      ],
    });

    const wrapper = mountModal();
    await flushPromises();

    expect(wrapper.text()).toContain('www.apple.com:443');
    expect(wrapper.text()).not.toContain('www.cloudflare.com:443');
    expect(wrapper.text()).toContain('已自动排除 3 个 Cloudflare 网站或托管在 Cloudflare 上的目标');
  });

  it('shows dedicated empty message when all scanned targets are Cloudflare-hosted', async () => {
    scanMock.mockResolvedValue({
      success: true,
      filteredCloudflare: 2,
      results: [],
    });

    const wrapper = mountModal();
    await flushPromises();

    expect(wrapper.text()).toContain('已自动排除全部 2 个 Cloudflare 网站或托管在 Cloudflare 上的目标');
  });

  it('forwards workerId and displays execution source badge', async () => {
    scanMock.mockResolvedValue({
      success: true,
      executedOn: 'worker',
      results: [{ target: 'www.apple.com', feasible: true, latencyMs: 12, certChainBytes: 4200, certValid: true }],
      filteredCloudflare: 0,
    });

    const wrapper = mount(RealityScannerModal, {
      attachTo: document.body,
      props: { show: true, workerId: 'wk-tokyo' },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          Dialog: PassThroughStub,
          DialogContent: PassThroughStub,
          DialogHeader: PassThroughStub,
          DialogTitle: PassThroughStub,
          DialogFooter: PassThroughStub,
          Teleport: true,
        },
      },
    });
    await flushPromises();

    expect(scanMock).toHaveBeenCalledWith(expect.objectContaining({ workerId: 'wk-tokyo' }));
    expect(wrapper.get('[data-testid="reality-scan-executed-on"]').text()).toContain('Worker');
    wrapper.unmount();
    document.body.innerHTML = '';
  });
});

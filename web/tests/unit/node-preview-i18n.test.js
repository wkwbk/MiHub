import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { DOMWrapper, flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import NodePreviewModal from '@/components/modals/NodePreview/NodePreviewModal.vue';
import { createI18n } from '@/i18n/index.js';
import { useDataStore } from '@/stores/useDataStore.js';

const toastMock = vi.hoisted(() => vi.fn());
const mockApiPost = vi.hoisted(() => vi.fn());
const mockRequest = vi.hoisted(() => vi.fn());

vi.mock('@/lib/http.js', () => ({
  APIError: class APIError extends Error {},
  api: {
    post: mockApiPost,
  },
  request: mockRequest,
}));

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({
    showToast: toastMock,
  }),
}));

const expectNoChineseOrKeys = (text) => {
  expect(text).not.toMatch(/[\u4e00-\u9fff]/);
  expect(text).not.toMatch(/\b(nodePreview|common|actions)\./);
};

describe('NodePreviewModal English translations', () => {
  let wrapper = null;

  beforeEach(() => {
    localStorage.clear();
    toastMock.mockClear();
    mockApiPost.mockReset();
    mockRequest.mockReset();
    mockApiPost.mockImplementation(async (url, body) => {
      if (url === '/api/nodes/batch') {
        return {
          success: true,
          data: (body?.items || []).map((item) => ({ ...item, version: 1 })),
        };
      }
      return {
        success: true,
        nodes: [
          {
            id: 'node-1',
            name: 'Demo HK',
            url: 'vless://demo@example.com:443#Demo',
            type: 'vless',
            server: 'example.com',
            port: 443,
            region: 'Hong Kong',
          },
        ],
        stats: {
          protocols: { vless: 1 },
          regions: { 'Hong Kong': 1 },
        },
      };
    });
    mockRequest.mockImplementation(async (url) => {
      if (url === '/api/agent/probe/cores') {
        return {
          success: true,
          engines: {
            'sing-box': {
              engine: 'sing-box',
              detected: { Engine: 'sing-box', Path: '/usr/bin/sing-box', Source: 'env' },
            },
          },
        };
      }
      return { success: true };
    });
  });

  afterEach(() => {
    if (wrapper) {
      wrapper.unmount();
      wrapper = null;
    }
    document.body.innerHTML = '';
  });

  it('renders profile preview header and picking actions in English', async () => {
    const pinia = createPinia();
    setActivePinia(pinia);

    wrapper = mount(NodePreviewModal, {
      attachTo: document.body,
      props: {
        show: true,
        profileId: 'profile-1',
        profileName: 'CMSS',
      },
      global: {
        plugins: [pinia, createI18n({ initialLocale: 'en-US' })],
        stubs: {
          NodeFilters: true,
          NodeList: true,
          NodeCard: true,
          PanelPagination: true,
        },
      },
    });

    await flushPromises();
    const body = new DOMWrapper(document.body);

    expect(body.text()).toContain('CMSS');
    expect(body.text()).toContain('Profile node overview');
    expect(body.text()).toContain('Pick nodes');
    expect(body.text()).toContain('Nodes total');
    expect(body.text()).toContain('Protocol types');
    expect(body.text()).toContain('Regions');
    expect(body.text()).toContain('Total Pages');
    expectNoChineseOrKeys(body.text());

    await body.find('[role="dialog"]').find('button').trigger('click');
    await flushPromises();

    expect(body.text()).toContain('Exit picking');
    expect(body.text()).toContain('Picking mode');
    expect(body.text()).toContain('Selected');
    expect(body.text()).toContain('Select all');
    expect(body.text()).toContain('Clear');
    expect(body.text()).toContain('Save selection');
    expectNoChineseOrKeys(body.text());
  });

  it('saves selected preview nodes as manual nodes without using a missing store action', async () => {
    const pinia = createPinia();
    setActivePinia(pinia);
    const dataStore = useDataStore();

    wrapper = mount(NodePreviewModal, {
      attachTo: document.body,
      props: {
        show: true,
        profileId: 'profile-1',
        profileName: 'CMSS',
      },
      global: {
        plugins: [pinia, createI18n({ initialLocale: 'en-US' })],
        stubs: {
          NodeFilters: true,
          NodeList: true,
          NodeCard: true,
          PanelPagination: true,
        },
      },
    });

    await flushPromises();
    const body = new DOMWrapper(document.body);

    const findButton = (label) => body.findAll('button').find((button) => button.text().includes(label));
    await findButton('Pick nodes').trigger('click');
    await findButton('Select all').trigger('click');
    await findButton('Save selection').trigger('click');
    await flushPromises();

    expect(dataStore.subscriptions).toHaveLength(1);
    expect(dataStore.subscriptions[0]).toMatchObject({
      name: 'Demo HK',
      url: 'vless://demo@example.com:443#Demo',
      enabled: true,
    });
    expect(toastMock).toHaveBeenCalledWith(expect.stringContaining('1'), 'success');
    expect(body.text()).not.toContain('Picking mode');
  });

  it('shows modal footer only while in picking mode', async () => {
    const pinia = createPinia();
    setActivePinia(pinia);

    wrapper = mount(NodePreviewModal, {
      attachTo: document.body,
      props: {
        show: true,
        profileId: 'profile-1',
        profileName: 'CMSS',
      },
      global: {
        plugins: [pinia, createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          NodeFilters: true,
          NodeList: true,
          NodeCard: true,
          PanelPagination: true,
        },
      },
    });

    await flushPromises();
    const body = new DOMWrapper(document.body);
    expect(body.find('.modal-chrome-header button[aria-label="关闭"]').exists()).toBe(true);
    expect(body.find('.modal-chrome-footer').exists()).toBe(false);

    const pickButton = body.findAll('button').find((b) => b.text().includes('挑选节点'));
    expect(pickButton).toBeTruthy();
    await pickButton.trigger('click');
    await flushPromises();
    expect(body.find('.modal-chrome-footer').exists()).toBe(true);

    const exitPickButton = body.findAll('button').find((b) => b.text().includes('退出挑选'));
    expect(exitPickButton).toBeTruthy();
    await exitPickButton.trigger('click');
    await flushPromises();
    expect(body.find('.modal-chrome-footer').exists()).toBe(false);
  });

  it('supports L3 standard probe with ephemeral entry/exit merge and auto-disables failed UDP nodes', async () => {
    const pinia = createPinia();
    setActivePinia(pinia);
    const dataStore = useDataStore();
    dataStore.overwriteSubscriptions([
      {
        id: 'sub-1',
        name: 'Airport',
        url: 'https://example.com/sub',
        enabled: true,
        disabledNodes: [],
      },
    ]);
    const patchSubSpy = vi.spyOn(dataStore, 'patchSubscription').mockResolvedValue({ ok: true });

    const hy2FailUrl = 'hysteria2://pw@hy2-fail.example.com:443#HY2-Fail';
    const vlessOkUrl = 'vless://uuid@relay.example.com:443#VLESS-OK';

    mockApiPost.mockResolvedValueOnce({
      success: true,
      nodes: [
        {
          id: 'n-hy2',
          name: 'HY2-Fail',
          url: hy2FailUrl,
          type: 'hysteria2',
          server: 'hy2-fail.example.com',
          port: 443,
          region: '香港',
        },
        {
          id: 'n-vless',
          name: 'VLESS-OK',
          url: vlessOkUrl,
          type: 'vless',
          server: 'relay.example.com',
          port: 443,
          region: '美国',
        },
      ],
      stats: { protocols: { hysteria2: 1, vless: 1 }, regions: { 香港: 1, 美国: 1 } },
    });

    mockRequest.mockImplementation(async (url, opts) => {
      if (url === '/api/agent/probe/cores') {
        return {
          success: true,
          engines: {
            'sing-box': {
              engine: 'sing-box',
              detected: { Engine: 'sing-box', Path: '/usr/bin/sing-box', Source: 'env' },
            },
          },
        };
      }
      if (url === '/api/agent/probe') {
        const parsedBody = JSON.parse(opts.body);
        expect(parsedBody).toMatchObject({
          mode: 'geo',
          persist: false,
          includeEntry: true,
        });
        return {
          success: true,
          probeCore: 'sing-box',
          results: [
            { id: hy2FailUrl, url: hy2FailUrl, ok: false, latencyMs: -1, probeMode: 'core', error: 'timeout' },
            { id: vlessOkUrl, url: vlessOkUrl, ok: true, latencyMs: 88, probeMode: 'core', exitIp: '149.18.1.2', country: 'SG' },
          ],
          probes: {
            [hy2FailUrl]: { status: 'error', latency: -1, mode: 'agent', message: 'timeout' },
            [vlessOkUrl]: { status: 'ok', latency: 88, mode: 'agent', probeMode: 'core', coreEngine: 'sing-box' },
          },
          networks: {
            [vlessOkUrl]: {
              ip: '223.5.5.5',
              countryCode: 'CN',
              exitIp: '149.18.1.2',
              exitCountryCode: 'SG',
              exitCountry: '新加坡',
              effectiveCountryCode: 'SG',
              isRelay: true,
              networkType: 'relay',
            },
          },
        };
      }
      return { success: true };
    });

    wrapper = mount(NodePreviewModal, {
      attachTo: document.body,
      props: {
        show: true,
        subscriptionId: 'sub-1',
        subscriptionName: 'Airport',
      },
      global: {
        plugins: [pinia, createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          NodeFilters: true,
          PanelPagination: true,
        },
      },
    });

    await flushPromises();
    const body = new DOMWrapper(document.body);
    expect(body.find('[data-testid="preview-probe-preset-select"]').exists()).toBe(true);

    // Enable "auto-disable failed" switch in control bar
    const autoDisableSwitch = body.find('[role="switch"]');
    expect(autoDisableSwitch.exists()).toBe(true);
    await autoDisableSwitch.trigger('click');
    await flushPromises();

    // Run L3 standard probe
    await body.find('[data-testid="preview-test-latency-btn"]').trigger('click');
    await flushPromises();

    expect(mockRequest).toHaveBeenCalledWith('/api/agent/probe', expect.objectContaining({ method: 'POST' }));
    expect(body.text()).toContain('88ms');
    expect(body.text()).toContain('新加坡');
    expect(body.text()).toContain('中转');
    expect(body.text()).toContain('已启用 1/2');
    expect(body.text()).toContain('全部启用');
    expect(toastMock).toHaveBeenCalledWith('测速完成，已自动停用 1 个失败节点', 'info');
    patchSubSpy.mockRestore();
  });
});

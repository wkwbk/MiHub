import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { DOMWrapper, flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import NodePreviewModal from '@/components/modals/NodePreview/NodePreviewModal.vue';
import { createI18n } from '@/i18n/index.js';
import { useDataStore } from '@/stores/useDataStore.js';

const toastMock = vi.hoisted(() => vi.fn());

vi.mock('@/lib/http.js', () => ({
  APIError: class APIError extends Error {},
  api: {
    post: vi.fn(async (url, body) => {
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
    }),
  },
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

  beforeEach(() => {
    toastMock.mockClear();
  });

  afterEach(() => {
    document.body.innerHTML = '';
  });

  it('renders profile preview header and picking actions in English', async () => {
    const pinia = createPinia();
    setActivePinia(pinia);

    const wrapper = mount(NodePreviewModal, {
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

    const wrapper = mount(NodePreviewModal, {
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

    mount(NodePreviewModal, {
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
});

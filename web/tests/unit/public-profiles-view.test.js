import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import PublicProfilesView from '@/views/PublicProfilesView.vue';
import PublicLinksSettings from '@/components/settings/sections/PublicLinksSettings.vue';
import ClientSettings from '@/components/settings/sections/ClientSettings.vue';
import { api } from '@/lib/http.js';
import { appQueryClient } from '@/lib/query-client.js';
import { resetOverlayStack } from '@/components/ui/overlay-stack.js';
import { renderQrCodeToCanvas } from '@/utils/qrcode.js';

const { renderQrCodeMock } = vi.hoisted(() => ({
  renderQrCodeMock: vi.fn(async () => true),
}));

vi.mock('@/utils/qrcode.js', async (importOriginal) => {
  const actual = await importOriginal();
  return {
    ...actual,
    renderQrCodeToCanvas: renderQrCodeMock,
  };
});

vi.mock('@/lib/http.js', () => ({
  api: {
    get: vi.fn(),
    post: vi.fn(),
  },
}));

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({
    showToast: vi.fn(),
  }),
}));

vi.mock('@/components/modals/NodePreview/NodePreviewModal.vue', () => ({
  default: { template: '<div />' },
}));
vi.mock('@/components/public/AnnouncementCard.vue', () => ({
  default: { template: '<div />' },
}));
vi.mock('@/components/modals/GuestbookModal.vue', () => ({
  default: { template: '<div />' },
}));
vi.mock('@/components/modals/QuickImportModal.vue', () => ({
  default: { template: '<div />' },
}));

describe('PublicProfilesView hero loading state', () => {
  let wrapper;
  let pinia;

  beforeEach(() => {
    pinia = createPinia();
    setActivePinia(pinia);
    appQueryClient.clear();
    api.get.mockReset();
    api.post.mockReset();
    renderQrCodeMock.mockClear();
    api.post.mockResolvedValue({ github: {}, appstore: {} });
    api.get.mockImplementation((url) => {
      if (url === '/api/clients') {
        return Promise.resolve({ success: true, data: { enabled: true, items: [] } });
      }
      return Promise.resolve({ success: true, data: [] });
    });
  });

  afterEach(async () => {
    await vi.dynamicImportSettled();
    wrapper?.unmount();
    resetOverlayStack();
    document.body.style.overflow = '';
    document.body.innerHTML = '';
    appQueryClient.clear();
    vi.clearAllMocks();
  });

  it('does not flash fallback hero text before the public profile config loads', async () => {
    let resolveProfiles;
    api.get.mockImplementation((url) => {
      if (url === '/api/public/profiles') {
        return new Promise((resolve) => {
          resolveProfiles = resolve;
        });
      }
      if (url === '/api/clients') {
        return Promise.resolve({ success: true, data: { enabled: true, items: [] } });
      }
      return Promise.resolve({ success: true, data: [] });
    });

    wrapper = mount(PublicProfilesView, {
      global: {
        plugins: [pinia],
        stubs: {
          ProfileGrid: true,
          BaseIcon: true,
          AnnouncementCard: true,
          GuestbookModal: true,
          QuickImportModal: true,
          NodePreviewModal: true,
        },
      },
    });

    expect(wrapper.text()).not.toContain('发现');
    expect(wrapper.text()).not.toContain('优质订阅');

    resolveProfiles({
      success: true,
      data: [{ id: '1', name: 'Demo', enabled: true }],
      config: {
        hero: {
          title1: '自定义发现',
          title2: '自定义订阅',
          description: '自定义描述',
        },
      },
    });

    await flushPromises();
    await vi.dynamicImportSettled();

    expect(wrapper.text()).toContain('自定义发现');
    expect(wrapper.text()).toContain('自定义订阅');
    expect(wrapper.text()).toContain('自定义描述');
  });

  it('does not flash the default public page before custom page config loads', async () => {
    let resolveProfiles;
    api.get.mockImplementation((url) => {
      if (url === '/api/public/profiles') {
        return new Promise((resolve) => {
          resolveProfiles = resolve;
        });
      }
      if (url === '/api/clients') {
        return Promise.resolve({ success: true, data: { enabled: true, items: [] } });
      }
      return Promise.resolve({ success: true, data: [] });
    });

    wrapper = mount(PublicProfilesView, {
      global: {
        plugins: [pinia],
        stubs: {
          ProfileGrid: true,
          BaseIcon: true,
          AnnouncementCard: true,
          GuestbookModal: true,
          QuickImportModal: true,
          NodePreviewModal: true,
          CustomPublicRenderer: {
            template: '<div class="custom-renderer-stub">自定义公开页</div>',
          },
        },
      },
    });

    expect(wrapper.text()).not.toContain('Cosmic Selection');
    expect(wrapper.text()).not.toContain('发现');
    expect(wrapper.text()).not.toContain('优质订阅');

    resolveProfiles({
      success: true,
      data: [{ id: '1', name: 'Demo', enabled: true }],
      config: {
        customPage: {
          enabled: true,
          content: '<div>{{profiles}}</div>',
          css: '',
          useDefaultLayout: true,
        },
      },
    });

    await flushPromises();
    await vi.dynamicImportSettled();

    expect(wrapper.text()).toContain('自定义公开页');
    expect(wrapper.text()).not.toContain('Cosmic Selection');
  });

  it('renders custom public page as full-bleed when default layout is disabled', async () => {
    api.get.mockImplementation((url) => {
      if (url === '/api/public/profiles') {
        return Promise.resolve({
          success: true,
          data: [{ id: '1', name: 'Demo', enabled: true }],
          config: {
            customPage: {
              enabled: true,
              content: '<section>Immersive</section>',
              css: '',
              useDefaultLayout: false,
            },
          },
        });
      }
      if (url === '/api/clients') {
        return Promise.resolve({ success: true, data: { enabled: true, items: [] } });
      }
      return Promise.resolve({ success: true, data: [] });
    });

    wrapper = mount(PublicProfilesView, {
      global: {
        plugins: [pinia],
        stubs: {
          ProfileGrid: true,
          BaseIcon: true,
          AnnouncementCard: true,
          GuestbookModal: true,
          QuickImportModal: true,
          NodePreviewModal: true,
          CustomPublicRenderer: {
            inheritAttrs: false,
            template: '<div class="custom-renderer-stub" :class="$attrs.class">自定义公开页</div>',
          },
        },
      },
    });

    await flushPromises();
    await vi.dynamicImportSettled();

    const renderer = wrapper.find('.custom-renderer-stub');
    expect(renderer.exists()).toBe(true);
    expect(renderer.classes()).toContain('min-h-dvh');
    expect(renderer.classes()).toContain('w-full');
    expect(renderer.classes()).not.toContain('max-w-7xl');
  });

  it('applies the server default locale for visitors without an explicit preference', async () => {
    localStorage.clear();
    api.get.mockImplementation((url) => {
      if (url === '/api/public/profiles') {
        return Promise.resolve({
          success: true,
          data: [{ id: '1', name: 'Demo', enabled: true }],
          config: { defaultLocale: 'en-US' },
        });
      }
      return Promise.resolve({ success: true, data: [] });
    });

    wrapper = mount(PublicProfilesView, {
      global: {
        plugins: [pinia],
        stubs: {
          ProfileGrid: true,
          BaseIcon: true,
          AnnouncementCard: true,
          GuestbookModal: true,
          QuickImportModal: true,
          NodePreviewModal: true,
        },
      },
    });

    await flushPromises();
    await vi.dynamicImportSettled();

    expect(localStorage.getItem('mihub:locale')).toBe('en-US');
  });

  it('does not override a visitor explicit locale with the server default', async () => {
    localStorage.setItem('mihub:locale', 'zh-CN');
    api.get.mockImplementation((url) => {
      if (url === '/api/public/profiles') {
        return Promise.resolve({
          success: true,
          data: [{ id: '1', name: 'Demo', enabled: true }],
          config: { defaultLocale: 'en-US' },
        });
      }
      return Promise.resolve({ success: true, data: [] });
    });

    wrapper = mount(PublicProfilesView, {
      global: {
        plugins: [pinia],
        stubs: {
          ProfileGrid: true,
          BaseIcon: true,
          AnnouncementCard: true,
          GuestbookModal: true,
          QuickImportModal: true,
          NodePreviewModal: true,
        },
      },
    });

    await flushPromises();
    await vi.dynamicImportSettled();

    expect(localStorage.getItem('mihub:locale')).toBe('zh-CN');
  });

  it.each([false, true])('shows a safe retryable API error for default/custom layout (custom=%s)', async (custom) => {
    api.get.mockImplementation((url) =>
      url === '/api/public/profiles'
        ? Promise.resolve({
            success: false,
            message: 'SECRET server detail',
            config: custom ? { customPage: { enabled: true } } : {},
          })
        : Promise.resolve({ success: true, data: [] }),
    );
    wrapper = mount(PublicProfilesView, {
      global: {
        plugins: [pinia],
        stubs: {
          ProfileGrid: true,
          BaseIcon: true,
          AnnouncementCard: true,
          GuestbookModal: true,
          QuickImportModal: true,
          NodePreviewModal: true,
          CustomPublicRenderer: { template: '<div><slot name="profiles" /></div>' },
        },
      },
    });
    await flushPromises();
    expect(wrapper.text()).toContain('Failed to load public profiles. Please try again.');
    expect(wrapper.text()).not.toContain('SECRET');
    expect(wrapper.find('button').text()).toContain('Retry');
  });

  it.each([false, true])(
    'shows safe error on request exception and retries successfully (custom=%s)',
    async (custom) => {
      let attempts = 0;
      api.get.mockImplementation((url) => {
        if (url === '/api/public/profiles') {
          attempts += 1;
          if (attempts === 1) return Promise.reject(new Error('SECRET exception detail'));
          return Promise.resolve({
            success: true,
            data: [],
            config: custom ? { customPage: { enabled: true } } : {},
          });
        }
        return Promise.resolve({ success: true, data: [] });
      });
      wrapper = mount(PublicProfilesView, {
        global: {
          plugins: [pinia],
          stubs: {
            ProfileGrid: true,
            BaseIcon: true,
            AnnouncementCard: true,
            GuestbookModal: true,
            QuickImportModal: true,
            NodePreviewModal: true,
            CustomPublicRenderer: { template: '<div><slot name="profiles" /></div>' },
          },
        },
      });
      await flushPromises();
      expect(wrapper.text()).toContain('Failed to load public profiles. Please try again.');
      expect(wrapper.text()).not.toContain('SECRET');
      await wrapper.find('button').trigger('click');
      await flushPromises();
      expect(wrapper.text()).toContain('No public profiles available');
    },
  );

  it.each([false, true])('shows explicit empty state after successful empty response (custom=%s)', async (custom) => {
    api.get.mockImplementation((url) =>
      url === '/api/public/profiles'
        ? Promise.resolve({
            success: true,
            data: [],
            config: custom ? { customPage: { enabled: true } } : {},
          })
        : Promise.resolve({ success: true, data: [] }),
    );
    wrapper = mount(PublicProfilesView, {
      global: {
        plugins: [pinia],
        stubs: {
          ProfileGrid: true,
          BaseIcon: true,
          AnnouncementCard: true,
          GuestbookModal: true,
          QuickImportModal: true,
          NodePreviewModal: true,
          CustomPublicRenderer: { template: '<div><slot name="profiles" /></div>' },
        },
      },
    });
    await flushPromises();
    expect(wrapper.text()).toContain('No public profiles available');
  });

  it('renders public navigation links (speedtest, IP tools, server providers) and filters by category', async () => {
    localStorage.clear();
    api.get.mockImplementation((url) => {
      if (url === '/api/public/profiles') {
        return Promise.resolve({
          success: true,
          data: [{ id: '1', name: 'Demo', enabled: true }],
          config: { defaultLocale: 'zh-CN' },
        });
      }
      if (url === '/api/public/links') {
        return Promise.resolve({
          success: true,
          data: {
            enabled: true,
            items: [
              {
                id: 'speedtest',
                name: 'Speedtest',
                category: 'speedtest',
                url: 'https://speedtest.net',
                enabled: true,
              },
              { id: 'ping0', name: 'PING0', category: 'ip', url: 'https://ping0.cc', enabled: true },
              { id: 'dmit', name: 'DMIT', category: 'provider', url: 'https://www.dmit.io', enabled: true },
              {
                id: 'racknerd',
                name: 'RackNerd',
                category: 'provider',
                url: 'https://www.racknerd.com',
                enabled: true,
              },
            ],
          },
        });
      }
      return Promise.resolve({ success: true, data: [] });
    });

    wrapper = mount(PublicProfilesView, {
      global: {
        plugins: [pinia],
        stubs: {
          ProfileGrid: true,
          BaseIcon: true,
          AnnouncementCard: true,
          GuestbookModal: true,
          QuickImportModal: true,
          NodePreviewModal: true,
        },
      },
    });

    await flushPromises();
    await vi.dynamicImportSettled();

    expect(wrapper.text()).toContain('常用网站与网络工具');
    expect(wrapper.text()).toContain('Speedtest');
    expect(wrapper.text()).toContain('PING0');
    expect(wrapper.text()).toContain('DMIT');

    const providerTab = wrapper.findAll('button').find((btn) => btn.text() === '服务器厂商');
    expect(providerTab).toBeTruthy();
    await providerTab.trigger('click');

    expect(wrapper.text()).toContain('DMIT');
    expect(wrapper.text()).toContain('RackNerd');
    expect(wrapper.text()).not.toContain('PING0');
  });

  it('allows adding a custom website link in PublicLinksSettings', async () => {
    const initialLinks = {
      enabled: true,
      items: [
        {
          id: 'fast-com',
          name: 'FAST',
          category: 'speedtest',
          description: 'Netflix speed test',
          url: 'https://fast.com/',
          icon: '🚀',
          enabled: true,
        },
      ],
    };
    api.get.mockImplementation((url) => {
      if (url === '/api/public/links') {
        return Promise.resolve({ success: true, data: initialLinks });
      }
      return Promise.resolve({ success: true, data: [] });
    });
    api.post.mockImplementation((_url, payload) => Promise.resolve({ success: true, data: payload }));

    wrapper = mount(PublicLinksSettings, {
      global: {
        stubs: {
          Teleport: true,
        },
      },
    });
    await flushPromises();

    const addButton = wrapper
      .findAll('button')
      .find((btn) => btn.text().includes('新增网站') || btn.text().includes('Add website'));
    await addButton.trigger('click');

    const inputs = wrapper.findAll('input[type="text"]');
    // [0] is icon URL/Emoji, [1] is name, [2] is website URL
    await inputs[1].setValue('Whoer');
    await inputs[2].setValue('whoer.net');

    const saveButton = wrapper.findAll('button').find((btn) => btn.text() === '保存' || btn.text() === 'Save');
    await saveButton.trigger('click');
    await flushPromises();

    expect(api.post).toHaveBeenCalledWith(
      '/api/public/links',
      expect.objectContaining({
        enabled: true,
        items: expect.arrayContaining([
          expect.objectContaining({ id: 'fast-com' }),
          expect.objectContaining({ name: 'Whoer', url: 'https://whoer.net' }),
        ]),
      }),
    );
  });

  it('filters clients by platform on both PublicProfilesView and ClientSettings', async () => {
    localStorage.clear();
    const mockClients = [
      {
        id: 'v2rayn',
        name: 'v2rayN',
        icon: '💻',
        description: 'Windows client',
        platforms: ['windows'],
        url: 'https://example.com/v2rayn',
      },
      {
        id: 'shadowrocket',
        name: 'Shadowrocket',
        icon: '🚀',
        description: 'iOS client',
        platforms: ['ios'],
        url: 'https://example.com/shadowrocket',
      },
    ];

    api.get.mockImplementation((url) => {
      if (url === '/api/public/profiles') {
        return Promise.resolve({
          success: true,
          data: [{ id: '1', name: 'Demo', enabled: true }],
          config: { defaultLocale: 'zh-CN' },
        });
      }
      if (url === '/api/clients') {
        return Promise.resolve({
          success: true,
          data: { enabled: true, items: mockClients },
        });
      }
      return Promise.resolve({ success: true, data: [] });
    });

    wrapper = mount(PublicProfilesView, {
      global: {
        plugins: [pinia],
        stubs: {
          ProfileGrid: true,
          BaseIcon: true,
          AnnouncementCard: true,
          GuestbookModal: true,
          QuickImportModal: true,
          NodePreviewModal: true,
        },
      },
    });

    await flushPromises();
    await vi.dynamicImportSettled();

    expect(wrapper.text()).toContain('v2rayN');
    expect(wrapper.text()).toContain('Shadowrocket');

    const iosTab = wrapper.findAll('button').find((btn) => btn.text() === 'iOS');
    expect(iosTab).toBeTruthy();
    await iosTab.trigger('click');

    expect(wrapper.text()).toContain('Shadowrocket');
    expect(wrapper.text()).not.toContain('v2rayN');

    wrapper.unmount();

    wrapper = mount(ClientSettings, {
      global: {
        stubs: {
          Teleport: true,
        },
      },
    });
    await flushPromises();

    expect(wrapper.text()).toContain('v2rayN');
    expect(wrapper.text()).toContain('Shadowrocket');

    const settingsIosTab = wrapper.findAll('[data-slot="filter-chip"]').find((btn) => btn.text() === 'iOS');
    expect(settingsIosTab).toBeTruthy();
    await settingsIosTab.trigger('click');
    await flushPromises();

    expect(wrapper.text()).toContain('Shadowrocket');
    expect(wrapper.text()).not.toContain('v2rayN');
  });

  it('batches and deduplicates client and core release checks into a single POST /api/releases/batch request', async () => {
    vi.useFakeTimers();
    localStorage.clear();

    try {
      api.get.mockImplementation((url) => {
        if (url === '/api/public/profiles') {
          return Promise.resolve({
            success: true,
            data: [{ id: '1', name: 'Demo', enabled: true }],
            config: { defaultLocale: 'zh-CN' },
          });
        }
        if (url === '/api/clients') {
          return Promise.resolve({
            success: true,
            data: {
              enabled: true,
              items: [
                {
                  id: 'sing-box',
                  name: 'sing-box',
                  icon: '/icons/clients/singbox.webp',
                  description: 'Official sing-box client',
                  platforms: ['windows'],
                  url: 'https://github.com/SagerNet/sing-box/releases',
                  repo: 'SagerNet/sing-box',
                  enabled: true,
                },
                {
                  id: 'shadowrocket',
                  name: 'Shadowrocket',
                  icon: '/icons/clients/shadowrocket.webp',
                  description: 'iOS client',
                  platforms: ['ios'],
                  url: 'https://apps.apple.com/us/app/shadowrocket/id932747118',
                  repo: null,
                  enabled: true,
                },
              ],
            },
          });
        }
        if (url === '/api/public/cores') {
          return Promise.resolve({
            success: true,
            data: {
              enabled: true,
              items: [
                {
                  id: 'sing-box-core',
                  name: 'sing-box Core',
                  category: 'multipurpose',
                  tags: ['TUN'],
                  description: 'Universal proxy platform',
                  url: 'https://github.com/SagerNet/sing-box/releases',
                  icon: '/icons/cores/sing-box.svg',
                  enabled: true,
                },
                {
                  id: 'xray-core',
                  name: 'Xray-core',
                  category: 'multipurpose',
                  tags: ['VLESS'],
                  description: 'Xray proxy core',
                  url: 'https://github.com/XTLS/Xray-core/releases',
                  icon: '/icons/cores/xray-core.webp',
                  enabled: true,
                },
              ],
            },
          });
        }
        return Promise.resolve({ success: true, data: [] });
      });

      api.post.mockImplementation((url) => {
        if (url === '/api/releases/batch') {
          return Promise.resolve({
            github: {
              'SagerNet/sing-box': { tag_name: 'v1.11.0', published_at: '2026-01-01T00:00:00Z' },
              'XTLS/Xray-core': { tag_name: 'v25.1.1', published_at: '2026-01-02T00:00:00Z' },
            },
            appstore: {
              'us:932747118': { tag_name: '2.2.58', published_at: '2026-01-03T00:00:00Z' },
            },
          });
        }
        return Promise.resolve({});
      });

      wrapper = mount(PublicProfilesView, {
        global: {
          plugins: [pinia],
          stubs: {
            ProfileGrid: true,
            BaseIcon: true,
            AnnouncementCard: true,
            GuestbookModal: true,
            QuickImportModal: true,
            NodePreviewModal: true,
          },
        },
      });

      await flushPromises();
      await vi.dynamicImportSettled();
      await vi.advanceTimersByTimeAsync(1600);
      await flushPromises();

      const batchCalls = api.post.mock.calls.filter(([url]) => url === '/api/releases/batch');
      expect(batchCalls).toHaveLength(1);
      expect(batchCalls[0][1]).toEqual({
        repos: ['SagerNet/sing-box', 'XTLS/Xray-core'],
        appStoreIds: [{ id: '932747118', country: 'us' }],
      });
      const individualReleaseGets = api.get.mock.calls.filter(
        ([url]) => url.includes('/api/github/release') || url.includes('/api/appstore/release'),
      );
      expect(individualReleaseGets).toHaveLength(0);

      expect(wrapper.text()).toContain('v1.11.0');
      expect(wrapper.text()).toContain('v25.1.1');
      expect(wrapper.text()).toContain('2.2.58');
    } finally {
      vi.useRealTimers();
    }
  });

  it('mounts only one QRCodeOverlay dialog for single-profile layout, renders QR onto the live canvas, and closes cleanly', async () => {
    localStorage.clear();
    api.get.mockImplementation((url) => {
      if (url === '/api/public/profiles') {
        return Promise.resolve({
          success: true,
          data: [{ id: 'p-free', name: '免费', linkId: 'free', enabled: true }],
          config: { defaultLocale: 'zh-CN', profileToken: 'sub' },
        });
      }
      return Promise.resolve({ success: true, data: [] });
    });

    wrapper = mount(PublicProfilesView, {
      attachTo: document.body,
      global: {
        plugins: [pinia],
        stubs: {
          AnnouncementCard: true,
          GuestbookModal: true,
          QuickImportModal: true,
          NodePreviewModal: true,
          PublicClientsSection: true,
          PublicCoresSection: true,
          PublicLinksSection: true,
        },
      },
    });

    await flushPromises();
    await vi.dynamicImportSettled();

    const qrBtn = wrapper
      .findAll('button')
      .find((btn) => btn.text().includes('显示二维码') || btn.attributes('aria-label') === '显示二维码');
    expect(qrBtn).toBeTruthy();

    await qrBtn.trigger('click');
    await vi.dynamicImportSettled();
    await flushPromises();
    await new Promise((resolve) => setTimeout(resolve, 10));

    const dialogs = document.body.querySelectorAll('[role="dialog"]');
    expect(dialogs).toHaveLength(1);

    const canvas = dialogs[0].querySelector('canvas');
    expect(canvas).not.toBeNull();
    expect(renderQrCodeToCanvas).toHaveBeenCalledTimes(1);
    expect(renderQrCodeToCanvas).toHaveBeenCalledWith(canvas, `${window.location.origin}/sub/free`, 200);

    const closeBtn = dialogs[0].querySelector('button[aria-label="关闭"]');
    expect(closeBtn).not.toBeNull();
    closeBtn.click();
    await flushPromises();
    await new Promise((resolve) => setTimeout(resolve, 10));

    expect(document.body.querySelectorAll('[role="dialog"]')).toHaveLength(0);
    expect(document.body.style.overflow).toBe('');

    // Reopen to confirm fresh canvas ref registration and re-render
    await qrBtn.trigger('click');
    await vi.dynamicImportSettled();
    await flushPromises();
    await new Promise((resolve) => setTimeout(resolve, 10));

    const reopenedDialogs = document.body.querySelectorAll('[role="dialog"]');
    expect(reopenedDialogs).toHaveLength(1);
    const reopenedCanvas = reopenedDialogs[0].querySelector('canvas');
    expect(renderQrCodeToCanvas).toHaveBeenCalledTimes(2);
    expect(renderQrCodeToCanvas).toHaveBeenLastCalledWith(reopenedCanvas, `${window.location.origin}/sub/free`, 200);
  });
});

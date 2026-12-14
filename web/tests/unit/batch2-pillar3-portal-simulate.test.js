import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { createI18n } from '@/i18n/index.js';
import {
  buildClientDeepLink,
  CLIENT_IMPORT_CATALOG,
  detectDevicePlatform,
  isClientAllowedByShare,
} from '@/core/domain/client-import.js';
import PortalQuickImportCard from '@/components/portal/PortalQuickImportCard.vue';
import SubscriptionSimulateModal from '@/components/modals/SubscriptionSimulateModal.vue';
import { Select } from '@/components/ui/select/index.js';

const { requestMock } = vi.hoisted(() => ({
  requestMock: vi.fn(),
}));

vi.mock('@/lib/http.js', () => ({
  request: (...args) => requestMock(...args),
  api: {
    post: (url, body) => requestMock(url, { method: 'POST', body: JSON.stringify(body) }),
  },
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

describe('Batch 2 Pillar 3 portal multi-client import & UA simulation modal', () => {
  beforeEach(() => {
    requestMock.mockReset();
    document.body.innerHTML = '';
  });

  afterEach(() => {
    vi.clearAllMocks();
  });

  it('client-import catalog provides 18 clients, deep links, platform detection, and share client filtering', () => {
    expect(CLIENT_IMPORT_CATALOG).toHaveLength(18);
    expect(detectDevicePlatform('Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X)')).toBe('ios');
    expect(detectDevicePlatform('Mozilla/5.0 (Windows NT 10.0; Win64; x64)')).toBe('windows');

    const clashLink = buildClientDeepLink('clash-verge-rev', 'https://panel.example.com/sub/vip', 'VIP Sub');
    expect(clashLink).toContain('clash://install-config?url=');
    expect(decodeURIComponent(clashLink)).toContain('target=clash');

    const sbLink = buildClientDeepLink('sing-box', 'https://panel.example.com/sub/vip', 'VIP Sub');
    expect(sbLink).toContain('sing-box://import-remote-profile?url=');
    expect(decodeURIComponent(sbLink)).toContain('target=singbox');

    const shadowrocketClient = CLIENT_IMPORT_CATALOG.find((c) => c.id === 'shadowrocket');
    const vergeClient = CLIENT_IMPORT_CATALOG.find((c) => c.id === 'clash-verge-rev');
    expect(isClientAllowedByShare(vergeClient, ['clash'], '')).toBe(true);
    expect(isClientAllowedByShare(shadowrocketClient, ['clash'], '')).toBe(false);
    expect(isClientAllowedByShare(vergeClient, [], 'singbox')).toBe(false);
  });

  it('PortalQuickImportCard preserves legacy testids, expands 18 clients, and enforces share allowedClients policy', async () => {
    const portalData = {
      version: '2.9.0',
      title: 'Share Portal',
      subName: 'Share VIP',
      siteTitle: 'MiHub',
      notice: '',
      subscriptionUrl: 'https://portal.example.com/sub/token123',
      pathname: '/sub/token123',
      isExpired: false,
      traffic: { upload: 0, download: 0, total: 0, remaining: 0 },
      expireText: '',
      expireStatus: '',
      nodeCount: 2,
      defaultLocale: 'zh-CN',
      multiSocks: { enabled: false, listen: '127.0.0.1', startPort: 42001, maxPorts: 100, hasAuth: false, totalRealNodes: 0, bindings: [] },
      shareInfo: {
        isShare: true,
        burnAfterRead: false,
        maxUses: 0,
        usedCount: 0,
        remainingUses: null,
        expireMode: 'never',
        expireDurationSec: 0,
        pendingActivation: false,
        status: 'active',
        statusReason: '',
        hideTrafficInfo: false,
        lockedTarget: '',
        allowedClients: ['clash'],
        graceSeconds: 0,
      },
    };

    const wrapper = mount(PortalQuickImportCard, {
      props: { portalData },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
      },
    });
    await flushPromises();

    // Preserved legacy testids required by subscription-portal-ui.test.js
    expect(wrapper.get('[data-testid="portal-import-clash-verge"]').attributes('href')).toContain(
      'clash://install-config',
    );
    expect(wrapper.get('[data-testid="portal-import-mihomo"]').attributes('href')).toContain(
      'mihomo://install-config',
    );
    const srEl = wrapper.get('[data-testid="portal-import-shadowrocket"]');
    expect(srEl.attributes('href')).toContain('shadowrocket://add/sub://');
    expect(srEl.classes()).toContain('pointer-events-none');
    expect(wrapper.find('[data-testid="portal-client-policy-hint"]').exists()).toBe(true);

    // Expand all 18 clients
    await wrapper.get('[data-testid="portal-more-clients-toggle"]').trigger('click');
    await flushPromises();

    expect(wrapper.find('[data-testid="portal-client-grid"]').exists()).toBe(true);
    for (const c of CLIENT_IMPORT_CATALOG) {
      expect(wrapper.find(`[data-testid="portal-client-${c.id}"]`).exists()).toBe(true);
    }
    expect(wrapper.get('[data-testid="portal-client-shadowrocket"]').attributes('aria-disabled')).toBe('true');
    expect(wrapper.get('[data-testid="portal-client-flclash"]').attributes('aria-disabled')).toBe('false');
    wrapper.unmount();
  });

  it('SubscriptionSimulateModal calls dry-run API and renders headers, compat ratio, and dropped nodes', async () => {
    requestMock.mockImplementation(async (_url, opts) => {
      const body = JSON.parse(opts.body);
      const isQX = body.userAgent.includes('Quantumult');
      return {
        success: true,
        profileName: 'VIP Sub',
        detectedTarget: isQX ? 'quanx' : 'clash',
        isMetaCore: !isQX,
        isPortalCandidate: false,
        headers: {
          'Content-Type': 'text/plain; charset=utf-8',
          'Profile-Title': 'base64:VklQIFN1Yg==',
          'Cache-Control': 'private, no-cache',
          ETag: 'W/"1234567890abcdef"',
        },
        compatibility: {
          target: isQX ? 'quanx' : 'clash',
          totalNodes: 3,
          supportedNodes: isQX ? 1 : 3,
          droppedNodes: isQX ? 2 : 0,
          dropped: isQX ? [{ name: 'JP-Reality', protocol: 'vless', reason: '不支持 Reality' }] : [],
          warnings: isQX ? ['目标格式 quanx 过滤了 2 个不兼容节点 (vless×2)'] : [],
        },
        nodeCount: 3,
        totalBytes: 42,
        truncated: false,
        preview: isQX ? 'shadowsocks=...' : 'proxies:\n  - name: HK-SS',
      };
    });

    const wrapper = mount(SubscriptionSimulateModal, {
      props: {
        show: true,
        profile: { id: 'prof-1', name: 'VIP Sub' },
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
        },
      },
    });
    await flushPromises();

    expect(wrapper.get('[data-testid="simulate-compat-summary"]').text()).toContain('3 / 3');
    expect(wrapper.get('[data-testid="simulate-headers"]').text()).toContain('Profile-Title');
    expect(wrapper.get('[data-testid="simulate-preview-code"]').text()).toContain('proxies:');

    // Switch preset to Quantumult X
    const presetSelect = wrapper
      .findAllComponents(Select)
      .find((s) => s.find('[data-testid="simulate-ua-preset"]').exists());
    await presetSelect.vm.$emit('update:modelValue', 'quanx');
    await flushPromises();

    expect(wrapper.get('[data-testid="simulate-compat-summary"]').text()).toContain('1 / 3');
    expect(wrapper.get('[data-testid="simulate-dropped-list"]').text()).toContain('JP-Reality');
    wrapper.unmount();
  });

  it('PortalQuickImportCard disables copy and all import buttons when portal is expired', async () => {
    const expiredPortal = {
      version: '2.9.0',
      title: 'Expired Portal',
      subName: 'Expired VIP',
      siteTitle: 'MiHub',
      notice: '',
      subscriptionUrl: 'https://portal.example.com/sub/expired123',
      pathname: '/sub/expired123',
      isExpired: true,
      traffic: { upload: 0, download: 0, total: 0, remaining: 0 },
      expireText: '2026-01-01',
      expireStatus: '已到期',
      nodeCount: 2,
      defaultLocale: 'zh-CN',
      multiSocks: { enabled: false, listen: '127.0.0.1', startPort: 42001, maxPorts: 100, hasAuth: false, totalRealNodes: 0, bindings: [] },
    };

    const wrapper = mount(PortalQuickImportCard, {
      props: { portalData: expiredPortal },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
      },
    });
    await flushPromises();

    expect(wrapper.find('[data-testid="portal-expired-banner"]').exists()).toBe(true);
    expect(wrapper.get('[data-testid="portal-copy-sub-url-btn"]').attributes('disabled')).toBeDefined();
    expect(wrapper.get('[data-testid="portal-import-clash-verge"]').attributes('aria-disabled')).toBe('true');
    expect(wrapper.get('[data-testid="portal-import-clash-verge"]').classes()).toContain('pointer-events-none');
    expect(wrapper.get('[data-testid="portal-import-shadowrocket"]').attributes('aria-disabled')).toBe('true');

    await wrapper.get('[data-testid="portal-more-clients-toggle"]').trigger('click');
    await flushPromises();
    expect(wrapper.get('[data-testid="portal-client-flclash"]').attributes('aria-disabled')).toBe('true');
    expect(wrapper.get('[data-testid="portal-copy-sr-config-btn"]').attributes('disabled')).toBeDefined();
    wrapper.unmount();
  });
});

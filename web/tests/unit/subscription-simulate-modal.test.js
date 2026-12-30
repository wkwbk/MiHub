import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises } from '@vue/test-utils';
import SubscriptionSimulateModal from '@/components/modals/SubscriptionSimulateModal.vue';
import { Select } from '@/components/ui/select/index.js';
import { setLocale } from '@/i18n/index.js';
import { mountWithPlugins } from '../helpers/mount.js';
import { ButtonStub, DIALOG_STUBS } from '../helpers/stubs.js';

const { requestMock, apiGetMock, apiPostMock } = vi.hoisted(() => ({
  requestMock: vi.fn(),
  apiGetMock: vi.fn(),
  apiPostMock: vi.fn(),
}));

vi.mock('@/lib/http.js', () => ({
  request: (...args) => requestMock(...args),
  api: {
    get: (...args) => apiGetMock(...args),
    post: (...args) => apiPostMock(...args),
  },
}));

describe('SubscriptionSimulateModal', () => {
  beforeEach(() => {
    setLocale('zh-CN');
    requestMock.mockReset();
    apiGetMock.mockReset();
    apiPostMock.mockReset();
    document.body.innerHTML = '';
  });

  afterEach(() => {
    vi.clearAllMocks();
  });

  it('calls dry-run API and renders headers, compat ratio, and dropped nodes across UA presets', async () => {
    apiPostMock.mockImplementation(async (_url, body) => {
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

    const member = {
      member: {
        id: 'usr-1',
        email: 'alice@example.com',
        kind: 'standard',
        enable: true,
        up: 0,
        down: 0,
        totalGB: 0,
        expiryTime: 0,
      },
      subscription: { token: '11111111-1111-4111-8111-111111111111', displayName: 'VIP Sub', status: 'active' },
      profiles: [{ profileId: 'prof-1', profileName: 'VIP Plan', planId: 'prof-1', planName: 'VIP Plan' }],
      plans: [],
    };

    const { wrapper } = mountWithPlugins(SubscriptionSimulateModal, {
      props: { show: true, member },
      stubs: { ...DIALOG_STUBS, Button: ButtonStub },
    });
    await flushPromises();

    expect(apiPostMock).toHaveBeenCalledWith(
      '/api/tools/subscription-simulate',
      expect.objectContaining({ userId: 'usr-1', userAgent: 'clash-verge/v2.2.3' }),
    );
    expect(wrapper.get('[data-testid="simulate-compat-summary"]').text()).toContain('3 / 3');
    expect(wrapper.get('[data-testid="simulate-headers"]').text()).toContain('Profile-Title');
    expect(wrapper.get('[data-testid="simulate-preview-code"]').text()).toContain('proxies:');

    const presetSelect = wrapper
      .findAllComponents(Select)
      .find((s) => s.find('[data-testid="simulate-ua-preset"]').exists());
    await presetSelect.vm.$emit('update:modelValue', 'quanx');
    await flushPromises();

    expect(wrapper.get('[data-testid="simulate-compat-summary"]').text()).toContain('1 / 3');
    expect(wrapper.get('[data-testid="simulate-dropped-list"]').text()).toContain('JP-Reality');
  });

  it('allows scoping simulation to a bound plan and passes user identity', async () => {
    apiPostMock.mockResolvedValue({
      success: true,
      detectedTarget: 'nodes',
      isMetaCore: false,
      totalNodes: 2,
      resolvedIdentity: { userId: 'usr-sh', displayName: 'alice@example.com', userKind: 'standard', anonymous: false },
      compatibility: { totalNodes: 2, supportedNodes: 2, droppedNodes: 0, warnings: [], dropped: [] },
      headers: {},
      preview: 'vless://user-uuid@sh.example.com:443#SelfHosted',
    });

    const member = {
      member: {
        id: 'usr-sh',
        email: 'alice@example.com',
        kind: 'standard',
        enable: true,
        up: 0,
        down: 0,
        totalGB: 0,
        expiryTime: 0,
      },
      subscription: { planId: 'prof-a', token: '22222222-2222-4222-8222-222222222222', status: 'active' },
      plan: { planId: 'prof-a', planName: '方案A', enabled: true },
    };

    const { wrapper } = mountWithPlugins(SubscriptionSimulateModal, {
      attachTo: document.body,
      props: { show: true, member },
    });
    await flushPromises();

    expect(document.body.querySelector('[data-testid="simulate-plan-select"]')).toBeNull();
    expect(document.body.querySelector('[data-testid="simulate-resolved-identity"]')?.textContent).toContain(
      'alice@example.com',
    );

    const targetSelect = wrapper
      .findAllComponents(Select)
      .find((s) => s.find('[data-testid="simulate-target-select"]').exists());
    await targetSelect.vm.$emit('update:modelValue', 'nodes');
    await flushPromises();

    expect(apiPostMock).toHaveBeenLastCalledWith(
      '/api/tools/subscription-simulate',
      expect.objectContaining({ userId: 'usr-sh', target: 'nodes' }),
    );
  });
});

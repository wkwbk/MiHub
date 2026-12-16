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

    const { wrapper } = mountWithPlugins(SubscriptionSimulateModal, {
      props: { show: true, profile: { id: 'prof-1', name: 'VIP Sub' } },
      stubs: { ...DIALOG_STUBS, Button: ButtonStub },
    });
    await flushPromises();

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

  it('defaults to anonymous bare link and reports skipped self-hosted auth nodes cleanly', async () => {
    apiGetMock.mockResolvedValue({ success: true, data: [] });
    apiPostMock.mockResolvedValue({
      success: true,
      detectedTarget: 'nodes',
      isMetaCore: false,
      totalNodes: 1,
      skippedAuthSelfHostedCount: 2,
      selfHostedSkippedReason: 'no_user_selected',
      resolvedIdentity: { memberId: '', displayName: '', isMemberShare: false, anonymous: true },
      compatibility: { totalNodes: 1, supportedNodes: 1, droppedNodes: 0, warnings: [], dropped: [] },
      headers: {},
      preview: 'vless://airport@example.com:443#Airport',
    });

    mountWithPlugins(SubscriptionSimulateModal, {
      attachTo: document.body,
      props: { show: true, profile: { id: 'prof-sh', name: '自建主力', linkId: 'sh-main', enabled: true } },
    });
    await flushPromises();

    expect(document.body.querySelector('[data-testid="simulate-member-select"]')?.textContent).toContain(
      '不指定用户（仅裸链）',
    );
    expect(document.body.querySelector('[data-testid="simulate-resolved-identity"]')?.textContent).toContain(
      '订阅组裸链（未指定用户）',
    );
    expect(document.body.querySelector('[data-testid="simulate-skipped-self-hosted-notice"]')?.textContent).toContain(
      '已跳过 2 个需要认证的自建节点',
    );
  });
});

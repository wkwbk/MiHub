import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises } from '@vue/test-utils';
import SelfHostedSourceSelector from '@/components/modals/ProfileModal/SelfHostedSourceSelector.vue';
import { setLocale } from '@/i18n/index.js';
import { mountWithPlugins } from '../helpers/mount.js';
import { PASSIVE_SELECT_STUBS, SwitchStub } from '../helpers/stubs.js';

const { mockApiPost } = vi.hoisted(() => ({
  mockApiPost: vi.fn(),
}));

vi.mock('@/lib/http.js', () => ({
  api: {
    post: (...args) => mockApiPost(...args),
  },
}));

describe('SelfHostedSourceSelector', () => {
  beforeEach(() => {
    setLocale('zh-CN');
    mockApiPost.mockReset();
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.clearAllMocks();
  });

  it('renders per-inbound estimatedNodeCount and accurate override_only label', async () => {
    mockApiPost.mockResolvedValue({
      success: true,
      data: {
        matchedWorkers: [{ id: 'w-1', name: 'JP', online: true, inboundCount: 1 }],
        matchedInbounds: [
          {
            id: 'ib-1',
            workerId: 'w-1',
            workerName: 'JP',
            workerOnline: true,
            remark: 'VLESS',
            protocol: 'vless',
            core: 'xray',
            port: 443,
            hostOverrideCount: 2,
            variantCount: 3,
            estimatedNodeCount: 1,
          },
        ],
        summary: {
          totalWorkers: 1,
          onlineWorkers: 1,
          offlineWorkers: 0,
          totalInbounds: 1,
          activeInbounds: 1,
          skippedOfflineInbounds: 0,
          totalVariants: 3,
          estimatedNodeCount: 1,
        },
      },
    });

    const { wrapper } = mountWithPlugins(SelfHostedSourceSelector, {
      pinia: false,
      props: {
        modelValue: { enabled: true, mode: 'all', hostOverrideMode: 'direct_only' },
        workers: [{ id: 'w-1', name: 'JP', publicHost: '1.1.1.1', online: true }],
        inbounds: [],
      },
      stubs: { ...PASSIVE_SELECT_STUBS, Switch: SwitchStub },
    });

    const refreshBtn = wrapper.findAll('button').find((b) => b.text().includes('刷新预览'));
    expect(refreshBtn).toBeTruthy();
    await refreshBtn.trigger('click');
    await flushPromises();
    expect(wrapper.get('[data-testid="self-hosted-live-preview"]').text()).toContain('1 个节点');
    expect(wrapper.get('[data-testid="self-hosted-live-preview"]').text()).not.toContain('3 个节点');

    await wrapper.get('[data-testid="self-hosted-advanced-toggle"]').trigger('click');
    await flushPromises();
    expect(wrapper.text()).toContain('仅输出优选域名（无优选时跳过该入站）');
  });

  it('toggles modes, tagMatchMode, and renders debounced live match preview', async () => {
    vi.useFakeTimers();
    mockApiPost.mockResolvedValue({
      success: true,
      data: {
        matchedWorkers: [
          { id: 'wk-1', name: 'Tokyo-1', online: true, inboundCount: 1 },
          { id: 'wk-2', name: 'SG-Offline', online: false, inboundCount: 1, skippedByOffline: true },
        ],
        matchedInbounds: [
          {
            id: 'ib-1',
            workerId: 'wk-1',
            workerName: 'Tokyo-1',
            workerOnline: true,
            remark: 'JP-VLESS',
            protocol: 'vless',
            core: 'xray',
            port: 443,
            hostOverrideCount: 1,
            variantCount: 2,
          },
          {
            id: 'ib-2',
            workerId: 'wk-2',
            workerName: 'SG-Offline',
            workerOnline: false,
            remark: 'SG-HY2',
            protocol: 'hysteria2',
            core: 'sing-box',
            port: 8443,
            hostOverrideCount: 0,
            variantCount: 0,
            skippedByOffline: true,
          },
        ],
        summary: {
          totalWorkers: 2,
          onlineWorkers: 1,
          offlineWorkers: 1,
          totalInbounds: 2,
          activeInbounds: 1,
          skippedOfflineInbounds: 1,
          totalVariants: 2,
          estimatedNodeCount: 2,
        },
      },
    });

    const { wrapper } = mountWithPlugins(SelfHostedSourceSelector, {
      props: {
        modelValue: { enabled: true, mode: 'selector', tagMatchMode: 'any', skipOfflineWorkers: true },
        workers: [{ id: 'wk-1', name: 'Tokyo-1', region: 'JP', tags: ['cn2', 'streaming'], online: true }],
        inbounds: [
          {
            id: 'ib-1',
            workerId: 'wk-1',
            remark: 'JP-VLESS',
            protocol: 'vless',
            core: 'xray',
            port: 443,
            tags: ['fast'],
            enabled: true,
          },
        ],
      },
    });

    vi.advanceTimersByTime(300);
    await flushPromises();

    expect(mockApiPost).toHaveBeenCalledWith(
      '/api/profiles/preview-self-hosted-source',
      expect.objectContaining({ selfHostedSource: expect.objectContaining({ enabled: true, mode: 'selector' }) }),
    );
    expect(wrapper.get('[data-testid="self-hosted-live-preview"]').text()).toContain('2 台服务器');
    expect(wrapper.get('[data-testid="self-hosted-live-preview"]').text()).toContain('离线跳过 1 个入站');
    expect(wrapper.find('[data-testid="self-hosted-advanced-panel"]').exists()).toBe(false);
    await wrapper.get('[data-testid="self-hosted-advanced-toggle"]').trigger('click');
    expect(wrapper.find('[data-testid="self-hosted-advanced-panel"]').exists()).toBe(true);
  });

  it('toggles between mode="all" and flat server checkboxes and gates search box above 6 workers', async () => {
    const { wrapper } = mountWithPlugins(SelfHostedSourceSelector, {
      props: {
        modelValue: { enabled: true, mode: 'all' },
        workers: [
          { id: 'wk-kr', name: '韩国 OCI', region: 'KR', online: true },
          { id: 'wk-jp', name: '东京 Vultr', region: 'JP', online: false },
        ],
        inbounds: [
          {
            id: 'ib-1',
            workerId: 'wk-kr',
            remark: 'KR-VLESS',
            protocol: 'vless',
            core: 'xray',
            port: 443,
            enabled: true,
          },
          {
            id: 'ib-2',
            workerId: 'wk-kr',
            remark: 'KR-HY2',
            protocol: 'hysteria2',
            core: 'sing-box',
            port: 8443,
            enabled: true,
          },
          {
            id: 'ib-3',
            workerId: 'wk-jp',
            remark: 'JP-Trojan',
            protocol: 'trojan',
            core: 'xray',
            port: 443,
            enabled: true,
          },
        ],
      },
    });

    expect(wrapper.find('[data-testid="self-hosted-worker-list"]').exists()).toBe(false);
    await wrapper.get('[data-testid="self-hosted-all-servers-toggle"]').trigger('click');
    await flushPromises();
    const emitted1 = wrapper.emitted('update:modelValue')?.slice(-1)[0][0];
    expect(emitted1.mode).toBe('selector');
    expect(emitted1).not.toHaveProperty('workerRegions');

    await wrapper.setProps({ modelValue: emitted1 });
    await flushPromises();
    const workerList = wrapper.get('[data-testid="self-hosted-worker-list"]');
    expect(workerList.text()).toContain('韩国 OCI');
    expect(workerList.text()).toContain('2 个入站');

    await wrapper.get('[data-testid="self-hosted-worker-checkbox-wk-kr"]').trigger('click');
    await flushPromises();
    const emitted2 = wrapper.emitted('update:modelValue')?.slice(-1)[0][0];
    expect(emitted2.workerIds).toEqual(['wk-kr']);

    await wrapper.setProps({ modelValue: emitted2 });
    await flushPromises();
    await wrapper.get('[data-testid="self-hosted-all-servers-toggle"]').trigger('click');
    await flushPromises();
    expect(wrapper.emitted('update:modelValue')?.slice(-1)[0][0].mode).toBe('all');

    const makeWorkers = (n) =>
      Array.from({ length: n }, (_, idx) => ({
        id: `wk-${idx + 1}`,
        name: `Server-${idx + 1}`,
        region: 'JP',
        online: true,
      }));
    const { wrapper: six } = mountWithPlugins(SelfHostedSourceSelector, {
      props: { modelValue: { enabled: true, mode: 'selector' }, workers: makeWorkers(6), inbounds: [] },
    });
    expect(six.find('[data-testid="self-hosted-worker-search"]').exists()).toBe(false);

    const { wrapper: seven } = mountWithPlugins(SelfHostedSourceSelector, {
      props: { modelValue: { enabled: true, mode: 'selector' }, workers: makeWorkers(7), inbounds: [] },
    });
    expect(seven.find('[data-testid="self-hosted-worker-search"]').exists()).toBe(true);
  });

  it('auto-expands advanced panel when filter rules or manual mode are present', () => {
    const { wrapper: withFilters } = mountWithPlugins(SelfHostedSourceSelector, {
      props: {
        modelValue: { enabled: true, mode: 'selector', workerTags: ['Prod'], regions: ['JP'] },
        workers: [{ id: 'wk-1', name: 'JP-1', region: 'JP', tags: ['Prod'], online: true }],
        inbounds: [
          {
            id: 'ib-1',
            workerId: 'wk-1',
            remark: 'JP-VLESS',
            protocol: 'vless',
            core: 'xray',
            port: 443,
            enabled: true,
          },
        ],
      },
    });
    expect(withFilters.find('[data-testid="self-hosted-advanced-panel"]').exists()).toBe(true);
    expect(withFilters.get('[data-testid="self-hosted-advanced-badge"]').text()).toContain('已配置 2 项');

    const { wrapper: withManual } = mountWithPlugins(SelfHostedSourceSelector, {
      props: {
        modelValue: { enabled: true, mode: 'manual', inboundIds: ['ib-1'] },
        workers: [{ id: 'wk-1', name: 'JP-1', region: 'JP', online: true }],
        inbounds: [
          {
            id: 'ib-1',
            workerId: 'wk-1',
            remark: 'JP-VLESS',
            protocol: 'vless',
            core: 'xray',
            port: 443,
            enabled: true,
          },
        ],
      },
    });
    expect(withManual.find('[data-testid="self-hosted-manual-panel"]').exists()).toBe(true);
    expect(withManual.find('[data-testid="self-hosted-manual-mode-banner"]').exists()).toBe(true);
  });

  it('renders complete English translations without raw keys or leftover Chinese text when locale is en-US', async () => {
    setLocale('en-US');
    mockApiPost.mockResolvedValue({
      success: true,
      data: {
        matchedWorkers: [{ id: 'w-1', name: 'JP-Edge', online: true, inboundCount: 1 }],
        matchedInbounds: [
          {
            id: 'ib-1',
            workerId: 'w-1',
            workerName: 'JP-Edge',
            workerOnline: true,
            remark: 'VLESS-Edge',
            protocol: 'vless',
            core: 'xray',
            port: 443,
            hostOverrideCount: 1,
            estimatedNodeCount: 2,
          },
        ],
        summary: {
          totalWorkers: 1,
          onlineWorkers: 1,
          offlineWorkers: 0,
          totalInbounds: 1,
          activeInbounds: 1,
          skippedOfflineInbounds: 1,
          totalVariants: 2,
          estimatedNodeCount: 2,
        },
      },
    });

    const { wrapper } = mountWithPlugins(SelfHostedSourceSelector, {
      locale: 'en-US',
      pinia: false,
      props: {
        modelValue: { enabled: true, mode: 'selector' },
        workers: [{ id: 'w-1', name: 'JP-Edge', publicHost: '1.1.1.1', online: true }],
        inbounds: [
          {
            id: 'ib-1',
            workerId: 'w-1',
            remark: 'VLESS-Edge',
            protocol: 'vless',
            core: 'xray',
            port: 443,
            enabled: true,
          },
        ],
      },
      stubs: { ...PASSIVE_SELECT_STUBS, Switch: SwitchStub },
    });

    const refreshBtn = wrapper.findAll('button').find((b) => b.text().includes('Refresh preview'));
    expect(refreshBtn).toBeTruthy();
    await refreshBtn.trigger('click');
    await flushPromises();
    await wrapper.get('[data-testid="self-hosted-advanced-toggle"]').trigger('click');
    await flushPromises();

    const text = wrapper.text();
    expect(text).toContain('All servers (auto-include newly added servers)');
    expect(text).toContain('Live match preview');
    expect(text).toContain('Advanced filters & options');
    expect(text).not.toContain('profileModal.selfHosted.');
    expect(/[\u4e00-\u9fa5]/.test(text)).toBe(false);
  });
});

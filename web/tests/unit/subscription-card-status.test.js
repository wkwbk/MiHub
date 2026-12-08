import { describe, expect, it, vi } from 'vitest';
import { mount } from '@vue/test-utils';
import Card from '@/components/subscriptions/Card.vue';
import { createI18n } from '@/i18n/index.js';

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({
    showToast: vi.fn(),
  }),
}));

function mountCard(subscriptionOverrides = {}) {
  return mount(Card, {
    props: {
      subscription: {
        id: 'sub_1',
        name: '测试机场',
        url: 'https://api.example.com/sub?target=clash',
        enabled: true,
        nodeCount: 12,
        ...subscriptionOverrides,
      },
    },
    global: {
      plugins: [createI18n({ initialLocale: 'zh-CN' })],
      stubs: {
        Switch: { template: '<button class="switch-stub"></button>' },
      },
    },
  });
}

describe('Subscription Card update and protective cache status', () => {
  it('renders a single lastUpdate row with a protective cache shield icon when healthy and cached', () => {
    const nowIso = new Date().toISOString();
    const wrapper = mountCard({
      enableNodeCache: true,
      lastUpdate: nowIso,
      nodeCacheUpdatedAt: nowIso,
      nodeCacheCount: 12,
      lastError: null,
    });

    expect(wrapper.find('[data-testid="subscription-last-update"]').exists()).toBe(true);
    const indicator = wrapper.find('[data-testid="subscription-node-cache-indicator"]');
    expect(indicator.exists()).toBe(true);
    expect(indicator.attributes('title')).toContain('已开启保护性缓存');
    expect(indicator.attributes('title')).toContain('已缓存 12 个节点');
    expect(indicator.classes()).toContain('text-status-success');

    expect(wrapper.find('[data-testid="subscription-error-banner"]').exists()).toBe(false);
    expect(wrapper.text()).not.toContain('保护缓存');
  });

  it('renders lastUpdate without a protective cache indicator when protective cache is disabled', () => {
    const nowIso = new Date().toISOString();
    const wrapper = mountCard({
      enableNodeCache: false,
      lastUpdate: nowIso,
      nodeCacheUpdatedAt: null,
      lastError: null,
    });

    expect(wrapper.find('[data-testid="subscription-last-update"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="subscription-node-cache-indicator"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="subscription-error-banner"]').exists()).toBe(false);
  });

  it('renders a warning fallback banner and hides the normal shield indicator when lastError is present with protective cache', () => {
    const now = new Date();
    const cachedAt = new Date(now.getFullYear(), now.getMonth(), now.getDate(), 8, 0, 0).toISOString();
    const wrapper = mountCard({
      enableNodeCache: true,
      lastUpdate: now.toISOString(),
      nodeCacheUpdatedAt: cachedAt,
      nodeCacheCount: 12,
      lastError: 'HTTP 502 Bad Gateway',
    });

    expect(wrapper.find('[data-testid="subscription-last-update"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="subscription-node-cache-indicator"]').exists()).toBe(false);

    const banner = wrapper.get('[data-testid="subscription-error-banner"]');
    expect(banner.classes()).toContain('border-status-warning-border');
    expect(banner.text()).toContain('更新失败 · 使用 08:00 缓存兜底');
    expect(banner.text()).toContain('HTTP 502 Bad Gateway');
  });

  it('renders a danger error banner when lastError is present without protective cache', () => {
    const wrapper = mountCard({
      enableNodeCache: false,
      nodeCount: 0,
      lastUpdate: new Date().toISOString(),
      lastError: 'HTTP 403 Forbidden',
    });

    const banner = wrapper.get('[data-testid="subscription-error-banner"]');
    expect(banner.classes()).toContain('border-status-danger-border');
    expect(banner.text()).toContain('更新失败');
    expect(banner.text()).toContain('HTTP 403 Forbidden');
  });

  it('renders neither timestamp row nor empty cache row for a brand-new subscription', () => {
    const wrapper = mountCard({
      enableNodeCache: true,
      nodeCount: 0,
      lastUpdate: null,
      nodeCacheUpdatedAt: null,
      lastError: null,
    });

    expect(wrapper.find('[data-testid="subscription-last-update"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="subscription-node-cache-indicator"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="subscription-error-banner"]').exists()).toBe(false);
    expect(wrapper.text()).not.toContain('暂无缓存');
    expect(wrapper.text()).not.toContain('最近更新');
  });
});

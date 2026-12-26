import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { defineComponent, h } from 'vue';
import { mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import TabSkeleton, { resetTabSkeletonRevealState } from '@/components/ui/TabSkeleton.vue';
import ManualNodePanel from '@/components/nodes/ManualNodePanel.vue';
import { createManualNodePanelContext, MANUAL_NODE_PANEL_CTX } from '@/components/nodes/ManualNodePanel/context.js';
import { createI18n } from '@/i18n/index.js';
import { defineAsyncPanel } from '@/utils/async-panel.js';

const ALL_VARIANTS = ['overview', 'analytics', 'logs', 'cards', 'table', 'settings'];

describe('TabSkeleton & unified full-page workspace skeletons', () => {
  beforeEach(() => {
    resetTabSkeletonRevealState();
  });

  afterEach(() => {
    vi.useRealTimers();
    resetTabSkeletonRevealState();
  });

  it.each(ALL_VARIANTS)('renders %s variant with skeleton blocks and without spinners', (variant) => {
    const wrapper = mount(TabSkeleton, {
      props: {
        variant,
        label: '正在加载...',
      },
    });

    expect(wrapper.attributes('role')).toBe('status');
    expect(wrapper.attributes('data-skeleton-variant')).toBe(variant);
    expect(wrapper.findAll('[data-slot="skeleton"]').length).toBeGreaterThan(0);
    expect(wrapper.find('.animate-spin').exists()).toBe(false);
    expect(wrapper.text()).toContain('正在加载...');
    wrapper.unmount();
  });

  it('supports parametric 2-column and 3-column card layouts with configurable filterRows', () => {
    const twoColWrapper = mount(TabSkeleton, {
      props: { variant: 'cards', columns: 2, filterRows: 1 },
    });
    expect(twoColWrapper.find('.md\\:grid-cols-2').exists()).toBe(true);
    expect(twoColWrapper.find('.xl\\:grid-cols-3').exists()).toBe(false);
    expect(twoColWrapper.findAll('.bezel-card-filter-tray > div:not([data-slot="skeleton"])')).toHaveLength(1);
    twoColWrapper.unmount();

    const threeColWrapper = mount(TabSkeleton, {
      props: { variant: 'cards', columns: 3, filterRows: 2 },
    });
    expect(threeColWrapper.find('.xl\\:grid-cols-3').exists()).toBe(true);
    expect(threeColWrapper.findAll('.bezel-card-filter-tray > div:not([data-slot="skeleton"])')).toHaveLength(2);
    threeColWrapper.unmount();
  });

  it('forwards skeleton variant, columns, and filterRows through defineAsyncPanel loading fallback', async () => {
    const AsyncCards = defineAsyncPanel(() => new Promise(() => {}), {
      skeleton: 'cards',
      columns: 3,
      filterRows: 2,
    });
    const Host = defineComponent({
      render: () => h(AsyncCards),
    });

    const wrapper = mount(Host, {
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
      },
    });
    await wrapper.vm.$nextTick();

    const fallback = wrapper.get('[data-testid="async-panel-loading"]');
    expect(fallback.attributes('data-skeleton-variant')).toBe('cards');
    expect(fallback.find('.xl\\:grid-cols-3').exists()).toBe(true);
    expect(fallback.findAll('.bezel-card-filter-tray > div:not([data-slot="skeleton"])')).toHaveLength(2);
    expect(fallback.find('.animate-spin').exists()).toBe(false);
    wrapper.unmount();
  });

  it('renders full-page cards skeleton in ManualNodePanel during initial loading', () => {
    const pinia = createPinia();
    setActivePinia(pinia);

    const wrapper = mount(ManualNodePanel, {
      global: {
        plugins: [pinia, createI18n({ initialLocale: 'zh-CN' })],
        provide: {
          [MANUAL_NODE_PANEL_CTX]: createManualNodePanelContext({
            isInitialLoading: true,
            manualNodes: [],
            paginatedNodes: [],
          }),
        },
      },
    });

    const loader = wrapper.get('[data-testid="manual-nodes-initial-loading"]');
    expect(loader.attributes('data-skeleton-variant')).toBe('cards');
    expect(loader.find('.xl\\:grid-cols-3').exists()).toBe(true);
    expect(loader.findAll('.bezel-card-filter-tray > div:not([data-slot="skeleton"])')).toHaveLength(2);
    expect(wrapper.find('[data-testid="manual-node-search"]').exists()).toBe(false);
    wrapper.unmount();
  });

  it('applies 150ms delayed reveal by default and omits it when immediate is true', () => {
    const delayed = mount(TabSkeleton, { props: { variant: 'cards' } });
    expect(delayed.classes()).toContain('tab-skeleton-delayed');
    expect(delayed.attributes('style')).toContain('--tab-skeleton-delay: 150ms');
    delayed.unmount();

    const immediate = mount(TabSkeleton, { props: { variant: 'cards', immediate: true } });
    expect(immediate.classes()).not.toContain('tab-skeleton-delayed');
    expect(immediate.attributes('style')).toBeUndefined();
    immediate.unmount();
  });

  it('hands off remaining delay seamlessly within 80ms and skips delay after full reveal', () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date('2026-12-26T10:00:00.000Z'));

    // First skeleton (e.g. async chunk loading) starts at t = 0 with 150ms delay
    const first = mount(TabSkeleton, { props: { variant: 'cards' } });
    expect(first.classes()).toContain('tab-skeleton-delayed');
    expect(first.attributes('style')).toContain('--tab-skeleton-delay: 150ms');

    // Resolves and hands off to panel data skeleton at t = 50ms -> remaining 100ms (no doubled 300ms)
    vi.advanceTimersByTime(50);
    first.unmount();
    const second = mount(TabSkeleton, { props: { variant: 'cards' } });
    expect(second.classes()).toContain('tab-skeleton-delayed');
    expect(second.attributes('style')).toContain('--tab-skeleton-delay: 100ms');

    // Handoff at t = 400ms (past 150 + 180 = 330ms fade-in) -> immediately visible with zero blink
    vi.advanceTimersByTime(350);
    second.unmount();
    const third = mount(TabSkeleton, { props: { variant: 'cards' } });
    expect(third.classes()).not.toContain('tab-skeleton-delayed');
    expect(third.attributes('style')).toBeUndefined();

    // Waiting > 80ms after unmount starts a fresh 150ms reveal sequence
    third.unmount();
    vi.advanceTimersByTime(100);
    const fresh = mount(TabSkeleton, { props: { variant: 'cards' } });
    expect(fresh.classes()).toContain('tab-skeleton-delayed');
    expect(fresh.attributes('style')).toContain('--tab-skeleton-delay: 150ms');
    fresh.unmount();
  });
});

import { describe, expect, it } from 'vitest';
import { defineComponent, h } from 'vue';
import { mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import TabSkeleton from '@/components/ui/TabSkeleton.vue';
import ManualNodePanel from '@/components/nodes/ManualNodePanel.vue';
import { createManualNodePanelContext, MANUAL_NODE_PANEL_CTX } from '@/components/nodes/ManualNodePanel/context.js';
import { createI18n } from '@/i18n/index.js';
import { defineAsyncPanel } from '@/utils/async-panel.js';

const ALL_VARIANTS = ['overview', 'analytics', 'logs', 'cards', 'table', 'settings'];

describe('TabSkeleton & unified full-page workspace skeletons', () => {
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
});

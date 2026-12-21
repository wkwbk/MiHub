import { describe, expect, it, vi } from 'vitest';
import { DOMWrapper, flushPromises, mount } from '@vue/test-utils';
import { NODE_SOURCES_TABS } from '@/constants/navigation.js';
import NodeActions from '@/components/nodes/ManualNodePanel/NodeActions.vue';
import { createManualNodePanelContext, MANUAL_NODE_PANEL_CTX } from '@/components/nodes/ManualNodePanel/context.js';
import { Select } from '@/components/ui/select/index.js';
import GlobalSettings from '@/components/settings/sections/GlobalSettings.vue';
import { DEFAULT_SETTINGS } from '@/constants/default-settings.js';
import { createI18n } from '@/i18n/index.js';

describe('manual nodes labels', () => {
  const mountNodeActions = (overrides = {}) =>
    mount(NodeActions, {
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        provide: {
          [MANUAL_NODE_PANEL_CTX]: createManualNodePanelContext({
            manualNodesCount: 89,
            filteredNodesCount: 89,
            searchTerm: '',
            activeTagFilters: [],
            tags: [],
            isSorting: false,
            isSelectionMode: false,
            ...overrides,
          }),
        },
      },
    });

  it('keeps the node sources tab label in sync with the panel title', () => {
    const tabItem = NODE_SOURCES_TABS.find((item) => item.id === 'nodes');
    const wrapper = mountNodeActions();

    const panelTitle = wrapper.find('h2').text();
    expect(tabItem?.name).toBe(panelTitle);
  });

  it('keeps the mobile toolbar inside the viewport and renders the full-width search bar', () => {
    const wrapper = mountNodeActions({
      manualNodesCount: 24,
      filteredNodesCount: 0,
      searchTerm: '测试',
      tags: ['香港', '日本'],
    });
    const tagScroller = wrapper.get('[data-testid="manual-node-mobile-tags"]');
    const mobileTagTabs = wrapper.get('[data-testid="manual-node-mobile-tag-tabs"]');
    const toolbarActions = wrapper.get('[data-testid="manual-node-toolbar-actions"]');
    const search = wrapper.get('[data-testid="manual-node-search"]');
    const searchInput = search.get('input[type="text"]');

    expect(tagScroller.classes()).toEqual(expect.arrayContaining(['w-full', 'min-w-0', 'md:hidden']));
    expect(mobileTagTabs.classes()).toEqual(expect.arrayContaining(['w-full', 'min-w-0', 'overflow-x-auto']));
    expect(toolbarActions.classes()).toEqual(
      expect.arrayContaining(['w-full', 'min-w-0', 'flex-wrap', 'sm:flex-nowrap']),
    );
    expect(toolbarActions.find('[data-testid="manual-node-search"]').exists()).toBe(false);
    expect(toolbarActions.find('.view-mode-toggle').exists()).toBe(false);
    expect(search.classes()).toEqual(expect.arrayContaining(['bezel-toolbar-bar', 'relative']));
    expect(searchInput.attributes('type')).toBe('text');
    expect(search.text()).toContain('0/24');
  });

  it('hides tag filter bars when there are no tags and no active filters', () => {
    const wrapper = mountNodeActions({
      tags: [],
      activeTagFilters: [],
    });

    expect(wrapper.find('[data-testid="manual-node-mobile-tags"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="manual-node-tag-tabs"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="manage-manual-node-tags"]').exists()).toBe(false);
  });

  it('renders unified NodeProbeControls in NodeActions and forwards preset, run, and stop', async () => {
    const runProbe = vi.fn();
    const updateProbePreset = vi.fn();
    const stopProbing = vi.fn();

    const wrapper = mountNodeActions({
      probePreset: 'tcping',
      runProbe,
      updateProbePreset,
      stopProbing,
    });

    const checkBtn = wrapper.get('[data-testid="node-check-btn"]');
    expect(checkBtn.text()).toContain('节点检测');
    await checkBtn.trigger('click');
    expect(runProbe).toHaveBeenCalledTimes(1);

    const presetSelect = wrapper.findComponent(Select);
    await presetSelect.vm.$emit('update:modelValue', 'speed');
    await flushPromises();
    expect(updateProbePreset).toHaveBeenCalledWith('speed');
    wrapper.unmount();

    const probingWrapper = mountNodeActions({
      isPingingAll: true,
      probeProgress: { done: 3, total: 10 },
      stopProbing,
    });

    const probingCheckBtn = probingWrapper.get('[data-testid="node-check-btn"]');
    expect(probingCheckBtn.text()).toContain('检测中 3/10');
    expect(probingCheckBtn.attributes('disabled')).toBeDefined();

    const stopBtn = probingWrapper.get('[data-testid="manual-node-stop-probe-btn"]');
    expect(stopBtn.text()).toContain('停止');
    await stopBtn.trigger('click');
    expect(stopProbing).toHaveBeenCalledTimes(1);
    probingWrapper.unmount();
  });

  it('renders unified probe settings in GlobalSettings and selects downloadUrl via EditableSelect', async () => {
    let model = structuredClone(DEFAULT_SETTINGS);
    const wrapper = mount(GlobalSettings, {
      attachTo: document.body,
      props: {
        settings: model,
        'onUpdate:settings': (next) => {
          model = next;
          wrapper.setProps({ settings: next });
        },
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          OperatorChain: true,
        },
      },
    });

    try {
      const body = new DOMWrapper(document.body);
      expect(body.find('[data-testid="global-probe-download-url-input"]').exists()).toBe(true);
      expect(body.find('[data-testid="global-probe-test-url-input"]').exists()).toBe(true);

      await body.get('[data-testid="global-probe-download-url-trigger"]').trigger('click');
      await flushPromises();
      await body.get('[data-option-value="https://cachefly.cachefly.net/10mb.test"]').trigger('click');
      await flushPromises();
      expect(model.nodeProbeConfig.downloadUrl).toBe('https://cachefly.cachefly.net/10mb.test');
    } finally {
      wrapper.unmount();
      document.body.innerHTML = '';
    }
  });
});

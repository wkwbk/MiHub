import { describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { NODE_SOURCES_TABS } from '@/constants/navigation.js';
import NodeActions from '@/components/nodes/ManualNodePanel/NodeActions.vue';
import { createManualNodePanelContext, MANUAL_NODE_PANEL_CTX } from '@/components/nodes/ManualNodePanel/context.js';
import ManualNodePingModal from '@/components/modals/ManualNodePingModal.vue';
import { Select } from '@/components/ui/select/index.js';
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
    expect(search.classes()).toEqual(expect.arrayContaining(['relative', 'mt-4']));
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

  it('renders unified 4-tier selector in ManualNodePingModal and emits preset and refreshEntry', async () => {
    const wrapper = mount(ManualNodePingModal, {
      props: {
        show: true,
        probePreset: 'tcping',
        refreshEntryDns: false,
        manualNodes: [{ id: 'n1', name: 'HK', url: 'vless://u@hk.example.com:443#HK', enabled: true }],
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          Teleport: true,
        },
      },
    });

    const inspectBtn = wrapper.get('[data-testid="ping-mode-inspect-btn"]');
    const tcpingBtn = wrapper.get('[data-testid="ping-mode-tcping-btn"]');
    const agentBtn = wrapper.get('[data-testid="ping-mode-agent-btn"]');
    const speedBtn = wrapper.get('[data-testid="ping-mode-speed-btn"]');

    expect(wrapper.find('[data-testid="ping-mode-local-btn"]').exists()).toBe(false);
    expect(inspectBtn.text()).toContain('解析入口 IP');
    expect(tcpingBtn.text()).toContain('快速连通');
    expect(agentBtn.text()).toContain('标准体检');
    expect(speedBtn.text()).toContain('完整测速');
    expect(wrapper.find('[data-testid="ping-modal-help-tip"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="ping-tier-inspect-tip"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="ping-tier-tcping-tip"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="ping-tier-standard-tip"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="ping-tier-speed-tip"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="ping-refresh-entry-tip"]').exists()).toBe(true);
    expect(wrapper.text()).not.toContain('通过多 DoH 解析节点域名入口 IP');
    expect(wrapper.text()).not.toContain('忽略 6 小时 DNS 缓存');
    expect(tcpingBtn.attributes('aria-pressed')).toBe('true');
    expect(agentBtn.attributes('aria-pressed')).toBe('false');

    await inspectBtn.trigger('click');
    await agentBtn.trigger('click');
    await speedBtn.trigger('click');
    expect(wrapper.emitted('update:probePreset')).toEqual([['inspect'], ['standard'], ['speed']]);
    expect(wrapper.emitted('update:pingMode')).toEqual([['agent'], ['agent']]);

    const refreshCheckbox = wrapper.get('[data-testid="ping-refresh-entry-checkbox"]');
    await refreshCheckbox.setValue(true);
    expect(wrapper.emitted('update:refreshEntryDns')).toEqual([[true]]);

    const confirmBtn = wrapper.findAll('button').find((b) => b.text().includes('开始检测'));
    await confirmBtn.trigger('click');
    expect(wrapper.emitted('confirm')).toEqual([[{ targetIds: null, preset: 'tcping', refreshEntry: false }]]);
  });

  it('disables L3/L4 tiers and renders install core CTA when no probe cores are installed', async () => {
    const wrapper = mount(ManualNodePingModal, {
      props: {
        show: true,
        probePreset: 'standard',
        availableProbeCores: [],
        manualNodes: [{ id: 'n1', name: 'HK', url: 'vless://u@hk.example.com:443#HK', enabled: true }],
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        stubs: { Teleport: true },
      },
    });

    const agentBtn = wrapper.get('[data-testid="ping-mode-agent-btn"]');
    const speedBtn = wrapper.get('[data-testid="ping-mode-speed-btn"]');
    expect(agentBtn.attributes('disabled')).toBeDefined();
    expect(speedBtn.attributes('disabled')).toBeDefined();
    expect(wrapper.get('[data-testid="ping-mode-agent-unavailable-badge"]').text()).toBe('未安装内核');
    expect(wrapper.find('[data-testid="ping-agent-test-url-input"]').exists()).toBe(false);

    await agentBtn.trigger('click');
    await speedBtn.trigger('click');
    expect(wrapper.emitted('update:probePreset')).toBeUndefined();

    const confirmBtn = wrapper.findAll('button').find((b) => b.text().includes('开始检测'));
    expect(confirmBtn?.attributes('disabled')).toBeDefined();

    await wrapper.get('[data-testid="ping-mode-install-core-btn"]').trigger('click');
    expect(wrapper.emitted('open-core-manager')).toHaveLength(1);
  });

  it('shows ready probe cores and manage CTA when cores are installed', async () => {
    const wrapper = mount(ManualNodePingModal, {
      props: {
        show: true,
        probePreset: 'standard',
        availableProbeCores: ['sing-box', 'xray'],
        manualNodes: [{ id: 'n1', name: 'HK', url: 'vless://u@hk.example.com:443#HK', enabled: true }],
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        stubs: { Teleport: true },
      },
    });

    const agentBtn = wrapper.get('[data-testid="ping-mode-agent-btn"]');
    expect(agentBtn.attributes('disabled')).toBeUndefined();
    expect(wrapper.text()).toContain('已就绪：sing-box · Xray');
    expect(wrapper.find('[data-testid="ping-agent-test-url-input"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="ping-speed-settings"]').exists()).toBe(false);

    await wrapper.get('[data-testid="ping-mode-manage-core-btn"]').trigger('click');
    expect(wrapper.emitted('open-core-manager')).toHaveLength(1);
  });

  it('renders configurable testUrl, downloadUrl presets, concurrency, and speed timeout in L4 mode', async () => {
    const wrapper = mount(ManualNodePingModal, {
      props: {
        show: true,
        probePreset: 'speed',
        availableProbeCores: ['sing-box'],
        manualNodes: [{ id: 'n1', name: 'HK', url: 'vless://u@hk.example.com:443#HK', enabled: true }],
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        stubs: { Teleport: true },
      },
    });

    expect(wrapper.find('[data-testid="ping-agent-test-url-input"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="ping-speed-settings"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="ping-speed-download-url-input"]').exists()).toBe(true);

    await wrapper.get('[data-testid="ping-speed-preset-CacheFly 10MB"]').trigger('click');
    const selects = wrapper.findAllComponents(Select);
    const concurrencySelect = selects.find((s) => s.find('[data-testid="ping-speed-concurrency-select"]').exists());
    const timeoutSelect = selects.find((s) => s.find('[data-testid="ping-speed-timeout-select"]').exists());
    await concurrencySelect.vm.$emit('update:modelValue', '4');
    await timeoutSelect.vm.$emit('update:modelValue', '20');
    await flushPromises();
    expect(wrapper.emitted('update:agentProbeSettings')).toEqual([
      [{ downloadUrl: 'https://cachefly.cachefly.net/10mb.test' }],
      [{ speedConcurrency: 4 }],
      [{ speedTimeoutSec: 20 }],
    ]);
  });

  it('shows live probe progress counter and stop button in NodeActions while probing', async () => {
    const stopProbing = vi.fn();
    const wrapper = mountNodeActions({
      isPingingAll: true,
      probeProgress: { done: 3, total: 10 },
      stopProbing,
    });

    const checkBtn = wrapper.get('[data-testid="node-check-btn"]');
    expect(checkBtn.text()).toContain('检测中 3/10');
    expect(checkBtn.attributes('disabled')).toBeDefined();

    const stopBtn = wrapper.get('[data-testid="manual-node-stop-probe-btn"]');
    expect(stopBtn.text()).toContain('停止');
    await stopBtn.trigger('click');
    expect(stopProbing).toHaveBeenCalledTimes(1);
  });
});

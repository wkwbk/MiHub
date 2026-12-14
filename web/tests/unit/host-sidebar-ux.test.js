import { afterEach, describe, expect, it } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { nextTick } from 'vue';
import { createI18n } from '@/i18n/index.js';
import HostSidebar from '@/components/agents/HostSidebar.vue';

const sampleWorkers = [
  {
    id: 'w-us-ok',
    name: 'US-Normal',
    region: 'US',
    group: '落地',
    publicHost: '1.1.1.1',
    online: true,
    inboundsCount: 2,
    appliedVersion: 3,
    configVersion: 3,
    metrics: { cpuPercent: 12, memUsed: 30, memTotal: 100 },
  },
  {
    id: 'w-jp-high',
    name: 'JP-HighCPU',
    region: 'JP',
    group: '中转',
    publicHost: '2.2.2.2',
    online: true,
    inboundsCount: 1,
    appliedVersion: 2,
    configVersion: 2,
    metrics: { cpuPercent: 92, memUsed: 40, memTotal: 100 },
  },
  {
    id: 'w-hk-off',
    name: 'HK-Offline',
    region: 'HK',
    publicHost: '3.3.3.3',
    online: false,
    inboundsCount: 0,
    appliedVersion: 1,
    configVersion: 1,
    metrics: { cpuPercent: 5, memUsed: 20, memTotal: 100 },
  },
];

describe('HostSidebar compact list, sorting, and custom group tabs', () => {
  let wrapper = null;

  afterEach(() => {
    if (wrapper) {
      wrapper.unmount();
      wrapper = null;
    }
    document.body.innerHTML = '';
  });

  async function selectSortOption(labelText) {
    const trigger = wrapper.find('[data-testid="host-sidebar-sort"]');
    await trigger.trigger('pointerdown', { button: 0, ctrlKey: false });
    await flushPromises();
    await nextTick();

    const options = Array.from(document.body.querySelectorAll('[role="option"]'));
    const target = options.find((el) => el.textContent?.includes(labelText));
    expect(target).toBeTruthy();
    target.click();
    await flushPromises();
    await nextTick();
  }

  function mountSidebar(props) {
    return mount(HostSidebar, {
      attachTo: document.body,
      props,
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
      },
    });
  }

  it('sorts offline and high-load hosts first by default, uses official Select dropdown, and emits ordered IDs', async () => {
    wrapper = mountSidebar({
      workers: sampleWorkers,
      selectedWorkerId: 'w-us-ok',
      hideIp: false,
    });
    await flushPromises();
    await nextTick();

    expect(wrapper.find('[data-testid="host-sidebar-cards-grid"]').exists()).toBe(true);

    const getOrder = () => wrapper.findAll('[data-testid="host-sidebar-item"]').map((el) => el.text());

    // Default attention sort: Offline > High CPU > Normal
    const defaultOrder = getOrder();
    expect(defaultOrder[0]).toContain('HK-Offline');
    expect(defaultOrder[1]).toContain('JP-HighCPU');
    expect(defaultOrder[2]).toContain('US-Normal');
    expect(wrapper.emitted('update:ordered-ids')?.at(-1)).toEqual([['w-hk-off', 'w-jp-high', 'w-us-ok']]);

    // Switch to CPU sort via official Select component
    await selectSortOption('按 CPU 占用');
    const cpuOrder = getOrder();
    expect(cpuOrder[0]).toContain('JP-HighCPU');
    expect(cpuOrder[1]).toContain('US-Normal');
    expect(cpuOrder[2]).toContain('HK-Offline');
    expect(wrapper.emitted('update:ordered-ids')?.at(-1)).toEqual([['w-jp-high', 'w-us-ok', 'w-hk-off']]);

    // Switch to Name sort via official Select component
    await selectSortOption('按名称');
    const nameOrder = getOrder();
    expect(nameOrder[0]).toContain('HK-Offline');
    expect(nameOrder[1]).toContain('JP-HighCPU');
    expect(nameOrder[2]).toContain('US-Normal');
    expect(wrapper.emitted('update:ordered-ids')?.at(-1)).toEqual([['w-hk-off', 'w-jp-high', 'w-us-ok']]);
  });

  it('supports custom group tab switching, ungrouped filtering, and manage-groups trigger', async () => {
    wrapper = mountSidebar({
      workers: sampleWorkers,
      groups: ['中转', '落地'],
      selectedWorkerId: 'w-us-ok',
      hideIp: false,
    });
    await flushPromises();
    await nextTick();

    const tabsContainer = wrapper.find('[data-testid="host-sidebar-group-tabs"]');
    expect(tabsContainer.exists()).toBe(true);
    expect(tabsContainer.element.parentElement?.classList.contains('flex-row')).toBe(true);
    expect(tabsContainer.element.parentElement?.classList.contains('flex-col')).toBe(false);
    const tabs = tabsContainer.findAll('[role="tab"]');
    expect(tabs.map((tab) => tab.text())).toEqual(['全部 (3)', '中转 (1)', '落地 (1)', '未分组 (1)']);

    // Switch to 中转 tab
    const relayTab = tabs.find((btn) => btn.text().includes('中转'));
    await relayTab.trigger('mousedown', { button: 0, ctrlKey: false });
    await nextTick();
    let filtered = wrapper.findAll('[data-testid="host-sidebar-item"]');
    expect(filtered).toHaveLength(1);
    expect(filtered[0].text()).toContain('JP-HighCPU');
    expect(wrapper.text()).toContain('全部 (1)');
    expect(wrapper.text()).toContain('在线 (1)');
    expect(wrapper.text()).toContain('离线 (0)');

    // Switch to 未分组 tab
    const ungroupedTab = tabs.find((btn) => btn.text().includes('未分组'));
    await ungroupedTab.trigger('mousedown', { button: 0, ctrlKey: false });
    await nextTick();
    filtered = wrapper.findAll('[data-testid="host-sidebar-item"]');
    expect(filtered).toHaveLength(1);
    expect(filtered[0].text()).toContain('HK-Offline');

    // Switch back to 全部 tab
    const allTab = tabs.find((btn) => btn.text().includes('全部'));
    await allTab.trigger('mousedown', { button: 0, ctrlKey: false });
    await nextTick();
    expect(wrapper.findAll('[data-testid="host-sidebar-item"]')).toHaveLength(3);

    // Manage groups button emits manage-groups
    await wrapper.find('[data-testid="host-sidebar-manage-groups"]').trigger('click');
    expect(wrapper.emitted('manage-groups')).toHaveLength(1);
  });

  it('hides group tabs when no custom groups exist while keeping manage-groups button visible', () => {
    wrapper = mountSidebar({
      workers: sampleWorkers.map((wk) => ({ ...wk, group: '' })),
      groups: [],
      selectedWorkerId: 'w-us-ok',
      hideIp: false,
    });

    expect(wrapper.find('[data-testid="host-sidebar-group-tabs"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="host-sidebar-manage-groups"]').exists()).toBe(true);
  });

  it('renders emoji flag icons for 2-letter region codes and globe fallback for AUTO/empty regions', async () => {
    wrapper = mountSidebar({
      workers: [
        ...sampleWorkers,
        {
          id: 'w-auto',
          name: 'Auto-Node',
          region: 'AUTO',
          publicHost: '4.4.4.4',
          online: true,
          inboundsCount: 0,
          appliedVersion: 1,
          configVersion: 1,
        },
      ],
      selectedWorkerId: 'w-us-ok',
      hideIp: false,
    });
    await flushPromises();
    await nextTick();

    const flags = wrapper.findAll('[data-testid="country-flag"]');
    expect(flags).toHaveLength(4);
    const flagTexts = flags.map((el) => el.text());
    expect(flagTexts).toContain('🇭🇰');
    expect(flagTexts).toContain('🇯🇵');
    expect(flagTexts).toContain('🇺🇸');
    expect(flagTexts).toContain('🌐');
  });

  it('formats CPU, memory, disk percentages, network rates, and cumulative traffic to 2 decimal places', async () => {
    wrapper = mountSidebar({
      workers: [
        {
          id: 'w-fmt',
          name: 'OKRA',
          region: 'KR',
          publicHost: '1.2.3.4',
          online: true,
          inboundsCount: 0,
          appliedVersion: 1,
          configVersion: 1,
          metrics: {
            cpuPercent: 23.22,
            memUsedBytes: 4827,
            memTotalBytes: 10000,
            diskUsedBytes: 1490,
            diskTotalBytes: 10000,
            txBytesPerSec: 1618,
            rxBytesPerSec: 225,
            txTotalBytes: Math.round(1.15 * 1024 * 1024 * 1024 * 1024),
            rxTotalBytes: Math.round(94.6 * 1024 * 1024 * 1024),
            uptimeSec: 3600,
          },
        },
      ],
      selectedWorkerId: 'w-fmt',
      hideIp: false,
    });
    await flushPromises();
    await nextTick();

    const itemText = wrapper.find('[data-testid="host-sidebar-item"]').text();
    expect(itemText).toContain('23.22%');
    expect(itemText).toContain('48.27%');
    expect(itemText).toContain('14.90%');
    expect(itemText).toContain('1.58K/s');
    expect(itemText).toContain('0.22K/s');
    expect(itemText).toContain('1.15 TB');
    expect(itemText).toContain('94.60 GB');
  });

  it('blurs public IP with CSS instead of replacing it with asterisks when hideIp is enabled', () => {
    wrapper = mountSidebar({
      workers: sampleWorkers,
      selectedWorkerId: 'w-us-ok',
      hideIp: true,
    });

    const firstItem = wrapper.find('[data-testid="host-sidebar-item"]');
    expect(firstItem.text()).not.toContain('***');
    expect(firstItem.html()).toContain('blur-xs');
  });

  it('switches between 2-column card grid and wide row list view', async () => {
    wrapper = mountSidebar({
      workers: sampleWorkers,
      selectedWorkerId: 'w-us-ok',
      hideIp: false,
    });
    await flushPromises();

    expect(wrapper.find('[data-testid="host-sidebar-cards-grid"]').exists()).toBe(true);

    await wrapper.find('[data-testid="host-sidebar-view-list"]').trigger('click');
    await nextTick();
    expect(wrapper.find('[data-testid="host-sidebar-list-rows"]').exists()).toBe(true);
    expect(wrapper.findAll('[data-testid="host-sidebar-item"]')).toHaveLength(3);

    await wrapper.find('[data-testid="host-sidebar-view-cards"]').trigger('click');
    await nextTick();
    expect(wrapper.find('[data-testid="host-sidebar-cards-grid"]').exists()).toBe(true);
  });

  it('uses uniform space-y-4 / gap-4 spacing across toolbar and host cards on all viewports', async () => {
    wrapper = mountSidebar({
      workers: sampleWorkers,
      selectedWorkerId: 'w-us-ok',
      hideIp: false,
    });
    await flushPromises();

    expect(wrapper.find('section').classes()).toContain('space-y-4');
    const gridClasses = wrapper.find('[data-testid="host-sidebar-cards-grid"]').classes();
    expect(gridClasses).toContain('gap-4');
    expect(gridClasses).not.toContain('gap-3');
    expect(gridClasses).not.toContain('sm:gap-4');
  });

  it('renders shape icon, dashed muted styling, and hides stale live rates for offline hosts in both card and list views', async () => {
    const workers = [
      {
        id: 'w-online',
        name: 'Online-Host',
        region: 'US',
        os: 'linux',
        osDistro: 'Debian 12',
        publicHost: '1.1.1.1',
        online: true,
        inboundsCount: 1,
        appliedVersion: 1,
        configVersion: 1,
        metrics: {
          cpuPercent: 10,
          memUsedBytes: 100,
          memTotalBytes: 1000,
          diskUsedBytes: 100,
          diskTotalBytes: 1000,
          txBytesPerSec: 2048,
          rxBytesPerSec: 4096,
          txTotalBytes: 1024,
          rxTotalBytes: 2048,
          uptimeSec: 3600,
        },
      },
      {
        id: 'w-offline',
        name: 'Offline-Host',
        region: 'ID',
        os: 'linux',
        publicHost: '2.2.2.2',
        online: false,
        inboundsCount: 0,
        appliedVersion: 1,
        configVersion: 1,
        metrics: {
          cpuPercent: 15,
          memUsedBytes: 200,
          memTotalBytes: 1000,
          diskUsedBytes: 200,
          diskTotalBytes: 1000,
          txBytesPerSec: 512,
          rxBytesPerSec: 1024,
          txTotalBytes: 4096,
          rxTotalBytes: 8192,
          uptimeSec: 7200,
        },
      },
    ];

    wrapper = mountSidebar({
      workers,
      selectedWorkerId: 'w-online',
      hideIp: false,
    });
    await flushPromises();
    await nextTick();

    const assertCardOrListRendering = () => {
      const offlineItem = wrapper.find('[data-testid="host-sidebar-item"][data-online="false"]');
      const onlineItem = wrapper.find('[data-testid="host-sidebar-item"][data-online="true"]');

      expect(offlineItem.exists()).toBe(true);
      expect(onlineItem.exists()).toBe(true);

      expect(offlineItem.classes()).toContain('border-dashed');
      expect(offlineItem.find('[data-testid="host-status-offline-icon"]').exists()).toBe(true);
      expect(offlineItem.find('[data-testid="host-status-online-icon"]').exists()).toBe(false);
      expect(offlineItem.find('[data-testid="host-status-offline-badge"]').exists()).toBe(false);
      expect(offlineItem.html()).toContain('grayscale');
      expect(offlineItem.text()).not.toContain('0.50K/s');
      expect(offlineItem.text()).not.toContain('1.00K/s');

      expect(onlineItem.classes()).not.toContain('border-dashed');
      expect(onlineItem.find('[data-testid="host-status-online-icon"]').exists()).toBe(true);
      expect(onlineItem.find('[data-testid="host-status-offline-icon"]').exists()).toBe(false);
      expect(onlineItem.find('[data-testid="host-status-offline-badge"]').exists()).toBe(false);
      expect(onlineItem.text()).toContain('2.00K/s');
      expect(onlineItem.text()).toContain('4.00K/s');
    };

    // Card view assertions
    expect(wrapper.find('[data-testid="host-sidebar-cards-grid"]').exists()).toBe(true);
    assertCardOrListRendering();

    // Switch to list view and assert parity + OS distro display
    await wrapper.find('[data-testid="host-sidebar-view-list"]').trigger('click');
    await nextTick();
    expect(wrapper.find('[data-testid="host-sidebar-list-rows"]').exists()).toBe(true);
    assertCardOrListRendering();
    expect(wrapper.find('[data-testid="host-sidebar-item"][data-online="true"]').text()).toContain('Debian 12');
    expect(wrapper.find('[data-testid="host-sidebar-item"][data-online="false"]').text()).toContain('Linux');
  });
});

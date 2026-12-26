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
    tags: ['落地', '美西'],
    publicHost: '1.1.1.1',
    online: true,
    inboundsCount: 2,
    appliedHash: 'a3f9c21deadbeef',
    configHash: 'a3f9c21deadbeef',
    metrics: { cpuPercent: 12, memUsed: 30, memTotal: 100 },
  },
  {
    id: 'w-jp-high',
    name: 'JP-HighCPU',
    region: 'JP',
    tags: ['中转', '落地'],
    publicHost: '2.2.2.2',
    online: true,
    inboundsCount: 1,
    appliedHash: 'b4e8d10deadbeef',
    configHash: 'b4e8d10deadbeef',
    metrics: { cpuPercent: 92, memUsed: 40, memTotal: 100 },
  },
  {
    id: 'w-hk-off',
    name: 'HK-Offline',
    region: 'HK',
    tags: [],
    publicHost: '3.3.3.3',
    online: false,
    inboundsCount: 0,
    appliedHash: 'c5f7e20deadbeef',
    configHash: 'c5f7e20deadbeef',
    metrics: { cpuPercent: 5, memUsed: 20, memTotal: 100 },
  },
];

describe('HostSidebar compact list, sorting, and multi-tag filtering', () => {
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

  it('sorts hosts by name by default, uses official Select dropdown, and emits ordered IDs', async () => {
    const sortWorkers = [
      {
        id: 'w-zz-off',
        name: 'ZZ-Offline',
        region: 'HK',
        tags: [],
        publicHost: '3.3.3.3',
        online: false,
        inboundsCount: 0,
        appliedHash: 'c5f7e20deadbeef',
        configHash: 'c5f7e20deadbeef',
        metrics: { cpuPercent: 5, memUsed: 20, memTotal: 100 },
      },
      {
        id: 'w-mm-high',
        name: 'MM-HighCPU',
        region: 'JP',
        tags: [],
        publicHost: '2.2.2.2',
        online: true,
        inboundsCount: 1,
        appliedHash: 'b4e8d10deadbeef',
        configHash: 'b4e8d10deadbeef',
        metrics: { cpuPercent: 92, memUsed: 40, memTotal: 100 },
      },
      {
        id: 'w-aa-ok',
        name: 'AA-Normal',
        region: 'US',
        tags: [],
        publicHost: '1.1.1.1',
        online: true,
        inboundsCount: 2,
        appliedHash: 'a3f9c21deadbeef',
        configHash: 'a3f9c21deadbeef',
        metrics: { cpuPercent: 12, memUsed: 30, memTotal: 100 },
      },
    ];

    wrapper = mountSidebar({
      workers: sortWorkers,
      hideIp: false,
    });
    await flushPromises();
    await nextTick();

    expect(wrapper.find('[data-testid="host-sidebar-cards-grid"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="host-sidebar-sort"]').text()).toContain('按名称');

    const getOrder = () => wrapper.findAll('[data-testid="host-sidebar-item"]').map((el) => el.text());

    // Default name sort: AA-Normal > MM-HighCPU > ZZ-Offline
    const defaultOrder = getOrder();
    expect(defaultOrder[0]).toContain('AA-Normal');
    expect(defaultOrder[1]).toContain('MM-HighCPU');
    expect(defaultOrder[2]).toContain('ZZ-Offline');
    expect(wrapper.emitted('update:ordered-ids')?.at(-1)).toEqual([['w-aa-ok', 'w-mm-high', 'w-zz-off']]);

    // Switch to Attention sort via official Select component
    await selectSortOption('异常优先');
    const attentionOrder = getOrder();
    expect(attentionOrder[0]).toContain('ZZ-Offline');
    expect(attentionOrder[1]).toContain('MM-HighCPU');
    expect(attentionOrder[2]).toContain('AA-Normal');
    expect(wrapper.emitted('update:ordered-ids')?.at(-1)).toEqual([['w-zz-off', 'w-mm-high', 'w-aa-ok']]);

    // Switch to CPU sort via official Select component
    await selectSortOption('按 CPU 占用');
    const cpuOrder = getOrder();
    expect(cpuOrder[0]).toContain('MM-HighCPU');
    expect(cpuOrder[1]).toContain('AA-Normal');
    expect(cpuOrder[2]).toContain('ZZ-Offline');
    expect(wrapper.emitted('update:ordered-ids')?.at(-1)).toEqual([['w-mm-high', 'w-aa-ok', 'w-zz-off']]);
  });

  it('supports multi-select tag filtering (AND intersection), untagged filtering, tag chips, and manage-tags trigger', async () => {
    wrapper = mountSidebar({
      workers: sampleWorkers,
      tags: ['中转', '落地', '美西'],
      hideIp: false,
    });
    await flushPromises();
    await nextTick();

    const filterBar = wrapper.find('[data-testid="host-sidebar-tag-tabs"]');
    expect(filterBar.exists()).toBe(true);
    const tagButtons = filterBar.findAll('[data-testid="host-sidebar-tag-tab-item"]');
    expect(tagButtons.map((btn) => btn.text())).toEqual(['中转', '落地', '美西']);
    expect(filterBar.find('[data-testid="host-sidebar-tag-tab-untagged"]').exists()).toBe(true);

    // Card view renders tag chips on tagged workers
    const tagChipRows = wrapper.findAll('[data-testid="host-sidebar-item-tags"]');
    expect(tagChipRows).toHaveLength(2);

    // Single-tag filter: 落地 matches US-Normal & JP-HighCPU
    await tagButtons[1].trigger('click');
    await nextTick();
    let filtered = wrapper.findAll('[data-testid="host-sidebar-item"]');
    expect(filtered).toHaveLength(2);
    const statusTabs = wrapper
      .findAll('[data-slot="segmented-control"]')[1]
      .findAll('[data-slot="segmented-control-item"]');
    expect(statusTabs.map((el) => el.find('span').text())).toEqual(['全部', '在线', '离线']);
    expect(statusTabs.map((el) => el.get('[data-slot="segmented-control-count"]').text())).toEqual(['2', '2', '0']);

    // Multi-tag AND intersection: 落地 + 美西 narrows down to US-Normal only
    await tagButtons[2].trigger('click');
    await nextTick();
    filtered = wrapper.findAll('[data-testid="host-sidebar-item"]');
    expect(filtered).toHaveLength(1);
    expect(filtered[0].text()).toContain('US-Normal');

    // Switch to untagged filter: HK-Offline only
    await filterBar.find('[data-testid="host-sidebar-tag-tab-untagged"]').trigger('click');
    await nextTick();
    filtered = wrapper.findAll('[data-testid="host-sidebar-item"]');
    expect(filtered).toHaveLength(1);
    expect(filtered[0].text()).toContain('HK-Offline');

    // Switch back to 全部
    await filterBar.find('[data-testid="host-sidebar-tag-tab-all"]').trigger('click');
    await nextTick();
    expect(wrapper.findAll('[data-testid="host-sidebar-item"]')).toHaveLength(3);

    // Manage tags button emits manage-tags
    await wrapper.find('[data-testid="host-sidebar-manage-tags"]').trigger('click');
    expect(wrapper.emitted('manage-tags')).toHaveLength(1);
  });

  it('hides tag filter bar when no tags exist while keeping manage-tags button visible', () => {
    wrapper = mountSidebar({
      workers: sampleWorkers.map((wk) => ({ ...wk, tags: [] })),
      tags: [],
      hideIp: false,
    });

    expect(wrapper.find('[data-testid="host-sidebar-tag-tabs"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="host-sidebar-manage-tags"]').exists()).toBe(true);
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
          appliedHash: 'a3f9c21deadbeef',
          configHash: 'a3f9c21deadbeef',
        },
      ],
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
          appliedHash: 'a3f9c21deadbeef',
          configHash: 'a3f9c21deadbeef',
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
      hideIp: true,
    });

    const firstItem = wrapper.find('[data-testid="host-sidebar-item"]');
    expect(firstItem.text()).not.toContain('***');
    expect(firstItem.html()).toContain('blur-xs');
  });

  it('switches between 2-column card grid and wide row list view', async () => {
    wrapper = mountSidebar({
      workers: sampleWorkers,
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
        appliedHash: 'a3f9c21deadbeef',
        configHash: 'a3f9c21deadbeef',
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
        appliedHash: 'a3f9c21deadbeef',
        configHash: 'a3f9c21deadbeef',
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

  it('renders batch upgrade button, emits upgrade-all, and disables when offline or busy', async () => {
    wrapper = mountSidebar({
      workers: sampleWorkers,
      hideIp: false,
      batchUpgradeBusy: false,
    });
    await flushPromises();
    await nextTick();

    const btn = wrapper.find('[data-testid="host-sidebar-batch-upgrade"]');
    expect(btn.exists()).toBe(true);
    expect(btn.attributes('disabled')).toBeUndefined();

    await btn.trigger('click');
    expect(wrapper.emitted('upgrade-all')).toHaveLength(1);

    await wrapper.setProps({ batchUpgradeBusy: true });
    expect(wrapper.find('[data-testid="host-sidebar-batch-upgrade"]').attributes('disabled')).toBeDefined();

    await wrapper.setProps({
      batchUpgradeBusy: false,
      workers: [sampleWorkers[2]],
    });
    expect(wrapper.find('[data-testid="host-sidebar-batch-upgrade"]').attributes('disabled')).toBeDefined();
  });

  it('renders unified header typography, online count badge, subtitle, and accent onboard button', async () => {
    wrapper = mountSidebar({
      workers: sampleWorkers,
      hideIp: false,
    });
    await flushPromises();
    await nextTick();

    const heading = wrapper.find('h2');
    expect(heading.exists()).toBe(true);
    expect(heading.classes()).toEqual(expect.arrayContaining(['text-lg', 'font-semibold', 'text-fg']));
    expect(heading.text()).toBe('服务器列表');

    const countBadge = wrapper.find('[data-testid="host-sidebar-count-badge"]');
    expect(countBadge.exists()).toBe(true);
    expect(countBadge.text()).toBe('2/3 在线');

    const subtitle = wrapper.find('p');
    expect(subtitle.exists()).toBe(true);
    expect(subtitle.text()).toBe('管理已接入的自建服务器，实时查看状态、负载与流量，支持标签筛选与一键升级。');

    const onboardBtn = wrapper.find('[data-testid="host-sidebar-onboard-btn"]');
    expect(onboardBtn.exists()).toBe(true);
    expect(onboardBtn.classes()).toContain('bg-accent');
    await onboardBtn.trigger('click');
    expect(wrapper.emitted('onboard')).toHaveLength(1);
  });

  it('renders pure configSync state badges without numeric version fallback', async () => {
    localStorage.clear();
    wrapper = mountSidebar({
      workers: [
        {
          id: 'w-syncing',
          name: 'Node-Syncing',
          region: 'US',
          publicHost: '1.1.1.1',
          online: true,
          inboundsCount: 1,
          appliedHash: '1111111',
          configHash: '2222222',
          configSync: { state: 'syncing', targetHash: '2222222' },
        },
        {
          id: 'w-retrying',
          name: 'Node-Retrying',
          region: 'JP',
          publicHost: '2.2.2.2',
          online: true,
          inboundsCount: 1,
          configSync: { state: 'retrying', targetHash: '3333333', error: 'timeout' },
        },
        {
          id: 'w-failed',
          name: 'Node-Failed',
          region: 'SG',
          publicHost: '3.3.3.3',
          online: true,
          inboundsCount: 1,
          configSync: { state: 'failed', targetHash: '4444444', error: 'bad cfg' },
        },
        {
          id: 'w-synced',
          name: 'Node-Synced',
          region: 'HK',
          publicHost: '4.4.4.4',
          online: true,
          inboundsCount: 1,
          appliedHash: '5555555',
          configHash: '5555555',
          configSync: { state: 'synced', targetHash: '5555555' },
          metrics: { cpuPercent: 10, memUsed: 20, memTotal: 100, uptimeSec: 3600 },
        },
        {
          id: 'w-no-sync-obj',
          name: 'Node-NoSyncObj',
          region: 'KR',
          publicHost: '5.5.5.5',
          online: true,
          inboundsCount: 1,
          appliedHash: 'aaaaaaa',
          configHash: 'bbbbbbb',
        },
      ],
      hideIp: false,
    });
    await flushPromises();
    await nextTick();

    const syncBadges = wrapper.findAll('[data-testid="sidebar-worker-sync"]');
    expect(syncBadges.map((el) => el.text())).toEqual(['同步失败', '重试中', '同步中']);
    expect(wrapper.text()).not.toMatch(/v\d+\/v\d+/);
  });
});

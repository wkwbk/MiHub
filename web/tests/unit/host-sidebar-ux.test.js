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

describe('HostSidebar compact list, sorting, and region filtering/grouping', () => {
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

  it('supports quick region filtering and collapsible region grouping', async () => {
    wrapper = mountSidebar({
      workers: sampleWorkers,
      selectedWorkerId: 'w-us-ok',
      hideIp: false,
    });

    // Region chips are rendered when 2+ regions exist
    const chips = wrapper.find('[data-testid="host-sidebar-region-chips"]').findAll('button');
    const jpChip = chips.find((btn) => btn.text().includes('JP'));
    expect(jpChip).toBeTruthy();

    await jpChip.trigger('click');
    const filtered = wrapper.findAll('[data-testid="host-sidebar-item"]');
    expect(filtered).toHaveLength(1);
    expect(filtered[0].text()).toContain('JP-HighCPU');

    // Clicking the same region chip again clears the filter
    await jpChip.trigger('click');
    expect(wrapper.findAll('[data-testid="host-sidebar-item"]')).toHaveLength(3);

    // Toggle region grouping
    await wrapper.find('[data-testid="host-sidebar-group-toggle"]').trigger('click');
    expect(wrapper.findAll('[data-testid="host-sidebar-item"]')).toHaveLength(3);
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
});

import { describe, expect, it } from 'vitest';
import { mount } from '@vue/test-utils';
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
  it('sorts offline and high-load hosts first by default (attention sort) and supports switching sort modes', async () => {
    const wrapper = mount(HostSidebar, {
      props: {
        workers: sampleWorkers,
        selectedWorkerId: 'w-us-ok',
        hideIp: false,
      },
    });

    const getOrder = () => wrapper.findAll('[data-testid="host-sidebar-item"]').map((el) => el.text());

    // Default attention sort: Offline > High CPU > Normal
    const defaultOrder = getOrder();
    expect(defaultOrder[0]).toContain('HK-Offline');
    expect(defaultOrder[1]).toContain('JP-HighCPU');
    expect(defaultOrder[2]).toContain('US-Normal');

    // Switch to CPU sort
    await wrapper.find('[data-testid="host-sidebar-sort"]').setValue('cpu');
    const cpuOrder = getOrder();
    expect(cpuOrder[0]).toContain('JP-HighCPU');
    expect(cpuOrder[1]).toContain('US-Normal');
    expect(cpuOrder[2]).toContain('HK-Offline');

    // Switch to Name sort
    await wrapper.find('[data-testid="host-sidebar-sort"]').setValue('name');
    const nameOrder = getOrder();
    expect(nameOrder[0]).toContain('HK-Offline');
    expect(nameOrder[1]).toContain('JP-HighCPU');
    expect(nameOrder[2]).toContain('US-Normal');
  });

  it('supports quick region filtering and collapsible region grouping', async () => {
    const wrapper = mount(HostSidebar, {
      props: {
        workers: sampleWorkers,
        selectedWorkerId: 'w-us-ok',
        hideIp: false,
      },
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
    const wrapper = mount(HostSidebar, {
      props: {
        workers: sampleWorkers,
        selectedWorkerId: 'w-us-ok',
        hideIp: true,
      },
    });

    const firstItem = wrapper.find('[data-testid="host-sidebar-item"]');
    expect(firstItem.text()).not.toContain('***');
    expect(firstItem.html()).toContain('blur-[4px]');
  });
});

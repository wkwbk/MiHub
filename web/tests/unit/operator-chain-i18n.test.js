import { describe, expect, it } from 'vitest';
import { mount } from '@vue/test-utils';
import OperatorChain from '@/components/operators/OperatorChain.vue';
import { createI18n } from '@/i18n/index.js';

const popoverStubs = {
  Popover: {
    props: ['open'],
    emits: ['update:open'],
    template: '<div><slot /></div>',
  },
  PopoverTrigger: { template: '<div><slot /></div>' },
  PopoverContent: { template: '<div data-slot="popover-content"><slot /></div>' },
};

const englishGlobal = () => ({
  plugins: [createI18n({ initialLocale: 'en-US' })],
  stubs: {
    ...popoverStubs,
    draggable: {
      props: ['modelValue'],
      template:
        '<div><div v-for="element in modelValue" :key="element.id"><slot name="item" :element="element" /></div></div>',
    },
  },
});

const expectNoChineseOrKeys = (text) => {
  expect(text).not.toMatch(/[\u4e00-\u9fff]/);
  expect(text).not.toMatch(/\b(operators|common|actions)\./);
};

const operatorList = [
  {
    id: 'filter-1',
    type: 'filter',
    enabled: true,
    params: {
      useless: { enabled: false },
      protocols: { enabled: false, values: [] },
      regions: { enabled: false, values: [] },
      include: { enabled: false, rules: [] },
      exclude: { enabled: false, rules: [] },
    },
  },
  {
    id: 'rename-1',
    type: 'rename',
    enabled: true,
    params: {
      regex: { enabled: true, rules: [] },
      template: { enabled: false, template: '', offset: 1 },
    },
  },
  {
    id: 'sort-1',
    type: 'sort',
    enabled: true,
    params: { keys: [{ key: 'tag', order: 'asc', customOrder: [] }] },
  },
  {
    id: 'dedup-1',
    type: 'dedup',
    enabled: true,
    params: { mode: 'serverPort', includeProtocol: true, prefer: { protocolOrder: [] } },
  },
  {
    id: 'set-prop-1',
    type: 'set-property',
    enabled: true,
    params: { udp: 'keep', tfo: 'keep', skipCertVerify: 'keep' },
  },
  {
    id: 'resolve-1',
    type: 'resolve-domain',
    enabled: true,
    params: { provider: 'auto', ipType: 'IPv4', removeUnresolved: false },
  },
];

describe('operator chain English translations', () => {
  it('renders compact empty state and inline add bar in English', () => {
    const wrapper = mount(OperatorChain, {
      props: { modelValue: [] },
      global: englishGlobal(),
    });

    expect(wrapper.text()).toContain('No steps yet. Add one below or pick a quick preset:');
    expect(wrapper.text()).toContain('Clean + standard naming');
    expect(wrapper.find('[data-testid="add-op-filter"]').text()).toBe('Filter');
    expect(wrapper.find('[data-testid="add-op-filter"] svg').exists()).toBe(true);
    expect(wrapper.find('[data-testid="add-op-rename"]').text()).toBe('Rename');
    expect(wrapper.find('[data-testid="add-op-sort"]').text()).toBe('Sort');
    expect(wrapper.find('[data-testid="add-op-dedup"]').text()).toBe('Dedup');
    expect(wrapper.find('[data-testid="add-op-set-property"]').text()).toBe('Properties');
    expect(wrapper.find('[data-testid="add-op-resolve-domain"]').text()).toBe('Resolve DNS');
    expect(wrapper.text()).not.toContain('Script execution');
    expectNoChineseOrKeys(wrapper.text());
  });

  it('renders expanded operator editors in English', async () => {
    const wrapper = mount(OperatorChain, {
      props: { modelValue: operatorList },
      global: englishGlobal(),
    });

    expect(wrapper.text()).toContain('DNS provider');
    expectNoChineseOrKeys(wrapper.text());

    const headers = wrapper.findAll('[data-testid="operator-card-header"]');

    await headers[0].trigger('click');
    expect(wrapper.text()).toContain('Remove junk nodes');
    expect(wrapper.text()).toContain('Protocol limit');
    expect(wrapper.text()).toContain('Region limit');
    expect(wrapper.text()).toContain('Include nodes (regex)');
    expect(wrapper.text()).toContain('Exclude nodes (regex)');
    expectNoChineseOrKeys(wrapper.text());

    await headers[1].trigger('click');
    expect(wrapper.text()).toContain('Regex replacement');
    expect(wrapper.text()).toContain('Common regex');
    expect(wrapper.text()).toContain('No regex rules yet');
    expectNoChineseOrKeys(wrapper.text());

    await headers[2].trigger('click');
    expect(wrapper.text()).toContain('Sort weights');
    expect(wrapper.text()).toContain('Add condition');
    expect(wrapper.text()).toContain('Primary tag');
    expectNoChineseOrKeys(wrapper.text());

    await headers[3].trigger('click');
    expect(wrapper.text()).toContain('Include protocol in deduplication');
    expect(wrapper.text()).toContain('Preferred protocols to keep');
    expectNoChineseOrKeys(wrapper.text());

    await headers[4].trigger('click');
    expect(wrapper.text()).toContain('UDP relay');
    expect(wrapper.text()).toContain('TCP Fast Open (TFO)');
    expect(wrapper.text()).toContain('Dialer proxy');
    expectNoChineseOrKeys(wrapper.text());
  });
});

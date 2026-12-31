import { createPinia, setActivePinia } from 'pinia';
import { mount } from '@vue/test-utils';
import { beforeEach, describe, expect, it } from 'vitest';
import { Badge } from '@/components/ui/badge/index.js';
import { FilterChip } from '@/components/ui/filter-chip/index.js';
import { Input } from '@/components/ui/input/index.js';
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group/index.js';
import { SearchInput } from '@/components/ui/search-input/index.js';
import { SegmentedControl } from '@/components/ui/segmented-control/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import DevDesignSystemView from '@/views/DevDesignSystemView.vue';

describe('Core UI primitives', () => {
  beforeEach(() => {
    setActivePinia(createPinia());
  });

  it('renders Badge as span or button with data-corner="control" and size classes', () => {
    const xsBadge = mount(Badge, {
      props: { variant: 'muted', size: 'xs' },
      slots: { default: '已选 0 / 共 5 台' },
    });
    expect(xsBadge.classes()).toEqual(
      expect.arrayContaining(['inline-flex', 'items-center', 'leading-none', 'tabular-nums', 'h-5', 'text-[11px]']),
    );
    expect(xsBadge.classes()).not.toContain('font-mono');

    const staticBadge = mount(Badge, {
      props: { variant: 'success', size: 'sm' },
      slots: { default: 'OK' },
    });
    expect(staticBadge.element.tagName).toBe('SPAN');
    expect(staticBadge.attributes('data-corner')).toBe('control');
    expect(staticBadge.attributes('data-variant')).toBe('success');
    expect(staticBadge.classes()).toContain('h-5');
    expect(staticBadge.classes()).toContain('rounded-sm');
    expect(staticBadge.classes()).toEqual(
      expect.arrayContaining(['inline-flex', 'items-center', 'leading-none', 'tabular-nums']),
    );

    const btnBadge = mount(Badge, {
      props: { as: 'button', size: 'md', interactive: true },
      slots: { default: 'HY2' },
    });
    expect(btnBadge.element.tagName).toBe('BUTTON');
    expect(btnBadge.attributes('type')).toBe('button');
    expect(btnBadge.classes()).toContain('h-6');
    expect(btnBadge.classes()).toContain('cursor-pointer');
  });

  it('renders FilterChip with active state, aria-pressed, and ghost variant', () => {
    const chip = mount(FilterChip, {
      props: { active: true, variant: 'subtle' },
      slots: { default: '全部' },
    });
    expect(chip.attributes('data-corner')).toBe('control');
    expect(chip.attributes('aria-pressed')).toBe('true');
    expect(chip.attributes('data-active')).toBe('');
    expect(chip.classes()).toContain('h-7');
    expect(chip.classes()).toContain('rounded-md');
    expect(chip.find('[data-slot="filter-chip-count"]').exists()).toBe(false);

    const withZeroCount = mount(FilterChip, {
      props: { count: 0, variant: 'subtle' },
      slots: { default: '自定义证书' },
    });
    const zeroCountEl = withZeroCount.get('[data-slot="filter-chip-count"]');
    expect(zeroCountEl.text()).toBe('0');
    expect(zeroCountEl.classes()).toEqual(
      expect.arrayContaining(['font-mono', 'text-xs', 'leading-none', 'tabular-nums', 'text-fg-subtle']),
    );

    const withCount = mount(FilterChip, {
      props: { count: 26 },
      slots: { default: 'HY2' },
    });
    const countEl = withCount.get('[data-slot="filter-chip-count"]');
    expect(countEl.text()).toBe('26');
    expect(countEl.classes()).toEqual(
      expect.arrayContaining(['font-mono', 'text-xs', 'leading-none', 'tabular-nums', 'text-fg-subtle']),
    );

    const compact = mount(FilterChip, {
      props: { size: 'sm', active: true },
      slots: { default: 'vless' },
    });
    expect(compact.attributes('data-size')).toBe('sm');
    expect(compact.classes()).toContain('h-6');
    expect(compact.classes()).toContain('px-2');

    const ghost = mount(FilterChip, {
      props: { variant: 'ghost' },
      slots: { default: '清除' },
    });
    expect(ghost.attributes('aria-pressed')).toBeUndefined();
    expect(ghost.classes()).toContain('border-transparent');
  });

  it('renders SearchInput with v-model, countText, clear button, and data-corner attributes', async () => {
    const wrapper = mount(SearchInput, {
      props: {
        modelValue: 'hk',
        countText: '2/10',
        placeholder: 'Search nodes',
        clearLabel: 'Clear',
        inputTestId: 'node-search-input',
        clearTestId: 'node-search-clear',
      },
    });
    expect(wrapper.attributes('data-corner')).toBe('surface');
    expect(wrapper.classes()).toContain('bezel-well');
    expect(wrapper.classes()).toContain('h-8');
    expect(wrapper.text()).toContain('2/10');

    const input = wrapper.get('[data-testid="node-search-input"]');
    expect(input.attributes('data-corner')).toBe('control');
    expect(input.classes()).toContain('pr-20');
    await input.setValue('sg');
    expect(wrapper.emitted('update:modelValue')?.[0]).toEqual(['sg']);

    await wrapper.get('[data-testid="node-search-clear"]').trigger('click');
    expect(wrapper.emitted('update:modelValue')?.[1]).toEqual(['']);
    expect(wrapper.emitted('clear')).toHaveLength(1);

    const emptyWithCount = mount(SearchInput, {
      props: {
        modelValue: '',
        countText: '0/10',
        placeholder: 'Search nodes',
        inputTestId: 'empty-search-input',
      },
    });
    const emptyInput = emptyWithCount.get('[data-testid="empty-search-input"]');
    expect(emptyInput.classes()).toContain('pr-3');
    expect(emptyInput.classes()).not.toContain('pr-20');

    for (const [size, heightClass] of [
      ['xs', 'h-7'],
      ['sm', 'h-8'],
      ['md', 'h-9'],
    ]) {
      const sized = mount(SearchInput, { props: { size } });
      expect(sized.attributes('data-size')).toBe(size);
      expect(sized.classes()).toContain(heightClass);
    }
  });

  it('renders SegmentedControl with tablist/tab semantics (not radio) and emits updates', async () => {
    const wrapper = mount(SegmentedControl, {
      props: {
        modelValue: 'all',
        size: 'sm',
        options: [
          { value: 'all', label: 'All', testId: 'seg-all' },
          { value: 'online', label: 'Online', testId: 'seg-online' },
          { value: 'offline', label: 'Offline', disabled: true, testId: 'seg-offline' },
        ],
      },
    });
    expect(wrapper.attributes('role')).toBe('tablist');
    expect(wrapper.attributes('data-corner')).toBe('surface');

    const onlineTab = wrapper.get('[data-testid="seg-online"]');
    expect(onlineTab.attributes('role')).toBe('tab');
    expect(onlineTab.attributes('data-corner')).toBe('control');
    expect(onlineTab.attributes('aria-selected')).toBe('false');

    await onlineTab.trigger('click');
    expect(wrapper.emitted('update:modelValue')?.[0]).toEqual(['online']);

    await wrapper.get('[data-testid="seg-offline"]').trigger('click');
    expect(wrapper.emitted('update:modelValue')).toHaveLength(1);

    const counted = mount(SegmentedControl, {
      props: {
        modelValue: 'all',
        size: 'sm',
        options: [
          { value: 'all', label: 'All', count: 2, testId: 'seg-all' },
          { value: 'empty', label: 'Empty', count: 0, testId: 'seg-empty' },
          { value: 'plain', label: 'Plain', testId: 'seg-plain' },
        ],
      },
    });
    expect(counted.get('[data-testid="seg-all"] [data-slot="segmented-control-count"]').text()).toBe('2');
    const zeroSegCount = counted.get('[data-testid="seg-empty"] [data-slot="segmented-control-count"]');
    expect(zeroSegCount.text()).toBe('0');
    expect(zeroSegCount.classes()).toEqual(
      expect.arrayContaining(['font-mono', 'text-xs', 'leading-none', 'tabular-nums', 'text-fg-subtle']),
    );
    expect(counted.find('[data-testid="seg-plain"] [data-slot="segmented-control-count"]').exists()).toBe(false);
  });

  it('declares data-corner="round" on Switch and RadioGroupItem so corner-shape never leaks onto them', () => {
    const sw = mount(Switch, { props: { modelValue: true } });
    expect(sw.get('[data-slot="switch"]').attributes('data-corner')).toBe('round');
    expect(sw.get('[data-slot="switch-thumb"]').attributes('data-corner')).toBe('round');

    const radio = mount({
      components: { RadioGroup, RadioGroupItem },
      template: '<RadioGroup model-value="a"><RadioGroupItem value="a" /></RadioGroup>',
    });
    expect(radio.get('[data-slot="radio-group-item"]').attributes('data-corner')).toBe('round');
  });

  it('renders Input with canonical size heights (xs/sm/default/lg)', () => {
    const expected = [
      ['xs', 'h-7'],
      ['sm', 'h-8'],
      ['default', 'h-9'],
      ['lg', 'h-10'],
    ];
    for (const [size, heightClass] of expected) {
      const w = mount(Input, { props: { size } });
      expect(w.attributes('data-size')).toBe(size);
      expect(w.attributes('data-corner')).toBe('control');
      expect(w.classes()).toContain(heightClass);
    }
  });

  it('mounts DevDesignSystemView cleanly with Pinia', () => {
    const wrapper = mount(DevDesignSystemView, {
      global: {
        stubs: {
          teleport: true,
        },
      },
    });
    expect(wrapper.find('[data-testid="dev-design-system-view"]').exists()).toBe(true);
    expect(wrapper.text()).toContain('Design System Gallery (DEV)');
  });
});

import { afterEach, describe, expect, it } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { defineComponent, nextTick, ref } from 'vue';
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectLabel,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select/index.js';

const openSelect = async (trigger) => {
  await trigger.trigger('pointerdown', { button: 0, ctrlKey: false });
  await flushPromises();
  await nextTick();
};

describe('Native shadcn-vue Select primitives', () => {
  let wrapper = null;

  afterEach(() => {
    if (wrapper) {
      wrapper.unmount();
      wrapper = null;
    }
    document.body.innerHTML = '';
  });

  it('renders selected label, opens popover on pointerdown, and selects an option', async () => {
    const Host = defineComponent({
      components: { Select, SelectTrigger, SelectValue, SelectContent, SelectItem },
      emits: ['update:modelValue'],
      setup(_, { emit }) {
        const value = ref('zh-CN');
        const onUpdate = (next) => {
          value.value = next;
          emit('update:modelValue', next);
        };
        return { value, onUpdate };
      },
      template: `
        <Select :model-value="value" @update:model-value="onUpdate">
          <SelectTrigger>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="zh-CN">简体中文</SelectItem>
            <SelectItem value="en-US">English</SelectItem>
          </SelectContent>
        </Select>
      `,
    });

    wrapper = mount(Host, { attachTo: document.body });
    await flushPromises();
    await nextTick();

    const trigger = wrapper.find('button[role="combobox"]');
    expect(trigger.text()).toContain('简体中文');
    expect(trigger.attributes('aria-expanded')).toBe('false');

    await openSelect(trigger);

    expect(trigger.attributes('aria-expanded')).toBe('true');
    const popover = document.body.querySelector('[role="listbox"]');
    expect(popover).not.toBeNull();

    const optionButtons = document.body.querySelectorAll('[role="option"]');
    expect(optionButtons.length).toBe(2);
    expect(optionButtons[0].getAttribute('aria-selected')).toBe('true');
    expect(optionButtons[1].getAttribute('aria-selected')).toBe('false');

    optionButtons[1].click();
    await flushPromises();
    await nextTick();

    expect(wrapper.emitted('update:modelValue')?.[0]).toEqual(['en-US']);
    expect(document.body.querySelector('[role="listbox"]')).toBeNull();
  });

  it('supports grouped options, sentinel values, and disabled items', async () => {
    const Host = defineComponent({
      components: { Select, SelectTrigger, SelectValue, SelectContent, SelectGroup, SelectLabel, SelectItem },
      emits: ['update:modelValue'],
      setup(_, { emit }) {
        const value = ref('__inherit__');
        const onUpdate = (next) => {
          value.value = next;
          emit('update:modelValue', next);
        };
        return { value, onUpdate };
      },
      template: `
        <Select :model-value="value" @update:model-value="onUpdate">
          <SelectTrigger>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="__inherit__">跟随全局</SelectItem>
            <SelectGroup>
              <SelectLabel>开关分组</SelectLabel>
              <SelectItem value="true">开启</SelectItem>
              <SelectItem :disabled="true" value="false">关闭</SelectItem>
            </SelectGroup>
          </SelectContent>
        </Select>
      `,
    });

    wrapper = mount(Host, { attachTo: document.body });
    await flushPromises();
    await nextTick();

    const trigger = wrapper.find('button[role="combobox"]');
    expect(trigger.text()).toContain('跟随全局');

    await openSelect(trigger);

    const optionButtons = document.body.querySelectorAll('[role="option"]');
    expect(optionButtons.length).toBe(3);
    expect(document.body.textContent).toContain('开关分组');

    optionButtons[2].click();
    await flushPromises();
    await nextTick();
    expect(wrapper.emitted('update:modelValue')).toBeUndefined();

    optionButtons[1].click();
    await flushPromises();
    await nextTick();
    expect(wrapper.emitted('update:modelValue')?.[0]).toEqual(['true']);
  });

  it('closes on outside pointerdown and Escape key', async () => {
    const Host = defineComponent({
      components: { Select, SelectTrigger, SelectValue, SelectContent, SelectItem },
      setup() {
        const value = ref('a');
        return { value };
      },
      template: `
        <Select v-model="value">
          <SelectTrigger>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="a">Option A</SelectItem>
            <SelectItem value="b">Option B</SelectItem>
          </SelectContent>
        </Select>
      `,
    });

    wrapper = mount(Host, { attachTo: document.body });
    await flushPromises();
    await nextTick();

    const trigger = wrapper.find('button[role="combobox"]');
    await openSelect(trigger);
    expect(document.body.querySelector('[role="listbox"]')).not.toBeNull();

    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    await flushPromises();
    await nextTick();
    expect(document.body.querySelector('[role="listbox"]')).toBeNull();

    await openSelect(trigger);
    expect(document.body.querySelector('[role="listbox"]')).not.toBeNull();

    document.body.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true }));
    await flushPromises();
    await nextTick();
    expect(document.body.querySelector('[role="listbox"]')).toBeNull();
  });

  it('supports multiple selection mode without closing on item click', async () => {
    const Host = defineComponent({
      components: { Select, SelectTrigger, SelectValue, SelectContent, SelectItem },
      emits: ['update:modelValue'],
      setup(_, { emit }) {
        const value = ref(['ss']);
        const onUpdate = (next) => {
          value.value = next;
          emit('update:modelValue', next);
        };
        return { value, onUpdate };
      },
      template: `
        <Select :model-value="value" :multiple="true" @update:model-value="onUpdate">
          <SelectTrigger>
            <SelectValue placeholder="请选择" />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="ss">SS</SelectItem>
            <SelectItem value="vmess">VMess</SelectItem>
          </SelectContent>
        </Select>
      `,
    });

    wrapper = mount(Host, { attachTo: document.body });
    await flushPromises();
    await nextTick();

    const trigger = wrapper.find('button[role="combobox"]');
    await openSelect(trigger);

    const optionButtons = document.body.querySelectorAll('[role="option"]');
    optionButtons[1].click();
    await flushPromises();
    await nextTick();

    expect(wrapper.emitted('update:modelValue')?.[0]).toEqual([['ss', 'vmess']]);
    expect(document.body.querySelector('[role="listbox"]')).not.toBeNull();
  });
});

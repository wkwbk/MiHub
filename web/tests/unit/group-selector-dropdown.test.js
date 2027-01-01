import { afterEach, describe, expect, it } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import TagInput from '@/components/ui/TagInput.vue';

describe('TagInput', () => {
  let wrapper = null;

  afterEach(() => {
    if (wrapper) {
      wrapper.unmount();
      wrapper = null;
    }
    document.body.innerHTML = '';
  });

  it('opens suggestion dropdown on focus and toggles existing tags', async () => {
    wrapper = mount(TagInput, {
      props: {
        modelValue: ['主力'],
        suggestions: ['主力', '流媒体', '家宽'],
        placeholder: '输入或选择标签...',
      },
      attachTo: document.body,
    });

    const input = wrapper.get('input[role="combobox"]');
    await input.trigger('focus');
    await flushPromises();
    await wrapper.vm.$nextTick();

    const dropdown = document.body.querySelector('[data-testid="tag-input-dropdown"]');
    expect(dropdown).not.toBeNull();
    expect(dropdown.textContent).toContain('主力');
    expect(dropdown.textContent).toContain('流媒体');
    expect(dropdown.textContent).toContain('家宽');

    const options = Array.from(dropdown.querySelectorAll('[role="option"]'));
    const mediaOption = options.find((el) => el.textContent.includes('流媒体'));
    mediaOption.dispatchEvent(new MouseEvent('mousedown', { bubbles: true }));
    await flushPromises();
    await wrapper.vm.$nextTick();

    expect(wrapper.emitted('update:modelValue')?.at(-1)).toEqual([['主力', '流媒体']]);
  });

  it('toggles dropdown cleanly on full mousedown -> mouseup -> click sequence without reopening', async () => {
    wrapper = mount(TagInput, {
      props: {
        modelValue: ['WARP'],
        suggestions: ['WARP', '免费', 'EDT'],
        placeholder: '输入或选择标签...',
      },
      attachTo: document.body,
    });

    const toggleBtn = wrapper.get('[data-testid="tag-input-toggle"]').element;
    const dispatchFullClick = async () => {
      toggleBtn.dispatchEvent(new MouseEvent('mousedown', { bubbles: true, cancelable: true }));
      toggleBtn.dispatchEvent(new MouseEvent('mouseup', { bubbles: true, cancelable: true }));
      toggleBtn.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true }));
      await flushPromises();
      await wrapper.vm.$nextTick();
    };

    expect(document.body.querySelector('[data-testid="tag-input-dropdown"]')).toBeNull();

    await dispatchFullClick();
    expect(document.body.querySelector('[data-testid="tag-input-dropdown"]')).not.toBeNull();

    await dispatchFullClick();
    expect(document.body.querySelector('[data-testid="tag-input-dropdown"]')).toBeNull();

    await dispatchFullClick();
    expect(document.body.querySelector('[data-testid="tag-input-dropdown"]')).not.toBeNull();
  });

  it('creates a new tag on Enter and removes last tag on Backspace when input is empty', async () => {
    wrapper = mount(TagInput, {
      props: {
        modelValue: ['香港', '家宽'],
        suggestions: ['香港'],
      },
      attachTo: document.body,
    });

    const input = wrapper.get('input[role="combobox"]');
    await input.setValue('住宅IP');
    await input.trigger('keydown', { key: 'Enter' });

    expect(wrapper.emitted('update:modelValue')?.at(-1)).toEqual([['香港', '家宽', '住宅IP']]);

    await input.setValue('');
    await input.trigger('keydown', { key: 'Backspace' });
    expect(wrapper.emitted('update:modelValue')?.at(-1)).toEqual([['香港']]);
  });

  it('vertically centers leading icon and toggle button to the first-row height for sm and default sizes', () => {
    wrapper = mount(TagInput, {
      props: { size: 'sm', modelValue: [] },
    });
    const smIcon = wrapper.get('[data-testid="tag-input-icon"]');
    const smToggle = wrapper.get('[data-testid="tag-input-toggle"]');
    expect(smIcon.classes()).toContain('h-8');
    expect(smIcon.classes()).toContain('items-center');
    expect(smToggle.classes()).toContain('h-8');
    expect(smToggle.classes()).toContain('items-center');
    wrapper.unmount();

    wrapper = mount(TagInput, {
      props: { size: 'default', modelValue: [] },
    });
    const defaultIcon = wrapper.get('[data-testid="tag-input-icon"]');
    const defaultToggle = wrapper.get('[data-testid="tag-input-toggle"]');
    expect(defaultIcon.classes()).toContain('h-9');
    expect(defaultIcon.classes()).toContain('items-center');
    expect(defaultToggle.classes()).toContain('h-9');
    expect(defaultToggle.classes()).toContain('items-center');
  });
});

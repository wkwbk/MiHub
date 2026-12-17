import { describe, expect, it } from 'vitest';
import { DOMWrapper, flushPromises, mount } from '@vue/test-utils';
import EditableSelect from '@/components/ui/EditableSelect.vue';

describe('EditableSelect', () => {
  const options = [
    'https://cachefly.cachefly.net/10mb.test',
    'https://speed.cloudflare.com/__down?bytes=25000000',
  ];

  it('toggles dropdown cleanly on repeated trigger clicks without closing and reopening, selects options, and commits custom URL', async () => {
    const wrapper = mount(EditableSelect, {
      attachTo: document.body,
      props: {
        modelValue: options[1],
        options,
        inputTestId: 'editable-input',
        triggerTestId: 'editable-trigger',
      },
    });

    try {
      const body = new DOMWrapper(document.body);
      const trigger = wrapper.get('[data-testid="editable-trigger"]');
      const input = wrapper.get('[data-testid="editable-input"]');

      expect(trigger.attributes('aria-expanded')).toBe('false');

      // Open dropdown on first click
      await trigger.trigger('click');
      await flushPromises();
      expect(trigger.attributes('aria-expanded')).toBe('true');
      expect(body.find(`[data-option-value="${options[0]}"]`).exists()).toBe(true);

      // Simulate pointerdown + click on trigger while open -> must close cleanly and stay closed
      const pointerDownEvt =
        typeof PointerEvent !== 'undefined'
          ? new PointerEvent('pointerdown', { bubbles: true })
          : new Event('pointerdown', { bubbles: true });
      trigger.element.dispatchEvent(pointerDownEvt);
      await flushPromises();
      await trigger.trigger('click');
      await flushPromises();
      expect(trigger.attributes('aria-expanded')).toBe('false');
      expect(body.find(`[data-option-value="${options[0]}"]`).exists()).toBe(false);

      // Re-open and select an option
      await trigger.trigger('click');
      await flushPromises();
      expect(trigger.attributes('aria-expanded')).toBe('true');
      await body.get(`[data-option-value="${options[0]}"]`).trigger('click');
      await flushPromises();
      expect(trigger.attributes('aria-expanded')).toBe('false');
      expect(wrapper.emitted('update:modelValue')?.at(-1)).toEqual([options[0]]);
      expect(wrapper.emitted('commit')?.at(-1)).toEqual([options[0]]);

      // Edit input manually with whitespace and commit with Enter
      await input.setValue('  https://example.com/speed.bin  ');
      await input.trigger('keydown.enter');
      await flushPromises();
      expect(wrapper.emitted('commit')?.at(-1)).toEqual(['https://example.com/speed.bin']);
    } finally {
      wrapper.unmount();
      document.body.innerHTML = '';
    }
  });
});

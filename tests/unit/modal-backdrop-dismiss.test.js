import { defineComponent, nextTick } from 'vue';
import { afterEach, describe, expect, it } from 'vitest';
import { mount } from '@vue/test-utils';
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@/components/ui/dialog/index.js';
import QRCodeOverlay from '@/components/public/QRCodeOverlay.vue';

const DialogHarness = defineComponent({
  components: { Dialog, DialogContent, DialogHeader, DialogTitle },
  props: {
    show: { type: Boolean, default: false },
  },
  emits: ['update:show'],
  template: `
    <Dialog :open="show" @update:open="$emit('update:show', $event)">
      <DialogContent :aria-describedby="undefined">
        <DialogHeader>
          <DialogTitle>Test Dialog</DialogTitle>
        </DialogHeader>
        <input data-testid="field" />
      </DialogContent>
    </Dialog>
  `,
});

let mountedWrappers = [];

const dispatchBubbled = async (element, type) => {
  element.dispatchEvent(new Event(type, { bubbles: true, cancelable: true }));
  await nextTick();
};

afterEach(() => {
  while (mountedWrappers.length > 0) {
    mountedWrappers.pop()?.unmount();
  }
  document.body.innerHTML = '';
});

describe('modal backdrop dismiss behavior', () => {
  it('keeps the generic dialog open when interacting inside and dismisses on overlay pointerdown', async () => {
    const wrapper = mount(DialogHarness, {
      props: { show: true },
      attachTo: document.body,
    });
    mountedWrappers.push(wrapper);

    await nextTick();
    await new Promise((resolve) => setTimeout(resolve, 10));
    const dialog = document.body.querySelector('[role="dialog"]');
    const overlay = document.body.querySelector('[data-slot="dialog-overlay"]');
    const input = document.body.querySelector('[data-testid="field"]');

    expect(document.body.contains(dialog)).toBe(true);
    expect(overlay.style.zIndex).toBe('var(--z-modal)');

    await dispatchBubbled(input, 'pointerdown');
    await dispatchBubbled(input, 'click');
    expect(wrapper.emitted('update:show')).toBeUndefined();

    overlay.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, cancelable: true, button: 0 }));
    await nextTick();
    expect(wrapper.emitted('update:show')).toEqual([[false]]);
  });

  it('keeps the QR overlay open when interacting inside and dismisses on overlay pointerdown', async () => {
    const wrapper = mount(QRCodeOverlay, {
      props: {
        isExpanded: true,
        profile: { id: 'profile-1', name: 'Demo' },
      },
      attachTo: document.body,
    });
    mountedWrappers.push(wrapper);

    await nextTick();
    await new Promise((resolve) => setTimeout(resolve, 10));
    const dialog = document.body.querySelector('[role="dialog"]');
    const overlay = document.body.querySelector('[data-slot="dialog-overlay"]');
    const canvas = dialog.querySelector('canvas');

    expect(document.body.contains(dialog)).toBe(true);
    expect(overlay.style.zIndex).toBe('var(--z-modal)');

    await dispatchBubbled(canvas, 'pointerdown');
    await dispatchBubbled(canvas, 'click');
    expect(wrapper.emitted('close')).toBeUndefined();

    overlay.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, cancelable: true, button: 0 }));
    await nextTick();
    expect(wrapper.emitted('close')).toHaveLength(1);
  });
});

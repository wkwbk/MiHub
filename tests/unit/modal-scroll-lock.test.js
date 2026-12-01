import { defineComponent, nextTick } from 'vue';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@/components/ui/dialog/index.js';
import QRCodeOverlay from '@/components/public/QRCodeOverlay.vue';

const DialogHarness = defineComponent({
  components: { Dialog, DialogContent, DialogHeader, DialogTitle },
  props: {
    show: { type: Boolean, default: false },
    title: { type: String, default: 'Test Dialog' },
  },
  template: `
    <Dialog :open="show">
      <DialogContent :aria-describedby="undefined">
        <DialogHeader>
          <DialogTitle>{{ title }}</DialogTitle>
        </DialogHeader>
        <div>Body</div>
      </DialogContent>
    </Dialog>
  `,
});

const mountedWrappers = [];

function trackWrapper(wrapper) {
  mountedWrappers.push(wrapper);
  return wrapper;
}

const flushAsync = async () => {
  await flushPromises();
  await nextTick();
  await new Promise((resolve) => setTimeout(resolve, 20));
};

beforeEach(() => {
  document.documentElement.style.overflow = '';
  document.documentElement.style.overscrollBehavior = '';
  document.body.style.overflow = '';
  document.body.style.overscrollBehavior = '';
  document.body.style.paddingRight = '';
  document.body.style.pointerEvents = '';
});

afterEach(() => {
  while (mountedWrappers.length > 0) {
    const wrapper = mountedWrappers.pop();
    wrapper.unmount();
  }
  document.body.innerHTML = '';
});

describe('modal scroll lock', () => {
  it('locks and restores body scroll when Modal opens and closes', async () => {
    document.body.style.overflow = 'auto';
    document.body.style.paddingRight = '4px';

    const wrapper = trackWrapper(
      mount(DialogHarness, {
        props: { show: false },
        attachTo: document.body,
      }),
    );

    expect(document.body.style.overflow).toBe('auto');

    await wrapper.setProps({ show: true });
    await flushAsync();

    expect(document.body.style.overflow).toBe('hidden');

    await wrapper.setProps({ show: false });
    await flushAsync();

    expect(document.body.style.overflow).toBe('auto');
    expect(document.body.style.paddingRight).toBe('4px');
  });

  it('keeps scroll locked for stacked modals until all modals close', async () => {
    const firstModal = trackWrapper(
      mount(DialogHarness, {
        props: { show: true },
        attachTo: document.body,
      }),
    );
    const secondModal = trackWrapper(
      mount(DialogHarness, {
        props: { show: true, title: 'Nested' },
        attachTo: document.body,
      }),
    );

    await flushAsync();
    expect(document.body.style.overflow).toBe('hidden');

    await secondModal.setProps({ show: false });
    await flushAsync();
    expect(document.body.style.overflow).toBe('hidden');

    await firstModal.setProps({ show: false });
    await flushAsync();
    expect(document.body.style.overflow).toBe('');
  });

  it('releases scroll lock when an open modal unmounts', async () => {
    const wrapper = trackWrapper(
      mount(DialogHarness, {
        props: { show: true },
        attachTo: document.body,
      }),
    );

    await flushAsync();
    expect(document.body.style.overflow).toBe('hidden');

    wrapper.unmount();
    await flushAsync();
    expect(document.body.style.overflow).toBe('');
  });

  it('locks and unlocks scroll for QRCodeOverlay', async () => {
    const wrapper = trackWrapper(
      mount(QRCodeOverlay, {
        props: {
          isExpanded: false,
          profile: { id: 'p1', name: 'Demo' },
        },
        attachTo: document.body,
      }),
    );

    expect(document.body.style.overflow).toBe('');

    await wrapper.setProps({ isExpanded: true });
    await flushAsync();
    expect(document.body.style.overflow).toBe('hidden');

    await wrapper.setProps({ isExpanded: false });
    await flushAsync();
    expect(document.body.style.overflow).toBe('');
  });
});

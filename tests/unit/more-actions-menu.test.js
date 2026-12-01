import { afterEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { nextTick } from 'vue';
import MoreActionsMenu from '@/components/shared/MoreActionsMenu.vue';

describe('MoreActionsMenu component', () => {
  let wrapper = null;

  afterEach(() => {
    if (wrapper) {
      wrapper.unmount();
      wrapper = null;
    }
    document.body.innerHTML = '';
    vi.restoreAllMocks();
  });

  it('teleports menu to body by default with popover z-index', async () => {
    wrapper = mount(MoreActionsMenu, {
      attachTo: document.body,
      slots: {
        menu: '<button type="button">Action 1</button>',
      },
    });

    const trigger = wrapper.find('button');
    expect(trigger.attributes('aria-haspopup')).toBe('menu');
    expect(trigger.attributes('aria-expanded')).toBe('false');

    await trigger.trigger('click');
    await flushPromises();
    await nextTick();

    const menu = document.body.querySelector('[role="menu"]');
    expect(menu).not.toBeNull();
    expect(wrapper.element.contains(menu)).toBe(false);
    expect(menu.style.zIndex).toBe('var(--z-modal-popover)');
    expect(trigger.attributes('aria-expanded')).toBe('true');
  });

  it('supports inline rendering when teleportToBody is false and closes via slot helper', async () => {
    wrapper = mount(MoreActionsMenu, {
      attachTo: document.body,
      props: {
        teleportToBody: false,
        menuWidthClass: 'w-48',
      },
      slots: {
        menu: `
          <template #menu="{ close }">
            <button data-testid="menu-action" type="button" @click="close()">Action 1</button>
          </template>
        `,
      },
    });

    const trigger = wrapper.find('button');
    await trigger.trigger('click');
    await flushPromises();
    await nextTick();

    const menu = wrapper.element.querySelector('[role="menu"]');
    expect(menu).not.toBeNull();
    expect(menu.classList.contains('w-48')).toBe(true);

    const action = wrapper.find('[data-testid="menu-action"]');
    await action.trigger('click');
    await flushPromises();
    await nextTick();

    expect(wrapper.element.querySelector('[role="menu"]')).toBeNull();
  });

  it('closes on Escape key when open', async () => {
    wrapper = mount(MoreActionsMenu, {
      attachTo: document.body,
      slots: {
        menu: '<button type="button">Action 1</button>',
      },
    });

    await wrapper.find('button').trigger('click');
    await flushPromises();
    await nextTick();

    expect(document.body.querySelector('[role="menu"]')).not.toBeNull();

    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    await flushPromises();
    await nextTick();

    expect(document.body.querySelector('[role="menu"]')).toBeNull();
  });
});

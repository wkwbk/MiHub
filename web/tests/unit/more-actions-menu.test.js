import { afterEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { nextTick } from 'vue';
import MoreActionsMenu from '@/components/shared/MoreActionsMenu.vue';
import { DropdownMenuItem } from '@/components/ui/dropdown-menu/index.js';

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

  it('teleports menu to body with popover z-index and applies menuWidthClass', async () => {
    wrapper = mount(MoreActionsMenu, {
      attachTo: document.body,
      props: {
        menuWidthClass: 'w-48',
      },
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
    expect(menu.classList.contains('w-48')).toBe(true);
    expect(menu.style.zIndex).toBe('var(--z-modal-popover)');
    expect(trigger.attributes('aria-expanded')).toBe('true');
  });

  it('closes when a DropdownMenuItem is selected', async () => {
    const onSelect = vi.fn();
    wrapper = mount(MoreActionsMenu, {
      attachTo: document.body,
      global: {
        components: { DropdownMenuItem },
      },
      slots: {
        menu: {
          template: '<DropdownMenuItem data-testid="menu-action" @select="onSelect">Action 1</DropdownMenuItem>',
          setup: () => ({ onSelect }),
        },
      },
    });

    await wrapper.find('button').trigger('click');
    await flushPromises();
    await nextTick();

    const action = document.body.querySelector('[data-testid="menu-action"]');
    expect(action).not.toBeNull();
    action.dispatchEvent(new MouseEvent('click', { bubbles: true }));
    await flushPromises();
    await nextTick();

    expect(onSelect).toHaveBeenCalledTimes(1);
    expect(document.body.querySelector('[role="menu"]')).toBeNull();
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

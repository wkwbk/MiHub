import { defineComponent, nextTick, ref } from 'vue';
import { afterEach, describe, expect, it } from 'vitest';
import { DOMWrapper, flushPromises, mount } from '@vue/test-utils';
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@/components/ui/dialog/index.js';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover/index.js';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import ConfirmDialog from '@/components/ui/ConfirmDialog.vue';
import { confirmAction } from '@/composables/useConfirm.js';
import { resetOverlayStack } from '@/components/ui/overlay-stack.js';

const mountWithCleanup = (component, options = {}) => {
  const wrapper = mount(component, {
    attachTo: document.body,
    ...options,
  });
  return wrapper;
};

const settle = async (ms = 10) => {
  await flushPromises();
  await nextTick();
  if (ms > 0) {
    await new Promise((resolve) => setTimeout(resolve, ms));
    await nextTick();
  }
};

const pointerDownOn = async (el) => {
  el.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, cancelable: true, button: 0 }));
  await nextTick();
};

const pressEscape = async (target = document) => {
  target.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }));
  await nextTick();
};

afterEach(() => {
  resetOverlayStack();
});

describe('nested modal & overlay stacking', () => {
  it('stacks sibling dialogs in opening order regardless of DOM order and closes only the top dialog', async () => {
    const Harness = defineComponent({
      components: { Dialog, DialogContent, DialogHeader, DialogTitle },
      setup() {
        const topOpen = ref(false);
        const bottomOpen = ref(false);
        return { topOpen, bottomOpen };
      },
      template: `
        <div>
          <Dialog v-model:open="topOpen">
            <DialogContent data-testid="top-dialog" :aria-describedby="undefined">
              <DialogHeader><DialogTitle>Top Dialog</DialogTitle></DialogHeader>
            </DialogContent>
          </Dialog>
          <Dialog v-model:open="bottomOpen">
            <DialogContent data-testid="bottom-dialog" :aria-describedby="undefined">
              <DialogHeader><DialogTitle>Bottom Dialog</DialogTitle></DialogHeader>
            </DialogContent>
          </Dialog>
        </div>
      `,
    });

    const wrapper = mountWithCleanup(Harness);
    wrapper.vm.bottomOpen = true;
    await settle();
    wrapper.vm.topOpen = true;
    await settle();

    const overlays = [...document.body.querySelectorAll('[data-slot="dialog-overlay"]')];
    const topContent = document.body.querySelector('[data-testid="top-dialog"]');
    const bottomContent = document.body.querySelector('[data-testid="bottom-dialog"]');

    expect(overlays).toHaveLength(2);
    expect(bottomContent.style.zIndex).toBe('var(--z-modal)');
    expect(topContent.style.zIndex).toBe('calc(var(--z-modal) + 10)');
    expect(overlays[0].style.zIndex).toBe('calc(var(--z-modal) + 10)');
    expect(overlays[1].style.zIndex).toBe('var(--z-modal)');

    // Clicking the top overlay dismisses only the top dialog.
    await pointerDownOn(overlays[0]);
    expect(wrapper.vm.topOpen).toBe(false);
    expect(wrapper.vm.bottomOpen).toBe(true);

    // Same-turn dismissal on the underlying dialog is guarded until after the turn settles.
    await pointerDownOn(overlays[1]);
    expect(wrapper.vm.bottomOpen).toBe(true);

    await settle();
    const remainingOverlay = document.body.querySelector('[data-slot="dialog-overlay"]');
    await pointerDownOn(remainingOverlay);
    expect(wrapper.vm.bottomOpen).toBe(false);
  });

  it('closes only the inner dialog on Escape or close button when nested inside an outer dialog', async () => {
    const Harness = defineComponent({
      components: { Dialog, DialogContent, DialogHeader, DialogTitle },
      setup() {
        const outerOpen = ref(false);
        const innerOpen = ref(false);
        return { outerOpen, innerOpen };
      },
      template: `
        <Dialog v-model:open="outerOpen">
          <DialogContent data-testid="outer-dialog" :aria-describedby="undefined">
            <DialogHeader><DialogTitle>Outer</DialogTitle></DialogHeader>
            <Dialog v-model:open="innerOpen">
              <DialogContent data-testid="inner-dialog" :aria-describedby="undefined">
                <DialogHeader><DialogTitle>Inner</DialogTitle></DialogHeader>
                <button data-testid="inner-close" @click="innerOpen = false">Close Inner</button>
              </DialogContent>
            </Dialog>
          </DialogContent>
        </Dialog>
      `,
    });

    const wrapper = mountWithCleanup(Harness);
    wrapper.vm.outerOpen = true;
    await settle();
    wrapper.vm.innerOpen = true;
    await settle();

    const outerContent = document.body.querySelector('[data-testid="outer-dialog"]');
    const innerContent = document.body.querySelector('[data-testid="inner-dialog"]');
    expect(outerContent.style.zIndex).toBe('var(--z-modal)');
    expect(innerContent.style.zIndex).toBe('calc(var(--z-modal) + 10)');

    await pressEscape();
    expect(wrapper.vm.innerOpen).toBe(false);
    expect(wrapper.vm.outerOpen).toBe(true);

    await settle();
    wrapper.vm.innerOpen = true;
    await settle();

    const innerClose = document.body.querySelector('[data-testid="inner-close"]');
    innerClose.click();
    await nextTick();
    expect(wrapper.vm.innerOpen).toBe(false);
    expect(wrapper.vm.outerOpen).toBe(true);

    await settle();
    await pressEscape();
    expect(wrapper.vm.outerOpen).toBe(false);
  });

  it('closes only Popover inside Dialog on backdrop pointerdown or Escape', async () => {
    const Harness = defineComponent({
      components: { Dialog, DialogContent, DialogHeader, DialogTitle, Popover, PopoverContent, PopoverTrigger },
      setup() {
        const dialogOpen = ref(false);
        const popoverOpen = ref(false);
        return { dialogOpen, popoverOpen };
      },
      template: `
        <Dialog v-model:open="dialogOpen">
          <DialogContent :aria-describedby="undefined">
            <DialogHeader><DialogTitle>With Popover</DialogTitle></DialogHeader>
            <Popover v-model:open="popoverOpen">
              <PopoverTrigger as-child>
                <button type="button">Open Popover</button>
              </PopoverTrigger>
              <PopoverContent data-testid="inner-popover">
                Popover Body
              </PopoverContent>
            </Popover>
          </DialogContent>
        </Dialog>
      `,
    });

    const wrapper = mountWithCleanup(Harness);
    wrapper.vm.dialogOpen = true;
    await settle();
    wrapper.vm.popoverOpen = true;
    await settle();

    expect(document.body.querySelector('[data-testid="inner-popover"]')).not.toBeNull();
    const overlay = document.body.querySelector('[data-slot="dialog-overlay"]');

    // Clicking the dialog backdrop while Popover is open closes ONLY the Popover.
    await pointerDownOn(overlay);
    expect(wrapper.vm.popoverOpen).toBe(false);
    expect(wrapper.vm.dialogOpen).toBe(true);

    // Next click after settling closes the Dialog.
    await settle();
    await pointerDownOn(overlay);
    expect(wrapper.vm.dialogOpen).toBe(false);

    // Same for Escape key.
    await settle();
    wrapper.vm.dialogOpen = true;
    await settle();
    wrapper.vm.popoverOpen = true;
    await settle();

    await pressEscape();
    expect(wrapper.vm.popoverOpen).toBe(false);
    expect(wrapper.vm.dialogOpen).toBe(true);
  });

  it('closes only DropdownMenu or Select inside Dialog without dismissing the Dialog', async () => {
    const Harness = defineComponent({
      components: {
        Dialog,
        DialogContent,
        DialogHeader,
        DialogTitle,
        DropdownMenu,
        DropdownMenuContent,
        DropdownMenuItem,
        DropdownMenuTrigger,
        Select,
        SelectContent,
        SelectItem,
        SelectTrigger,
        SelectValue,
      },
      setup() {
        const dialogOpen = ref(false);
        const menuOpen = ref(false);
        const selectOpen = ref(false);
        const selected = ref('a');
        return { dialogOpen, menuOpen, selectOpen, selected };
      },
      template: `
        <Dialog v-model:open="dialogOpen">
          <DialogContent :aria-describedby="undefined">
            <DialogHeader><DialogTitle>With Menu & Select</DialogTitle></DialogHeader>
            <DropdownMenu v-model:open="menuOpen">
              <DropdownMenuTrigger as-child>
                <button type="button">Menu</button>
              </DropdownMenuTrigger>
              <DropdownMenuContent>
                <DropdownMenuItem>Action</DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
            <Select v-model="selected" v-model:open="selectOpen">
              <SelectTrigger><SelectValue /></SelectTrigger>
              <SelectContent>
                <SelectItem value="a">Alpha</SelectItem>
              </SelectContent>
            </Select>
          </DialogContent>
        </Dialog>
      `,
    });

    const wrapper = mountWithCleanup(Harness);
    wrapper.vm.dialogOpen = true;
    await settle();

    wrapper.vm.menuOpen = true;
    await settle();
    const overlay = document.body.querySelector('[data-slot="dialog-overlay"]');
    await pointerDownOn(overlay);
    expect(wrapper.vm.menuOpen).toBe(false);
    expect(wrapper.vm.dialogOpen).toBe(true);

    await settle();
    wrapper.vm.selectOpen = true;
    await settle();
    await pressEscape();
    expect(wrapper.vm.selectOpen).toBe(false);
    expect(wrapper.vm.dialogOpen).toBe(true);
  });

  it('keeps underlying Dialog open when ConfirmDialog opens above it and dismisses via Escape or Cancel', async () => {
    const Harness = defineComponent({
      components: { ConfirmDialog, Dialog, DialogContent, DialogHeader, DialogTitle },
      setup() {
        const dialogOpen = ref(false);
        return { dialogOpen };
      },
      template: `
        <div>
          <Dialog v-model:open="dialogOpen">
            <DialogContent :aria-describedby="undefined">
              <DialogHeader><DialogTitle>Underlying</DialogTitle></DialogHeader>
            </DialogContent>
          </Dialog>
          <ConfirmDialog />
        </div>
      `,
    });

    const wrapper = mountWithCleanup(Harness);
    wrapper.vm.dialogOpen = true;
    await settle();

    const confirmPromise = confirmAction({ message: 'Delete item?', variant: 'danger' });
    await settle();

    const body = new DOMWrapper(document.body);
    expect(body.find('[role="dialog"]').exists()).toBe(true);
    expect(body.find('[role="alertdialog"]').exists()).toBe(true);

    // Pointerdown outside alertdialog closes neither confirm dialog nor underlying dialog.
    const alertOverlay = document.body.querySelector('[data-slot="alert-dialog-overlay"]');
    await pointerDownOn(alertOverlay);
    expect(wrapper.vm.dialogOpen).toBe(true);
    expect(body.find('[role="alertdialog"]').exists()).toBe(true);

    // Escape dismisses only ConfirmDialog and resolves false.
    await pressEscape();
    expect(await confirmPromise).toBe(false);
    expect(wrapper.vm.dialogOpen).toBe(true);
  });

  it('auto-dismisses an open page-level Popover when a Dialog opens (including touch click ordering) and resolves stack-ordered popover z-index', async () => {
    const Harness = defineComponent({
      components: { Dialog, DialogContent, DialogHeader, DialogTitle, Popover, PopoverContent, PopoverTrigger },
      setup() {
        const popoverOpen = ref(false);
        const dialogOpen = ref(false);
        const innerPopoverOpen = ref(false);
        return { popoverOpen, dialogOpen, innerPopoverOpen };
      },
      template: `
        <div>
          <Popover v-model:open="popoverOpen">
            <PopoverTrigger as-child>
              <button data-testid="page-popover-trigger" type="button">Theme</button>
            </PopoverTrigger>
            <PopoverContent data-testid="page-popover">Page Popover</PopoverContent>
          </Popover>
          <button data-testid="open-dialog-btn" type="button" @click="dialogOpen = true">Open Dialog</button>
          <Dialog v-model:open="dialogOpen">
            <DialogContent data-testid="stack-dialog" :aria-describedby="undefined">
              <DialogHeader><DialogTitle>Dialog</DialogTitle></DialogHeader>
              <Popover v-model:open="innerPopoverOpen">
                <PopoverTrigger as-child>
                  <button data-testid="dialog-popover-trigger" type="button">Inner</button>
                </PopoverTrigger>
                <PopoverContent data-testid="dialog-popover">Inner Popover</PopoverContent>
              </Popover>
            </DialogContent>
          </Dialog>
        </div>
      `,
    });

    const wrapper = mountWithCleanup(Harness);
    wrapper.vm.popoverOpen = true;
    await settle();

    const pagePopover = document.body.querySelector('[data-testid="page-popover"]');
    expect(pagePopover).not.toBeNull();
    expect(pagePopover.style.zIndex).toBe('var(--z-popover)');

    // Simulate touch tap where the button click opens the Dialog synchronously while Popover is open.
    const openBtn = wrapper.get('[data-testid="open-dialog-btn"]').element;
    openBtn.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, pointerType: 'touch' }));
    openBtn.click();
    await settle();

    expect(wrapper.vm.dialogOpen).toBe(true);
    expect(wrapper.vm.popoverOpen).toBe(false);
    expect(document.body.querySelector('[data-testid="page-popover"]')).toBeNull();
    expect(document.body.querySelector('[data-testid="stack-dialog"]')).not.toBeNull();

    // A Popover opened inside the Dialog resolves above the Dialog.
    wrapper.vm.innerPopoverOpen = true;
    await settle();
    const innerPopover = document.body.querySelector('[data-testid="dialog-popover"]');
    expect(innerPopover).not.toBeNull();
    expect(innerPopover.style.zIndex).toBe('var(--z-modal-popover)');
  });

  it('auto-dismisses an open page-level Popover when ConfirmDialog opens and assigns modal z-index to Select/DropdownMenu inside Dialog', async () => {
    const Harness = defineComponent({
      components: {
        ConfirmDialog,
        Dialog,
        DialogContent,
        DialogHeader,
        DialogTitle,
        Popover,
        PopoverContent,
        PopoverTrigger,
        DropdownMenu,
        DropdownMenuContent,
        DropdownMenuItem,
        DropdownMenuTrigger,
        Select,
        SelectContent,
        SelectItem,
        SelectTrigger,
        SelectValue,
      },
      setup() {
        const popoverOpen = ref(false);
        const dialogOpen = ref(false);
        const menuOpen = ref(false);
        const selectOpen = ref(false);
        const selected = ref('a');
        return { popoverOpen, dialogOpen, menuOpen, selectOpen, selected };
      },
      template: `
        <div>
          <Popover v-model:open="popoverOpen">
            <PopoverTrigger as-child>
              <button type="button">Theme</button>
            </PopoverTrigger>
            <PopoverContent data-testid="confirm-page-popover">Theme</PopoverContent>
          </Popover>
          <Dialog v-model:open="dialogOpen">
            <DialogContent :aria-describedby="undefined">
              <DialogHeader><DialogTitle>Outer</DialogTitle></DialogHeader>
              <DropdownMenu v-model:open="menuOpen">
                <DropdownMenuTrigger as-child>
                  <button type="button">Menu</button>
                </DropdownMenuTrigger>
                <DropdownMenuContent data-testid="dialog-menu">
                  <DropdownMenuItem>Action</DropdownMenuItem>
                </DropdownMenuContent>
              </DropdownMenu>
              <Select v-model="selected" v-model:open="selectOpen">
                <SelectTrigger><SelectValue /></SelectTrigger>
                <SelectContent data-testid="dialog-select">
                  <SelectItem value="a">Alpha</SelectItem>
                </SelectContent>
              </Select>
            </DialogContent>
          </Dialog>
          <ConfirmDialog />
        </div>
      `,
    });

    const wrapper = mountWithCleanup(Harness);
    wrapper.vm.popoverOpen = true;
    await settle();
    expect(document.body.querySelector('[data-testid="confirm-page-popover"]')).not.toBeNull();

    const confirmPromise = confirmAction({ message: 'Proceed?' });
    await settle();
    expect(wrapper.vm.popoverOpen).toBe(false);
    expect(document.body.querySelector('[data-testid="confirm-page-popover"]')).toBeNull();
    expect(document.body.querySelector('[role="alertdialog"]')).not.toBeNull();

    await pressEscape();
    expect(await confirmPromise).toBe(false);
    await settle();

    wrapper.vm.dialogOpen = true;
    await settle();
    wrapper.vm.menuOpen = true;
    await settle();
    expect(document.body.querySelector('[data-testid="dialog-menu"]').style.zIndex).toBe('var(--z-modal-popover)');

    await pressEscape();
    await settle();
    wrapper.vm.selectOpen = true;
    await settle();
    expect(document.body.querySelector('[data-testid="dialog-select"]').style.zIndex).toBe('var(--z-modal-popover)');
  });
});

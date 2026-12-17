import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { nextTick } from 'vue';
import { createPinia, setActivePinia } from 'pinia';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { toast } from 'vue-sonner';
import Toast from '@/components/ui/Toast.vue';
import { useToastStore } from '@/stores/useToastStore.js';

const readZIndexToken = (css, token) => {
  const match = css.match(new RegExp(`${token}\\s*:\\s*(\\d+)\\s*;`));
  return match ? Number(match[1]) : NaN;
};

describe('Toast layering and vue-sonner integration', () => {
  beforeEach(() => {
    setActivePinia(createPinia());
  });

  afterEach(() => {
    toast.dismiss();
    document.documentElement.classList.remove('desktop-app');
    document.body.innerHTML = '';
  });

  it('defines --z-toast above modal, modal-popover, and confirm z-index tokens', () => {
    const css = readFileSync(resolve(process.cwd(), 'src/assets/main.css'), 'utf8');
    const zToast = readZIndexToken(css, '--z-toast');
    const zModal = readZIndexToken(css, '--z-modal');
    const zModalPopover = readZIndexToken(css, '--z-modal-popover');
    const zConfirm = readZIndexToken(css, '--z-confirm');

    expect(zToast).toBeGreaterThan(zModal);
    expect(zToast).toBeGreaterThan(zModalPopover);
    expect(zToast).toBeGreaterThan(zConfirm);
  });

  it('styles vue-sonner toaster with MiHub radius, surface tokens, z-index, and desktop no-drag', () => {
    const css = readFileSync(resolve(process.cwd(), 'src/assets/main.css'), 'utf8');
    expect(css).toMatch(/--toast-offset-bottom:\s*calc\(var\(--mobile-bottom-nav-height\)\s*\+\s*0\.75rem\);/);
    expect(css).toMatch(/\.mihub-toaster-with-bottom-nav\[data-y-position='bottom'\]/);
    expect(css).toMatch(/\[data-sonner-toaster\]\.mihub-toaster[\s\S]*?z-index:\s*var\(--z-toast\);/);
    expect(css).toMatch(/\[data-sonner-toaster\]\.mihub-toaster[\s\S]*?--normal-bg:\s*var\(--surface-popover\);/);
    expect(css).toMatch(/\[data-sonner-toaster\]\.mihub-toaster[\s\S]*?--border-radius:\s*var\(--radius\);/);
    expect(css).toMatch(/html\.desktop-app \[data-sonner-toast\][\s\S]*?--app-region:\s*no-drag;/);
  });

  it('teleports Sonner toaster to document.body and renders toasts from useToastStore', async () => {
    const host = document.createElement('div');
    document.body.appendChild(host);

    const wrapper = mount(Toast, {
      attachTo: host,
    });

    const toaster = document.body.querySelector('[data-sonner-toaster]');
    expect(toaster).not.toBeNull();
    expect(host.contains(toaster)).toBe(false);
    expect(toaster.style.zIndex).toBe('var(--z-toast)');

    const toastStore = useToastStore();
    const id = toastStore.showToast('Saved', 'success');
    await flushPromises();
    await nextTick();

    expect(toastStore.toasts).toHaveLength(1);
    const renderedToast = document.body.querySelector('[data-sonner-toast]');
    expect(renderedToast).not.toBeNull();
    expect(renderedToast.textContent).toContain('Saved');
    expect(renderedToast.classList.contains('mihub-toast')).toBe(true);
    expect(renderedToast.classList.contains('toast-surface')).toBe(true);

    toastStore.removeToast(id);
    expect(toastStore.toasts).toHaveLength(0);
    await flushPromises();

    wrapper.unmount();
  });

  it('uses bottom-right uniformly on Web and desktop app, and applies mobile bottom-nav class when enabled', async () => {
    const host = document.createElement('div');
    document.body.appendChild(host);

    const webWrapper = mount(Toast, {
      attachTo: host,
    });
    await nextTick();

    const webToaster = document.body.querySelector('[data-sonner-toaster]');
    expect(webToaster.getAttribute('data-y-position')).toBe('bottom');
    expect(webToaster.getAttribute('data-x-position')).toBe('right');
    expect(webToaster.style.getPropertyValue('--offset-bottom')).toBe('16px');
    expect(webToaster.classList.contains('mihub-toaster-with-bottom-nav')).toBe(false);

    await webWrapper.setProps({ hasBottomNav: true });
    await nextTick();
    expect(webToaster.getAttribute('data-y-position')).toBe('bottom');
    expect(webToaster.getAttribute('data-x-position')).toBe('right');
    expect(webToaster.classList.contains('mihub-toaster-with-bottom-nav')).toBe(true);
    webWrapper.unmount();

    document.documentElement.classList.add('desktop-app');
    const desktopWrapper = mount(Toast, {
      attachTo: host,
    });
    await nextTick();

    const desktopToaster = document.body.querySelector('[data-sonner-toaster]');
    expect(desktopToaster.getAttribute('data-y-position')).toBe('bottom');
    expect(desktopToaster.getAttribute('data-x-position')).toBe('right');
    expect(desktopToaster.style.getPropertyValue('--offset-bottom')).toBe('16px');
    desktopWrapper.unmount();
  });

  it('supports multiple toasts and clearAll via useToastStore', async () => {
    const host = document.createElement('div');
    document.body.appendChild(host);

    const wrapper = mount(Toast, {
      attachTo: host,
    });

    const toastStore = useToastStore();
    toastStore.showToast('T1', 'info');
    toastStore.showToast('T2', 'success');
    toastStore.showToast('T3', 'warning');
    toastStore.showToast('T4', 'error');
    await flushPromises();
    await nextTick();

    expect(toastStore.toasts).toHaveLength(4);
    expect(document.body.querySelectorAll('[data-sonner-toast]')).toHaveLength(4);

    toastStore.clearAll();
    expect(toastStore.toasts).toHaveLength(0);
    await flushPromises();

    wrapper.unmount();
  });
});

import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { nextTick } from 'vue';
import { createPinia, setActivePinia } from 'pinia';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { mount } from '@vue/test-utils';
import Toast from '@/components/ui/Toast.vue';
import { useToastStore } from '@/stores/useToastStore.js';

const readZIndexToken = (css, token) => {
  const match = css.match(new RegExp(`${token}\\s*:\\s*(\\d+)\\s*;`));
  return match ? Number(match[1]) : NaN;
};

describe('Toast layering above modals', () => {
  beforeEach(() => {
    setActivePinia(createPinia());
  });

  afterEach(() => {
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

  it('teleports toast container to document.body with var(--z-toast)', async () => {
    const host = document.createElement('div');
    document.body.appendChild(host);

    const wrapper = mount(Toast, {
      attachTo: host,
    });

    const toastStore = useToastStore();
    toastStore.showToast('Saved', 'success');
    await nextTick();

    const toastItem = document.body.querySelector('[role="status"]');
    expect(toastItem).not.toBeNull();
    expect(host.contains(toastItem)).toBe(false);

    const container = toastItem.closest('.fixed');
    expect(container).not.toBeNull();
    expect(container.parentElement).toBe(document.body);
    expect(container.style.zIndex).toBe('var(--z-toast)');

    wrapper.unmount();
  });

  it('renders toast stack without shadow clipping and uses toast-surface', async () => {
    const host = document.createElement('div');
    document.body.appendChild(host);

    const wrapper = mount(Toast, {
      attachTo: host,
    });

    const toastStore = useToastStore();
    toastStore.showToast('Saved', 'success');
    await nextTick();

    const toastItem = document.body.querySelector('[role="status"]');
    expect(toastItem).not.toBeNull();
    expect(toastItem.classList.contains('toast-surface')).toBe(true);
    expect(toastItem.classList.contains('popover-surface')).toBe(false);

    const container = toastItem.closest('.fixed');
    expect(container).not.toBeNull();
    expect(container.classList.contains('overflow-visible')).toBe(true);
    expect(container.classList.contains('overflow-hidden')).toBe(false);
    expect(container.classList.contains('pr-1')).toBe(false);

    wrapper.unmount();
  });

  it('defines unified --toast-offset-top for web and desktop-app titlebar', () => {
    const css = readFileSync(resolve(process.cwd(), 'src/assets/main.css'), 'utf8');
    expect(css).toMatch(/--toast-offset-top:\s*calc\(var\(--chrome-nav-height,\s*3\.5rem\)/);
    expect(css).toMatch(/html\.desktop-app\s*\{[\s\S]*?--toast-offset-top:\s*calc\(max\(3rem,\s*var\(--mygo-titlebar-height,\s*3rem\)\)/);
  });

  it('positions toast container with var(--toast-offset-top) instead of top-20/md:top-4', async () => {
    const host = document.createElement('div');
    document.body.appendChild(host);

    const wrapper = mount(Toast, {
      attachTo: host,
    });

    const toastStore = useToastStore();
    toastStore.showToast('Saved', 'success');
    await nextTick();

    const toastItem = document.body.querySelector('[role="status"]');
    const container = toastItem.closest('.fixed');
    expect(container).not.toBeNull();
    expect(container.style.top).toBe('var(--toast-offset-top)');
    expect(container.classList.contains('md:top-4')).toBe(false);
    expect(container.classList.contains('top-20')).toBe(false);

    wrapper.unmount();
  });
});

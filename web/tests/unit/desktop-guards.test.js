import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  installDesktopAppGuards,
  isDesktopApp,
  scrollPrimaryContainerToTop,
  scrollPrimaryContainerToTopIfScrolled,
} from '@/utils/desktop.js';
import { closeContextMenu, openContextMenu, useContextMenuState } from '@/composables/useContextMenu.js';

describe('desktop shell guards', () => {
  afterEach(() => {
    delete window.__MIHUB_DESKTOP__;
    delete window.mygo;
    document.documentElement.classList.remove('desktop-app');
    closeContextMenu();
  });

  it('detects desktop environment only when desktop markers are present', () => {
    expect(isDesktopApp()).toBe(false);

    window.__MIHUB_DESKTOP__ = true;
    expect(isDesktopApp()).toBe(true);
  });

  it('blocks browser reload/print/zoom shortcuts and routes desktop navigation shortcuts', () => {
    window.__MIHUB_DESKTOP__ = true;
    const push = vi.fn().mockResolvedValue(undefined);
    const cleanup = installDesktopAppGuards({ push });

    try {
      expect(document.documentElement.classList.contains('desktop-app')).toBe(true);

      const reloadEvent = new KeyboardEvent('keydown', { key: 'r', ctrlKey: true, cancelable: true });
      window.dispatchEvent(reloadEvent);
      expect(reloadEvent.defaultPrevented).toBe(true);

      const printEvent = new KeyboardEvent('keydown', { key: 'p', ctrlKey: true, cancelable: true });
      window.dispatchEvent(printEvent);
      expect(printEvent.defaultPrevented).toBe(true);

      const settingsEvent = new KeyboardEvent('keydown', { key: ',', ctrlKey: true, cancelable: true });
      window.dispatchEvent(settingsEvent);
      expect(settingsEvent.defaultPrevented).toBe(true);
      expect(push).toHaveBeenCalledWith('/panel/settings');

      const tabEvent = new KeyboardEvent('keydown', { key: '2', ctrlKey: true, cancelable: true });
      window.dispatchEvent(tabEvent);
      expect(tabEvent.defaultPrevented).toBe(true);
      expect(push).toHaveBeenCalledWith('/panel/subscriptions');

      const scrollSpy = vi.spyOn(window, 'scrollTo').mockImplementation(() => {});
      const topEvent = new KeyboardEvent('keydown', { key: 'ArrowUp', ctrlKey: true, cancelable: true });
      window.dispatchEvent(topEvent);
      expect(topEvent.defaultPrevented).toBe(true);
      expect(scrollSpy).toHaveBeenCalledWith({ top: 0, behavior: 'smooth' });
      scrollSpy.mockRestore();
    } finally {
      cleanup();
    }
  });

  it('prefers the desktop scroll container when scrolling to top', () => {
    const container = document.createElement('div');
    container.setAttribute('data-desktop-scroll-container', 'true');
    const containerScrollTo = vi.fn();
    container.scrollTo = containerScrollTo;
    document.body.appendChild(container);

    try {
      scrollPrimaryContainerToTop('auto');
      expect(containerScrollTo).toHaveBeenCalledWith({ top: 0, behavior: 'auto' });
    } finally {
      container.remove();
    }
  });

  it('smooth-scrolls primary container when scrolled past threshold and respects reduced motion', () => {
    const windowScrollSpy = vi.spyOn(window, 'scrollTo').mockImplementation(() => {});
    const originalScrollY = window.scrollY;
    Object.defineProperty(window, 'scrollY', { value: 260, configurable: true });

    try {
      scrollPrimaryContainerToTopIfScrolled();
      expect(windowScrollSpy).toHaveBeenCalledWith({ top: 0, behavior: 'smooth' });

      windowScrollSpy.mockClear();
      const matchMediaSpy = vi.spyOn(window, 'matchMedia').mockImplementation(() => ({ matches: true }));
      scrollPrimaryContainerToTopIfScrolled();
      expect(windowScrollSpy).toHaveBeenCalledWith({ top: 0, behavior: 'auto' });
      matchMediaSpy.mockRestore();

      const container = document.createElement('div');
      container.setAttribute('data-desktop-scroll-container', 'true');
      container.scrollTop = 300;
      const containerScrollTo = vi.fn();
      container.scrollTo = containerScrollTo;
      document.body.appendChild(container);
      windowScrollSpy.mockClear();

      try {
        scrollPrimaryContainerToTopIfScrolled();
        expect(containerScrollTo).toHaveBeenCalledWith({ top: 0, behavior: 'smooth' });
        expect(windowScrollSpy).not.toHaveBeenCalled();
      } finally {
        container.remove();
      }
    } finally {
      Object.defineProperty(window, 'scrollY', { value: originalScrollY, configurable: true });
      windowScrollSpy.mockRestore();
    }
  });

  it('opens and closes the shared context menu state', () => {
    const state = useContextMenuState();
    const action = vi.fn();
    const event = new MouseEvent('contextmenu', { clientX: 120, clientY: 240, cancelable: true });

    openContextMenu(event, [{ label: 'Edit', action }]);
    expect(event.defaultPrevented).toBe(true);
    expect(state.open).toBe(true);
    expect(state.x).toBe(120);
    expect(state.y).toBe(240);
    expect(state.items).toHaveLength(1);

    closeContextMenu();
    expect(state.open).toBe(false);
    expect(state.items).toHaveLength(0);
  });
});

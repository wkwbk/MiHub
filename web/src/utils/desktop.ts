import type { Router } from 'vue-router';
import { getMainNavItems } from '@/constants/navigation.js';
import { buildPanelPath } from '@/utils/panel-path.js';

declare global {
  interface Window {
    __MIHUB_DESKTOP__?: boolean;
    mygo?: unknown;
  }
}

export function isDesktopApp(): boolean {
  if (typeof window === 'undefined') return false;
  return (
    window.__MIHUB_DESKTOP__ === true ||
    typeof window.mygo !== 'undefined' ||
    (typeof document !== 'undefined' && document.documentElement?.classList.contains('desktop-app'))
  );
}

function isEditableTarget(target: EventTarget | null): boolean {
  if (!(target instanceof Element)) return false;
  if (target.closest('input, textarea, select, [contenteditable="true"], [contenteditable=""]')) {
    return true;
  }
  return (target as HTMLElement).isContentEditable === true;
}

function resolveScrollBehavior(behavior: ScrollBehavior): ScrollBehavior {
  if (
    behavior === 'smooth' &&
    typeof window !== 'undefined' &&
    typeof window.matchMedia === 'function' &&
    window.matchMedia('(prefers-reduced-motion: reduce)').matches
  ) {
    return 'auto';
  }
  return behavior;
}

export function scrollPrimaryContainerToTop(behavior: ScrollBehavior = 'smooth'): void {
  const resolvedBehavior = resolveScrollBehavior(behavior);
  if (typeof document !== 'undefined') {
    const container = document.querySelector<HTMLElement>('[data-desktop-scroll-container]');
    if (container && typeof container.scrollTo === 'function') {
      container.scrollTo({ top: 0, behavior: resolvedBehavior });
      return;
    }
  }
  if (typeof window !== 'undefined' && typeof window.scrollTo === 'function') {
    window.scrollTo({ top: 0, behavior: resolvedBehavior });
  }
}

export function scrollPrimaryContainerToTopIfScrolled(threshold = 120, behavior: ScrollBehavior = 'smooth'): void {
  const desktopContainer =
    typeof document !== 'undefined' ? document.querySelector<HTMLElement>('[data-desktop-scroll-container]') : null;
  if (desktopContainer) {
    if (desktopContainer.scrollTop > threshold) {
      scrollPrimaryContainerToTop(behavior);
    }
    return;
  }
  if (typeof window !== 'undefined' && window.scrollY > threshold) {
    scrollPrimaryContainerToTop(behavior);
  }
}

export function handleHorizontalWheelScroll(e: WheelEvent): void {
  const el = e.currentTarget as HTMLElement | null;
  if (el && el.scrollWidth > el.clientWidth && e.deltaY !== 0) {
    e.preventDefault();
    el.scrollLeft += e.deltaY;
  }
}

/**
 * Installs native-like interaction guards when running inside the MyGo desktop shell:
 * - Blocks browser-centric shortcuts (F5/Ctrl+R reload, Ctrl+P print, Ctrl+S save, zoom, Alt+Arrow history)
 * - Adds desktop navigation shortcuts (Ctrl/Cmd+, for settings, Ctrl/Cmd+1..6 for primary tabs)
 */
export function installDesktopAppGuards(router: Router): () => void {
  if (!isDesktopApp() || typeof window === 'undefined') {
    return () => {};
  }

  if (typeof document !== 'undefined' && document.documentElement) {
    document.documentElement.classList.add('desktop-app');
  }

  const handleKeyDown = (event: KeyboardEvent): void => {
    const primaryMod = event.ctrlKey || event.metaKey;
    const key = event.key.toLowerCase();

    // Block browser refresh / print / save / zoom shortcuts that break the native app feel.
    if (event.key === 'F5' || (primaryMod && (key === 'r' || key === 'p' || key === 's'))) {
      event.preventDefault();
      return;
    }

    if (primaryMod && (key === '=' || key === '+' || key === '-' || key === '0')) {
      event.preventDefault();
      return;
    }

    if (event.altKey && (event.key === 'ArrowLeft' || event.key === 'ArrowRight')) {
      event.preventDefault();
      return;
    }

    if (!primaryMod || event.altKey || event.shiftKey || isEditableTarget(event.target)) {
      return;
    }

    // Desktop app shortcuts: Ctrl/Cmd + , opens Settings; Ctrl/Cmd + ArrowUp scrolls to top; Ctrl/Cmd + 1..6 switches top-level tabs.
    if (event.key === ',') {
      event.preventDefault();
      void router.push(buildPanelPath('/settings'));
      return;
    }

    if (event.key === 'ArrowUp') {
      event.preventDefault();
      scrollPrimaryContainerToTop('smooth');
      return;
    }

    if (event.key >= '1' && event.key <= '9') {
      const idx = Number(event.key) - 1;
      const item = getMainNavItems()[idx];
      if (item) {
        event.preventDefault();
        void router.push(item.path);
      }
    }
  };

  const handleWheel = (event: WheelEvent): void => {
    if (event.ctrlKey || event.metaKey) {
      event.preventDefault();
    }
  };

  window.addEventListener('keydown', handleKeyDown, true);
  window.addEventListener('wheel', handleWheel, { passive: false });

  return () => {
    window.removeEventListener('keydown', handleKeyDown, true);
    window.removeEventListener('wheel', handleWheel);
  };
}

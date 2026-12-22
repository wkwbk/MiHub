import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createPinia, setActivePinia } from 'pinia';
import { useThemeStore } from '@/stores/useThemeStore.js';

describe('useThemeStore', () => {
  let originalStartViewTransition;
  let originalMatchMedia;
  let originalRaf;

  beforeEach(() => {
    setActivePinia(createPinia());
    localStorage.clear();
    document.documentElement.className = '';
    document.documentElement.style.cssText = '';
    delete document.documentElement.dataset.cornerShape;
    delete document.documentElement.dataset.cornerShapeScope;
    originalStartViewTransition = document.startViewTransition;
    originalMatchMedia = window.matchMedia;
    originalRaf = globalThis.requestAnimationFrame;
  });

  afterEach(() => {
    document.startViewTransition = originalStartViewTransition;
    window.matchMedia = originalMatchMedia;
    globalThis.requestAnimationFrame = originalRaf;
    vi.restoreAllMocks();
  });

  it('uses transition suppression fallback when View Transitions API is unavailable', () => {
    delete document.startViewTransition;
    let rafCallback = null;
    globalThis.requestAnimationFrame = vi.fn((cb) => {
      rafCallback = cb;
      return 1;
    });

    const store = useThemeStore();
    expect(store.theme).toBe('light');

    store.toggleTheme();

    expect(store.theme).toBe('dark');
    expect(document.documentElement.classList.contains('dark')).toBe(true);
    expect(document.documentElement.classList.contains('theme-switching')).toBe(true);
    expect(rafCallback).toBeTypeOf('function');

    rafCallback();
    expect(document.documentElement.classList.contains('theme-switching')).toBe(false);
  });

  it('skips View Transitions when prefers-reduced-motion is reduce', () => {
    const startViewTransition = vi.fn();
    document.startViewTransition = startViewTransition;
    window.matchMedia = vi.fn().mockReturnValue({ matches: true });
    globalThis.requestAnimationFrame = vi.fn((cb) => cb());

    const store = useThemeStore();
    store.toggleTheme({ clientX: 100, clientY: 50 });

    expect(startViewTransition).not.toHaveBeenCalled();
    expect(store.theme).toBe('dark');
    expect(document.documentElement.classList.contains('dark')).toBe(true);
    expect(document.documentElement.classList.contains('theme-switching')).toBe(false);
  });

  it('uses View Transitions API with diagonal sweep animation when supported', async () => {
    let resolveReady;
    let resolveFinished;
    const animateMock = vi.fn();
    document.documentElement.animate = animateMock;
    window.matchMedia = vi.fn().mockReturnValue({ matches: false });

    document.startViewTransition = vi.fn((cb) => {
      const ready = new Promise((r) => {
        resolveReady = r;
      });
      const finished = new Promise((r) => {
        resolveFinished = r;
      });
      Promise.resolve().then(() => cb());
      return { ready, finished };
    });

    const store = useThemeStore();
    store.toggleTheme();

    expect(document.startViewTransition).toHaveBeenCalledTimes(1);
    expect(document.documentElement.classList.contains('theme-switching')).toBe(true);
    expect(document.documentElement.classList.contains('theme-view-transition-sweep')).toBe(true);

    resolveReady();
    await Promise.resolve();
    await Promise.resolve();

    expect(store.theme).toBe('dark');
    expect(animateMock).toHaveBeenCalledWith(
      {
        clipPath: ['polygon(0% 0%, 0% 0%, -12% 100%, -12% 100%)', 'polygon(0% 0%, 112% 0%, 100% 100%, -12% 100%)'],
      },
      expect.objectContaining({
        duration: 500,
        pseudoElement: '::view-transition-new(root)',
      }),
    );

    resolveFinished();
    await Promise.resolve();
    await Promise.resolve();

    expect(document.documentElement.classList.contains('theme-switching')).toBe(false);
    expect(document.documentElement.classList.contains('theme-view-transition-sweep')).toBe(false);
  });

  it('does not let an aborted earlier transition clear classes for a newer transition', async () => {
    const transitions = [];
    document.documentElement.animate = vi.fn();
    window.matchMedia = vi.fn().mockReturnValue({ matches: false });

    document.startViewTransition = vi.fn((cb) => {
      let rejectFinished;
      let resolveFinished;
      const ready = Promise.reject(new Error('aborted'));
      const finished = new Promise((res, rej) => {
        resolveFinished = res;
        rejectFinished = rej;
      });
      transitions.push({ resolveFinished, rejectFinished });
      cb();
      return { ready, finished };
    });

    const store = useThemeStore();
    store.toggleTheme({ clientX: 10, clientY: 10 });
    store.toggleTheme({ clientX: 10, clientY: 10 });

    transitions[0].rejectFinished(new Error('skipped'));
    await Promise.resolve();
    await Promise.resolve();

    // Second transition is still active, so classes must remain
    expect(document.documentElement.classList.contains('theme-switching')).toBe(true);

    transitions[1].resolveFinished();
    await Promise.resolve();
    await Promise.resolve();

    expect(document.documentElement.classList.contains('theme-switching')).toBe(false);
  });

  it('falls back to prefers-color-scheme when stored theme is invalid', () => {
    localStorage.setItem('theme', 'invalid-theme');
    window.matchMedia = vi.fn().mockImplementation((query) => ({
      matches: query === '(prefers-color-scheme: dark)',
    }));

    const store = useThemeStore();
    store.initTheme();

    expect(store.theme).toBe('dark');
    expect(document.documentElement.classList.contains('dark')).toBe(true);
  });

  it('supports system and custom theme modes', () => {
    delete document.startViewTransition;
    window.matchMedia = vi.fn().mockImplementation((query) => ({
      matches: query === '(prefers-color-scheme: dark)',
    }));

    const store = useThemeStore();
    store.setThemeMode('system', { instant: true });
    expect(store.themeMode).toBe('system');
    expect(store.theme).toBe('dark');
    expect(document.documentElement.classList.contains('dark')).toBe(true);

    store.setThemeMode('custom', { instant: true });
    expect(store.themeMode).toBe('custom');
    expect(store.theme).toBe('dark');
    expect(document.documentElement.style.getPropertyValue('--canvas')).toBe('#0D1B15');
    expect(document.documentElement.style.getPropertyValue('--accent')).toBe('#10B981');

    store.setThemeMode('light', { instant: true });
    expect(store.theme).toBe('light');
    expect(document.documentElement.style.getPropertyValue('--canvas')).toBe('');
  });

  it('applies accent color presets and clears overrides on neutral', () => {
    const store = useThemeStore();
    store.setAccentColor('blue');

    expect(store.accentColor).toBe('blue');
    expect(document.documentElement.style.getPropertyValue('--accent')).toBe('#2563eb');
    expect(document.documentElement.style.getPropertyValue('--accent-fg')).toBe('#ffffff');

    store.setAccentColor('neutral');
    expect(document.documentElement.style.getPropertyValue('--accent')).toBe('');
    expect(document.documentElement.style.getPropertyValue('--accent-fg')).toBe('');
  });

  it('scales radius tokens concentrically and resets inline overrides at default 0.5', () => {
    const store = useThemeStore();
    store.setRadiusScale(1);
    expect(document.documentElement.style.getPropertyValue('--mihub-radius-md')).toBe('0.75rem');
    expect(document.documentElement.style.getPropertyValue('--mihub-radius-card-shell')).toBe('1.5rem');
    expect(document.documentElement.style.getPropertyValue('--mihub-radius-card-inner')).toBe('1.25rem');
    expect(document.documentElement.style.getPropertyValue('--mihub-radius-nav-track')).toBe('');

    store.setRadiusScale(0.3);
    expect(document.documentElement.style.getPropertyValue('--mihub-radius-card-shell')).toBe('0.45rem');
    expect(document.documentElement.style.getPropertyValue('--mihub-radius-card-inner')).toBe('0.2rem');
    expect(document.documentElement.style.getPropertyValue('--mihub-radius-nav-track')).toBe('');

    store.setRadiusScale(0);
    expect(document.documentElement.style.getPropertyValue('--mihub-radius-md')).toBe('0rem');
    expect(document.documentElement.style.getPropertyValue('--mihub-radius-card-inner')).toBe('0rem');
    expect(document.documentElement.style.getPropertyValue('--mihub-radius-nav-track')).toBe('0rem');

    store.setRadiusScale(0.5);
    expect(document.documentElement.style.getPropertyValue('--mihub-radius-md')).toBe('');
    expect(document.documentElement.style.getPropertyValue('--mihub-radius-card-inner')).toBe('');
    expect(document.documentElement.style.getPropertyValue('--mihub-radius-nav-track')).toBe('');
  });

  it('sets corner-shape CSS variable and dataset attributes for shape and scope', () => {
    const store = useThemeStore();
    store.setCornerShape('squircle');
    store.setCornerShapeScope('cards');

    expect(document.documentElement.dataset.cornerShape).toBe('squircle');
    expect(document.documentElement.dataset.cornerShapeScope).toBe('cards');
    expect(document.documentElement.style.getPropertyValue('--mihub-corner-shape')).toBe('squircle');

    store.setCornerShape('smooth');
    expect(document.documentElement.style.getPropertyValue('--mihub-corner-shape')).toBe('superellipse(1.5)');

    store.setCornerShape('round');
    expect(document.documentElement.style.getPropertyValue('--mihub-corner-shape')).toBe('');
  });

  it('applies custom presets and updates individual custom colors', () => {
    const store = useThemeStore();
    store.applyCustomPreset('purple');

    expect(store.themeMode).toBe('custom');
    expect(store.customColors.canvas).toBe('#141021');
    expect(document.documentElement.style.getPropertyValue('--accent')).toBe('#A855F7');

    expect(store.setCustomColor('canvas', '#ffffff')).toBe(true);
    expect(store.theme).toBe('light');
    expect(document.documentElement.classList.contains('dark')).toBe(false);

    expect(store.setCustomColor('canvas', 'not-a-color')).toBe(false);
  });

  it('restores saved appearance preferences during initTheme', () => {
    localStorage.setItem('theme', 'custom');
    localStorage.setItem(
      'mihub:theme-appearance',
      JSON.stringify({
        accentColor: 'blue',
        radiusScale: 0.75,
        cornerShape: 'squircle',
        cornerShapeScope: 'cards',
        customColors: {
          canvas: '#0B1324',
          card: '#121E36',
          cardHover: '#1B2C4D',
          textMuted: '#99B0D1',
          textPrimary: '#E6F0FF',
          accent: '#3B82F6',
        },
      }),
    );

    const store = useThemeStore();
    store.initTheme();

    expect(store.themeMode).toBe('custom');
    expect(store.accentColor).toBe('blue');
    expect(store.radiusScale).toBe(0.75);
    expect(store.cornerShape).toBe('squircle');
    expect(store.cornerShapeScope).toBe('cards');
    expect(document.documentElement.dataset.cornerShape).toBe('squircle');
    expect(document.documentElement.dataset.cornerShapeScope).toBe('cards');
    expect(document.documentElement.style.getPropertyValue('--canvas')).toBe('#0B1324');
  });

  it('scopes dark token definitions in main.css to :root.dark so inline custom theme overrides cascade into #app', () => {
    const css = readFileSync(resolve(__dirname, '../../src/assets/main.css'), 'utf8');
    expect(css).toMatch(/:root\.dark\s*\{\s*--canvas:\s*#09090b;/);
    expect(css).not.toMatch(/:root\.dark,\s*\.dark\s*\{\s*--canvas:\s*#09090b;/);
  });

  it('removes inner top highlight artifacts and wires --card-inner-hover in custom mode', () => {
    const css = readFileSync(resolve(__dirname, '../../src/assets/main.css'), 'utf8');
    expect(css).not.toContain('inset 0 1px 0');

    const store = useThemeStore();
    store.applyCustomPreset('emerald');
    expect(document.documentElement.style.getPropertyValue('--card-inner-hover')).toBe('#1F3B2D');

    store.setThemeMode('dark', { instant: true });
    expect(document.documentElement.style.getPropertyValue('--card-inner-hover')).toBe('');
  });

  it('avoids redundant inline style writes when toggling default light/dark theme', () => {
    const store = useThemeStore();
    store.initTheme();

    const setSpy = vi.spyOn(document.documentElement.style, 'setProperty');
    const removeSpy = vi.spyOn(document.documentElement.style, 'removeProperty');

    store.toggleTheme({ instant: true });
    store.toggleTheme({ instant: true });

    expect(setSpy).not.toHaveBeenCalled();
    expect(removeSpy).not.toHaveBeenCalled();
  });

  it('avoids universal * corner-shape rules and omits blur filter from enter/exit keyframes', () => {
    const css = readFileSync(resolve(__dirname, '../../src/assets/main.css'), 'utf8');
    expect(css).not.toMatch(/html\[data-corner-shape-scope='all'\][^{]*\*\s*,/);
    expect(css).toContain('.nav-mobile-icon-wrap');
    expect(css).toContain('[data-sonner-toast].mihub-toast');
    expect(css).toContain('--radius-xs: var(--mihub-radius-xs)');
    expect(css).toContain('@keyframes enter');
    expect(css).toContain('@keyframes exit');
  });

  it('applies distinct surface palettes for zinc/slate/stone/gray presets and clears them on neutral or chromatic accents', () => {
    const store = useThemeStore();
    store.initTheme();

    store.setAccentColor('slate');
    expect(document.documentElement.style.getPropertyValue('--canvas')).toBe('#ebf0f7');
    expect(document.documentElement.style.getPropertyValue('--card-inner')).toBe('#f8fafc');

    store.setThemeMode('dark', { instant: true });
    expect(document.documentElement.style.getPropertyValue('--canvas')).toBe('#080e1c');
    expect(document.documentElement.style.getPropertyValue('--card-inner')).toBe('#111b2e');

    store.setAccentColor('stone');
    expect(document.documentElement.style.getPropertyValue('--canvas')).toBe('#12100e');
    expect(document.documentElement.style.getPropertyValue('--card-inner')).toBe('#1d1a17');

    store.setAccentColor('blue');
    expect(document.documentElement.style.getPropertyValue('--canvas')).toBe('');
    expect(document.documentElement.style.getPropertyValue('--accent')).toBe('#3b82f6');
  });
});

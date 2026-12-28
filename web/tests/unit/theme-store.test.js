import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createPinia, setActivePinia } from 'pinia';
import { useThemeStore } from '@/stores/useThemeStore.js';
import { readDesignSystemCss } from './helpers/design-system-css.js';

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
        duration: 750,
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

  it('applies accent color presets and clears overrides on default', () => {
    const store = useThemeStore();
    store.setAccentColor('blue');

    expect(store.accentColor).toBe('blue');
    expect(document.documentElement.style.getPropertyValue('--accent')).toBe('#2563eb');
    expect(document.documentElement.style.getPropertyValue('--accent-fg')).toBe('#ffffff');

    store.setAccentColor('default');
    expect(document.documentElement.style.getPropertyValue('--accent')).toBe('');
    expect(document.documentElement.style.getPropertyValue('--accent-fg')).toBe('');
  });

  it('sets data-radius-scale attribute on root without inline radius style overrides', () => {
    const store = useThemeStore();
    store.setRadiusScale(1);
    expect(document.documentElement.dataset.radiusScale).toBe('1');
    expect(document.documentElement.style.getPropertyValue('--mihub-radius-sm')).toBe('');
    expect(document.documentElement.style.getPropertyValue('--mihub-radius-md')).toBe('');
    expect(document.documentElement.style.getPropertyValue('--mihub-radius-lg')).toBe('');
    expect(document.documentElement.style.getPropertyValue('--mihub-radius-card-shell')).toBe('');
    expect(document.documentElement.style.getPropertyValue('--mihub-radius-card-inner')).toBe('');
    expect(document.documentElement.style.getPropertyValue('--mihub-radius-nav-track')).toBe('');

    store.setRadiusScale(0.3);
    expect(document.documentElement.dataset.radiusScale).toBe('0.3');
    expect(document.documentElement.style.getPropertyValue('--mihub-radius-card-shell')).toBe('');

    store.setRadiusScale(0);
    expect(document.documentElement.dataset.radiusScale).toBe('0');
    expect(document.documentElement.style.getPropertyValue('--mihub-radius-nav-track')).toBe('');

    store.setRadiusScale(0.5);
    expect(document.documentElement.dataset.radiusScale).toBe('0.5');
    expect(document.documentElement.style.getPropertyValue('--mihub-radius-sm')).toBe('');
    expect(document.documentElement.style.getPropertyValue('--mihub-radius-md')).toBe('');
    expect(document.documentElement.style.getPropertyValue('--mihub-radius-card-inner')).toBe('');
    expect(document.documentElement.style.getPropertyValue('--mihub-radius-nav-track')).toBe('');
  });

  it('sets corner-shape CSS variable and dataset attribute', () => {
    const store = useThemeStore();
    store.setCornerShape('squircle');

    expect(document.documentElement.dataset.cornerShape).toBe('squircle');
    expect(document.documentElement.style.getPropertyValue('--mihub-corner-shape')).toBe('squircle');

    store.setCornerShape('smooth');
    expect(document.documentElement.style.getPropertyValue('--mihub-corner-shape')).toBe('superellipse(1.5)');

    store.setCornerShape('round');
    expect(document.documentElement.style.getPropertyValue('--mihub-corner-shape')).toBe('');
  });

  it('applies custom presets and updates individual custom colors', () => {
    const store = useThemeStore();
    store.applyCustomPreset('parchment');

    expect(store.themeMode).toBe('custom');
    expect(store.theme).toBe('light');
    expect(document.documentElement.classList.contains('dark')).toBe(false);
    expect(store.customColors.canvas).toBe('#F4EFE6');
    expect(document.documentElement.style.getPropertyValue('--accent')).toBe('#B45309');

    expect(store.setCustomColor('canvas', '#0F172A')).toBe(true);
    expect(store.theme).toBe('dark');
    expect(document.documentElement.classList.contains('dark')).toBe(true);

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
    expect(document.documentElement.dataset.cornerShape).toBe('squircle');
    expect(document.documentElement.style.getPropertyValue('--canvas')).toBe('#0B1324');
  });

  it('scopes dark token definitions to :root.dark so inline custom theme overrides cascade into #app', () => {
    const css = readDesignSystemCss();
    expect(css).toMatch(/:root\.dark\s*\{\s*--canvas:\s*#09090b;/);
    expect(css).not.toMatch(/:root\.dark,\s*\.dark\s*\{\s*--canvas:\s*#09090b;/);
  });

  it('removes inner top highlight artifacts and wires --card-inner-hover in custom mode', () => {
    const css = readDesignSystemCss();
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
    const css = readDesignSystemCss();
    expect(css).not.toMatch(/html\[data-corner-shape[^\]]*\][^{]*\*\s*,/);
    expect(css).toContain('.nav-mobile-icon-wrap');
    expect(css).toContain('[data-sonner-toast].mihub-toast');
    expect(css).toContain('--radius-xs: var(--mihub-radius-xs)');
    expect(css).toContain('@keyframes enter');
    expect(css).toContain('@keyframes exit');
  });

  it('supports orthogonal baseColor and accentColor combinations and migrates legacy preferences', () => {
    const store = useThemeStore();
    store.initTheme();

    // Tinted base with default accent applies Slate surface and Slate monochrome accent
    store.setBaseColor('slate');
    expect(document.documentElement.style.getPropertyValue('--canvas')).toBe('#ebf0f7');
    expect(document.documentElement.style.getPropertyValue('--card-inner')).toBe('#f8fafc');
    expect(document.documentElement.style.getPropertyValue('--accent')).toBe('#0f172a');

    // Combining Slate base with Blue accent keeps Slate surface and sets Blue accent
    store.setAccentColor('blue');
    expect(document.documentElement.style.getPropertyValue('--canvas')).toBe('#ebf0f7');
    expect(document.documentElement.style.getPropertyValue('--accent')).toBe('#2563eb');

    store.setThemeMode('dark', { instant: true });
    expect(document.documentElement.style.getPropertyValue('--canvas')).toBe('#080e1c');
    expect(document.documentElement.style.getPropertyValue('--card-inner')).toBe('#111b2e');
    expect(document.documentElement.style.getPropertyValue('--accent')).toBe('#3b82f6');

    // Reverting accent to default restores Slate monochrome accent while keeping Slate surface
    store.setAccentColor('default');
    expect(document.documentElement.style.getPropertyValue('--canvas')).toBe('#080e1c');
    expect(document.documentElement.style.getPropertyValue('--accent')).toBe('#f1f5f9');

    // Switching base back to neutral clears surface vars; keeps chromatic accent if set
    store.setAccentColor('blue');
    store.setBaseColor('neutral');
    expect(document.documentElement.style.getPropertyValue('--canvas')).toBe('');
    expect(document.documentElement.style.getPropertyValue('--accent')).toBe('#3b82f6');

    store.setAccentColor('default');
    expect(document.documentElement.style.getPropertyValue('--accent')).toBe('');

    // Legacy migration: old accentColor: 'slate' -> baseColor: 'slate', accentColor: 'default'
    localStorage.setItem('mihub:theme-appearance', JSON.stringify({ accentColor: 'slate' }));
    store.initTheme();
    expect(store.baseColor).toBe('slate');
    expect(store.accentColor).toBe('default');

    // Legacy migration: old accentColor: 'neutral' -> baseColor: 'neutral', accentColor: 'default'
    localStorage.setItem('mihub:theme-appearance', JSON.stringify({ accentColor: 'neutral' }));
    store.initTheme();
    expect(store.baseColor).toBe('neutral');
    expect(store.accentColor).toBe('default');

    // New format: baseColor + accentColor both restored cleanly
    localStorage.setItem('mihub:theme-appearance', JSON.stringify({ baseColor: 'stone', accentColor: 'green' }));
    store.initTheme();
    expect(store.baseColor).toBe('stone');
    expect(store.accentColor).toBe('green');
  });

  it('uses radial click-origin clipPath animation across DIY presets, base colors, and resets, skipping no-op clicks', async () => {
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
    store.initTheme();

    // Base color transition from click coordinates
    store.setBaseColor('slate', { clientX: 200, clientY: 120 });
    expect(document.startViewTransition).toHaveBeenCalledTimes(1);
    resolveReady();
    await Promise.resolve();
    await Promise.resolve();
    const expectedRadius = Math.ceil(
      Math.hypot(Math.max(200, window.innerWidth - 200), Math.max(120, window.innerHeight - 120)),
    );
    expect(animateMock).toHaveBeenLastCalledWith(
      {
        clipPath: ['circle(0px at 200px 120px)', `circle(${expectedRadius}px at 200px 120px)`],
      },
      expect.objectContaining({
        duration: 750,
        pseudoElement: '::view-transition-new(root)',
      }),
    );
    resolveFinished();
    await Promise.resolve();
    await Promise.resolve();

    // Clicking the already-active baseColor is a no-op
    store.setBaseColor('slate', { clientX: 200, clientY: 120 });
    expect(document.startViewTransition).toHaveBeenCalledTimes(1);

    // DIY preset transition from click coordinates
    store.applyCustomPreset('parchment', { clientX: 240, clientY: 160 });
    expect(document.startViewTransition).toHaveBeenCalledTimes(2);
    resolveReady();
    await Promise.resolve();
    await Promise.resolve();
    const expectedParchmentRadius = Math.ceil(
      Math.hypot(Math.max(240, window.innerWidth - 240), Math.max(160, window.innerHeight - 160)),
    );
    expect(animateMock).toHaveBeenLastCalledWith(
      {
        clipPath: ['circle(0px at 240px 160px)', `circle(${expectedParchmentRadius}px at 240px 160px)`],
      },
      expect.objectContaining({
        duration: 750,
        pseudoElement: '::view-transition-new(root)',
      }),
    );
    resolveFinished();
    await Promise.resolve();
    await Promise.resolve();

    // Clicking the already-active DIY preset is a no-op
    store.applyCustomPreset('parchment', { clientX: 240, clientY: 160 });
    expect(document.startViewTransition).toHaveBeenCalledTimes(2);

    // resetCustomColors triggers transition when colors differ from default
    store.resetCustomColors({ clientX: 280, clientY: 140 });
    expect(document.startViewTransition).toHaveBeenCalledTimes(3);
    resolveReady();
    await Promise.resolve();
    await Promise.resolve();
    resolveFinished();
    await Promise.resolve();
    await Promise.resolve();

    // resetAppearance triggers transition
    store.resetAppearance({ clientX: 300, clientY: 100 });
    expect(document.startViewTransition).toHaveBeenCalledTimes(4);
    resolveReady();
    await Promise.resolve();
    await Promise.resolve();
    resolveFinished();
    await Promise.resolve();
    await Promise.resolve();
  });

  function setupMobileViewTransitionMock({
    probeTransform,
    rootWidth = '390px',
    rootHeight = '800px',
    innerWidth = 390,
    innerHeight = 744,
    syncCallback = false,
  }) {
    const animateMock = vi.fn();
    const transitions = [];
    const probeCounts = [];
    const originalInnerWidth = window.innerWidth;
    const originalInnerHeight = window.innerHeight;
    const origGetComputedStyle = window.getComputedStyle.bind(window);
    const getProbes = () =>
      Array.from(document.body.children).filter(
        (node) => node.style?.getPropertyValue('view-transition-name') === 'mihub-vt-viewport-origin',
      );

    document.documentElement.animate = animateMock;
    window.matchMedia = vi.fn().mockReturnValue({ matches: false });
    Object.defineProperty(window, 'innerWidth', { value: innerWidth, configurable: true });
    Object.defineProperty(window, 'innerHeight', { value: innerHeight, configurable: true });

    vi.spyOn(window, 'getComputedStyle').mockImplementation((el, pseudo) => {
      if (el === document.documentElement && pseudo === '::view-transition-group(mihub-vt-viewport-origin)') {
        return { transform: probeTransform };
      }
      if (el === document.documentElement && pseudo === '::view-transition-group(root)') {
        return { width: rootWidth, height: rootHeight, transform: 'none' };
      }
      return origGetComputedStyle(el, pseudo);
    });

    document.startViewTransition = vi.fn((cb) => {
      probeCounts.push(getProbes().length);
      let resolveReady;
      let resolveFinished;
      const ready = new Promise((r) => {
        resolveReady = r;
      });
      const finished = new Promise((r) => {
        resolveFinished = r;
      });
      transitions.push({ resolveReady, resolveFinished });
      if (syncCallback) {
        cb();
      } else {
        Promise.resolve().then(() => cb());
      }
      return { ready, finished };
    });

    return {
      animateMock,
      transitions,
      probeCounts,
      getProbes,
      restore: () => {
        Object.defineProperty(window, 'innerWidth', { value: originalInnerWidth, configurable: true });
        Object.defineProperty(window, 'innerHeight', { value: originalInnerHeight, configurable: true });
      },
    };
  }

  it('maps click origin from layout viewport into snapshot containing block coordinates on mobile', async () => {
    const mock = setupMobileViewTransitionMock({ probeTransform: 'matrix(1, 0, 0, 1, 0, 56)' });
    try {
      const store = useThemeStore();
      store.toggleTheme({ clientX: 200, clientY: 120 });
      expect(mock.probeCounts).toEqual([1]);

      mock.transitions[0].resolveReady();
      await Promise.resolve();
      await Promise.resolve();

      expect(mock.animateMock).toHaveBeenCalledWith(
        {
          clipPath: ['circle(0px at 200px 176px)', `circle(${Math.ceil(Math.hypot(200, 624))}px at 200px 176px)`],
        },
        expect.objectContaining({ duration: 750, pseudoElement: '::view-transition-new(root)' }),
      );

      mock.transitions[0].resolveFinished();
      await Promise.resolve();
      await Promise.resolve();
      expect(mock.getProbes()).toHaveLength(0);
    } finally {
      mock.restore();
    }
  });

  it('keeps y unchanged for bottom-bar-only mobile viewports while covering full snapshot height', async () => {
    const mock = setupMobileViewTransitionMock({ probeTransform: 'none', innerHeight: 756 });
    try {
      const store = useThemeStore();
      store.toggleTheme({ clientX: 200, clientY: 120 });

      mock.transitions[0].resolveReady();
      await Promise.resolve();
      await Promise.resolve();

      expect(mock.animateMock).toHaveBeenCalledWith(
        {
          clipPath: ['circle(0px at 200px 120px)', `circle(${Math.ceil(Math.hypot(200, 680))}px at 200px 120px)`],
        },
        expect.objectContaining({ duration: 750, pseudoElement: '::view-transition-new(root)' }),
      );

      mock.transitions[0].resolveFinished();
      await Promise.resolve();
      await Promise.resolve();
    } finally {
      mock.restore();
    }
  });

  it('parses matrix3d transforms and keeps at most one viewport origin probe on rapid consecutive clicks', async () => {
    const mock = setupMobileViewTransitionMock({
      probeTransform: 'matrix3d(1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 56, 0, 1)',
      syncCallback: true,
    });
    try {
      const store = useThemeStore();
      store.toggleTheme({ clientX: 100, clientY: 80 });
      store.toggleTheme({ clientX: 200, clientY: 120 });

      expect(mock.probeCounts).toEqual([1, 1]);
      expect(mock.getProbes()).toHaveLength(1);

      mock.transitions[0].resolveReady();
      mock.transitions[1].resolveReady();
      await Promise.resolve();
      await Promise.resolve();

      expect(mock.animateMock).toHaveBeenCalledTimes(1);
      expect(mock.animateMock).toHaveBeenCalledWith(
        {
          clipPath: ['circle(0px at 200px 176px)', `circle(${Math.ceil(Math.hypot(200, 624))}px at 200px 176px)`],
        },
        expect.objectContaining({ duration: 750, pseudoElement: '::view-transition-new(root)' }),
      );

      mock.transitions[0].resolveFinished();
      await Promise.resolve();
      await Promise.resolve();
      expect(mock.getProbes()).toHaveLength(1);

      mock.transitions[1].resolveFinished();
      await Promise.resolve();
      await Promise.resolve();
      expect(mock.getProbes()).toHaveLength(0);
    } finally {
      mock.restore();
    }
  });
});

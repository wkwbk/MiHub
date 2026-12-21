import { defineStore } from 'pinia';
import { nextTick, ref } from 'vue';
import {
  ACCENT_COLOR_PRESETS,
  CORNER_SHAPE_PRESETS,
  CUSTOM_THEME_PRESETS,
  DEFAULT_CUSTOM_COLORS,
  RADIUS_SCALE_OPTIONS,
  getContrastForeground,
  hexToRgba,
  isLightHex,
  normalizeHexColor,
  type AccentColorId,
  type CornerShapeId,
  type CornerShapeScope,
  type CustomThemeColors,
  type CustomThemePresetId,
  type RadiusScale,
  type ThemePreferenceMode,
} from '@/constants/theme-presets.js';
import { readPreference, readRawPreference, writePreference, writeRawPreference } from '@/utils/local-preference.js';

export type ThemeMode = 'light' | 'dark';

interface PersistedAppearance {
  accentColor: AccentColorId;
  radiusScale: RadiusScale;
  cornerShape: CornerShapeId;
  cornerShapeScope: CornerShapeScope;
  customColors: CustomThemeColors;
}

const APPEARANCE_STORAGE_KEY = 'mihub:theme-appearance';

const RADIUS_BASE_REM = {
  '--mihub-radius-sm': 0.25,
  '--mihub-radius-md': 0.375,
  '--mihub-radius-lg': 0.5,
  '--mihub-radius-card-shell': 0.75,
  '--mihub-radius-modal-shell': 0.875,
} as const;

const CUSTOM_THEME_CSS_VARS = [
  '--canvas',
  '--surface',
  '--elevated',
  '--elevated-card',
  '--inset',
  '--active',
  '--hover',
  '--fg',
  '--fg-muted',
  '--fg-subtle',
  '--line',
  '--line-strong',
  '--line-subtle',
  '--card-shell',
  '--card-shell-border',
  '--card-shell-border-hover',
  '--card-inner',
  '--card-inner-hover',
  '--card-inner-border',
  '--card-inner-border-hover',
  '--card-well',
  '--card-well-border',
  '--nav-track',
  '--nav-track-border',
  '--surface-modal',
  '--surface-modal-body',
  '--surface-modal-card',
  '--surface-modal-inset',
  '--surface-modal-active',
  '--surface-modal-hover',
  '--surface-popover',
  '--surface-popover-hover',
  '--border-modal-outer',
  '--border-modal-divider',
  '--border-modal-hairline',
  '--border-popover',
  '--surface-glass',
  '--surface-glass-nav',
  '--surface-chrome',
  '--border-chrome',
] as const;

const VALID_ACCENT_IDS = new Set<AccentColorId>(ACCENT_COLOR_PRESETS.map((item) => item.id));
const VALID_RADIUS_SCALES = new Set<RadiusScale>(RADIUS_SCALE_OPTIONS);
const VALID_CORNER_SHAPES = new Set<CornerShapeId>(CORNER_SHAPE_PRESETS.map((item) => item.id));

function validatePersistedAppearance(raw: unknown): PersistedAppearance | undefined {
  if (!raw || typeof raw !== 'object') return undefined;
  const data = raw as Record<string, unknown>;
  const rawCustom =
    data.customColors && typeof data.customColors === 'object' ? (data.customColors as Record<string, unknown>) : {};

  const accentColor = VALID_ACCENT_IDS.has(data.accentColor as AccentColorId)
    ? (data.accentColor as AccentColorId)
    : 'neutral';
  const radiusScale = VALID_RADIUS_SCALES.has(data.radiusScale as RadiusScale)
    ? (data.radiusScale as RadiusScale)
    : 0.5;
  const cornerShape = VALID_CORNER_SHAPES.has(data.cornerShape as CornerShapeId)
    ? (data.cornerShape as CornerShapeId)
    : 'round';
  const cornerShapeScope: CornerShapeScope = data.cornerShapeScope === 'cards' ? 'cards' : 'all';

  const customColors: CustomThemeColors = {
    canvas: normalizeHexColor(String(rawCustom.canvas ?? '')) ?? DEFAULT_CUSTOM_COLORS.canvas,
    card: normalizeHexColor(String(rawCustom.card ?? '')) ?? DEFAULT_CUSTOM_COLORS.card,
    cardHover: normalizeHexColor(String(rawCustom.cardHover ?? '')) ?? DEFAULT_CUSTOM_COLORS.cardHover,
    textMuted: normalizeHexColor(String(rawCustom.textMuted ?? '')) ?? DEFAULT_CUSTOM_COLORS.textMuted,
    textPrimary: normalizeHexColor(String(rawCustom.textPrimary ?? '')) ?? DEFAULT_CUSTOM_COLORS.textPrimary,
    accent: normalizeHexColor(String(rawCustom.accent ?? '')) ?? DEFAULT_CUSTOM_COLORS.accent,
  };

  return {
    accentColor,
    radiusScale,
    cornerShape,
    cornerShapeScope,
    customColors,
  };
}

function prefersSystemDark(): boolean {
  return (
    typeof window !== 'undefined' &&
    typeof window.matchMedia === 'function' &&
    window.matchMedia('(prefers-color-scheme: dark)').matches
  );
}

export const useThemeStore = defineStore('theme', () => {
  const theme = ref<ThemeMode>('light');
  const themeMode = ref<ThemePreferenceMode>('light');
  const accentColor = ref<AccentColorId>('neutral');
  const radiusScale = ref<RadiusScale>(0.5);
  const cornerShape = ref<CornerShapeId>('round');
  const cornerShapeScope = ref<CornerShapeScope>('all');
  const customColors = ref<CustomThemeColors>({ ...DEFAULT_CUSTOM_COLORS });

  let activeTransitionId = 0;
  let mediaQueryBound = false;
  let appliedRadiusScale: RadiusScale | null = null;
  let appliedCornerShape: CornerShapeId | null = null;
  let appliedCornerShapeScope: CornerShapeScope | null = null;
  let hasCustomInlineVars = false;
  let lastSurfaceKey = '';
  let appliedAccentKey = '';
  let appliedThemeColorMeta = '';

  function applySurfacePalette(
    root: HTMLElement,
    colors: Omit<CustomThemeColors, 'accent'>,
    accent: string,
    accentFg: string,
  ): void {
    const { canvas, card, cardHover, textMuted, textPrimary } = colors;
    const lineNormal = `color-mix(in srgb, ${textPrimary} 13%, transparent)`;
    const lineSubtle = `color-mix(in srgb, ${textPrimary} 7%, transparent)`;
    const lineStrong = `color-mix(in srgb, ${textPrimary} 24%, transparent)`;
    const shellBg = `color-mix(in srgb, ${card} 72%, ${canvas})`;
    const wellBg = `color-mix(in srgb, ${canvas} 82%, ${card})`;
    const modalSurface = `color-mix(in srgb, ${canvas} 88%, ${card})`;
    const subtleText = `color-mix(in srgb, ${textMuted} 78%, ${canvas})`;

    root.style.setProperty('--canvas', canvas);
    root.style.setProperty('--surface', card);
    root.style.setProperty('--elevated', card);
    root.style.setProperty('--elevated-card', card);
    root.style.setProperty('--inset', wellBg);
    root.style.setProperty('--active', cardHover);
    root.style.setProperty('--hover', cardHover);
    root.style.setProperty('--fg', textPrimary);
    root.style.setProperty('--fg-muted', textMuted);
    root.style.setProperty('--fg-subtle', subtleText);
    root.style.setProperty('--line', lineNormal);
    root.style.setProperty('--line-strong', lineStrong);
    root.style.setProperty('--line-subtle', lineSubtle);

    root.style.setProperty('--card-shell', shellBg);
    root.style.setProperty('--card-shell-border', lineNormal);
    root.style.setProperty('--card-shell-border-hover', lineStrong);
    root.style.setProperty('--card-inner', card);
    root.style.setProperty('--card-inner-hover', cardHover);
    root.style.setProperty('--card-inner-border', lineNormal);
    root.style.setProperty('--card-inner-border-hover', lineStrong);
    root.style.setProperty('--card-well', wellBg);
    root.style.setProperty('--card-well-border', lineSubtle);
    root.style.setProperty('--nav-track', wellBg);
    root.style.setProperty('--nav-track-border', lineNormal);

    root.style.setProperty('--surface-modal', modalSurface);
    root.style.setProperty('--surface-modal-body', card);
    root.style.setProperty('--surface-modal-card', shellBg);
    root.style.setProperty('--surface-modal-inset', wellBg);
    root.style.setProperty('--surface-modal-active', cardHover);
    root.style.setProperty('--surface-modal-hover', cardHover);
    root.style.setProperty('--surface-popover', card);
    root.style.setProperty('--surface-popover-hover', cardHover);
    root.style.setProperty('--border-modal-outer', lineNormal);
    root.style.setProperty('--border-modal-divider', lineNormal);
    root.style.setProperty('--border-modal-hairline', lineSubtle);
    root.style.setProperty('--border-popover', lineNormal);

    root.style.setProperty('--surface-glass', hexToRgba(canvas, 0.86));
    root.style.setProperty('--surface-glass-nav', hexToRgba(canvas, 0.92));
    root.style.setProperty('--surface-chrome', canvas);
    root.style.setProperty('--border-chrome', lineNormal);

    root.style.setProperty('--accent', accent);
    root.style.setProperty('--accent-fg', accentFg);
  }

  function persistAppearance(): void {
    writePreference(APPEARANCE_STORAGE_KEY, {
      accentColor: accentColor.value,
      radiusScale: radiusScale.value,
      cornerShape: cornerShape.value,
      cornerShapeScope: cornerShapeScope.value,
      customColors: { ...customColors.value },
    });
  }

  function resolveEffectiveTheme(): ThemeMode {
    if (themeMode.value === 'custom') {
      return isLightHex(customColors.value.canvas) ? 'light' : 'dark';
    }
    if (themeMode.value === 'system') {
      return prefersSystemDark() ? 'dark' : 'light';
    }
    return themeMode.value;
  }

  function bindSystemThemeListener(): void {
    if (mediaQueryBound || typeof window === 'undefined' || typeof window.matchMedia !== 'function') return;
    const mq = window.matchMedia('(prefers-color-scheme: dark)');
    if (typeof mq.addEventListener !== 'function') return;

    mediaQueryBound = true;
    mq.addEventListener('change', () => {
      if (themeMode.value === 'system') {
        syncDocumentTheme();
      }
    });
  }

  function applyAppearanceStyles(force = false): void {
    if (typeof document === 'undefined') return;
    const root = document.documentElement;

    // 1. Radius scale (0.5 keeps default CSS tokens untouched)
    if (force || appliedRadiusScale !== radiusScale.value) {
      if (radiusScale.value === 0.5) {
        if (force || appliedRadiusScale !== null) {
          for (const prop of Object.keys(RADIUS_BASE_REM)) {
            root.style.removeProperty(prop);
          }
          root.style.removeProperty('--mihub-radius-card-inner');
          root.style.removeProperty('--mihub-radius-nav-track');
        }
        appliedRadiusScale = 0.5;
      } else {
        const multiplier = radiusScale.value / 0.5;
        for (const [prop, baseRem] of Object.entries(RADIUS_BASE_REM)) {
          const computedRem = Number((baseRem * multiplier).toFixed(4));
          root.style.setProperty(prop, `${computedRem}rem`);
        }

        const cardShellRem = Number((RADIUS_BASE_REM['--mihub-radius-card-shell'] * multiplier).toFixed(4));
        const cardInnerRem = Number(Math.max(0, cardShellRem - 0.25).toFixed(4));
        root.style.setProperty('--mihub-radius-card-inner', `${cardInnerRem}rem`);

        if (radiusScale.value === 0) {
          root.style.setProperty('--mihub-radius-nav-track', '0rem');
        } else {
          root.style.removeProperty('--mihub-radius-nav-track');
        }
        appliedRadiusScale = radiusScale.value;
      }
    }

    // 2. Corner shape & scope
    if (force || appliedCornerShape !== cornerShape.value || appliedCornerShapeScope !== cornerShapeScope.value) {
      root.dataset.cornerShape = cornerShape.value;
      root.dataset.cornerShapeScope = cornerShapeScope.value;
      if (cornerShape.value === 'round') {
        if (force || appliedCornerShape !== null) {
          root.style.removeProperty('--mihub-corner-shape');
        }
      } else {
        const preset = CORNER_SHAPE_PRESETS.find((item) => item.id === cornerShape.value);
        root.style.setProperty('--mihub-corner-shape', preset?.cssValue ?? 'round');
      }
      appliedCornerShape = cornerShape.value;
      appliedCornerShapeScope = cornerShapeScope.value;
    }

    // 3. Custom colors vs Accent / tinted-neutral surface preset
    if (themeMode.value === 'custom') {
      const { canvas, card, cardHover, textMuted, textPrimary, accent } = customColors.value;
      const nextSurfaceKey = `custom:${canvas}|${card}|${cardHover}|${textMuted}|${textPrimary}|${accent}`;
      if (force || !hasCustomInlineVars || lastSurfaceKey !== nextSurfaceKey) {
        applySurfacePalette(root, customColors.value, accent, getContrastForeground(accent));
        hasCustomInlineVars = true;
        lastSurfaceKey = nextSurfaceKey;
        appliedAccentKey = `custom:${accent}`;
      }
    } else {
      const preset = ACCENT_COLOR_PRESETS.find((item) => item.id === accentColor.value);
      if (preset?.surface) {
        const surface = theme.value === 'dark' ? preset.surface.dark : preset.surface.light;
        const palette = theme.value === 'dark' ? preset.dark : preset.light;
        const nextSurfaceKey = `preset:${preset.id}:${theme.value}`;
        if (force || !hasCustomInlineVars || lastSurfaceKey !== nextSurfaceKey) {
          applySurfacePalette(root, surface, palette.accent, palette.accentFg);
          hasCustomInlineVars = true;
          lastSurfaceKey = nextSurfaceKey;
          appliedAccentKey = `${theme.value}:${preset.id}`;
        }
      } else {
        if (force || hasCustomInlineVars) {
          for (const prop of CUSTOM_THEME_CSS_VARS) {
            root.style.removeProperty(prop);
          }
          hasCustomInlineVars = false;
          lastSurfaceKey = '';
        }

        const nextAccentKey = accentColor.value === 'neutral' ? '' : `${theme.value}:${accentColor.value}`;
        if (force || appliedAccentKey !== nextAccentKey) {
          if (accentColor.value === 'neutral') {
            root.style.removeProperty('--accent');
            root.style.removeProperty('--accent-fg');
          } else if (preset) {
            const palette = theme.value === 'dark' ? preset.dark : preset.light;
            root.style.setProperty('--accent', palette.accent);
            root.style.setProperty('--accent-fg', palette.accentFg);
          }
          appliedAccentKey = nextAccentKey;
        }
      }
    }
  }

  function updateStatusBarTheme(force = false): void {
    if (typeof document === 'undefined') return;
    const themeColorMeta = document.querySelector('meta[name="theme-color"]:not([media])');
    if (themeColorMeta) {
      let nextColor = theme.value === 'dark' ? '#09090b' : '#f2f2f4';
      if (themeMode.value === 'custom') {
        nextColor = customColors.value.canvas;
      } else {
        const preset = ACCENT_COLOR_PRESETS.find((item) => item.id === accentColor.value);
        if (preset?.surface) {
          nextColor = theme.value === 'dark' ? preset.surface.dark.canvas : preset.surface.light.canvas;
        }
      }
      if (force || appliedThemeColorMeta !== nextColor) {
        themeColorMeta.setAttribute('content', nextColor);
        appliedThemeColorMeta = nextColor;
      }
    }

    const statusBarMeta = document.querySelector('meta[name="apple-mobile-web-app-status-bar-style"]');
    if (statusBarMeta && (force || statusBarMeta.getAttribute('content') !== 'black-translucent')) {
      statusBarMeta.setAttribute('content', 'black-translucent');
    }
  }

  function syncDocumentTheme(force = false): void {
    theme.value = resolveEffectiveTheme();
    if (typeof document !== 'undefined') {
      const isDark = theme.value === 'dark';
      if (document.documentElement.classList.contains('dark') !== isDark) {
        document.documentElement.classList.toggle('dark', isDark);
      }
      applyAppearanceStyles(force);
      updateStatusBarTheme(force);
    }
  }

  function runWithTransition(applyFn: () => void, options?: { instant?: boolean } | Event): void {
    const isInstant = Boolean(options && typeof options === 'object' && 'instant' in options && options.instant);
    const prefersReducedMotion =
      typeof window !== 'undefined' &&
      typeof window.matchMedia === 'function' &&
      window.matchMedia('(prefers-reduced-motion: reduce)').matches;

    const canUseViewTransition =
      !isInstant &&
      typeof document !== 'undefined' &&
      typeof document.startViewTransition === 'function' &&
      !prefersReducedMotion;

    if (!canUseViewTransition) {
      if (typeof document !== 'undefined') {
        const root = document.documentElement;
        root.classList.add('theme-switching');
        applyFn();
        void root.offsetHeight;
        const clearSwitching = () => root.classList.remove('theme-switching');
        if (typeof requestAnimationFrame === 'function') {
          requestAnimationFrame(clearSwitching);
        } else {
          clearSwitching();
        }
      } else {
        applyFn();
      }
      return;
    }

    const root = document.documentElement;
    const transitionId = ++activeTransitionId;

    root.classList.add('theme-switching', 'theme-view-transition-sweep');

    let nextEffectiveIsDark = theme.value === 'light';
    const transition = document.startViewTransition(async () => {
      applyFn();
      nextEffectiveIsDark = theme.value === 'dark';
      await nextTick();
    });

    transition.ready
      .then(() => {
        const clipPathKeyframes = nextEffectiveIsDark
          ? ['polygon(0% 0%, 0% 0%, -12% 100%, -12% 100%)', 'polygon(0% 0%, 112% 0%, 100% 100%, -12% 100%)']
          : ['polygon(112% 0%, 112% 0%, 100% 100%, 100% 100%)', 'polygon(0% 0%, 112% 0%, 100% 100%, -12% 100%)'];
        root.animate(
          {
            clipPath: clipPathKeyframes,
          },
          {
            duration: 500,
            easing: 'cubic-bezier(0.4, 0, 0.2, 1)',
            pseudoElement: '::view-transition-new(root)',
          },
        );
      })
      .catch(() => {});

    transition.finished
      .catch(() => {})
      .finally(() => {
        if (transitionId === activeTransitionId) {
          root.classList.remove('theme-switching', 'theme-view-transition-sweep');
        }
      });
  }

  function initTheme(): void {
    const savedTheme = readRawPreference('theme');
    if (savedTheme === 'light' || savedTheme === 'dark' || savedTheme === 'system' || savedTheme === 'custom') {
      themeMode.value = savedTheme;
    } else {
      themeMode.value = prefersSystemDark() ? 'dark' : 'light';
    }

    const savedAppearance = readPreference<PersistedAppearance>(APPEARANCE_STORAGE_KEY, validatePersistedAppearance, {
      accentColor: 'neutral',
      radiusScale: 0.5,
      cornerShape: 'round',
      cornerShapeScope: 'all',
      customColors: { ...DEFAULT_CUSTOM_COLORS },
    });

    accentColor.value = savedAppearance.accentColor;
    radiusScale.value = savedAppearance.radiusScale;
    cornerShape.value = savedAppearance.cornerShape;
    cornerShapeScope.value = savedAppearance.cornerShapeScope;
    customColors.value = { ...savedAppearance.customColors };

    bindSystemThemeListener();
    syncDocumentTheme(true);
  }

  function applyTheme(nextMode: ThemePreferenceMode): void {
    themeMode.value = nextMode;
    writeRawPreference('theme', nextMode);
    syncDocumentTheme();
  }

  function toggleTheme(options?: { instant?: boolean } | Event): void {
    const nextTheme: ThemeMode = theme.value === 'light' ? 'dark' : 'light';
    runWithTransition(() => applyTheme(nextTheme), options);
  }

  function setThemeMode(mode: ThemePreferenceMode, options?: { instant?: boolean } | Event): void {
    if (themeMode.value === mode) return;
    runWithTransition(() => applyTheme(mode), options);
  }

  function setAccentColor(color: AccentColorId): void {
    accentColor.value = color;
    if (themeMode.value === 'custom') {
      const preset = ACCENT_COLOR_PRESETS.find((item) => item.id === color);
      if (preset) {
        customColors.value = {
          ...customColors.value,
          accent: preset.swatch,
        };
      }
    }
    persistAppearance();
    applyAppearanceStyles();
    updateStatusBarTheme();
  }

  function setRadiusScale(scale: RadiusScale): void {
    radiusScale.value = scale;
    persistAppearance();
    applyAppearanceStyles();
    updateStatusBarTheme();
  }

  function setCornerShape(shape: CornerShapeId): void {
    cornerShape.value = shape;
    persistAppearance();
    applyAppearanceStyles();
    updateStatusBarTheme();
  }

  function setCornerShapeScope(scope: CornerShapeScope): void {
    cornerShapeScope.value = scope;
    persistAppearance();
    applyAppearanceStyles();
    updateStatusBarTheme();
  }

  function setCustomColor(key: keyof CustomThemeColors, value: string): boolean {
    const normalized = normalizeHexColor(value);
    if (!normalized) return false;
    customColors.value = {
      ...customColors.value,
      [key]: normalized,
    };
    persistAppearance();
    syncDocumentTheme();
    return true;
  }

  function applyCustomPreset(presetId: CustomThemePresetId): void {
    const preset = CUSTOM_THEME_PRESETS.find((item) => item.id === presetId);
    if (!preset) return;
    customColors.value = { ...preset.colors };
    if (themeMode.value !== 'custom') {
      themeMode.value = 'custom';
      writeRawPreference('theme', 'custom');
    }
    persistAppearance();
    syncDocumentTheme();
  }

  function resetCustomColors(): void {
    customColors.value = { ...DEFAULT_CUSTOM_COLORS };
    persistAppearance();
    syncDocumentTheme(true);
  }

  function resetAppearance(): void {
    themeMode.value = prefersSystemDark() ? 'dark' : 'light';
    writeRawPreference('theme', themeMode.value);
    accentColor.value = 'neutral';
    radiusScale.value = 0.5;
    cornerShape.value = 'round';
    cornerShapeScope.value = 'all';
    customColors.value = { ...DEFAULT_CUSTOM_COLORS };
    persistAppearance();
    syncDocumentTheme(true);
  }

  return {
    theme,
    themeMode,
    accentColor,
    radiusScale,
    cornerShape,
    cornerShapeScope,
    customColors,
    initTheme,
    toggleTheme,
    setThemeMode,
    setAccentColor,
    setRadiusScale,
    setCornerShape,
    setCornerShapeScope,
    setCustomColor,
    applyCustomPreset,
    resetCustomColors,
    resetAppearance,
  };
});

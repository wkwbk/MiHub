export type ThemePreferenceMode = 'light' | 'dark' | 'system' | 'custom';

export type BaseColorId = 'neutral' | 'zinc' | 'slate' | 'stone' | 'gray';

export type AccentColorId = 'default' | 'red' | 'rose' | 'orange' | 'green' | 'blue' | 'yellow' | 'violet';

export type RadiusScale = 0 | 0.3 | 0.5 | 0.75 | 1;

export type CornerShapeId = 'round' | 'smooth' | 'squircle';

export interface CustomThemeColors {
  canvas: string;
  card: string;
  cardHover: string;
  textMuted: string;
  textPrimary: string;
  accent: string;
}

export type CustomThemePresetId = 'emerald' | 'parchment' | 'ocean';

export interface BaseColorPreset {
  id: BaseColorId;
  label: string;
  swatch: string;
  accent: {
    light: {
      accent: string;
      accentFg: string;
    };
    dark: {
      accent: string;
      accentFg: string;
    };
  };
  surface?: {
    light: Omit<CustomThemeColors, 'accent'>;
    dark: Omit<CustomThemeColors, 'accent'>;
  };
}

export interface AccentColorPreset {
  id: AccentColorId;
  label: string;
  labelKey?: string;
  swatch: string;
  light?: {
    accent: string;
    accentFg: string;
  };
  dark?: {
    accent: string;
    accentFg: string;
  };
}

export const BASE_COLOR_PRESETS: readonly BaseColorPreset[] = [
  {
    id: 'neutral',
    label: 'Neutral',
    swatch: '#737373',
    accent: {
      light: { accent: '#171717', accentFg: '#ffffff' },
      dark: { accent: '#f5f5f5', accentFg: '#0a0a0a' },
    },
  },
  {
    id: 'zinc',
    label: 'Zinc',
    swatch: '#71717a',
    accent: {
      light: { accent: '#18181b', accentFg: '#fafafa' },
      dark: { accent: '#f4f4f5', accentFg: '#18181b' },
    },
    surface: {
      light: { canvas: '#f1f1f5', card: '#ffffff', cardHover: '#e4e4ec', textMuted: '#52525b', textPrimary: '#18181b' },
      dark: { canvas: '#0d0d12', card: '#181820', cardHover: '#272732', textMuted: '#a1a1aa', textPrimary: '#fafafa' },
    },
  },
  {
    id: 'slate',
    label: 'Slate',
    swatch: '#64748b',
    accent: {
      light: { accent: '#0f172a', accentFg: '#f8fafc' },
      dark: { accent: '#f1f5f9', accentFg: '#0f172a' },
    },
    surface: {
      light: { canvas: '#ebf0f7', card: '#f8fafc', cardHover: '#e2e8f0', textMuted: '#475569', textPrimary: '#0f172a' },
      dark: { canvas: '#080e1c', card: '#111b2e', cardHover: '#1e2c45', textMuted: '#94a3b8', textPrimary: '#f1f5f9' },
    },
  },
  {
    id: 'stone',
    label: 'Stone',
    swatch: '#78716c',
    accent: {
      light: { accent: '#1c1917', accentFg: '#fafaf9' },
      dark: { accent: '#f5f5f4', accentFg: '#1c1917' },
    },
    surface: {
      light: { canvas: '#f3f0ec', card: '#fcfbf9', cardHover: '#e7e3dc', textMuted: '#57534e', textPrimary: '#1c1917' },
      dark: { canvas: '#12100e', card: '#1d1a17', cardHover: '#2c2723', textMuted: '#a8a29e', textPrimary: '#fafaf9' },
    },
  },
  {
    id: 'gray',
    label: 'Gray',
    swatch: '#6b7280',
    accent: {
      light: { accent: '#111827', accentFg: '#f9fafb' },
      dark: { accent: '#f3f4f6', accentFg: '#111827' },
    },
    surface: {
      light: { canvas: '#eef0f4', card: '#ffffff', cardHover: '#e5e7eb', textMuted: '#4b5563', textPrimary: '#111827' },
      dark: { canvas: '#0b0f17', card: '#151c28', cardHover: '#222d3f', textMuted: '#9ca3af', textPrimary: '#f9fafb' },
    },
  },
];

export const ACCENT_COLOR_PRESETS: readonly AccentColorPreset[] = [
  {
    id: 'default',
    label: 'Default',
    labelKey: 'themePanel.defaultAccent',
    swatch: '#171717',
  },
  {
    id: 'red',
    label: 'Red',
    swatch: '#ef4444',
    light: { accent: '#dc2626', accentFg: '#ffffff' },
    dark: { accent: '#ef4444', accentFg: '#ffffff' },
  },
  {
    id: 'rose',
    label: 'Rose',
    swatch: '#f43f5e',
    light: { accent: '#e11d48', accentFg: '#ffffff' },
    dark: { accent: '#fb7185', accentFg: '#0a0a0a' },
  },
  {
    id: 'orange',
    label: 'Orange',
    swatch: '#f97316',
    light: { accent: '#ea580c', accentFg: '#ffffff' },
    dark: { accent: '#f97316', accentFg: '#ffffff' },
  },
  {
    id: 'green',
    label: 'Green',
    swatch: '#10b981',
    light: { accent: '#059669', accentFg: '#ffffff' },
    dark: { accent: '#10b981', accentFg: '#052e16' },
  },
  {
    id: 'blue',
    label: 'Blue',
    swatch: '#3b82f6',
    light: { accent: '#2563eb', accentFg: '#ffffff' },
    dark: { accent: '#3b82f6', accentFg: '#ffffff' },
  },
  {
    id: 'yellow',
    label: 'Yellow',
    swatch: '#eab308',
    light: { accent: '#ca8a04', accentFg: '#ffffff' },
    dark: { accent: '#facc15', accentFg: '#171717' },
  },
  {
    id: 'violet',
    label: 'Violet',
    swatch: '#8b5cf6',
    light: { accent: '#7c3aed', accentFg: '#ffffff' },
    dark: { accent: '#8b5cf6', accentFg: '#ffffff' },
  },
];

export const RADIUS_SCALE_OPTIONS: readonly RadiusScale[] = [0, 0.3, 0.5, 0.75, 1];

export interface CornerShapePreset {
  id: CornerShapeId;
  cssValue: string;
  labelKey: string;
}

export const CORNER_SHAPE_PRESETS: readonly CornerShapePreset[] = [
  { id: 'round', cssValue: 'round', labelKey: 'themePanel.curvatures.round' },
  { id: 'smooth', cssValue: 'superellipse(1.5)', labelKey: 'themePanel.curvatures.smooth' },
  { id: 'squircle', cssValue: 'squircle', labelKey: 'themePanel.curvatures.squircle' },
];

export const DEFAULT_CUSTOM_COLORS: CustomThemeColors = {
  canvas: '#0D1B15',
  card: '#162A20',
  cardHover: '#1F3B2D',
  textMuted: '#A2BEB0',
  textPrimary: '#E2F1EA',
  accent: '#10B981',
};

export interface CustomThemePreset {
  id: CustomThemePresetId;
  labelKey: string;
  swatch: string;
  colors: CustomThemeColors;
}

export const CUSTOM_THEME_PRESETS: readonly CustomThemePreset[] = [
  {
    id: 'emerald',
    labelKey: 'themePanel.presets.emerald',
    swatch: '#10B981',
    colors: { ...DEFAULT_CUSTOM_COLORS },
  },
  {
    id: 'parchment',
    labelKey: 'themePanel.presets.parchment',
    swatch: '#D97706',
    colors: {
      canvas: '#F4EFE6',
      card: '#FBF8F2',
      cardHover: '#EAE2D3',
      textMuted: '#63584B',
      textPrimary: '#2B241D',
      accent: '#B45309',
    },
  },
  {
    id: 'ocean',
    labelKey: 'themePanel.presets.ocean',
    swatch: '#3B82F6',
    colors: {
      canvas: '#0B1324',
      card: '#121E36',
      cardHover: '#1B2C4D',
      textMuted: '#99B0D1',
      textPrimary: '#E6F0FF',
      accent: '#3B82F6',
    },
  },
];

export interface CustomColorField {
  key: keyof CustomThemeColors;
  labelKey: string;
}

export const CUSTOM_COLOR_FIELDS: readonly CustomColorField[] = [
  { key: 'canvas', labelKey: 'themePanel.customFields.canvas' },
  { key: 'card', labelKey: 'themePanel.customFields.card' },
  { key: 'cardHover', labelKey: 'themePanel.customFields.cardHover' },
  { key: 'textMuted', labelKey: 'themePanel.customFields.textMuted' },
  { key: 'textPrimary', labelKey: 'themePanel.customFields.textPrimary' },
  { key: 'accent', labelKey: 'themePanel.customFields.accent' },
];

export function normalizeHexColor(value: string): string | null {
  if (typeof value !== 'string') return null;
  const trimmed = value.trim();
  const raw = trimmed.startsWith('#') ? trimmed.slice(1) : trimmed;
  if (/^[0-9a-fA-F]{3}$/.test(raw)) {
    const expanded = raw
      .split('')
      .map((ch) => ch + ch)
      .join('')
      .toUpperCase();
    return `#${expanded}`;
  }
  if (/^[0-9a-fA-F]{6}$/.test(raw)) {
    return `#${raw.toUpperCase()}`;
  }
  return null;
}

function parseHexRgb(hex: string): [number, number, number] {
  const normalized = normalizeHexColor(hex) ?? '#000000';
  const r = Number.parseInt(normalized.slice(1, 3), 16);
  const g = Number.parseInt(normalized.slice(3, 5), 16);
  const b = Number.parseInt(normalized.slice(5, 7), 16);
  return [r, g, b];
}

function getRelativeLuminance(hex: string): number {
  const [r, g, b] = parseHexRgb(hex).map((channel) => {
    const srgb = channel / 255;
    return srgb <= 0.03928 ? srgb / 12.92 : ((srgb + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

export function isLightHex(hex: string): boolean {
  return getRelativeLuminance(hex) > 0.35;
}

export function getContrastForeground(hex: string): '#0a0a0a' | '#ffffff' {
  return getRelativeLuminance(hex) > 0.42 ? '#0a0a0a' : '#ffffff';
}

export function hexToRgba(hex: string, alpha: number): string {
  const [r, g, b] = parseHexRgb(hex);
  return `rgba(${r}, ${g}, ${b}, ${alpha})`;
}

export interface ChartThemeTokens {
  labelColor: string;
  splitColor: string;
  axisLineColor: string;
  pointerColor: string;
  areaBase: string;
  areaBorder: string;
  areaHover: string;
  tooltipBg: string;
  tooltipBorder: string;
  tooltipFg: string;
  tooltipExtraCssText: string;
}

function readCssVar(style: CSSStyleDeclaration | null, name: string, fallback: string): string {
  const value = style?.getPropertyValue(name).trim();
  return value || fallback;
}

export function readChartThemeTokens(dark: boolean): ChartThemeTokens {
  const style = typeof window !== 'undefined' ? window.getComputedStyle(document.documentElement) : null;
  const cornerScope = typeof document !== 'undefined' ? document.documentElement.dataset.cornerShapeScope : 'all';
  const cornerShape = typeof document !== 'undefined' ? document.documentElement.dataset.cornerShape : 'round';
  const applyCornerShape = cornerShape && cornerShape !== 'round' && (cornerScope === 'all' || cornerScope === 'cards');

  return {
    labelColor: readCssVar(style, '--fg-subtle', dark ? '#a1a1aa' : '#737373'),
    splitColor: readCssVar(style, '--line-subtle', dark ? 'rgba(255,255,255,0.07)' : 'rgba(0,0,0,0.07)'),
    axisLineColor: readCssVar(style, '--line', dark ? 'rgba(255,255,255,0.12)' : 'rgba(0,0,0,0.1)'),
    pointerColor: readCssVar(style, '--line-strong', dark ? 'rgba(255,255,255,0.22)' : 'rgba(0,0,0,0.2)'),
    areaBase: readCssVar(style, '--active', dark ? '#1f2937' : '#e5e7eb'),
    areaBorder: readCssVar(style, '--line', dark ? '#374151' : '#cbd5e1'),
    areaHover: readCssVar(style, '--hover', dark ? '#334155' : '#d1d5db'),
    tooltipBg: readCssVar(style, '--surface-popover', dark ? '#18181b' : '#ffffff'),
    tooltipBorder: readCssVar(style, '--border-popover', dark ? '#27272a' : '#e4e4e7'),
    tooltipFg: readCssVar(style, '--fg', dark ? '#f4f4f5' : '#18181b'),
    tooltipExtraCssText: applyCornerShape
      ? 'border-radius:var(--mihub-radius-md);corner-shape:var(--mihub-corner-shape);'
      : 'border-radius:var(--mihub-radius-md);',
  };
}

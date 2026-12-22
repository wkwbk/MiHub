import { readdirSync, readFileSync, statSync } from 'node:fs';
import { extname, join, relative, resolve } from 'node:path';
import { describe, expect, it } from 'vitest';
import { readDesignSystemCss, readStyleModule } from './helpers/design-system-css.js';

const WEB_ROOT = resolve(__dirname, '../..');
const SRC_DIR = resolve(WEB_ROOT, 'src');
const MAIN_CSS_PATH = resolve(SRC_DIR, 'assets/main.css');

const ARBITRARY_RADIUS_RE = /\brounded(?:-[trblse]{1,2})?-\[(?:[^\]]*(?:px|rem|em|mihub-radius)[^\]]*)\]/g;
const RADIUS_BASE_KEYS = [
  '--mihub-radius-xs',
  '--mihub-radius-sm',
  '--mihub-radius-md',
  '--mihub-radius-card-shell',
  '--mihub-radius-modal-shell',
];
const RADIUS_ORDERED_KEYS = [
  '--mihub-radius-xs',
  '--mihub-radius-sm',
  '--mihub-radius-md',
  '--mihub-radius-lg',
  '--mihub-radius-card-shell',
  '--mihub-radius-modal-shell',
];

function collectSourceFiles(dir) {
  const entries = readdirSync(dir);
  const files = [];
  for (const entry of entries) {
    const fullPath = join(dir, entry);
    const stat = statSync(fullPath);
    if (stat.isDirectory()) {
      files.push(...collectSourceFiles(fullPath));
      continue;
    }
    const ext = extname(fullPath);
    if (ext === '.vue' || ext === '.ts') {
      files.push(fullPath);
    }
  }
  return files;
}

function parseRadiusBlock(css, selectorRe) {
  const match = css.match(selectorRe);
  if (!match) {
    throw new Error(`Missing CSS block for ${selectorRe}`);
  }
  const block = match[1];
  const valuesPx = {};
  for (const key of RADIUS_BASE_KEYS) {
    const tokenMatch = block.match(new RegExp(`${key}\\s*:\\s*([0-9.]+)rem\\s*;`));
    if (!tokenMatch) {
      throw new Error(`Missing ${key} in block matching ${selectorRe}`);
    }
    valuesPx[key] = Number(tokenMatch[1]) * 16;
  }
  return valuesPx;
}

describe('Design System Radius & Architecture Guards', () => {
  it('forbids arbitrary pixel/var rounded-[...] classes and non-standard item radius aliases in source', () => {
    const files = collectSourceFiles(SRC_DIR);
    const violations = [];

    for (const filePath of files) {
      const content = readFileSync(filePath, 'utf8');
      const matches = content.match(ARBITRARY_RADIUS_RE);
      if (matches && matches.length > 0) {
        violations.push(`${relative(WEB_ROOT, filePath)}: ${matches.join(', ')}`);
      }
      if (content.includes('rounded-track-item') || content.includes('rounded-popover-item')) {
        violations.push(`${relative(WEB_ROOT, filePath)}: legacy non-standard rounded-*-item class`);
      }
    }

    expect(violations).toEqual([]);
  });

  it('splits main.css cleanly into 5 focused style modules', () => {
    const entry = readFileSync(MAIN_CSS_PATH, 'utf8');
    expect(entry).toContain("@import './styles/tokens.css';");
    expect(entry).toContain("@import './styles/surfaces.css';");
    expect(entry).toContain("@import './styles/chrome.css';");
    expect(entry).toContain("@import './styles/motion.css';");
    expect(entry).toContain("@import './styles/corner-shape.css';");
  });

  it('defines base tokens, unified concentric formulas, and pure-CSS radius scale table in tokens.css', () => {
    const tokens = readStyleModule('tokens.css');
    const css = readDesignSystemCss();

    expect(tokens).toContain('--radius: var(--mihub-radius-sm);');
    expect(tokens).toContain('--radius-xs: var(--mihub-radius-xs);');
    expect(tokens).toContain('--radius-sm: var(--mihub-radius-sm);');
    expect(tokens).toContain('--radius-md: var(--mihub-radius-md);');
    expect(tokens).toContain('--radius-lg: var(--mihub-radius-lg);');
    expect(tokens).toContain('--radius-xl: var(--mihub-radius-card-shell);');
    expect(tokens).toContain('--radius-2xl: var(--mihub-radius-modal-shell);');
    expect(tokens).not.toContain('--radius-popover-item');
    expect(tokens).not.toContain('--radius-track-item');

    expect(tokens).toContain(
      '--mihub-radius-lg: calc(var(--mihub-radius-md) + var(--mihub-bezel-track-padding));',
    );
    expect(tokens).toContain('--mihub-radius-nav-track: var(--mihub-radius-lg);');
    expect(tokens).toContain(
      '--mihub-radius-card-inner: max(0px, calc(var(--mihub-radius-card-shell) - 0.25rem));',
    );
    expect(tokens).toContain('--mihub-nav-track-height:');

    expect(css).toContain('.bezel-nav-track');
    expect(css).toContain('.segmented-track');
  });

  it('guarantees bounded and monotonic radius scales across all data-radius-scale tiers', () => {
    const tokens = readStyleModule('tokens.css');
    const scaleSelectors = [
      ['0.5 (default)', /:root\s*\{([^}]*--mihub-radius-xs[^}]*)\}/],
      ['0', /html\[data-radius-scale='0'\]\s*\{([^}]*)\}/],
      ['0.3', /html\[data-radius-scale='0\.3'\]\s*\{([^}]*)\}/],
      ['0.75', /html\[data-radius-scale='0\.75'\]\s*\{([^}]*)\}/],
      ['1', /html\[data-radius-scale='1'\]\s*\{([^}]*)\}/],
    ];

    for (const [label, regex] of scaleSelectors) {
      const px = parseRadiusBlock(tokens, regex);
      // lg derives as md + 4px (except 0 tier where lg is explicitly 0px)
      px['--mihub-radius-lg'] = label === '0' ? 0 : px['--mihub-radius-md'] + 4;
      expect(px['--mihub-radius-sm'], `${label} sm <= 8px`).toBeLessThanOrEqual(8);
      expect(px['--mihub-radius-md'], `${label} md <= 12px`).toBeLessThanOrEqual(12);
      // Strictly monotonic hierarchy
      for (let i = 1; i < RADIUS_ORDERED_KEYS.length; i++) {
        expect(
          px[RADIUS_ORDERED_KEYS[i]],
          `${label} ${RADIUS_ORDERED_KEYS[i]} >= ${RADIUS_ORDERED_KEYS[i - 1]}`,
        ).toBeGreaterThanOrEqual(px[RADIUS_ORDERED_KEYS[i - 1]]);
      }
    }
  });

  it('uses declarative data-corner exclusions directly in corner-shape.css without wildcards or patch overrides', () => {
    const cornerCss = readStyleModule('corner-shape.css');
    expect(cornerCss).toContain("[data-corner='surface']");
    expect(cornerCss).toContain("[data-corner='control']");
    expect(cornerCss).toContain(
      ":not([data-corner='round'], .rounded-full, .rounded-none, [role='switch'], [role='radio'])",
    );
    expect(cornerCss).not.toContain('data-corner-shape-scope');
    expect(cornerCss).not.toContain("[class*='rounded-']");
    expect(cornerCss).not.toContain('corner-shape: round');
    expect(cornerCss).not.toContain('data-corner-shape-preserve');
    expect(cornerCss).not.toMatch(/html\[data-corner-shape[^\]]*\][^{]*\*\s*,/);
  });

  it('ratchets raw .bezel-toolbar-bar usages outside SearchInput primitive', () => {
    const files = collectSourceFiles(SRC_DIR);
    const hits = [];
    for (const filePath of files) {
      const rel = relative(WEB_ROOT, filePath).replaceAll('\\', '/');
      if (rel.startsWith('src/components/ui/search-input/')) continue;
      if (rel === 'src/stores/useVersionStore.ts') continue;
      const content = readFileSync(filePath, 'utf8');
      if (content.includes('bezel-toolbar-bar')) {
        hits.push(rel);
      }
    }
    // Only GuestbookManagement.vue action bar remains outside SearchInput
    expect(hits.length).toBeLessThanOrEqual(1);
    expect(hits.every((f) => f.includes('GuestbookManagement.vue'))).toBe(true);
  });

  it('keeps pure-CSS radius scale free of inline --mihub-radius-* writes in useThemeStore.ts', () => {
    const storeCode = readFileSync(resolve(SRC_DIR, 'stores/useThemeStore.ts'), 'utf8');
    expect(storeCode).not.toContain('RADIUS_SCALE_TABLE');
    expect(storeCode).not.toMatch(/setProperty\(['"]--mihub-radius-/);
    expect(storeCode).toContain('root.dataset.radiusScale');
  });
});

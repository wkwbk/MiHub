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

    expect(tokens).not.toContain('--radius:');
    expect(tokens).toContain('--radius-xs: var(--mihub-radius-xs);');
    expect(tokens).toContain('--radius-sm: var(--mihub-radius-sm);');
    expect(tokens).toContain('--radius-md: var(--mihub-radius-md);');
    expect(tokens).toContain('--radius-lg: var(--mihub-radius-lg);');
    expect(tokens).toContain('--radius-xl: var(--mihub-radius-card-shell);');
    expect(tokens).toContain('--radius-2xl: var(--mihub-radius-modal-shell);');
    expect(tokens).not.toContain('--radius-popover-item');
    expect(tokens).not.toContain('--radius-track-item');

    expect(tokens).toContain('--mihub-radius-lg: calc(var(--mihub-radius-md) + var(--mihub-bezel-track-padding));');
    expect(tokens).toContain('--mihub-radius-nav-track: var(--mihub-radius-md);');
    expect(tokens).toContain('--mihub-radius-card-inner: max(0px, calc(var(--mihub-radius-card-shell) - 0.25rem));');
    expect(tokens).toContain('--mihub-nav-track-height:');
    expect(tokens).toContain('--mihub-modal-shell-padding: 0.375rem;');
    expect(tokens).toContain('--mihub-modal-chrome-pad:');

    expect(css).toContain('.bezel-nav-track');
    expect(css).toContain('.segmented-track');
    const surfaces = readStyleModule('surfaces.css');
    expect(surfaces).toMatch(/\.modal-surface > \.modal-scrollbar\s*\{[^}]*var\(--mihub-radius-lg\)/);
    expect(surfaces).toMatch(/\.modal-chrome-header\s*\{[^}]*--mihub-modal-chrome-pad/);
    expect(surfaces).toMatch(/\.modal-chrome-footer\s*\{[^}]*--mihub-modal-chrome-pad/);
    expect(surfaces).toMatch(/\.segmented-track\s*\{[^}]*\brounded-md\b/);
    expect(surfaces).toMatch(/\.segmented-track-item\s*\{[^}]*\brounded-sm\b/);
    expect(surfaces).toMatch(/\.bezel-card-filter-tray\s*\{[^}]*padding:\s*0\.375rem 0\.375rem 0\.125rem;/);
    expect(surfaces).toContain('.bezel-sections > *');
    expect(surfaces).toContain('.bezel-sections > :not(:first-child)');
    expect(surfaces).toContain('.bezel-sections > .bezel-section-raw');
    const tabsList = readFileSync(resolve(SRC_DIR, 'components/ui/tabs/TabsList.vue'), 'utf8');
    expect(tabsList).not.toContain('rounded-lg');
    const tabsTrigger = readFileSync(resolve(SRC_DIR, 'components/ui/tabs/TabsTrigger.vue'), 'utf8');
    expect(tabsTrigger).not.toContain('rounded-md');
    const legacyFilterTrayHits = collectSourceFiles(SRC_DIR)
      .filter((p) => p.endsWith('.vue'))
      .filter((p) => readFileSync(p, 'utf8').includes('px-1 pt-1.5 pb-0.5 space-y-2'))
      .map((p) => relative(WEB_ROOT, p));
    expect(legacyFilterTrayHits).toEqual([]);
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
      expect(px['--mihub-radius-modal-shell'], `${label} modal-shell <= 24px`).toBeLessThanOrEqual(24);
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

  it('forbids bare rounded tokens, raw .segmented-track outside primitive, and deleted legacy symbols', () => {
    const files = collectSourceFiles(SRC_DIR);
    const bareRoundedViolations = [];
    const rawSegmentedHits = [];
    const legacySymbolHits = [];
    const legacyPatterns = [
      'bezel-toolbar-bar',
      'card-shadow',
      'badge-success',
      'more-menu-item',
      'more-menu-separator',
      '--shadow-card-inner-hover',
      '--mihub-badge-h-',
      '--mihub-control-h-',
    ];
    for (const filePath of files) {
      const rel = relative(WEB_ROOT, filePath).replaceAll('\\', '/');
      if (rel === 'src/stores/useVersionStore.ts' || rel.startsWith('src/i18n/locales/')) continue;
      const content = readFileSync(filePath, 'utf8');
      for (const symbol of legacyPatterns) {
        if (content.includes(symbol)) {
          legacySymbolHits.push(`${rel}: ${symbol}`);
        }
      }
      if (!rel.startsWith('src/components/ui/segmented-control/') && content.includes('segmented-track')) {
        rawSegmentedHits.push(rel);
      }
      for (const [idx, line] of content.split(/\r?\n/).entries()) {
        const st = line.trim();
        if (st.startsWith('//') || st.startsWith('*') || st.startsWith('<!--')) continue;
        if (/(?<![\w-])rounded(?![\w-])/.test(line) && /class=|:\s*class=|class="/.test(line)) {
          bareRoundedViolations.push(`${rel}:${idx + 1}: ${st.slice(0, 80)}`);
        }
      }
    }
    expect(legacySymbolHits).toEqual([]);
    expect(rawSegmentedHits).toEqual([]);
    expect(bareRoundedViolations).toEqual([]);
  });

  it('keeps pure-CSS radius scale free of inline --mihub-radius-* writes in useThemeStore.ts', () => {
    const storeCode = readFileSync(resolve(SRC_DIR, 'stores/useThemeStore.ts'), 'utf8');
    expect(storeCode).not.toContain('RADIUS_SCALE_TABLE');
    expect(storeCode).not.toMatch(/setProperty\(['"]--mihub-radius-/);
    expect(storeCode).toContain('root.dataset.radiusScale');
  });

  it('keeps Button/SelectTrigger free of compatibility aliases and preserves nav height token', () => {
    const tokens = readStyleModule('tokens.css');
    expect(tokens).toContain('--mihub-nav-item-height: 1.75rem;');
    expect(tokens).not.toContain('--mihub-badge-h-');
    expect(tokens).not.toContain('--mihub-control-h-');

    const buttonIndex = readFileSync(resolve(SRC_DIR, 'components/ui/button/index.ts'), 'utf8');
    expect(buttonIndex).not.toMatch(/\bprimary\s*:/);
    expect(buttonIndex).not.toMatch(/\bdanger\s*:/);
    expect(buttonIndex).not.toMatch(/\bmd\s*:/);

    const selectTrigger = readFileSync(resolve(SRC_DIR, 'components/ui/select/SelectTrigger.vue'), 'utf8');
    expect(selectTrigger).toContain("size: 'default'");
    expect(selectTrigger).not.toMatch(/\bmd\s*:/);
  });

  it('forbids off-grid py-* buttons (static/dynamic), button-styled links, standalone py-* inputs, manual primitive h-*, and bad fonts', () => {
    const files = collectSourceFiles(SRC_DIR);
    const btnViolations = [];
    const linkViolations = [];
    const inputViolations = [];
    const primitiveHeightViolations = [];
    const fontViolations = [];

    for (const filePath of files) {
      const rel = relative(WEB_ROOT, filePath).replaceAll('\\', '/');
      const content = readFileSync(filePath, 'utf8');

      const badFonts = content.match(/\btext-\[(?:9|13)px\]/g);
      if (badFonts) {
        fontViolations.push(`${rel}: ${badFonts.join(', ')}`);
      }

      if (!filePath.endsWith('.vue')) continue;

      for (const m of content.matchAll(/<button\b[^>]*>/gs)) {
        const tag = m[0];
        const scls = (tag.match(/(?<!:)\bclass="([^"]*)"/) || [])[1] || '';
        const dcls = (tag.match(/:class="([^"]*)"/) || [])[1] || '';
        const combined = `${scls} ${dcls}`;
        if (!/(?:^|[\s'"])py-(?:0\.5|1\.5|2\.5|1|2|3)(?=[\s'"]|$)/.test(combined)) continue;
        if (/\b(?:h-\d+|h-full|h-auto|h-\(|size-\d+|min-h-)\b/.test(combined)) continue;
        if (/\bflex-col\b|\btext-left\b|\bw-full\b.*\bjustify-between\b/.test(combined)) continue;
        btnViolations.push(`${rel}: ${combined.replace(/\s+/g, ' ').trim().slice(0, 100)}`);
      }

      for (const m of content.matchAll(/<(?:a|RouterLink)\b[^>]*>/gs)) {
        const cls = (m[0].match(/(?<!:)\bclass="([^"]*)"/) || [])[1] || '';
        if (!/\b(?:border|bezel-well|bg-accent|bg-card-inner|bg-surface|bg-inset)\b/.test(cls)) continue;
        if (!/(?:^|\s)py-(?:0\.5|1\.5|2\.5|1|2|3)(?=\s|$)/.test(cls)) continue;
        if (/\b(?:h-\d+|h-full|h-auto|h-\(|size-\d+|min-h-|flex-col)\b/.test(cls)) continue;
        linkViolations.push(`${rel}: ${cls}`);
      }

      for (const m of content.matchAll(/<(Button|Input|SelectTrigger)\b[^>]*>/gs)) {
        const cls = (m[0].match(/(?<!:)\bclass="([^"]*)"/) || [])[1] || '';
        if (/(?:^|\s)h-(?:7|8|9)(?=\s|$)/.test(cls)) {
          primitiveHeightViolations.push(`${rel}: <${m[1]}> ${cls}`);
        }
      }

      if (rel === 'src/components/ui/TagInput.vue') continue;
      for (const m of content.matchAll(/<input\b[^>]*>/gs)) {
        if (/type="(?:checkbox|radio|file|hidden|color|range)"/.test(m[0])) continue;
        const cls = (m[0].match(/(?<!:)\bclass="([^"]*)"/) || [])[1] || '';
        if (!/(?:^|\s)py-(?:0\.5|1\.5|2\.5|1|2|3)(?=\s|$)/.test(cls)) continue;
        if (/\b(?:h-\d+|h-full|h-auto|h-\(|min-h-)\b/.test(cls)) continue;
        inputViolations.push(`${rel}: ${cls}`);
      }
    }

    expect(btnViolations).toEqual([]);
    expect(linkViolations).toEqual([]);
    expect(inputViolations).toEqual([]);
    expect(primitiveHeightViolations).toEqual([]);
    expect(fontViolations).toEqual([]);

    const utilsCode = readFileSync(resolve(SRC_DIR, 'lib/utils.ts'), 'utf8');
    expect(utilsCode).not.toMatch(/\b(?:bg|text)-gray-\d+/);
    const changelogCode = readFileSync(resolve(SRC_DIR, 'utils/changelog-markdown.ts'), 'utf8');
    expect(changelogCode).not.toMatch(/\b(?:bg|text)-zinc-\d+/);
  });

  it('forbids ineffective vertical spacing on inline elements and fragile space-y-* <label> wrappers', () => {
    const INLINE_TAGS = new Set(['span', 'label', 'a', 'small', 'strong', 'em', 'code']);
    const VOID_TAGS = new Set([
      'area',
      'base',
      'br',
      'col',
      'embed',
      'hr',
      'img',
      'input',
      'link',
      'meta',
      'param',
      'source',
      'track',
      'wbr',
    ]);
    const TAG_RE = /<!--[\s\S]*?-->|<(\/?)([A-Za-z][A-Za-z0-9:_-]*)((?:\s+(?:[^"'>/]|"[^"]*"|'[^']*')*?)?)(\/?)>/g;
    const CLASS_RE = /(?<![:\w-])class\s*=\s*(?:"([^"]*)"|'([^']*)')/;
    const BLOCKIFY_RE =
      /(?:^|\s)(?:[a-z0-9-]+:)*(?:block|inline-block|flex|inline-flex|grid|inline-grid|table|flow-root)(?:\s|$)/;
    const FLEX_GRID_RE = /(?:^|\s)(?:[a-z0-9-]+:)*(?:flex|inline-flex|grid|inline-grid)(?:\s|$)/;
    const SPACE_Y_RE = /(?:^|\s)(?:[a-z0-9-]+:)*space-y-(?!0\b)\S+/;
    const VERT_MARGIN_RE = /(?:^|\s)(?:[a-z0-9-]+:)*-?m[tby]-(?!0\b|auto\b)\S+/;

    const inlineInSpaceYViolations = [];
    const inlineVertMarginViolations = [];
    const labelSpaceYViolations = [];

    for (const filePath of collectSourceFiles(SRC_DIR).filter((p) => p.endsWith('.vue'))) {
      const rel = relative(WEB_ROOT, filePath).replaceAll('\\', '/');
      const content = readFileSync(filePath, 'utf8');
      const tplMatch = content.match(/<template[^>]*>([\s\S]*)<\/template>/);
      if (!tplMatch) continue;
      const tpl = tplMatch[1];
      const baseLine = content.slice(0, tplMatch.index + tplMatch[0].indexOf(tpl)).split('\n').length;

      const stack = [];
      for (const tok of tpl.matchAll(TAG_RE)) {
        if (tok[0].startsWith('<!--')) continue;
        const isClose = tok[1] === '/';
        const tag = tok[2];
        const attrs = tok[3] || '';
        const selfClose = tok[4] === '/' || VOID_TAGS.has(tag.toLowerCase());
        const line = baseLine + tpl.slice(0, tok.index).split('\n').length - 1;

        if (isClose) {
          for (let i = stack.length - 1; i >= 0; i--) {
            if (stack[i].tag === tag) {
              stack.length = i;
              break;
            }
          }
          continue;
        }

        const clsMatch = attrs.match(CLASS_RE);
        const cls = clsMatch ? (clsMatch[1] ?? clsMatch[2] ?? '') : '';

        let parent = null;
        for (let i = stack.length - 1; i >= 0; i--) {
          if (stack[i].tag !== 'template') {
            parent = stack[i];
            break;
          }
        }
        const parentCls = parent ? parent.cls : '';
        const parentIsFlexGrid = FLEX_GRID_RE.test(parentCls);
        const parentHasSpaceY = SPACE_Y_RE.test(parentCls);
        const isNativeInline = INLINE_TAGS.has(tag);
        const isBlockified = BLOCKIFY_RE.test(cls);

        if (tag === 'label' && SPACE_Y_RE.test(cls)) {
          labelSpaceYViolations.push(`${rel}:${line}: <label class="${cls}">`);
        }
        if (isNativeInline && parentHasSpaceY && !parentIsFlexGrid && !isBlockified) {
          inlineInSpaceYViolations.push(
            `${rel}:${line}: <${tag} class="${cls}"> inside <${parent.tag} class="${parentCls}">`,
          );
        }
        if (isNativeInline && VERT_MARGIN_RE.test(cls) && !isBlockified && !parentIsFlexGrid) {
          inlineVertMarginViolations.push(`${rel}:${line}: <${tag} class="${cls}">`);
        }

        if (!selfClose) {
          stack.push({ tag, cls, line });
        }
      }
    }

    expect(labelSpaceYViolations).toEqual([]);
    expect(inlineInSpaceYViolations).toEqual([]);
    expect(inlineVertMarginViolations).toEqual([]);
  });

  it('enforces 4px primary + 2px half-step spacing grid and forbids dirty spacing values', () => {
    const files = collectSourceFiles(SRC_DIR);
    const nonHalfDecimalRe =
      /(?:^|[\s"'`])((?:[a-z0-9[\]&_:-]+:)*)(-?(?:p|px|py|pt|pr|pb|pl|ps|pe|m|mx|my|mt|mr|mb|ml|ms|me|gap|gap-x|gap-y|space-x|space-y))-(\d+\.\d+)(?=$|[\s"'`])/g;
    const arbitrarySpacingRe =
      /(?:^|[\s"'`])((?:[a-z0-9[\]&_:-]+:)*)(-?(?:p|px|py|pt|pr|pb|pl|ps|pe|m|mx|my|mt|mr|mb|ml|ms|me|gap|gap-x|gap-y|space-x|space-y))-\[([^\]]+)\](?=$|[\s"'`])/g;
    const cssSpacingDeclRe =
      /(?<![\w-])(padding(?:-(?:top|right|bottom|left|inline|block|inline-start|inline-end|block-start|block-end))?|margin(?:-(?:top|right|bottom|left|inline|block|inline-start|inline-end|block-start|block-end))?|(?:row-|column-)?gap)\s*:\s*([^;}{]+?)(?=[;}\n])/g;

    const dirtyDecimalViolations = [];
    const dirtyArbitraryViolations = [];
    const vueStyleViolations = [];
    const globalCssViolations = [];

    for (const filePath of files) {
      const rel = relative(WEB_ROOT, filePath).replaceAll('\\', '/');
      if (rel.startsWith('src/i18n/')) continue;
      const content = readFileSync(filePath, 'utf8');
      const lines = content.split(/\r?\n/);

      for (let i = 0; i < lines.length; i++) {
        const line = lines[i];
        const trimmed = line.trim();
        if (trimmed.startsWith('//') || trimmed.startsWith('/*') || trimmed.startsWith('*')) continue;

        for (const m of line.matchAll(nonHalfDecimalRe)) {
          if (!m[3].endsWith('.5')) {
            dirtyDecimalViolations.push(`${rel}:${i + 1}: ${m[1]}${m[2]}-${m[3]}`);
          }
        }

        for (const m of line.matchAll(arbitrarySpacingRe)) {
          const inner = m[3];
          if (/\b(?:var|env)\(/.test(inner)) continue;
          if (/(?:px|rem|em)\b/.test(inner)) {
            dirtyArbitraryViolations.push(`${rel}:${i + 1}: ${m[1]}${m[2]}-[${inner}]`);
          }
        }
      }

      if (filePath.endsWith('.vue')) {
        for (const styleMatch of content.matchAll(/<style[^>]*>([\s\S]*?)<\/style>/g)) {
          const cleanCss = styleMatch[1].replace(/\/\*[\s\S]*?\*\//g, '');
          for (const decl of cleanCss.matchAll(cssSpacingDeclRe)) {
            const prop = decl[1];
            const val = decl[2].trim();
            const hasVarOrEnv = /\b(?:var|env)\(/.test(val);
            if (!hasVarOrEnv && /\b-?\d*\.?\d+px\b/.test(val)) {
              vueStyleViolations.push(`${rel}: ${prop}: ${val}`);
              continue;
            }
            for (const unitMatch of val.matchAll(/(-?\d*\.?\d+)(px|rem)\b/g)) {
              const num = Number(unitMatch[1]);
              const px = unitMatch[2] === 'rem' ? num * 16 : num;
              if (Math.abs(Math.abs(px) % 2) > 1e-6) {
                vueStyleViolations.push(`${rel}: ${prop}: ${val} (${unitMatch[0]} = ${px}px)`);
              }
            }
          }
        }
      }
    }

    const stylesDir = resolve(SRC_DIR, 'assets/styles');
    for (const cssFile of readdirSync(stylesDir).filter((name) => name.endsWith('.css'))) {
      const cssText = readStyleModule(cssFile).replace(/\/\*[\s\S]*?\*\//g, '');
      for (const decl of cssText.matchAll(cssSpacingDeclRe)) {
        const prop = decl[1];
        const val = decl[2].trim();
        for (const unitMatch of val.matchAll(/(-?\d*\.?\d+)(px|rem)\b/g)) {
          const num = Number(unitMatch[1]);
          const px = unitMatch[2] === 'rem' ? num * 16 : num;
          if (Math.abs(Math.abs(px) % 2) > 1e-6) {
            globalCssViolations.push(`src/assets/styles/${cssFile}: ${prop}: ${val} (${unitMatch[0]} = ${px}px)`);
          }
        }
      }
    }

    expect(dirtyDecimalViolations).toEqual([]);
    expect(dirtyArbitraryViolations).toEqual([]);
    expect(vueStyleViolations).toEqual([]);
    expect(globalCssViolations).toEqual([]);
  });

  it('forbids combining flex/inline-flex with truncate on the same element in Vue templates', () => {
    const flexTruncateViolations = [];
    const classAttrRe = /(?<![:\w-])class\s*=\s*"([^"]*)"/g;

    for (const filePath of collectSourceFiles(SRC_DIR).filter((p) => p.endsWith('.vue'))) {
      const rel = relative(WEB_ROOT, filePath).replaceAll('\\', '/');
      const content = readFileSync(filePath, 'utf8');
      const tplMatch = content.match(/<template[^>]*>([\s\S]*)<\/template>/);
      if (!tplMatch) continue;
      const tpl = tplMatch[1];
      const baseLine = content.slice(0, tplMatch.index + tplMatch[0].indexOf(tpl)).split('\n').length;

      for (const m of tpl.matchAll(classAttrRe)) {
        const cls = m[1];
        if (
          /(?:^|\s)(?:[a-z0-9-]+:)*(?:inline-)?flex(?=\s|$)/.test(cls) &&
          /(?:^|\s)(?:[a-z0-9-]+:)*truncate(?=\s|$)/.test(cls)
        ) {
          const line = baseLine + tpl.slice(0, m.index).split('\n').length - 1;
          flexTruncateViolations.push(`${rel}:${line}: class="${cls}"`);
        }
      }
    }

    expect(flexTruncateViolations).toEqual([]);
  });
});

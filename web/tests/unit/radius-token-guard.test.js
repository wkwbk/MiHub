import { readdirSync, readFileSync, statSync } from 'node:fs';
import { extname, join, relative, resolve } from 'node:path';
import { describe, expect, it } from 'vitest';

const WEB_ROOT = resolve(__dirname, '../..');
const SRC_DIR = resolve(WEB_ROOT, 'src');
const MAIN_CSS_PATH = resolve(SRC_DIR, 'assets/main.css');

const ARBITRARY_RADIUS_RE = /\brounded(?:-[trblse]{1,2})?-\[(?:[^\]]*(?:px|rem|em|mihub-radius)[^\]]*)\]/g;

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

describe('Design System Radius Single Source of Truth', () => {
  it('forbids arbitrary pixel/var rounded-[...] classes in Vue and TypeScript files', () => {
    const files = collectSourceFiles(SRC_DIR);
    const violations = [];

    for (const filePath of files) {
      const content = readFileSync(filePath, 'utf8');
      const matches = content.match(ARBITRARY_RADIUS_RE);
      if (matches && matches.length > 0) {
        violations.push(`${relative(WEB_ROOT, filePath)}: ${matches.join(', ')}`);
      }
    }

    expect(violations).toEqual([]);
  });

  it('defines a monotonic 5-step radius hierarchy and unified bezel-nav-track in main.css', () => {
    const css = readFileSync(MAIN_CSS_PATH, 'utf8');

    expect(css).toContain('--radius: var(--mihub-radius-sm);');
    expect(css).toContain('--radius-xs: var(--mihub-radius-xs);');
    expect(css).toContain('--radius-sm: var(--mihub-radius-sm);');
    expect(css).toContain('--radius-md: var(--mihub-radius-md);');
    expect(css).toContain('--radius-lg: var(--mihub-radius-lg);');
    expect(css).toContain('--radius-xl: var(--mihub-radius-card-shell);');
    expect(css).toContain('--radius-2xl: var(--mihub-radius-modal-shell);');

    expect(css).toContain('--mihub-radius-xs: 0.125rem;');
    expect(css).toContain('--mihub-radius-sm: 0.25rem;');
    expect(css).toContain('--mihub-radius-md: 0.375rem;');
    expect(css).toContain('--mihub-radius-lg: 0.5rem;');
    expect(css).toContain('--mihub-radius-card-shell: 0.75rem;');
    expect(css).toContain('--mihub-radius-card-inner: var(--mihub-radius-lg);');
    expect(css).toContain('--mihub-radius-modal-shell: 0.875rem;');
    expect(css).toContain('--mihub-nav-track-height:');

    expect(css).toContain('.bezel-nav-track');
    expect(css).toContain('.segmented-track');
  });
});

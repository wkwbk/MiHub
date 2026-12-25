import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createPinia, setActivePinia } from 'pinia';
import { useThemeStore } from '@/stores/useThemeStore.js';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const INDEX_HTML_PATH = path.resolve(__dirname, '../../index.html');

function runThemeBootScript(html, { prefersDark = false } = {}) {
  const match = html.match(/<script>([\s\S]*?)<\/script>/);
  if (!match) throw new Error('Missing inline anti-FOUC theme boot script in index.html');
  const origMatchMedia = window.matchMedia;
  window.matchMedia = vi.fn().mockImplementation((query) => ({
    matches: query === '(prefers-color-scheme: dark)' ? prefersDark : false,
    media: query,
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
  }));
  try {
    new Function(match[1])();
  } finally {
    window.matchMedia = origMatchMedia;
  }
}

describe('index.html anti-FOUC theme boot', () => {
  const indexHtml = fs.readFileSync(INDEX_HTML_PATH, 'utf8');

  beforeEach(() => {
    localStorage.clear();
    document.documentElement.className = '';
    document.documentElement.removeAttribute('style');
    setActivePinia(createPinia());
  });

  afterEach(() => {
    localStorage.clear();
    document.documentElement.className = '';
    document.documentElement.removeAttribute('style');
    vi.restoreAllMocks();
  });

  it('includes fallback canvas background rules for light and dark html', () => {
    expect(indexHtml).toContain('html{background:var(--canvas,#f2f2f4);color-scheme:light}');
    expect(indexHtml).toContain('html.dark{background:var(--canvas,#09090b);color-scheme:dark}');
  });

  it('persists boot hints from useThemeStore and applies them before mount', () => {
    const store = useThemeStore();
    store.initTheme();
    store.setThemeMode('dark', { instant: true });
    store.setAccentColor('slate');

    expect(localStorage.getItem('mihub:boot-dark')).toBe('1');
    expect(localStorage.getItem('mihub:boot-canvas')).toBe('#080e1c');

    document.documentElement.className = '';
    document.documentElement.removeAttribute('style');
    runThemeBootScript(indexHtml);

    expect(document.documentElement.classList.contains('dark')).toBe(true);
    expect(document.documentElement.style.getPropertyValue('--canvas')).toBe('#080e1c');

    // Switching back to neutral accent clears --canvas boot hint
    store.setAccentColor('neutral');
    expect(localStorage.getItem('mihub:boot-canvas')).toBeNull();
  });

  it('follows system prefers-color-scheme when no boot hint exists', () => {
    localStorage.clear();
    runThemeBootScript(indexHtml, { prefersDark: true });
    expect(document.documentElement.classList.contains('dark')).toBe(true);

    document.documentElement.className = '';
    runThemeBootScript(indexHtml, { prefersDark: false });
    expect(document.documentElement.classList.contains('dark')).toBe(false);
  });
});

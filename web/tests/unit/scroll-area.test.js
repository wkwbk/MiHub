import { readdirSync, readFileSync, statSync } from 'node:fs';
import { join, relative, resolve } from 'node:path';
import { describe, expect, it, vi } from 'vitest';
import { mount } from '@vue/test-utils';
import { ScrollArea } from '@/components/ui/scroll-area/index.js';
import { DialogBody } from '@/components/ui/dialog/index.js';

const WEB_ROOT = resolve(__dirname, '../..');
const SRC_DIR = resolve(WEB_ROOT, 'src');

function collectVueFiles(dir) {
  const entries = readdirSync(dir);
  const files = [];
  for (const entry of entries) {
    const fullPath = join(dir, entry);
    const stat = statSync(fullPath);
    if (stat.isDirectory()) {
      files.push(...collectVueFiles(fullPath));
    } else if (entry.endsWith('.vue')) {
      files.push(fullPath);
    }
  }
  return files;
}

describe('ScrollArea and DialogBody', () => {
  it('renders overlay ScrollArea with tabindex=-1 and desktop scroll marker', () => {
    const wrapper = mount(ScrollArea, {
      props: {
        desktopScrollContainer: true,
        contentClass: 'p-4 space-y-2',
        viewportTestId: 'test-viewport',
      },
      slots: {
        default: '<p>Scrollable content</p>',
      },
    });

    const root = wrapper.find('[data-slot="scroll-area"]');
    const viewport = wrapper.find('[data-slot="scroll-area-viewport"]');

    expect(root.exists()).toBe(true);
    expect(viewport.exists()).toBe(true);
    expect(viewport.attributes('tabindex')).toBe('-1');
    expect(viewport.attributes('data-desktop-scroll-container')).toBe('true');
    expect(viewport.attributes('data-testid')).toBe('test-viewport');
    expect(viewport.find('.p-4.space-y-2').text()).toBe('Scrollable content');

    const scrollToSpy = vi.fn();
    viewport.element.scrollTo = scrollToSpy;
    wrapper.vm.scrollTo({ top: 0 });
    expect(scrollToSpy).toHaveBeenCalledWith({ top: 0 });
  });

  it('renders DialogBody with .modal-scrollbar and merged content classes', () => {
    const wrapper = mount(DialogBody, {
      props: {
        class: 'space-y-4 text-xs',
      },
      slots: {
        default: '<span>Modal content</span>',
      },
    });

    const root = wrapper.find('[data-slot="scroll-area"]');
    const viewport = wrapper.find('[data-slot="scroll-area-viewport"]');

    expect(root.exists()).toBe(true);
    expect(root.classes()).toContain('modal-scrollbar');
    expect(viewport.exists()).toBe(true);
    const contentEl = viewport.find('.px-4.py-4.space-y-4.text-xs');
    expect(contentEl.exists()).toBe(true);
    expect(contentEl.text()).toBe('Modal content');

    const scrollToSpy = vi.fn();
    viewport.element.scrollTo = scrollToSpy;
    wrapper.vm.scrollTo({ top: 24 });
    expect(scrollToSpy).toHaveBeenCalledWith({ top: 24 });
  });

  it('forbids raw div/pre .modal-scrollbar containers outside DialogBody.vue', () => {
    const vueFiles = collectVueFiles(SRC_DIR);
    const rawUsages = [];

    for (const filePath of vueFiles) {
      const rel = relative(WEB_ROOT, filePath).replace(/\\/g, '/');
      if (rel === 'src/components/ui/dialog/DialogBody.vue') continue;
      const content = readFileSync(filePath, 'utf8');
      if (/<(?:div|pre)\b[^>]*\bmodal-scrollbar\b/.test(content)) {
        rawUsages.push(rel);
      }
    }

    expect(rawUsages).toEqual([]);
  });
});

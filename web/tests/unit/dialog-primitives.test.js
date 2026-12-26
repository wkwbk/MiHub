import { readdirSync, readFileSync, statSync } from 'node:fs';
import { join, relative, resolve } from 'node:path';
import { describe, expect, it } from 'vitest';
import { mount } from '@vue/test-utils';
import { createI18n } from '@/i18n/index.js';
import { DialogBody, DialogCloseButton, DialogSection, DialogSubheader } from '@/components/ui/dialog/index.js';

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

describe('Dialog primitives and modal architecture guards', () => {
  it('renders DialogCloseButton with default i18n aria-label, custom ariaLabel, and click event', async () => {
    const i18n = createI18n({ initialLocale: 'zh-CN' });
    const wrapper = mount(DialogCloseButton, {
      global: { plugins: [i18n] },
    });

    const btn = wrapper.find('button');
    expect(btn.exists()).toBe(true);
    expect(btn.attributes('type')).toBe('button');
    expect(btn.attributes('aria-label')).toBe('关闭');

    await btn.trigger('click');
    expect(wrapper.emitted('click')).toHaveLength(1);

    const custom = mount(DialogCloseButton, {
      props: { ariaLabel: '关闭详情' },
      global: { plugins: [i18n] },
    });
    expect(custom.find('button').attributes('aria-label')).toBe('关闭详情');
  });

  it('renders DialogSubheader with data-slot and merged classes', () => {
    const wrapper = mount(DialogSubheader, {
      props: { class: 'px-1 flex gap-2' },
      slots: { default: '<span>Subheader</span>' },
    });

    expect(wrapper.attributes('data-slot')).toBe('dialog-subheader');
    expect(wrapper.classes()).toEqual(expect.arrayContaining(['shrink-0', 'pb-1.5', 'px-1', 'flex', 'gap-2']));
    expect(wrapper.text()).toBe('Subheader');
  });

  it('renders DialogSection with title prop, custom slots, padded vs flush body, and custom tag', () => {
    const padded = mount(DialogSection, {
      props: { title: 'Section A' },
      slots: { default: '<p>Body A</p>' },
    });

    expect(padded.element.tagName).toBe('DIV');
    expect(padded.attributes('data-slot')).toBe('dialog-section');
    expect(padded.classes()).toContain('bezel-section-raw');
    expect(padded.get('[data-slot="dialog-section-header"]').text()).toBe('Section A');
    expect(padded.get('[data-slot="dialog-section-body"]').classes()).toEqual(
      expect.arrayContaining(['p-3.5', 'sm:p-4']),
    );
    expect(padded.get('[data-slot="dialog-section-body"]').text()).toBe('Body A');

    const flushCustom = mount(DialogSection, {
      props: { as: 'section', flush: true },
      slots: {
        title: '<span>Custom Title</span>',
        actions: '<button type="button">Copy</button>',
        default: '<div class="flush-list">Rows</div>',
      },
    });

    expect(flushCustom.element.tagName).toBe('SECTION');
    expect(flushCustom.find('[data-slot="dialog-section-body"]').exists()).toBe(false);
    expect(flushCustom.get('[data-slot="dialog-section-header"]').text()).toContain('Custom Title');
    expect(flushCustom.get('[data-slot="dialog-section-header"]').text()).toContain('Copy');
    expect(flushCustom.get('.flush-list').text()).toBe('Rows');
  });

  it('renders DialogBody flush with p-0 instead of default body padding', () => {
    const wrapper = mount(DialogBody, {
      props: { flush: true },
      slots: { default: '<div>Flush</div>' },
    });

    const viewport = wrapper.get('[data-slot="scroll-area-viewport"]');
    const contentEl = viewport.find('.p-0');
    expect(contentEl.exists()).toBe(true);
    expect(contentEl.classes()).not.toContain('px-4');
    expect(contentEl.text()).toBe('Flush');
  });

  it('forbids show-close-button, hardcoded header X close buttons, and hardcoded modal section header bars across src/**/*.vue', () => {
    const vueFiles = collectVueFiles(SRC_DIR);
    const showCloseButtonHits = [];
    const hardcodedCloseHits = [];
    const hardcodedSectionHeaderHits = [];

    const modalSectionBarUsers = new Set([
      'src/components/agents/modals/inbound-editor/InboundSniffingAdvancedTab.vue',
      'src/components/modals/ProfileModal/ProfileForm.vue',
    ]);

    for (const filePath of vueFiles) {
      const rel = relative(WEB_ROOT, filePath).replaceAll('\\', '/');
      if (rel.startsWith('src/components/ui/dialog/')) continue;
      const content = readFileSync(filePath, 'utf8');

      if (/show-close-button/.test(content)) {
        showCloseButtonHits.push(rel);
      }

      for (const headerMatch of content.matchAll(/<DialogHeader\b[^>]*>([\s\S]*?)<\/DialogHeader>/g)) {
        if (/<button\b[\s\S]*?<X\b[^>]*\/>[\s\S]*?<\/button>/.test(headerMatch[1])) {
          hardcodedCloseHits.push(rel);
          break;
        }
      }

      const isDialogFile = /<Dialog\b/.test(content) || modalSectionBarUsers.has(rel);
      if (isDialogFile && /bg-inset\/40\s+border-b\s+border-line-subtle/.test(content)) {
        hardcodedSectionHeaderHits.push(rel);
      }
    }

    expect(showCloseButtonHits).toEqual([]);
    expect(hardcodedCloseHits).toEqual([]);
    expect(hardcodedSectionHeaderHits).toEqual([]);
  });
});

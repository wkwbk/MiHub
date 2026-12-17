import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';
import { mount } from '@vue/test-utils';
import { Input } from '@/components/ui/input/index.js';
import { Textarea } from '@/components/ui/textarea/index.js';
import LineNumberTextarea from '@/components/ui/LineNumberTextarea.vue';
import TagInput from '@/components/ui/TagInput.vue';
import { createI18n } from '@/i18n/index.js';

describe('spellcheck disabled globally and on shared inputs', () => {
  it('sets spellcheck="false" on the root html element in index.html', () => {
    const indexHtml = readFileSync(resolve(process.cwd(), 'index.html'), 'utf8');
    expect(indexHtml).toMatch(/<html\b[^>]*\bspellcheck="false"/i);
  });

  it('disables spellcheck by default on Input, Textarea, LineNumberTextarea, and TagInput', () => {
    const inputWrapper = mount(Input, {
      props: { modelValue: 'edgetunnel' },
    });
    expect(inputWrapper.find('input').attributes('spellcheck')).toBe('false');

    const textareaWrapper = mount(Textarea, {
      props: { modelValue: 'custom header' },
    });
    expect(textareaWrapper.find('textarea').attributes('spellcheck')).toBe('false');

    const lineTextareaWrapper = mount(LineNumberTextarea, {
      props: { modelValue: 'vless://example' },
    });
    expect(lineTextareaWrapper.find('textarea').attributes('spellcheck')).toBe('false');

    const tagWrapper = mount(TagInput, {
      props: { modelValue: ['EDT'], suggestions: ['EDT'] },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
      },
    });
    expect(tagWrapper.find('input[role="combobox"]').attributes('spellcheck')).toBe('false');
  });

  it('allows explicit spellcheck="true" override on Input and Textarea', () => {
    const inputWrapper = mount(Input, {
      attrs: { spellcheck: 'true' },
    });
    expect(inputWrapper.find('input').attributes('spellcheck')).toBe('true');

    const textareaWrapper = mount(Textarea, {
      attrs: { spellcheck: 'true' },
    });
    expect(textareaWrapper.find('textarea').attributes('spellcheck')).toBe('true');
  });
});

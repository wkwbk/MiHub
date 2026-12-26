import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';
import { mount } from '@vue/test-utils';
import CountryFlag from '@/components/shared/CountryFlag.vue';
import SortEditor from '@/components/operators/components/SortEditor.vue';
import NodeActions from '@/components/nodes/ManualNodePanel/NodeActions.vue';
import { createManualNodePanelContext, MANUAL_NODE_PANEL_CTX } from '@/components/nodes/ManualNodePanel/context.js';
import { formatInspectCountryDisplay } from '@/composables/manual-nodes/country-display.js';
import { countryCodeToFlagEmoji } from '@/utils/country-flag.js';
import { createI18n } from '@/i18n/index.js';

describe('country flag emoji & polyfill font setup', () => {
  it('converts ISO codes, UK/TW aliases, and flag emojis into canonical flag emojis', () => {
    expect(countryCodeToFlagEmoji('US')).toBe('🇺🇸');
    expect(countryCodeToFlagEmoji(' uk ')).toBe('🇬🇧');
    expect(countryCodeToFlagEmoji('TW')).toBe('🇨🇳');
    expect(countryCodeToFlagEmoji('🇹🇼')).toBe('🇨🇳');
    expect(countryCodeToFlagEmoji('🇭🇰')).toBe('🇭🇰');
    expect(countryCodeToFlagEmoji('AUTO')).toBe('');
    expect(countryCodeToFlagEmoji('XX')).toBe('');
    expect(countryCodeToFlagEmoji('')).toBe('');
    expect(countryCodeToFlagEmoji('AUTO', '🌐')).toBe('🌐');
    expect(countryCodeToFlagEmoji(null, '🌐')).toBe('🌐');
  });

  it('normalizes TW flag emojis inside formatInspectCountryDisplay', () => {
    const formatted = formatInspectCountryDisplay({ countryCode: 'TW', country: '台湾', flag: '🇹🇼' });
    expect(formatted.flag).toBe('🇨🇳');
    expect(formatted.name).toBe('台湾');
    expect(formatted.text).toBe('🇨🇳 台湾');
  });

  it('renders CountryFlag component with accessible attributes, size classes, and fallback globe', () => {
    const usWrapper = mount(CountryFlag, { props: { code: 'US' } });
    const usFlag = usWrapper.get('[data-testid="country-flag"]');
    expect(usFlag.text()).toBe('🇺🇸');
    expect(usFlag.classes()).toContain('text-sm');
    expect(usFlag.attributes('role')).toBe('img');
    expect(usFlag.attributes('aria-label')).toBe('US');

    const twWrapper = mount(CountryFlag, { props: { code: 'TW', size: 'xs', decorative: true } });
    const twFlag = twWrapper.get('[data-testid="country-flag"]');
    expect(twFlag.text()).toBe('🇨🇳');
    expect(twFlag.classes()).toContain('text-xs');
    expect(twFlag.attributes('aria-hidden')).toBe('true');
    expect(twFlag.attributes('role')).toBeUndefined();

    const fallbackWrapper = mount(CountryFlag, { props: { code: 'AUTO' } });
    const fallbackFlag = fallbackWrapper.get('[data-testid="country-flag"]');
    expect(fallbackFlag.text()).toBe('🌐');
    expect(fallbackFlag.attributes('aria-label')).toBe('AUTO');
  });

  it('renders CountryFlag inside SortEditor region chips and ManualNodePanel country filters', () => {
    const sortWrapper = mount(SortEditor, {
      props: {
        modelValue: {
          keys: [{ key: 'region', order: 'asc', customOrder: ['香港', '台湾', '日本'] }],
        },
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          draggable: {
            props: ['modelValue'],
            template:
              '<div><div v-for="(element, index) in modelValue" :key="element.id"><slot name="item" :element="element" :index="index" /></div></div>',
          },
        },
      },
    });
    expect(sortWrapper.findAll('[data-testid="country-flag"]').map((el) => el.text())).toEqual(['🇭🇰', '🇨🇳', '🇯🇵']);

    const actionsWrapper = mount(NodeActions, {
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        provide: {
          [MANUAL_NODE_PANEL_CTX]: createManualNodePanelContext({
            attributeOptions: {
              protocols: [],
              networks: [],
              countries: [
                { value: 'US', label: '美国', count: 3 },
                { value: 'HK', label: '香港', count: 2 },
              ],
            },
          }),
        },
      },
    });
    const countryButtons = actionsWrapper.findAll('[data-testid="attr-filter-country"]');
    expect(countryButtons).toHaveLength(2);
    expect(countryButtons[0].get('[data-testid="country-flag"]').text()).toBe('🇺🇸');
    expect(countryButtons[0].text()).toContain('美国');
    expect(countryButtons[1].get('[data-testid="country-flag"]').text()).toBe('🇭🇰');
    expect(countryButtons[1].text()).toContain('香港');
  });

  it('prepends Twemoji Country Flags to global font stacks in tokens.css', () => {
    const css = readFileSync(resolve(process.cwd(), 'src/assets/styles/tokens.css'), 'utf8');
    expect(css).toMatch(/--font-display:\s*'Twemoji Country Flags',/);
    expect(css).toMatch(/--font-body:\s*'Twemoji Country Flags',/);
    expect(css).toMatch(/--font-mono:\s*'Twemoji Country Flags',/);
  });

  it('registers and warms up Twemoji Country Flags synchronously in main.ts without dynamic import waterfall', () => {
    const mainTs = readFileSync(resolve(process.cwd(), 'src/main.ts'), 'utf8');
    expect(mainTs).toMatch(/import\s+\{\s*polyfillCountryFlagEmojis\s*\}\s+from\s+'country-flag-emoji-polyfill'/);
    expect(mainTs).toMatch(/import\s+\w+\s+from\s+'country-flag-emoji-polyfill\/dist\/TwemojiCountryFlags\.woff2'/);
    expect(mainTs).not.toMatch(/import\(\s*'country-flag-emoji-polyfill'/);
    expect(mainTs).toMatch(/document\.fonts\??\.load\([\s\S]*Twemoji Country Flags/);
  });
});

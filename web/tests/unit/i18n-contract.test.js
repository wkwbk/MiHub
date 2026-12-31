import { beforeEach, describe, expect, it } from 'vitest';
import { mount } from '@vue/test-utils';
import { nextTick } from 'vue';
import {
  createI18n,
  DEFAULT_LOCALE,
  detectInitialLocale,
  ensureAdminLocaleLoaded,
  hasStoredLocale,
  i18n,
  registerLocaleMessages,
  setLocale,
  SUPPORTED_LOCALES,
  t,
} from '@/i18n/index.js';
import LanguageSwitcher from '@/components/layout/LanguageSwitcher.vue';

const routerLinkStub = {
  props: ['to'],
  template: '<a><slot /></a>',
};

beforeEach(() => {
  localStorage.clear();
  setLocale(DEFAULT_LOCALE);
});

describe('MiHub i18n contract', () => {
  it('ships Simplified Chinese and English locale metadata', () => {
    expect(DEFAULT_LOCALE).toBe('zh-CN');
    expect(SUPPORTED_LOCALES.map((item) => item.code)).toEqual(['zh-CN', 'en-US']);
    expect(t('nav.dashboard')).toBe('仪表盘');
    expect(t('nav.dashboard', {}, 'en-US')).toBe('Dashboard');
  });

  it('falls back to the key when a translation is missing', () => {
    expect(t('missing.translation.key', {}, 'en-US')).toBe('missing.translation.key');
  });

  it('translates dashboard header strings used by the traditional dashboard', () => {
    expect(t('dashboard.title', {}, 'zh-CN')).toBe('仪表盘');
    expect(t('dashboard.health.title', {}, 'zh-CN')).not.toBe('dashboard.health.title');
    expect(t('dashboard.title', {}, 'en-US')).toBe('Dashboard');
    expect(t('dashboard.health.title', {}, 'en-US')).not.toBe('dashboard.health.title');
  });

  it('detects locale from persisted preference before browser language', () => {
    localStorage.setItem('mihub:locale', 'en-US');
    expect(detectInitialLocale(['zh-CN'])).toBe('en-US');
  });

  it('normalizes unsupported locales to the default language', () => {
    expect(detectInitialLocale(['fr-FR'])).toBe(DEFAULT_LOCALE);
  });

  it('respects browser language priority instead of skipping the default Chinese locale', () => {
    localStorage.clear();
    expect(detectInitialLocale(['zh-CN', 'en-US', 'en'])).toBe('zh-CN');
    expect(detectInitialLocale(['en-US', 'zh-CN'])).toBe('en-US');
    expect(detectInitialLocale(['fr-FR', 'en-GB'])).toBe('en-US');
  });

  it('installs a global translator and reactive locale switcher', async () => {
    const appI18n = createI18n({ initialLocale: 'zh-CN' });
    const wrapper = mount(LanguageSwitcher, {
      global: {
        plugins: [appI18n],
        stubs: { RouterLink: routerLinkStub },
      },
    });

    // Language switcher is now an icon button (not a <select>).
    // The button has no visible text — locale info is in title/aria-label.
    const button = wrapper.get('button');
    expect(button.attributes('aria-label')).toContain('English');

    await button.trigger('click');
    await nextTick();

    expect(appI18n.locale.value).toBe('en-US');
    expect(localStorage.getItem('mihub:locale')).toBe('en-US');
    // After toggling to en-US the button title switches to Chinese.
    expect(button.attributes('aria-label')).toContain('中文');
  });

  it('reports whether a visitor has an explicit stored locale preference', () => {
    localStorage.clear();
    expect(hasStoredLocale()).toBe(false);

    setLocale('en-US');
    expect(hasStoredLocale()).toBe(true);

    localStorage.clear();
    expect(hasStoredLocale()).toBe(false);
  });

  it('exposes the shared singleton for non-component code', () => {
    setLocale('en-US');
    expect(i18n.locale.value).toBe('en-US');
    expect(t('actions.logout')).toBe('Log out');
  });

  it('defines every static t() key referenced in src for both zh-CN and en-US', async () => {
    const fs = await import('node:fs');
    const path = await import('node:path');
    const { default: zhCN } = await import('@/i18n/locales/zh-CN.js');
    const { default: enUS } = await import('@/i18n/locales/en-US.js');

    const flatten = (obj, prefix = '', out = new Set()) => {
      for (const [k, v] of Object.entries(obj)) {
        const key = prefix ? `${prefix}.${k}` : k;
        if (v && typeof v === 'object' && !Array.isArray(v)) flatten(v, key, out);
        else out.add(key);
      }
      return out;
    };

    const zhKeys = flatten(zhCN);
    const enKeys = flatten(enUS);
    const missing = [];
    const walk = (dir) => {
      for (const ent of fs.readdirSync(dir, { withFileTypes: true })) {
        const full = path.join(dir, ent.name);
        if (ent.isDirectory()) walk(full);
        else if (/\.(vue|ts|js)$/.test(ent.name)) {
          const text = fs.readFileSync(full, 'utf8');
          const re = /\bt\(\s*['"]([a-zA-Z0-9_]+\.[a-zA-Z0-9_.]+)['"]/g;
          let m;
          while ((m = re.exec(text))) {
            const key = m[1];
            if (!zhKeys.has(key) || !enKeys.has(key)) {
              missing.push(`${path.relative('src', full)} -> ${key}`);
            }
          }
        }
      }
    };
    walk('src');
    expect(missing).toEqual([]);

    // Parity & orphan-key guard: every locale leaf key must exist in both languages and be referenced in src/.
    expect([...zhKeys].filter((k) => !enKeys.has(k))).toEqual([]);
    expect([...enKeys].filter((k) => !zhKeys.has(k))).toEqual([]);

    const dynamicPrefixes = [
      'batchRename.presets.',
      'resourceBatchRename.presets.',
      'subscriptions.ruleTag.',
      'operators.',
      'clientCompat.reasons.',
    ];
    const srcCorpus = [];
    const collectSrc = (dir) => {
      for (const ent of fs.readdirSync(dir, { withFileTypes: true })) {
        const full = path.join(dir, ent.name);
        if (ent.isDirectory()) {
          if (!full.endsWith(path.join('i18n', 'locales'))) collectSrc(full);
        } else if (/\.(vue|ts|js)$/.test(ent.name)) {
          srcCorpus.push(fs.readFileSync(full, 'utf8'));
        }
      }
    };
    collectSrc('src');
    const corpus = srcCorpus.join('\n');
    const orphans = [...zhKeys].filter((k) => !corpus.includes(k) && !dynamicPrefixes.some((p) => k.startsWith(p)));
    expect(orphans).toEqual([]);
  });

  it('keeps public and admin locale partitions symmetric between zh-CN and en-US and lazy-loads en-US admin keys', async () => {
    const { default: zhPublic } = await import('@/i18n/locales/zh-CN-public.js');
    const { default: zhAdmin } = await import('@/i18n/locales/zh-CN-admin.js');
    const { default: enPublic } = await import('@/i18n/locales/en-US-public.js');
    const { default: enAdmin } = await import('@/i18n/locales/en-US-admin.js');
    const { default: enAll } = await import('@/i18n/locales/en-US.js');

    const flatten = (obj, prefix = '', out = new Set()) => {
      for (const [k, v] of Object.entries(obj)) {
        const key = prefix ? `${prefix}.${k}` : k;
        if (v && typeof v === 'object' && !Array.isArray(v)) flatten(v, key, out);
        else out.add(key);
      }
      return out;
    };

    const zhPubKeys = flatten(zhPublic);
    const enPubKeys = flatten(enPublic);
    const zhAdmKeys = flatten(zhAdmin);
    const enAdmKeys = flatten(enAdmin);

    expect([...zhPubKeys].filter((k) => !enPubKeys.has(k))).toEqual([]);
    expect([...enPubKeys].filter((k) => !zhPubKeys.has(k))).toEqual([]);
    expect([...zhAdmKeys].filter((k) => !enAdmKeys.has(k))).toEqual([]);
    expect([...enAdmKeys].filter((k) => !zhAdmKeys.has(k))).toEqual([]);

    registerLocaleMessages('en-US', enPublic);
    setLocale('en-US');
    expect(t('app.home', {}, 'en-US')).toBe('Home');
    await ensureAdminLocaleLoaded('en-US');
    expect(t('members.title', {}, 'en-US')).toBe('Subscription Links');
    registerLocaleMessages('en-US', enAll);
  });
});

import { readdirSync, readFileSync, statSync } from 'node:fs';
import { extname, join, relative, resolve } from 'node:path';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { defineComponent, h } from 'vue';
import { mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import TabSkeleton, { resetTabSkeletonRevealState } from '@/components/ui/TabSkeleton.vue';
import ManualNodePanel from '@/components/nodes/ManualNodePanel.vue';
import { createManualNodePanelContext, MANUAL_NODE_PANEL_CTX } from '@/components/nodes/ManualNodePanel/context.js';
import { createI18n } from '@/i18n/index.js';
import { defineAsyncPanel } from '@/utils/async-panel.js';

const ALL_VARIANTS = ['overview', 'analytics', 'logs', 'cards', 'table', 'settings'];
const SRC_DIR = resolve(__dirname, '../../src');
const ALLOWED_TAB_SKELETON_ATTRS = new Set([
  'variant',
  'columns',
  'filter-rows',
  'filterRows',
  'show-subbar',
  'showSubbar',
  'show-toolbar',
  'showToolbar',
  'label',
  'immediate',
  'v-if',
  'v-else-if',
  'v-else',
  'key',
  'class',
  'data-testid',
]);

function collectVueFiles(dir) {
  const results = [];
  for (const entry of readdirSync(dir)) {
    const fullPath = join(dir, entry);
    const stat = statSync(fullPath);
    if (stat.isDirectory()) {
      results.push(...collectVueFiles(fullPath));
    } else if (extname(fullPath) === '.vue') {
      results.push(fullPath);
    }
  }
  return results;
}

function parseTagAttributes(attrSource) {
  const attrs = [];
  let i = 0;
  while (i < attrSource.length) {
    while (i < attrSource.length && /\s/.test(attrSource[i])) i += 1;
    if (i >= attrSource.length) break;
    const start = i;
    while (i < attrSource.length && !/[\s=]/.test(attrSource[i])) i += 1;
    const rawName = attrSource.slice(start, i);
    const normalizedName = rawName.startsWith(':')
      ? rawName.slice(1)
      : rawName.startsWith('v-bind:')
        ? rawName.slice(7)
        : rawName;
    if (normalizedName) attrs.push(normalizedName);
    while (i < attrSource.length && /\s/.test(attrSource[i])) i += 1;
    if (attrSource[i] === '=') {
      i += 1;
      while (i < attrSource.length && /\s/.test(attrSource[i])) i += 1;
      const quote = attrSource[i];
      if (quote === '"' || quote === "'") {
        i += 1;
        while (i < attrSource.length && attrSource[i] !== quote) i += 1;
        i += 1;
      } else {
        while (i < attrSource.length && !/\s/.test(attrSource[i])) i += 1;
      }
    }
  }
  return attrs;
}

describe('TabSkeleton & unified full-page workspace skeletons', () => {
  beforeEach(() => {
    resetTabSkeletonRevealState();
  });

  afterEach(() => {
    vi.useRealTimers();
    resetTabSkeletonRevealState();
  });

  it.each(ALL_VARIANTS)('renders %s variant with skeleton blocks and without spinners', (variant) => {
    const wrapper = mount(TabSkeleton, {
      props: {
        variant,
        label: '正在加载...',
      },
    });

    expect(wrapper.attributes('role')).toBe('status');
    expect(wrapper.attributes('data-skeleton-variant')).toBe(variant);
    expect(wrapper.findAll('[data-slot="skeleton"]').length).toBeGreaterThan(0);
    expect(wrapper.find('.animate-spin').exists()).toBe(false);
    expect(wrapper.text()).toContain('正在加载...');
    wrapper.unmount();
  });

  it('supports parametric 2-column and 3-column card layouts with configurable filterRows', () => {
    const twoColWrapper = mount(TabSkeleton, {
      props: { variant: 'cards', columns: 2, filterRows: 1 },
    });
    expect(twoColWrapper.find('.md\\:grid-cols-2').exists()).toBe(true);
    expect(twoColWrapper.find('.xl\\:grid-cols-3').exists()).toBe(false);
    expect(twoColWrapper.findAll('.bezel-card-filter-tray > div:not([data-slot="skeleton"])')).toHaveLength(1);
    twoColWrapper.unmount();

    const threeColWrapper = mount(TabSkeleton, {
      props: { variant: 'cards', columns: 3, filterRows: 2 },
    });
    expect(threeColWrapper.find('.xl\\:grid-cols-3').exists()).toBe(true);
    expect(threeColWrapper.findAll('.bezel-card-filter-tray > div:not([data-slot="skeleton"])')).toHaveLength(2);
    threeColWrapper.unmount();
  });

  it('forwards skeleton variant, columns, and filterRows through defineAsyncPanel loading fallback', async () => {
    const AsyncCards = defineAsyncPanel(() => new Promise(() => {}), {
      skeleton: 'cards',
      columns: 3,
      filterRows: 2,
    });
    const Host = defineComponent({
      render: () => h(AsyncCards),
    });

    const wrapper = mount(Host, {
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
      },
    });
    await wrapper.vm.$nextTick();

    const fallback = wrapper.get('[data-testid="async-panel-loading"]');
    expect(fallback.attributes('data-skeleton-variant')).toBe('cards');
    expect(fallback.find('.xl\\:grid-cols-3').exists()).toBe(true);
    expect(fallback.findAll('.bezel-card-filter-tray > div:not([data-slot="skeleton"])')).toHaveLength(2);
    expect(fallback.find('.animate-spin').exists()).toBe(false);
    wrapper.unmount();
  });

  it('renders full-page cards skeleton in ManualNodePanel during initial loading', () => {
    const pinia = createPinia();
    setActivePinia(pinia);

    const wrapper = mount(ManualNodePanel, {
      global: {
        plugins: [pinia, createI18n({ initialLocale: 'zh-CN' })],
        provide: {
          [MANUAL_NODE_PANEL_CTX]: createManualNodePanelContext({
            isInitialLoading: true,
            manualNodes: [],
            paginatedNodes: [],
          }),
        },
      },
    });

    const loader = wrapper.get('[data-testid="manual-nodes-initial-loading"]');
    expect(loader.attributes('data-skeleton-variant')).toBe('cards');
    expect(loader.find('.xl\\:grid-cols-3').exists()).toBe(true);
    expect(loader.findAll('.bezel-card-filter-tray > div:not([data-slot="skeleton"])')).toHaveLength(2);
    expect(wrapper.find('[data-testid="manual-node-search"]').exists()).toBe(false);
    wrapper.unmount();
  });

  it('applies 200ms delayed reveal by default and omits it when immediate is true', () => {
    const delayed = mount(TabSkeleton, { props: { variant: 'cards' } });
    expect(delayed.classes()).toContain('tab-skeleton-delayed');
    expect(delayed.attributes('style')).toContain('--tab-skeleton-delay: 200ms');
    delayed.unmount();

    const immediate = mount(TabSkeleton, { props: { variant: 'cards', immediate: true } });
    expect(immediate.classes()).not.toContain('tab-skeleton-delayed');
    expect(immediate.attributes('style')).toBeUndefined();
    immediate.unmount();
  });

  it('hands off remaining delay seamlessly within 80ms and skips delay after full reveal', () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date('2026-12-26T10:00:00.000Z'));

    // First skeleton (e.g. async chunk loading) starts at t = 0 with 200ms delay
    const first = mount(TabSkeleton, { props: { variant: 'cards' } });
    expect(first.classes()).toContain('tab-skeleton-delayed');
    expect(first.attributes('style')).toContain('--tab-skeleton-delay: 200ms');

    // Resolves and hands off to panel data skeleton at t = 50ms -> remaining 150ms (no doubled 400ms)
    vi.advanceTimersByTime(50);
    first.unmount();
    const second = mount(TabSkeleton, { props: { variant: 'cards' } });
    expect(second.classes()).toContain('tab-skeleton-delayed');
    expect(second.attributes('style')).toContain('--tab-skeleton-delay: 150ms');

    // Handoff at t = 400ms (past 200 + 180 = 380ms fade-in) -> immediately visible with zero blink
    vi.advanceTimersByTime(350);
    second.unmount();
    const third = mount(TabSkeleton, { props: { variant: 'cards' } });
    expect(third.classes()).not.toContain('tab-skeleton-delayed');
    expect(third.attributes('style')).toBeUndefined();

    // Waiting > 80ms after unmount starts a fresh 200ms reveal sequence
    third.unmount();
    vi.advanceTimersByTime(100);
    const fresh = mount(TabSkeleton, { props: { variant: 'cards' } });
    expect(fresh.classes()).toContain('tab-skeleton-delayed');
    expect(fresh.attributes('style')).toContain('--tab-skeleton-delay: 200ms');
    fresh.unmount();
  });

  it('supports showSubbar and showToolbar flags on variant="logs"', () => {
    const fullLogs = mount(TabSkeleton, {
      props: { variant: 'logs' },
    });
    expect(fullLogs.findAll('.bezel-card')).toHaveLength(3);
    fullLogs.unmount();

    const noSubbar = mount(TabSkeleton, {
      props: { variant: 'logs', showSubbar: false },
    });
    expect(noSubbar.findAll('.bezel-card')).toHaveLength(2);
    noSubbar.unmount();

    const listOnly = mount(TabSkeleton, {
      props: { variant: 'logs', showSubbar: false, showToolbar: false },
    });
    expect(listOnly.findAll('.bezel-card')).toHaveLength(1);
    listOnly.unmount();
  });

  it('uses only declared props and never nests TabSkeleton inside .bezel-card-inner across Vue SFCs', () => {
    const voidTags = new Set([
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
      'source',
      'track',
      'wbr',
    ]);
    const propViolations = [];
    const nestingViolations = [];

    for (const filePath of collectVueFiles(SRC_DIR)) {
      const source = readFileSync(filePath, 'utf8');
      const templateStart = source.indexOf('<template>');
      const templateEnd = source.lastIndexOf('</template>');
      if (templateStart === -1 || templateEnd === -1) continue;

      const template = source.slice(templateStart + '<template>'.length, templateEnd).replace(/<!--[\s\S]*?-->/g, '');
      const stack = [];
      let i = 0;

      while (i < template.length) {
        const lt = template.indexOf('<', i);
        if (lt === -1) break;
        if (template[lt + 1] === '/') {
          const gt = template.indexOf('>', lt + 2);
          if (gt === -1) break;
          stack.pop();
          i = gt + 1;
          continue;
        }

        const nameMatch = template.slice(lt + 1).match(/^([A-Za-z][A-Za-z0-9-]*)/);
        if (!nameMatch) {
          i = lt + 1;
          continue;
        }
        const tagName = nameMatch[1];
        let cursor = lt + 1 + tagName.length;
        let quote = null;
        while (cursor < template.length) {
          const ch = template[cursor];
          if (quote) {
            if (ch === quote) quote = null;
          } else if (ch === '"' || ch === "'") {
            quote = ch;
          } else if (ch === '>') {
            break;
          }
          cursor += 1;
        }
        if (cursor >= template.length) break;

        const rawTagBody = template.slice(lt + 1 + tagName.length, cursor);
        const selfClosing = rawTagBody.trimEnd().endsWith('/') || voidTags.has(tagName.toLowerCase());
        const cleanBody = selfClosing ? rawTagBody.replace(/\/\s*$/, '') : rawTagBody;
        const relPath = relative(SRC_DIR, filePath);

        if (tagName === 'TabSkeleton') {
          for (const attr of parseTagAttributes(cleanBody)) {
            if (!ALLOWED_TAB_SKELETON_ATTRS.has(attr)) {
              propViolations.push(`${relPath}: undeclared prop/attr "${attr}"`);
            }
          }
          if (stack.some((frame) => frame.isBezelCardInner)) {
            nestingViolations.push(`${relPath}: <TabSkeleton> nested inside .bezel-card-inner`);
          }
        }

        if (!selfClosing) {
          const classMatch = cleanBody.match(/\bclass\s*=\s*(?:"([^"]*)"|'([^']*)')/);
          const classText = classMatch ? classMatch[1] || classMatch[2] || '' : '';
          stack.push({
            tagName,
            isBezelCardInner: /\bbezel-card-inner\b/.test(classText),
          });
        }
        i = cursor + 1;
      }
    }

    expect(propViolations).toEqual([]);
    expect(nestingViolations).toEqual([]);
  });
});

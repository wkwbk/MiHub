import { describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import OperatorChain from '@/components/operators/OperatorChain.vue';
import FilterEditor from '@/components/operators/components/FilterEditor.vue';
import SortEditor from '@/components/operators/components/SortEditor.vue';
import SetPropertyEditor from '@/components/operators/components/SetPropertyEditor.vue';
import ResolveDomainEditor from '@/components/operators/components/ResolveDomainEditor.vue';
import OperatorDiffModal from '@/components/modals/OperatorDiffModal.vue';
import { Dialog, DialogContent, DialogTitle } from '@/components/ui/dialog/index.js';
import { buttonVariants } from '@/components/ui/button/index.js';
import { createI18n } from '@/i18n/index.js';
import type { OperatorRule, OperatorTraceResult } from '@/core/types.js';

const mockPreviewOperators = vi.fn();

vi.mock('@/lib/api/resources.js', () => ({
  previewOperators: (...args: unknown[]) => mockPreviewOperators(...args),
}));

const makeGlobal = (locale: 'zh-CN' | 'en-US' = 'en-US') => ({
  plugins: [createI18n({ initialLocale: locale })],
  stubs: {
    Teleport: true,
    Popover: {
      props: { open: Boolean, modal: Boolean },
      emits: ['update:open'],
      template: '<div :data-popover-modal="String(modal)"><slot /></div>',
    },
    PopoverTrigger: { template: '<div><slot /></div>' },
    PopoverContent: { template: '<div data-slot="popover-content"><slot /></div>' },
    Dialog: {
      props: ['open'],
      template: '<div v-if="open" data-testid="dialog-root"><slot /></div>',
    },
    DialogContent: { template: '<div><slot /></div>' },
    DialogHeader: { template: '<div><slot /></div>' },
    DialogTitle: { template: '<h2><slot /></h2>' },
    draggable: {
      props: ['modelValue'],
      template:
        '<div><div v-for="(element, index) in modelValue" :key="element.id"><slot name="item" :element="element" :index="index" /></div></div>',
    },
  },
});

describe('OperatorChain presets, preview trigger, new editors and diff modal', () => {
  it('renders compact empty-state preset pills and applies preset on single click without duplicate preset button', async () => {
    const wrapper = mount(OperatorChain, {
      props: { modelValue: [], showPreview: true, title: 'Pipeline' },
      global: makeGlobal('en-US'),
    });

    expect(wrapper.find('[data-testid="operator-presets-btn"]').exists()).toBe(false);
    expect(wrapper.text()).toContain('Pipeline');
    await wrapper.find('[data-testid="empty-preset-clean_standard"]').trigger('click');
    const emitted = wrapper.emitted('update:modelValue') as OperatorRule[][][];
    expect(emitted).toHaveLength(1);
    expect(emitted[0][0].map((o) => o.type)).toEqual(['filter', 'dedup', 'rename', 'sort']);
  });

  it('renders inline add buttons (6 operators, no script), preset mode switch (append/replace), summaries, pause/resume toggle, and emits preview', async () => {
    const existing: OperatorRule[] = [
      {
        id: 'existing-1',
        type: 'dedup',
        enabled: true,
        params: { mode: 'serverPort', includeProtocol: true, prefer: { protocolOrder: ['vless'] } },
      },
      {
        id: 'existing-2',
        type: 'filter',
        enabled: true,
        params: {
          useless: { enabled: true },
          exclude: { enabled: true, rules: [{ pattern: 'Expired', flags: 'i' }] },
        },
      },
      {
        id: 'existing-3',
        type: 'sort',
        enabled: true,
        params: {
          keys: [{ key: 'region', order: 'asc', customOrder: ['香港', '台湾', '日本', '新加坡'] }],
        },
      },
    ];
    const wrapper = mount(OperatorChain, {
      props: { modelValue: existing, showPreview: true },
      global: makeGlobal('en-US'),
    });

    expect(buttonVariants()).not.toContain('tap-effect');
    expect(wrapper.find('[data-popover-modal="true"]').exists()).toBe(true);
    const text = wrapper.text();
    expect(text).toContain('VLESS');
    expect(text).toContain('Remove junk');
    expect(text).toContain('Exclude 1 regex');
    expect(text).toContain('Region: HK / TW / JP…');

    const summaries = wrapper.findAll('[data-testid="operator-card-summary"]');
    expect(summaries).toHaveLength(3);
    expect(summaries[0].text()).toBe('Server + port•VLESS');
    expect(summaries[1].text()).toBe('Remove junk•Exclude 1 regex');
    expect(summaries[2].text()).toBe('Region: HK / TW / JP…');
    expect(summaries[2].classes()).toContain('opacity-60');
    expect(wrapper.html()).not.toContain('border-line/70');
    expect(wrapper.html()).not.toContain('bg-inset/50');
    expect(wrapper.find('[data-testid="add-op-filter"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="add-op-rename"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="add-op-sort"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="add-op-dedup"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="add-op-set-property"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="add-op-resolve-domain"]').exists()).toBe(true);
    expect(text).not.toContain('Script execution');

    await wrapper.find('[data-testid="operator-diff-preview-btn"]').trigger('click');
    expect(wrapper.emitted('preview')).toHaveLength(1);

    // Pause/resume button toggles step 0
    await wrapper.find('[data-testid="operator-toggle-0"]').trigger('click');
    const afterToggle = wrapper.emitted('update:modelValue') as OperatorRule[][][];
    expect(afterToggle[0][0][0].enabled).toBe(false);

    // Append preset (default mode)
    await wrapper.find('[data-testid="preset-apply-relay_landing"]').trigger('click');
    expect(afterToggle[1][0]).toHaveLength(4);
    expect(afterToggle[1][0][0].id).toBe('existing-1');
    expect(afterToggle[1][0][3].type).toBe('set-property');

    // Switch preset mode to replace and apply preset
    await wrapper.find('[data-testid="preset-mode-replace"]').trigger('click');
    await wrapper.find('[data-testid="preset-apply-dns_resolve_fast"]').trigger('click');
    expect(afterToggle[2][0]).toHaveLength(1);
    expect(afterToggle[2][0][0].type).toBe('resolve-domain');
  });

  it('FilterEditor uses on-demand dimension pills, preserves useless toggle, and auto-seeds rule on enabling exclude', async () => {
    const wrapper = mount(FilterEditor, {
      props: { modelValue: { useless: { enabled: true } } },
      global: makeGlobal('en-US'),
    });

    expect(wrapper.text()).toContain('Automatically drops traffic info');
    expect(wrapper.findAll('input').length).toBe(0);

    await wrapper.find('[data-testid="filter-pill-exclude"]').trigger('click');
    const emitted = wrapper.emitted('update:modelValue') as Array<Array<Record<string, unknown>>>;
    expect(emitted).toHaveLength(1);
    expect(emitted[0][0].useless).toEqual({ enabled: true });
    expect(emitted[0][0].exclude).toEqual({
      enabled: true,
      rules: [{ pattern: '', flags: 'i' }],
    });
  });

  it('SortEditor uses cursor-move and pointer-events-none on flag/text inside draggable pills', () => {
    const wrapper = mount(SortEditor, {
      props: { modelValue: { keys: [{ key: 'region', order: 'asc', customOrder: ['香港', '日本'] }] } },
      global: makeGlobal('zh-CN'),
    });

    const movePill = wrapper.find('.cursor-move');
    expect(movePill.exists()).toBe(true);
    expect(wrapper.find('.cursor-grab').exists()).toBe(false);
    expect(movePill.find('[data-testid="country-flag"]').classes()).toContain('pointer-events-none');
    expect(movePill.findAll('span.pointer-events-none').length).toBeGreaterThanOrEqual(2);
  });

  it('DialogContent centers via inset-0 m-auto without subpixel translate(-50%)', async () => {
    mount(
      {
        components: { Dialog, DialogContent, DialogTitle },
        template: `
          <Dialog :open="true">
            <DialogContent :aria-describedby="undefined" data-testid="center-check">
              <DialogTitle>Check</DialogTitle>
            </DialogContent>
          </Dialog>
        `,
      },
      { attachTo: document.body },
    );
    await flushPromises();
    const el = document.body.querySelector('[data-testid="center-check"]');
    expect(el).not.toBeNull();
    expect(el?.className).toContain('inset-0');
    expect(el?.className).toContain('m-auto');
    expect(el?.className).not.toContain('translate-x-[-50%]');
    expect(el?.className).not.toContain('translate-y-[-50%]');
    document.body.innerHTML = '';
  });

  it('SetPropertyEditor emits updated fields when inputs change', async () => {
    const wrapper = mount(SetPropertyEditor, {
      props: { modelValue: { udp: 'keep', dialerProxy: '', interfaceName: '' } },
      global: makeGlobal('en-US'),
    });

    await wrapper.find('[data-testid="set-prop-dialer"]').setValue('Relay-A');
    const emitted = wrapper.emitted('update:modelValue') as Array<Array<Record<string, unknown>>>;
    expect(emitted.length).toBeGreaterThan(0);
    expect(emitted[emitted.length - 1][0].dialerProxy).toBe('Relay-A');

    await wrapper.find('[data-testid="set-prop-interface"]').setValue('eth0');
    expect(emitted[emitted.length - 1][0].interfaceName).toBe('eth0');
  });

  it('ResolveDomainEditor emits updated removeUnresolved switch', async () => {
    const wrapper = mount(ResolveDomainEditor, {
      props: { modelValue: { provider: 'auto', ipType: 'IPv4', removeUnresolved: false } },
      global: makeGlobal('en-US'),
    });

    const toggle = wrapper.find('[data-testid="resolve-domain-remove-unresolved"]');
    expect(toggle.exists()).toBe(true);
    await toggle.trigger('click');
    const emitted = wrapper.emitted('update:modelValue') as Array<Array<Record<string, unknown>>>;
    expect(emitted.length).toBeGreaterThan(0);
    expect(emitted[emitted.length - 1][0].removeUnresolved).toBe(true);
  });

  it('OperatorDiffModal renders trace summary, step funnel, and Kept/Changed/Removed tabs', async () => {
    const trace: OperatorTraceResult = {
      beforeCount: 3,
      afterCount: 2,
      removedCount: 1,
      renamedCount: 1,
      modifiedCount: 1,
      dedupedCount: 0,
      steps: [
        {
          stepIndex: 0,
          type: 'filter',
          enabled: true,
          beforeCount: 3,
          afterCount: 2,
          removedCount: 1,
          renamedCount: 0,
          modifiedCount: 0,
        },
        {
          stepIndex: 1,
          type: 'rename',
          enabled: true,
          beforeCount: 2,
          afterCount: 2,
          removedCount: 0,
          renamedCount: 1,
          modifiedCount: 0,
        },
      ],
      kept: [
        {
          originalIndex: 0,
          finalIndex: 0,
          originalName: 'HK Old',
          finalName: 'HK New',
          protocol: 'trojan',
          originalServer: 'hk.example.com',
          finalServer: '198.51.100.1',
          port: 443,
          region: 'HK',
          renamed: true,
          propertyChanged: true,
          changedProps: ['server', 'udp'],
        },
        {
          originalIndex: 1,
          finalIndex: 1,
          originalName: 'US Plain',
          finalName: 'US Plain',
          protocol: 'vless',
          originalServer: 'us.example.com',
          finalServer: 'us.example.com',
          port: 443,
          region: 'US',
          renamed: false,
          propertyChanged: false,
        },
      ],
      removed: [
        {
          originalIndex: 2,
          originalName: 'Expire Notice',
          protocol: 'ss',
          server: 'info.example.com',
          port: 443,
          region: '',
          stepIndex: 0,
          stepType: 'filter',
          reason: 'filtered',
        },
      ],
    };
    mockPreviewOperators.mockResolvedValueOnce(trace);

    const wrapper = mount(OperatorDiffModal, {
      props: {
        show: true,
        profileId: 'prof-1',
        operators: [],
      },
      global: makeGlobal('en-US'),
    });

    await flushPromises();

    expect(mockPreviewOperators).toHaveBeenCalledTimes(1);
    const bodyText = wrapper.text();
    expect(bodyText).toContain('Nodes');
    expect(bodyText).toContain('3');
    expect(bodyText).toContain('2');
    expect(bodyText).not.toContain('3 → 2');
    expect(bodyText).not.toContain('#1');
    expect(bodyText).toContain('HK Old');
    expect(bodyText).toContain('HK New');
    expect(bodyText).toContain('US Plain');
    expect(wrapper.find('[data-testid="diff-removed-count"]').classes()).toContain('text-rose-500');
    await wrapper.find('[data-testid="diff-close-btn"]').trigger('click');
    expect(wrapper.emitted('update:show')).toEqual([[false]]);

    await wrapper.find('[data-testid="diff-tab-changed"]').trigger('click');
    expect(wrapper.text()).toContain('HK New');
    expect(wrapper.text()).not.toContain('US Plain');

    await wrapper.find('[data-testid="diff-tab-removed"]').trigger('click');
    expect(wrapper.text()).toContain('Expire Notice');
    expect(wrapper.text()).not.toContain('HK New');
  });
});

import { beforeEach, describe, expect, it } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { createI18n } from '@/i18n/index.js';
import { buildBatchRenamePlan, extractRenameUpdates } from '@/composables/manual-nodes/batch-rename.js';
import ManualNodeBatchRenameModal from '@/components/modals/ManualNodeBatchRenameModal.vue';

const sampleNodes = [
  {
    id: 'n1',
    name: '🇭🇰 [Relay] HK-Node-Alpha',
    url: 'vless://11111111-1111-1111-1111-111111111111@hk1.example.com:443#HK-Node-Alpha',
    enabled: true,
    tags: ['专线'],
  },
  {
    id: 'n2',
    name: '🇺🇸 US-Node-Beta',
    url: 'trojan://secret@us1.example.com:443#US-Node-Beta',
    enabled: true,
    tags: ['美西'],
  },
  {
    id: 'n3',
    name: 'Custom-Edge',
    url: 'ss://YWVzLTEyOC1nY206cGFzcw==@jp1.example.com:8388#Custom-Edge',
    enabled: true,
    tags: [],
  },
];

describe('manual node batch rename', () => {
  beforeEach(() => {
    setActivePinia(createPinia());
  });

  it('applies rules mode with stripEmoji, regex capture replacement, prefix, and suffix', () => {
    const plan = buildBatchRenamePlan(sampleNodes.slice(0, 2), {
      mode: 'rules',
      rules: {
        stripEmoji: true,
        find: '^\\[(.*?)\\]\\s*',
        replace: '$1 | ',
        useRegex: true,
        prefix: '★ ',
        suffix: ' (VIP)',
      },
    });

    expect(plan.error).toBeNull();
    expect(plan.changedCount).toBe(2);
    expect(plan.items[0].newName).toBe('★ Relay | HK-Node-Alpha (VIP)');
    expect(plan.items[0].newUrl).toContain(`#${encodeURIComponent('★ Relay | HK-Node-Alpha (VIP)')}`);
    expect(plan.items[1].newName).toBe('★ US-Node-Beta (VIP)');
  });

  it('reports invalid or unsafe regex errors without throwing', () => {
    const invalidPlan = buildBatchRenamePlan(sampleNodes, {
      mode: 'rules',
      rules: { find: '[unclosed', useRegex: true },
    });
    expect(invalidPlan.error).toBe('INVALID_REGEX');
    expect(invalidPlan.changedCount).toBe(0);
    expect(extractRenameUpdates(invalidPlan)).toEqual([]);

    const unsafePlan = buildBatchRenamePlan(sampleNodes, {
      mode: 'rules',
      rules: { find: '(a+)+$', useRegex: true },
    });
    expect(unsafePlan.error).toBe('UNSAFE_REGEX');
    expect(unsafePlan.changedCount).toBe(0);
  });

  it('applies template mode using node metadata and inspectMap fallback', () => {
    const plan = buildBatchRenamePlan(sampleNodes, {
      mode: 'template',
      template: {
        template: '{emoji}{region}-{PROTOCOL}-{index:2}',
        indexStart: 1,
        indexScope: 'regionProtocol',
        enableEmoji: true,
      },
      inspectMap: {
        n3: { countryCode: 'JP', country: '日本', flag: '🇯🇵' },
      },
    });

    expect(plan.error).toBeNull();
    expect(plan.items[0].newName).toBe('🇭🇰 HK-VLESS-01');
    expect(plan.items[1].newName).toBe('🇺🇸 US-TROJAN-01');
    expect(plan.items[2].newName).toBe('🇯🇵 JP-SS-01');
  });

  it('keeps emoji consistent with inspected countryCode, handles relay nodes, and detects wireguard protocol', () => {
    const edgeNodes = [
      {
        id: 'ie1',
        name: 'US美国(mibei77.com)',
        url: 'vless://11111111-1111-1111-1111-111111111111@ie.example.com:443#US',
        enabled: true,
        tags: [],
      },
      {
        id: 'wg1',
        name: 'US美国(mibei77.com)',
        url: 'wireguard://privkey@188.114.97.6:7281?publickey=pubkey#US',
        enabled: true,
        tags: [],
      },
      {
        id: 'relay1',
        name: '香港中转 01',
        url: 'vless://22222222-2222-2222-2222-222222222222@cn-entry.example.com:443#HK',
        enabled: true,
        tags: [],
      },
    ];

    const plan = buildBatchRenamePlan(edgeNodes, {
      mode: 'template',
      template: {
        template: '{emoji}{region}-{PROTOCOL}-{index:2}',
        indexStart: 1,
        indexScope: 'regionProtocol',
        enableEmoji: true,
      },
      inspectMap: {
        ie1: { countryCode: 'IE', country: 'Ireland' },
        wg1: { countryCode: 'CA', country: 'Canada', flag: '🇨🇦' },
        relay1: { countryCode: 'CN', country: 'China', isRelay: true },
      },
    });

    expect(plan.items[0].newName).toBe('🇮🇪 IE-VLESS-01');
    expect(plan.items[1].newName).toBe('🇨🇦 CA-WIREGUARD-01');
    expect(plan.items[2].newName).toBe('🇭🇰 HK-VLESS-01');
  });

  it('uses probed exit country for relay nodes in template batch rename', () => {
    const probedRelayNodes = [
      {
        id: 'hk-id',
        name: 'Custom-HK-Entry',
        url: 'tuic://u:p@no.ahka.ijg.cc:14596#Custom',
        enabled: true,
        tags: [],
      },
    ];

    const plan = buildBatchRenamePlan(probedRelayNodes, {
      mode: 'template',
      template: {
        template: '{emoji}{region}-{PROTOCOL}-{index:2}',
        indexStart: 1,
        indexScope: 'regionProtocol',
        enableEmoji: true,
      },
      inspectMap: {
        'hk-id': {
          ip: '18.162.97.202',
          countryCode: 'HK',
          country: '香港',
          flag: '🇭🇰',
          exitIp: '139.190.108.69',
          exitCountryCode: 'ID',
          exitCountry: '印度尼西亚',
          exitFlag: '🇮🇩',
          isRelay: true,
          networkType: 'relay',
        },
      },
    });

    expect(plan.items[0].newName).toBe('🇮🇩 ID-TUIC-01');
  });

  it('applies lines mode 1-to-1, preserves blank lines, and flags line-count mismatch', () => {
    const plan = buildBatchRenamePlan(sampleNodes, {
      mode: 'lines',
      linesText: 'HK-01\n\nJP-03\nextra-line',
    });

    expect(plan.lineCountMismatch).toEqual({ expected: 3, actual: 4 });
    expect(plan.items[0].newName).toBe('HK-01');
    expect(plan.items[1].newName).toBe('🇺🇸 US-Node-Beta');
    expect(plan.items[1].changed).toBe(false);
    expect(plan.items[2].newName).toBe('JP-03');
    expect(extractRenameUpdates(plan).map((u) => u.id)).toEqual(['n1', 'n3']);
  });

  it('mounts ManualNodeBatchRenameModal and emits rename updates on apply', async () => {
    const wrapper = mount(ManualNodeBatchRenameModal, {
      props: {
        show: true,
        manualNodes: sampleNodes,
        filteredNodes: sampleNodes,
        selectedNodeIds: new Set(['n1']),
        initialScope: 'selected',
        hasActiveFilters: false,
      },
      global: {
        plugins: [createPinia(), createI18n({ initialLocale: 'zh-CN' })],
        stubs: { Teleport: true },
      },
    });

    await flushPromises();

    const modeTabs = wrapper.get('[data-testid="batch-rename-mode-tabs"]');
    expect(modeTabs.classes()).toEqual(expect.arrayContaining(['flex-nowrap', 'overflow-x-auto', 'no-scrollbar']));

    await wrapper.get('[data-testid="batch-rename-prefix-input"]').setValue('自建-');
    await flushPromises();

    const applyBtn = wrapper.get('[data-testid="batch-rename-apply-btn"]');
    expect(applyBtn.text()).toContain('1');
    await applyBtn.trigger('click');

    const emitted = wrapper.emitted('confirm');
    expect(emitted).toBeTruthy();
    expect(emitted[0][0]).toEqual([
      {
        id: 'n1',
        name: '自建-🇭🇰 [Relay] HK-Node-Alpha',
        url: `vless://11111111-1111-1111-1111-111111111111@hk1.example.com:443#${encodeURIComponent(
          '自建-🇭🇰 [Relay] HK-Node-Alpha',
        )}`,
      },
    ]);
  });
});

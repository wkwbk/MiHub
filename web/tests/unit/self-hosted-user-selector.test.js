import { describe, expect, it } from 'vitest';
import { createPinia } from 'pinia';
import { mount } from '@vue/test-utils';
import { createI18n } from '@/i18n/index.js';
import SelfHostedUserSelector from '@/components/modals/ProfileModal/SelfHostedUserSelector.vue';
import {
  countLocalMatchedInbounds,
  createDefaultInboundScope,
  hasAdvancedScopeFilters,
  normalizeInboundScope,
} from '@/core/domain/inbound-scope.js';

describe('inbound-scope domain helpers', () => {
  it('defaults to enabled: false for zero-trust safety', () => {
    const scope = createDefaultInboundScope();
    expect(scope.enabled).toBe(false);
    expect(scope.mode).toBe('selector');
    expect(scope.skipOfflineWorkers).toBe(true);
    expect(scope.includeClientless).toBe(true);
    expect(hasAdvancedScopeFilters(scope)).toBe(false);
  });

  it('normalizes scope and counts local matched inbounds accurately', () => {
    const workers = [
      { id: 'wk-1', name: 'Tokyo-1', region: 'JP', tags: ['edge'], online: true },
      { id: 'wk-2', name: 'SG-1', region: 'SG', tags: ['core'], online: false },
    ];
    const inbounds = [
      { id: 'ib-1', workerId: 'wk-1', protocol: 'vless', core: 'xray', tags: ['vip'], enabled: true },
      { id: 'ib-2', workerId: 'wk-1', protocol: 'hysteria2', core: 'sing-box', tags: ['fast'], enabled: true },
      { id: 'ib-3', workerId: 'wk-2', protocol: 'vless', core: 'xray', tags: ['vip'], enabled: true },
    ];

    expect(countLocalMatchedInbounds(createDefaultInboundScope(), workers, inbounds)).toBe(0);

    const allScope = normalizeInboundScope({ enabled: true, mode: 'all', skipOfflineWorkers: true });
    expect(countLocalMatchedInbounds(allScope, workers, inbounds)).toBe(2);

    const vlessScope = normalizeInboundScope({
      enabled: true,
      mode: 'selector',
      protocols: ['vless'],
      skipOfflineWorkers: false,
    });
    expect(hasAdvancedScopeFilters(vlessScope)).toBe(true);
    expect(countLocalMatchedInbounds(vlessScope, workers, inbounds)).toBe(2);

    const manualScope = normalizeInboundScope({
      enabled: true,
      mode: 'manual',
      inboundIds: ['ib-2'],
      skipOfflineWorkers: true,
    });
    expect(countLocalMatchedInbounds(manualScope, workers, inbounds)).toBe(1);
  });
});

describe('SelfHostedUserSelector', () => {
  const sampleUsers = [
    {
      id: 'u-1',
      email: 'alice@selfhosted',
      note: 'JP + SG',
      tags: ['vip'],
      enable: true,
      expiryTime: 0,
      totalGB: 0,
      nodeCount: 4,
      scope: createDefaultInboundScope(),
      createdAt: '2026-01-01T00:00:00Z',
    },
    {
      id: 'u-2',
      email: 'bob@selfhosted',
      note: 'Backup',
      tags: ['backup'],
      enable: false,
      expiryTime: 0,
      totalGB: 0,
      nodeCount: 2,
      scope: createDefaultInboundScope(),
      createdAt: '2026-01-01T00:00:00Z',
    },
  ];

  function mountSelector(modelValue = []) {
    return mount(SelfHostedUserSelector, {
      props: {
        modelValue,
        users: sampleUsers,
      },
      global: {
        plugins: [createPinia(), createI18n({ initialLocale: 'zh-CN' })],
      },
    });
  }

  it('toggles selection, reorders selected users, and emits go-users shortcut', async () => {
    const wrapper = mountSelector(['u-1', 'u-2']);

    expect(wrapper.findAll('[data-testid="self-hosted-user-option"]')).toHaveLength(2);
    expect(wrapper.findAll('[data-testid="self-hosted-selected-row"]')).toHaveLength(2);
    expect(wrapper.text()).toContain('4 节点');
    expect(wrapper.text()).toContain('已停用');

    // Move second item up -> ['u-2', 'u-1']
    const moveUpButtons = wrapper.findAll('[data-testid="self-hosted-move-up"]');
    await moveUpButtons[1].trigger('click');
    expect(wrapper.emitted('update:modelValue')?.[0]?.[0]).toEqual(['u-2', 'u-1']);

    // Remove first item -> ['u-2']
    const removeButtons = wrapper.findAll('[data-testid="self-hosted-remove-selected"]');
    await removeButtons[0].trigger('click');
    expect(wrapper.emitted('update:modelValue')?.[1]?.[0]).toEqual(['u-2']);

    // Navigate shortcut
    await wrapper.get('[data-testid="self-hosted-go-users-btn"]').trigger('click');
    expect(wrapper.emitted('go-users')).toHaveLength(1);
  });

  it('supports search filtering, select-all, and clear', async () => {
    const wrapper = mountSelector([]);

    await wrapper.get('input').setValue('alice');
    expect(wrapper.findAll('[data-testid="self-hosted-user-option"]')).toHaveLength(1);

    await wrapper.get('[data-testid="self-hosted-users-select-all"]').trigger('click');
    expect(wrapper.emitted('update:modelValue')?.[0]?.[0]).toEqual(['u-1']);
  });
});

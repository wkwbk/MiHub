import { beforeEach, describe, expect, it, vi } from 'vitest';
import { mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import NodeProbeControls from '@/components/nodes/NodeProbeControls.vue';
import { createI18n } from '@/i18n/index.js';
import { isNodeProbeEngine, normalizeNodeProbeConfig } from '@/composables/useNodeProbe.js';

vi.mock('@/lib/agent-api.js', () => ({
  fetchAgentConfig: vi.fn(),
  fetchProbeCores: vi.fn().mockResolvedValue({
    success: true,
    engines: {
      'sing-box': { engine: 'sing-box', detected: { Engine: 'sing-box', Path: '/bin/sing-box' }, installedVersions: [] },
      xray: { engine: 'xray', detected: { Engine: '', Path: '' }, installedVersions: [] },
      mihomo: { engine: 'mihomo', detected: { Engine: 'mihomo', Path: '/bin/mihomo' }, installedVersions: ['v1.19.10'] },
    },
  }),
}));

import { useAgentStore } from '@/stores/useAgentStore.js';

describe('mihomo as 3rd probe core', () => {
  beforeEach(() => {
    setActivePinia(createPinia());
  });

  it('validates and normalizes probe engine preferences', () => {
    expect(isNodeProbeEngine('auto')).toBe(true);
    expect(isNodeProbeEngine('sing-box')).toBe(true);
    expect(isNodeProbeEngine('xray')).toBe(true);
    expect(isNodeProbeEngine('mihomo')).toBe(true);
    expect(isNodeProbeEngine('invalid')).toBe(false);

    expect(normalizeNodeProbeConfig({ engine: 'mihomo' }).engine).toBe('mihomo');
    expect(normalizeNodeProbeConfig({ engine: 'bogus' as 'auto' }).engine).toBe('auto');
    expect(normalizeNodeProbeConfig({}).engine).toBe('auto');
  });

  it('detects sing-box, xray, and mihomo in useAgentStore.refreshProbeCores', async () => {
    const store = useAgentStore();
    const detected = await store.refreshProbeCores(true);
    expect(detected).toEqual(['sing-box', 'mihomo']);
    expect(store.availableProbeCores).toEqual(['sing-box', 'mihomo']);
  });

  it('shows contextual install-core shortcut in NodeProbeControls when cores are missing', async () => {
    const i18n = createI18n({ initialLocale: 'zh-CN' });
    const missing = mount(NodeProbeControls, {
      props: { preset: 'tcping', isAgentUnavailable: true, showInstallCore: true },
      global: { plugins: [i18n] },
    });
    const btn = missing.find('[data-testid="probe-install-core-btn"]');
    expect(btn.exists()).toBe(true);
    await btn.trigger('click');
    expect(missing.emitted('install-core')).toHaveLength(1);

    const ready = mount(NodeProbeControls, {
      props: { preset: 'standard', isAgentUnavailable: false, showInstallCore: true },
      global: { plugins: [i18n] },
    });
    expect(ready.find('[data-testid="probe-install-core-btn"]').exists()).toBe(false);
  });
});

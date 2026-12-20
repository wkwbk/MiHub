import { beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import NodeProbeControls from '@/components/nodes/NodeProbeControls.vue';
import CoreManagerCard from '@/components/settings/sections/CoreManagerCard.vue';
import { createI18n } from '@/i18n/index.js';
import { isNodeProbeEngine, normalizeNodeProbeConfig } from '@/composables/useNodeProbe.js';

vi.mock('@/lib/agent-api.js', () => ({
  fetchAgentConfig: vi.fn(),
  fetchProbeCores: vi.fn().mockResolvedValue({
    success: true,
    hasGithubToken: true,
    envGithubToken: false,
    githubProxy: '',
    engines: {
      'sing-box': {
        engine: 'sing-box',
        repo: 'SagerNet/sing-box',
        detected: { Engine: 'sing-box', Path: '/bin/sing-box', Source: 'path', Version: '1.14.7' },
        installedVersions: [],
      },
      xray: {
        engine: 'xray',
        repo: 'XTLS/Xray-core',
        detected: { Engine: '', Path: '', Source: '', Version: '' },
        installedVersions: [],
      },
      mihomo: {
        engine: 'mihomo',
        repo: 'MetaCubeX/mihomo',
        detected: { Engine: 'mihomo', Path: '/bin/mihomo', Source: 'managed', Version: 'v1.19.10' },
        installedVersions: ['v1.19.10'],
      },
    },
  }),
  fetchProbeCoreReleases: vi.fn().mockResolvedValue({ success: true, releases: [] }),
  installProbeCore: vi.fn(),
  activateProbeCore: vi.fn(),
  uninstallProbeCore: vi.fn(),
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

  it('renders CoreManagerCard inline with TabbedSettingCard, without "探测" or GitHub section, and supports tab switch', async () => {
    const i18n = createI18n({ initialLocale: 'zh-CN' });
    const wrapper = mount(CoreManagerCard, {
      global: { plugins: [i18n] },
    });
    await flushPromises();

    const card = wrapper.find('#setting-cores');
    expect(card.exists()).toBe(true);
    expect(wrapper.find('[data-testid="core-manager-tabs"]').exists()).toBe(true);
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false);
    expect(wrapper.text()).toContain('内核管理');
    expect(wrapper.text()).not.toContain('sing-box / xray / mihomo');
    expect(wrapper.text()).not.toContain('探测内核管理');
    expect(wrapper.text()).not.toContain('关闭');
    expect(wrapper.text()).not.toContain('GitHub API 与下载设置');
    expect(wrapper.text()).not.toContain('配置 GitHub 代理 / Token');

    // Keep Refresh button
    expect(wrapper.text()).toContain('刷新');

    // Initial sing-box tab content (no duplicate engine/repo, localized source)
    expect(wrapper.text()).not.toContain('SagerNet/sing-box');
    expect(wrapper.text()).toContain('当前版本');
    expect(wrapper.text()).toContain('1.14.7');
    expect(wrapper.text()).toContain('系统 PATH');
    expect(wrapper.text()).toContain('/bin/sing-box');

    // Verify description tip has no "探测" or parenthetical protocol list
    expect(i18n.t('agents.modals.coreManager.title')).not.toContain('探测');
    expect(i18n.t('agents.modals.coreManager.subtitle')).not.toContain('探测');
    expect(i18n.t('agents.modals.coreManager.subtitle')).not.toContain('AmneziaWG');

    // Switch to mihomo tab via Tabs component update
    const tabs = wrapper.findComponent({ name: 'TabsRoot' });
    expect(tabs.exists()).toBe(true);
    await tabs.vm.$emit('update:modelValue', 'mihomo');
    await flushPromises();
    expect(wrapper.text()).not.toContain('MetaCubeX/mihomo');
    expect(wrapper.text()).toContain('v1.19.10');
    expect(wrapper.text()).toContain('面板托管');
    expect(wrapper.text()).not.toContain('managed');
  });
});

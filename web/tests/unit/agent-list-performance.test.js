// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { createI18n } from '@/i18n/index.js';
import InboundListTab from '@/components/agents/InboundListTab.vue';

vi.mock('@/lib/http.js', () => ({
  APIError: class APIError extends Error {},
  request: vi.fn(async () => ({ success: true })),
}));

function buildWorkers(count = 5) {
  return Array.from({ length: count }, (_, idx) => ({
    id: `w-${idx + 1}`,
    name: `Node-${idx + 1}`,
    publicHost: `10.0.0.${idx + 1}`,
    os: 'linux',
    arch: 'amd64',
    version: '1.0.0',
    xrayInstalled: true,
    xrayRunning: true,
    dryRun: false,
    configVersion: 1,
    appliedVersion: 1,
    inboundsCount: 0,
    online: true,
    lastSeen: '2026-01-01T00:00:00Z',
  }));
}

function buildInbounds(count = 120, workers = []) {
  return Array.from({ length: count }, (_, idx) => ({
    id: `ib-${idx + 1}`,
    workerId: workers[idx % workers.length]?.id || 'w-1',
    remark: `Inbound-${idx + 1}`,
    tag: `tag-${idx + 1}`,
    protocol: 'vless',
    port: 10000 + idx,
    listen: '0.0.0.0',
    enabled: true,
    clients: [],
  }));
}

describe('AgentHub 列表 O(1) 查找与虚拟滚动优化', () => {
  const mountedWrappers = [];

  beforeEach(() => {
    setActivePinia(createPinia());
  });

  afterEach(() => {
    while (mountedWrappers.length > 0) {
      mountedWrappers.pop()?.unmount();
    }
  });

  it('InboundListTab 在大量入站下启用虚拟列表限制 DOM 行数，并支持按主机名搜索与选择', async () => {
    const workers = buildWorkers(5);
    const inbounds = buildInbounds(120, workers);
    const wrapper = mount(InboundListTab, {
      props: {
        inbounds,
        workers,
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
      },
    });
    mountedWrappers.push(wrapper);

    const scrollContainer = wrapper.get('[data-testid="inbound-table-scroll-container"]');
    expect(scrollContainer.classes()).toContain('overflow-auto');

    const renderedCheckboxes = wrapper.findAll('tbody button[role="checkbox"]');
    expect(renderedCheckboxes.length).toBeGreaterThan(0);
    expect(renderedCheckboxes.length).toBeLessThan(120);

    await renderedCheckboxes[0].trigger('click');
    expect(wrapper.text()).toContain('已选 1 项入站');

    const searchInput = wrapper.get('input[type="text"]');
    await searchInput.setValue('Inbound-115');
    expect(wrapper.findAll('tbody button[role="checkbox"]')).toHaveLength(1);
    expect(wrapper.text()).toContain('Node-5');
  });
});

import { beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { createI18n } from '@/i18n/index.js';
import { base64ToUtf8, utf8ToBase64 } from '@/core/utils/base64.js';
import { buildExportFilename, buildNodesExportPayload, resolveExportNodes } from '@/composables/manual-nodes/export.js';
import ManualNodeExportModal from '@/components/modals/ManualNodeExportModal.vue';

const { copyMock, downloadTextMock, toastMock, exportNodesClashApiMock } = vi.hoisted(() => ({
  copyMock: vi.fn().mockResolvedValue(true),
  downloadTextMock: vi.fn(),
  toastMock: vi.fn(),
  exportNodesClashApiMock: vi.fn(),
}));

vi.mock('@/lib/api/resources.js', () => ({
  exportNodesClashApi: (...args) => exportNodesClashApiMock(...args),
}));

vi.mock('@/utils/clipboard.js', () => ({
  copyTextToClipboard: (...args) => copyMock(...args),
}));

vi.mock('@/utils/import-file.js', async (importOriginal) => {
  const actual = await importOriginal();
  return {
    ...actual,
    downloadTextFile: (...args) => downloadTextMock(...args),
  };
});

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({
    showToast: (...args) => toastMock(...args),
  }),
}));

const sampleVmess = `vmess://${utf8ToBase64(
  JSON.stringify({
    v: '2',
    ps: 'Original VMess',
    add: 'vmess.example.com',
    port: '443',
    id: '11111111-1111-1111-1111-111111111111',
    aid: '0',
    net: 'ws',
    type: 'none',
    host: 'vmess.example.com',
    path: '/ws',
    tls: 'tls',
  }),
)}`;

const sampleSsr = `ssr://${utf8ToBase64('ssr.example.com:8388:origin:aes-256-cfb:plain:cGFzcw==')}`;

const sampleNodes = [
  {
    id: 'n1',
    name: '香港 专线 01',
    url: 'vless://11111111-2222-3333-4444-555555555555@hk.example.com:443?encryption=none&security=tls#Old-HK',
    enabled: true,
    tags: ['香港', '专线'],
    protocol: 'vless',
  },
  {
    id: 'n2',
    name: '美国 VMess',
    url: sampleVmess,
    enabled: false,
    tags: ['美国'],
    protocol: 'vmess',
    notes: 'backup node',
  },
  {
    id: 'n3',
    name: '日本 Naive',
    url: 'naive+https://user:pass@jp.example.com:443#JP-Naive',
    enabled: true,
    tags: [],
    protocol: 'naive',
  },
  {
    id: 'n4',
    name: 'Duplicate Name Node',
    url: 'trojan://secret@sg.example.com:443#SameName',
    enabled: true,
    tags: [],
    protocol: 'trojan',
  },
  {
    id: 'n5',
    name: 'Duplicate Name Node',
    url: 'trojan://secret2@sg2.example.com:443#SameName',
    enabled: true,
    tags: [],
    protocol: 'trojan',
  },
];

describe('manual node export', () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    copyMock.mockClear();
    downloadTextMock.mockClear();
    toastMock.mockClear();
  });

  it('resolves selected, filtered, all, and onlyEnabled scopes accurately', () => {
    const selected = resolveExportNodes(sampleNodes, {
      scope: 'selected',
      selectedIds: new Set(['n1', 'n2']),
      onlyEnabled: false,
    });
    expect(selected.map((n) => n.id)).toEqual(['n1', 'n2']);

    const selectedEnabled = resolveExportNodes(sampleNodes, {
      scope: 'selected',
      selectedIds: new Set(['n1', 'n2']),
      onlyEnabled: true,
    });
    expect(selectedEnabled.map((n) => n.id)).toEqual(['n1']);

    const filtered = resolveExportNodes(sampleNodes, {
      scope: 'filtered',
      filteredNodes: [sampleNodes[2]],
      onlyEnabled: false,
    });
    expect(filtered.map((n) => n.id)).toEqual(['n3']);

    const all = resolveExportNodes(sampleNodes, { scope: 'all' });
    expect(all).toHaveLength(5);
  });

  it('exports URI links with synced node names and optional readable unencoded fragments', async () => {
    const encodedRes = await buildNodesExportPayload([sampleNodes[0], sampleNodes[1]], {
      format: 'uri',
      syncNodeName: true,
      readableFragment: false,
    });
    const encodedLines = encodedRes.content.split('\n');
    expect(encodedLines[0]).toContain(`#${encodeURIComponent('香港 专线 01')}`);
    const decodedVmess = JSON.parse(base64ToUtf8(encodedLines[1].replace('vmess://', '')));
    expect(decodedVmess.ps).toBe('美国 VMess');

    const readableRes = await buildNodesExportPayload([sampleNodes[0]], {
      format: 'uri',
      syncNodeName: true,
      readableFragment: true,
    });
    expect(readableRes.content).toBe(
      'vless://11111111-2222-3333-4444-555555555555@hk.example.com:443?encryption=none&security=tls#香港 专线 01',
    );

    const ssrRes = await buildNodesExportPayload([{ id: 's1', name: 'SSR Rename', url: sampleSsr, enabled: true }], {
      format: 'uri',
      syncNodeName: true,
    });
    expect(ssrRes.content.startsWith('ssr://')).toBe(true);
    expect(base64ToUtf8(ssrRes.content.replace('ssr://', ''))).toContain('remarks=');
  });

  it('exports valid Base64 subscription payload', async () => {
    const res = await buildNodesExportPayload([sampleNodes[0], sampleNodes[3]], {
      format: 'base64',
      syncNodeName: true,
    });
    expect(res.exportedCount).toBe(2);
    const decoded = base64ToUtf8(res.content);
    expect(decoded.split('\n')).toHaveLength(2);
    expect(decoded).toContain(`#${encodeURIComponent('香港 专线 01')}`);
  });

  it('exports Clash YAML via backend SSOT API and surfaces skipped unsupported protocols', async () => {
    exportNodesClashApiMock.mockResolvedValueOnce({
      yaml: 'proxies:\n  - name: 香港 专线 01\n  - name: Duplicate Name Node\n  - name: Duplicate Name Node 2',
      exportedCount: 3,
      skippedCount: 1,
      skippedNames: ['日本 Naive'],
    });

    const res = await buildNodesExportPayload([sampleNodes[0], sampleNodes[2], sampleNodes[3], sampleNodes[4]], {
      format: 'clash',
      syncNodeName: true,
    });
    expect(exportNodesClashApiMock).toHaveBeenCalledWith({
      syncNodeName: true,
      nodes: expect.arrayContaining([
        expect.objectContaining({ name: '香港 专线 01' }),
        expect.objectContaining({ name: '日本 Naive' }),
      ]),
    });
    expect(res.exportedCount).toBe(3);
    expect(res.skippedCount).toBe(1);
    expect(res.skippedNames).toEqual(['日本 Naive']);
    expect(res.extension).toBe('yaml');
    expect(res.content).toContain('proxies:');
    expect(res.content).toContain('name: Duplicate Name Node\n');
    expect(res.content).toContain('name: Duplicate Name Node 2');
  });

  it('exports structured JSON with node metadata and notes', async () => {
    const res = await buildNodesExportPayload([sampleNodes[0], sampleNodes[1]], {
      format: 'json',
      syncNodeName: true,
      now: new Date('2026-11-28T12:00:00Z'),
    });
    expect(res.extension).toBe('json');
    const parsed = JSON.parse(res.content);
    expect(parsed.format).toBe('mihub-nodes');
    expect(parsed.count).toBe(2);
    expect(parsed.nodes[1].notes).toBe('backup node');
    expect(parsed.nodes[0].name).toBe('香港 专线 01');
    expect(parsed.nodes[0].url).toContain('#%E9%A6%99%E6%B8%AF%20%E4%B8%93%E7%BA%BF%2001');
    expect(buildExportFilename('selected', 'clash', new Date('2026-11-28T12:00:00Z'))).toBe(
      'mihub-nodes-selected-2026-11-28_12-00-00.yaml',
    );
  });

  it('renders ManualNodeExportModal with non-wrapping tabs, live preview, copy, and download', async () => {
    const wrapper = mount(ManualNodeExportModal, {
      props: {
        show: true,
        manualNodes: sampleNodes,
        filteredNodes: [sampleNodes[0], sampleNodes[2]],
        selectedNodeIds: new Set(['n1']),
        initialScope: 'selected',
        hasActiveFilters: true,
      },
      global: {
        plugins: [createPinia(), createI18n({ initialLocale: 'zh-CN' })],
        stubs: { Teleport: true },
      },
    });

    await flushPromises();

    const formatTabs = wrapper.get('[data-testid="node-export-format-tabs"]');
    expect(formatTabs.classes()).toEqual(expect.arrayContaining(['flex-nowrap', 'overflow-x-auto', 'no-scrollbar']));
    for (const btn of formatTabs.findAll('button[role="tab"]')) {
      expect(btn.classes()).toEqual(expect.arrayContaining(['shrink-0', 'whitespace-nowrap']));
    }

    const preview = wrapper.get('[data-testid="node-export-preview"]');
    expect(preview.text()).toContain('hk.example.com:443');

    await wrapper.get('[data-testid="node-export-copy-btn"]').trigger('click');
    await flushPromises();
    expect(copyMock).toHaveBeenCalledTimes(1);

    await wrapper.get('[data-testid="node-export-download-btn"]').trigger('click');
    expect(downloadTextMock).toHaveBeenCalledTimes(1);
    expect(downloadTextMock.mock.calls[0][1]).toMatch(/^mihub-nodes-selected-.*\.txt$/);
  });
});

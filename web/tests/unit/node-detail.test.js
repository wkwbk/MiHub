import { beforeEach, describe, expect, it, vi } from 'vitest';
import { DOMWrapper, flushPromises } from '@vue/test-utils';
import NodeDetailModal from '@/components/modals/NodeDetailModal.vue';
import { buildFallbackNodeDetail, buildNodeDetailFromProxy, fetchNodeDetail } from '../../src/utils/node-detail.js';
import { mountWithPlugins } from '../helpers/mount.js';

const { parseNodeDetailApiMock } = vi.hoisted(() => ({
  parseNodeDetailApiMock: vi.fn(),
}));

vi.mock('@/lib/api/resources.js', () => ({
  parseNodeDetailApi: (...args) => parseNodeDetailApiMock(...args),
}));

describe('node-detail (backend SSOT + local fallback)', () => {
  beforeEach(() => {
    parseNodeDetailApiMock.mockReset();
  });

  it('builds structured sections, YAML, and JSON from backend proxy payload', () => {
    const url =
      'vless://11111111-2222-3333-4444-555555555555@example.com:443?encryption=none&flow=xtls-rprx-vision&security=reality&sni=www.cloudflare.com&fp=chrome&pbk=testPublicKey123&sid=abcd1234&type=tcp#US-Reality';
    const proxy = {
      name: 'US-Reality',
      type: 'vless',
      server: 'example.com',
      port: 443,
      uuid: '11111111-2222-3333-4444-555555555555',
      flow: 'xtls-rprx-vision',
      network: 'ws',
      'ws-opts': { path: '/ws-path' },
      'reality-opts': { 'public-key': 'testPublicKey123', 'short-id': 'abcd1234' },
    };
    const yaml = 'name: US-Reality\ntype: vless\nserver: example.com\nport: 443';

    const detail = buildNodeDetailFromProxy({ name: 'US-Reality', url }, proxy, yaml);

    expect(detail.parsed).toBe(true);
    expect(detail.protocol).toBe('VLESS');
    expect(detail.server).toBe('example.com');
    expect(detail.port).toBe(443);
    expect(detail.rawUrl).toBe(url);

    const sectionIds = detail.sections.map((s) => s.id);
    expect(sectionIds).toEqual(['basic', 'auth', 'transport', 'security']);

    const authSection = detail.sections.find((s) => s.id === 'auth');
    expect(
      authSection.items.some((i) => i.key === 'uuid' && i.display === '11111111-2222-3333-4444-555555555555'),
    ).toBe(true);
    expect(authSection.items.some((i) => i.key === 'flow' && i.display === 'xtls-rprx-vision')).toBe(true);

    const securitySection = detail.sections.find((s) => s.id === 'security');
    expect(
      securitySection.items.some((i) => i.key === 'reality-opts.public-key' && i.display === 'testPublicKey123'),
    ).toBe(true);
    expect(securitySection.items.some((i) => i.key === 'reality-opts.short-id' && i.display === 'abcd1234')).toBe(true);

    expect(detail.formattedYaml).toContain('type: vless');
    expect(JSON.parse(detail.formattedJson).server).toBe('example.com');
  });

  it('fetches node detail from /api/tools/parse-node and falls back gracefully on unsupported or error', async () => {
    const url = 'naive+https://user:pass@naive.example.com:8443#NaiveNode';
    parseNodeDetailApiMock.mockResolvedValueOnce({ parsed: false });

    const unsupported = await fetchNodeDetail({ name: 'NaiveNode', url });
    expect(parseNodeDetailApiMock).toHaveBeenCalledWith({ url, name: 'NaiveNode' });
    expect(unsupported.parsed).toBe(false);
    expect(unsupported.protocol).toBe('NAIVE+HTTPS');
    expect(unsupported.server).toBe('naive.example.com');
    expect(unsupported.port).toBe('8443');
    expect(unsupported.rawUrl).toBe(url);
    expect(unsupported.sections.length).toBe(1);

    parseNodeDetailApiMock.mockRejectedValueOnce(new Error('network offline'));
    const failed = await fetchNodeDetail({ name: 'NaiveNode', url });
    expect(failed.parsed).toBe(false);
    expect(failed.server).toBe('naive.example.com');
  });

  it('handles null or empty node safely via buildFallbackNodeDetail', () => {
    const detail = buildFallbackNodeDetail(null);
    expect(detail.parsed).toBe(false);
    expect(detail.sections).toEqual([]);
    expect(detail.rawUrl).toBe('');
  });

  it('renders 4 detail tabs in NodeDetailModal after backend parse, emits update:show on close, and hides footer on null node', async () => {
    parseNodeDetailApiMock.mockResolvedValueOnce({
      parsed: true,
      proxy: { name: 'AHKA', type: 'hysteria2', server: 'no.ahka.ijg.cc', port: 35584, password: 'secret' },
      yaml: 'name: AHKA\ntype: hysteria2\nserver: no.ahka.ijg.cc\nport: 35584',
    });

    const { wrapper } = mountWithPlugins(NodeDetailModal, {
      attachTo: document.body,
      props: {
        show: true,
        node: { name: 'AHKA|中转|BIDB|HY2', url: 'hysteria2://secret@no.ahka.ijg.cc:35584#AHKA' },
      },
    });

    await flushPromises();
    const body = new DOMWrapper(document.body);
    const closeButtons = body.findAll('button[aria-label="关闭"]');
    expect(closeButtons).toHaveLength(1);
    expect(closeButtons[0].element.closest('.modal-chrome-header')).not.toBeNull();

    const footer = body.find('.modal-chrome-footer');
    expect(footer.exists()).toBe(true);
    expect(footer.findAll('button')).toHaveLength(1);
    expect(body.get('[data-testid="node-detail-tabs"]').findAll('button[role="tab"]')).toHaveLength(4);

    await closeButtons[0].trigger('click');
    expect(wrapper.emitted('update:show')?.[0]).toEqual([false]);

    await wrapper.setProps({ node: null });
    await flushPromises();
    expect(body.find('.modal-chrome-footer').exists()).toBe(false);
    document.body.innerHTML = '';
  });
});

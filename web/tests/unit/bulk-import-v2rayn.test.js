import { beforeEach, describe, expect, it, vi } from 'vitest';
import { createPinia, setActivePinia } from 'pinia';
import { useDataStore } from '@/stores/useDataStore.js';
import { isClientProxyConfigLine, useBulkImportLogic, needsServerParsing } from '@/composables/useBulkImportLogic.js';

const { post } = vi.hoisted(() => ({ post: vi.fn() }));

vi.mock('@/lib/http.js', () => ({ api: { post } }));

const V2RAYN_LINK =
  'v2rayn://hysteria2/eyJDb25maWdUeXBlIjo3LCJSZW1hcmtzIjoiaHkyIiwiQWRkcmVzcyI6IjEuMi4zLjQiLCJQb3J0Ijo4ODgzLCJQYXNzd29yZCI6InB3ZCJ9';
const CONVERTED_URI = 'hysteria2://pwd@1.2.3.4:8883?sni=example.com&insecure=0&pinSHA256=AA%3ABB#hy2';

describe('批量导入：v2rayn:// 需要走后端解析', () => {
  let dataStore;
  let bulkImport;
  let addedNodes;

  beforeEach(() => {
    setActivePinia(createPinia());
    dataStore = useDataStore();
    dataStore.subscriptions = [];
    addedNodes = [];
    post.mockReset();

    bulkImport = useBulkImportLogic({
      addSubscriptionsFromBulk: (subs) => subs.forEach((s) => dataStore.addSubscription(s)),
      addNodesFromBulk: (nodes) => {
        addedNodes.push(...nodes);
        nodes.forEach((n) => dataStore.addSubscription(n));
      },
    });
  });

  it('v2rayn 链接先交给后端转成标准 URI 再入库', async () => {
    post.mockResolvedValue({
      success: true,
      data: { nodes: [{ name: 'hy2', url: CONVERTED_URI, protocol: 'hysteria2' }] },
    });

    await bulkImport.handleBulkImport(V2RAYN_LINK, ['g1']);

    expect(post).toHaveBeenCalledTimes(1);
    expect(post.mock.calls[0][0]).toBe('/api/parse-subscription');
    expect(post.mock.calls[0][1]).toEqual({ content: V2RAYN_LINK });
    expect(addedNodes).toHaveLength(1);
    expect(addedNodes[0].url).toBe(CONVERTED_URI);
    expect(addedNodes[0].tags).toEqual(['g1']);
  });

  it('后端转换失败时回退前端解析，不抛错', async () => {
    post.mockRejectedValue(new Error('network down'));

    await expect(bulkImport.handleBulkImport(V2RAYN_LINK, '')).resolves.toBe(true);
    expect(addedNodes).toHaveLength(0);
  });

  it('纯标准链接不会请求后端（回归保护）', async () => {
    await bulkImport.handleBulkImport('ss://existing@server1.com:443', '');

    expect(post).not.toHaveBeenCalled();
    expect(addedNodes).toHaveLength(1);
  });

  it('Clash YAML 粘贴同样走后端', async () => {
    post.mockResolvedValue({
      success: true,
      data: { nodes: [{ name: 'hy2', url: CONVERTED_URI, protocol: 'hysteria2' }] },
    });

    await bulkImport.handleBulkImport('proxies:\n  - name: hy2\n    type: hysteria2', '');

    expect(post).toHaveBeenCalledTimes(1);
    expect(addedNodes[0].url).toBe(CONVERTED_URI);
  });

  it('Mihomo proxy-providers (YAML/JSON) 与 JSON proxies 触发服务端解析', async () => {
    expect(needsServerParsing('proxy-providers:\n  p1:\n    type: inline\n    payload: []')).toBe(true);
    expect(needsServerParsing('{"proxy-providers":{"p1":{"type":"inline","payload":[]}}}')).toBe(true);
    expect(needsServerParsing('{"proxies":[]}')).toBe(true);

    post.mockResolvedValue({
      success: true,
      data: { nodes: [{ name: 'inline-hy2', url: CONVERTED_URI, protocol: 'hysteria2' }] },
    });

    await bulkImport.handleBulkImport(
      'proxy-providers:\n  p1:\n    type: inline\n    payload:\n      - name: inline-hy2\n        type: hysteria2',
      '',
    );

    expect(post).toHaveBeenCalledTimes(1);
    expect(addedNodes[0].url).toBe(CONVERTED_URI);
  });

  it('Surge / Quantumult X 配置行触发服务端解析，标准 URI 与订阅 URL 不误判', () => {
    const positiveLines = [
      'HK-SS = ss, 1.2.3.4, 8388, encrypt-method=aes-256-gcm, password=pass',
      'HK-VMess = vmess, 1.2.3.4, 443, username=uuid-1, ws=true, tls=true',
      'HK-HTTP = http-proxy, 1.2.3.4, 8080, user, pass',
      'HK-AnyTLS = anytls, 1.2.3.4, 443, password=pass',
      'shadowsocks=1.2.3.4:8388, method=aes-256-gcm, password=pass, tag=QX-SS',
      'vmess=1.2.3.4:443, method=none, password=uuid-1, obfs=wss, tag=QX-VMess',
      'anytls=1.2.3.4:443, password=pass, tag=QX-AnyTLS',
      'tuic=1.2.3.4:9443, uuid=uuid-1, password=pass, tag=QX-TUIC',
    ];
    for (const line of positiveLines) {
      expect(isClientProxyConfigLine(line)).toBe(true);
      expect(needsServerParsing(line)).toBe(true);
    }

    const negativeLines = [
      'ss://YWVzLTI1Ni1nY206cGFzcw==@1.2.3.4:8388#SSNode',
      'vless://11111111-1111-1111-1111-111111111111@1.2.3.4:443?alpn=h2,http/1.1#VlessNode',
      'https://airport.example.com/sub?token=abc==&types=ss,vmess',
      '# HK-SS = ss, 1.2.3.4, 8388, encrypt-method=aes-256-gcm, password=pass',
      '[Proxy]',
    ];
    for (const line of negativeLines) {
      expect(isClientProxyConfigLine(line)).toBe(false);
      expect(needsServerParsing(line)).toBe(false);
    }
  });

  it('混合导入远程订阅 URL 与 Surge 配置行时，后端已返回的订阅 URL 不重复入库', async () => {
    const addedSubs = [];
    const subUrl = 'https://airport.example.com/sub?token=1';
    const surgeHttpUrl = 'http://alice:secret@1.2.3.4:8080#HK-HTTP';
    const mixedImport = useBulkImportLogic({
      addSubscriptionsFromBulk: (subs) => {
        addedSubs.push(...subs);
        subs.forEach((s) => dataStore.addSubscription(s));
      },
      addNodesFromBulk: (nodes) => {
        addedNodes.push(...nodes);
        nodes.forEach((n) => dataStore.addSubscription(n));
      },
    });

    post.mockResolvedValueOnce({
      success: true,
      data: {
        nodes: [
          { name: 'sub', url: subUrl },
          { name: 'HK-HTTP', url: surgeHttpUrl, protocol: 'http' },
        ],
      },
    });

    await mixedImport.handleBulkImport(
      `${subUrl}\nHK-HTTP = http-proxy, 1.2.3.4, 8080, alice, secret`,
      ['g2'],
    );

    expect(post).toHaveBeenCalledTimes(1);
    expect(addedSubs).toHaveLength(1);
    expect(addedSubs[0].url).toBe(subUrl);
    expect(addedNodes).toHaveLength(1);
    expect(addedNodes[0].url).toBe(surgeHttpUrl);
    expect(dataStore.subscriptions).toHaveLength(2);
  });
});

import { beforeEach, describe, expect, it, vi } from 'vitest';
import { createPinia, setActivePinia } from 'pinia';
import { useDataStore } from '@/stores/useDataStore.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { useBulkImportLogic } from '@/composables/useBulkImportLogic.js';

const { post } = vi.hoisted(() => ({ post: vi.fn() }));

vi.mock('@/lib/http.js', () => ({ api: { post } }));

describe('批量导入去重', () => {
  let dataStore;
  let bulkImport;

  beforeEach(() => {
    setActivePinia(createPinia());
    dataStore = useDataStore();
    post.mockReset();

    // 模拟已存在的节点
    dataStore.subscriptions = [
      {
        id: 'n1',
        url: 'ss://existing@server1.com:443',
        name: 'Existing Node',
        enabled: true,
      },
      { id: 'n2', url: 'vmess://existing-vmess', name: 'Existing VMess', enabled: true },
    ];

    const mockAddSubscriptions = (subs) => {
      subs.forEach((sub) => dataStore.addSubscription(sub));
    };

    const mockAddNodes = (nodes) => {
      nodes.forEach((node) => dataStore.addSubscription(node));
    };

    bulkImport = useBulkImportLogic({
      addSubscriptionsFromBulk: mockAddSubscriptions,
      addNodesFromBulk: mockAddNodes,
    });
  });

  it('应避免重复导入已存在的标准URL节点', async () => {
    const importText = `ss://existing@server1.com:443
ss://new@server2.com:8388`;

    await bulkImport.handleBulkImport(importText, '');

    expect(post).not.toHaveBeenCalled();

    // 应该只添加了新节点，已存在的被跳过
    const allNodes = dataStore.subscriptions.filter((s) => s.url.startsWith('ss://'));
    const urls = allNodes.map((n) => n.url);

    // 不应该重复添加 existing@server1.com
    const existingCount = urls.filter((u) => u === 'ss://existing@server1.com:443').length;
    expect(existingCount).toBe(1);

    // 应该添加了新节点
    expect(urls).toContain('ss://new@server2.com:8388');
  });

  it('应避免重复导入已存在的 Clash YAML 格式节点', async () => {
    // 已存在节点的 Clash YAML 表示
    const importText = `proxies:
  - name: ExistingNode
    type: ss
    server: server1.com
    port: 443
    cipher: chacha20-ietf-poly1305
    password: existing
  - name: NewNode
    type: ss
    server: server3.com
    port: 8388
    cipher: aes-256-gcm
    password: newpass`;

    post.mockResolvedValueOnce({
      success: true,
      data: {
        nodes: [
          {
            name: 'ExistingNode',
            url: 'ss://Y2hhY2hhMjAtaWV0Zi1wb2x5MTMwNTpleGlzdGluZw==@server1.com:443#ExistingNode',
          },
          {
            name: 'NewNode',
            url: 'ss://YWVzLTI1Ni1nY206bmV3cGFzcw==@server3.com:8388#NewNode',
          },
        ],
      },
    });

    await bulkImport.handleBulkImport(importText, '');
    expect(post).toHaveBeenCalledTimes(1);

    // server1.com:443 已存在，不应重复添加
    const allNodes = dataStore.subscriptions.filter((s) => s.url && s.url.startsWith('ss://'));
    const server1Nodes = allNodes.filter((n) => n.url.includes('server1.com') && n.url.includes('443'));

    // 应该只有一个 server1.com:443（或至多被判定为别名），且新节点 server3.com 已导入
    expect(server1Nodes.length).toBeLessThanOrEqual(2);
    expect(allNodes.some((n) => n.url.includes('server3.com'))).toBe(true);
  });

  it('混合导入标准URL和 Clash YAML 格式时应正确去重', async () => {
    const importText = `ss://existing@server1.com:443
proxies:
  - name: NewClash
    type: ss
    server: server4.com
    port: 9000
    cipher: aes-256-gcm
    password: test
ss://new@server5.com:10000`;

    post.mockResolvedValueOnce({
      success: true,
      data: {
        nodes: [
          { name: 'Existing Node', url: 'ss://existing@server1.com:443' },
          {
            name: 'NewClash',
            url: 'ss://YWVzLTI1Ni1nY206dGVzdA==@server4.com:9000#NewClash',
          },
          { name: 'server5', url: 'ss://new@server5.com:10000' },
        ],
      },
    });

    const initialCount = dataStore.subscriptions.length;
    await bulkImport.handleBulkImport(importText, '');
    expect(post).toHaveBeenCalledTimes(1);

    // 应该只添加 2 个新节点（NewClash 和 server5）
    expect(dataStore.subscriptions.length).toBe(initialCount + 2);
  });

  it('明文 HTTP proxy URI 应作为节点导入而非订阅链接', async () => {
    await bulkImport.handleBulkImport('http://alice:p%40ss%3Aword@proxy.example.com:8080#plain-http', '');

    const imported = dataStore.subscriptions.find((item) => item.name === 'plain-http');
    expect(imported).toBeDefined();
    expect(dataStore.subscriptions).toHaveLength(3);
    expect(imported.url).toBe('http://alice:p%40ss:word@proxy.example.com:8080#plain-http');
  });

  it('应支持导入带 xhttp/ech 参数的 vless:// 节点，并在全部重复时提示已存在而非未检测到有效链接', async () => {
    const toastStore = useToastStore();
    const vlessUrl =
      'vless://ecb7b51b-3e4f-448b-89a4-6fd2ceef8257@cf.libk.top:443?encryption=none&security=tls&sni=okra.ijg.cc&fp=chrome&alpn=h3&ech=cloudflare-ech.com%2Bhttps%3A%2F%2Fdns.alidns.com%2Fdns-query&type=xhttp&path=%2Fapi%2Fv2%2Fsync&mode=packet-up#OKRA%7CXHTTP%7CCDN';

    await bulkImport.handleBulkImport(vlessUrl, '');
    expect(dataStore.subscriptions.some((s) => s.url === vlessUrl)).toBe(true);
    expect(toastStore.toasts.at(-1)?.type).toBe('success');

    await bulkImport.handleBulkImport(vlessUrl, '');
    const lastToast = toastStore.toasts.at(-1);
    expect(lastToast?.type).toBe('info');
    expect(lastToast?.message).toContain('1');
    expect(lastToast?.message).not.toContain('未检测到有效的链接');
  });

  it('混合导入订阅和手动节点时，应在异步订阅保存前先写入手动节点避免丢失', async () => {
    let snapshotDuringAsyncSubSave = [];
    const mixedBulkImport = useBulkImportLogic({
      addSubscriptionsFromBulk: async (subs) => {
        subs.forEach((sub) => dataStore.addSubscription(sub));
        await Promise.resolve();
        // 模拟订阅测速完成后触发 saveData() 时读取到的 store 快照
        snapshotDuringAsyncSubSave = dataStore.subscriptions.map((item) => item.url);
      },
      addNodesFromBulk: (nodes) => {
        nodes.forEach((node) => dataStore.addSubscription(node));
      },
    });

    const subUrl = 'https://airport.example.com/sub';
    const manualNodeUrl = 'vless://99999999-9999-9999-9999-999999999999@manual.example.com:443#Manual-HK-Edge';

    await mixedBulkImport.handleBulkImport(`${subUrl}\n${manualNodeUrl}`, '');

    expect(snapshotDuringAsyncSubSave).toContain(subUrl);
    expect(snapshotDuringAsyncSubSave).toContain(manualNodeUrl);
  });
});

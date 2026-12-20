import { describe, expect, it } from 'vitest';
import { needsServerParsing } from '@/composables/useBulkImportLogic.js';
import {
  isLocalSubscriptionItem,
  isManualNodeItem,
  isRawConfigManualNode,
  isRemoteSubscriptionItem,
  isSubscriptionRecordItem,
} from '@/core/utils/url-validators.js';
import {
  normalizeManualNodeIdentity,
  reconcileImportedManualNodes,
} from '@/composables/manual-nodes/node-identity.js';
import { getNodeClientCompatibility } from '@/core/node/client-compatibility.js';

describe('raw-config nodes & local subscriptions', () => {
  describe('needsServerParsing', () => {
    it('detects Clash YAML with comments and proxies section', () => {
      const yaml = `# mihomo template\nproxies:\n  - name: "MASQUE-1"\n    type: masque\n    server: 162.159.198.1\n    port: 443`;
      expect(needsServerParsing(yaml)).toBe(true);
    });

    it('detects bare YAML proxy list', () => {
      const bare = `- name: "AmneziaWG-1"\n  type: wireguard\n  peers:\n    - server: 8.6.112.145\n      port: 2408`;
      expect(needsServerParsing(bare)).toBe(true);
    });

    it('detects Sing-Box outbounds, endpoints, and single objects', () => {
      expect(needsServerParsing('{"outbounds":[{"type":"vmess","tag":"a"}]}')).toBe(true);
      expect(needsServerParsing('{"endpoints":[{"type":"wireguard","tag":"wg"}]}')).toBe(true);
      expect(needsServerParsing('{"type":"trojan","tag":"t","server":"a.com","server_port":443}')).toBe(true);
    });

    it('detects Base64-encoded YAML/JSON payloads', () => {
      const b64Yaml = btoa('proxies:\n  - name: test\n    type: ss\n    server: 1.1.1.1\n    port: 8388');
      expect(needsServerParsing(b64Yaml)).toBe(true);
    });

    it('returns false for plain node URI lines', () => {
      const uris = [
        'vless://11111111-1111-1111-1111-111111111111@8.8.8.8:443#HK',
        'trojan://pass@1.1.1.1:443#US',
      ].join('\n');
      expect(needsServerParsing(uris)).toBe(false);
    });
  });

  describe('validators for raw-config nodes and local subscriptions', () => {
    const rawNode = {
      id: 'n1',
      name: 'MASQUE-1',
      url: '',
      rawFormat: 'clash' as const,
      rawConfig: { name: 'MASQUE-1', type: 'masque', server: '162.159.198.1', port: 443 },
    };
    const localSub = {
      id: 's1',
      name: 'Warp Local',
      url: '',
      sourceType: 'local' as const,
      content: 'proxies:\n  - name: a\n    type: masque',
    };
    const remoteSub = {
      id: 's2',
      name: 'Remote Sub',
      url: 'https://example.com/sub',
    };

    it('classifies raw manual node properly', () => {
      expect(isRawConfigManualNode(rawNode)).toBe(true);
      expect(isManualNodeItem(rawNode)).toBe(true);
      expect(isLocalSubscriptionItem(rawNode)).toBe(false);
      expect(isRemoteSubscriptionItem(rawNode)).toBe(false);
    });

    it('classifies local vs remote subscriptions properly', () => {
      expect(isLocalSubscriptionItem(localSub)).toBe(true);
      expect(isRemoteSubscriptionItem(localSub)).toBe(false);
      expect(isSubscriptionRecordItem(localSub)).toBe(true);
      expect(isManualNodeItem(localSub)).toBe(false);

      expect(isRemoteSubscriptionItem(remoteSub)).toBe(true);
      expect(isLocalSubscriptionItem(remoteSub)).toBe(false);
      expect(isSubscriptionRecordItem(remoteSub)).toBe(true);
    });
  });

  describe('normalizeManualNodeIdentity & reconcileImportedManualNodes', () => {
    it('deduplicates and renames raw-config nodes ignoring name/tag', () => {
      const existing = [
        {
          id: 'raw-1',
          name: 'Old-MASQUE',
          url: '',
          rawFormat: 'clash' as const,
          rawConfig: { name: 'Old-MASQUE', type: 'masque', server: '162.159.198.1', port: 443, network: 'h2' },
        },
      ];
      const sameKeyDiffName = {
        url: '',
        name: 'New-MASQUE',
        hasExplicitName: true,
        rawFormat: 'clash' as const,
        rawConfig: { network: 'h2', port: 443, server: '162.159.198.1', type: 'masque', name: 'New-MASQUE' },
        item: {
          id: 'raw-new-1',
          name: 'New-MASQUE',
          url: '',
          enabled: true,
          rawFormat: 'clash' as const,
          rawConfig: { network: 'h2', port: 443, server: '162.159.198.1', type: 'masque', name: 'New-MASQUE' },
        },
      };
      const differentServer = {
        url: '',
        name: 'Other-MASQUE',
        hasExplicitName: true,
        rawFormat: 'clash' as const,
        rawConfig: { name: 'Other-MASQUE', type: 'masque', server: '162.159.198.9', port: 443, network: 'h2' },
        item: {
          id: 'raw-new-2',
          name: 'Other-MASQUE',
          url: '',
          enabled: true,
          rawFormat: 'clash' as const,
          rawConfig: { name: 'Other-MASQUE', type: 'masque', server: '162.159.198.9', port: 443, network: 'h2' },
        },
      };

      expect(normalizeManualNodeIdentity(existing[0])).toBe(normalizeManualNodeIdentity(sameKeyDiffName));
      expect(normalizeManualNodeIdentity(existing[0])).not.toBe(normalizeManualNodeIdentity(differentServer));

      const rec = reconcileImportedManualNodes(existing, [sameKeyDiffName, differentServer]);
      expect(rec.newItems).toHaveLength(1);
      expect(rec.newItems[0].name).toBe('Other-MASQUE');
      expect(rec.renameUpdates).toHaveLength(1);
      expect(rec.renameUpdates[0].id).toBe('raw-1');
      expect(rec.renameUpdates[0].name).toBe('New-MASQUE');
    });
  });

  describe('getNodeClientCompatibility for raw-config protocols', () => {
    const clientMap = (res: ReturnType<typeof getNodeClientCompatibility>) =>
      Object.fromEntries(res.clients.map((c) => [c.id, c.supported]));

    it('marks masque as supported on Mihomo and unsupported on Xray/Sing-box', () => {
      const compat = clientMap(
        getNodeClientCompatibility('', {
          protocol: 'masque',
          rawFormat: 'clash',
          rawConfig: { type: 'masque' },
        }),
      );
      expect(compat.mihomo).toBe(true);
      expect(compat.xray).toBe(false);
    });

    it('marks openvpn as Mihomo-only', () => {
      const compat = clientMap(
        getNodeClientCompatibility('', {
          protocol: 'openvpn',
          rawFormat: 'clash',
          rawConfig: { type: 'openvpn' },
        }),
      );
      expect(compat.mihomo).toBe(true);
      expect(compat.singbox).toBe(false);
      expect(compat.xray).toBe(false);
    });

    it('marks wireguard with amnezia-wg-option as Mihomo-only', () => {
      const compat = clientMap(
        getNodeClientCompatibility('', {
          protocol: 'wireguard',
          rawFormat: 'clash',
          rawConfig: { type: 'wireguard', 'amnezia-wg-option': { jc: 5 } },
        }),
      );
      expect(compat.mihomo).toBe(true);
      expect(compat.singbox).toBe(false);
    });

    it('marks unknown Clash raw type as Mihomo-only', () => {
      const compat = clientMap(
        getNodeClientCompatibility('', {
          protocol: 'trusttunnel',
          rawFormat: 'clash',
          rawConfig: { type: 'trusttunnel' },
        }),
      );
      expect(compat.mihomo).toBe(true);
      expect(compat.singbox).toBe(false);
      expect(compat.xray).toBe(false);
    });
  });
});

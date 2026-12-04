import { beforeEach, describe, expect, it, vi } from 'vitest';
import { createPinia, setActivePinia } from 'pinia';
import {
  collectNodeAttributeOptions,
  filterManualNodes,
  getManualNodeProtocol,
} from '@/composables/manual-nodes/filters.js';
import { useManualNodes } from '@/composables/useManualNodes.js';
import { useDataStore } from '@/stores/useDataStore.js';
import { getCountrySearchAliases } from '@/constants/manual-node-country-aliases.js';
import { extractHostAndPort } from '@/lib/utils.js';

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({ showToast: vi.fn() }),
}));

vi.mock('@/utils/ping.js', async (importOriginal) => ({
  ...(await importOriginal()),
  pingNode: vi.fn(),
}));

describe('manual node dynamic attribute filtering', () => {
  const nodes = [
    { id: 'n1', name: 'EUSA|HY2', url: 'hysteria2://pass@1.1.1.1:443#EUSA', tags: ['Evoxt'], enabled: true },
    { id: 'n2', name: 'EUSA|CDN', url: 'vless://uuid@cf.libk.top:443?type=xhttp#CDN', tags: ['Evoxt'], enabled: true },
    { id: 'n3', name: 'AJPA|TU5', url: 'tuic://uuid:pass@54.65.1.1:443#AJPA', tags: ['AWS'], enabled: true },
    { id: 'n4', name: 'CN-Relay', url: 'trojan://pass@114.114.114.114:443#Relay', tags: ['AWS'], enabled: true },
  ];

  const inspectMap = {
    n1: { ip: '23.27.142.180', countryCode: 'US', country: '美国', flag: '🇺🇸', networkType: 'direct', isRelay: false },
    n2: { ip: '172.64.146.66', countryCode: 'CA', country: '加拿大', flag: '🇨🇦', networkType: 'cdn', isRelay: false },
    n3: { ip: '54.65.1.1', countryCode: 'JP', country: '日本', flag: '🇯🇵', networkType: 'direct', isRelay: false },
    n4: { ip: '114.114.114.114', countryCode: 'CN', country: '中国', flag: '🇨🇳', networkType: 'relay', isRelay: true },
  };

  beforeEach(() => {
    setActivePinia(createPinia());
    localStorage.clear();
  });

  it('collects protocol, network, and non-relay country options accurately', () => {
    expect(getManualNodeProtocol('hy2://pass@1.1.1.1:443')).toBe('hysteria2');
    expect(getManualNodeProtocol('vless://u@a.com:443')).toBe('vless');

    const opts = collectNodeAttributeOptions(nodes, inspectMap);
    expect(opts.protocols.map((p) => p.value).sort()).toEqual(['hysteria2', 'trojan', 'tuic', 'vless']);
    expect(opts.networks).toEqual([
      { value: 'direct', count: 2 },
      { value: 'cdn', count: 1 },
      { value: 'relay', count: 1 },
    ]);
    // Relay (CN) should not appear in country chips since it is represented under network=relay
    expect(opts.countries.map((c) => c.value).sort()).toEqual(['CA', 'JP', 'US']);
    expect(opts.countries.find((c) => c.value === 'US')?.label).toBe('🇺🇸 美国');

    // Even stale/legacy cached inspect info without flag and with English country names formats with flag + Chinese label
    const legacyOpts = collectNodeAttributeOptions(nodes.slice(0, 2), {
      n1: { ip: '23.27.142.180', countryCode: 'US', country: 'United States', networkType: 'direct', isRelay: false },
      n2: { ip: '172.64.146.66', countryCode: 'HK', country: 'Hong Kong', networkType: 'cdn', isRelay: false },
    });
    expect(legacyOpts.countries.find((c) => c.value === 'US')?.label).toBe('🇺🇸 美国');
    expect(legacyOpts.countries.find((c) => c.value === 'HK')?.label).toBe('🇭🇰 香港');
  });

  it('filters nodes by combinations of tags, protocol, country, network, and resolved IP search', () => {
    expect(
      filterManualNodes(
        nodes,
        '',
        ['Evoxt'],
        { protocol: 'hysteria2', country: 'US', network: 'direct' },
        inspectMap,
      ).map((n) => n.id),
    ).toEqual(['n1']);

    expect(filterManualNodes(nodes, '', [], { network: 'cdn' }, inspectMap).map((n) => n.id)).toEqual(['n2']);
    expect(filterManualNodes(nodes, '', [], { network: 'relay' }, inspectMap).map((n) => n.id)).toEqual(['n4']);
    expect(filterManualNodes(nodes, '', [], { country: 'JP' }, inspectMap).map((n) => n.id)).toEqual(['n3']);

    // Search by resolved IP or detected country name
    expect(filterManualNodes(nodes, '172.64.146.66', [], {}, inspectMap).map((n) => n.id)).toEqual(['n2']);
    expect(filterManualNodes(nodes, '日本', [], {}, inspectMap).map((n) => n.id)).toEqual(['n3']);
  });

  it('hydrates inspect cache from localStorage on init and toggles attribute filters without mutating node.tags', () => {
    const expiresAt = Date.now() + 60 * 60 * 1000;
    localStorage.setItem(
      'mihub_node_inspect_cache_v1',
      JSON.stringify({
        [nodes[0].url]: { data: inspectMap.n1, expiresAt },
        [nodes[1].url]: { data: inspectMap.n2, expiresAt },
      }),
    );

    const dataStore = useDataStore();
    dataStore.overwriteSubscriptions(nodes);

    const {
      nodeInspectMap,
      attrFilters,
      paginatedManualNodes,
      toggleProtocolFilter,
      toggleCountryFilter,
      toggleNetworkFilter,
      clearAttrFilters,
    } = useManualNodes(() => {});

    expect(nodeInspectMap.value.n1?.ip).toBe('23.27.142.180');
    expect(nodeInspectMap.value.n2?.networkType).toBe('cdn');

    toggleNetworkFilter('cdn');
    expect(attrFilters.value.network).toBe('cdn');
    expect(paginatedManualNodes.value.map((n) => n.id)).toEqual(['n2']);

    // Toggling same filter again clears it
    toggleNetworkFilter('cdn');
    expect(attrFilters.value.network).toBe('');
    expect(paginatedManualNodes.value).toHaveLength(4);

    toggleProtocolFilter('hysteria2');
    toggleCountryFilter('US');
    expect(paginatedManualNodes.value.map((n) => n.id)).toEqual(['n1']);

    clearAttrFilters();
    expect(paginatedManualNodes.value).toHaveLength(4);
    // Original node tags remain completely untouched
    expect(dataStore.subscriptions[0].tags).toEqual(['Evoxt']);
  });

  it('identifies mierus:// as mieru protocol', () => {
    expect(getManualNodeProtocol('mierus://user:pass@host.example.com?port=19488#m')).toBe('mieru');
  });

  it('matches server domain, IPv4, IPv6, and VMess host while ignoring query-parameter noise', () => {
    const vmessPayload = Buffer.from(
      JSON.stringify({ v: '2', ps: 'VMess-SG', add: 'vmess.edge.example.net', port: '443', id: 'uuid' }),
      'utf8',
    ).toString('base64');

    const hostNodes = [
      {
        id: 'd1',
        name: 'HK-Line',
        url: 'vless://uuid@hk.node.example.com:443?sni=noise.example.org&host=cdn.noise.net#HK-Line',
        enabled: true,
      },
      {
        id: 'ip4',
        name: 'US-Direct',
        url: 'trojan://pass@203.0.113.10:443#US-Direct',
        enabled: true,
      },
      {
        id: 'ip6',
        name: 'JP-v6',
        url: 'hysteria2://pass@[2001:db8::42]:443#JP-v6',
        enabled: true,
      },
      {
        id: 'vm',
        name: 'VMess-SG',
        url: `vmess://${vmessPayload}`,
        enabled: true,
      },
    ];

    expect(filterManualNodes(hostNodes, 'hk.node.example.com').map((n) => n.id)).toEqual(['d1']);
    expect(filterManualNodes(hostNodes, '203.0.113.10').map((n) => n.id)).toEqual(['ip4']);
    expect(filterManualNodes(hostNodes, '2001:db8::42').map((n) => n.id)).toEqual(['ip6']);
    expect(filterManualNodes(hostNodes, '[2001:db8::42]').map((n) => n.id)).toEqual(['ip6']);
    expect(filterManualNodes(hostNodes, 'vmess.edge.example.net').map((n) => n.id)).toEqual(['vm']);

    // Query parameter noise must not match
    expect(filterManualNodes(hostNodes, 'noise.example.org')).toEqual([]);
    expect(filterManualNodes(hostNodes, 'cdn.noise.net')).toEqual([]);
  });

  it('matches host:port, uppercase VMESS://, AEAD vmess://uuid@host:port, and full-base64 ss:// URIs', () => {
    const uppercaseVmessPayload = Buffer.from(
      JSON.stringify({ v: '2', ps: 'Upper-VMess', add: 'upper-vmess.example.com', port: '8443', id: 'uuid' }),
      'utf8',
    ).toString('base64');
    const fullSsBase64 = Buffer.from('chacha20-ietf-poly1305:pw123@legacy-ss.example.net:9001', 'utf8').toString(
      'base64',
    );

    const edgeNodes = [
      {
        id: 'upper-vm',
        name: 'Upper-VMess',
        url: `VMESS://${uppercaseVmessPayload}`,
        enabled: true,
      },
      {
        id: 'aead-vm',
        name: 'AEAD-VMess',
        url: 'vmess://11111111-2222-3333-4444-555555555555@aead-vmess.example.org:9443?security=tls#AEAD-VMess',
        enabled: true,
      },
      {
        id: 'legacy-ss',
        name: 'Legacy-SS',
        url: `ss://${fullSsBase64}#Legacy-SS`,
        enabled: true,
      },
      {
        id: 'wg-bare',
        name: 'WG-Bare',
        url: 'wireguard://privkey@wg-domain.example.com?publickey=pubkey#WG-Bare',
        enabled: true,
      },
    ];

    expect(filterManualNodes(edgeNodes, 'upper-vmess.example.com:8443').map((n) => n.id)).toEqual(['upper-vm']);
    expect(filterManualNodes(edgeNodes, 'aead-vmess.example.org').map((n) => n.id)).toEqual(['aead-vm']);
    expect(filterManualNodes(edgeNodes, 'aead-vmess.example.org:9443').map((n) => n.id)).toEqual(['aead-vm']);
    expect(filterManualNodes(edgeNodes, 'legacy-ss.example.net').map((n) => n.id)).toEqual(['legacy-ss']);
    expect(filterManualNodes(edgeNodes, 'wg-domain.example.com').map((n) => n.id)).toEqual(['wg-bare']);

    expect(extractHostAndPort(`VMESS://${uppercaseVmessPayload}`)).toEqual({
      host: 'upper-vmess.example.com',
      port: '8443',
    });
    expect(
      extractHostAndPort('vmess://11111111-2222-3333-4444-555555555555@aead-vmess.example.org:9443?security=tls'),
    ).toEqual({
      host: 'aead-vmess.example.org',
      port: '9443',
    });
    expect(extractHostAndPort('mierus://user:pass@host.example.com?port=19488&protocol=TCP#Mieru')).toEqual({
      host: 'host.example.com',
      port: '19488',
    });

    expect(getCountrySearchAliases('hk')).toContain('香港');
    expect(getCountrySearchAliases('uk')).toContain('英国');
    expect(getCountrySearchAliases('usa')).toContain('美国');
  });
});

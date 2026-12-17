import { beforeEach, describe, expect, it, vi } from 'vitest';
import { createPinia, setActivePinia } from 'pinia';
import {
  collectNodeAttributeOptions,
  filterManualNodes,
  getManualNodeProtocol,
} from '@/composables/manual-nodes/filters.js';
import { useManualNodes } from '@/composables/useManualNodes.js';
import { useDataStore } from '@/stores/useDataStore.js';
import { useSettingsStore } from '@/stores/useSettingsStore.js';
import { DEFAULT_NODE_PROBE_CONFIG } from '@/core/domain/default-settings.js';
import { getCountrySearchAliases } from '@/constants/manual-node-country-aliases.js';
import { extractHostAndPort } from '@/lib/utils.js';

const mockRequest = vi.fn();

vi.mock('@/lib/http.js', async () => {
  const actual = await vi.importActual('@/lib/http.js');
  return {
    ...actual,
    request: (...args) => mockRequest(...args),
  };
});

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({ showToast: vi.fn() }),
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
    mockRequest.mockReset();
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
    expect(opts.countries.find((c) => c.value === 'US')?.label).toBe('美国');

    // Even stale/legacy cached inspect info without flag and with English country names formats with Chinese label
    const legacyOpts = collectNodeAttributeOptions(nodes.slice(0, 2), {
      n1: { ip: '23.27.142.180', countryCode: 'US', country: 'United States', networkType: 'direct', isRelay: false },
      n2: { ip: '172.64.146.66', countryCode: 'HK', country: 'Hong Kong', networkType: 'cdn', isRelay: false },
    });
    expect(legacyOpts.countries.find((c) => c.value === 'US')?.label).toBe('美国');
    expect(legacyOpts.countries.find((c) => c.value === 'HK')?.label).toBe('香港');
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

  it('includes probed cross-region relay nodes under both network=relay and exit country filters and searches exitIp', () => {
    const relayProbedMap = {
      ...inspectMap,
      n5: {
        ip: '18.162.97.202',
        countryCode: 'HK',
        country: '香港',
        flag: '🇭🇰',
        asn: 'AS16509',
        exitIp: '139.190.108.69',
        exitCountryCode: 'ID',
        exitCountry: '印尼',
        exitFlag: '🇮🇩',
        exitAsn: 'AS17451',
        networkType: 'relay',
        isRelay: true,
        relayReason: 'country_mismatch',
        effectiveCountryCode: 'ID',
      },
    };
    const extendedNodes = [
      ...nodes,
      {
        id: 'n5',
        name: 'ID-BZ3|HK中转',
        url: 'tuic://u:p@no.ahka.ijg.cc:14596#ID-BZ3',
        tags: ['Biznet'],
        enabled: true,
      },
    ];

    const opts = collectNodeAttributeOptions(extendedNodes, relayProbedMap);
    expect(opts.networks.find((n) => n.value === 'relay')?.count).toBe(2);
    expect(opts.countries.find((c) => c.value === 'ID')?.label).toBe('印尼');
    expect(opts.countries.find((c) => c.value === 'HK')).toBeUndefined();

    expect(
      filterManualNodes(extendedNodes, '', [], { network: 'relay', country: 'ID' }, relayProbedMap).map((n) => n.id),
    ).toEqual(['n5']);
    expect(filterManualNodes(extendedNodes, '139.190.108.69', [], {}, relayProbedMap).map((n) => n.id)).toEqual(['n5']);
  });

  it('derives nodeInspectMap & pingResults from dataStore and patches agent probes', async () => {
    const dataStore = useDataStore();
    dataStore.overwriteSubscriptions(
      nodes.map((n) => ({
        ...n,
        ...(inspectMap[n.id] ? { network: inspectMap[n.id] } : {}),
        ...(n.id === 'n1'
          ? {
              probe: {
                status: 'ok',
                latency: 180,
                mode: 'tcping',
                testedAt: '2026-12-04T14:00:00Z',
              },
            }
          : {}),
      })),
    );

    const {
      nodeInspectMap,
      pingResults,
      attrFilters,
      paginatedManualNodes,
      toggleProtocolFilter,
      toggleCountryFilter,
      toggleNetworkFilter,
      clearAttrFilters,
      setPingMode,
      pingNodeId,
    } = useManualNodes();

    expect(nodeInspectMap.value.n1?.ip).toBe('23.27.142.180');
    expect(nodeInspectMap.value.n2?.networkType).toBe('cdn');
    expect(pingResults.value.n1).toEqual({
      status: 'ok',
      latency: 180,
      mode: 'tcping',
      testedAt: '2026-12-04T14:00:00Z',
    });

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

    // Agent core probe response with persisted probes & networks updates dataStore directly
    mockRequest.mockResolvedValueOnce({
      success: true,
      probeCore: 'sing-box',
      testedAt: '2026-12-04T14:05:00Z',
      results: [
        {
          id: 'n1',
          url: nodes[0].url,
          ok: true,
          latencyMs: 320,
          probeMode: 'core',
          coreEngine: 'sing-box',
          exitIp: '139.190.108.69',
          country: 'ID',
          asn: 'AS17451',
          org: 'Biznet',
        },
      ],
      probes: {
        n1: {
          status: 'ok',
          latency: 320,
          mode: 'agent',
          probeMode: 'core',
          coreEngine: 'sing-box',
          testedAt: '2026-12-04T14:05:00Z',
        },
      },
      networks: {
        n1: {
          ip: '23.27.142.180',
          countryCode: 'US',
          exitIp: '139.190.108.69',
          exitCountryCode: 'ID',
          exitCountry: '印尼',
          exitFlag: '🇮🇩',
          exitAsn: 'AS17451',
          exitOrg: 'Biznet',
          networkType: 'relay',
          isRelay: true,
          relayReason: 'country_mismatch',
          effectiveCountryCode: 'ID',
        },
      },
    });
    setPingMode('agent');
    await pingNodeId('n1');

    expect(nodeInspectMap.value.n1?.isRelay).toBe(true);
    expect(nodeInspectMap.value.n1?.relayReason).toBe('country_mismatch');
    expect(nodeInspectMap.value.n1?.exitCountryCode).toBe('ID');
    expect(pingResults.value.n1?.mode).toBe('agent');
    expect(pingResults.value.n1?.latency).toBe(320);
    expect(pingResults.value.n1?.exitIp).toBe('139.190.108.69');
    expect(dataStore.subscriptions[0].network?.isRelay).toBe(true);
    expect(dataStore.subscriptions[0].probe?.latency).toBe(320);
  });

  it('falls back from agent mode to tcping and blocks switching to agent when no probe cores are installed', async () => {
    const settingsStore = useSettingsStore();
    settingsStore.updateConfig({
      nodeProbeConfig: { ...DEFAULT_NODE_PROBE_CONFIG, preset: 'standard' },
    });
    const dataStore = useDataStore();
    dataStore.overwriteSubscriptions(nodes);

    const { pingMode, availableProbeCores, refreshProbeCores, setPingMode } = useManualNodes();
    expect(pingMode.value).toBe('agent');

    mockRequest.mockResolvedValueOnce({
      success: true,
      engines: {
        'sing-box': { engine: 'sing-box', detected: { Engine: '', Path: '', Source: '' } },
        xray: { engine: 'xray', detected: { Engine: '', Path: '', Source: '' } },
      },
    });

    const detected = await refreshProbeCores();
    expect(detected).toEqual([]);
    expect(availableProbeCores.value).toEqual([]);
    expect(pingMode.value).toBe('tcping');

    setPingMode('agent');
    expect(pingMode.value).toBe('tcping');
  });

  it('maps backend probeMode=unsupported agent results to status=unsupported and persists on node', async () => {
    const dataStore = useDataStore();
    dataStore.overwriteSubscriptions(nodes);

    const { pingResults, setPingMode, pingNodeId } = useManualNodes();

    mockRequest.mockResolvedValueOnce({
      success: true,
      probeCore: 'xray',
      testedAt: '2026-12-04T14:06:00Z',
      results: [
        {
          id: 'n3',
          url: nodes[2].url,
          ok: false,
          latencyMs: 0,
          probeMode: 'unsupported',
          error: '协议 TUIC 需要 sing-box 内核',
        },
      ],
    });

    setPingMode('agent');
    await pingNodeId('n3');

    expect(pingResults.value.n3).toEqual({
      status: 'unsupported',
      latency: -1,
      mode: 'agent',
      probeMode: 'unsupported',
      coreEngine: 'xray',
      message: '协议 TUIC 需要 sing-box 内核',
      testedAt: '2026-12-04T14:06:00Z',
    });
  });

  it('identifies mierus:// as mieru and ssd:// as ssd protocol', () => {
    expect(getManualNodeProtocol('mierus://user:pass@host.example.com?port=19488#m')).toBe('mieru');
    expect(getManualNodeProtocol('ssd://eyJzZXJ2ZXJzIjpbXX0=#ssd-node')).toBe('ssd');
    const opts = collectNodeAttributeOptions(
      [{ id: 's1', name: 'SSD-Node', url: 'ssd://eyJzZXJ2ZXJzIjpbXX0=#ssd-node', enabled: true }],
      {},
    );
    expect(opts.protocols).toEqual([{ value: 'ssd', label: 'SSD', count: 1 }]);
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

  it('defaults to standard L3 preset in settingsStore and preserves explicit preset choice across core refresh', async () => {
    const dataStore = useDataStore();
    const settingsStore = useSettingsStore();
    dataStore.overwriteSubscriptions(nodes);

    const { probePreset, pingMode, agentProbeMode, setProbePreset, refreshProbeCores } = useManualNodes();
    expect(probePreset.value).toBe('standard');
    expect(pingMode.value).toBe('agent');
    expect(agentProbeMode.value).toBe('geo');

    setProbePreset('speed');
    expect(probePreset.value).toBe('speed');
    expect(agentProbeMode.value).toBe('speed');
    expect(settingsStore.config.nodeProbeConfig?.preset).toBe('speed');

    setProbePreset('tcping');
    expect(probePreset.value).toBe('tcping');
    expect(pingMode.value).toBe('tcping');

    mockRequest.mockResolvedValueOnce({
      success: true,
      engines: {
        'sing-box': { engine: 'sing-box', detected: { Engine: 'sing-box', Path: '/usr/bin/sing-box', Source: 'env' } },
      },
    });
    const detected = await refreshProbeCores();
    expect(detected).toEqual(['sing-box']);
    expect(probePreset.value).toBe('tcping');

    setProbePreset('inspect');
    expect(probePreset.value).toBe('inspect');
  });
});

import { describe, expect, it, vi } from 'vitest';
import { mount } from '@vue/test-utils';
import { createPinia } from 'pinia';
import { createI18n } from '@/i18n/index.js';
import ManualNodeCard from '@/components/nodes/ManualNodeCard.vue';
import NodeDetailModal from '@/components/modals/NodeDetailModal.vue';

vi.mock('@/lib/api/resources.js', () => ({
  parseNodeDetailApi: vi.fn().mockResolvedValue({ parsed: false }),
}));

describe('manual node relay UI rendering', () => {
  const relayNode = {
    id: 'n-hk-id',
    name: 'ID-BZ3 | HK中转 | TU5',
    url: 'tuic://uuid:pass@no.ahka.ijg.cc:14596#ID-BZ3',
    enabled: true,
    tags: ['Biznet'],
  };

  const relayInspectInfo = {
    id: 'n-hk-id',
    ip: '18.162.97.202',
    isDomain: true,
    countryCode: 'HK',
    country: '香港',
    flag: '🇭🇰',
    asn: 'AS16509',
    org: 'Amazon.com, Inc.',
    exitIp: '139.190.108.69',
    exitCountryCode: 'ID',
    exitCountry: '印尼',
    exitFlag: '🇮🇩',
    exitAsn: 'AS17451',
    exitOrg: 'PT Biznet Gio Nusantara',
    networkType: 'relay',
    isRelay: true,
    relayReason: 'country_mismatch',
    effectiveCountryCode: 'ID',
  };

  it('renders exit country badge, plain relay badge, entry→exit IP line, and deduplicated ping pill on ManualNodeCard', async () => {
    const wrapper = mount(ManualNodeCard, {
      props: {
        node: relayNode,
        inspectInfo: relayInspectInfo,
        pingResult: {
          status: 'ok',
          latency: 480,
          mode: 'agent',
          country: 'ID',
          exitIp: '139.190.108.69',
          speedMbps: 35.91,
          coreEngine: 'sing-box',
          probeMode: 'core',
        },
      },
      global: {
        plugins: [createPinia(), createI18n({ initialLocale: 'zh-CN' })],
      },
    });

    const countryBadge = wrapper.get('[data-testid="manual-node-country-badge"]');
    expect(countryBadge.get('[data-testid="country-flag"]').text()).toBe('🇮🇩');
    expect(countryBadge.text()).toContain('印尼');
    expect(countryBadge.attributes('title')).toContain('落地: 印尼');
    await countryBadge.trigger('click');
    expect(wrapper.emitted('filter-country')?.[0]).toEqual(['ID']);

    const networkBadge = wrapper.get('[data-testid="manual-node-network-badge"]');
    expect(networkBadge.text()).toBe('中转');
    expect(networkBadge.attributes('title')).toContain('入口: HK 香港 (18.162.97.202 · AS16509 · Amazon.com, Inc.)');
    expect(networkBadge.attributes('title')).toContain(
      '落地: ID 印尼 (139.190.108.69 · AS17451 · PT Biznet Gio Nusantara)',
    );
    await networkBadge.trigger('click');
    expect(wrapper.emitted('filter-network')?.[0]).toEqual(['relay']);

    const ipLine = wrapper.get('[data-testid="manual-node-resolved-ip"]');
    expect(ipLine.text()).toContain('18.162.97.202');
    expect(ipLine.text()).toContain('139.190.108.69');
    expect(ipLine.text()).not.toContain('→');
    expect(ipLine.find('[data-testid="manual-node-ip-arrow"]').exists()).toBe(true);
    expect(ipLine.attributes('title')).toContain('18.162.97.202');
    expect(ipLine.attributes('title')).toContain('139.190.108.69');

    // Ping pill should show latency & speed in MB/s without duplicating ID country code
    const cardText = wrapper.text();
    expect(cardText).toContain('480ms');
    expect(cardText).toContain('4.49MB/s');
    expect(wrapper.find('[title*="4.49 MB/s"]').exists()).toBe(true);
    expect(wrapper.findAll('span').some((s) => s.text() === 'ID')).toBe(false);
  });

  it('renders plain relay badge without entry prefix when same-region cross-ASN relay occurs', () => {
    const wrapper = mount(ManualNodeCard, {
      props: {
        node: relayNode,
        inspectInfo: {
          ...relayInspectInfo,
          exitCountryCode: 'HK',
          exitCountry: '香港',
          exitFlag: '🇭🇰',
          relayReason: 'asn_mismatch',
          effectiveCountryCode: 'HK',
        },
      },
      global: {
        plugins: [createPinia(), createI18n({ initialLocale: 'zh-CN' })],
      },
    });

    expect(wrapper.get('[data-testid="manual-node-network-badge"]').text()).toBe('中转');
  });

  it('renders entry and exit network details cleanly in NodeDetailModal', () => {
    const wrapper = mount(NodeDetailModal, {
      props: {
        show: true,
        node: relayNode,
        inspectInfo: relayInspectInfo,
      },
      global: {
        plugins: [createPinia(), createI18n({ initialLocale: 'zh-CN' })],
        stubs: { Teleport: true },
      },
    });

    const text = wrapper.text();
    expect(text).toContain('中转 (HK → ID 跨地区)');
    expect(text).toContain('入口 IP');
    expect(text).toContain('18.162.97.202');
    expect(text).toContain('入口 ASN');
    expect(text).toContain('AS16509');
    expect(text).toContain('落地 IP');
    expect(text).toContain('139.190.108.69');
    expect(text).toContain('落地地区');
    expect(text).toContain('印尼 (ID)');
    expect(text).toContain('落地 ASN');
    expect(text).toContain('AS17451');

    const flagTexts = wrapper.findAll('[data-testid="country-flag"]').map((el) => el.text());
    expect(flagTexts).toContain('🇭🇰');
    expect(flagTexts).toContain('🇮🇩');
  });

  it('renders missing-core short pill and exact error tooltip for agent unsupported results on ManualNodeCard', () => {
    const wrapper = mount(ManualNodeCard, {
      props: {
        node: {
          id: 'n-tuic',
          name: 'ID-BZ1 | HK中转 | TU5',
          url: 'tuic://uuid:pass@no.ahka.ijg.cc:33307#TU5',
          enabled: true,
        },
        pingResult: {
          status: 'unsupported',
          latency: -1,
          mode: 'agent',
          probeMode: 'unsupported',
          message: '协议 TUIC 需要 sing-box 内核',
        },
      },
      global: {
        plugins: [createPinia(), createI18n({ initialLocale: 'zh-CN' })],
      },
    });

    const pill = wrapper.find('[title="协议 TUIC 需要 sing-box 内核"]');
    expect(pill.exists()).toBe(true);
    expect(pill.text()).toBe('缺内核');
    expect(wrapper.text()).not.toContain('不通');
  });

  it('includes relative testedAt timestamp in ManualNodeCard ping tooltip', () => {
    const recentIso = new Date(Date.now() - 5 * 60 * 1000).toISOString();
    const wrapper = mount(ManualNodeCard, {
      props: {
        node: relayNode,
        inspectInfo: relayInspectInfo,
        pingResult: {
          status: 'ok',
          latency: 210,
          mode: 'tcping',
          testedAt: recentIso,
        },
      },
      global: {
        plugins: [createPinia(), createI18n({ initialLocale: 'zh-CN' })],
      },
    });

    const pill = wrapper.find('[title*="5 分钟前"]');
    expect(pill.exists()).toBe(true);
    expect(pill.attributes('title')).toContain('服务端 TCPing: 210ms');
  });

  it('renders dual-stack badge without arrow and shows both IPv4 & IPv6 details in tooltip', () => {
    const wrapper = mount(ManualNodeCard, {
      props: {
        node: {
          id: 'n-oci-dual',
          name: 'US-OCI4 | TU5',
          url: 'tuic://uuid:pass@no.ousd.ijg.cc:51888#US-OCI4',
          enabled: true,
        },
        inspectInfo: {
          id: 'n-oci-dual',
          ip: '129.213.115.209',
          isDomain: true,
          countryCode: 'US',
          country: '美国',
          flag: '🇺🇸',
          asn: 'AS31898',
          org: 'Oracle Corporation',
          exitIp: '2603:c020:400a:1234::1',
          exitCountryCode: 'US',
          exitCountry: '美国',
          exitFlag: '🇺🇸',
          exitAsn: 'AS31898',
          exitOrg: 'Oracle Corporation',
          networkType: 'direct',
          isRelay: false,
          relayReason: 'verified_direct',
          effectiveCountryCode: 'US',
        },
      },
      global: {
        plugins: [createPinia(), createI18n({ initialLocale: 'zh-CN' })],
      },
    });

    const ipLine = wrapper.get('[data-testid="manual-node-resolved-ip"]');
    expect(ipLine.text()).toContain('129.213.115.209');
    expect(ipLine.find('[data-testid="manual-node-dual-stack-badge"]').text()).toBe('双栈');
    expect(ipLine.find('[data-testid="manual-node-ip-arrow"]').exists()).toBe(false);
    expect(ipLine.attributes('title')).toContain('IPv4: US 美国 (129.213.115.209 · AS31898 · Oracle Corporation)');
    expect(ipLine.attributes('title')).toContain(
      'IPv6: US 美国 (2603:c020:400a:1234::1 · AS31898 · Oracle Corporation)',
    );
  });

  it('shows unified detailed IP tooltips for both domain-resolved and IP-literal direct nodes', () => {
    const domainWrapper = mount(ManualNodeCard, {
      props: {
        node: {
          id: 'n-gcp-domain',
          name: 'US-GCP2 | TU5',
          url: 'tuic://uuid:pass@no.gusb.ijg.cc:51888#US-GCP2',
          enabled: true,
        },
        inspectInfo: {
          id: 'n-gcp-domain',
          ip: '35.212.143.49',
          isDomain: true,
          countryCode: 'US',
          country: '美国',
          flag: '🇺🇸',
          asn: 'AS43515',
          org: 'Google Cloud (us-west1)',
          exitIp: '35.212.143.49',
          networkType: 'direct',
          isRelay: false,
          relayReason: 'verified_direct',
        },
      },
      global: {
        plugins: [createPinia(), createI18n({ initialLocale: 'zh-CN' })],
      },
    });
    const domainTitle = domainWrapper.get('[data-testid="manual-node-resolved-ip"]').attributes('title');
    expect(domainTitle).toContain('直连 (已核验): US 美国 (35.212.143.49 · AS43515 · Google Cloud (us-west1))');

    const literalWrapper = mount(ManualNodeCard, {
      props: {
        node: {
          id: 'n-socks-ip',
          name: 'Webshare-9 | SOCKS5',
          url: 'socks5://u:p@104.164.49.38:7693#Webshare-9',
          enabled: true,
        },
        inspectInfo: {
          id: 'n-socks-ip',
          ip: '104.164.49.38',
          isDomain: false,
          countryCode: 'US',
          country: '美国',
          flag: '🇺🇸',
          asn: 'AS53667',
          org: 'FranTech Solutions',
          networkType: 'direct',
          isRelay: false,
        },
      },
      global: {
        plugins: [createPinia(), createI18n({ initialLocale: 'zh-CN' })],
      },
    });
    const hostEl = literalWrapper.find('[title*="104.164.49.38:7693"]');
    expect(hostEl.exists()).toBe(true);
    expect(hostEl.attributes('title')).toContain('直连: US 美国 (104.164.49.38 · AS53667 · FranTech Solutions)');
  });

  it('does not duplicate exit IP or conflicting ASN in NodeDetailModal for same-IP verified direct nodes', () => {
    const wrapper = mount(NodeDetailModal, {
      props: {
        show: true,
        node: {
          id: 'n-gcp-same',
          name: 'US-GCP2 | TU5',
          url: 'tuic://uuid:pass@no.gusb.ijg.cc:51888#US-GCP2',
          enabled: true,
        },
        inspectInfo: {
          id: 'n-gcp-same',
          ip: '35.212.143.49',
          isDomain: true,
          countryCode: 'US',
          country: '美国',
          flag: '🇺🇸',
          asn: 'AS43515',
          org: 'Google Cloud (us-west1)',
          exitIp: '35.212.143.49',
          exitCountryCode: 'US',
          exitCountry: '美国',
          exitAsn: 'AS19527',
          exitOrg: 'Google LLC',
          networkType: 'direct',
          isRelay: false,
          relayReason: 'verified_direct',
        },
      },
      global: {
        plugins: [createPinia(), createI18n({ initialLocale: 'zh-CN' })],
        stubs: { Teleport: true },
      },
    });

    const text = wrapper.text();
    expect(text).toContain('直连 (已核验)');
    expect(text).toContain('35.212.143.49');
    expect(text).not.toContain('落地 IP');
    expect(text).not.toContain('AS19527');
  });
});

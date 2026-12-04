import { describe, expect, it } from 'vitest';
import { mount } from '@vue/test-utils';
import { createPinia } from 'pinia';
import { createI18n } from '@/i18n/index.js';
import ManualNodeCard from '@/components/nodes/ManualNodeCard.vue';
import NodeDetailModal from '@/components/modals/NodeDetailModal.vue';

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

  it('renders exit country badge, entry-prefixed relay badge, entry→exit IP line, and deduplicated ping pill on ManualNodeCard', async () => {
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
    expect(countryBadge.text()).toContain('🇮🇩 印尼');
    expect(countryBadge.attributes('title')).toContain('落地: 印尼');
    await countryBadge.trigger('click');
    expect(wrapper.emitted('filter-country')?.[0]).toEqual(['ID']);

    const networkBadge = wrapper.get('[data-testid="manual-node-network-badge"]');
    expect(networkBadge.text()).toBe('HK 中转');
    expect(networkBadge.attributes('title')).toContain('入口: HK 香港 (18.162.97.202 · AS16509 · Amazon.com, Inc.)');
    expect(networkBadge.attributes('title')).toContain(
      '落地: ID 印尼 (139.190.108.69 · AS17451 · PT Biznet Gio Nusantara)',
    );
    await networkBadge.trigger('click');
    expect(wrapper.emitted('filter-network')?.[0]).toEqual(['relay']);

    const ipLine = wrapper.get('[data-testid="manual-node-resolved-ip"]');
    expect(ipLine.text()).toBe('18.162.97.202 → 139.190.108.69');
    expect(ipLine.attributes('title')).toContain('18.162.97.202');
    expect(ipLine.attributes('title')).toContain('139.190.108.69');

    // Ping pill should show latency & speed without duplicating ID country code
    const cardText = wrapper.text();
    expect(cardText).toContain('480ms');
    expect(cardText).toContain('35.91M');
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
});

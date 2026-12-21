import { describe, expect, it } from 'vitest';
import { mount } from '@vue/test-utils';
import { createPinia } from 'pinia';
import NodeClientBadges from '@/components/nodes/NodeClientBadges.vue';
import ManualNodeCard from '@/components/nodes/ManualNodeCard.vue';
import { createI18n } from '@/i18n/index.js';

const sampleClientCompat = [
  { id: 'xray', label: 'Xray', supported: true },
  {
    id: 'singbox',
    label: 'Sing-box',
    supported: false,
    reasonKey: 'clientCompat.reasons.unsupportedTransport',
    reasonParams: { transport: 'xhttp' },
  },
  { id: 'mihomo', label: 'Mihomo', supported: true },
  { id: 'surge', label: 'Surge', supported: true },
  { id: 'loon', label: 'Loon', supported: true },
  { id: 'quanx', label: 'QuanX', supported: true },
  { id: 'shadowrocket', label: 'Shadowrocket', supported: true },
];

describe('NodeClientBadges & ManualNodeCard rendering', () => {
  it('renders nothing when clients array is empty or omitted', () => {
    const emptyWrapper = mount(NodeClientBadges, {
      props: { clients: [] },
      global: { plugins: [createI18n({ initialLocale: 'zh-CN' })] },
    });
    expect(emptyWrapper.find('[data-testid="node-client-compatibility"]').exists()).toBe(false);
  });

  it('renders supported and unsupported badges with clear visual states and i18n tooltips', () => {
    const wrapper = mount(NodeClientBadges, {
      props: { clients: sampleClientCompat },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
      },
    });

    const xrayBadge = wrapper.get('[data-testid="client-badge-xray"]');
    const singboxBadge = wrapper.get('[data-testid="client-badge-singbox"]');

    expect(xrayBadge.attributes('data-supported')).toBe('true');
    expect(xrayBadge.attributes('title')).toBe('Xray：支持');
    expect(xrayBadge.classes()).toContain('text-emerald-700');

    expect(singboxBadge.attributes('data-supported')).toBe('false');
    expect(singboxBadge.attributes('title')).toContain('Sing-box：不支持');
    expect(singboxBadge.attributes('title')).toContain('xhttp');
    expect(singboxBadge.classes()).toContain('line-through');
  });

  it('displays backend-provided clientCompat badges on ManualNodeCard', () => {
    const wrapper = mount(ManualNodeCard, {
      props: {
        node: {
          id: 'n1',
          name: 'HK XHTTP Reality',
          url: 'vless://11111111-1111-1111-1111-111111111111@example.com:443?type=xhttp&security=reality&pbk=abc#HK',
          enabled: true,
          tags: [],
          clientCompat: sampleClientCompat,
        },
      },
      global: {
        plugins: [createPinia(), createI18n({ initialLocale: 'zh-CN' })],
      },
    });

    const compatRow = wrapper.find('[data-testid="node-client-compatibility"]');
    expect(compatRow.exists()).toBe(true);
    expect(wrapper.get('[data-testid="client-badge-xray"]').attributes('data-supported')).toBe('true');
    expect(wrapper.get('[data-testid="client-badge-singbox"]').attributes('data-supported')).toBe('false');
  });
});

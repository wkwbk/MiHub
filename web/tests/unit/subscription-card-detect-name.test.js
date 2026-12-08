import { beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import Card from '@/components/subscriptions/Card.vue';
import { createI18n } from '@/i18n/index.js';
import { detectAirportName } from '@/lib/api.js';
import { clearDomainNameMemory, rememberDomainName } from '@/utils/domain-name-memory.js';

const showToastMock = vi.fn();

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({
    showToast: showToastMock,
  }),
}));

vi.mock('@/lib/api.js', () => ({
  detectAirportName: vi.fn(),
}));

function mountCard(subscriptionOverrides = {}) {
  return mount(Card, {
    props: {
      subscription: {
        id: 'sub_1',
        name: 'edgetunnel',
        url: 'https://wkwbk.eu.org/LISIR',
        enabled: true,
        nodeCount: 20,
        ...subscriptionOverrides,
      },
    },
    global: {
      plugins: [createI18n({ initialLocale: 'zh-CN' })],
      stubs: {
        Switch: { template: '<button class="switch-stub"></button>' },
      },
    },
  });
}

describe('Subscription Card detect-name behavior', () => {
  beforeEach(() => {
    clearDomainNameMemory();
    vi.clearAllMocks();
  });

  it('renders full domain wkwbk.eu.org instead of eu.org for wkwbk.eu.org URLs', () => {
    const wrapper = mountCard();
    const link = wrapper.get('a[href="https://wkwbk.eu.org"]');

    expect(link.text()).toBe('wkwbk.eu.org');
    expect(wrapper.text()).not.toMatch(/(^|\s)eu\.org(\s|$)/);
  });

  it('hides both detect-name and apply buttons when subscription.detectedName matches subscription.name', () => {
    const wrapper = mountCard({
      name: 'edgetunnel',
      detectedName: 'edgetunnel',
    });

    expect(wrapper.text()).not.toContain('识别名称');
    expect(wrapper.text()).not.toContain('应用');
  });

  it('hides detect-name button when remembered domain name matches subscription.name', () => {
    rememberDomainName('wkwbk.eu.org', 'edgetunnel');
    const wrapper = mountCard({
      name: 'edgetunnel',
    });

    expect(wrapper.text()).not.toContain('识别名称');
    expect(wrapper.text()).not.toContain('应用');
  });

  it('handles detect-name success and empty results appropriately', async () => {
    detectAirportName.mockResolvedValueOnce({ name: '极速云', rootDomain: 'wkwbk.eu.org' });
    const wrapper = mountCard({ name: '我的机场' });

    const detectBtn = wrapper.findAll('button').find((b) => b.text().trim() === '识别名称');
    expect(detectBtn).toBeDefined();

    await detectBtn.trigger('click');
    await flushPromises();

    expect(detectAirportName).toHaveBeenCalledWith('https://wkwbk.eu.org/LISIR');
    expect(showToastMock).toHaveBeenCalledWith('已识别到名称「极速云」', 'info');
    expect(wrapper.text()).toContain('极速云');

    const applyBtn = wrapper.findAll('button').find((b) => b.text().trim() === '应用');
    expect(applyBtn).toBeDefined();
    await applyBtn.trigger('click');
    expect(wrapper.emitted('applyDetectedName')).toEqual([['极速云']]);

    // Empty detection result shows warning toast with domain and keeps detect button
    showToastMock.mockClear();
    detectAirportName.mockResolvedValueOnce({ name: '', rootDomain: 'wkwbk.eu.org' });
    const emptyWrapper = mountCard({ name: '我的机场' });
    const emptyDetectBtn = emptyWrapper.findAll('button').find((b) => b.text().trim() === '识别名称');
    await emptyDetectBtn.trigger('click');
    await flushPromises();

    expect(showToastMock).toHaveBeenCalledWith('未能从 wkwbk.eu.org 官网识别到有效名称', 'warning');
    expect(emptyWrapper.findAll('button').find((b) => b.text().trim() === '识别名称')).toBeDefined();
  });

  it('resets localDetectedName when subscription.url prop changes', async () => {
    detectAirportName.mockResolvedValueOnce({ name: '机场A', rootDomain: 'airport.com' });
    const wrapper = mountCard({
      name: '测试机场',
      url: 'https://a.airport.com/sub',
    });

    const detectBtn = wrapper.findAll('button').find((b) => b.text().trim() === '识别名称');
    await detectBtn.trigger('click');
    await flushPromises();
    expect(wrapper.text()).toContain('机场A');

    await wrapper.setProps({
      subscription: {
        id: 'sub_1',
        name: '测试机场',
        url: 'https://b.other.com/sub',
        enabled: true,
        nodeCount: 20,
      },
    });

    expect(wrapper.text()).not.toContain('机场A');
    expect(wrapper.text()).toContain('other.com');
    expect(wrapper.findAll('button').find((b) => b.text().trim() === '识别名称')).toBeDefined();
  });
});

import { describe, expect, it, vi } from 'vitest';
import { mount } from '@vue/test-utils';
import Card from '@/components/subscriptions/Card.vue';
import { createI18n } from '@/i18n/index.js';

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({
    showToast: vi.fn(),
  }),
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

describe('Subscription Card detectedName behavior', () => {
  it('hides apply button when subscription.detectedName matches subscription.name', () => {
    const wrapper = mountCard({
      name: 'edgetunnel',
      detectedName: 'edgetunnel',
    });

    expect(wrapper.text()).not.toContain('应用');
  });

  it('shows detectedName from header and emits applyDetectedName when clicked', async () => {
    const wrapper = mountCard({
      name: '我的机场',
      detectedName: '极速云',
    });

    expect(wrapper.text()).toContain('极速云');
    const applyBtn = wrapper.findAll('button').find((b) => b.text().trim() === '应用');
    expect(applyBtn).toBeDefined();
    await applyBtn.trigger('click');
    expect(wrapper.emitted('applyDetectedName')).toEqual([['极速云']]);
  });
});

import { mount } from '@vue/test-utils';
import { createPinia } from 'pinia';
import { describe, expect, it } from 'vitest';
import StatCards from '@/components/dashboard/StatCards.vue';
import RightPanel from '@/components/profiles/RightPanel.vue';
import EmptyState from '@/components/ui/EmptyState.vue';
import { createI18n } from '@/i18n/index.js';

const routerLinkStub = {
  props: ['to'],
  template: '<a :href="typeof to === \'string\' ? to : to?.path"><slot /></a>',
};

function mountRightPanel(props, locale = 'zh-CN') {
  return mount(RightPanel, {
    props,
    global: {
      plugins: [createPinia(), createI18n({ initialLocale: locale })],
      stubs: {
        RouterLink: routerLinkStub,
      },
    },
  });
}

describe('dashboard UI components', () => {
  it('emits navigation intent from clickable stat cards and marks zero-node state as warning', async () => {
    const wrapper = mount(StatCards, {
      props: {
        formattedTotalRemainingTraffic: '0 B',
        trafficStats: { used: '90 GB', total: '100 GB', percentage: 90 },
        manualNodesCount: 4,
        enabledManualNodesCount: 2,
        activeSubscriptionsCount: 1,
        subscriptionsCount: 2,
        totalNodesCount: 0,
        activeProfilesCount: 0,
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
      },
    });

    const nodeCard = wrapper.find('[data-testid="stat-card-nodes"]');
    expect(nodeCard.text()).toContain('2 / 4');
    expect(nodeCard.text()).toContain('共 2 个节点');

    await nodeCard.trigger('click');
    expect(wrapper.emitted('navigate')?.[0]).toEqual(['/panel/sources', { tab: 'nodes' }]);

    await wrapper.find('[data-testid="stat-card-traffic"]').trigger('click');
    expect(wrapper.emitted('navigate')?.[1]).toEqual([
      '/panel/sources',
      { tab: 'airports', status: 'low-traffic' },
    ]);

    const subCard = wrapper.find('[data-testid="stat-card-subscriptions"]');
    expect(subCard.text()).toContain('需要刷新节点');
    await subCard.trigger('click');
    expect(wrapper.emitted('navigate')?.[2]).toEqual([
      '/panel/sources',
      { tab: 'airports', status: 'zero-nodes' },
    ]);

    await wrapper.find('[data-testid="stat-card-profiles"]').trigger('click');
    expect(wrapper.emitted('navigate')?.[3]).toEqual(['/panel/subscriptions', { tab: 'profiles', focus: 'profiles' }]);
  });

  it('shows a setup checklist in right panel when tokens or profiles are missing', () => {
    const wrapper = mountRightPanel({
      config: { myToken: '', profileToken: '' },
      profiles: [],
    });

    expect(wrapper.text()).toContain('生成链接还需几步');
    expect(wrapper.text()).toContain('设置默认订阅 Token');
    expect(wrapper.text()).toContain('创建订阅组');
    expect(wrapper.find('input').attributes('disabled')).toBeDefined();
  });

  it('keeps generated link actions enabled when fixed token and profile exist', () => {
    const wrapper = mountRightPanel({
      config: { myToken: 'stable-token', profileToken: 'share-token' },
      profiles: [{ id: 'p1', linkId: 'daily', name: '日常使用' }],
    });

    expect(wrapper.text()).not.toContain('生成链接还需几步');
    expect(wrapper.find('input').attributes('disabled')).toBeUndefined();
    expect(wrapper.find('input').element.value).toContain('/share-token/stable-token');
  });

  it('generates a native sing-box link instead of a base64 link', async () => {
    const wrapper = mountRightPanel({
      config: { myToken: 'stable-token', profileToken: 'share-token' },
      profiles: [{ id: 'p1', linkId: 'daily', name: '日常使用' }],
    });

    const singBoxButton = wrapper.findAll('button').find((button) => button.text() === 'Sing-Box');
    expect(singBoxButton).toBeTruthy();
    await singBoxButton.trigger('click');

    expect(wrapper.find('input').element.value).toBe(`${window.location.origin}/share-token/stable-token?singbox`);
    expect(wrapper.find('input').element.value).not.toContain('?base64');
  });

  it('does not generate copyable subscription links for invalid token characters', () => {
    const wrapper = mountRightPanel({
      config: { myToken: ':', profileToken: 'share-token' },
      profiles: [{ id: 'p1', linkId: 'daily', name: '日常使用' }],
    });

    const input = wrapper.find('input');
    expect(wrapper.text()).toContain('设置默认订阅 Token');
    expect(input.attributes('disabled')).toBeDefined();
    expect(input.element.value).toBe('请先在“设置”中配置 默认订阅 Token');
    expect(input.element.value).not.toContain('https://sub.libk.top/:');
  });

  it('renders stat cards and generated-link panel in English without leaking i18n keys', () => {
    const statCards = mount(StatCards, {
      props: {
        formattedTotalRemainingTraffic: '155.89 TB',
        trafficStats: { used: '1 TB', total: '2 TB', percentage: 50 },
        manualNodesCount: 5,
        enabledManualNodesCount: 3,
        activeSubscriptionsCount: 1,
        subscriptionsCount: 1,
        totalNodesCount: 12,
        activeProfilesCount: 1,
      },
      global: {
        plugins: [createI18n({ initialLocale: 'en-US' })],
      },
    });

    expect(statCards.text()).toContain('Remaining traffic');
    expect(statCards.text()).toContain('Standalone nodes');
    expect(statCards.text()).toContain('3 nodes');
    expect(statCards.text()).toContain('Active sources');
    expect(statCards.text()).toContain('Running · 12 nodes');
    expect(statCards.text()).toContain('Profiles');
    expect(statCards.text()).not.toContain('dashboard.');
    expect(statCards.text()).not.toContain('DASHBOARD.');

    const rightPanel = mountRightPanel(
      {
        config: { myToken: '', profileToken: '' },
        profiles: [],
      },
      'en-US',
    );

    expect(rightPanel.text()).toContain('Generate subscription links');
    expect(rightPanel.text()).toContain('A few steps remain before links are ready');
    expect(rightPanel.text()).toContain('Set default subscription token');
    expect(rightPanel.text()).toContain('Create a profile');
    expect(rightPanel.text()).toContain('Universal');
    expect(rightPanel.text()).not.toContain('生成订阅链接');
    expect(rightPanel.text()).not.toContain('dashboard.');
  });

  it('generates a ?nodes link when Plain Node URLs format is selected in RightPanel', async () => {
    const wrapper = mountRightPanel({
      config: { myToken: 'main-token', profileToken: 'share-token' },
      profiles: [{ id: 'p1', linkId: 'daily', name: '日常使用' }],
    });

    const nodesFormatBtn = wrapper.findAll('button').find((btn) => btn.text().trim() === '纯节点链接');
    expect(nodesFormatBtn).toBeTruthy();

    await nodesFormatBtn.trigger('click');
    const input = wrapper.find('input');
    expect(input.element.value).toMatch(/\/share-token\/main-token\?nodes$/);
  });

  it('EmptyState renders primaryActionLabel CTA when provided and falls back to refresh button otherwise', async () => {
    const ctaWrapper = mount(EmptyState, {
      props: { title: '暂无订阅组', description: '创建一个订阅组来整合节点。', primaryActionLabel: '创建订阅组' },
      global: { plugins: [createI18n({ initialLocale: 'zh-CN' })] },
    });
    const primaryBtn = ctaWrapper.get('[data-testid="empty-state-primary-action"]');
    expect(primaryBtn.text()).toContain('创建订阅组');
    await primaryBtn.trigger('click');
    expect(ctaWrapper.emitted('primary-action')).toHaveLength(1);

    const fallbackWrapper = mount(EmptyState, {
      props: { title: '暂无数据', description: '尝试刷新。' },
      global: { plugins: [createI18n({ initialLocale: 'zh-CN' })] },
    });
    expect(fallbackWrapper.find('[data-testid="empty-state-primary-action"]').exists()).toBe(false);
    await fallbackWrapper.get('button').trigger('click');
    expect(fallbackWrapper.emitted('refresh')).toHaveLength(1);
  });
});

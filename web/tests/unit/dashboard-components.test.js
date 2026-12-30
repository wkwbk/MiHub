import { mount } from '@vue/test-utils';
import { createPinia } from 'pinia';
import { ref } from 'vue';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import StatCards from '@/components/dashboard/StatCards.vue';
import RightPanel from '@/components/profiles/RightPanel.vue';
import EmptyState from '@/components/ui/EmptyState.vue';
import { createI18n } from '@/i18n/index.js';

const mockMemberItems = ref([]);

vi.mock('@/queries/useMembersQueries.js', () => ({
  useMembersSnapshotQuery: () => ({
    data: {
      value: {
        items: mockMemberItems.value,
      },
    },
  }),
}));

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

const sampleMember = (over = {}) => ({
  member: {
    id: 'usr-1',
    email: 'alice@example.com',
    kind: 'standard',
    enable: true,
    ...over.member,
  },
  subscription: {
    token: 'user-token',
    kind: 'standard',
    status: 'active',
    ...over.subscription,
  },
  plan: over.plan !== undefined ? over.plan : { planId: 'p1', planName: '日常使用', enabled: true },
});

describe('dashboard UI components', () => {
  beforeEach(() => {
    mockMemberItems.value = [];
  });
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
    expect(wrapper.emitted('navigate')?.[1]).toEqual(['/panel/sources', { tab: 'airports', status: 'low-traffic' }]);

    const subCard = wrapper.find('[data-testid="stat-card-subscriptions"]');
    expect(subCard.text()).toContain('需要刷新节点');
    await subCard.trigger('click');
    expect(wrapper.emitted('navigate')?.[2]).toEqual(['/panel/sources', { tab: 'airports', status: 'zero-nodes' }]);

    await wrapper.find('[data-testid="stat-card-profiles"]').trigger('click');
    expect(wrapper.emitted('navigate')?.[3]).toEqual(['/panel/subscriptions', { tab: 'profiles', focus: 'profiles' }]);
  });

  it('shows a setup checklist in right panel when users, tokens, or profiles are missing', () => {
    const wrapper = mountRightPanel({
      config: { profileToken: '' },
      profiles: [],
    });

    expect(wrapper.text()).toContain('生成链接还需几步');
    expect(wrapper.text()).toContain('创建订阅用户');
    expect(wrapper.text()).toContain('创建方案');
    expect(wrapper.find('input').attributes('disabled')).toBeDefined();
  });

  it('keeps generated link actions enabled when user, profileToken, and profile exist', () => {
    mockMemberItems.value = [sampleMember()];
    const wrapper = mountRightPanel({
      config: { profileToken: 'share-token' },
      profiles: [{ id: 'p1', linkId: 'daily', name: '日常使用', enabled: true }],
    });

    expect(wrapper.text()).not.toContain('生成链接还需几步');
    expect(wrapper.find('input').attributes('disabled')).toBeUndefined();
    expect(wrapper.find('input').element.value).toContain('/share-token/user-token');
  });

  it('generates a native sing-box link instead of a base64 link', async () => {
    mockMemberItems.value = [sampleMember()];
    const wrapper = mountRightPanel({
      config: { profileToken: 'share-token' },
      profiles: [{ id: 'p1', linkId: 'daily', name: '日常使用', enabled: true }],
    });

    const singBoxButton = wrapper.findAll('button').find((button) => button.text() === 'Sing-Box');
    expect(singBoxButton).toBeTruthy();
    await singBoxButton.trigger('click');

    expect(wrapper.find('input').element.value).toBe(`${window.location.origin}/share-token/user-token?singbox`);
    expect(wrapper.find('input').element.value).not.toContain('?base64');
  });

  it('does not generate copyable subscription links for invalid sub-path token characters', () => {
    mockMemberItems.value = [sampleMember()];
    const wrapper = mountRightPanel({
      config: { profileToken: ':' },
      profiles: [{ id: 'p1', linkId: 'daily', name: '日常使用', enabled: true }],
    });

    const input = wrapper.find('input');
    expect(wrapper.text()).toContain('修正订阅 URL 路径');
    expect(input.attributes('disabled')).toBeDefined();
    expect(input.element.value).toBe('请先在“设置”中配置 订阅 URL 路径');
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
        config: { profileToken: '' },
        profiles: [],
      },
      'en-US',
    );

    expect(rightPanel.text()).toContain('Generate subscription links');
    expect(rightPanel.text()).toContain('A few steps remain before links are ready');
    expect(rightPanel.text()).toContain('Create a user');
    expect(rightPanel.text()).toContain('Create a plan');
    expect(rightPanel.text()).toContain('Universal');
    expect(rightPanel.text()).not.toContain('生成订阅链接');
    expect(rightPanel.text()).not.toContain('dashboard.');
  });

  it('generates a ?nodes link when Plain Node URLs format is selected in RightPanel', async () => {
    mockMemberItems.value = [
      sampleMember({ subscription: { token: 'main-token', kind: 'standard', status: 'active' } }),
    ];
    const wrapper = mountRightPanel({
      config: { profileToken: 'share-token' },
      profiles: [{ id: 'p1', linkId: 'daily', name: '日常使用', enabled: true }],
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

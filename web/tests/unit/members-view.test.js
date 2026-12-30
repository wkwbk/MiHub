import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises } from '@vue/test-utils';
import { createMemoryHistory, createRouter } from 'vue-router';
import { buildPanelRoutes } from '@/router/index.js';
import { useDataStore } from '@/stores/useDataStore.js';
import { closeContextMenu, useContextMenuState } from '@/composables/useContextMenu.js';
import MembersView from '@/views/MembersView.vue';
import { mountWithPlugins } from '../helpers/mount.js';
import { DIALOG_STUBS, TeleportStub } from '../helpers/stubs.js';

const { apiGetMock, apiPostMock } = vi.hoisted(() => ({
  apiGetMock: vi.fn(),
  apiPostMock: vi.fn(),
}));

vi.mock('@/lib/http.js', () => ({
  request: vi.fn().mockResolvedValue({ success: true, workers: [], inbounds: [] }),
  api: {
    get: apiGetMock,
    post: apiPostMock,
    patch: vi.fn().mockResolvedValue({ success: true }),
    put: vi.fn().mockResolvedValue({ success: true }),
    del: vi.fn().mockResolvedValue({ success: true }),
    delete: vi.fn().mockResolvedValue({ success: true }),
  },
  APIError: class APIError extends Error {},
}));

async function createMembersRouter() {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/', component: { template: '<div />' } }, ...buildPanelRoutes('/panel')],
  });
  await router.push('/panel/subscriptions?tab=users');
  await router.isReady();
  return router;
}

describe('MembersView', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    apiGetMock.mockResolvedValue({ success: true, data: [] });
    apiPostMock.mockResolvedValue({
      success: true,
      data: {
        member: {
          id: 'usr-alice',
          email: 'alice@example.com',
          enable: true,
          up: 0,
          down: 0,
          totalGB: 0,
          expiryTime: 0,
        },
        profiles: [],
      },
    });
    document.body.innerHTML = '';
  });

  afterEach(() => {
    closeContextMenu();
    vi.clearAllMocks();
  });

  it('allows creating users with 0 profiles and shows direct copy/QR actions for bound users', async () => {
    const router = await createMembersRouter();
    const { wrapper: emptyWrapper, pinia } = mountWithPlugins(MembersView, {
      router,
      queryClient: true,
      stubs: { ...DIALOG_STUBS, Teleport: TeleportStub },
    });
    useDataStore(pinia).overwriteProfiles([]);
    await flushPromises();

    const emptyHeader = emptyWrapper.get('[data-testid="members-header-card"]');
    expect(emptyHeader.text()).toContain('用户');
    expect(emptyHeader.find('input[placeholder*="搜索用户标识"]').exists()).toBe(true);
    expect(emptyWrapper.find('[data-testid="members-empty-create-member-btn"]').exists()).toBe(true);
    expect(emptyWrapper.text()).toContain('去创建方案');

    await emptyWrapper.get('[data-testid="members-view-create-btn"]').trigger('click');
    await flushPromises();
    expect(emptyWrapper.get('[data-testid="member-dialog-note-input"]').element.tagName).toBe('TEXTAREA');
    await emptyWrapper.get('[data-testid="member-dialog-email-input"]').setValue('alice@example.com');
    await emptyWrapper.get('[data-testid="member-dialog-tab-policies"]').trigger('click');
    await flushPromises();
    await emptyWrapper.get('[data-testid="member-dialog-advanced-toggle"]').trigger('click');
    await flushPromises();
    await emptyWrapper.get('[data-testid="member-dialog-client-allow-clash"]').trigger('click');
    await emptyWrapper.get('[data-testid="member-dialog-submit-btn"]').trigger('click');
    await flushPromises();
    expect(apiPostMock).toHaveBeenCalledWith(
      '/api/members',
      expect.objectContaining({
        email: 'alice@example.com',
        planId: '',
        notifyOnAccess: true,
        fetchMinInterval: null,
        fetchLimitMode: 'cache',
        portalMode: 'inherit',
        allowedClients: ['clash'],
      }),
    );
    emptyWrapper.unmount();

    apiGetMock.mockResolvedValueOnce({
      success: true,
      data: [
        {
          member: {
            id: 'usr-bob',
            email: 'bob@example.com',
            kind: 'standard',
            enable: true,
            up: 0,
            down: 0,
            totalGB: 0,
            expiryTime: 0,
          },
          subscription: { token: 'bob_tok_1', planId: '', status: 'active' },
          plan: null,
        },
        {
          member: {
            id: 'usr-alice',
            email: 'alice@example.com',
            kind: 'temporary',
            enable: true,
            up: 0,
            down: 0,
            totalGB: 0,
            expiryTime: 0,
          },
          subscription: {
            token: 'sub_alice_1',
            planId: 'prof-1',
            burnAfterRead: true,
            usedCount: 0,
            maxUses: 1,
            status: 'active',
          },
          plan: { planId: 'prof-1', planName: '主力方案', enabled: true },
        },
      ],
    });
    const { wrapper: withMembers, pinia: pinia2 } = mountWithPlugins(MembersView, { router, queryClient: true });
    useDataStore(pinia2).overwriteProfiles([{ id: 'prof-1', name: '主力方案', enabled: true }]);
    await flushPromises();

    expect(withMembers.findAll('[data-testid="global-member-card"]')).toHaveLength(2);
    expect(withMembers.find('[data-testid="member-simulate-btn"]').exists()).toBe(false);
    expect(withMembers.find('[data-testid="member-view-logs-btn"]').exists()).toBe(false);
    expect(withMembers.find('[data-testid="member-traffic-history-btn"]').exists()).toBe(true);
    expect(withMembers.find('[data-testid="member-copy-primary-link"]').exists()).toBe(true);
    expect(withMembers.find('[data-testid="member-qr-primary-link"]').exists()).toBe(true);
    expect(withMembers.find('[data-testid="member-copy-profile-link"]').exists()).toBe(false);
    await withMembers.get('[data-testid="members-kind-filter-temporary"]').trigger('click');
    await flushPromises();
    expect(withMembers.findAll('[data-testid="global-member-card"]')).toHaveLength(1);
    expect(withMembers.text()).toContain('alice@example.com');
    withMembers.unmount();
  });

  it('hydrates from Vue Query cache on warm remount without flashing skeleton', async () => {
    const router = await createMembersRouter();
    apiGetMock.mockResolvedValueOnce({
      success: true,
      data: [
        {
          member: {
            id: 'usr-cached',
            email: 'cached@example.com',
            enable: true,
            up: 0,
            down: 0,
            totalGB: 0,
            expiryTime: 0,
          },
          plan: null,
        },
      ],
    });

    const first = mountWithPlugins(MembersView, {
      router,
      queryClient: true,
      stubs: { ...DIALOG_STUBS, Teleport: TeleportStub },
    });
    await flushPromises();
    expect(first.wrapper.text()).toContain('cached@example.com');
    const sharedQueryClient = first.queryClient;
    first.wrapper.unmount();

    // Remount under same QueryClient: immediate render, 0 skeleton, 0 extra /api/members fetch within TTL
    const second = mountWithPlugins(MembersView, {
      router,
      queryClient: sharedQueryClient,
      stubs: { ...DIALOG_STUBS, Teleport: TeleportStub },
    });
    expect(second.wrapper.find('[data-testid="members-view-loading"]').exists()).toBe(false);
    expect(second.wrapper.text()).toContain('cached@example.com');
    await flushPromises();
    expect(apiGetMock).toHaveBeenCalledTimes(1);
    second.wrapper.unmount();
  });

  it('opens a right-click context menu on user cards and adapts actions by user kind', async () => {
    const router = await createMembersRouter();
    apiGetMock.mockResolvedValueOnce({
      success: true,
      data: [
        {
          member: {
            id: 'usr-std',
            email: 'std@example.com',
            kind: 'standard',
            enable: true,
            up: 0,
            down: 0,
            totalGB: 0,
            expiryTime: 0,
          },
          subscription: { token: '11111111-1111-4111-8111-111111111111', planId: '', status: 'active' },
          plan: null,
        },
        {
          member: {
            id: 'usr-pub',
            email: 'pub-showcase',
            kind: 'public',
            enable: true,
            up: 0,
            down: 0,
            totalGB: 0,
            expiryTime: 0,
          },
          subscription: { token: '22222222-2222-4222-8222-222222222222', planId: '', status: 'active' },
          plan: null,
        },
      ],
    });

    const { wrapper } = mountWithPlugins(MembersView, {
      router,
      queryClient: true,
      stubs: { ...DIALOG_STUBS, Teleport: TeleportStub },
    });
    await flushPromises();

    const cards = wrapper.findAll('[data-testid="global-member-card"]');
    expect(cards).toHaveLength(2);

    const state = useContextMenuState();
    await cards[0].trigger('contextmenu', { clientX: 120, clientY: 160 });
    expect(state.open).toBe(true);
    const stdLabels = state.items.filter((i) => i.type !== 'separator').map((i) => i.label);
    expect(stdLabels).toEqual([
      '复制订阅',
      '订阅二维码',
      '令牌与安全',
      '模拟客户端拉取',
      '查看日志',
      '流量明细',
      '编辑用户',
      '重置流量',
      '踢下线',
      '删除用户',
    ]);
    expect(state.items[state.items.length - 1].destructive).toBe(true);

    closeContextMenu();
    await cards[1].trigger('contextmenu', { clientX: 140, clientY: 180 });
    expect(state.open).toBe(true);
    const pubLabels = state.items.filter((i) => i.type !== 'separator').map((i) => i.label);
    expect(pubLabels).toEqual([
      '复制订阅',
      '订阅二维码',
      '令牌与安全',
      '模拟客户端拉取',
      '查看日志',
      '编辑用户',
      '删除用户',
    ]);

    wrapper.unmount();
  });
});

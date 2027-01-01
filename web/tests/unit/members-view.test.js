import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises } from '@vue/test-utils';
import { createMemoryHistory, createRouter } from 'vue-router';
import { buildPanelRoutes } from '@/router/index.js';
import { useDataStore } from '@/stores/useDataStore.js';
import { closeContextMenu, useContextMenuState } from '@/composables/useContextMenu.js';
import MembersView from '@/views/MembersView.vue';
import { mountWithPlugins } from '../helpers/mount.js';
import { DIALOG_STUBS, PASSIVE_SELECT_STUBS, TeleportStub } from '../helpers/stubs.js';

const { apiGetMock, apiPostMock } = vi.hoisted(() => ({
  apiGetMock: vi.fn(),
  apiPostMock: vi.fn(),
}));

vi.mock('@/lib/http.js', () => ({
  request: vi.fn().mockResolvedValue({ success: true }),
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

function makeSubUserItem(overrides = {}) {
  const userOverrides = overrides.user || {};
  return {
    user: {
      id: 'subu-1',
      name: 'Alice',
      description: '',
      kind: 'standard',
      enabled: true,
      planId: '',
      token: 'tok-alice',
      tags: [],
      burnAfterRead: false,
      maxUses: 0,
      usedCount: 0,
      graceSeconds: 0,
      expireMode: 'never',
      expireDurationSec: 0,
      expiresAt: null,
      firstUsedAt: null,
      passcode: '',
      lockedTarget: '',
      hideTrafficInfo: false,
      clientPolicy: 'inherit',
      allowedClients: [],
      maxUniqueIps: 0,
      ipWindowHours: 24,
      failAction: 'notice_node',
      shortLink: '',
      notifyOnAccess: true,
      fetchMinInterval: null,
      fetchLimitMode: 'cache',
      portalMode: 'inherit',
      portalRedirectUrl: '',
      portalNotice: '',
      lastUsedAt: null,
      lastUsedIp: '',
      lastUsedUa: '',
      createdAt: 1700000000000,
      updatedAt: 1700000000000,
      activeIpCount: 0,
      status: 'active',
      ...userOverrides,
    },
    plan: overrides.plan ?? null,
    shortLinks: overrides.shortLinks ?? [],
  };
}

describe('MembersView (Pure Subscription Users)', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    apiGetMock.mockResolvedValue({ success: true, data: [] });
    apiPostMock.mockResolvedValue({
      success: true,
      data: makeSubUserItem({ user: { id: 'subu-alice', name: 'Alice' } }),
    });
    document.body.innerHTML = '';
  });

  afterEach(() => {
    closeContextMenu();
    vi.clearAllMocks();
  });

  it('allows creating pure subscription users with 0 plans and shows direct copy/QR actions', async () => {
    const router = await createMembersRouter();
    const { wrapper: emptyWrapper, pinia } = mountWithPlugins(MembersView, {
      router,
      queryClient: true,
      stubs: { ...DIALOG_STUBS, Teleport: TeleportStub },
    });
    useDataStore(pinia).overwriteProfiles([]);
    await flushPromises();

    const emptyHeader = emptyWrapper.get('[data-testid="members-header-card"]');
    expect(emptyHeader.text()).toContain('订阅链接');
    expect(emptyWrapper.find('[data-testid="members-empty-create-member-btn"]').exists()).toBe(true);
    expect(emptyWrapper.text()).toContain('去创建方案');

    await emptyWrapper.get('[data-testid="members-view-create-btn"]').trigger('click');
    await flushPromises();
    expect(emptyWrapper.get('[data-testid="member-dialog-description-input"]').element.tagName).toBe('TEXTAREA');
    await emptyWrapper.get('[data-testid="member-dialog-name-input"]').setValue('Alice Phone');
    await emptyWrapper.get('[data-testid="member-dialog-tab-policies"]').trigger('click');
    await flushPromises();
    await emptyWrapper.get('[data-testid="member-dialog-client-allow-clash"]').trigger('click');
    await emptyWrapper.get('[data-testid="member-dialog-submit-btn"]').trigger('click');
    await flushPromises();
    expect(apiPostMock).toHaveBeenCalledWith(
      '/api/sub-users',
      expect.objectContaining({
        name: 'Alice Phone',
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
        makeSubUserItem({
          user: { id: 'subu-bob', name: 'Bob', kind: 'standard', token: 'bob_tok_1', planId: '' },
          plan: null,
        }),
        makeSubUserItem({
          user: {
            id: 'subu-alice',
            name: 'Alice Temp',
            kind: 'temporary',
            token: 'sub_alice_1',
            planId: 'prof-1',
            burnAfterRead: true,
            usedCount: 0,
            maxUses: 1,
          },
          plan: { planId: 'prof-1', planName: '主力方案', enabled: true },
        }),
      ],
    });
    const { wrapper: withMembers, pinia: pinia2 } = mountWithPlugins(MembersView, { router, queryClient: true });
    useDataStore(pinia2).overwriteProfiles([{ id: 'prof-1', name: '主力方案', enabled: true }]);
    await flushPromises();

    expect(withMembers.findAll('[data-testid="global-member-card"]')).toHaveLength(2);
    expect(withMembers.find('[data-testid="member-traffic-history-btn"]').exists()).toBe(false);
    expect(withMembers.find('[data-testid="member-copy-primary-link"]').exists()).toBe(true);
    expect(withMembers.find('[data-testid="member-qr-primary-link"]').exists()).toBe(true);
    await withMembers.get('[data-testid="members-kind-filter-temporary"]').trigger('click');
    await flushPromises();
    expect(withMembers.findAll('[data-testid="global-member-card"]')).toHaveLength(1);
    expect(withMembers.text()).toContain('Alice Temp');
    withMembers.unmount();
  });

  it('hydrates from Vue Query cache on warm remount without flashing skeleton', async () => {
    const router = await createMembersRouter();
    apiGetMock.mockResolvedValueOnce({
      success: true,
      data: [makeSubUserItem({ user: { id: 'subu-cached', name: 'Cached User' } })],
    });

    const first = mountWithPlugins(MembersView, {
      router,
      queryClient: true,
      stubs: { ...DIALOG_STUBS, Teleport: TeleportStub },
    });
    await flushPromises();
    expect(first.wrapper.text()).toContain('Cached User');
    const sharedQueryClient = first.queryClient;
    first.wrapper.unmount();

    // Remount under same QueryClient: immediate render, 0 skeleton, 0 extra /api/sub-users fetch within TTL
    const second = mountWithPlugins(MembersView, {
      router,
      queryClient: sharedQueryClient,
      stubs: { ...DIALOG_STUBS, Teleport: TeleportStub },
    });
    expect(second.wrapper.find('[data-testid="members-view-loading"]').exists()).toBe(false);
    expect(second.wrapper.text()).toContain('Cached User');
    await flushPromises();
    expect(apiGetMock).toHaveBeenCalledTimes(1);
    second.wrapper.unmount();
  });

  it('opens a clean subscription-only right-click context menu on user cards', async () => {
    const router = await createMembersRouter();
    apiGetMock.mockResolvedValueOnce({
      success: true,
      data: [
        makeSubUserItem({
          user: {
            id: 'subu-std',
            name: 'Standard Outlet',
            kind: 'standard',
            token: '11111111-1111-4111-8111-111111111111',
          },
        }),
      ],
    });

    const { wrapper } = mountWithPlugins(MembersView, {
      router,
      queryClient: true,
      stubs: { ...DIALOG_STUBS, Teleport: TeleportStub },
    });
    await flushPromises();

    const cards = wrapper.findAll('[data-testid="global-member-card"]');
    expect(cards).toHaveLength(1);

    const state = useContextMenuState();
    await cards[0].trigger('contextmenu', { clientX: 120, clientY: 160 });
    expect(state.open).toBe(true);
    const labels = state.items.filter((i) => i.type !== 'separator').map((i) => i.label);
    expect(labels).toEqual([
      '复制订阅',
      '订阅二维码',
      '令牌与安全',
      '模拟客户端拉取',
      '查看日志',
      '编辑订阅链接',
      '删除订阅链接',
    ]);
    expect(state.items[state.items.length - 1].destructive).toBe(true);

    wrapper.unmount();
  });

  it('uses custom DatePicker instead of native date input for fixed subscription link expiry', async () => {
    const router = await createMembersRouter();
    const { wrapper } = mountWithPlugins(MembersView, {
      router,
      queryClient: true,
      stubs: {
        ...DIALOG_STUBS,
        ...PASSIVE_SELECT_STUBS,
        Teleport: TeleportStub,
        DatePicker: {
          props: ['modelValue', 'presets'],
          emits: ['update:modelValue'],
          template:
            '<button type="button" data-testid="member-dialog-expiry-picker" @click="$emit(\'update:modelValue\', \'2027-08-15\')">{{ modelValue }}</button>',
        },
      },
    });
    await flushPromises();

    await wrapper.get('[data-testid="members-view-create-btn"]').trigger('click');
    await flushPromises();
    await wrapper.get('[data-testid="member-dialog-name-input"]').setValue('Fixed Expiry Link');
    await wrapper.get('[data-testid="member-dialog-tab-policies"]').trigger('click');
    await flushPromises();

    const expireSelect = wrapper.getComponent('[data-testid="member-dialog-expire-mode-select"]');
    await expireSelect.vm.$emit('update:modelValue', 'fixed');
    await flushPromises();

    expect(wrapper.find('input[type="date"]').exists()).toBe(false);
    const picker = wrapper.get('[data-testid="member-dialog-expiry-picker"]');
    await picker.trigger('click');
    await wrapper.get('[data-testid="member-dialog-submit-btn"]').trigger('click');
    await flushPromises();

    expect(apiPostMock).toHaveBeenCalledWith(
      '/api/sub-users',
      expect.objectContaining({
        name: 'Fixed Expiry Link',
        expireMode: 'fixed',
        expiresAt: Date.parse('2027-08-15T23:59:59.999Z'),
      }),
    );
    wrapper.unmount();
  });
});

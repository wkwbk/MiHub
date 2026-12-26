import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises } from '@vue/test-utils';
import { createMemoryHistory, createRouter } from 'vue-router';
import { buildPanelRoutes } from '@/router/index.js';
import { useDataStore } from '@/stores/useDataStore.js';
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
    expect(emptyHeader.text()).toContain('用户管理');
    expect(emptyHeader.find('input[placeholder*="搜索用户标识"]').exists()).toBe(true);
    expect(emptyWrapper.find('[data-testid="members-empty-create-member-btn"]').exists()).toBe(true);
    expect(emptyWrapper.text()).toContain('去创建订阅组');

    await emptyWrapper.get('[data-testid="members-view-create-btn"]').trigger('click');
    await flushPromises();
    await emptyWrapper.get('[data-testid="member-dialog-email-input"]').setValue('alice@example.com');
    await emptyWrapper.get('[data-testid="member-dialog-submit-btn"]').trigger('click');
    await flushPromises();
    expect(apiPostMock).toHaveBeenCalledWith(
      '/api/members',
      expect.objectContaining({ email: 'alice@example.com', profileIds: [] }),
    );
    emptyWrapper.unmount();

    apiGetMock.mockResolvedValueOnce({
      success: true,
      data: [
        {
          member: {
            id: 'usr-alice',
            email: 'alice@example.com',
            enable: true,
            up: 0,
            down: 0,
            totalGB: 0,
            expiryTime: 0,
          },
          profiles: [{ profileId: 'prof-1', profileName: '主力订阅', shareToken: 'sh_alice_1', shareEnabled: true }],
        },
      ],
    });
    const { wrapper: withMembers, pinia: pinia2 } = mountWithPlugins(MembersView, { router, queryClient: true });
    useDataStore(pinia2).overwriteProfiles([{ id: 'prof-1', name: '主力订阅', linkId: 'main', enabled: true }]);
    await flushPromises();

    expect(withMembers.find('[data-testid="member-copy-primary-link"]').exists()).toBe(true);
    expect(withMembers.find('[data-testid="member-qr-primary-link"]').exists()).toBe(true);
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
          profiles: [],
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
});

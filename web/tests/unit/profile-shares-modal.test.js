import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { nextTick } from 'vue';
import { createPinia, setActivePinia } from 'pinia';
import { VueQueryPlugin } from '@tanstack/vue-query';
import { readFile } from 'node:fs/promises';
import ProfileSharesModal from '@/components/modals/ProfileSharesModal.vue';
import { createAppQueryClient } from '@/lib/query-client.js';
import { setLocale } from '@/i18n/index.js';

const { getMock, postMock, patchMock, delMock } = vi.hoisted(() => ({
  getMock: vi.fn(),
  postMock: vi.fn(),
  patchMock: vi.fn(),
  delMock: vi.fn(),
}));

vi.mock('@/lib/http.js', () => ({
  api: {
    get: getMock,
    post: postMock,
    patch: patchMock,
    del: delMock,
  },
  APIError: class APIError extends Error {
    constructor(message, status = 500, data = null) {
      super(message);
      this.status = status;
      this.data = data;
    }
  },
}));

describe('ProfileSharesModal', () => {
  let wrapper = null;

  beforeEach(() => {
    setLocale('zh-CN');
    getMock.mockReset();
    postMock.mockReset();
    patchMock.mockReset();
    delMock.mockReset();
  });

  afterEach(() => {
    if (wrapper) {
      wrapper.unmount();
      wrapper = null;
    }
    document.body.innerHTML = '';
    setActivePinia(undefined);
    vi.restoreAllMocks();
  });

  function mountModal(sharesState) {
    const pinia = createPinia();
    setActivePinia(pinia);
    const queryClient = createAppQueryClient();
    getMock.mockImplementation(async () => ({ success: true, data: [...sharesState.items] }));

    wrapper = mount(ProfileSharesModal, {
      attachTo: document.body,
      props: {
        show: true,
        profile: { id: 'prof-1', name: '主力订阅', linkId: 'main' },
        profileToken: 'sub',
      },
      global: {
        plugins: [pinia, [VueQueryPlugin, { queryClient }]],
        stubs: { Teleport: { template: '<div><slot /></div>' } },
      },
    });
    return wrapper;
  }

  it('loads share list and creates a burn-after-reading share via quick preset', async () => {
    const sampleShare = {
      id: 'shr_1',
      profileId: 'prof-1',
      token: 'sh_abc123',
      remark: '临时测试',
      displayName: '',
      enabled: true,
      burnAfterRead: true,
      maxUses: 1,
      usedCount: 0,
      graceSeconds: 60,
      expireMode: 'duration',
      expireDurationSec: 86400,
      expiresAt: Date.now() + 86400_000,
      firstUsedAt: null,
      passcode: '',
      lockedTarget: '',
      hideTrafficInfo: false,
      clientPolicy: 'inherit',
      allowedClients: [],
      maxUniqueIps: 0,
      ipWindowHours: 24,
      failAction: 'disguise',
      lastUsedAt: null,
      lastUsedIp: '',
      lastUsedUa: '',
      createdAt: Date.now(),
      updatedAt: Date.now(),
      activeIpCount: 0,
      status: 'active',
    };

    const sharesState = { items: [] };
    postMock.mockImplementation(async () => {
      sharesState.items = [sampleShare];
      return { success: true, data: sampleShare };
    });

    mountModal(sharesState);
    await flushPromises();

    expect(getMock).toHaveBeenCalledWith('/api/profiles/prof-1/shares');
    expect(wrapper.find('[data-testid="profile-shares-empty"]').exists()).toBe(true);

    await wrapper.find('[data-testid="share-create-toggle-btn"]').trigger('click');
    await wrapper.find('[data-testid="share-preset-burn"]').trigger('click');

    const maxUsesInput = wrapper.find('[data-testid="share-max-uses-input"]');
    expect(maxUsesInput.element.disabled).toBe(true);
    expect(maxUsesInput.element.value).toBe('1');

    await wrapper.find('#share-remark').setValue('阅后即焚测试');
    await wrapper.find('[data-testid="share-form-submit"]').trigger('click');
    await flushPromises();

    expect(postMock).toHaveBeenCalledWith(
      '/api/profiles/prof-1/shares',
      expect.objectContaining({
        remark: '阅后即焚测试',
        burnAfterRead: true,
        maxUses: 1,
        graceSeconds: 60,
        expireMode: 'duration',
        expireDurationSec: 86400,
      }),
    );
    expect(wrapper.find('[data-testid="share-item-shr_1"]').exists()).toBe(true);
  });

  it('supports rotate-token, reset-usage, toggle enabled, and delete actions', async () => {
    const sampleShare = {
      id: 'shr_2',
      profileId: 'prof-1',
      token: 'sh_oldtok',
      remark: '好友分享',
      displayName: '',
      enabled: true,
      burnAfterRead: false,
      maxUses: 3,
      usedCount: 3,
      graceSeconds: 60,
      expireMode: 'never',
      expireDurationSec: 0,
      expiresAt: null,
      firstUsedAt: null,
      passcode: 'k8899',
      lockedTarget: 'clash',
      hideTrafficInfo: true,
      clientPolicy: 'inherit',
      allowedClients: [],
      maxUniqueIps: 2,
      ipWindowHours: 24,
      failAction: 'disguise',
      lastUsedAt: null,
      lastUsedIp: '',
      lastUsedUa: '',
      createdAt: Date.now(),
      updatedAt: Date.now(),
      activeIpCount: 1,
      status: 'exhausted',
    };

    const sharesState = { items: [sampleShare] };
    patchMock.mockImplementation(async (_url, payload) => {
      const updated = {
        ...sharesState.items[0],
        ...payload,
        status: payload?.enabled === false ? 'disabled' : 'active',
      };
      sharesState.items = [updated];
      return { success: true, data: updated };
    });
    postMock.mockImplementation(async (url) => {
      const prev = sharesState.items[0] || sampleShare;
      const updated = url.includes('rotate-token')
        ? { ...prev, token: 'sh_newtok' }
        : { ...prev, usedCount: 0, activeIpCount: 0, status: 'active' };
      sharesState.items = [updated];
      return { success: true, data: updated };
    });
    delMock.mockImplementation(async () => {
      sharesState.items = [];
      return { success: true };
    });

    mountModal(sharesState);
    await flushPromises();

    const row = wrapper.find('[data-testid="share-item-shr_2"]');
    expect(row.exists()).toBe(true);
    expect(row.text()).toContain('次数已满');
    expect(row.text()).toContain('k8899');
    expect(row.text()).toContain('clash');

    // Toggle enabled switch
    await row.find('button[role="switch"]').trigger('click');
    await flushPromises();
    expect(patchMock).toHaveBeenCalledWith('/api/profiles/prof-1/shares/shr_2', { enabled: false });

    // Trigger reset-usage confirm popover
    await row.find('button[title="重置次数"]').trigger('click');
    await flushPromises();
    await nextTick();
    await flushPromises();
    await nextTick();
    document.body.querySelector('[data-testid="confirm-popover-confirm"]').click();
    await flushPromises();
    expect(postMock).toHaveBeenCalledWith('/api/profiles/prof-1/shares/shr_2/reset-usage');

    // Trigger rotate-token confirm popover
    await row.find('button[title="刷新 Token"]').trigger('click');
    await flushPromises();
    await nextTick();
    await flushPromises();
    await nextTick();
    document.body.querySelector('[data-testid="confirm-popover-confirm"]').click();
    await flushPromises();
    expect(postMock).toHaveBeenCalledWith('/api/profiles/prof-1/shares/shr_2/rotate-token');

    // Trigger delete confirm popover
    await row.find('button[title="删除"]').trigger('click');
    await flushPromises();
    await nextTick();
    await flushPromises();
    await nextTick();
    document.body.querySelector('[data-testid="confirm-popover-confirm"]').click();
    await flushPromises();
    expect(delMock).toHaveBeenCalledWith('/api/profiles/prof-1/shares/shr_2');
  });

  it('never renders empty string SelectItem values in ProfileSharesModal', async () => {
    const src = await readFile('src/components/modals/ProfileSharesModal.vue', 'utf8');
    expect(src).not.toMatch(/<SelectItem[^>]*value=""/);
  });
});

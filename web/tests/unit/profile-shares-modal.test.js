import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { nextTick } from 'vue';
import { createPinia, setActivePinia } from 'pinia';
import { VueQueryPlugin } from '@tanstack/vue-query';
import ProfileSharesModal from '@/components/modals/ProfileSharesModal.vue';
import ProfileMembersTab from '@/components/modals/ProfileSharesModal/ProfileMembersTab.vue';
import { createProfileShare } from '@/lib/api/shares.js';
import { createAppQueryClient } from '@/lib/query-client.js';
import { setLocale } from '@/i18n/index.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { mountWithPlugins } from '../helpers/mount.js';
import { CheckboxStub, DIALOG_STUBS, PASSIVE_SELECT_STUBS, SwitchStub, TeleportStub } from '../helpers/stubs.js';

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

  it('rejects createProfileShare when response data is missing', async () => {
    postMock.mockResolvedValueOnce({ success: true });
    await expect(createProfileShare('profile-1', {})).rejects.toThrow('Empty profile share response');
  });

  it('supports IP list/kick, clean expired, batch disable, and Sink shortlink creation', async () => {
    getMock.mockImplementation(async (url) => {
      if (url.includes('/ips')) {
        return {
          success: true,
          data: [{ shareId: 'shr_1', ipKey: '198.51.100.8', firstSeenAt: 1000, lastSeenAt: 2000, hitCount: 3 }],
        };
      }
      return {
        success: true,
        data: [
          {
            id: 'shr_1',
            profileId: 'prof-1',
            token: 'sh_one',
            remark: 'Friend',
            displayName: '',
            enabled: true,
            burnAfterRead: false,
            maxUses: 10,
            usedCount: 1,
            graceSeconds: 60,
            expireMode: 'never',
            expireDurationSec: 0,
            expiresAt: null,
            firstUsedAt: null,
            passcode: '',
            lockedTarget: '',
            hideTrafficInfo: false,
            clientPolicy: 'inherit',
            allowedClients: [],
            maxUniqueIps: 2,
            ipWindowHours: 24,
            failAction: 'disguise',
            lastUsedAt: null,
            lastUsedIp: '',
            lastUsedUa: '',
            createdAt: 1000,
            updatedAt: 1000,
            activeIpCount: 1,
            status: 'active',
          },
        ],
      };
    });
    postMock.mockImplementation(async (url) => {
      if (url === '/api/shortlink/create') return { success: true, shortUrl: 'https://s.example.com/abc', slug: 'abc' };
      return { success: true, count: 1, affectedIds: ['shr_1'] };
    });

    const mounted = mountWithPlugins(ProfileSharesModal, {
      attachTo: document.body,
      queryClient: createAppQueryClient(),
      props: {
        show: true,
        profile: { id: 'prof-1', name: '主力订阅', linkId: 'main' },
        profileToken: 'sub',
      },
      stubs: { ...DIALOG_STUBS, Switch: SwitchStub, Teleport: TeleportStub },
    });
    wrapper = mounted.wrapper;
    await flushPromises();

    await wrapper.get('[data-testid="share-ips-toggle-btn"]').trigger('click');
    await flushPromises();
    expect(wrapper.get('[data-testid="share-ips-panel"]').text()).toContain('198.51.100.8');

    await wrapper.get('[data-testid="share-ip-kick-btn"]').trigger('click');
    await flushPromises();
    expect(postMock).toHaveBeenCalledWith('/api/profiles/prof-1/shares/shr_1/ips/kick', { ipKey: '198.51.100.8' });

    await wrapper.get('[data-testid="share-shortlink-btn"]').trigger('click');
    await flushPromises();
    expect(postMock).toHaveBeenCalledWith(
      '/api/shortlink/create',
      expect.objectContaining({ profileId: 'prof-1', shareId: 'shr_1', saveToProfile: false }),
      expect.any(Object),
    );
    expect(wrapper.text()).toContain('https://s.example.com/abc');

    await wrapper.get('[data-testid="shares-clean-expired-btn"]').trigger('click');
    await flushPromises();
    expect(postMock).toHaveBeenCalledWith('/api/profiles/prof-1/shares/batch', { action: 'clean_expired' });

    await wrapper.get('[role="checkbox"]').trigger('click');
    await flushPromises();
    await wrapper.get('[data-testid="shares-batch-disable-btn"]').trigger('click');
    await flushPromises();
    expect(postMock).toHaveBeenCalledWith('/api/profiles/prof-1/shares/batch', { action: 'disable', ids: ['shr_1'] });
  });

  it('ProfileMembersTab reads res.userDeleted to distinguish deleted vs retained user account toast', async () => {
    const memberList = [
      {
        profileId: 'prof-1',
        memberId: 'm-1',
        member: { id: 'm-1', email: 'alice', enable: true, up: 0, down: 0, totalGB: 0, expiryTime: 0, inboundIds: [] },
      },
    ];
    getMock.mockImplementation(async (url) => {
      if (url.includes('/members') && url.includes('/profiles/')) return { success: true, data: memberList };
      return { success: true, data: [] };
    });

    const mounted = mountWithPlugins(ProfileMembersTab, {
      props: { profile: { id: 'prof-1', name: 'Main Profile' }, profileToken: 'sub', active: true },
      stubs: {
        ...DIALOG_STUBS,
        ...PASSIVE_SELECT_STUBS,
        Checkbox: CheckboxStub,
        Switch: SwitchStub,
        ConfirmPopover: {
          props: ['title', 'confirmText'],
          emits: ['confirm'],
          template:
            '<div><slot name="description" /><button type="button" data-testid="remove-confirm-btn" @click="$emit(\'confirm\')" /></div>',
        },
      },
    });
    wrapper = mounted.wrapper;
    const toastStore = useToastStore(mounted.pinia);
    await flushPromises();

    delMock.mockResolvedValueOnce({ success: true, userDeleted: false });
    await wrapper.findComponent(CheckboxStub).setValue(true);
    await wrapper.get('[data-testid="remove-confirm-btn"]').trigger('click');
    await flushPromises();
    expect(toastStore.toasts.at(-1)?.message).toBe('已从该订阅组移出用户（该用户仍关联其他订阅组，账号已保留）');

    delMock.mockResolvedValueOnce({ success: true, userDeleted: true });
    await wrapper.findComponent(CheckboxStub).setValue(true);
    await wrapper.get('[data-testid="remove-confirm-btn"]').trigger('click');
    await flushPromises();
    expect(toastStore.toasts.at(-1)?.message).toBe('已移出并清理用户账号');
  });

  it('defaults to members tab for self-hosted profiles and shows temporary-share security warning with quick switch', async () => {
    getMock.mockResolvedValue({ success: true, data: [] });

    const mounted = mountWithPlugins(ProfileSharesModal, {
      attachTo: document.body,
      queryClient: createAppQueryClient(),
      props: {
        show: true,
        profile: {
          id: 'prof-sh',
          name: '自建主力',
          enabled: true,
          isPublic: false,
          downloadCount: 0,
          subscriptions: [],
          manualNodes: [],
          subProfiles: [],
          selfHostedSource: { enabled: true, mode: 'all' },
          memberCount: 0,
        },
        profileToken: 'sub',
      },
    });
    wrapper = mounted.wrapper;
    await flushPromises();

    expect(document.body.querySelector('[data-testid="profile-members-tab"]')).not.toBeNull();
    expect(document.body.querySelector('[data-testid="profile-shares-tab-members"]')?.textContent).toContain(
      '关联用户',
    );
    expect(document.body.querySelector('[data-testid="profile-shares-tab-temporary"]')?.textContent).toContain(
      '临时分享',
    );

    const tempTabBtn = document.body.querySelector('[data-testid="profile-shares-tab-temporary"]');
    tempTabBtn?.dispatchEvent(new MouseEvent('mousedown', { bubbles: true, button: 0 }));
    tempTabBtn?.dispatchEvent(new MouseEvent('click', { bubbles: true }));
    await flushPromises();

    const warning = document.body.querySelector('[data-testid="temporary-share-self-hosted-warning"]');
    expect(warning?.textContent).toContain('如需包含自建节点，请通过「关联用户」复制用户专属链接');

    document.body
      .querySelector('[data-testid="temporary-share-switch-to-members-btn"]')
      ?.dispatchEvent(new MouseEvent('click', { bubbles: true }));
    await flushPromises();
    expect(document.body.querySelector('[data-testid="profile-members-tab"]')).not.toBeNull();
  });
});

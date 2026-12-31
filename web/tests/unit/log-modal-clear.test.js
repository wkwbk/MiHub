import { beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import LogModal from '@/components/modals/LogModal.vue';
import { createI18n } from '@/i18n/index.js';
import { appQueryClient } from '@/lib/query-client.js';

const { apiGet, apiDel, confirmActionMock, showToastMock } = vi.hoisted(() => ({
  apiGet: vi.fn(),
  apiDel: vi.fn(),
  confirmActionMock: vi.fn(),
  showToastMock: vi.fn(),
}));

vi.mock('@/lib/http.js', () => ({
  api: {
    get: apiGet,
    del: apiDel,
  },
}));

vi.mock('@/composables/useConfirm.js', () => ({
  confirmAction: confirmActionMock,
}));

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({ showToast: showToastMock }),
}));

const mountLogModal = (props = {}) =>
  mount(LogModal, {
    props: {
      show: false,
      ...props,
    },
    global: {
      plugins: [createI18n({ initialLocale: 'zh-CN' })],
      stubs: {
        Teleport: true,
      },
    },
  });

describe('LogModal scoped clear', () => {
  let activeEvents = [];

  beforeEach(() => {
    appQueryClient.clear();
    apiGet.mockReset();
    apiDel.mockReset();
    confirmActionMock.mockReset();
    showToastMock.mockReset();

    activeEvents = [
      {
        id: 'log-a',
        profileName: 'Share A',
        tsMs: Date.now(),
        outcome: 'allowed',
        clientIp: '1.1.1.1',
        clientName: 'Clash',
        userAgent: 'Clash',
      },
      {
        id: 'log-b',
        profileName: 'Share B',
        tsMs: Date.now() - 1000,
        outcome: 'allowed',
        clientIp: '2.2.2.2',
        clientName: 'Clash',
        userAgent: 'Clash',
      },
    ];

    apiGet.mockImplementation(async (url) => {
      const u = new URL(String(url), 'http://localhost');
      const pname = u.searchParams.get('profileName') || '';
      const uid = u.searchParams.get('userId') || '';
      const filtered = activeEvents.filter((ev) => {
        if (pname && ev.profileName !== pname) return false;
        if (uid && ev.userId !== uid) return false;
        return true;
      });
      return {
        data: {
          items: filtered,
          total: filtered.length,
          page: 1,
          pageSize: 20,
          totalPages: 1,
        },
      };
    });
    apiDel.mockImplementation(async (url) => {
      const u = new URL(String(url), 'http://localhost');
      const pname = u.searchParams.get('profileName') || '';
      const uid = u.searchParams.get('userId') || '';
      if (uid) {
        activeEvents = activeEvents.filter((ev) => ev.userId !== uid);
      } else {
        activeEvents = pname ? activeEvents.filter((ev) => ev.profileName !== pname) : [];
      }
      return { success: true };
    });
    confirmActionMock.mockResolvedValue(true);
  });

  it('clears only the filtered profile when filterProfileName is set', async () => {
    const wrapper = mountLogModal({ filterProfileName: 'Share A' });
    await wrapper.setProps({ show: true });
    await flushPromises();

    expect(wrapper.text()).toContain('Share A');
    expect(wrapper.text()).not.toContain('Share B');

    const clearButton = wrapper.findAll('button').find((button) => button.text().trim() === '清空');
    expect(clearButton).toBeTruthy();

    await clearButton.trigger('click');
    await flushPromises();

    expect(confirmActionMock).toHaveBeenCalledWith({
      message: '确定要清空「Share A」的订阅访问日志吗？',
      variant: 'danger',
    });
    expect(apiDel).toHaveBeenCalledWith('/api/sub-access?profileName=Share+A');
    expect(wrapper.text()).toContain('该订阅暂无日志记录');

    // Switching to Share B should still show Share B's retained log
    await wrapper.setProps({ filterProfileName: 'Share B' });
    await flushPromises();
    expect(wrapper.text()).toContain('Share B');
  });

  it('clears all logs when filterProfileName is empty', async () => {
    const wrapper = mountLogModal({ filterProfileName: '' });
    await wrapper.setProps({ show: true });
    await flushPromises();

    const clearButton = wrapper.findAll('button').find((button) => button.text().trim() === '清空');
    await clearButton.trigger('click');
    await flushPromises();

    expect(confirmActionMock).toHaveBeenCalledWith({
      message: '确定要清空所有订阅访问日志吗？',
      variant: 'danger',
    });
    expect(apiDel).toHaveBeenCalledWith('/api/sub-access');
    expect(wrapper.text()).toContain('暂无日志记录');
  });

  it('disables the clear button when the filtered profile has no logs', async () => {
    const wrapper = mountLogModal({ filterProfileName: 'Empty Share' });
    await wrapper.setProps({ show: true });
    await flushPromises();

    expect(wrapper.text()).toContain('该订阅暂无日志记录');

    const clearButton = wrapper.findAll('button').find((button) => button.text().trim() === '清空');
    expect(clearButton).toBeTruthy();
    expect(clearButton.attributes('disabled')).toBeDefined();

    await clearButton.trigger('click');
    await flushPromises();

    expect(confirmActionMock).not.toHaveBeenCalled();
    expect(apiDel).not.toHaveBeenCalled();
  });

  it('scopes and clears logs by userId when filterUserId and filterUserName are set', async () => {
    activeEvents = [
      {
        id: 'log-u1',
        userId: 'usr-1',
        profileName: 'Plan A',
        tsMs: Date.now(),
        outcome: 'allowed',
        clientIp: '1.1.1.1',
        clientName: 'Clash',
        userAgent: 'Clash',
      },
      {
        id: 'log-u2',
        userId: 'usr-2',
        profileName: 'Plan A',
        tsMs: Date.now() - 1000,
        outcome: 'allowed',
        clientIp: '2.2.2.2',
        clientName: 'Shadowrocket',
        userAgent: 'Shadowrocket',
      },
    ];

    const wrapper = mountLogModal({ filterUserId: 'usr-1', filterUserName: 'alice@example.com' });
    await wrapper.setProps({ show: true });
    await flushPromises();

    expect(wrapper.text()).toContain('alice@example.com');
    expect(wrapper.findAll('li')).toHaveLength(1);
    expect(wrapper.text()).toContain('1.1.1.1');
    expect(wrapper.text()).not.toContain('2.2.2.2');

    const clearButton = wrapper.findAll('button').find((button) => button.text().trim() === '清空');
    await clearButton.trigger('click');
    await flushPromises();

    expect(confirmActionMock).toHaveBeenCalledWith({
      message: '确定要清空订阅链接「alice@example.com」的访问日志吗？',
      variant: 'danger',
    });
    expect(apiDel).toHaveBeenCalledWith('/api/sub-access?userId=usr-1');
    expect(wrapper.text()).toContain('该订阅链接暂无访问日志');

    await wrapper.setProps({ filterUserId: 'usr-2', filterUserName: 'bob@example.com' });
    await flushPromises();
    expect(wrapper.findAll('li')).toHaveLength(1);
    expect(wrapper.text()).toContain('2.2.2.2');
  });
});

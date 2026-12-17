import { beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import LogModal from '@/components/modals/LogModal.vue';
import { Select } from '@/components/ui/select/index.js';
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
      const shareId = u.searchParams.get('shareId') || '';
      const shareMode = u.searchParams.get('shareMode') || '';
      const filtered = activeEvents.filter((ev) => {
        if (pname && ev.profileName !== pname) return false;
        if (shareId && ev.shareId !== shareId) return false;
        if (shareMode === 'main' && ev.shareId) return false;
        if (shareMode === 'shares' && !ev.shareId) return false;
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
      activeEvents = pname ? activeEvents.filter((ev) => ev.profileName !== pname) : [];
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
      message: '确定要清空「Share A」的订阅日志并重置其订阅计数吗？',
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
      message: '确定要清空所有日志吗？这将同时重置订阅组的订阅计数。',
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

  it('filters access logs by shareId via logs-share-filter and renders share badges', async () => {
    activeEvents = [
      {
        id: 'l-main',
        profileId: 'p1',
        profileName: 'VIP',
        tsMs: Date.now(),
        outcome: 'allowed',
        clientIp: '1.1.1.1',
        clientName: 'Clash',
        userAgent: 'Clash',
      },
      {
        id: 'l-sh1',
        profileId: 'p1',
        profileName: 'VIP',
        shareId: 'shr_1',
        shareRemark: 'Alice-Phone',
        tsMs: Date.now() - 1000,
        outcome: 'allowed',
        clientIp: '2.2.2.2',
        clientName: 'Shadowrocket',
        userAgent: 'Shadowrocket',
      },
    ];

    const wrapper = mountLogModal();
    await wrapper.setProps({ show: true });
    await flushPromises();

    expect(wrapper.findAll('[data-testid="log-share-badge"]')).toHaveLength(1);
    const select = wrapper.findAllComponents(Select).find((s) => s.find('[data-testid="logs-share-filter"]').exists());
    await select.vm.$emit('update:modelValue', 'shr_1');
    await flushPromises();

    expect(wrapper.findAll('li')).toHaveLength(1);
    expect(wrapper.text()).toContain('Alice-Phone');

    await select.vm.$emit('update:modelValue', '__main__');
    await flushPromises();
    expect(wrapper.findAll('[data-testid="log-share-badge"]')).toHaveLength(0);
  });
});

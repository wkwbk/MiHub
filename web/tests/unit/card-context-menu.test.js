import { afterEach, describe, expect, it } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { defineComponent, nextTick, isReactive } from 'vue';
import { createI18n } from '@/i18n/index.js';
import ProfileCard from '@/components/profiles/ProfileCard.vue';
import HostSidebar from '@/components/agents/HostSidebar.vue';
import { closeContextMenu, openContextMenu, useContextMenuState } from '@/composables/useContextMenu.js';

function getActionItems(state) {
  return state.items.filter((item) => item.type !== 'separator');
}

describe('Card right-click context menus (ProfileCard & HostSidebar)', () => {
  let wrapper = null;

  afterEach(() => {
    if (wrapper) {
      wrapper.unmount();
      wrapper = null;
    }
    closeContextMenu();
    document.body.innerHTML = '';
  });

  it('opens context menu on ProfileCard and emits expected actions', async () => {
    const state = useContextMenuState();
    wrapper = mount(ProfileCard, {
      props: {
        profile: {
          id: 'prof-1',
          name: 'Main Share',
          enabled: true,
          isPublic: false,
          subscriptions: ['sub-1'],
          manualNodes: ['node-1'],
        },
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
      },
    });

    await wrapper.trigger('contextmenu', { clientX: 80, clientY: 120 });

    expect(state.open).toBe(true);
    expect(state.x).toBe(80);
    expect(state.y).toBe(120);

    const items = getActionItems(state);
    expect(items.map((i) => i.label)).toEqual([
      '复制订阅',
      '分享管理',
      '预览节点',
      '显示二维码',
      '查看日志',
      '编辑',
      '删除',
    ]);
    expect(items[items.length - 1].destructive).toBe(true);

    items[0].action();
    items[1].action();
    items[2].action();
    items[3].action();
    items[4].action();
    items[5].action();
    items[6].action();

    expect(wrapper.emitted('open-copy')).toHaveLength(1);
    expect(wrapper.emitted('manage-shares')).toHaveLength(1);
    expect(wrapper.emitted('preview')).toHaveLength(1);
    expect(wrapper.emitted('qrcode')).toHaveLength(1);
    expect(wrapper.emitted('view-logs')).toHaveLength(1);
    expect(wrapper.emitted('edit')).toHaveLength(1);
    expect(wrapper.emitted('delete')).toHaveLength(1);
  });

  it('shows shareCount in header badge & context menu and keeps MoreActionsMenu deduplicated', async () => {
    const state = useContextMenuState();
    wrapper = mount(ProfileCard, {
      attachTo: document.body,
      props: {
        profile: {
          id: 'prof-2',
          name: 'Shared Profile',
          enabled: true,
          isPublic: false,
          shareCount: 2,
          subscriptions: [],
          manualNodes: [],
        },
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
      },
    });

    const headerSharesBtn = wrapper.find('[data-testid="profile-card-shares-btn"]');
    expect(headerSharesBtn.exists()).toBe(true);
    expect(headerSharesBtn.find('[data-testid="profile-card-share-count"]').text()).toBe('2');

    await wrapper.trigger('contextmenu', { clientX: 60, clientY: 90 });
    const items = getActionItems(state);
    expect(items[1].label).toBe('分享管理 (2)');
    closeContextMenu();

    const moreTrigger = wrapper.find('button[aria-label="更多操作"]');
    expect(moreTrigger.exists()).toBe(true);
    await moreTrigger.trigger('pointerdown', { button: 0, ctrlKey: false });
    await moreTrigger.trigger('click');
    await flushPromises();
    await nextTick();

    const menu = document.body.querySelector('[role="menu"]');
    expect(menu).not.toBeNull();
    expect(menu.querySelector('[data-testid="profile-menu-shares"]')).toBeNull();
    expect(menu.querySelector('[data-testid="profile-menu-preview"]')).not.toBeNull();
  });

  it('does not open context menu on ProfileCard in selection or sorting mode', async () => {
    const state = useContextMenuState();
    wrapper = mount(ProfileCard, {
      props: {
        profile: { id: 'prof-1', name: 'Main Share', enabled: true },
        isSelectionMode: true,
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
      },
    });

    await wrapper.trigger('contextmenu');
    expect(state.open).toBe(false);

    await wrapper.setProps({ isSelectionMode: false, isSorting: true });
    await wrapper.trigger('contextmenu');
    expect(state.open).toBe(false);
  });

  it('opens context menu on HostSidebar items in both card and list modes', async () => {
    const state = useContextMenuState();
    const onlineDialWorker = {
      id: 'w-dial',
      name: 'JP-Dial',
      region: 'JP',
      publicHost: '1.2.3.4',
      online: true,
      connectionMode: 'dial',
      cores: { 'sing-box': { installed: true, running: false } },
      inboundsCount: 2,
      appliedVersion: 1,
      configVersion: 1,
    };
    const offlineWorker = {
      id: 'w-off',
      name: 'HK-Off',
      region: 'HK',
      publicHost: '5.6.7.8',
      online: false,
      inboundsCount: 0,
      appliedVersion: 1,
      configVersion: 1,
    };

    wrapper = mount(HostSidebar, {
      props: {
        workers: [onlineDialWorker, offlineWorker],
        hideIp: false,
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
      },
    });

    const cards = wrapper.findAll('[data-testid="host-sidebar-item"]');
    expect(cards).toHaveLength(2);

    // Offline Pull worker is sorted first by default (attention sort)
    await cards[0].trigger('contextmenu', { clientX: 50, clientY: 60 });
    expect(state.open).toBe(true);
    const offlineItems = getActionItems(state);
    expect(offlineItems.find((i) => i.label === '重启 Xray')?.disabled).toBe(true);
    expect(offlineItems.find((i) => i.label === '升级维护')?.disabled).toBe(true);
    expect(offlineItems.find((i) => i.label === '立即重连')).toBeUndefined();
    expect(offlineItems.find((i) => i.label === '编辑服务器信息')).toBeDefined();
    expect(offlineItems.find((i) => i.label === '绑定域名')).toBeDefined();

    // Online dial worker with sing-box
    await cards[1].trigger('contextmenu', { clientX: 150, clientY: 160 });
    const onlineItems = getActionItems(state);
    expect(onlineItems.map((i) => i.label)).toEqual([
      '查看详情',
      '查看日志',
      '预览配置',
      '三网延迟与回程检测',
      '绑定域名',
      '重启 Xray',
      '重启 sing-box',
      '升级维护',
      '立即重连',
      '编辑连接',
      '标签管理',
      '移除服务器',
    ]);
    expect(onlineItems[onlineItems.length - 1].destructive).toBe(true);

    onlineItems.forEach((item) => item.action());
    expect(wrapper.emitted('select')?.[0]).toEqual(['w-dial']);
    expect(wrapper.emitted('logs')?.[0]).toEqual([onlineDialWorker]);
    expect(wrapper.emitted('preview')?.[0]).toEqual([onlineDialWorker]);
    expect(wrapper.emitted('netdiag')?.[0]).toEqual([onlineDialWorker]);
    expect(wrapper.emitted('quick-bind-dns')?.[0]).toEqual([onlineDialWorker]);
    expect(wrapper.emitted('restart')).toEqual([
      [onlineDialWorker, 'restart_xray'],
      [onlineDialWorker, 'restart_singbox'],
    ]);
    expect(wrapper.emitted('upgrade')?.[0]).toEqual([onlineDialWorker]);
    expect(wrapper.emitted('reconnect')?.[0]).toEqual([onlineDialWorker]);
    expect(wrapper.emitted('edit-dial')?.[0]).toEqual([onlineDialWorker]);
    expect(wrapper.emitted('manage-tags')).toHaveLength(1);
    expect(wrapper.emitted('delete')?.[0]).toEqual([onlineDialWorker]);

    // Switch to list view and verify contextmenu also opens
    closeContextMenu();
    await wrapper.find('[data-testid="host-sidebar-view-list"]').trigger('click');
    await nextTick();
    const rows = wrapper.findAll('[data-testid="host-sidebar-item"]');
    await rows[1].trigger('contextmenu', { clientX: 200, clientY: 220 });
    expect(state.open).toBe(true);
    expect(state.x).toBe(200);
    expect(state.y).toBe(220);
  });

  it('marks component icons as raw so Vue does not proxy components', () => {
    const FakeIcon = defineComponent({ name: 'FakeIcon', render: () => null });
    const evt = new MouseEvent('contextmenu', { clientX: 10, clientY: 20 });

    openContextMenu(evt, [{ label: 'Test', icon: FakeIcon, action: () => {} }]);
    const state = useContextMenuState();

    expect(state.open).toBe(true);
    expect(state.items).toHaveLength(1);
    const first = state.items[0];
    expect(first.type).not.toBe('separator');
    if (first.type !== 'separator') {
      expect(isReactive(first.icon)).toBe(false);
    }
  });
});

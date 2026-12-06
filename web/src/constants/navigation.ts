import { computed, markRaw } from 'vue';
import { Boxes, CloudDownload, Cpu, LayoutDashboard, Server, Settings } from '@lucide/vue';
import { buildPanelPath, DEFAULT_PANEL_BASE_PATH, panelBasePathRef } from '@/utils/panel-path.js';

export const MAIN_NAV_DEFINITIONS = [
  {
    key: 'nav.dashboard',
    name: '仪表盘',
    subPath: '/dashboard',
    icon: markRaw(LayoutDashboard),
  },
  {
    key: 'nav.nodes',
    name: '节点管理',
    subPath: '/nodes',
    icon: markRaw(Server),
  },
  {
    key: 'nav.groups',
    name: '订阅管理',
    subPath: '/groups',
    icon: markRaw(Boxes),
  },
  {
    key: 'nav.subscriptions',
    name: '分享管理',
    subPath: '/subscriptions',
    icon: markRaw(CloudDownload),
  },
  {
    key: 'nav.agents',
    name: '节点引擎',
    subPath: '/agents',
    icon: markRaw(Cpu),
  },
  {
    key: 'nav.settings',
    name: '设置',
    subPath: '/settings',
    icon: markRaw(Settings),
  },
];

export function getMainNavItems(basePath: string = panelBasePathRef.value) {
  return MAIN_NAV_DEFINITIONS.map((item) => ({
    key: item.key,
    name: item.name,
    subPath: item.subPath,
    path: buildPanelPath(item.subPath, basePath),
    icon: item.icon,
  }));
}

export const mainNavItems = computed(() => getMainNavItems(panelBasePathRef.value));

export const MAIN_NAV_ITEMS = getMainNavItems(DEFAULT_PANEL_BASE_PATH);

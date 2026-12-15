import { computed, markRaw, type Component } from 'vue';
import { Cpu, Layers, LayoutDashboard, ScrollText, Settings } from '@lucide/vue';
import { buildPanelPath, DEFAULT_PANEL_BASE_PATH, panelBasePathRef } from '@/utils/panel-path.js';

export type SubscriptionHubTab = 'profiles' | 'sources' | 'nodes' | 'members';

export const SUBSCRIPTION_HUB_TABS = [
  {
    id: 'profiles' as SubscriptionHubTab,
    labelKey: 'subscriptionHub.tabs.profiles',
    name: '订阅组',
  },
  {
    id: 'sources' as SubscriptionHubTab,
    labelKey: 'subscriptionHub.tabs.sources',
    name: '订阅源',
  },
  {
    id: 'nodes' as SubscriptionHubTab,
    labelKey: 'subscriptionHub.tabs.nodes',
    name: '节点库',
  },
  {
    id: 'members' as SubscriptionHubTab,
    labelKey: 'subscriptionHub.tabs.members',
    name: '分发成员',
  },
] as const;

export interface MainNavDefinition {
  key: string;
  name: string;
  subPath: string;
  icon: Component;
}

export const MAIN_NAV_DEFINITIONS: readonly MainNavDefinition[] = [
  {
    key: 'nav.dashboard',
    name: '仪表盘',
    subPath: '/dashboard',
    icon: markRaw(LayoutDashboard),
  },
  {
    key: 'nav.subscriptionHub',
    name: '订阅管理',
    subPath: '/subscriptions',
    icon: markRaw(Layers),
  },
  {
    key: 'nav.agents',
    name: '主机管理',
    subPath: '/hosts',
    icon: markRaw(Cpu),
  },
  {
    key: 'nav.logs',
    name: '日志中心',
    subPath: '/logs',
    icon: markRaw(ScrollText),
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

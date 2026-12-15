import { computed, markRaw, type Component } from 'vue';
import { Boxes, Cpu, Layers, LayoutDashboard, Settings } from '@lucide/vue';
import { buildPanelPath, DEFAULT_PANEL_BASE_PATH, panelBasePathRef } from '@/utils/panel-path.js';

export type SubscriptionHubTab = 'profiles' | 'members';

export const SUBSCRIPTION_HUB_TABS = [
  {
    id: 'profiles' as SubscriptionHubTab,
    labelKey: 'subscriptionHub.tabs.profiles',
    name: '订阅组',
  },
  {
    id: 'members' as SubscriptionHubTab,
    labelKey: 'subscriptionHub.tabs.members',
    name: '分发成员',
  },
] as const;

export type NodeSourcesTab = 'airports' | 'nodes';

export const NODE_SOURCES_TABS = [
  {
    id: 'airports' as NodeSourcesTab,
    labelKey: 'nodeSources.tabs.airports',
    name: '机场订阅',
  },
  {
    id: 'nodes' as NodeSourcesTab,
    labelKey: 'nodeSources.tabs.nodes',
    name: '手动节点',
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
    name: '订阅分发',
    subPath: '/subscriptions',
    icon: markRaw(Layers),
  },
  {
    key: 'nav.nodeSources',
    name: '节点源',
    subPath: '/sources',
    icon: markRaw(Boxes),
  },
  {
    key: 'nav.agents',
    name: '主机管理',
    subPath: '/hosts',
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

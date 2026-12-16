<script lang="ts" setup>
import type { Component } from 'vue';
import { computed, markRaw, onMounted, onUnmounted } from 'vue';
import { Boxes, Server } from '@lucide/vue';
import WorkspaceTabsTopBar from '@/components/layout/WorkspaceTabsTopBar.vue';
import { useWorkspaceTabs } from '@/composables/useWorkspaceTabs.js';
import { NODE_SOURCES_TABS, type NodeSourcesTab } from '@/constants/navigation.js';
import { useI18n } from '@/i18n/index.js';
import SubscriptionGroupsView from '@/views/SubscriptionGroupsView.vue';
import { defineAsyncPanel } from '@/utils/async-panel.js';
import { scheduleIdlePrefetch, type PrefetchLoader } from '@/utils/prefetch.js';
import { NODE_SOURCES_ACTIVE_TAB_STORAGE_KEY } from '@/utils/workspace-tab-memory.js';

const loadManualNodesView = () => import('@/views/ManualNodesView.vue');
const ManualNodesView = defineAsyncPanel(loadManualNodesView);

const TAB_ICONS: Record<NodeSourcesTab, Component> = {
  airports: markRaw(Boxes),
  nodes: markRaw(Server),
};

const TAB_LOADERS: Partial<Record<NodeSourcesTab, PrefetchLoader>> = {
  nodes: loadManualNodesView,
};

const { t } = useI18n();
const tabsWithIcons = computed(() =>
  NODE_SOURCES_TABS.map((tab) => ({ ...tab, icon: TAB_ICONS[tab.id] })),
);

const {
  activeTab,
  setTabsWrapperRef,
  canScrollLeft,
  canScrollRight,
  handleTabChange,
  prefetchTab,
} = useWorkspaceTabs<NodeSourcesTab>({
  tabs: ['airports', 'nodes'],
  defaultTab: 'airports',
  storageKey: NODE_SOURCES_ACTIVE_TAB_STORAGE_KEY,
  loaders: TAB_LOADERS,
  clearSubQueryOnSwitch: true,
});

let cancelTabsPrefetch: () => void = () => {};

onMounted(() => {
  cancelTabsPrefetch = scheduleIdlePrefetch([loadManualNodesView]);
});

onUnmounted(() => {
  cancelTabsPrefetch();
});
</script>

<template>
  <div class="w-full">
    <WorkspaceTabsTopBar
      :active-tab="activeTab"
      :nav-label="t('nodeSources.navLabel')"
      :can-scroll-left="canScrollLeft"
      :can-scroll-right="canScrollRight"
      :on-prefetch-tab="prefetchTab"
      :on-tab-change="handleTabChange"
      :set-tabs-wrapper-ref="setTabsWrapperRef"
      :tabs="tabsWithIcons"
      test-id-prefix="node-sources"
    />

    <div class="app-page-container app-page-top">
      <SubscriptionGroupsView v-if="activeTab === 'airports'" />
      <ManualNodesView v-else />
    </div>
  </div>
</template>

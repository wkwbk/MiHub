<script lang="ts">
import { defineAsyncPanel } from '@/utils/async-panel.js';

const loadSubscriptionGroupsView = () => import('@/views/SubscriptionGroupsView.vue');
const SubscriptionGroupsView = defineAsyncPanel(loadSubscriptionGroupsView, {
  skeleton: 'cards',
  columns: 2,
  filterRows: 1,
});
</script>

<script lang="ts" setup>
import type { Component } from 'vue';
import { computed, markRaw, onMounted, onUnmounted } from 'vue';
import { Boxes, Server } from '@lucide/vue';
import WorkspaceTabsTopBar from '@/components/layout/WorkspaceTabsTopBar.vue';
import { useWorkspaceTabs } from '@/composables/useWorkspaceTabs.js';
import { NODE_SOURCES_TABS, type NodeSourcesTab } from '@/constants/navigation.js';
import { useI18n } from '@/i18n/index.js';
import ManualNodesView from '@/views/ManualNodesView.vue';
import { scheduleIdlePrefetch, type PrefetchLoader } from '@/utils/prefetch.js';
import { NODE_SOURCES_ACTIVE_TAB_STORAGE_KEY } from '@/utils/workspace-tab-memory.js';

const TAB_ICONS: Record<NodeSourcesTab, Component> = {
  nodes: markRaw(Server),
  airports: markRaw(Boxes),
};

const TAB_LOADERS: Partial<Record<NodeSourcesTab, PrefetchLoader>> = {
  airports: loadSubscriptionGroupsView,
};

const { t } = useI18n();
const tabsWithIcons = computed(() => NODE_SOURCES_TABS.map((tab) => ({ ...tab, icon: TAB_ICONS[tab.id] })));

const { activeTab, setTabsWrapperRef, handleTabChange, prefetchTab } = useWorkspaceTabs<NodeSourcesTab>({
  tabs: ['nodes', 'airports'],
  defaultTab: 'nodes',
  storageKey: NODE_SOURCES_ACTIVE_TAB_STORAGE_KEY,
  loaders: TAB_LOADERS,
  clearSubQueryOnSwitch: true,
});

let cancelTabsPrefetch: () => void = () => {};

onMounted(() => {
  cancelTabsPrefetch = scheduleIdlePrefetch([loadSubscriptionGroupsView]);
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
      :on-prefetch-tab="prefetchTab"
      :on-tab-change="handleTabChange"
      :set-tabs-wrapper-ref="setTabsWrapperRef"
      :tabs="tabsWithIcons"
      test-id-prefix="node-sources"
    />

    <div class="app-page-container app-page-top">
      <Transition mode="out-in" name="tab-fade">
        <ManualNodesView v-if="activeTab === 'nodes'" key="nodes" />
        <SubscriptionGroupsView v-else key="subscriptions" />
      </Transition>
    </div>
  </div>
</template>

<script lang="ts">
import { defineAsyncPanel } from '@/utils/async-panel.js';

const loadMySubscriptionsView = () => import('@/views/MySubscriptionsView.vue');
const MySubscriptionsView = defineAsyncPanel(loadMySubscriptionsView, {
  skeleton: 'cards',
  columns: 2,
  filterRows: 1,
});
</script>

<script lang="ts" setup>
import type { Component } from 'vue';
import { computed, markRaw, onMounted, onUnmounted } from 'vue';
import { CloudDownload, Users } from '@lucide/vue';
import WorkspaceTabsTopBar from '@/components/layout/WorkspaceTabsTopBar.vue';
import { useWorkspaceTabs } from '@/composables/useWorkspaceTabs.js';
import { SUBSCRIPTION_HUB_TABS, type SubscriptionHubTab } from '@/constants/navigation.js';
import { useI18n } from '@/i18n/index.js';
import MembersView from '@/views/MembersView.vue';
import { scheduleIdlePrefetch, type PrefetchLoader } from '@/utils/prefetch.js';
import { SUBSCRIPTION_HUB_ACTIVE_TAB_STORAGE_KEY } from '@/utils/workspace-tab-memory.js';

const TAB_ICONS: Record<SubscriptionHubTab, Component> = {
  users: markRaw(Users),
  profiles: markRaw(CloudDownload),
};

const TAB_LOADERS: Partial<Record<SubscriptionHubTab, PrefetchLoader>> = {
  profiles: loadMySubscriptionsView,
};

const { t } = useI18n();
const tabsWithIcons = computed(() => SUBSCRIPTION_HUB_TABS.map((tab) => ({ ...tab, icon: TAB_ICONS[tab.id] })));

const { activeTab, setTabsWrapperRef, handleTabChange, prefetchTab } = useWorkspaceTabs<SubscriptionHubTab>({
  tabs: ['users', 'profiles'],
  defaultTab: 'users',
  storageKey: SUBSCRIPTION_HUB_ACTIVE_TAB_STORAGE_KEY,
  loaders: TAB_LOADERS,
  clearSubQueryOnSwitch: true,
});

let cancelTabsPrefetch: () => void = () => {};

onMounted(() => {
  cancelTabsPrefetch = scheduleIdlePrefetch([loadMySubscriptionsView]);
});

onUnmounted(() => {
  cancelTabsPrefetch();
});
</script>

<template>
  <div class="w-full">
    <WorkspaceTabsTopBar
      :active-tab="activeTab"
      :nav-label="t('subscriptionHub.navLabel')"
      :on-prefetch-tab="prefetchTab"
      :on-tab-change="handleTabChange"
      :set-tabs-wrapper-ref="setTabsWrapperRef"
      :tabs="tabsWithIcons"
      test-id-prefix="subscription-hub"
    />

    <div class="app-page-container app-page-top">
      <Transition mode="out-in" name="tab-fade">
        <MembersView v-if="activeTab === 'users'" key="users" />
        <MySubscriptionsView v-else key="profiles" />
      </Transition>
    </div>
  </div>
</template>

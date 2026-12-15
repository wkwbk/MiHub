<script lang="ts" setup>
import type { Component } from 'vue';
import { markRaw, onMounted, onUnmounted, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { CloudDownload, Users } from '@lucide/vue';
import WorkspaceTopBar from '@/components/layout/WorkspaceTopBar.vue';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import { useScrollableTabs } from '@/composables/useScrollableTabs.js';
import { bindElementRef } from '@/utils/template-ref.js';
import { SUBSCRIPTION_HUB_TABS, type SubscriptionHubTab } from '@/constants/navigation.js';
import { useI18n } from '@/i18n/index.js';
import MembersView from '@/views/MembersView.vue';
import { defineAsyncPanel } from '@/utils/async-panel.js';
import { scrollPrimaryContainerToTop } from '@/utils/desktop.js';
import { buildPanelPath } from '@/utils/panel-path.js';
import { prefetchLoader, scheduleIdlePrefetch, type PrefetchLoader } from '@/utils/prefetch.js';
import { readSessionPreference, writeSessionPreference } from '@/utils/session-preference.js';
import { SUBSCRIPTION_HUB_ACTIVE_TAB_STORAGE_KEY } from '@/utils/workspace-tab-memory.js';

const loadMySubscriptionsView = () => import('@/views/MySubscriptionsView.vue');
const MySubscriptionsView = defineAsyncPanel(loadMySubscriptionsView);

const VALID_TABS: readonly SubscriptionHubTab[] = ['users', 'profiles'];

const TAB_ICONS: Record<SubscriptionHubTab, Component> = {
  users: markRaw(Users),
  profiles: markRaw(CloudDownload),
};

const TAB_LOADERS: Partial<Record<SubscriptionHubTab, PrefetchLoader>> = {
  profiles: loadMySubscriptionsView,
};

function resolveLegacySourceRedirect(raw: unknown): 'airports' | 'nodes' | null {
  if (typeof raw !== 'string') return null;
  const lower = raw.trim().toLowerCase();
  if (lower === 'sources' || lower === 'airports') return 'airports';
  if (lower === 'nodes') return 'nodes';
  return null;
}

function resolveSubscriptionHubTab(raw: unknown): SubscriptionHubTab | null {
  if (typeof raw !== 'string') return null;
  const lower = raw.trim().toLowerCase();
  if (lower === 'users' || lower === 'members') return 'users';
  if (lower === 'profiles') return 'profiles';
  return (VALID_TABS as readonly string[]).includes(lower) ? (lower as SubscriptionHubTab) : null;
}

function normalizeTab(raw: unknown): SubscriptionHubTab {
  return resolveSubscriptionHubTab(raw) ?? 'users';
}

const route = useRoute();
const router = useRouter();
const { t } = useI18n();

function resolveInitialTab(): SubscriptionHubTab {
  const queryTab = resolveSubscriptionHubTab(route?.query?.tab);
  if (queryTab) return queryTab;

  const rememberedTab = resolveSubscriptionHubTab(readSessionPreference(SUBSCRIPTION_HUB_ACTIVE_TAB_STORAGE_KEY));
  if (rememberedTab) return rememberedTab;

  return 'users';
}

const activeTab = ref<SubscriptionHubTab>(resolveInitialTab());
const {
  wrapperRef: tabsWrapperRef,
  canScrollLeft: tabsCanScrollLeft,
  canScrollRight: tabsCanScrollRight,
} = useScrollableTabs(activeTab);
const setTabsWrapperRef = bindElementRef(tabsWrapperRef);

function syncTabToRoute(tab: SubscriptionHubTab, { clearSubQuery = false } = {}): void {
  if (!router || typeof router.replace !== 'function' || !route) return;
  const rawQueryTab = typeof route.query?.tab === 'string' ? route.query.tab.trim().toLowerCase() : '';
  const currentQueryTab = resolveSubscriptionHubTab(rawQueryTab) || 'users';
  const hasSubQuery = Boolean(route.query?.status || route.query?.focus);
  if (currentQueryTab === tab && rawQueryTab !== 'members' && (!clearSubQuery || !hasSubQuery)) {
    return;
  }

  const nextQuery = { ...route.query };
  if (clearSubQuery) {
    delete nextQuery.status;
    delete nextQuery.focus;
  }
  if (tab === 'users') {
    if (rawQueryTab === 'members') {
      nextQuery.tab = 'users';
    } else {
      delete nextQuery.tab;
    }
  } else {
    nextQuery.tab = tab;
  }
  Promise.resolve(router.replace({ query: nextQuery })).catch(() => {});
}

function redirectLegacySourceTabIfNeeded(rawTab: unknown): boolean {
  const target = resolveLegacySourceRedirect(rawTab);
  if (!target || !router || typeof router.replace !== 'function') return false;
  const nextQuery = { ...route?.query, tab: target };
  Promise.resolve(router.replace({ path: buildPanelPath('/sources'), query: nextQuery })).catch(() => {});
  return true;
}

let cancelTabsPrefetch: () => void = () => {};

onMounted(() => {
  if (redirectLegacySourceTabIfNeeded(route?.query?.tab)) {
    return;
  }
  const queryTab = resolveSubscriptionHubTab(route?.query?.tab);
  if (queryTab) {
    activeTab.value = queryTab;
    writeSessionPreference(SUBSCRIPTION_HUB_ACTIVE_TAB_STORAGE_KEY, queryTab);
    if (typeof route?.query?.tab === 'string' && route.query.tab.trim().toLowerCase() === 'members') {
      syncTabToRoute(queryTab);
    }
  } else if (activeTab.value !== 'users') {
    syncTabToRoute(activeTab.value);
  }
  cancelTabsPrefetch = scheduleIdlePrefetch([loadMySubscriptionsView]);
});

onUnmounted(() => {
  cancelTabsPrefetch();
});

watch(
  () => route?.query?.tab,
  (newRawTab, oldRawTab) => {
    if (redirectLegacySourceTabIfNeeded(newRawTab)) {
      return;
    }
    const nextTab = resolveSubscriptionHubTab(newRawTab);
    if (nextTab) {
      if (nextTab !== activeTab.value) {
        activeTab.value = nextTab;
      }
      writeSessionPreference(SUBSCRIPTION_HUB_ACTIVE_TAB_STORAGE_KEY, nextTab);
      if (typeof newRawTab === 'string' && newRawTab.trim().toLowerCase() === 'members') {
        syncTabToRoute(nextTab);
      }
      return;
    }

    if (oldRawTab !== undefined && newRawTab === undefined) {
      activeTab.value = 'users';
      writeSessionPreference(SUBSCRIPTION_HUB_ACTIVE_TAB_STORAGE_KEY, 'users');
    }
  },
);

function handleTabChange(next: string | number): void {
  const resolved = normalizeTab(String(next));
  activeTab.value = resolved;
  writeSessionPreference(SUBSCRIPTION_HUB_ACTIVE_TAB_STORAGE_KEY, resolved);
  syncTabToRoute(resolved, { clearSubQuery: true });

  const desktopContainer =
    typeof document !== 'undefined' ? document.querySelector<HTMLElement>('[data-desktop-scroll-container]') : null;
  if (desktopContainer && desktopContainer.scrollTop > 120) {
    scrollPrimaryContainerToTop('auto');
  } else if (typeof window !== 'undefined' && window.scrollY > 120) {
    window.scrollTo?.({ top: 0, behavior: 'auto' });
  }
}
</script>

<template>
  <div class="w-full">
    <WorkspaceTopBar data-testid="subscription-hub-topbar">
      <div :ref="setTabsWrapperRef" class="relative min-w-0 max-w-full flex-1 -mb-px">
        <Tabs :model-value="activeTab" orientation="horizontal" @update:model-value="handleTabChange">
          <TabsList
            :aria-label="t('subscriptionHub.navLabel')"
            as="nav"
            class="flex flex-nowrap justify-start"
            data-testid="subscription-hub-tablist"
            variant="underline"
          >
            <TabsTrigger
              v-for="tab in SUBSCRIPTION_HUB_TABS"
              :key="tab.id"
              :data-testid="`subscription-hub-tab-${tab.id}`"
              :title="t(tab.labelKey)"
              :value="tab.id"
              class="group shrink-0 px-2 sm:px-2.5"
              variant="underline"
              @focus="prefetchLoader(TAB_LOADERS[tab.id])"
              @mouseenter="prefetchLoader(TAB_LOADERS[tab.id])"
            >
              <component :is="TAB_ICONS[tab.id]" class="hidden sm:block h-3.5 w-3.5 shrink-0" stroke-width="1.75" />
              <span class="truncate">{{ t(tab.labelKey) }}</span>
            </TabsTrigger>
          </TabsList>
        </Tabs>

        <div
          v-if="tabsCanScrollLeft"
          aria-hidden="true"
          class="pointer-events-none lg:hidden absolute inset-y-0 left-0 w-6 app-chrome-fade-left"
        />
        <div
          v-if="tabsCanScrollRight"
          aria-hidden="true"
          class="pointer-events-none lg:hidden absolute inset-y-0 right-0 w-7 app-chrome-fade-right"
        />
      </div>
    </WorkspaceTopBar>

    <div class="app-page-container app-page-top">
      <MembersView v-if="activeTab === 'users'" />
      <MySubscriptionsView v-else />
    </div>
  </div>
</template>

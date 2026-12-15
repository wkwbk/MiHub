<script lang="ts" setup>
import type { Component } from 'vue';
import { markRaw, onMounted, onUnmounted, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { Boxes, Server } from '@lucide/vue';
import WorkspaceTopBar from '@/components/layout/WorkspaceTopBar.vue';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import { useScrollableTabs } from '@/composables/useScrollableTabs.js';
import { bindElementRef } from '@/utils/template-ref.js';
import { NODE_SOURCES_TABS, type NodeSourcesTab } from '@/constants/navigation.js';
import { useI18n } from '@/i18n/index.js';
import SubscriptionGroupsView from '@/views/SubscriptionGroupsView.vue';
import { defineAsyncPanel } from '@/utils/async-panel.js';
import { scrollPrimaryContainerToTop } from '@/utils/desktop.js';
import { prefetchLoader, scheduleIdlePrefetch, type PrefetchLoader } from '@/utils/prefetch.js';
import { readSessionPreference, writeSessionPreference } from '@/utils/session-preference.js';
import { NODE_SOURCES_ACTIVE_TAB_STORAGE_KEY } from '@/utils/workspace-tab-memory.js';

const loadManualNodesView = () => import('@/views/ManualNodesView.vue');
const ManualNodesView = defineAsyncPanel(loadManualNodesView);

const VALID_TABS: readonly NodeSourcesTab[] = ['airports', 'nodes'];

const TAB_ICONS: Record<NodeSourcesTab, Component> = {
  airports: markRaw(Boxes),
  nodes: markRaw(Server),
};

const TAB_LOADERS: Partial<Record<NodeSourcesTab, PrefetchLoader>> = {
  nodes: loadManualNodesView,
};

function resolveNodeSourcesTab(raw: unknown): NodeSourcesTab | null {
  if (typeof raw !== 'string') return null;
  const lower = raw.trim().toLowerCase();
  if (lower === 'sources' || lower === 'airports') return 'airports';
  if (lower === 'nodes') return 'nodes';
  return (VALID_TABS as readonly string[]).includes(lower) ? (lower as NodeSourcesTab) : null;
}

function normalizeTab(raw: unknown): NodeSourcesTab {
  return resolveNodeSourcesTab(raw) ?? 'airports';
}

const route = useRoute();
const router = useRouter();
const { t } = useI18n();

function resolveInitialTab(): NodeSourcesTab {
  const queryTab = resolveNodeSourcesTab(route?.query?.tab);
  if (queryTab) return queryTab;

  const rememberedTab = resolveNodeSourcesTab(readSessionPreference(NODE_SOURCES_ACTIVE_TAB_STORAGE_KEY));
  if (rememberedTab) return rememberedTab;

  return 'airports';
}

const activeTab = ref<NodeSourcesTab>(resolveInitialTab());
const {
  wrapperRef: tabsWrapperRef,
  canScrollLeft: tabsCanScrollLeft,
  canScrollRight: tabsCanScrollRight,
} = useScrollableTabs(activeTab);
const setTabsWrapperRef = bindElementRef(tabsWrapperRef);

function syncTabToRoute(tab: NodeSourcesTab, { clearSubQuery = false } = {}): void {
  if (!router || typeof router.replace !== 'function' || !route) return;
  const rawQueryTab = typeof route.query?.tab === 'string' ? route.query.tab.trim().toLowerCase() : '';
  const currentQueryTab = resolveNodeSourcesTab(rawQueryTab) || 'airports';
  const hasSubQuery = Boolean(route.query?.status || route.query?.focus);
  const needsCanonicalDefault = tab === 'airports' && rawQueryTab !== '';
  if (currentQueryTab === tab && !needsCanonicalDefault && (!clearSubQuery || !hasSubQuery)) {
    return;
  }

  const nextQuery = { ...route.query };
  if (clearSubQuery) {
    delete nextQuery.status;
    delete nextQuery.focus;
  }
  if (tab === 'airports') {
    delete nextQuery.tab;
  } else {
    nextQuery.tab = tab;
  }
  Promise.resolve(router.replace({ query: nextQuery })).catch(() => {});
}

let cancelTabsPrefetch: () => void = () => {};

onMounted(() => {
  const queryTab = resolveNodeSourcesTab(route?.query?.tab);
  if (queryTab) {
    activeTab.value = queryTab;
    writeSessionPreference(NODE_SOURCES_ACTIVE_TAB_STORAGE_KEY, queryTab);
    if (typeof route?.query?.tab === 'string' && route.query.tab.trim().toLowerCase() === 'sources') {
      syncTabToRoute(queryTab);
    }
  } else if (activeTab.value !== 'airports') {
    syncTabToRoute(activeTab.value);
  }
  cancelTabsPrefetch = scheduleIdlePrefetch([loadManualNodesView]);
});

onUnmounted(() => {
  cancelTabsPrefetch();
});

watch(
  () => route?.query?.tab,
  (newRawTab, oldRawTab) => {
    const nextTab = resolveNodeSourcesTab(newRawTab);
    if (nextTab) {
      if (nextTab !== activeTab.value) {
        activeTab.value = nextTab;
      }
      writeSessionPreference(NODE_SOURCES_ACTIVE_TAB_STORAGE_KEY, nextTab);
      return;
    }

    if (oldRawTab !== undefined && newRawTab === undefined) {
      activeTab.value = 'airports';
      writeSessionPreference(NODE_SOURCES_ACTIVE_TAB_STORAGE_KEY, 'airports');
    }
  },
);

function handleTabChange(next: string | number): void {
  const resolved = normalizeTab(String(next));
  activeTab.value = resolved;
  writeSessionPreference(NODE_SOURCES_ACTIVE_TAB_STORAGE_KEY, resolved);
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
    <WorkspaceTopBar data-testid="node-sources-topbar">
      <div :ref="setTabsWrapperRef" class="relative min-w-0 max-w-full flex-1 -mb-px">
        <Tabs :model-value="activeTab" orientation="horizontal" @update:model-value="handleTabChange">
          <TabsList
            :aria-label="t('nodeSources.navLabel')"
            as="nav"
            class="flex flex-nowrap justify-start"
            data-testid="node-sources-tablist"
            variant="underline"
          >
            <TabsTrigger
              v-for="tab in NODE_SOURCES_TABS"
              :key="tab.id"
              :data-testid="`node-sources-tab-${tab.id}`"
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
      <SubscriptionGroupsView v-if="activeTab === 'airports'" />
      <ManualNodesView v-else />
    </div>
  </div>
</template>

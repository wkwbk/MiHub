<script lang="ts" setup>
import type { Component } from 'vue';
import { computed, markRaw, onMounted, onUnmounted, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { ArrowRight, Boxes, Cpu, Server } from '@lucide/vue';
import WorkspaceTopBar from '@/components/layout/WorkspaceTopBar.vue';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import { Button } from '@/components/ui/button/index.js';
import { useScrollableTabs } from '@/composables/useScrollableTabs.js';
import { bindElementRef } from '@/utils/template-ref.js';
import { NODE_SOURCES_TABS, type NodeSourcesTab } from '@/constants/navigation.js';
import { useI18n } from '@/i18n/index.js';
import { useAgentStore } from '@/stores/useAgentStore.js';
import { fetchAgentInbounds, fetchAgentWorkers } from '@/lib/agent-api.js';
import type { InboundSpec, WorkerInfo } from '@/components/agents/types.js';
import SubscriptionGroupsView from '@/views/SubscriptionGroupsView.vue';
import { defineAsyncPanel } from '@/utils/async-panel.js';
import { scrollPrimaryContainerToTop } from '@/utils/desktop.js';
import { buildPanelPath } from '@/utils/panel-path.js';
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
const agentStore = useAgentStore();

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

const totalWorkersCount = computed(() => (agentStore.workers || []).length);
const onlineWorkersCount = computed(() => (agentStore.workers || []).filter((w) => w.online).length);
const enabledInboundsCount = computed(() =>
  (agentStore.inbounds || []).filter((ib) => ib && ib.enabled !== false).length,
);

async function ensureSelfHostedSummaryLoaded(): Promise<void> {
  if (agentStore.hasLoaded) return;
  try {
    const [wkRes, ibRes] = await Promise.all([
      Promise.resolve(fetchAgentWorkers<{ success?: boolean; workers?: WorkerInfo[] }>()).catch(() => null),
      Promise.resolve(fetchAgentInbounds<{ success?: boolean; inbounds?: InboundSpec[] }>()).catch(() => null),
    ]);
    if (wkRes?.success && Array.isArray(wkRes.workers)) {
      agentStore.workers = wkRes.workers;
    }
    if (ibRes?.success && Array.isArray(ibRes.inbounds)) {
      agentStore.inbounds = ibRes.inbounds;
    }
  } catch {
    // 主机管理不可用或未初始化时保持静默降级
  }
}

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
  void ensureSelfHostedSummaryLoaded();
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

function goToHosts(): void {
  if (!router) return;
  void router.push(buildPanelPath('/hosts'));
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

    <div class="app-page-container app-page-top space-y-4">
      <div
        class="flex flex-wrap items-center justify-between gap-3 rounded-md border border-line bg-surface card-shadow px-4 py-3 text-xs"
        data-testid="node-sources-self-hosted-bar"
      >
        <div class="flex items-center gap-2.5 min-w-0">
          <div class="flex h-7 w-7 shrink-0 items-center justify-center rounded-md border border-line bg-inset text-fg">
            <Cpu class="h-3.5 w-3.5" />
          </div>
          <div class="min-w-0">
            <div v-if="totalWorkersCount > 0" class="flex flex-wrap items-center gap-1.5 text-fg">
              <span class="font-medium">{{ t('nodeSources.selfHostedReadyTitle') }}</span>
              <span class="text-fg-muted font-mono">
                {{
                  t('nodeSources.selfHostedReadyStats', {
                    online: onlineWorkersCount,
                    total: totalWorkersCount,
                    inbounds: enabledInboundsCount,
                  })
                }}
              </span>
            </div>
            <div v-else class="flex flex-wrap items-center gap-1.5 text-fg-muted">
              <span class="font-medium text-fg">{{ t('nodeSources.selfHostedEmptyTitle') }}</span>
              <span>{{ t('nodeSources.selfHostedEmptyDesc') }}</span>
            </div>
          </div>
        </div>
        <Button size="sm" type="button" variant="secondary" data-testid="node-sources-go-hosts" @click="goToHosts">
          <span>{{ totalWorkersCount > 0 ? t('nodeSources.manageHosts') : t('nodeSources.connectHost') }}</span>
          <ArrowRight class="h-3.5 w-3.5 shrink-0" />
        </Button>
      </div>

      <SubscriptionGroupsView v-if="activeTab === 'airports'" />
      <ManualNodesView v-else />
    </div>
  </div>
</template>

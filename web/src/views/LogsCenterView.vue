<script lang="ts" setup>
import type { Component } from 'vue';
import { computed, markRaw, onMounted, onUnmounted, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { Activity, AlertTriangle, ClipboardList, Download, Loader2, Server, ShieldCheck } from '@lucide/vue';
import WorkspaceTopBar from '@/components/layout/WorkspaceTopBar.vue';
import SystemLogsPanel from '@/components/log-center/SystemLogsPanel.vue';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import { useScrollableTabs } from '@/composables/useScrollableTabs.js';
import { bindElementRef } from '@/utils/template-ref.js';
import { useI18n } from '@/i18n/index.js';
import { downloadDiagnosticsBundle } from '@/lib/system-logs-api.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { defineAsyncPanel } from '@/utils/async-panel.js';
import { scrollPrimaryContainerToTop } from '@/utils/desktop.js';
import { extractErrorMessage } from '@/utils/error-handler.js';
import { downloadBlobFile } from '@/utils/import-file.js';
import { prefetchLoader, scheduleIdlePrefetch, type PrefetchLoader } from '@/utils/prefetch.js';
import { readSessionPreference, writeSessionPreference } from '@/utils/session-preference.js';
import { LOGS_CENTER_ACTIVE_TAB_STORAGE_KEY } from '@/utils/workspace-tab-memory.js';

const props = withDefaults(
  defineProps<{
    embedded?: boolean;
  }>(),
  {
    embedded: false,
  },
);

const loadWorkerLogsPanel = () => import('@/components/log-center/WorkerLogsPanel.vue');
const loadAccessLogsPanel = () => import('@/components/log-center/AccessLogsPanel.vue');
const loadAuditLogsPanel = () => import('@/components/log-center/AuditLogsPanel.vue');
const loadErrorReportsPanel = () => import('@/components/log-center/ErrorReportsPanel.vue');

const WorkerLogsPanel = defineAsyncPanel(loadWorkerLogsPanel);
const AccessLogsPanel = defineAsyncPanel(loadAccessLogsPanel);
const AuditLogsPanel = defineAsyncPanel(loadAuditLogsPanel);
const ErrorReportsPanel = defineAsyncPanel(loadErrorReportsPanel);

type LogsTab = 'system' | 'workers' | 'access' | 'audit' | 'errors';

const TAB_LOADERS: Partial<Record<LogsTab, PrefetchLoader>> = {
  workers: loadWorkerLogsPanel,
  access: loadAccessLogsPanel,
  audit: loadAuditLogsPanel,
  errors: loadErrorReportsPanel,
};

interface LogTabItem {
  id: LogsTab;
  labelKey: string;
  shortLabelKey: string;
  icon: Component;
}

const VALID_TABS: readonly LogsTab[] = ['system', 'workers', 'access', 'audit', 'errors'];

const logTabs: readonly LogTabItem[] = [
  {
    id: 'system',
    labelKey: 'logsCenter.tabs.system',
    shortLabelKey: 'logsCenter.tabsShort.system',
    icon: markRaw(Activity),
  },
  {
    id: 'workers',
    labelKey: 'logsCenter.tabs.workers',
    shortLabelKey: 'logsCenter.tabsShort.workers',
    icon: markRaw(Server),
  },
  {
    id: 'access',
    labelKey: 'logsCenter.tabs.access',
    shortLabelKey: 'logsCenter.tabsShort.access',
    icon: markRaw(ClipboardList),
  },
  {
    id: 'audit',
    labelKey: 'logsCenter.tabs.audit',
    shortLabelKey: 'logsCenter.tabsShort.audit',
    icon: markRaw(ShieldCheck),
  },
  {
    id: 'errors',
    labelKey: 'logsCenter.tabs.errors',
    shortLabelKey: 'logsCenter.tabsShort.errors',
    icon: markRaw(AlertTriangle),
  },
];

function resolveLogsTab(raw: unknown): LogsTab | null {
  if (typeof raw === 'string') {
    const lower = raw.trim().toLowerCase() as LogsTab;
    if ((VALID_TABS as readonly string[]).includes(lower)) {
      return lower;
    }
  }
  return null;
}

function normalizeTab(raw: unknown): LogsTab {
  return resolveLogsTab(raw) ?? 'system';
}

const { t } = useI18n();
const { showToast } = useToastStore();
const route = useRoute();
const router = useRouter();

function readRouteTabParam(): unknown {
  return props.embedded ? route?.query?.logTab : route?.query?.tab;
}

function resolveInitialTab(): LogsTab {
  const queryTab = resolveLogsTab(readRouteTabParam());
  if (queryTab) return queryTab;

  const rememberedTab = resolveLogsTab(readSessionPreference(LOGS_CENTER_ACTIVE_TAB_STORAGE_KEY));
  if (rememberedTab) return rememberedTab;

  return 'system';
}

const activeTab = ref<LogsTab>(resolveInitialTab());
const {
  wrapperRef: tabsWrapperRef,
  canScrollLeft: tabsCanScrollLeft,
  canScrollRight: tabsCanScrollRight,
} = useScrollableTabs(activeTab);
const setTabsWrapperRef = bindElementRef(tabsWrapperRef);
const embeddedScrollFadeClass = computed(() => {
  if (tabsCanScrollLeft.value && tabsCanScrollRight.value) return 'scroll-fade-both';
  if (tabsCanScrollLeft.value) return 'scroll-fade-left';
  if (tabsCanScrollRight.value) return 'scroll-fade-right';
  return '';
});
const traceReqId = ref('');
const exportingBundle = ref(false);

function handleSubbarWheel(e: WheelEvent): void {
  const el = e.currentTarget as HTMLElement | null;
  if (el && el.scrollWidth > el.clientWidth && e.deltaY !== 0) {
    e.preventDefault();
    el.scrollLeft += e.deltaY;
  }
}

function syncTabToRoute(tab: LogsTab): void {
  if (!router || typeof router.replace !== 'function' || !route) return;
  const key = props.embedded ? 'logTab' : 'tab';
  const currentQueryTab = resolveLogsTab(readRouteTabParam()) || 'system';
  if (currentQueryTab === tab) return;

  const nextQuery = { ...route.query };
  if (tab === 'system') {
    delete nextQuery[key];
  } else {
    nextQuery[key] = tab;
  }
  Promise.resolve(router.replace({ query: nextQuery })).catch(() => {});
}

watch(
  () => (props.embedded ? route?.query?.logTab : route?.query?.tab),
  (newRawTab, oldRawTab) => {
    const nextTab = resolveLogsTab(newRawTab);
    if (nextTab) {
      if (nextTab !== activeTab.value) {
        activeTab.value = nextTab;
      }
      writeSessionPreference(LOGS_CENTER_ACTIVE_TAB_STORAGE_KEY, nextTab);
      return;
    }

    if (oldRawTab !== undefined && newRawTab === undefined) {
      activeTab.value = 'system';
      writeSessionPreference(LOGS_CENTER_ACTIVE_TAB_STORAGE_KEY, 'system');
    }
  },
);

function handleTabChange(next: string | number): void {
  const resolved = normalizeTab(String(next));
  activeTab.value = resolved;
  writeSessionPreference(LOGS_CENTER_ACTIVE_TAB_STORAGE_KEY, resolved);
  syncTabToRoute(resolved);

  const desktopContainer =
    typeof document !== 'undefined' ? document.querySelector<HTMLElement>('[data-desktop-scroll-container]') : null;
  if (desktopContainer && desktopContainer.scrollTop > 120) {
    scrollPrimaryContainerToTop('auto');
  } else if (typeof window !== 'undefined' && window.scrollY > 120) {
    window.scrollTo?.({ top: 0, behavior: 'auto' });
  }
}

function handleTraceReqId(reqId: string): void {
  traceReqId.value = reqId;
  handleTabChange('system');
}

async function handleExportDiagnostics(): Promise<void> {
  if (exportingBundle.value) return;
  exportingBundle.value = true;
  try {
    const { blob, filename } = await downloadDiagnosticsBundle();
    downloadBlobFile(blob, filename);
    showToast(t('logsCenter.diagnostics.exportSuccess'), 'success');
  } catch (err) {
    showToast(t('logsCenter.diagnostics.exportFailed', { message: extractErrorMessage(err, 'error') }), 'error');
  } finally {
    exportingBundle.value = false;
  }
}

let cancelPanelsPrefetch: () => void = () => {};

onMounted(() => {
  const queryTab = resolveLogsTab(readRouteTabParam());
  if (queryTab) {
    activeTab.value = queryTab;
    writeSessionPreference(LOGS_CENTER_ACTIVE_TAB_STORAGE_KEY, queryTab);
  } else if (activeTab.value !== 'system') {
    syncTabToRoute(activeTab.value);
  }

  cancelPanelsPrefetch = scheduleIdlePrefetch([
    loadWorkerLogsPanel,
    loadAccessLogsPanel,
    loadAuditLogsPanel,
    loadErrorReportsPanel,
  ]);
});

onUnmounted(() => {
  cancelPanelsPrefetch();
});
</script>

<template>
  <div class="w-full">
    <WorkspaceTopBar v-if="!embedded" actions-test-id="logs-topbar-actions" data-testid="logs-topbar">
      <div :ref="setTabsWrapperRef" class="relative min-w-0 max-w-full flex-1 -mb-px">
        <Tabs :model-value="activeTab" orientation="horizontal" @update:model-value="handleTabChange">
          <TabsList
            :aria-label="t('logsCenter.navLabel')"
            as="nav"
            class="flex flex-nowrap justify-start"
            data-testid="logs-tablist"
            variant="underline"
          >
            <TabsTrigger
              v-for="tab in logTabs"
              :key="tab.id"
              :data-testid="`logs-tab-${tab.id}`"
              :title="t(tab.labelKey)"
              :value="tab.id"
              class="group shrink-0 px-2 sm:px-2.5"
              variant="underline"
              @focus="prefetchLoader(TAB_LOADERS[tab.id])"
              @mouseenter="prefetchLoader(TAB_LOADERS[tab.id])"
            >
              <component :is="tab.icon" class="hidden sm:block h-3.5 w-3.5 shrink-0" stroke-width="1.75" />
              <span class="sm:hidden truncate">{{ t(tab.shortLabelKey) }}</span>
              <span class="hidden sm:inline truncate">{{ t(tab.labelKey) }}</span>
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

      <template #actions>
        <button
          :disabled="exportingBundle"
          :title="t('logsCenter.diagnostics.exportHint')"
          class="h-7 px-2.5 sm:px-3 rounded-md text-xs font-medium transition-colors inline-flex items-center justify-center gap-1.5 border whitespace-nowrap bg-surface border-line text-fg hover:bg-hover hover:border-line-strong shadow-[0_1px_2px_rgba(0,0,0,0.04)] disabled:bg-active disabled:text-fg-subtle disabled:cursor-not-allowed cursor-pointer"
          data-testid="export-diagnostics-bundle-btn"
          type="button"
          @click="handleExportDiagnostics"
        >
          <Loader2 v-if="exportingBundle" class="h-3.5 w-3.5 animate-spin shrink-0" />
          <Download v-else class="h-3.5 w-3.5 text-fg-muted shrink-0" />
          <span class="sm:hidden">{{
            exportingBundle ? t('logsCenter.diagnostics.exporting') : t('logsCenter.diagnostics.exportBtnShort')
          }}</span>
          <span class="hidden sm:inline">{{
            exportingBundle ? t('logsCenter.diagnostics.exporting') : t('logsCenter.diagnostics.exportBtn')
          }}</span>
        </button>
      </template>
    </WorkspaceTopBar>

    <div :class="embedded ? 'space-y-4' : 'app-page-container app-page-top'">
      <div
        v-if="embedded"
        class="flex flex-nowrap items-center gap-2 rounded-md border border-line bg-surface card-shadow p-1.5 sm:p-2"
        data-testid="logs-embedded-subbar"
      >
        <div :ref="setTabsWrapperRef" class="relative min-w-0 flex-1">
          <div
            :class="embeddedScrollFadeClass"
            class="flex flex-nowrap items-center gap-1 overflow-x-auto no-scrollbar"
            data-slot="tabs-list"
            data-testid="logs-embedded-tablist"
            role="tablist"
            @wheel="handleSubbarWheel"
          >
            <button
              v-for="tab in logTabs"
              :key="tab.id"
              :aria-selected="activeTab === tab.id"
              :class="
                activeTab === tab.id
                  ? 'border-line-strong bg-active text-fg font-semibold'
                  : 'border-transparent bg-transparent text-fg-muted hover:text-fg hover:bg-hover'
              "
              :data-state="activeTab === tab.id ? 'active' : 'inactive'"
              :data-testid="`logs-tab-${tab.id}`"
              :title="t(tab.labelKey)"
              class="inline-flex h-7 shrink-0 items-center gap-1.5 whitespace-nowrap rounded-md border px-2.5 text-xs transition-colors cursor-pointer"
              role="tab"
              type="button"
              @click="handleTabChange(tab.id)"
              @focus="prefetchLoader(TAB_LOADERS[tab.id])"
              @mouseenter="prefetchLoader(TAB_LOADERS[tab.id])"
            >
              <component :is="tab.icon" class="hidden sm:block h-3.5 w-3.5 shrink-0" stroke-width="1.75" />
              <span class="sm:hidden truncate">{{ t(tab.shortLabelKey) }}</span>
              <span class="hidden sm:inline truncate">{{ t(tab.labelKey) }}</span>
            </button>
          </div>
        </div>

        <div class="shrink-0 pl-2 border-l border-line">
          <button
            :disabled="exportingBundle"
            :title="t('logsCenter.diagnostics.exportHint')"
            class="h-7 px-2 sm:px-2.5 rounded-md text-xs font-medium transition-colors inline-flex items-center justify-center gap-1.5 border whitespace-nowrap bg-surface border-line text-fg hover:bg-hover hover:border-line-strong shadow-[0_1px_2px_rgba(0,0,0,0.04)] disabled:bg-active disabled:text-fg-subtle disabled:cursor-not-allowed cursor-pointer"
            data-testid="export-diagnostics-bundle-btn"
            type="button"
            @click="handleExportDiagnostics"
          >
            <Loader2 v-if="exportingBundle" class="h-3.5 w-3.5 animate-spin shrink-0" />
            <Download v-else class="h-3.5 w-3.5 text-fg-muted shrink-0" />
            <span class="sm:hidden">{{
              exportingBundle ? t('logsCenter.diagnostics.exporting') : t('logsCenter.diagnostics.exportBtnShort')
            }}</span>
            <span class="hidden sm:inline">{{
              exportingBundle ? t('logsCenter.diagnostics.exporting') : t('logsCenter.diagnostics.exportBtn')
            }}</span>
          </button>
        </div>
      </div>

      <SystemLogsPanel v-if="activeTab === 'system'" :initial-req-id="traceReqId" />
      <WorkerLogsPanel v-else-if="activeTab === 'workers'" />
      <AccessLogsPanel v-else-if="activeTab === 'access'" />
      <AuditLogsPanel v-else-if="activeTab === 'audit'" @trace-req-id="handleTraceReqId" />
      <ErrorReportsPanel v-else />
    </div>
  </div>
</template>

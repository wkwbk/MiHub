<script lang="ts" setup>
import type { Component } from 'vue';
import { defineAsyncComponent, markRaw, onMounted, onUnmounted, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { Activity, AlertTriangle, ClipboardList, Download, Loader2, Server, ShieldCheck } from '@lucide/vue';
import WorkspaceTopBar from '@/components/layout/WorkspaceTopBar.vue';
import SystemLogsPanel from '@/components/log-center/SystemLogsPanel.vue';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import { useScrollableTabs } from '@/composables/useScrollableTabs.js';
import { useI18n } from '@/i18n/index.js';
import { downloadDiagnosticsBundle } from '@/lib/system-logs-api.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { scrollPrimaryContainerToTop } from '@/utils/desktop.js';
import { extractErrorMessage } from '@/utils/error-handler.js';
import { downloadBlobFile } from '@/utils/import-file.js';
import { scheduleIdlePrefetch } from '@/utils/prefetch.js';

const loadWorkerLogsPanel = () => import('@/components/log-center/WorkerLogsPanel.vue');
const loadAccessLogsPanel = () => import('@/components/log-center/AccessLogsPanel.vue');
const loadAuditLogsPanel = () => import('@/components/log-center/AuditLogsPanel.vue');
const loadErrorReportsPanel = () => import('@/components/log-center/ErrorReportsPanel.vue');

const WorkerLogsPanel = defineAsyncComponent(loadWorkerLogsPanel);
const AccessLogsPanel = defineAsyncComponent(loadAccessLogsPanel);
const AuditLogsPanel = defineAsyncComponent(loadAuditLogsPanel);
const ErrorReportsPanel = defineAsyncComponent(loadErrorReportsPanel);

type LogsTab = 'system' | 'workers' | 'access' | 'audit' | 'errors';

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

function normalizeTab(raw: unknown): LogsTab {
  if (typeof raw === 'string') {
    const lower = raw.trim().toLowerCase() as LogsTab;
    if ((VALID_TABS as readonly string[]).includes(lower)) {
      return lower;
    }
  }
  return 'system';
}

const { t } = useI18n();
const { showToast } = useToastStore();
const route = useRoute();
const router = useRouter();

const activeTab = ref<LogsTab>(normalizeTab(route?.query?.tab));
const {
  wrapperRef: tabsWrapperRef,
  canScrollLeft: tabsCanScrollLeft,
  canScrollRight: tabsCanScrollRight,
} = useScrollableTabs(activeTab);
const traceReqId = ref('');
const exportingBundle = ref(false);

watch(
  () => route?.query?.tab,
  (next) => {
    const normalized = normalizeTab(next);
    if (normalized !== activeTab.value) {
      activeTab.value = normalized;
    }
  },
);

function handleTabChange(next: string | number): void {
  const resolved = normalizeTab(String(next));
  activeTab.value = resolved;
  if (router && route) {
    const nextQuery = { ...route.query };
    if (resolved === 'system') {
      delete nextQuery.tab;
    } else {
      nextQuery.tab = resolved;
    }
    void router.replace({ query: nextQuery }).catch(() => {});
  }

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
    <WorkspaceTopBar actions-test-id="logs-topbar-actions" data-testid="logs-topbar">
      <div ref="tabsWrapperRef" class="relative min-w-0 max-w-full flex-1 -mb-px">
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

    <div class="app-page-container app-page-top">
      <SystemLogsPanel v-if="activeTab === 'system'" :initial-req-id="traceReqId" />
      <WorkerLogsPanel v-else-if="activeTab === 'workers'" />
      <AccessLogsPanel v-else-if="activeTab === 'access'" />
      <AuditLogsPanel v-else-if="activeTab === 'audit'" @trace-req-id="handleTraceReqId" />
      <ErrorReportsPanel v-else />
    </div>
  </div>
</template>

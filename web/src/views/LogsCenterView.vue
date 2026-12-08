<script lang="ts" setup>
import { defineAsyncComponent, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { Activity, AlertTriangle, ClipboardList, Download, Loader2, Server, ShieldCheck } from '@lucide/vue';
import SystemLogsPanel from '@/components/log-center/SystemLogsPanel.vue';
import { Button } from '@/components/ui/button/index.js';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import { useScrollableTabs } from '@/composables/useScrollableTabs.js';
import { useI18n } from '@/i18n/index.js';
import { downloadDiagnosticsBundle } from '@/lib/system-logs-api.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { extractErrorMessage } from '@/utils/error-handler.js';
import { downloadBlobFile } from '@/utils/import-file.js';

const WorkerLogsPanel = defineAsyncComponent(() => import('@/components/log-center/WorkerLogsPanel.vue'));
const AccessLogsPanel = defineAsyncComponent(() => import('@/components/log-center/AccessLogsPanel.vue'));
const AuditLogsPanel = defineAsyncComponent(() => import('@/components/log-center/AuditLogsPanel.vue'));
const ErrorReportsPanel = defineAsyncComponent(() => import('@/components/log-center/ErrorReportsPanel.vue'));

type LogsTab = 'system' | 'workers' | 'access' | 'audit' | 'errors';

const VALID_TABS: readonly LogsTab[] = ['system', 'workers', 'access', 'audit', 'errors'];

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
</script>

<template>
  <div class="w-full space-y-4">
    <section
      class="rounded-md border border-line bg-surface card-shadow p-4 flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between"
    >
      <div class="min-w-0 space-y-1">
        <h1 class="text-lg font-semibold text-fg tracking-tight">{{ t('logsCenter.title') }}</h1>
        <p class="text-xs text-fg-muted">{{ t('logsCenter.subtitle') }}</p>
      </div>
      <Button
        :disabled="exportingBundle"
        :title="t('logsCenter.diagnostics.exportHint')"
        class="shrink-0 self-start sm:self-auto"
        data-testid="export-diagnostics-bundle-btn"
        size="sm"
        type="button"
        variant="secondary"
        @click="handleExportDiagnostics"
      >
        <Loader2 v-if="exportingBundle" class="h-3.5 w-3.5 animate-spin" />
        <Download v-else class="h-3.5 w-3.5" />
        <span>{{
          exportingBundle ? t('logsCenter.diagnostics.exporting') : t('logsCenter.diagnostics.exportBtn')
        }}</span>
      </Button>
    </section>

    <div ref="tabsWrapperRef" class="relative">
      <Tabs :model-value="activeTab" @update:model-value="handleTabChange">
        <TabsList
          class="flex w-full flex-nowrap justify-start overflow-x-auto no-scrollbar sm:grid sm:grid-cols-5"
          variant="surface"
        >
          <TabsTrigger
            class="grow shrink-0 px-3 gap-1.5 sm:gap-2"
            data-testid="logs-tab-system"
            value="system"
            variant="surface"
          >
            <Activity class="h-4 w-4 shrink-0" stroke-width="1.75" />
            <span class="truncate">{{ t('logsCenter.tabs.system') }}</span>
          </TabsTrigger>
          <TabsTrigger
            class="grow shrink-0 px-3 gap-1.5 sm:gap-2"
            data-testid="logs-tab-workers"
            value="workers"
            variant="surface"
          >
            <Server class="h-4 w-4 shrink-0" stroke-width="1.75" />
            <span class="truncate">{{ t('logsCenter.tabs.workers') }}</span>
          </TabsTrigger>
          <TabsTrigger
            class="grow shrink-0 px-3 gap-1.5 sm:gap-2"
            data-testid="logs-tab-access"
            value="access"
            variant="surface"
          >
            <ClipboardList class="h-4 w-4 shrink-0" stroke-width="1.75" />
            <span class="truncate">{{ t('logsCenter.tabs.access') }}</span>
          </TabsTrigger>
          <TabsTrigger
            class="grow shrink-0 px-3 gap-1.5 sm:gap-2"
            data-testid="logs-tab-audit"
            value="audit"
            variant="surface"
          >
            <ShieldCheck class="h-4 w-4 shrink-0" stroke-width="1.75" />
            <span class="truncate">{{ t('logsCenter.tabs.audit') }}</span>
          </TabsTrigger>
          <TabsTrigger
            class="grow shrink-0 px-3 gap-1.5 sm:gap-2"
            data-testid="logs-tab-errors"
            value="errors"
            variant="surface"
          >
            <AlertTriangle class="h-4 w-4 shrink-0" stroke-width="1.75" />
            <span class="truncate">{{ t('logsCenter.tabs.errors') }}</span>
          </TabsTrigger>
        </TabsList>
      </Tabs>
      <div
        v-if="tabsCanScrollLeft"
        aria-hidden="true"
        class="pointer-events-none sm:hidden absolute inset-y-px left-px w-6 rounded-l-md bg-linear-to-r from-surface to-transparent"
      />
      <div
        v-if="tabsCanScrollRight"
        aria-hidden="true"
        class="pointer-events-none sm:hidden absolute inset-y-px right-px w-7 rounded-r-md bg-linear-to-l from-surface to-transparent"
      />
    </div>

    <SystemLogsPanel v-if="activeTab === 'system'" :initial-req-id="traceReqId" />
    <WorkerLogsPanel v-else-if="activeTab === 'workers'" />
    <AccessLogsPanel v-else-if="activeTab === 'access'" />
    <AuditLogsPanel v-else-if="activeTab === 'audit'" @trace-req-id="handleTraceReqId" />
    <ErrorReportsPanel v-else />
  </div>
</template>

<script lang="ts" setup>
import type { Component } from 'vue';
import { markRaw, ref } from 'vue';
import { Activity, AlertTriangle, Download, Loader2, Server, ShieldCheck } from '@lucide/vue';
import { Button } from '@/components/ui/button/index.js';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import SystemLogsPanel from '@/components/log-center/SystemLogsPanel.vue';
import WorkerLogsPanel from '@/components/log-center/WorkerLogsPanel.vue';
import AuditLogsPanel from '@/components/log-center/AuditLogsPanel.vue';
import ErrorReportsPanel from '@/components/log-center/ErrorReportsPanel.vue';
import { useScrollableTabs } from '@/composables/useScrollableTabs.js';
import { bindElementRef } from '@/utils/template-ref.js';
import { useI18n } from '@/i18n/index.js';
import { downloadDiagnosticsBundle } from '@/lib/system-logs-api.js';
import { useToastStore } from '@/stores/useToastStore.js';
import {
  handleHorizontalWheelScroll,
  scrollPrimaryContainerToTop,
  scrollPrimaryContainerToTopIfScrolled,
} from '@/utils/desktop.js';
import { extractErrorMessage } from '@/utils/error-handler.js';
import { downloadBlobFile } from '@/utils/import-file.js';
import { readSessionPreference, writeSessionPreference } from '@/utils/local-preference.js';
import { LOGS_CENTER_ACTIVE_TAB_STORAGE_KEY } from '@/utils/workspace-tab-memory.js';

type LogsTab = 'system' | 'workers' | 'audit' | 'errors';

interface LogTabItem {
  id: LogsTab;
  labelKey: string;
  shortLabelKey: string;
  icon: Component;
}

const VALID_TABS: readonly LogsTab[] = ['system', 'workers', 'audit', 'errors'];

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

function resolveInitialTab(): LogsTab {
  const rememberedTab = resolveLogsTab(readSessionPreference(LOGS_CENTER_ACTIVE_TAB_STORAGE_KEY));
  return rememberedTab ?? 'system';
}

const activeTab = ref<LogsTab>(resolveInitialTab());
const { wrapperRef: tabsWrapperRef, scrollFadeClass: embeddedScrollFadeClass } = useScrollableTabs(activeTab);
const setTabsWrapperRef = bindElementRef(tabsWrapperRef);
const traceReqId = ref('');
const exportingBundle = ref(false);

function handleTabChange(next: string | number): void {
  const resolved = normalizeTab(String(next));
  if (resolved === activeTab.value) {
    scrollPrimaryContainerToTop('smooth');
    return;
  }
  activeTab.value = resolved;
  writeSessionPreference(LOGS_CENTER_ACTIVE_TAB_STORAGE_KEY, resolved);
  scrollPrimaryContainerToTopIfScrolled();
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
    <div class="bezel-card" data-testid="logs-embedded-subbar">
      <div class="bezel-card-inner flex flex-nowrap items-center gap-2 p-1.5 sm:p-2">
        <div :ref="setTabsWrapperRef" class="relative min-w-0 flex-1">
          <Tabs :model-value="activeTab" @update:model-value="(val) => handleTabChange(String(val) as LogsTab)">
            <TabsList
              :aria-label="t('logsCenter.navLabel')"
              :class="embeddedScrollFadeClass"
              class="flex flex-nowrap items-center gap-1 overflow-x-auto no-scrollbar rounded-none border-0 bg-transparent p-0"
              data-testid="logs-embedded-tablist"
              @wheel="handleHorizontalWheelScroll"
            >
              <TabsTrigger
                v-for="tab in logTabs"
                :key="tab.id"
                :data-testid="`logs-tab-${tab.id}`"
                :title="t(tab.labelKey)"
                :value="tab.id"
                class="h-7 min-h-0 rounded-md px-2.5 py-0 data-[state=active]:font-semibold"
                @click="handleTabChange(tab.id)"
              >
                <component :is="tab.icon" class="hidden sm:block h-3.5 w-3.5 shrink-0" stroke-width="1.75" />
                <span class="sm:hidden truncate">{{ t(tab.shortLabelKey) }}</span>
                <span class="hidden sm:inline truncate">{{ t(tab.labelKey) }}</span>
              </TabsTrigger>
            </TabsList>
          </Tabs>
        </div>

        <div class="shrink-0 pl-2 border-l border-line">
          <Button
            :disabled="exportingBundle"
            :title="t('logsCenter.diagnostics.exportHint')"
            class="bg-surface shadow-[0_1px_2px_rgba(0,0,0,0.04)]"
            data-testid="export-diagnostics-bundle-btn"
            size="xs"
            type="button"
            variant="outline"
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
          </Button>
        </div>
      </div>
    </div>

    <Transition mode="out-in" name="tab-fade">
      <SystemLogsPanel v-if="activeTab === 'system'" key="system" :initial-req-id="traceReqId" />
      <WorkerLogsPanel v-else-if="activeTab === 'workers'" key="workers" />
      <AuditLogsPanel v-else-if="activeTab === 'audit'" key="audit" @trace-req-id="handleTraceReqId" />
      <ErrorReportsPanel v-else key="errors" />
    </Transition>
  </div>
</template>

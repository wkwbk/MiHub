<script setup lang="ts">
import { ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { Activity, AlertTriangle, ClipboardList, Server } from '@lucide/vue';
import AccessLogsPanel from '@/components/log-center/AccessLogsPanel.vue';
import ErrorReportsPanel from '@/components/log-center/ErrorReportsPanel.vue';
import SystemLogsPanel from '@/components/log-center/SystemLogsPanel.vue';
import WorkerLogsPanel from '@/components/log-center/WorkerLogsPanel.vue';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import { useI18n } from '@/i18n/index.js';

type LogsTab = 'system' | 'workers' | 'access' | 'errors';

const VALID_TABS: readonly LogsTab[] = ['system', 'workers', 'access', 'errors'];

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
const route = useRoute();
const router = useRouter();

const activeTab = ref<LogsTab>(normalizeTab(route?.query?.tab));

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
</script>

<template>
  <div class="w-full max-w-7xl mx-auto px-4 md:px-5 lg:px-8 py-6 space-y-5">
    <div class="space-y-1">
      <h1 class="text-xl font-semibold text-fg tracking-tight">{{ t('logsCenter.title') }}</h1>
      <p class="text-xs text-fg-muted">{{ t('logsCenter.subtitle') }}</p>
    </div>

    <Tabs :model-value="activeTab" @update:model-value="handleTabChange">
      <TabsList class="w-full justify-start overflow-x-auto no-scrollbar">
        <TabsTrigger data-testid="logs-tab-system" value="system">
          <Activity class="h-3.5 w-3.5 mr-1.5" />
          <span>{{ t('logsCenter.tabs.system') }}</span>
        </TabsTrigger>
        <TabsTrigger data-testid="logs-tab-workers" value="workers">
          <Server class="h-3.5 w-3.5 mr-1.5" />
          <span>{{ t('logsCenter.tabs.workers') }}</span>
        </TabsTrigger>
        <TabsTrigger data-testid="logs-tab-access" value="access">
          <ClipboardList class="h-3.5 w-3.5 mr-1.5" />
          <span>{{ t('logsCenter.tabs.access') }}</span>
        </TabsTrigger>
        <TabsTrigger data-testid="logs-tab-errors" value="errors">
          <AlertTriangle class="h-3.5 w-3.5 mr-1.5" />
          <span>{{ t('logsCenter.tabs.errors') }}</span>
        </TabsTrigger>
      </TabsList>
    </Tabs>

    <SystemLogsPanel v-if="activeTab === 'system'" />
    <WorkerLogsPanel v-else-if="activeTab === 'workers'" />
    <AccessLogsPanel v-else-if="activeTab === 'access'" />
    <ErrorReportsPanel v-else />
  </div>
</template>

<script lang="ts" setup>
import { computed, ref, watch } from 'vue';
import { Check, ChevronDown, Copy, RefreshCw, Trash2 } from '@lucide/vue';
import { confirmAction } from '@/composables/useConfirm.js';
import TabSkeleton from '@/components/ui/TabSkeleton.vue';
import { useI18n } from '@/i18n/index.js';
import { useClearErrorReportsMutation, useErrorReportsQuery } from '@/queries/useLogsQueries.js';
import { type FrontendErrorReport } from '@/lib/system-logs-api.js';
import { resolveComponentQueryClient } from '@/lib/query-client.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import { extractErrorMessage } from '@/utils/error-handler.js';
import { Button } from '@/components/ui/button/index.js';
import { Badge } from '@/components/ui/badge/index.js';
import { SearchInput } from '@/components/ui/search-input/index.js';

const { t, locale } = useI18n();
const { showToast } = useToastStore();
const queryClient = resolveComponentQueryClient();
const errorsQuery = useErrorReportsQuery({ queryClient });
const clearErrorsMutation = useClearErrorReportsMutation(queryClient);

const reports = computed<FrontendErrorReport[]>(() => errorsQuery.data.value ?? []);
const hasLoaded = computed(() => errorsQuery.data.value !== undefined || errorsQuery.isFetched.value);
const loading = computed(() => errorsQuery.isFetching.value);
const clearing = computed(() => clearErrorsMutation.isPending.value);
const searchQuery = ref('');
const expandedId = ref<string | null>(null);
const copiedId = ref<string | null>(null);

watch(
  () => errorsQuery.error.value,
  (err) => {
    if (err && errorsQuery.data.value === undefined) {
      showToast(t('logsCenter.errors.loadFailed', { message: extractErrorMessage(err, 'error') }), 'error');
    }
  },
);

const filteredReports = computed(() => {
  const q = searchQuery.value.trim().toLowerCase();
  if (!q) return reports.value;
  return reports.value.filter((item) => {
    const text = [item.message, item.context, item.url, item.ip, item.stack].filter(Boolean).join(' ').toLowerCase();
    return text.includes(q);
  });
});

function formatTime(report: FrontendErrorReport): string {
  const raw = report.receivedAt || report.timestamp;
  if (!raw) return '-';
  const d = new Date(raw);
  if (Number.isNaN(d.getTime())) return String(raw);
  return d.toLocaleString(locale.value, { hour12: false });
}

async function loadReports(silent = false): Promise<void> {
  const res = await errorsQuery.refetch();
  if (res.error && !silent) {
    showToast(t('logsCenter.errors.loadFailed', { message: extractErrorMessage(res.error, 'error') }), 'error');
  }
}

async function handleClear(): Promise<void> {
  if (clearing.value || reports.value.length === 0) return;
  const confirmed = await confirmAction({
    title: t('logsCenter.errors.clearConfirmTitle'),
    message: t('logsCenter.errors.clearConfirmBody'),
    variant: 'danger',
  });
  if (!confirmed) return;

  try {
    await clearErrorsMutation.mutateAsync();
    showToast(t('logsCenter.errors.cleared'), 'success');
  } catch (err) {
    showToast(t('logsCenter.errors.loadFailed', { message: extractErrorMessage(err, 'error') }), 'error');
  }
}

async function copyReport(report: FrontendErrorReport): Promise<void> {
  const ok = await copyTextToClipboard(JSON.stringify(report, null, 2));
  if (ok) {
    copiedId.value = report.id;
    showToast(t('logsCenter.errors.copied'), 'success');
    setTimeout(() => {
      if (copiedId.value === report.id) copiedId.value = null;
    }, 1500);
  }
}
</script>

<template>
  <div class="space-y-4">
    <TabSkeleton
      v-if="!hasLoaded"
      :label="t('logsCenter.errors.loading')"
      :show-subbar="false"
      data-testid="error-reports-loading"
      variant="logs"
    />

    <template v-else>
      <div class="bezel-card">
        <div class="bezel-card-inner p-3.5 sm:p-4">
          <div class="flex flex-col sm:flex-row sm:items-center gap-2">
            <SearchInput
              v-model="searchQuery"
              :clear-label="t('logsCenter.system.clearSearch')"
              :placeholder="t('logsCenter.errors.searchPlaceholder')"
              class="w-full sm:flex-1 sm:min-w-0"
              size="sm"
            />

            <div class="flex items-center justify-end gap-1.5 shrink-0">
              <Button
                :aria-label="t('logsCenter.errors.refresh')"
                :disabled="loading"
                :title="t('logsCenter.errors.refresh')"
                class="w-8 px-0 sm:w-auto sm:px-2.5"
                data-testid="error-reports-refresh-btn"
                size="sm"
                type="button"
                variant="secondary"
                @click="loadReports"
              >
                <RefreshCw :class="{ 'animate-spin': loading }" class="h-3.5 w-3.5 shrink-0" />
                <span class="hidden sm:inline">{{ t('logsCenter.errors.refresh') }}</span>
              </Button>
              <Button
                :aria-label="t('logsCenter.errors.clearAll')"
                :disabled="clearing || reports.length === 0"
                :title="t('logsCenter.errors.clearAll')"
                class="w-8 px-0 sm:w-auto sm:px-2.5"
                data-testid="error-reports-clear-btn"
                size="sm"
                type="button"
                variant="destructive"
                @click="handleClear"
              >
                <Trash2 class="h-3.5 w-3.5 shrink-0" />
                <span class="hidden sm:inline">{{ t('logsCenter.errors.clearAll') }}</span>
              </Button>
            </div>
          </div>
        </div>

        <div class="bezel-card-tray">
          <p class="text-[11px] text-fg-subtle">{{ t('logsCenter.errors.hint') }}</p>
        </div>
      </div>

      <TabSkeleton
        v-if="loading && reports.length === 0"
        :label="t('logsCenter.errors.loading')"
        :show-subbar="false"
        :show-toolbar="false"
        data-testid="error-reports-loading"
        variant="logs"
      />
      <div v-else class="bezel-card overflow-hidden">
        <div class="bezel-card-inner overflow-hidden">
          <div v-if="filteredReports.length === 0" class="p-10 text-center text-xs text-fg-subtle">
            {{ t('logsCenter.errors.empty') }}
          </div>
          <div v-else class="divide-y divide-line-subtle max-h-[65vh] overflow-y-auto overflow-x-hidden">
            <div
              v-for="report in filteredReports"
              :key="report.id"
              class="px-3 sm:px-4 py-2.5 hover:bg-hover/60 transition-colors cursor-pointer min-w-0"
              data-testid="error-report-row"
              @click="expandedId = expandedId === report.id ? null : report.id"
            >
              <div class="flex items-center justify-between gap-2 min-w-0 text-xs">
                <div class="flex flex-wrap items-center gap-1.5 min-w-0 flex-1">
                  <Badge class="font-semibold" size="2xs" variant="danger"> ERR </Badge>
                  <span
                    v-if="report.context"
                    class="rounded-sm border border-line bg-inset px-1.5 py-0.5 leading-none font-mono text-[11px] text-fg-muted max-w-full truncate"
                  >
                    {{ report.context }}
                  </span>
                </div>
                <div class="flex items-center gap-1.5 text-[11px] text-fg-subtle font-mono tabular-nums shrink-0">
                  <span>{{ formatTime(report) }}</span>
                  <ChevronDown
                    :class="{ 'rotate-180': expandedId === report.id }"
                    class="h-3.5 w-3.5 transition-transform"
                  />
                </div>
              </div>

              <p class="mt-1 text-xs font-medium text-fg leading-snug wrap-break-word min-w-0">
                {{ report.message || 'Unknown error' }}
              </p>

              <div
                v-if="report.url || report.ip"
                class="mt-1 flex flex-wrap gap-x-3 gap-y-0.5 font-mono text-[11px] text-fg-subtle min-w-0"
              >
                <span v-if="report.url" class="break-all min-w-0">{{ report.url }}</span>
                <span v-if="report.ip" class="break-all min-w-0">{{ report.ip }}</span>
              </div>

              <div
                v-if="expandedId === report.id"
                class="mt-2 rounded-md border border-line bg-inset p-3 space-y-2 text-xs min-w-0"
                @click.stop
              >
                <div class="flex justify-end">
                  <Button size="sm" type="button" variant="secondary" @click="copyReport(report)">
                    <Check v-if="copiedId === report.id" class="h-3 w-3" />
                    <Copy v-else class="h-3 w-3" />
                    <span>{{ t('logsCenter.errors.copyDetail') }}</span>
                  </Button>
                </div>
                <div v-if="report.stack">
                  <div class="text-[11px] font-medium text-fg-subtle mb-1">{{ t('logsCenter.errors.stackLabel') }}</div>
                  <pre class="font-mono text-[11px] text-fg-muted whitespace-pre-wrap break-all">{{
                    report.stack
                  }}</pre>
                </div>
                <div v-if="report.userAgent" class="text-[11px] text-fg-muted font-mono break-all">
                  <span class="text-fg-subtle">{{ t('logsCenter.errors.uaLabel') }}: </span>{{ report.userAgent }}
                </div>
                <div v-if="report.additionalData">
                  <div class="text-[11px] font-medium text-fg-subtle mb-1">{{ t('logsCenter.errors.extraLabel') }}</div>
                  <pre class="font-mono text-[11px] text-fg-muted whitespace-pre-wrap break-all">{{
                    JSON.stringify(report.additionalData, null, 2)
                  }}</pre>
                </div>
              </div>
            </div>
          </div>
        </div>
      </div>
    </template>
  </div>
</template>

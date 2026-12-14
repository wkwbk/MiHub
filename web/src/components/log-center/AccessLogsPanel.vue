<script lang="ts" setup>
import { computed, ref, watch } from 'vue';
import { BarChart3, ChevronDown, Loader2, RefreshCw, Search, ShieldAlert, Trash2, X } from '@lucide/vue';
import { buildPanelPath } from '@/utils/panel-path.js';
import { confirmAction } from '@/composables/useConfirm.js';
import { useI18n } from '@/i18n/index.js';
import { getClientInfo } from '@/lib/utils.js';
import { resolveComponentQueryClient } from '@/lib/query-client.js';
import { clearAccessLogsWithQuery, useAccessLogsQuery } from '@/queries/useAccessLogsQuery.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { formatRejectReason } from '@/utils/access-log-format.js';
import { extractErrorMessage } from '@/utils/error-handler.js';
import { Button } from '@/components/ui/button/index.js';
import { Input } from '@/components/ui/input/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';

interface AccessLogRecord {
  id?: string;
  profileId?: string;
  profileName?: string;
  shareId?: string;
  shareRemark?: string;
  status?: string;
  rejectReason?: string;
  httpStatus?: number;
  userAgent?: string;
  timestamp?: string | number;
  clientIp?: string;
  ip?: string;
  format?: string;
  domain?: string;
  geoInfo?: {
    country?: string;
    city?: string;
    isp?: string;
    asn?: string;
  };
  details?: {
    duration?: number;
    totalNodes?: number;
    sourceCount?: number;
    successCount?: number;
    rejectReason?: string;
    httpStatus?: number;
  };

  [key: string]: unknown;
}

const { t, locale } = useI18n();
const { showToast } = useToastStore();
const queryClient = resolveComponentQueryClient();

const {
  data: logsData,
  isPending,
  isFetching,
  refetch,
} = useAccessLogsQuery(
  {},
  {
    staleTime: 0,
    retry: false,
    queryClient,
  },
);

const searchQuery = ref('');
const statusFilter = ref('all');
const reasonFilter = ref('');
const expandedId = ref<string | null>(null);
const clearing = ref(false);
const currentPage = ref(1);
const pageSize = 50;

const loading = computed(() => isPending.value || isFetching.value);
const logs = computed(() => (logsData.value || []) as AccessLogRecord[]);

const normalizedStatus = (item: AccessLogRecord): string => String(item.status || 'success').toLowerCase();
const resolveReason = (item: AccessLogRecord): string =>
  String(item.rejectReason || item.details?.rejectReason || '').trim();

const statusCounts = computed(() => {
  let allowed = 0;
  let blocked = 0;
  let error = 0;
  for (const item of logs.value) {
    const st = normalizedStatus(item);
    if (st === 'blocked') {
      blocked++;
    } else if (st === 'error') {
      error++;
    } else {
      allowed++;
    }
  }
  return {
    total: logs.value.length,
    allowed,
    blocked,
    error,
  };
});

const topRejectReasons = computed(() => {
  const counts = new Map<string, number>();
  for (const item of logs.value) {
    if (normalizedStatus(item) !== 'blocked') continue;
    const reason = resolveReason(item) || 'blocked';
    counts.set(reason, (counts.get(reason) || 0) + 1);
  }
  return Array.from(counts.entries())
    .sort((a, b) => b[1] - a[1])
    .slice(0, 6)
    .map(([reason, count]) => ({
      reason,
      label: formatRejectReason(reason, t),
      count,
    }));
});

const filteredLogs = computed(() => {
  const q = searchQuery.value.trim().toLowerCase();
  return logs.value.filter((item) => {
    const st = normalizedStatus(item);
    if (statusFilter.value !== 'all' && st !== statusFilter.value) {
      return false;
    }
    const reason = resolveReason(item);
    if (reasonFilter.value && (st !== 'blocked' || (reason || 'blocked') !== reasonFilter.value)) {
      return false;
    }
    if (!q) return true;
    const text = [
      item.profileName,
      item.profileId,
      item.shareRemark,
      item.shareId,
      item.clientIp,
      item.ip,
      item.userAgent,
      item.format,
      item.domain,
      reason,
      reason ? formatRejectReason(reason, t) : '',
    ]
      .filter(Boolean)
      .join(' ')
      .toLowerCase();
    return text.includes(q);
  });
});

const totalPages = computed(() => Math.max(1, Math.ceil(filteredLogs.value.length / pageSize)));
const paginatedLogs = computed(() => {
  const start = (currentPage.value - 1) * pageSize;
  return filteredLogs.value.slice(start, start + pageSize);
});

watch([searchQuery, statusFilter, reasonFilter, () => logs.value.length], () => {
  currentPage.value = 1;
});

watch(statusFilter, (next) => {
  if (next !== 'all' && next !== 'blocked' && reasonFilter.value) {
    reasonFilter.value = '';
  }
});

function toggleReasonFilter(reason: string): void {
  if (reasonFilter.value === reason) {
    reasonFilter.value = '';
    return;
  }
  reasonFilter.value = reason;
  statusFilter.value = 'blocked';
}

function selectSummaryStatus(next: string): void {
  statusFilter.value = next;
  if (next !== 'blocked' && next !== 'all') {
    reasonFilter.value = '';
  }
}

function statusBadgeClass(status?: string): string {
  const st = String(status || 'success').toLowerCase();
  if (st === 'error') {
    return 'bg-status-danger-bg text-status-danger border-status-danger-border';
  }
  if (st === 'blocked' || st === 'partial') {
    return 'bg-status-warning-bg text-status-warning border-status-warning-border';
  }
  return 'bg-status-success-bg text-status-success border-status-success-border';
}

function statusBadgeLabel(status?: string): string {
  const st = String(status || 'success').toLowerCase();
  if (st === 'blocked') return t('logsCenter.access.statusBlocked');
  if (st === 'partial') return t('logsCenter.access.statusPartial');
  if (st === 'error') return t('logsCenter.access.statusError');
  return t('logsCenter.access.statusSuccess');
}

function formatTime(ts?: string | number): string {
  if (!ts) return '-';
  return new Date(ts).toLocaleString(locale.value, { hour12: false });
}

async function handleClear(): Promise<void> {
  if (clearing.value) return;
  const confirmed = await confirmAction({
    title: t('logsCenter.access.clearConfirmTitle'),
    message: t('logsCenter.access.clearConfirmBody'),
    variant: 'danger',
  });
  if (!confirmed) return;

  clearing.value = true;
  try {
    await clearAccessLogsWithQuery(queryClient, {});
    reasonFilter.value = '';
    showToast(t('logsCenter.access.cleared'), 'success');
    await refetch();
  } catch (err) {
    showToast(t('logsCenter.access.loadFailed', { message: extractErrorMessage(err, 'error') }), 'error');
  } finally {
    clearing.value = false;
  }
}
</script>

<template>
  <div class="space-y-4">
    <div class="rounded-md border border-line bg-surface card-shadow p-3 sm:p-3.5 space-y-2.5">
      <div class="flex flex-col sm:flex-row sm:items-center gap-2">
        <div class="relative w-full sm:flex-1 sm:min-w-0">
          <Search class="h-3.5 w-3.5 text-fg-subtle absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
          <Input
            v-model="searchQuery"
            :placeholder="t('logsCenter.access.searchPlaceholder')"
            class="h-8 pl-8 pr-7 text-xs"
          />
          <button
            v-if="searchQuery"
            :aria-label="t('logsCenter.system.clearSearch')"
            :title="t('logsCenter.system.clearSearch')"
            class="absolute right-1.5 top-1/2 -translate-y-1/2 inline-flex h-5 w-5 items-center justify-center rounded text-fg-muted hover:text-fg hover:bg-hover transition-colors cursor-pointer"
            type="button"
            @click="searchQuery = ''"
          >
            <X class="h-3 w-3" />
          </button>
        </div>

        <div class="flex items-center gap-2 shrink-0">
          <div class="flex-1 min-w-0 sm:w-36 sm:flex-none">
            <Select v-model="statusFilter">
              <SelectTrigger size="sm">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="all">{{ t('logsCenter.access.allStatus') }}</SelectItem>
                <SelectItem value="success">{{ t('logsCenter.access.statusSuccess') }}</SelectItem>
                <SelectItem value="partial">{{ t('logsCenter.access.statusPartial') }}</SelectItem>
                <SelectItem value="blocked">{{ t('logsCenter.access.statusBlocked') }}</SelectItem>
                <SelectItem value="error">{{ t('logsCenter.access.statusError') }}</SelectItem>
              </SelectContent>
            </Select>
          </div>

          <Button
            :aria-label="t('logsCenter.access.refresh')"
            :disabled="loading"
            :title="t('logsCenter.access.refresh')"
            class="h-8 w-8 px-0 sm:w-auto sm:px-2.5"
            size="sm"
            type="button"
            variant="secondary"
            @click="refetch()"
          >
            <RefreshCw :class="{ 'animate-spin': loading }" class="h-3.5 w-3.5 shrink-0" />
            <span class="hidden sm:inline">{{ t('logsCenter.access.refresh') }}</span>
          </Button>
          <Button
            :aria-label="t('logsCenter.access.clearAll')"
            :disabled="clearing || logs.length === 0"
            :title="t('logsCenter.access.clearAll')"
            class="h-8 w-8 px-0 sm:w-auto sm:px-2.5"
            size="sm"
            type="button"
            variant="danger"
            @click="handleClear"
          >
            <Trash2 class="h-3.5 w-3.5 shrink-0" />
            <span class="hidden sm:inline">{{ t('logsCenter.access.clearAll') }}</span>
          </Button>
        </div>
      </div>

      <div v-if="logs.length > 0" class="flex flex-wrap items-center gap-2 pt-1 text-xs">
        <button
          :class="
            statusFilter === 'all' && !reasonFilter
              ? 'border-line-strong bg-active text-fg'
              : 'border-line bg-canvas/70 dark:bg-inset text-fg-muted hover:text-fg'
          "
          class="inline-flex items-center gap-1.5 rounded-md border px-2.5 py-1 leading-snug transition-colors cursor-pointer"
          data-testid="access-summary-total"
          type="button"
          @click="selectSummaryStatus('all')"
        >
          <span>{{ t('logsCenter.access.summaryTotal') }}</span>
          <span class="font-mono font-semibold tabular-nums">{{ statusCounts.total }}</span>
        </button>
        <button
          :class="
            statusFilter === 'success'
              ? 'border-status-success-border bg-status-success-bg text-status-success'
              : 'border-line bg-canvas/70 dark:bg-inset text-fg-muted hover:text-fg'
          "
          class="inline-flex items-center gap-1.5 rounded-md border px-2.5 py-1 leading-snug transition-colors cursor-pointer"
          data-testid="access-summary-allowed"
          type="button"
          @click="selectSummaryStatus('success')"
        >
          <span>{{ t('logsCenter.access.summaryAllowed') }}</span>
          <span class="font-mono font-semibold tabular-nums">{{ statusCounts.allowed }}</span>
        </button>
        <button
          :class="
            statusFilter === 'blocked' || statusCounts.blocked > 0
              ? statusFilter === 'blocked'
                ? 'border-status-warning-border bg-status-warning-bg text-status-warning ring-1 ring-status-warning-border'
                : 'border-status-warning-border bg-status-warning-bg/60 text-status-warning hover:bg-status-warning-bg'
              : 'border-line bg-canvas/70 dark:bg-inset text-fg-muted hover:text-fg'
          "
          class="inline-flex items-center gap-1.5 rounded-md border px-2.5 py-1 leading-snug transition-colors cursor-pointer"
          data-testid="access-summary-blocked"
          type="button"
          @click="selectSummaryStatus('blocked')"
        >
          <ShieldAlert class="h-3.5 w-3.5 shrink-0" />
          <span>{{ t('logsCenter.access.summaryBlocked') }}</span>
          <span class="font-mono font-semibold tabular-nums">{{ statusCounts.blocked }}</span>
        </button>
        <button
          v-if="statusCounts.error > 0 || statusFilter === 'error'"
          :class="
            statusFilter === 'error'
              ? 'border-status-danger-border bg-status-danger-bg text-status-danger'
              : 'border-line bg-canvas/70 dark:bg-inset text-fg-muted hover:text-fg'
          "
          class="inline-flex items-center gap-1.5 rounded-md border px-2.5 py-1 leading-snug transition-colors cursor-pointer"
          data-testid="access-summary-error"
          type="button"
          @click="selectSummaryStatus('error')"
        >
          <span>{{ t('logsCenter.access.summaryError') }}</span>
          <span class="font-mono font-semibold tabular-nums">{{ statusCounts.error }}</span>
        </button>
      </div>

      <div
        v-if="topRejectReasons.length > 0"
        class="flex flex-wrap items-center gap-1.5 pt-0.5 text-xs"
        data-testid="access-reject-reasons-bar"
      >
        <span class="text-fg-subtle shrink-0">{{ t('logsCenter.access.topRejectReasons') }}:</span>
        <button
          v-for="item in topRejectReasons"
          :key="item.reason"
          :class="
            reasonFilter === item.reason
              ? 'border-status-warning-border bg-status-warning-bg text-status-warning font-medium'
              : 'border-line bg-canvas/70 dark:bg-inset text-fg-muted hover:border-line-strong hover:text-fg'
          "
          class="inline-flex items-center gap-1.5 rounded-md border px-2.5 py-1 leading-snug transition-colors cursor-pointer"
          type="button"
          @click="toggleReasonFilter(item.reason)"
        >
          <span>{{ item.label }}</span>
          <span class="font-mono tabular-nums opacity-80">{{ item.count }}</span>
        </button>
        <button
          v-if="reasonFilter"
          class="text-fg-subtle hover:text-fg underline cursor-pointer ml-1"
          type="button"
          @click="reasonFilter = ''"
        >
          {{ t('logsCenter.access.clearReasonFilter') }}
        </button>
      </div>

      <div class="flex flex-wrap items-center justify-between gap-2">
        <p class="text-[11px] text-fg-subtle">{{ t('logsCenter.access.enableHint') }}</p>
        <router-link
          :to="{ path: buildPanelPath('/dashboard'), query: { tab: 'analytics' } }"
          class="inline-flex h-7 items-center gap-1.5 rounded-md border border-line bg-surface px-2.5 text-xs font-medium text-fg hover:bg-hover hover:border-line-strong transition-colors shrink-0"
          data-testid="open-analytics-from-logs-btn"
        >
          <BarChart3 class="h-3.5 w-3.5 text-sky-500" />
          <span>{{ t('analytics.openDashboard') }}</span>
        </router-link>
      </div>
    </div>

    <div class="rounded-md border border-line bg-surface card-shadow overflow-hidden">
      <div v-if="loading && logs.length === 0" class="p-10 text-center text-xs text-fg-muted">
        <Loader2 class="h-5 w-5 animate-spin mx-auto mb-2" />
        <p>{{ t('logsCenter.access.loading') }}</p>
      </div>
      <div v-else-if="filteredLogs.length === 0" class="p-10 text-center text-xs text-fg-subtle">
        {{ t('logsCenter.access.empty') }}
      </div>
      <div v-else class="divide-y divide-line-subtle max-h-[65vh] overflow-y-auto overflow-x-hidden">
        <div
          v-for="(item, idx) in paginatedLogs"
          :key="item.id || idx"
          class="px-4 py-3.5 hover:bg-hover/60 transition-colors cursor-pointer min-w-0"
          @click="expandedId = expandedId === (item.id || String(idx)) ? null : item.id || String(idx)"
        >
          <div class="flex items-center justify-between gap-2 min-w-0">
            <div class="flex items-center gap-2 min-w-0 flex-1">
              <span
                :class="statusBadgeClass(item.status)"
                class="inline-flex items-center rounded-md border px-2 py-0.5 text-xs font-medium leading-snug shrink-0"
              >
                {{ statusBadgeLabel(item.status) }}
              </span>
              <span
                v-if="normalizedStatus(item) === 'blocked' && resolveReason(item)"
                class="inline-flex items-center rounded-md border border-status-warning-border bg-status-warning-bg/70 text-status-warning px-2 py-0.5 text-xs font-medium leading-snug shrink-0 truncate max-w-48"
                data-testid="access-log-reject-reason"
              >
                {{ formatRejectReason(resolveReason(item), t) }}
              </span>
              <span class="text-sm font-semibold text-fg truncate min-w-0">
                {{ item.profileName || item.profileId || t('logsCenter.access.unknownProfile') }}
              </span>
            </div>
            <div class="flex items-center gap-1.5 text-xs text-fg-subtle font-mono tabular-nums shrink-0">
              <span>{{ formatTime(item.timestamp) }}</span>
              <ChevronDown
                :class="{ 'rotate-180': expandedId === (item.id || String(idx)) }"
                class="h-3.5 w-3.5 transition-transform"
              />
            </div>
          </div>

          <div class="mt-2 flex flex-wrap items-center gap-1.5 min-w-0 text-[11px]">
            <span
              v-if="item.format"
              class="inline-flex items-center rounded-md border border-line bg-canvas/70 dark:bg-inset px-2 py-0.5 leading-snug font-mono text-fg-muted shrink-0"
            >
              {{ item.format }}
            </span>
            <span
              :class="getClientInfo(item.userAgent || '').className"
              class="inline-flex items-center rounded-md px-2 py-0.5 leading-snug font-medium shrink-0"
            >
              {{ getClientInfo(item.userAgent || '').name }}
            </span>
            <span
              class="inline-flex items-center rounded-md border border-line-subtle bg-canvas/70 dark:bg-inset px-2 py-0.5 leading-snug font-mono text-fg-subtle max-w-full min-w-0 break-all"
            >
              {{ item.clientIp || item.ip || '-' }}
            </span>
            <span
              v-if="item.geoInfo?.city || item.geoInfo?.country"
              class="inline-flex items-center rounded-md border border-line-subtle bg-canvas/70 dark:bg-inset px-2 py-0.5 leading-snug text-fg-muted max-w-full min-w-0 break-all"
            >
              {{ item.geoInfo.city || item.geoInfo.country }}
            </span>
            <span v-if="item.details?.totalNodes !== undefined" class="text-xs text-fg-subtle shrink-0 ml-0.5">
              {{ t('logsCenter.access.nodesCount', { count: item.details.totalNodes }) }}
            </span>
          </div>

          <div
            v-if="expandedId === (item.id || String(idx))"
            class="mt-2 rounded-md border border-line bg-inset p-2.5 font-mono text-[11px] text-fg-muted min-w-0"
            @click.stop
          >
            <pre class="overflow-x-auto whitespace-pre-wrap break-all">{{ JSON.stringify(item, null, 2) }}</pre>
          </div>
        </div>
      </div>

      <div
        v-if="filteredLogs.length > pageSize"
        class="px-3 sm:px-4 py-2.5 border-t border-line flex flex-wrap items-center justify-between gap-2 text-xs"
      >
        <span class="font-mono text-fg-muted">
          {{
            t('logsCenter.access.pageSummary', { current: currentPage, total: totalPages, count: filteredLogs.length })
          }}
        </span>
        <div class="flex items-center gap-2">
          <Button
            :disabled="currentPage <= 1"
            size="sm"
            type="button"
            variant="secondary"
            @click="currentPage = Math.max(1, currentPage - 1)"
          >
            {{ t('common.previousPage') }}
          </Button>
          <Button
            :disabled="currentPage >= totalPages"
            size="sm"
            type="button"
            variant="secondary"
            @click="currentPage = Math.min(totalPages, currentPage + 1)"
          >
            {{ t('common.nextPage') }}
          </Button>
        </div>
      </div>
    </div>
  </div>
</template>

<script lang="ts" setup>
import { computed, ref } from 'vue';
import { ChevronDown, Loader2, RefreshCw, Search, Trash2, X } from '@lucide/vue';
import { confirmAction } from '@/composables/useConfirm.js';
import { useI18n } from '@/i18n/index.js';
import { getClientInfo } from '@/lib/utils.js';
import { resolveComponentQueryClient } from '@/lib/query-client.js';
import { clearAccessLogsWithQuery, useAccessLogsQuery } from '@/queries/useAccessLogsQuery.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { extractErrorMessage } from '@/utils/error-handler.js';
import { Button } from '@/components/ui/button/index.js';
import { Input } from '@/components/ui/input/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';

interface AccessLogRecord {
  id?: string;
  profileId?: string;
  profileName?: string;
  status?: string;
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
const expandedId = ref<string | null>(null);
const clearing = ref(false);

const loading = computed(() => isPending.value || isFetching.value);
const logs = computed(() => (logsData.value || []) as AccessLogRecord[]);

const filteredLogs = computed(() => {
  const q = searchQuery.value.trim().toLowerCase();
  return logs.value.filter((item) => {
    if (statusFilter.value !== 'all' && String(item.status || '').toLowerCase() !== statusFilter.value) {
      return false;
    }
    if (!q) return true;
    const text = [item.profileName, item.profileId, item.clientIp, item.ip, item.userAgent, item.format, item.domain]
      .filter(Boolean)
      .join(' ')
      .toLowerCase();
    return text.includes(q);
  });
});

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

      <p class="text-[11px] text-fg-subtle">{{ t('logsCenter.access.enableHint') }}</p>
    </div>

    <div class="rounded-md border border-line bg-surface card-shadow overflow-hidden">
      <div v-if="loading && logs.length === 0" class="p-10 text-center text-xs text-fg-muted">
        <Loader2 class="h-5 w-5 animate-spin mx-auto mb-2" />
        <p>{{ t('logsCenter.access.loading') }}</p>
      </div>
      <div v-else-if="filteredLogs.length === 0" class="p-10 text-center text-xs text-fg-subtle">
        {{ t('logsCenter.access.empty') }}
      </div>
      <div v-else class="divide-y divide-line-subtle max-h-[65vh] overflow-y-auto overflow-x-hidden overscroll-contain">
        <div
          v-for="(item, idx) in filteredLogs"
          :key="item.id || idx"
          class="px-3 sm:px-4 py-2.5 hover:bg-hover/60 transition-colors cursor-pointer min-w-0"
          @click="expandedId = expandedId === (item.id || String(idx)) ? null : item.id || String(idx)"
        >
          <div class="flex items-center justify-between gap-2 min-w-0 text-xs">
            <div class="flex items-center gap-2 min-w-0 flex-1">
              <span
                :class="
                  item.status === 'error'
                    ? 'bg-status-danger-bg text-status-danger border-status-danger-border'
                    : 'bg-status-success-bg text-status-success border-status-success-border'
                "
                class="rounded border px-1.5 py-0.5 leading-none text-[10px] font-semibold uppercase shrink-0"
              >
                {{ item.status || 'success' }}
              </span>
              <span class="font-medium text-fg truncate min-w-0">{{ item.profileName || item.profileId || '-' }}</span>
            </div>
            <div class="flex items-center gap-1.5 text-[11px] text-fg-subtle font-mono tabular-nums shrink-0">
              <span>{{ formatTime(item.timestamp) }}</span>
              <ChevronDown
                :class="{ 'rotate-180': expandedId === (item.id || String(idx)) }"
                class="h-3.5 w-3.5 transition-transform"
              />
            </div>
          </div>

          <div class="mt-1.5 flex flex-wrap items-center gap-1.5 min-w-0 text-[11px]">
            <span
              v-if="item.format"
              class="rounded border border-line bg-inset px-1.5 py-0.5 leading-none font-mono text-fg-muted shrink-0"
            >
              {{ item.format }}
            </span>
            <span
              :class="getClientInfo(item.userAgent || '').className"
              class="rounded px-1.5 py-0.5 leading-none font-medium shrink-0"
            >
              {{ getClientInfo(item.userAgent || '').name }}
            </span>
            <span
              class="rounded border border-line-subtle bg-inset/70 px-1.5 py-0.5 leading-none font-mono text-fg-subtle max-w-full min-w-0 break-all"
            >
              {{ item.clientIp || item.ip || '-' }}
            </span>
            <span
              v-if="item.geoInfo?.city || item.geoInfo?.country"
              class="rounded border border-line-subtle bg-inset/70 px-1.5 py-0.5 leading-none text-fg-muted max-w-full min-w-0 break-all"
            >
              {{ item.geoInfo.city || item.geoInfo.country }}
            </span>
            <span v-if="item.details?.totalNodes !== undefined" class="text-fg-subtle shrink-0">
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
    </div>
  </div>
</template>

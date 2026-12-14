<script lang="ts" setup>
import { computed, nextTick, ref, watch } from 'vue';
import type { ProfileConfig } from '@/core/types.js';
import { getActivePinia } from 'pinia';
import { BarChart3, ChevronDown, ClipboardList, Loader2 } from '@lucide/vue';
import { buildPanelPath } from '@/utils/panel-path.js';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import type { ToastType } from '@/stores/useToastStore.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { useDataStore } from '@/stores/useDataStore.js';
import { getClientInfo } from '@/lib/utils';
import { resolveComponentQueryClient } from '@/lib/query-client.js';
import { clearAccessLogsWithQuery, useAccessLogsQuery } from '@/queries/useAccessLogsQuery.js';
import { useI18n } from '@/i18n/index.js';
import { confirmAction } from '@/composables/useConfirm.js';
import { formatRejectReason } from '@/utils/access-log-format.js';
import { scrollToPaginationStart } from '@/utils/scroll.js';

interface AccessLogItem {
  id: string;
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
  durationMs?: number;
  nodeCount?: number;
  geoInfo?: {
    country?: string;
    city?: string;
    isp?: string;
    asn?: string | number;
  };
  details?: {
    duration?: number;
    totalNodes?: number;
    sourceCount?: number;
    successCount?: number;
    rejectReason?: string;
    httpStatus?: number;
  };
}

const props = withDefaults(
  defineProps<{
    show?: boolean;
    filterProfileId?: string;
    filterProfileName?: string;
    filterShareId?: string;
    filterShareRemark?: string;
  }>(),
  {
    show: false,
    filterProfileId: '',
    filterProfileName: '',
    filterShareId: '',
    filterShareRemark: '',
  },
);

const emit = defineEmits<{
  'update:show': [value: boolean];
}>();

const activePinia = getActivePinia();
const toastStore = activePinia ? useToastStore() : null;
const showToast = (msg: string, type: ToastType = 'info') => toastStore?.showToast?.(msg, type);
const dataStore = activePinia ? useDataStore() : null;
const { t, locale } = useI18n();
const isClearing = ref(false);
const expandedLogId = ref<string | null>(null);
const selectedShareFilter = ref('');
const selectedStatusFilter = ref('');

const currentPage = ref(1);
const pageSize = 20;

const queryClient = resolveComponentQueryClient();
const {
  data: logsQueryData,
  isPending: isLogsPending,
  isFetching: isLogsFetching,
  isError: isLogsError,
  refetch: refetchLogs,
} = useAccessLogsQuery(
  {},
  {
    enabled: computed(() => props.show),
    staleTime: 0,
    retry: false,
    queryClient,
  },
);

const logs = computed<AccessLogItem[]>(() => (logsQueryData.value || []) as AccessLogItem[]);
const isLoading = computed(() => isLogsPending.value || isLogsFetching.value);

watch(
  () => isLogsError.value && props.show && !isLogsFetching.value,
  (hasError) => {
    if (hasError) {
      showToast(t('logs.fetchFailed'), 'error');
    }
  },
);

const shareFilterOptions = computed(() => {
  const map = new Map<string, string>();
  for (const log of logs.value) {
    const sid = (log.shareId || '').trim();
    if (!sid) continue;
    const remark = (log.shareRemark || '').trim();
    if (!map.has(sid) || (!map.get(sid) && remark)) {
      map.set(sid, remark || sid);
    }
  }
  return Array.from(map.entries()).map(([id, label]) => ({ id, label }));
});

const filteredLogs = computed(() => {
  let result = logs.value;
  if (props.filterProfileId) {
    result = result.filter((log) =>
      log.profileId
        ? log.profileId === props.filterProfileId
        : props.filterProfileName && log.profileName === props.filterProfileName,
    );
  } else if (props.filterProfileName) {
    result = result.filter((log) => log.profileName === props.filterProfileName);
  }

  const shareKey = selectedShareFilter.value;
  if (shareKey === '__main__') {
    result = result.filter((log) => !log.shareId);
  } else if (shareKey === '__all_shares__') {
    result = result.filter((log) => Boolean(log.shareId));
  } else if (shareKey) {
    result = result.filter((log) => log.shareId === shareKey);
  }

  if (props.filterShareRemark) {
    const kw = props.filterShareRemark.toLowerCase();
    result = result.filter((log) => (log.shareRemark || '').toLowerCase().includes(kw));
  }
  if (selectedStatusFilter.value === 'allowed') {
    result = result.filter((log) => (log.status || 'success').toLowerCase() !== 'blocked');
  } else if (selectedStatusFilter.value === 'blocked') {
    result = result.filter((log) => (log.status || '').toLowerCase() === 'blocked');
  }
  return result;
});

const hasBlockedLogs = computed(() => logs.value.some((log) => (log.status || '').toLowerCase() === 'blocked'));

const totalPages = computed(() => Math.max(1, Math.ceil(filteredLogs.value.length / pageSize)));
const paginatedLogs = computed(() => {
  const start = (currentPage.value - 1) * pageSize;
  const end = start + pageSize;
  return filteredLogs.value.slice(start, end);
});

const fetchLogs = async () => {
  if (isLogsFetching.value) return;
  currentPage.value = 1;
  await refetchLogs();
};

const targetProfileDownloadCount = computed(() => {
  const list = (dataStore?.profiles || []) as ProfileConfig[];
  if (props.filterProfileId) {
    const p = list.find((item) => item?.id === props.filterProfileId);
    return Number(p?.downloadCount) || 0;
  }
  if (props.filterProfileName) {
    return list
      .filter((item) => item?.name === props.filterProfileName)
      .reduce((sum, item) => sum + (Number(item?.downloadCount) || 0), 0);
  }
  return list.reduce((sum, item) => sum + (Number(item?.downloadCount) || 0), 0);
});

const canClearLogs = computed(
  () =>
    !isLoading.value && !isClearing.value && (filteredLogs.value.length > 0 || targetProfileDownloadCount.value > 0),
);

const clearLogs = async () => {
  if (!canClearLogs.value) return;
  const targetProfileId = props.filterProfileId || '';
  const targetProfileName = props.filterProfileName || '';
  const confirmed = await confirmAction({
    message:
      targetProfileName || targetProfileId
        ? t('logs.clearProfileConfirm', { name: targetProfileName || targetProfileId })
        : t('logs.clearConfirm'),
    variant: 'danger',
  });
  if (!confirmed) return;

  isClearing.value = true;
  try {
    await clearAccessLogsWithQuery(queryClient, {
      profileId: targetProfileId,
      profileName: targetProfileName,
    });
    const storeProfiles = (dataStore?.profiles || []) as ProfileConfig[];
    if (targetProfileId) {
      const target = storeProfiles.find((p) => p?.id === targetProfileId);
      if (target) target.downloadCount = 0;
    } else if (targetProfileName) {
      storeProfiles.forEach((p) => {
        if (p?.name === targetProfileName) p.downloadCount = 0;
      });
    } else {
      storeProfiles.forEach((p) => {
        if (p) p.downloadCount = 0;
      });
    }
    currentPage.value = 1;
    showToast(t('logs.clearSuccess'), 'success');
  } catch {
    showToast(t('logs.clearFailed'), 'error');
  } finally {
    isClearing.value = false;
  }
};

const formatTime = (ts?: string | number) => {
  if (!ts) return '-';
  return new Date(ts).toLocaleString(locale.value, { hour12: false });
};

const toggleExpand = (id: string) => {
  expandedLogId.value = expandedLogId.value === id ? null : id;
};

const logListScrollRef = ref<HTMLDivElement | null>(null);

const scrollLogListToStart = () => {
  nextTick(() => {
    scrollToPaginationStart(logListScrollRef.value);
  });
};

const nextPage = () => {
  if (currentPage.value < totalPages.value) {
    currentPage.value++;
    scrollLogListToStart();
  }
};

const prevPage = () => {
  if (currentPage.value > 1) {
    currentPage.value--;
    scrollLogListToStart();
  }
};

watch(
  () => props.show,
  (newVal) => {
    if (newVal) {
      currentPage.value = 1;
      selectedShareFilter.value = props.filterShareId || '';
      selectedStatusFilter.value = '';
    }
  },
);
</script>

<template>
  <Dialog :open="show" @update:open="emit('update:show', $event)">
    <DialogContent :aria-describedby="undefined" class="log-modal" size="4xl">
      <DialogHeader>
        <div class="flex justify-between items-center w-full gap-2">
          <div class="flex items-center gap-2 min-w-0">
            <DialogTitle class="shrink-0">{{ t('logs.title') }}</DialogTitle>
            <span
              v-if="filterProfileName"
              :title="filterProfileName"
              class="text-xs px-2 py-0.5 rounded-md border border-line bg-transparent text-fg-muted truncate"
            >
              {{ filterProfileName }}
            </span>
          </div>
          <div class="flex gap-2 shrink-0 items-center">
            <router-link
              :to="
                filterProfileId
                  ? { path: buildPanelPath('/dashboard'), query: { tab: 'analytics', profileId: filterProfileId } }
                  : { path: buildPanelPath('/dashboard'), query: { tab: 'analytics' } }
              "
              class="whitespace-nowrap inline-flex items-center gap-1 text-xs px-2.5 py-1 rounded-md border border-line bg-transparent hover:bg-hover transition-colors text-fg-muted hover:text-fg"
              data-testid="open-analytics-from-modal-btn"
              @click="emit('update:show', false)"
            >
              <BarChart3 class="h-3.5 w-3.5 text-sky-500" />
              <span class="hidden sm:inline">{{ t('analytics.openDashboard') }}</span>
            </router-link>
            <select
              v-if="hasBlockedLogs"
              v-model="selectedStatusFilter"
              :aria-label="t('logs.statusFilterAria')"
              class="h-7 px-2 rounded-md border border-line bg-inset text-xs text-fg focus:border-line-strong focus:outline-none"
              data-testid="logs-status-filter"
            >
              <option value="">{{ t('logs.statusFilterAll') }}</option>
              <option value="allowed">{{ t('logs.statusFilterAllowed') }}</option>
              <option value="blocked">{{ t('logs.statusFilterBlocked') }}</option>
            </select>
            <select
              v-if="shareFilterOptions.length > 0"
              v-model="selectedShareFilter"
              :aria-label="t('logs.shareFilterAria')"
              class="h-7 px-2 rounded-md border border-line bg-inset text-xs text-fg focus:border-line-strong focus:outline-none"
              data-testid="logs-share-filter"
            >
              <option value="">{{ t('logs.shareFilterAll') }}</option>
              <option value="__main__">{{ t('logs.shareFilterMainOnly') }}</option>
              <option value="__all_shares__">{{ t('logs.shareFilterSharesOnly') }}</option>
              <option v-for="opt in shareFilterOptions" :key="opt.id" :value="opt.id">
                {{ opt.label }}
              </option>
            </select>
            <button
              :disabled="isLoading || isClearing"
              class="whitespace-nowrap text-xs px-2.5 py-1 rounded-md border border-line bg-transparent hover:bg-hover transition-colors text-fg-muted hover:text-fg disabled:opacity-40 disabled:cursor-not-allowed disabled:hover:bg-transparent"
              type="button"
              @click="fetchLogs"
            >
              {{ t('common.refresh') }}
            </button>
            <button
              :disabled="!canClearLogs"
              class="whitespace-nowrap text-xs px-2.5 py-1 rounded-md border border-status-danger-border bg-transparent hover:bg-status-danger-bg transition-colors text-status-danger disabled:opacity-40 disabled:cursor-not-allowed disabled:hover:bg-transparent"
              type="button"
              @click="clearLogs"
            >
              {{ t('common.clear') }}
            </button>
          </div>
        </div>
      </DialogHeader>

      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
        <div class="flex flex-col h-[60vh]">
          <div ref="logListScrollRef" class="flex-1 overflow-y-auto pr-2 min-h-0">
            <div v-if="isLoading" class="py-12 text-center text-fg-subtle">
              <Loader2 class="animate-spin h-6 w-6 mx-auto mb-2 text-fg-muted" />
              {{ t('common.loading') }}
            </div>
            <div v-else-if="filteredLogs.length === 0" class="py-16 text-center">
              <ClipboardList class="mx-auto h-10 w-10 text-fg-subtle" />
              <p class="mt-2 text-xs text-fg-subtle">
                {{ filterProfileName ? t('logs.emptyForProfile') : t('logs.empty') }}
              </p>
            </div>
            <ul v-else class="grid grid-cols-1 md:grid-cols-2 gap-3">
              <li
                v-for="log in paginatedLogs"
                :key="log.id || log.timestamp"
                class="bg-transparent rounded-md p-3 text-xs border border-line relative overflow-hidden group hover:border-line-strong transition-colors cursor-pointer"
                @click="toggleExpand(log.id)"
              >
                <div>
                  <div class="flex justify-between items-start mb-1.5 gap-2">
                    <div class="flex items-center gap-2 min-w-0">
                      <span
                        :class="{
                          'bg-emerald-400': log.status === 'success',
                          'bg-amber-400': log.status === 'partial',
                          'bg-orange-400': log.status === 'blocked',
                          'bg-red-400': log.status === 'error',
                        }"
                        class="h-1.5 w-1.5 shrink-0 rounded-full"
                      ></span>
                      <span class="font-semibold text-fg truncate text-xs">
                        {{ log.profileName || t('logsCenter.access.unknownProfile') }}
                      </span>
                      <span
                        v-if="log.status === 'blocked'"
                        class="inline-flex items-center shrink-0 px-2 py-0.5 rounded-md border border-status-warning-border bg-status-warning-bg text-status-warning text-[11px] font-medium leading-snug truncate max-w-40"
                        data-testid="log-modal-reject-badge"
                      >
                        {{ formatRejectReason(log.rejectReason || log.details?.rejectReason, t) }}
                      </span>
                      <span
                        v-if="log.shareId || log.shareRemark"
                        class="inline-flex items-center shrink-0 px-2 py-0.5 rounded-md border border-sky-500/30 bg-sky-500/10 text-sky-600 dark:text-sky-400 text-[11px] font-medium leading-snug truncate max-w-32"
                        data-testid="log-share-badge"
                      >
                        {{ log.shareRemark || log.shareId }}
                      </span>
                    </div>
                    <span
                      class="shrink-0 px-1.5 py-0.5 rounded-md border border-line bg-transparent font-mono text-xs font-medium text-fg-muted whitespace-nowrap"
                    >
                      {{ getClientInfo(log.userAgent || '').name }}
                    </span>
                  </div>

                  <div class="flex flex-col gap-1 text-xs text-fg-muted">
                    <div class="flex justify-between items-center">
                      <div class="flex items-center gap-1.5">
                        <span
                          class="text-xs px-1 py-px rounded-sm border border-line text-fg-subtle min-w-6 text-center"
                          >{{ t('logs.time') }}</span
                        >
                        <span class="font-mono text-xs text-fg-muted">{{ formatTime(log.timestamp) }}</span>
                      </div>
                    </div>
                    <div class="flex items-center gap-1.5">
                      <span
                        class="text-xs px-1 py-px rounded-sm border border-line text-fg-subtle min-w-6 text-center"
                        >{{ t('logs.location') }}</span
                      >
                      <span class="truncate text-fg-muted">
                        {{ log.geoInfo?.country || 'Unknown' }}
                        <span v-if="log.geoInfo?.city" class="text-fg-subtle text-xs"> / {{ log.geoInfo.city }}</span>
                      </span>
                    </div>
                    <div class="flex items-center gap-1.5">
                      <span
                        class="font-mono text-xs px-1 py-px rounded-sm border border-line text-fg-subtle min-w-6 text-center"
                        >IP</span
                      >
                      <span class="font-mono text-xs text-fg-muted">{{ log.clientIp || log.ip || '-' }}</span>
                    </div>
                  </div>

                  <div
                    v-show="expandedLogId === log.id"
                    class="mt-3 pt-3 border-t border-line text-xs space-y-1.5 animate-fadeIn"
                  >
                    <div class="grid grid-cols-1 sm:grid-cols-2 gap-2">
                      <div class="flex">
                        <span class="font-mono text-fg-subtle w-16 shrink-0">ISP:</span>
                        <span class="font-mono text-fg-muted truncate"
                          >{{ log.geoInfo?.isp || '-' }} ({{
                            log.geoInfo?.asn
                              ? String(log.geoInfo.asn).toUpperCase().startsWith('AS')
                                ? log.geoInfo.asn
                                : 'AS' + log.geoInfo.asn
                              : '-'
                          }})</span
                        >
                      </div>
                      <div class="flex">
                        <span class="text-fg-subtle w-16 shrink-0">{{ t('logs.duration') }}:</span>
                        <span class="font-mono text-fg-muted"
                          >{{ log.details?.duration ?? log.durationMs ?? 0 }} ms</span
                        >
                      </div>
                      <div class="flex col-span-1 sm:col-span-2">
                        <span class="text-fg-subtle w-16 shrink-0">{{ t('logs.nodes') }}:</span>
                        <span class="font-mono text-fg-muted truncate">
                          {{
                            t('logs.nodeSummary', {
                              total: log.details?.totalNodes ?? log.nodeCount ?? 0,
                              sources: log.details?.sourceCount ?? 0,
                              success: log.details?.successCount ?? log.nodeCount ?? 0,
                            })
                          }}
                        </span>
                      </div>
                      <div v-if="log.status === 'blocked'" class="flex col-span-1 sm:col-span-2">
                        <span class="text-fg-subtle w-16 shrink-0">{{ t('logs.rejectReasonLabel') }}:</span>
                        <span class="font-mono text-status-warning truncate">
                          {{ formatRejectReason(log.rejectReason || log.details?.rejectReason, t) }}
                          <template v-if="log.httpStatus || log.details?.httpStatus">
                            (HTTP {{ log.httpStatus || log.details?.httpStatus }})
                          </template>
                        </span>
                      </div>
                      <div class="flex col-span-1 sm:col-span-2">
                        <span class="font-mono text-fg-subtle w-16 shrink-0">UA:</span>
                        <span :title="log.userAgent" class="font-mono text-fg-muted truncate">{{ log.userAgent }}</span>
                      </div>
                    </div>
                  </div>

                  <div v-show="expandedLogId !== log.id" class="mt-2 text-center">
                    <ChevronDown class="h-3.5 w-3.5 mx-auto text-fg-subtle" />
                  </div>
                </div>
              </li>
            </ul>
          </div>

          <div
            v-if="!isLoading && filteredLogs.length > 0"
            class="pt-4 mt-2 border-t border-line flex flex-wrap justify-between items-center gap-2 shrink-0"
          >
            <span class="font-mono text-xs text-fg-muted">
              {{
                t('logs.pageSummary', {
                  current: currentPage,
                  total: totalPages,
                  count: filteredLogs.length,
                })
              }}
            </span>
            <div class="flex gap-2">
              <button
                :disabled="currentPage === 1"
                class="whitespace-nowrap px-3 py-1 text-xs border border-line rounded-md bg-transparent text-fg-muted hover:bg-hover hover:text-fg disabled:opacity-50 disabled:cursor-not-allowed"
                @click="prevPage"
              >
                {{ t('common.previousPage') }}
              </button>
              <button
                :disabled="currentPage === totalPages"
                class="whitespace-nowrap px-3 py-1 text-xs border border-line rounded-md bg-transparent text-fg-muted hover:bg-hover hover:text-fg disabled:opacity-50 disabled:cursor-not-allowed"
                @click="nextPage"
              >
                {{ t('common.nextPage') }}
              </button>
            </div>
          </div>
        </div>
      </div>

      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)">
          {{ t('common.close') }}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>

<style scoped>
.animate-fadeIn {
  animation: fadeIn 0.2s ease-out;
}

@keyframes fadeIn {
  from {
    opacity: 0;
    transform: translateY(-5px);
  }
  to {
    opacity: 1;
    transform: translateY(0);
  }
}
</style>

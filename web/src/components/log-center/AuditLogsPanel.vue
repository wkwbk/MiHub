<script lang="ts" setup>
import { computed, onMounted, ref } from 'vue';
import { Check, ChevronDown, Copy, RefreshCw, Trash2 } from '@lucide/vue';
import { confirmAction } from '@/composables/useConfirm.js';
import TabSkeleton from '@/components/ui/TabSkeleton.vue';
import { useI18n } from '@/i18n/index.js';
import { useSwrCache } from '@/composables/useSwrCache.js';
import { type AuditLogEntry, clearAuditLogs, fetchAuditLogs } from '@/lib/system-logs-api.js';
import { QUERY_KEYS } from '@/lib/query-client.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import { extractErrorMessage } from '@/utils/error-handler.js';
import { Button } from '@/components/ui/button/index.js';
import { Badge } from '@/components/ui/badge/index.js';
import { SearchInput } from '@/components/ui/search-input/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';

const emit = defineEmits<{
  'trace-req-id': [reqId: string];
}>();

interface AuditLogsCacheSnapshot {
  entries: AuditLogEntry[];
  total: number;
}

const { t, locale } = useI18n();
const { showToast } = useToastStore();
const auditSwr = useSwrCache<AuditLogsCacheSnapshot>(QUERY_KEYS.logsAudit);

const initialAuditCache = auditSwr.read();
const entries = ref<AuditLogEntry[]>(initialAuditCache?.entries ?? []);
const total = ref(initialAuditCache?.total ?? 0);
const loading = ref(!initialAuditCache);
const hasLoaded = ref(Boolean(initialAuditCache));
const clearing = ref(false);
const categoryFilter = ref('all');
const statusFilter = ref('all');
const searchQuery = ref('');
const expandedId = ref<string | null>(null);
const copiedId = ref<string | null>(null);

const filteredEntries = computed(() => {
  const q = searchQuery.value.trim().toLowerCase();
  return entries.value.filter((item) => {
    if (categoryFilter.value !== 'all' && item.category !== categoryFilter.value) {
      return false;
    }
    if (statusFilter.value !== 'all' && item.status !== statusFilter.value) {
      return false;
    }
    if (!q) return true;
    const text = [
      item.action,
      item.category,
      item.actor,
      item.ip,
      item.reqId || '',
      item.target || '',
      item.detail ? JSON.stringify(item.detail) : '',
    ]
      .join(' ')
      .toLowerCase();
    return text.includes(q);
  });
});

function formatTime(ts?: number): string {
  if (!ts) return '-';
  return new Date(ts).toLocaleString(locale.value, { hour12: false });
}

async function loadAuditLogs(silent = false): Promise<void> {
  if (!silent) loading.value = true;
  try {
    const res = await fetchAuditLogs({ limit: 200 });
    entries.value = Array.isArray(res.entries) ? res.entries : [];
    total.value = Number(res.total || entries.value.length);
    auditSwr.write({
      entries: entries.value,
      total: total.value,
    });
  } catch (err) {
    if (!silent) {
      showToast(t('logsCenter.audit.loadFailed', { message: extractErrorMessage(err, 'error') }), 'error');
    }
  } finally {
    loading.value = false;
    hasLoaded.value = true;
  }
}

async function handleClear(): Promise<void> {
  if (clearing.value || entries.value.length === 0) return;
  const confirmed = await confirmAction({
    title: t('logsCenter.audit.clearConfirmTitle'),
    message: t('logsCenter.audit.clearConfirmBody'),
    variant: 'danger',
  });
  if (!confirmed) return;

  clearing.value = true;
  try {
    await clearAuditLogs();
    showToast(t('logsCenter.audit.cleared'), 'success');
    await loadAuditLogs();
  } catch (err) {
    showToast(t('logsCenter.audit.loadFailed', { message: extractErrorMessage(err, 'error') }), 'error');
  } finally {
    clearing.value = false;
  }
}

async function copyEntry(entry: AuditLogEntry): Promise<void> {
  const ok = await copyTextToClipboard(JSON.stringify(entry, null, 2));
  if (ok) {
    copiedId.value = entry.id;
    showToast(t('logsCenter.audit.copied'), 'success');
    setTimeout(() => {
      if (copiedId.value === entry.id) copiedId.value = null;
    }, 1500);
  }
}

onMounted(() => {
  if (!initialAuditCache) {
    void loadAuditLogs(false);
    return;
  }
  if (!auditSwr.isFresh()) {
    void loadAuditLogs(true);
  }
});
</script>

<template>
  <div class="space-y-4">
    <TabSkeleton
      v-if="!hasLoaded"
      :label="t('logsCenter.audit.loading')"
      :show-subbar="false"
      data-testid="audit-logs-loading"
      variant="logs"
    />

    <template v-else>
      <div class="bezel-card">
        <div class="bezel-card-inner p-3.5 sm:p-4">
          <div class="flex flex-col lg:flex-row lg:items-center gap-2">
            <SearchInput
              v-model="searchQuery"
              :clear-label="t('logsCenter.system.clearSearch')"
              :placeholder="t('logsCenter.audit.searchPlaceholder')"
              class="w-full lg:flex-1 lg:min-w-48"
              input-test-id="audit-logs-search-input"
              size="sm"
            />

            <div class="flex items-center gap-2">
              <div class="grid grid-cols-2 sm:flex sm:items-center gap-2 flex-1 min-w-0 lg:flex-none">
                <div class="min-w-0 sm:w-36 sm:shrink-0">
                  <Select v-model="categoryFilter">
                    <SelectTrigger data-testid="audit-logs-category-filter" size="sm">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="all">{{ t('logsCenter.audit.categoryAll') }}</SelectItem>
                      <SelectItem value="auth">{{ t('logsCenter.audit.categoryAuth') }}</SelectItem>
                      <SelectItem value="settings">{{ t('logsCenter.audit.categorySettings') }}</SelectItem>
                      <SelectItem value="backup">{{ t('logsCenter.audit.categoryBackup') }}</SelectItem>
                      <SelectItem value="profile_shares">{{ t('logsCenter.audit.categoryProfileShares') }}</SelectItem>
                      <SelectItem value="profile_members">{{
                        t('logsCenter.audit.categoryProfileMembers')
                      }}</SelectItem>
                      <SelectItem value="members">{{ t('logsCenter.audit.categoryMembers') }}</SelectItem>
                      <SelectItem value="system">{{ t('logsCenter.audit.categorySystem') }}</SelectItem>
                      <SelectItem value="agent">{{ t('logsCenter.audit.categoryAgent') }}</SelectItem>
                    </SelectContent>
                  </Select>
                </div>

                <div class="min-w-0 sm:w-32 sm:shrink-0">
                  <Select v-model="statusFilter">
                    <SelectTrigger data-testid="audit-logs-status-filter" size="sm">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="all">{{ t('logsCenter.audit.statusAll') }}</SelectItem>
                      <SelectItem value="success">{{ t('logsCenter.audit.statusSuccess') }}</SelectItem>
                      <SelectItem value="failure">{{ t('logsCenter.audit.statusFailure') }}</SelectItem>
                    </SelectContent>
                  </Select>
                </div>
              </div>

              <div class="flex items-center gap-1.5 shrink-0">
                <Button
                  :aria-label="t('logsCenter.audit.refresh')"
                  :disabled="loading"
                  :title="t('logsCenter.audit.refresh')"
                  class="w-8 px-0 sm:w-auto sm:px-2.5"
                  data-testid="audit-logs-refresh-btn"
                  size="sm"
                  type="button"
                  variant="secondary"
                  @click="loadAuditLogs"
                >
                  <RefreshCw :class="{ 'animate-spin': loading }" class="h-3.5 w-3.5 shrink-0" />
                  <span class="hidden sm:inline">{{ t('logsCenter.audit.refresh') }}</span>
                </Button>
                <Button
                  :aria-label="t('logsCenter.audit.clearAll')"
                  :disabled="clearing || entries.length === 0"
                  :title="t('logsCenter.audit.clearAll')"
                  class="w-8 px-0 sm:w-auto sm:px-2.5"
                  data-testid="audit-logs-clear-btn"
                  size="sm"
                  type="button"
                  variant="destructive"
                  @click="handleClear"
                >
                  <Trash2 class="h-3.5 w-3.5 shrink-0" />
                  <span class="hidden sm:inline">{{ t('logsCenter.audit.clearAll') }}</span>
                </Button>
              </div>
            </div>
          </div>
        </div>

        <div class="bezel-card-tray">
          <p class="text-[11px] text-fg-subtle">{{ t('logsCenter.audit.hint') }}</p>
        </div>
      </div>

      <div class="bezel-card overflow-hidden">
        <div class="bezel-card-inner overflow-hidden">
          <div v-if="loading && entries.length === 0">
            <TabSkeleton
              :label="t('logsCenter.audit.loading')"
              :list-only="true"
              data-testid="audit-logs-loading"
              variant="logs"
            />
          </div>
          <div v-else-if="filteredEntries.length === 0" class="p-10 text-center text-xs text-fg-subtle">
            {{ t('logsCenter.audit.empty') }}
          </div>
          <div v-else class="divide-y divide-line-subtle max-h-[65vh] overflow-y-auto overflow-x-hidden">
            <div
              v-for="item in filteredEntries"
              :key="item.id"
              class="px-3 sm:px-4 py-2.5 hover:bg-hover/60 transition-colors cursor-pointer min-w-0"
              data-testid="audit-log-row"
              @click="expandedId = expandedId === item.id ? null : item.id"
            >
              <div class="flex items-center justify-between gap-2 min-w-0 text-xs">
                <div class="flex flex-wrap items-center gap-1.5 min-w-0 flex-1 font-mono">
                  <Badge
                    :variant="item.status === 'failure' ? 'danger' : 'success'"
                    class="font-semibold uppercase"
                    size="2xs"
                  >
                    {{ item.status }}
                  </Badge>
                  <span
                    class="rounded-sm border border-line bg-inset px-1.5 py-0.5 leading-none text-[11px] text-fg-muted shrink-0"
                  >
                    {{ item.category }}
                  </span>
                  <button
                    v-if="item.reqId"
                    :title="t('logsCenter.audit.traceReqId', { id: item.reqId })"
                    class="h-5 leading-5 rounded-sm border border-line bg-inset px-1.5 text-[11px] text-status-info hover:border-line-strong max-w-full truncate cursor-pointer"
                    data-testid="audit-reqid-btn"
                    type="button"
                    @click.stop="emit('trace-req-id', item.reqId || '')"
                  >
                    {{ item.reqId }}
                  </button>
                </div>
                <div class="flex items-center gap-1.5 text-[11px] text-fg-subtle font-mono tabular-nums shrink-0">
                  <span>{{ formatTime(item.timestamp) }}</span>
                  <ChevronDown
                    :class="{ 'rotate-180': expandedId === item.id }"
                    class="h-3.5 w-3.5 transition-transform"
                  />
                </div>
              </div>

              <div class="mt-1 flex flex-wrap items-baseline gap-x-2 gap-y-1 min-w-0 text-xs font-mono">
                <span class="font-semibold text-fg wrap-break-word min-w-0">{{ item.action }}</span>
                <span v-if="item.target" class="text-fg-muted break-all min-w-0">{{ item.target }}</span>
                <span class="text-fg-subtle break-all min-w-0">{{ item.actor }}@{{ item.ip || '-' }}</span>
              </div>

              <div
                v-if="expandedId === item.id"
                class="mt-2 rounded-md border border-line bg-inset p-2.5 font-mono text-[11px] text-fg-muted space-y-2 min-w-0"
                @click.stop
              >
                <div class="flex justify-end">
                  <Button size="sm" type="button" variant="secondary" @click="copyEntry(item)">
                    <Check v-if="copiedId === item.id" class="h-3 w-3" />
                    <Copy v-else class="h-3 w-3" />
                    <span>{{ t('logsCenter.audit.copyDetail') }}</span>
                  </Button>
                </div>
                <pre class="overflow-x-auto whitespace-pre-wrap break-all">{{ JSON.stringify(item, null, 2) }}</pre>
              </div>
            </div>
          </div>
        </div>
      </div>
    </template>
  </div>
</template>

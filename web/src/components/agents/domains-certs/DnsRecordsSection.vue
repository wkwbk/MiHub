<script lang="ts" setup>
import { computed, ref } from 'vue';
import { ArrowDown, ArrowUp, ArrowUpDown, ChevronDown, Cloud, Loader2 } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { Checkbox } from '@/components/ui/checkbox/index.js';
import EmptyState from '@/components/ui/EmptyState.vue';
import { Switch } from '@/components/ui/switch/index.js';
import { Badge } from '@/components/ui/badge/index.js';
import PanelPagination from '@/components/shared/PanelPagination.vue';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu/index.js';
import { scrollToPaginationStart } from '@/utils/scroll.js';
import { BLURRED_IP_CLASS } from '../constants.js';
import TabSkeleton from '@/components/ui/TabSkeleton.vue';
import {
  DEFAULT_DNS_PAGE_SIZE,
  DNS_PAGE_SIZE_OPTIONS,
  type DnsSortKey,
  type DnsVisibleColumns,
} from '../composables/useDnsRecordsTable.js';
import type { DnsRecord } from '../types.js';
import { isIpRecord } from './types.js';

const props = defineProps<{
  hasDnsProviders: boolean;
  loadingZones: boolean;
  loadingRecords: boolean;
  records: DnsRecord[];
  filteredDnsRecords: DnsRecord[];
  paginatedDnsRecords?: DnsRecord[];
  dnsCurrentPage?: number;
  dnsTotalPages?: number;
  dnsPageSize?: number;
  selectedDnsIds: string[];
  selectableDnsIds: string[];
  allDnsSelected: boolean;
  someDnsSelected: boolean;
  isCloudflareProvider: boolean;
  batchBusy: boolean;
  busyRecordId: string;
  hideIp: boolean;
  ttlPresets: Array<{ value: number; label: string }>;
  dnsSortKey: DnsSortKey | null;
  dnsSortDir: 'asc' | 'desc';
  dnsVisibleColumns: DnsVisibleColumns;
  getDnsAriaSort: (key: DnsSortKey) => 'ascending' | 'descending' | 'none';
  isDnsRowSelected: (rec: DnsRecord) => boolean;
  formatDnsTimestamp: (iso?: string) => string;
}>();

const emit = defineEmits<{
  'reset-filters': [];
  'batch-proxy': [nextProxied: boolean];
  'batch-set-ttl': [ttl: number];
  'batch-delete': [];
  'clear-selection': [];
  'toggle-select-all': [];
  'toggle-sort': [key: DnsSortKey];
  'row-click': [idx: number, rec: DnsRecord, e: MouseEvent];
  'toggle-row-selection': [idx: number, rec: DnsRecord, shiftKey: boolean];
  'toggle-record-proxied': [rec: DnsRecord, nextProxied: boolean];
  'edit-record': [rec: DnsRecord];
  'delete-record': [rec: DnsRecord];
  'change-page': [page: number];
  'update:page-size': [size: number];
}>();

const { t } = useI18n();
const tableStartRef = ref<HTMLElement | null>(null);
const visibleDnsRecords = computed(() => props.paginatedDnsRecords ?? props.filteredDnsRecords);

function handlePageChange(page: number) {
  emit('change-page', page);
  scrollToPaginationStart(tableStartRef.value);
}
</script>

<template>
  <div v-if="hasDnsProviders" class="space-y-3">
    <TabSkeleton
      v-if="(loadingZones || loadingRecords) && records.length === 0"
      :label="t('agents.modals.cloudflare.loadingRecords')"
      :show-toolbar="false"
      data-testid="dns-records-loading"
      variant="table"
    />
    <div v-else-if="records.length === 0" class="bezel-card">
      <div class="bezel-card-inner p-4 text-fg-muted">
        {{ t('agents.modals.cloudflare.emptyRecords') }}
      </div>
    </div>
    <div v-else-if="filteredDnsRecords.length === 0" class="bezel-card" data-testid="dns-empty-filtered">
      <div class="bezel-card-inner p-6 flex flex-col items-center justify-center gap-2.5 text-fg-muted">
        <span>{{ t('agents.modals.cloudflare.emptyFilteredRecords') }}</span>
        <button
          class="inline-flex h-7 px-3 items-center justify-center rounded-md border border-line bg-transparent text-xs font-medium text-fg hover:border-line-strong hover:bg-hover transition-colors cursor-pointer"
          type="button"
          @click="emit('reset-filters')"
        >
          {{ t('agents.modals.cloudflare.dnsFilterReset') }}
        </button>
      </div>
    </div>
    <div v-else ref="tableStartRef" class="bezel-card overflow-hidden">
      <div class="bezel-card-inner overflow-hidden">
        <div
          v-if="selectedDnsIds.length > 0"
          class="flex flex-wrap items-center justify-between gap-2 px-3 py-2 border-b border-line bg-inset/70"
          data-testid="dns-batch-bar"
        >
          <div class="flex items-center gap-2">
            <span class="font-semibold text-fg" data-testid="dns-batch-count">
              {{ t('agents.modals.cloudflare.selectedDnsCount', { count: selectedDnsIds.length }) }}
            </span>
            <span class="hidden sm:inline text-[11px] text-fg-subtle">
              {{ t('agents.modals.cloudflare.shiftSelectHint') }}
            </span>
          </div>

          <div class="flex flex-wrap items-center gap-1.5">
            <button
              v-if="isCloudflareProvider"
              :disabled="batchBusy"
              class="inline-flex h-7 px-2.5 items-center justify-center whitespace-nowrap rounded-md border border-line bg-surface text-xs font-medium text-fg hover:border-line-strong hover:bg-hover transition-colors disabled:opacity-50 cursor-pointer"
              data-testid="dns-batch-proxy-on"
              type="button"
              @click="emit('batch-proxy', true)"
            >
              {{ t('agents.modals.cloudflare.batchProxyOn') }}
            </button>
            <button
              v-if="isCloudflareProvider"
              :disabled="batchBusy"
              class="inline-flex h-7 px-2.5 items-center justify-center whitespace-nowrap rounded-md border border-line bg-surface text-xs font-medium text-fg hover:border-line-strong hover:bg-hover transition-colors disabled:opacity-50 cursor-pointer"
              data-testid="dns-batch-proxy-off"
              type="button"
              @click="emit('batch-proxy', false)"
            >
              {{ t('agents.modals.cloudflare.batchProxyOff') }}
            </button>

            <DropdownMenu v-if="isCloudflareProvider">
              <DropdownMenuTrigger as-child>
                <button
                  :disabled="batchBusy"
                  class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-surface text-xs font-medium text-fg hover:border-line-strong hover:bg-hover transition-colors disabled:opacity-50 cursor-pointer"
                  data-testid="dns-batch-ttl-trigger"
                  type="button"
                >
                  {{ t('agents.modals.cloudflare.batchSetTtl') }}
                  <ChevronDown class="h-3 w-3 text-fg-muted" />
                </button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end" data-testid="dns-batch-ttl-menu">
                <DropdownMenuItem
                  v-for="preset in ttlPresets"
                  :key="preset.value"
                  :data-testid="`dns-batch-ttl-${preset.value}`"
                  @select="emit('batch-set-ttl', preset.value)"
                >
                  {{ preset.label }}
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>

            <button
              :disabled="batchBusy"
              class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-status-danger hover:border-status-danger-border hover:bg-status-danger-bg transition-colors disabled:opacity-50 cursor-pointer"
              data-testid="dns-batch-delete"
              type="button"
              @click="emit('batch-delete')"
            >
              <Loader2 v-if="batchBusy" class="h-3 w-3 animate-spin" />
              {{
                batchBusy
                  ? t('agents.modals.cloudflare.batchDnsProcessing')
                  : t('agents.modals.cloudflare.batchDeleteDns')
              }}
            </button>
            <button
              :disabled="batchBusy"
              class="inline-flex h-7 px-2 items-center justify-center whitespace-nowrap rounded-md border border-transparent text-xs font-medium text-fg-muted hover:text-fg hover:bg-hover transition-colors disabled:opacity-50 cursor-pointer"
              data-testid="dns-batch-clear"
              type="button"
              @click="emit('clear-selection')"
            >
              {{ t('agents.modals.cloudflare.clearDnsSelection') }}
            </button>
          </div>
        </div>

        <div class="overflow-x-auto">
          <table class="w-full text-left border-collapse" data-testid="dns-records-table">
            <thead>
              <tr class="border-b border-line bg-inset/60 text-[11px] text-fg-muted">
                <th class="py-2 pl-3 pr-1 w-8">
                  <Checkbox
                    :aria-label="t('agents.modals.cloudflare.selectAllDnsAria')"
                    :disabled="selectableDnsIds.length === 0 || batchBusy"
                    :model-value="allDnsSelected ? true : someDnsSelected ? 'indeterminate' : false"
                    class="align-middle"
                    data-testid="dns-select-all-checkbox"
                    @update:model-value="emit('toggle-select-all')"
                  />
                </th>
                <th :aria-sort="getDnsAriaSort('name')" class="py-2 px-3 font-medium whitespace-nowrap">
                  <button
                    :aria-label="
                      t('agents.modals.cloudflare.sortColumnAria', { column: t('agents.modals.cloudflare.colName') })
                    "
                    class="inline-flex items-center gap-1 hover:text-fg transition-colors cursor-pointer"
                    data-testid="dns-sort-name"
                    type="button"
                    @click="emit('toggle-sort', 'name')"
                  >
                    <span>{{ t('agents.modals.cloudflare.colName') }}</span>
                    <ArrowUp v-if="dnsSortKey === 'name' && dnsSortDir === 'asc'" class="h-3 w-3 text-fg" />
                    <ArrowDown v-else-if="dnsSortKey === 'name' && dnsSortDir === 'desc'" class="h-3 w-3 text-fg" />
                    <ArrowUpDown v-else class="h-3 w-3 opacity-50" />
                  </button>
                </th>
                <th :aria-sort="getDnsAriaSort('type')" class="py-2 px-3 font-medium whitespace-nowrap">
                  <button
                    :aria-label="
                      t('agents.modals.cloudflare.sortColumnAria', { column: t('agents.modals.cloudflare.colType') })
                    "
                    class="inline-flex items-center gap-1 hover:text-fg transition-colors cursor-pointer"
                    data-testid="dns-sort-type"
                    type="button"
                    @click="emit('toggle-sort', 'type')"
                  >
                    <span>{{ t('agents.modals.cloudflare.colType') }}</span>
                    <ArrowUp v-if="dnsSortKey === 'type' && dnsSortDir === 'asc'" class="h-3 w-3 text-fg" />
                    <ArrowDown v-else-if="dnsSortKey === 'type' && dnsSortDir === 'desc'" class="h-3 w-3 text-fg" />
                    <ArrowUpDown v-else class="h-3 w-3 opacity-50" />
                  </button>
                </th>
                <th :aria-sort="getDnsAriaSort('content')" class="py-2 px-3 font-medium whitespace-nowrap">
                  <button
                    :aria-label="
                      t('agents.modals.cloudflare.sortColumnAria', {
                        column: t('agents.modals.cloudflare.colContent'),
                      })
                    "
                    class="inline-flex items-center gap-1 hover:text-fg transition-colors cursor-pointer"
                    data-testid="dns-sort-content"
                    type="button"
                    @click="emit('toggle-sort', 'content')"
                  >
                    <span>{{ t('agents.modals.cloudflare.colContent') }}</span>
                    <ArrowUp v-if="dnsSortKey === 'content' && dnsSortDir === 'asc'" class="h-3 w-3 text-fg" />
                    <ArrowDown v-else-if="dnsSortKey === 'content' && dnsSortDir === 'desc'" class="h-3 w-3 text-fg" />
                    <ArrowUpDown v-else class="h-3 w-3 opacity-50" />
                  </button>
                </th>
                <th
                  v-if="isCloudflareProvider"
                  :aria-sort="getDnsAriaSort('proxied')"
                  class="py-2 px-3 font-medium whitespace-nowrap"
                >
                  <button
                    :aria-label="
                      t('agents.modals.cloudflare.sortColumnAria', {
                        column: t('agents.modals.cloudflare.colProxied'),
                      })
                    "
                    class="inline-flex items-center gap-1 hover:text-fg transition-colors cursor-pointer"
                    data-testid="dns-sort-proxied"
                    type="button"
                    @click="emit('toggle-sort', 'proxied')"
                  >
                    <span>{{ t('agents.modals.cloudflare.colProxied') }}</span>
                    <ArrowUp v-if="dnsSortKey === 'proxied' && dnsSortDir === 'asc'" class="h-3 w-3 text-fg" />
                    <ArrowDown v-else-if="dnsSortKey === 'proxied' && dnsSortDir === 'desc'" class="h-3 w-3 text-fg" />
                    <ArrowUpDown v-else class="h-3 w-3 opacity-50" />
                  </button>
                </th>
                <th :aria-sort="getDnsAriaSort('ttl')" class="py-2 px-3 font-medium whitespace-nowrap">
                  <button
                    :aria-label="t('agents.modals.cloudflare.sortColumnAria', { column: 'TTL' })"
                    class="inline-flex items-center gap-1 hover:text-fg transition-colors cursor-pointer"
                    data-testid="dns-sort-ttl"
                    type="button"
                    @click="emit('toggle-sort', 'ttl')"
                  >
                    <span>TTL</span>
                    <ArrowUp v-if="dnsSortKey === 'ttl' && dnsSortDir === 'asc'" class="h-3 w-3 text-fg" />
                    <ArrowDown v-else-if="dnsSortKey === 'ttl' && dnsSortDir === 'desc'" class="h-3 w-3 text-fg" />
                    <ArrowUpDown v-else class="h-3 w-3 opacity-50" />
                  </button>
                </th>
                <th
                  v-if="isCloudflareProvider && dnsVisibleColumns.tags"
                  class="py-2 px-3 font-medium whitespace-nowrap"
                >
                  {{ t('agents.modals.cloudflare.colTags') }}
                </th>
                <th
                  v-if="isCloudflareProvider && dnsVisibleColumns.comment"
                  :aria-sort="getDnsAriaSort('comment')"
                  class="py-2 px-3 font-medium whitespace-nowrap"
                >
                  <button
                    :aria-label="
                      t('agents.modals.cloudflare.sortColumnAria', {
                        column: t('agents.modals.cloudflare.colComment'),
                      })
                    "
                    class="inline-flex items-center gap-1 hover:text-fg transition-colors cursor-pointer"
                    data-testid="dns-sort-comment"
                    type="button"
                    @click="emit('toggle-sort', 'comment')"
                  >
                    <span>{{ t('agents.modals.cloudflare.colComment') }}</span>
                    <ArrowUp v-if="dnsSortKey === 'comment' && dnsSortDir === 'asc'" class="h-3 w-3 text-fg" />
                    <ArrowDown v-else-if="dnsSortKey === 'comment' && dnsSortDir === 'desc'" class="h-3 w-3 text-fg" />
                    <ArrowUpDown v-else class="h-3 w-3 opacity-50" />
                  </button>
                </th>
                <th
                  v-if="isCloudflareProvider && dnsVisibleColumns.createdOn"
                  :aria-sort="getDnsAriaSort('createdOn')"
                  class="py-2 px-3 font-medium whitespace-nowrap"
                >
                  <button
                    :aria-label="
                      t('agents.modals.cloudflare.sortColumnAria', {
                        column: t('agents.modals.cloudflare.colCreatedOn'),
                      })
                    "
                    class="inline-flex items-center gap-1 hover:text-fg transition-colors cursor-pointer"
                    data-testid="dns-sort-createdOn"
                    type="button"
                    @click="emit('toggle-sort', 'createdOn')"
                  >
                    <span>{{ t('agents.modals.cloudflare.colCreatedOn') }}</span>
                    <ArrowUp v-if="dnsSortKey === 'createdOn' && dnsSortDir === 'asc'" class="h-3 w-3 text-fg" />
                    <ArrowDown
                      v-else-if="dnsSortKey === 'createdOn' && dnsSortDir === 'desc'"
                      class="h-3 w-3 text-fg"
                    />
                    <ArrowUpDown v-else class="h-3 w-3 opacity-50" />
                  </button>
                </th>
                <th
                  v-if="isCloudflareProvider && dnsVisibleColumns.modifiedOn"
                  :aria-sort="getDnsAriaSort('modifiedOn')"
                  class="py-2 px-3 font-medium whitespace-nowrap"
                >
                  <button
                    :aria-label="
                      t('agents.modals.cloudflare.sortColumnAria', {
                        column: t('agents.modals.cloudflare.colModifiedOn'),
                      })
                    "
                    class="inline-flex items-center gap-1 hover:text-fg transition-colors cursor-pointer"
                    data-testid="dns-sort-modifiedOn"
                    type="button"
                    @click="emit('toggle-sort', 'modifiedOn')"
                  >
                    <span>{{ t('agents.modals.cloudflare.colModifiedOn') }}</span>
                    <ArrowUp v-if="dnsSortKey === 'modifiedOn' && dnsSortDir === 'asc'" class="h-3 w-3 text-fg" />
                    <ArrowDown
                      v-else-if="dnsSortKey === 'modifiedOn' && dnsSortDir === 'desc'"
                      class="h-3 w-3 text-fg"
                    />
                    <ArrowUpDown v-else class="h-3 w-3 opacity-50" />
                  </button>
                </th>
                <th class="py-2 px-3 font-medium text-right whitespace-nowrap">
                  {{ t('agents.modals.cloudflare.colActions') }}
                </th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="(rec, idx) in visibleDnsRecords"
                :key="rec.id || `${rec.type}-${rec.name}`"
                :class="[
                  'border-b border-line-subtle last:border-b-0 transition-colors',
                  isDnsRowSelected(rec) ? 'bg-accent/5' : 'hover:bg-hover/40',
                ]"
                :data-testid="rec.id ? `dns-record-row-${rec.id}` : undefined"
                @click="(e) => emit('row-click', idx, rec, e)"
                @mousedown="
                  (e) => {
                    if (e.shiftKey) e.preventDefault();
                  }
                "
              >
                <td class="py-2 pl-3 pr-1 whitespace-nowrap">
                  <Checkbox
                    :aria-label="t('agents.modals.cloudflare.selectDnsRowAria', { name: rec.name })"
                    :data-testid="rec.id ? `dns-row-checkbox-${rec.id}` : undefined"
                    :disabled="!rec.id || batchBusy"
                    :model-value="isDnsRowSelected(rec)"
                    class="align-middle"
                    @click.stop="emit('toggle-row-selection', idx, rec, $event.shiftKey)"
                    @keydown.space.prevent.stop="emit('toggle-row-selection', idx, rec, false)"
                  />
                </td>
                <td class="py-2 px-3 font-mono text-fg whitespace-nowrap">{{ rec.name }}</td>
                <td class="py-2 px-3 whitespace-nowrap">
                  <span class="px-1.5 py-0.5 rounded-sm border border-line bg-hover font-mono text-[11px] text-fg">
                    {{ rec.type }}
                  </span>
                </td>
                <td
                  :title="hideIp && isIpRecord(rec) ? t('agents.modals.cloudflare.maskedIpTitle') : rec.content"
                  class="py-2 px-3 font-mono text-fg-muted max-w-55 truncate whitespace-nowrap"
                >
                  <span :class="hideIp && isIpRecord(rec) ? BLURRED_IP_CLASS : ''" class="inline-block">{{
                    rec.content
                  }}</span>
                </td>
                <td v-if="isCloudflareProvider" class="py-2 px-3 whitespace-nowrap">
                  <Switch
                    v-if="rec.type !== 'TXT'"
                    :disabled="busyRecordId === rec.id || batchBusy"
                    :model-value="Boolean(rec.proxied)"
                    @update:model-value="(val) => emit('toggle-record-proxied', rec, Boolean(val))"
                  />
                  <span v-else class="text-fg-muted">-</span>
                </td>
                <td class="py-2 px-3 font-mono text-fg-muted whitespace-nowrap">
                  {{ rec.ttl === 1 ? 'Auto' : rec.ttl }}
                </td>
                <td v-if="isCloudflareProvider && dnsVisibleColumns.tags" class="py-2 px-3 whitespace-nowrap">
                  <div v-if="rec.tags && rec.tags.length > 0" class="flex flex-wrap gap-1">
                    <Badge
                      v-for="tag in rec.tags"
                      :key="tag"
                      class="bg-inset/60 font-mono"
                      size="2xs"
                      variant="default"
                    >
                      {{ tag }}
                    </Badge>
                  </div>
                  <span v-else class="text-fg-muted">-</span>
                </td>
                <td
                  v-if="isCloudflareProvider && dnsVisibleColumns.comment"
                  :title="rec.comment || ''"
                  class="py-2 px-3 text-fg-muted max-w-48 truncate whitespace-nowrap"
                >
                  {{ rec.comment || '-' }}
                </td>
                <td
                  v-if="isCloudflareProvider && dnsVisibleColumns.createdOn"
                  :title="rec.created_on || ''"
                  class="py-2 px-3 font-mono text-fg-muted whitespace-nowrap"
                >
                  {{ formatDnsTimestamp(rec.created_on) }}
                </td>
                <td
                  v-if="isCloudflareProvider && dnsVisibleColumns.modifiedOn"
                  :title="rec.modified_on || ''"
                  class="py-2 px-3 font-mono text-fg-muted whitespace-nowrap"
                >
                  {{ formatDnsTimestamp(rec.modified_on) }}
                </td>
                <td class="py-2 px-3 text-right whitespace-nowrap space-x-1.5">
                  <button
                    :disabled="batchBusy"
                    class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50 cursor-pointer"
                    type="button"
                    @click="emit('edit-record', rec)"
                  >
                    {{ t('agents.modals.cloudflare.editAction') }}
                  </button>
                  <button
                    :disabled="busyRecordId === rec.id || batchBusy"
                    class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-status-danger hover:border-status-danger-border hover:bg-status-danger-bg transition-colors disabled:opacity-50 cursor-pointer"
                    type="button"
                    @click="emit('delete-record', rec)"
                  >
                    {{ t('agents.modals.cloudflare.deleteAction') }}
                  </button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>

        <PanelPagination
          :current-page="dnsCurrentPage ?? 1"
          :default-page-size="DEFAULT_DNS_PAGE_SIZE"
          :items-per-page="dnsPageSize ?? DEFAULT_DNS_PAGE_SIZE"
          :page-size-options="DNS_PAGE_SIZE_OPTIONS"
          :total-items="filteredDnsRecords.length"
          :total-pages="dnsTotalPages ?? 1"
          show-items-per-page
          show-range-summary
          variant="divider"
          @change-page="handlePageChange"
          @update:items-per-page="emit('update:page-size', $event)"
        />
      </div>
    </div>
  </div>
  <div v-else class="bezel-card" data-testid="dns-empty-unconfigured">
    <div class="bezel-card-inner py-2">
      <EmptyState :description="t('agents.modals.cloudflare.missingTokenDnsHint')" hide-actions hide-title>
        <template #icon>
          <Cloud class="h-5 w-5" stroke-width="1.5" />
        </template>
      </EmptyState>
    </div>
  </div>
</template>

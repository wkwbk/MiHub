<script lang="ts" setup>
import { defineAsyncComponent } from 'vue';
import {
  Check,
  Cloud,
  Download,
  KeyRound,
  Link2,
  Loader2,
  Plus,
  RefreshCw,
  ShieldCheck,
  SlidersHorizontal,
  Upload,
} from '@lucide/vue';
import { Button } from '@/components/ui/button/index.js';
import { FilterChip } from '@/components/ui/filter-chip/index.js';
import { SearchInput } from '@/components/ui/search-input/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import TabSkeleton from '@/components/ui/TabSkeleton.vue';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu/index.js';
const CertEditorModal = defineAsyncComponent(() => import('./modals/CertEditorModal.vue'));
const CertPushModal = defineAsyncComponent(() => import('./modals/CertPushModal.vue'));
const DnsImportModal = defineAsyncComponent(() => import('./modals/DnsImportModal.vue'));
const DnsRecordModal = defineAsyncComponent(() => import('./modals/DnsRecordModal.vue'));
const QuickBindDnsModal = defineAsyncComponent(() => import('./modals/QuickBindDnsModal.vue'));
import CertsListSection from './domains-certs/CertsListSection.vue';
import DnsRecordsSection from './domains-certs/DnsRecordsSection.vue';
import type { DomainsSubTab } from './domains-certs/types.js';
import { useDomainsCertsTab } from './domains-certs/useDomainsCertsTab.js';
import type { WorkerInfo } from './types.js';

const props = withDefaults(
  defineProps<{
    workers: WorkerInfo[];
    hideIp?: boolean;
    liveConnected?: boolean;
    subTab?: DomainsSubTab;
  }>(),
  {
    hideIp: false,
    liveConnected: false,
    subTab: 'certs',
  },
);

const emit = defineEmits<{
  'update:subTab': [value: DomainsSubTab];
  'refresh-workers': [];
  flash: [message: string, isError?: boolean];
}>();

const {
  t,
  activeTab,
  setActiveTab,
  dnsProviders,
  selectedProviderId,
  hasDnsProviders,
  loadingInitial,
  statusLoaded,
  certsLoaded,
  zones,
  selectedZoneId,
  loadingZones,
  records,
  loadingRecords,
  busyRecordId,
  batchBusy,
  dnsImportModalOpen,
  exportingDns,
  selectedDnsIds,
  dnsSearchQuery,
  dnsTypeFilter,
  dnsProxyFilter,
  dnsSortKey,
  dnsSortDir,
  dnsVisibleColumns,
  hasActiveDnsFilter,
  dnsTypeCounts,
  filteredDnsRecords,
  selectableDnsIds,
  allDnsSelected,
  someDnsSelected,
  clearDnsSelection,
  resetDnsFilters,
  toggleDnsSort,
  getDnsAriaSort,
  toggleDnsColumn,
  resetDnsColumns,
  isDnsRowSelected,
  toggleSelectAllDns,
  toggleDnsSelection,
  handleDnsRowClick,
  formatDnsTimestamp,
  loadingCerts,
  searchQuery,
  certFilter,
  busyCertDomain,
  certEditorOpen,
  certEditorMode,
  certReplaceDomain,
  certPushOpen,
  certPushTarget,
  dnsModalOpen,
  editingDnsRecord,
  quickBindModalOpen,
  mountedModals,
  providerOptions,
  activeProviderId,
  isCloudflareProvider,
  zoneOptions,
  selectedZone,
  ttlPresets,
  unifiedCerts,
  showSubToolbar,
  filteredCerts,
  certFilterCounts,
  loadRecords,
  refresh,
  refreshDnsRecords,
  handleProviderSelect,
  handleZoneSelect,
  openDnsProviderSettings,
  openAddCertModal,
  openReplaceCertModal,
  openPushModal,
  openQuickBindModal,
  handleQuickBindSaved,
  openCreateRecordModal,
  openEditRecordModal,
  handleCertSaved,
  handleCertPushed,
  handleWorkerCertIssued,
  handleRenewCert,
  handleDeleteCert,
  handleToggleAutoSyncNewWorkers,
  handleToggleAutoRenew,
  handleReissueWorkerCert,
  toggleRecordProxied,
  deleteDnsRecord,
  handleExportDns,
  handleBatchProxy,
  handleBatchSetTtl,
  handleBatchDeleteDns,
  handleTopRefresh,
} = useDomainsCertsTab(props, emit);

defineExpose({
  refresh,
  refreshDnsRecords,
});
</script>

<template>
  <div class="space-y-4 text-xs">
    <TabSkeleton
      v-if="loadingInitial || !statusLoaded"
      :label="t('agents.modals.cloudflare.loadingInitial')"
      data-testid="domains-certs-loading"
      variant="table"
    />

    <template v-else>
      <!-- Top Sub-tab Switcher & Contextual Toolbar -->
      <div class="bezel-card">
        <div class="bezel-card-inner p-3.5 sm:p-4 space-y-3">
          <div
            :class="showSubToolbar ? 'border-b border-line pb-3' : ''"
            class="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-2.5"
          >
            <Tabs
              :model-value="activeTab"
              class="w-full sm:w-auto"
              @update:model-value="(val) => setActiveTab(String(val) as DomainsSubTab)"
            >
              <TabsList class="grid w-full grid-cols-2 sm:inline-flex sm:w-auto" data-testid="domains-subtabs">
                <TabsTrigger value="certs">
                  <ShieldCheck class="h-3.5 w-3.5 shrink-0" />
                  {{ t('agents.modals.cloudflare.tabCerts') }}
                </TabsTrigger>
                <TabsTrigger value="dns">
                  <Cloud class="h-3.5 w-3.5 shrink-0" />
                  {{ t('agents.modals.cloudflare.tabDns') }}
                </TabsTrigger>
              </TabsList>
            </Tabs>

            <div v-if="!(loadingInitial || !statusLoaded)" class="flex items-center justify-end gap-2">
              <Button
                class="px-2.5"
                data-testid="manage-dns-providers-btn"
                size="sm"
                type="button"
                variant="secondary"
                @click="openDnsProviderSettings"
              >
                <KeyRound class="h-3.5 w-3.5" />
                <span>{{
                  dnsProviders.length > 0
                    ? t('agents.modals.cloudflare.providersCountBtn', { count: dnsProviders.length })
                    : t('agents.modals.cloudflare.manageProvidersBtn')
                }}</span>
              </Button>

              <Button
                :aria-label="t('agents.modals.cloudflare.refreshCerts')"
                :disabled="loadingCerts || loadingZones || loadingRecords"
                class="px-2.5"
                size="sm"
                type="button"
                variant="secondary"
                @click="handleTopRefresh"
              >
                <RefreshCw
                  :class="loadingCerts || loadingZones || loadingRecords ? 'animate-spin' : ''"
                  class="h-3.5 w-3.5"
                />
                <span class="hidden sm:inline">{{ t('agents.modals.cloudflare.refreshCerts') }}</span>
              </Button>
            </div>
          </div>

          <template v-if="showSubToolbar">
            <!-- SUB-TAB TOOLBAR: TLS Certificates -->
            <div
              v-if="activeTab === 'certs'"
              class="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-2.5"
            >
              <div class="flex flex-col sm:flex-row sm:items-center gap-2.5 min-w-0 flex-1">
                <SearchInput
                  v-model="searchQuery"
                  :clear-label="t('actions.clearSearch')"
                  :placeholder="t('agents.modals.cloudflare.searchCertPlaceholder')"
                  class="w-full sm:w-64 shrink-0"
                  size="sm"
                />

                <div
                  v-if="unifiedCerts.length > 0"
                  class="flex items-center gap-1.5 overflow-x-auto no-scrollbar"
                  data-testid="cert-source-filters"
                >
                  <FilterChip
                    v-for="item in [
                      {
                        key: 'all' as const,
                        label: t('agents.modals.cloudflare.filterAll'),
                        count: certFilterCounts.all,
                      },
                      {
                        key: 'dns' as const,
                        label: t('agents.modals.cloudflare.methodDns'),
                        count: certFilterCounts.dns,
                      },
                      {
                        key: 'custom' as const,
                        label: t('agents.modals.cloudflare.methodCustom'),
                        count: certFilterCounts.custom,
                      },
                      ...(certFilterCounts.worker > 0
                        ? [
                            {
                              key: 'worker' as const,
                              label: t('agents.modals.cloudflare.methodWorkerLocal'),
                              count: certFilterCounts.worker,
                            },
                          ]
                        : []),
                    ]"
                    :key="item.key"
                    :active="certFilter === item.key"
                    :count="item.count"
                    variant="subtle"
                    @click="certFilter = item.key"
                  >
                    <span>{{ item.label }}</span>
                  </FilterChip>
                </div>
              </div>

              <div class="flex items-center justify-end gap-2 shrink-0">
                <Button
                  data-testid="add-cert-btn"
                  size="sm"
                  type="button"
                  variant="default"
                  @click="openAddCertModal('auto')"
                >
                  <Plus class="h-3.5 w-3.5" />
                  {{ t('agents.modals.cloudflare.addCertBtn') }}
                </Button>
              </div>
            </div>

            <!-- SUB-TAB TOOLBAR: DNS Records -->
            <template v-else>
              <div class="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-2.5">
                <div class="flex flex-wrap items-center gap-2.5 w-full sm:flex-1">
                  <div v-if="dnsProviders.length > 1" class="flex items-center gap-2 w-full sm:w-52">
                    <span class="text-fg-muted shrink-0">{{ t('agents.modals.cloudflare.providerLabel') }}</span>
                    <Select
                      :model-value="selectedProviderId || undefined"
                      @update:model-value="(val) => handleProviderSelect(String(val ?? ''))"
                    >
                      <SelectTrigger data-testid="dns-provider-select" size="sm">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem v-for="opt in providerOptions" :key="opt.value" :value="opt.value">
                          {{ opt.label }}
                        </SelectItem>
                      </SelectContent>
                    </Select>
                  </div>

                  <div class="flex items-center gap-2 w-full sm:flex-1 sm:min-w-52 sm:max-w-md">
                    <span class="text-fg-muted shrink-0">{{ t('agents.modals.cloudflare.zoneLabel') }}</span>
                    <Select
                      :disabled="loadingZones || zones.length === 0"
                      :model-value="selectedZoneId || undefined"
                      @update:model-value="(val) => handleZoneSelect(String(val ?? ''))"
                    >
                      <SelectTrigger size="sm">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem v-for="opt in zoneOptions" :key="opt.value" :value="opt.value">
                          {{ opt.label }}
                        </SelectItem>
                      </SelectContent>
                    </Select>
                  </div>
                </div>
                <div class="flex flex-wrap items-center gap-2">
                  <button
                    v-if="isCloudflareProvider"
                    :disabled="!selectedZoneId"
                    class="inline-flex h-8 px-2.5 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50 cursor-pointer"
                    data-testid="dns-import-btn"
                    type="button"
                    @click="dnsImportModalOpen = true"
                  >
                    <Upload class="h-3.5 w-3.5" />
                    {{ t('agents.modals.cloudflare.importDnsBtn') }}
                  </button>
                  <button
                    v-if="isCloudflareProvider"
                    :disabled="!selectedZoneId || exportingDns"
                    class="inline-flex h-8 px-2.5 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50 cursor-pointer"
                    data-testid="dns-export-btn"
                    type="button"
                    @click="handleExportDns"
                  >
                    <Loader2 v-if="exportingDns" class="h-3.5 w-3.5 animate-spin" />
                    <Download v-else class="h-3.5 w-3.5" />
                    {{
                      exportingDns
                        ? t('agents.modals.cloudflare.exportingDnsBtn')
                        : t('agents.modals.cloudflare.exportDnsBtn')
                    }}
                  </button>
                  <button
                    :disabled="!selectedZoneId || workers.length === 0"
                    class="inline-flex h-8 px-3 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50 cursor-pointer"
                    data-testid="dns-quick-bind-btn"
                    type="button"
                    @click="openQuickBindModal()"
                  >
                    <Link2 class="h-3.5 w-3.5" />
                    {{ t('agents.modals.cloudflare.quickBindBtn') }}
                  </button>
                  <Button
                    :disabled="!selectedZoneId"
                    data-testid="dns-add-record-btn"
                    size="sm"
                    type="button"
                    variant="default"
                    @click="openCreateRecordModal"
                  >
                    <Plus class="h-3.5 w-3.5" />
                    {{ t('agents.modals.cloudflare.addRecord') }}
                  </Button>
                </div>
              </div>

              <div
                v-if="hasDnsProviders && records.length > 0"
                class="flex flex-col lg:flex-row lg:items-center lg:justify-between gap-2.5 pt-2.5 border-t border-line-subtle"
              >
                <SearchInput
                  v-model="dnsSearchQuery"
                  :clear-label="t('actions.clearSearch')"
                  :placeholder="
                    isCloudflareProvider
                      ? t('agents.modals.cloudflare.searchDnsPlaceholder')
                      : t('agents.modals.cloudflare.searchDnsPlaceholderBasic')
                  "
                  class="w-full lg:w-64"
                  input-test-id="dns-search-input"
                  size="sm"
                />

                <div class="flex flex-wrap items-center gap-2">
                  <div class="flex items-center gap-1.5 overflow-x-auto no-scrollbar" data-testid="dns-type-filters">
                    <FilterChip
                      v-for="item in [
                        {
                          key: 'all' as const,
                          label: t('agents.modals.cloudflare.dnsFilterTypeAll'),
                          count: dnsTypeCounts.all,
                        },
                        { key: 'A' as const, label: 'A', count: dnsTypeCounts.A },
                        { key: 'AAAA' as const, label: 'AAAA', count: dnsTypeCounts.AAAA },
                        { key: 'CNAME' as const, label: 'CNAME', count: dnsTypeCounts.CNAME },
                        { key: 'TXT' as const, label: 'TXT', count: dnsTypeCounts.TXT },
                      ]"
                      :key="item.key"
                      :active="dnsTypeFilter === item.key"
                      :count="item.count"
                      :data-testid="`dns-type-filter-${item.key}`"
                      variant="subtle"
                      @click="dnsTypeFilter = item.key"
                    >
                      <span>{{ item.label }}</span>
                    </FilterChip>
                  </div>

                  <div
                    v-if="isCloudflareProvider"
                    class="flex items-center gap-1.5 overflow-x-auto no-scrollbar"
                    data-testid="dns-proxy-filters"
                  >
                    <FilterChip
                      v-for="item in [
                        { key: 'all' as const, label: t('agents.modals.cloudflare.dnsFilterProxyAll') },
                        { key: 'proxied' as const, label: t('agents.modals.cloudflare.dnsFilterProxiedOnly') },
                        { key: 'dns-only' as const, label: t('agents.modals.cloudflare.dnsFilterDnsOnly') },
                      ]"
                      :key="item.key"
                      :active="dnsProxyFilter === item.key"
                      :data-testid="`dns-proxy-filter-${item.key}`"
                      variant="subtle"
                      @click="dnsProxyFilter = item.key"
                    >
                      {{ item.label }}
                    </FilterChip>
                  </div>

                  <div v-if="hasActiveDnsFilter" class="flex items-center gap-2 text-xs text-fg-muted">
                    <span>
                      {{
                        t('agents.modals.cloudflare.dnsFilterCount', {
                          shown: filteredDnsRecords.length,
                          total: records.length,
                        })
                      }}
                    </span>
                    <button
                      class="inline-flex h-7 px-2.5 items-center whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg hover:border-line-strong hover:bg-hover transition-colors cursor-pointer"
                      data-corner="control"
                      data-testid="dns-filter-reset"
                      type="button"
                      @click="resetDnsFilters"
                    >
                      {{ t('agents.modals.cloudflare.dnsFilterReset') }}
                    </button>
                  </div>

                  <DropdownMenu v-if="isCloudflareProvider">
                    <DropdownMenuTrigger as-child>
                      <button
                        class="inline-flex h-7 px-2.5 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors cursor-pointer"
                        data-corner="control"
                        data-testid="dns-columns-trigger"
                        type="button"
                      >
                        <SlidersHorizontal class="h-3 w-3" />
                        {{ t('agents.modals.cloudflare.dnsColumnsBtn') }}
                      </button>
                    </DropdownMenuTrigger>
                    <DropdownMenuContent align="end" class="w-48" data-testid="dns-columns-menu">
                      <DropdownMenuItem data-testid="dns-col-toggle-tags" @select.prevent="toggleDnsColumn('tags')">
                        <Check
                          :class="dnsVisibleColumns.tags ? 'opacity-100 text-accent' : 'opacity-0'"
                          class="h-3.5 w-3.5 shrink-0"
                        />
                        <span class="flex-1">{{ t('agents.modals.cloudflare.colTags') }}</span>
                        <span class="text-[10px] text-fg-subtle">{{
                          t('agents.modals.cloudflare.dnsTagsPaidHint')
                        }}</span>
                      </DropdownMenuItem>
                      <DropdownMenuItem
                        data-testid="dns-col-toggle-comment"
                        @select.prevent="toggleDnsColumn('comment')"
                      >
                        <Check
                          :class="dnsVisibleColumns.comment ? 'opacity-100 text-accent' : 'opacity-0'"
                          class="h-3.5 w-3.5 shrink-0"
                        />
                        <span>{{ t('agents.modals.cloudflare.colComment') }}</span>
                      </DropdownMenuItem>
                      <DropdownMenuItem
                        data-testid="dns-col-toggle-createdOn"
                        @select.prevent="toggleDnsColumn('createdOn')"
                      >
                        <Check
                          :class="dnsVisibleColumns.createdOn ? 'opacity-100 text-accent' : 'opacity-0'"
                          class="h-3.5 w-3.5 shrink-0"
                        />
                        <span>{{ t('agents.modals.cloudflare.colCreatedOn') }}</span>
                      </DropdownMenuItem>
                      <DropdownMenuItem
                        data-testid="dns-col-toggle-modifiedOn"
                        @select.prevent="toggleDnsColumn('modifiedOn')"
                      >
                        <Check
                          :class="dnsVisibleColumns.modifiedOn ? 'opacity-100 text-accent' : 'opacity-0'"
                          class="h-3.5 w-3.5 shrink-0"
                        />
                        <span>{{ t('agents.modals.cloudflare.colModifiedOn') }}</span>
                      </DropdownMenuItem>
                      <DropdownMenuSeparator />
                      <DropdownMenuItem data-testid="dns-col-reset" @select="resetDnsColumns">
                        <span>{{ t('agents.modals.cloudflare.dnsColumnsReset') }}</span>
                      </DropdownMenuItem>
                    </DropdownMenuContent>
                  </DropdownMenu>
                </div>
              </div>
            </template>
          </template>
        </div>
      </div>

      <Transition mode="out-in" name="tab-fade">
        <!-- SUB-TAB 1: TLS Certificates (List-First NPM Layout) -->
        <div v-if="activeTab === 'certs'" key="certs" class="w-full">
          <CertsListSection
            :busy-cert-domain="busyCertDomain"
            :certs-loaded="certsLoaded"
            :filtered-certs="filteredCerts"
            :loading-certs="loadingCerts"
            :unified-certs="unifiedCerts"
            :workers="workers"
            @add-cert="openAddCertModal"
            @delete-cert="handleDeleteCert"
            @push-cert="openPushModal"
            @reissue-worker-cert="handleReissueWorkerCert"
            @renew-cert="handleRenewCert"
            @replace-cert="openReplaceCertModal"
            @toggle-auto-renew="handleToggleAutoRenew"
            @toggle-auto-sync="handleToggleAutoSyncNewWorkers"
          />
        </div>

        <!-- SUB-TAB 2: DNS Records (List-First Layout) -->
        <div v-else key="dns" class="w-full">
          <DnsRecordsSection
            :all-dns-selected="allDnsSelected"
            :batch-busy="batchBusy"
            :busy-record-id="busyRecordId"
            :dns-sort-dir="dnsSortDir"
            :dns-sort-key="dnsSortKey"
            :dns-visible-columns="dnsVisibleColumns"
            :filtered-dns-records="filteredDnsRecords"
            :format-dns-timestamp="formatDnsTimestamp"
            :get-dns-aria-sort="getDnsAriaSort"
            :has-dns-providers="hasDnsProviders"
            :hide-ip="hideIp"
            :is-cloudflare-provider="isCloudflareProvider"
            :is-dns-row-selected="isDnsRowSelected"
            :loading-records="loadingRecords"
            :loading-zones="loadingZones"
            :records="records"
            :selectable-dns-ids="selectableDnsIds"
            :selected-dns-ids="selectedDnsIds"
            :some-dns-selected="someDnsSelected"
            :ttl-presets="ttlPresets"
            @batch-delete="handleBatchDeleteDns"
            @batch-proxy="handleBatchProxy"
            @batch-set-ttl="handleBatchSetTtl"
            @clear-selection="clearDnsSelection"
            @delete-record="deleteDnsRecord"
            @edit-record="openEditRecordModal"
            @reset-filters="resetDnsFilters"
            @row-click="handleDnsRowClick"
            @toggle-record-proxied="toggleRecordProxied"
            @toggle-row-selection="toggleDnsSelection"
            @toggle-select-all="toggleSelectAllDns"
            @toggle-sort="toggleDnsSort"
          />
        </div>
      </Transition>

      <CertEditorModal
        v-if="mountedModals.certEditor"
        v-model:show="certEditorOpen"
        :dns-providers="dnsProviders"
        :hide-ip="hideIp"
        :mode="certEditorMode"
        :replace-domain="certReplaceDomain"
        :workers="workers"
        @flash="(msg, isErr) => emit('flash', msg, isErr)"
        @manage-providers="openDnsProviderSettings"
        @saved="handleCertSaved"
        @worker-issued="handleWorkerCertIssued"
      />

      <CertPushModal
        v-if="mountedModals.certPush"
        v-model:show="certPushOpen"
        :cert="certPushTarget"
        :workers="workers"
        @flash="(msg, isErr) => emit('flash', msg, isErr)"
        @pushed="handleCertPushed"
      />

      <DnsRecordModal
        v-if="mountedModals.dnsRecord"
        v-model:show="dnsModalOpen"
        :editing-record="editingDnsRecord"
        :is-cloudflare-provider="isCloudflareProvider"
        :provider-id="activeProviderId"
        :zone="selectedZone"
        @flash="(msg, isErr) => emit('flash', msg, isErr)"
        @saved="selectedZoneId && loadRecords(selectedZoneId)"
      />

      <QuickBindDnsModal
        v-if="mountedModals.quickBind"
        v-model:show="quickBindModalOpen"
        :hide-ip="hideIp"
        :initial-provider-id="selectedProviderId"
        :initial-providers="dnsProviders"
        :initial-zone-id="selectedZoneId"
        :initial-zones="zones"
        :workers="workers"
        @flash="(msg, isErr) => emit('flash', msg, isErr)"
        @manage-providers="openDnsProviderSettings"
        @saved="handleQuickBindSaved"
      />

      <DnsImportModal
        v-if="mountedModals.dnsImport"
        v-model:show="dnsImportModalOpen"
        :provider-id="activeProviderId"
        :zone="selectedZone"
        @flash="(msg, isErr) => emit('flash', msg, isErr)"
        @imported="selectedZoneId && loadRecords(selectedZoneId)"
      />
    </template>
  </div>
</template>

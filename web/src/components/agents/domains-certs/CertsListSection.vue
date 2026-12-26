<script lang="ts" setup>
import { AlertTriangle, Plus, RefreshCw, Send, ShieldCheck, Trash2, Upload } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { Button } from '@/components/ui/button/index.js';
import EmptyState from '@/components/ui/EmptyState.vue';
import { Switch } from '@/components/ui/switch/index.js';
import { Badge } from '@/components/ui/badge/index.js';
import { DropdownMenuItem } from '@/components/ui/dropdown-menu/index.js';
import MoreActionsMenu from '@/components/shared/MoreActionsMenu.vue';
import TabSkeleton from '@/components/ui/TabSkeleton.vue';
import type { ManagedCertInfo, WorkerInfo } from '../types.js';
import {
  formatCertIssuer,
  formatCertKeyType,
  formatExpiryDate,
  getDaysBadgeClass,
  getKindBadgeClass,
  type CertKind,
  type UnifiedCertRow,
} from './types.js';

const props = defineProps<{
  loadingCerts: boolean;
  certsLoaded: boolean;
  unifiedCerts: UnifiedCertRow[];
  filteredCerts: UnifiedCertRow[];
  busyCertDomain: string;
  workers: WorkerInfo[];
}>();

const emit = defineEmits<{
  'add-cert': [mode: 'auto' | 'custom'];
  'push-cert': [cert?: ManagedCertInfo];
  'renew-cert': [domain: string];
  'replace-cert': [domain: string];
  'delete-cert': [domain: string];
  'reissue-worker-cert': [row: UnifiedCertRow];
  'toggle-auto-renew': [row: UnifiedCertRow, nextVal: boolean];
  'toggle-auto-sync': [row: UnifiedCertRow, nextVal: boolean];
}>();

const { t } = useI18n();

function workerNameById(id: string): string {
  return props.workers.find((w) => w.id === id)?.name || id;
}

function getKindLabel(kind: CertKind): string {
  if (kind === 'dns') return t('agents.modals.cloudflare.methodDns');
  if (kind === 'custom') return t('agents.modals.cloudflare.methodCustom');
  return t('agents.modals.cloudflare.methodWorkerLocal');
}
</script>

<template>
  <div class="space-y-3">
    <TabSkeleton
      v-if="(loadingCerts || !certsLoaded) && unifiedCerts.length === 0"
      :label="t('agents.modals.cloudflare.loadingCerts')"
      :show-toolbar="false"
      data-testid="certs-list-loading"
      variant="table"
    />

    <!-- Empty State -->
    <div v-else-if="unifiedCerts.length === 0" class="bezel-card">
      <div class="bezel-card-inner py-2">
        <EmptyState hide-title>
          <template #icon>
            <ShieldCheck class="h-5 w-5" stroke-width="1.5" />
          </template>
          <template #description>
            <p class="text-xs leading-relaxed text-fg-muted">
              {{ t('agents.modals.cloudflare.emptyCertsPrefix')
              }}<code class="px-1 py-0.5 rounded-sm bg-hover">./certs/</code
              >{{ t('agents.modals.cloudflare.emptyCertsSuffix') }}
            </p>
          </template>
          <Button
            data-testid="add-cert-btn"
            size="sm"
            type="button"
            variant="default"
            @click="emit('add-cert', 'auto')"
          >
            <Plus class="h-3.5 w-3.5" />
            {{ t('agents.modals.cloudflare.addCertBtn') }}
          </Button>
          <Button size="sm" type="button" variant="secondary" @click="emit('add-cert', 'custom')">
            <Upload class="h-3.5 w-3.5" />
            {{ t('agents.modals.cloudflare.modeCustom') }}
          </Button>
        </EmptyState>
      </div>
    </div>

    <!-- No Search Matches -->
    <div v-else-if="filteredCerts.length === 0" class="bezel-card">
      <div class="bezel-card-inner p-6 text-center text-fg-muted">
        {{ t('agents.modals.cloudflare.emptySearchCerts') }}
      </div>
    </div>

    <template v-else>
      <!-- Desktop Table -->
      <div class="hidden md:block bezel-card overflow-hidden">
        <div class="bezel-card-inner overflow-hidden">
          <div class="overflow-x-auto">
            <table class="w-full text-left border-collapse">
              <thead>
                <tr class="border-b border-line bg-inset/60 text-[11px] text-fg-muted">
                  <th class="py-2.5 px-4 font-medium whitespace-nowrap">
                    {{ t('agents.modals.cloudflare.colDomain') }}
                  </th>
                  <th class="py-2.5 px-4 font-medium whitespace-nowrap">
                    {{ t('agents.modals.cloudflare.colSource') }}
                  </th>
                  <th class="py-2.5 px-4 font-medium whitespace-nowrap">
                    {{ t('agents.modals.cloudflare.colExpiry') }}
                  </th>
                  <th class="py-2.5 px-4 font-medium whitespace-nowrap">
                    {{ t('agents.modals.cloudflare.colDeployed') }}
                  </th>
                  <th class="py-2.5 px-4 font-medium text-right whitespace-nowrap">
                    {{ t('agents.modals.cloudflare.colActions') }}
                  </th>
                </tr>
              </thead>
              <tbody>
                <tr
                  v-for="row in filteredCerts"
                  :key="row.id"
                  class="border-b border-line-subtle last:border-b-0 hover:bg-hover/40 transition-colors"
                >
                  <td class="py-3 px-4 align-middle min-w-[200px]">
                    <div class="flex flex-col gap-1">
                      <div class="flex flex-wrap items-center gap-1.5">
                        <span class="font-mono text-sm font-semibold text-fg">{{ row.domain }}</span>
                        <Badge
                          v-if="row.usedByPanelTls"
                          data-testid="cert-panel-tls-badge"
                          size="2xs"
                          variant="warning"
                        >
                          {{ t('agents.modals.cloudflare.usedByPanelTlsBadge') }}
                        </Badge>
                      </div>
                      <div v-if="row.domains.length > 1" class="flex flex-wrap gap-1">
                        <Badge
                          v-for="san in row.domains.slice(1, 3)"
                          :key="san"
                          class="bg-inset/60 font-mono"
                          size="2xs"
                          variant="default"
                        >
                          {{ san }}
                        </Badge>
                        <Badge
                          v-if="row.domains.length > 3"
                          class="bg-inset/60 font-mono text-fg-subtle"
                          size="2xs"
                          variant="default"
                        >
                          +{{ row.domains.length - 3 }}
                        </Badge>
                      </div>
                      <p v-if="row.lastError" class="inline-flex items-center gap-1 text-[11px] text-status-danger">
                        <AlertTriangle class="h-3 w-3 shrink-0" />
                        <span>{{ t('agents.modals.cloudflare.lastErrorLabel') }}: {{ row.lastError }}</span>
                      </p>
                    </div>
                  </td>

                  <td class="py-3 px-4 align-middle min-w-[240px]">
                    <div class="flex flex-col gap-1.5">
                      <div class="flex flex-wrap items-center gap-1.5">
                        <span :class="getKindBadgeClass(row.kind)" class="px-2 py-0.5 rounded-sm text-[11px] w-fit">
                          {{ getKindLabel(row.kind) }}
                        </span>
                        <Badge v-if="row.dnsProviderName" class="bg-inset/60" size="2xs" variant="default">
                          {{ row.dnsProviderName }}
                        </Badge>
                        <Badge
                          v-if="formatCertKeyType(row.keyType)"
                          class="bg-inset/60 font-mono"
                          data-testid="cert-key-type-badge"
                          size="2xs"
                          variant="default"
                        >
                          {{ formatCertKeyType(row.keyType) }}
                        </Badge>
                      </div>
                      <div class="flex flex-wrap items-center gap-x-2 gap-y-1 text-[11px] text-fg-muted">
                        <span :title="row.issuer || undefined">
                          {{ formatCertIssuer(row.issuer) || t('agents.modals.cloudflare.unknownIssuer') }}
                        </span>
                        <span aria-hidden="true" class="text-fg-subtle">·</span>
                        <label
                          v-if="row.kind === 'dns'"
                          class="inline-flex items-center gap-1.5 text-[11px] text-fg-muted cursor-pointer select-none"
                        >
                          <Switch
                            :disabled="busyCertDomain === row.domain"
                            :model-value="row.autoRenew"
                            data-testid="cert-auto-renew-toggle"
                            @update:model-value="(v) => emit('toggle-auto-renew', row, Boolean(v))"
                          />
                          <span>{{ t('agents.modals.cloudflare.autoRenewShort') }}</span>
                        </label>
                        <span v-else class="text-fg-subtle">
                          {{
                            row.autoRenew
                              ? t('agents.modals.cloudflare.autoRenewOn')
                              : t('agents.modals.cloudflare.autoRenewOff')
                          }}
                        </span>
                      </div>
                    </div>
                  </td>

                  <td class="py-3 px-4 align-middle whitespace-nowrap">
                    <div class="flex flex-col gap-1">
                      <span
                        :class="getDaysBadgeClass(row.daysLeft)"
                        class="px-2 py-0.5 rounded-sm text-[11px] w-fit tabular-nums"
                      >
                        {{ t('agents.modals.cloudflare.daysLeftBadge', { days: row.daysLeft }) }}
                      </span>
                      <span v-if="row.notAfter" class="font-mono text-[11px] text-fg-muted tabular-nums">
                        {{ formatExpiryDate(row.notAfter) }}
                      </span>
                    </div>
                  </td>

                  <td class="py-3 px-4 align-middle min-w-[160px]">
                    <div class="flex flex-col gap-1.5">
                      <div v-if="row.targetWorkerIds.length > 0" class="flex flex-wrap gap-1">
                        <span
                          v-for="wid in row.targetWorkerIds"
                          :key="wid"
                          class="px-1.5 py-0.5 rounded-sm border border-line bg-inset/60 text-fg text-[11px]"
                        >
                          {{ workerNameById(wid) }}
                        </span>
                      </div>
                      <span v-else class="text-xs text-fg-subtle">{{
                        t('agents.modals.cloudflare.noWorkersBound')
                      }}</span>
                      <label
                        v-if="row.kind !== 'worker'"
                        :title="t('agents.modals.cloudflare.autoSyncNewWorkersLabel')"
                        class="inline-flex items-center gap-1.5 text-[11px] text-fg-muted cursor-pointer select-none w-fit"
                      >
                        <Switch
                          :disabled="busyCertDomain === row.domain"
                          :model-value="row.autoSyncNewWorkers"
                          data-testid="cert-auto-sync-toggle"
                          @update:model-value="(v) => emit('toggle-auto-sync', row, Boolean(v))"
                        />
                        <span>{{ t('agents.modals.cloudflare.autoSyncNewWorkersShort') }}</span>
                      </label>
                    </div>
                  </td>

                  <td class="py-3 px-4 align-middle text-right whitespace-nowrap">
                    <div v-if="row.kind !== 'worker'" class="inline-flex items-center gap-1.5">
                      <button
                        :disabled="busyCertDomain === row.domain"
                        class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors disabled:opacity-50 cursor-pointer"
                        type="button"
                        @click="emit('push-cert', row.rawManagedCert)"
                      >
                        <Send class="h-3 w-3" />
                        {{ t('agents.modals.cloudflare.pushToWorkers') }}
                      </button>

                      <MoreActionsMenu menu-width-class="w-36" trigger-class="h-7 w-7 border-line">
                        <template #menu>
                          <DropdownMenuItem
                            v-if="row.kind === 'dns'"
                            :disabled="busyCertDomain === row.domain"
                            @select="emit('renew-cert', row.domain)"
                          >
                            <RefreshCw class="h-3.5 w-3.5" />
                            {{
                              busyCertDomain === row.domain
                                ? t('agents.modals.cloudflare.renewingCert')
                                : t('agents.modals.cloudflare.renewAction')
                            }}
                          </DropdownMenuItem>
                          <DropdownMenuItem v-if="row.kind === 'custom'" @select="emit('replace-cert', row.domain)">
                            <Upload class="h-3.5 w-3.5" />
                            {{ t('agents.modals.cloudflare.replaceAction') }}
                          </DropdownMenuItem>
                          <DropdownMenuItem
                            :disabled="busyCertDomain === row.domain || row.usedByPanelTls"
                            :title="
                              row.usedByPanelTls ? t('agents.modals.cloudflare.usedByPanelTlsDeleteHint') : undefined
                            "
                            variant="destructive"
                            @select="emit('delete-cert', row.domain)"
                          >
                            <Trash2 class="h-3.5 w-3.5" />
                            {{ t('agents.modals.cloudflare.deleteAction') }}
                          </DropdownMenuItem>
                        </template>
                      </MoreActionsMenu>
                    </div>

                    <button
                      v-else
                      :disabled="busyCertDomain === row.domain"
                      class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50 cursor-pointer"
                      type="button"
                      @click="emit('reissue-worker-cert', row)"
                    >
                      <RefreshCw :class="busyCertDomain === row.domain ? 'animate-spin' : ''" class="h-3 w-3" />
                      {{ t('agents.modals.cloudflare.reissueHttpAction') }}
                    </button>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
      </div>

      <!-- Mobile Cards -->
      <div class="md:hidden space-y-2.5">
        <div v-for="row in filteredCerts" :key="row.id" class="bezel-card">
          <div class="bezel-card-inner p-3.5 space-y-2.5">
            <div class="flex items-start justify-between gap-2">
              <div class="min-w-0 space-y-1">
                <div class="flex flex-wrap items-center gap-1.5">
                  <div class="font-mono font-semibold text-fg break-all">{{ row.domain }}</div>
                  <Badge v-if="row.usedByPanelTls" size="2xs" variant="warning">
                    {{ t('agents.modals.cloudflare.usedByPanelTlsBadge') }}
                  </Badge>
                </div>
                <div v-if="row.domains.length > 1" class="flex flex-wrap gap-1">
                  <Badge
                    v-for="san in row.domains.slice(1)"
                    :key="san"
                    class="bg-inset/60 font-mono"
                    size="2xs"
                    variant="default"
                  >
                    {{ san }}
                  </Badge>
                </div>
              </div>
              <span
                :class="getDaysBadgeClass(row.daysLeft)"
                class="px-2 py-0.5 rounded-sm text-[11px] shrink-0 tabular-nums"
              >
                {{ t('agents.modals.cloudflare.daysLeftBadge', { days: row.daysLeft }) }}
              </span>
            </div>

            <div class="flex flex-wrap items-center gap-1.5 text-[11px]">
              <span :class="getKindBadgeClass(row.kind)" class="px-2 py-0.5 rounded-sm">
                {{ getKindLabel(row.kind) }}
              </span>
              <Badge v-if="row.dnsProviderName" class="bg-inset/60" size="2xs" variant="default">
                {{ row.dnsProviderName }}
              </Badge>
              <Badge
                v-if="formatCertKeyType(row.keyType)"
                class="bg-inset/60 font-mono"
                data-testid="cert-key-type-badge"
                size="2xs"
                variant="default"
              >
                {{ formatCertKeyType(row.keyType) }}
              </Badge>
            </div>

            <div class="flex flex-wrap items-center gap-x-1.5 gap-y-0.5 text-[11px] text-fg-muted">
              <span :title="row.issuer || undefined">
                {{ formatCertIssuer(row.issuer) || t('agents.modals.cloudflare.unknownIssuer') }}
              </span>
              <template v-if="row.kind !== 'dns'">
                <span aria-hidden="true" class="text-fg-subtle">·</span>
                <span class="text-fg-subtle">
                  {{
                    row.autoRenew
                      ? t('agents.modals.cloudflare.autoRenewOn')
                      : t('agents.modals.cloudflare.autoRenewOff')
                  }}
                </span>
              </template>
              <template v-if="row.notAfter">
                <span aria-hidden="true" class="text-fg-subtle">·</span>
                <span class="font-mono text-fg-subtle tabular-nums">{{ formatExpiryDate(row.notAfter) }}</span>
              </template>
            </div>

            <div class="flex flex-wrap items-center justify-between gap-2">
              <div v-if="row.targetWorkerIds.length > 0" class="flex flex-wrap items-center gap-1">
                <span
                  v-for="wid in row.targetWorkerIds"
                  :key="wid"
                  class="px-1.5 py-0.5 rounded-sm border border-line bg-inset/60 text-fg text-[11px]"
                >
                  {{ workerNameById(wid) }}
                </span>
              </div>
              <span v-else class="text-xs text-fg-subtle">{{ t('agents.modals.cloudflare.noWorkersBound') }}</span>

              <div v-if="row.kind !== 'worker'" class="flex flex-wrap items-center gap-3">
                <label
                  v-if="row.kind === 'dns'"
                  class="inline-flex items-center gap-1.5 text-[11px] text-fg-muted cursor-pointer select-none"
                >
                  <Switch
                    :disabled="busyCertDomain === row.domain"
                    :model-value="row.autoRenew"
                    @update:model-value="(v) => emit('toggle-auto-renew', row, Boolean(v))"
                  />
                  <span>{{ t('agents.modals.cloudflare.autoRenewShort') }}</span>
                </label>
                <label
                  :title="t('agents.modals.cloudflare.autoSyncNewWorkersLabel')"
                  class="inline-flex items-center gap-1.5 text-[11px] text-fg-muted cursor-pointer select-none"
                >
                  <Switch
                    :disabled="busyCertDomain === row.domain"
                    :model-value="row.autoSyncNewWorkers"
                    @update:model-value="(v) => emit('toggle-auto-sync', row, Boolean(v))"
                  />
                  <span>{{ t('agents.modals.cloudflare.autoSyncNewWorkersShort') }}</span>
                </label>
              </div>
            </div>

            <div v-if="row.lastError" class="callout-warning text-[11px]">
              {{ t('agents.modals.cloudflare.lastErrorLabel') }}: {{ row.lastError }}
            </div>
          </div>

          <div class="bezel-card-tray flex-wrap justify-end gap-2">
            <template v-if="row.kind !== 'worker'">
              <button
                :disabled="busyCertDomain === row.domain"
                class="inline-flex h-7 px-2.5 items-center justify-center gap-1 rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors disabled:opacity-50 cursor-pointer"
                type="button"
                @click="emit('push-cert', row.rawManagedCert)"
              >
                <Send class="h-3 w-3" />
                {{ t('agents.modals.cloudflare.pushToWorkers') }}
              </button>
              <button
                v-if="row.kind === 'dns'"
                :disabled="busyCertDomain === row.domain"
                class="inline-flex h-7 px-2.5 items-center justify-center gap-1 rounded-md border border-line bg-card-inner text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50 cursor-pointer"
                type="button"
                @click="emit('renew-cert', row.domain)"
              >
                {{ t('agents.modals.cloudflare.renewAction') }}
              </button>
              <button
                v-else
                class="inline-flex h-7 px-2.5 items-center justify-center gap-1 rounded-md border border-line bg-card-inner text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors cursor-pointer"
                type="button"
                @click="emit('replace-cert', row.domain)"
              >
                {{ t('agents.modals.cloudflare.replaceAction') }}
              </button>
              <button
                :disabled="busyCertDomain === row.domain || row.usedByPanelTls"
                :title="row.usedByPanelTls ? t('agents.modals.cloudflare.usedByPanelTlsDeleteHint') : undefined"
                class="inline-flex h-7 px-2.5 items-center justify-center gap-1 rounded-md border border-line bg-card-inner text-xs font-medium text-status-danger hover:border-status-danger-border hover:bg-status-danger-bg transition-colors disabled:opacity-50 cursor-pointer"
                type="button"
                @click="emit('delete-cert', row.domain)"
              >
                {{ t('agents.modals.cloudflare.deleteAction') }}
              </button>
            </template>
            <button
              v-else
              :disabled="busyCertDomain === row.domain"
              class="inline-flex h-7 px-2.5 items-center justify-center gap-1 rounded-md border border-line bg-card-inner text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50 cursor-pointer"
              type="button"
              @click="emit('reissue-worker-cert', row)"
            >
              {{ t('agents.modals.cloudflare.reissueHttpAction') }}
            </button>
          </div>
        </div>
      </div>
    </template>
  </div>
</template>

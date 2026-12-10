<script lang="ts" setup>
import { computed, ref, watch } from 'vue';
import { useI18n } from '@/i18n/index.js';
import { useVirtualList } from '@/composables/useVirtualList.js';
import {
  Check,
  Copy,
  Layers,
  Link2,
  Minus,
  Pencil,
  Plus,
  QrCode,
  RotateCcw,
  Search,
  Share2,
  Trash2,
  Users,
  UserX,
  X,
} from '@lucide/vue';
import { formatBytes } from '@/core/utils/format-utils.js';
import {
  batchAgentUsers,
  deleteAgentUser,
  kickAgentUser,
  resetAgentUserTraffic,
  toggleAgentUser,
} from '@/lib/agent-api.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import MoreActionsMenu from '@/components/shared/MoreActionsMenu.vue';
import { getExpiryBadge, getUsagePercent, isClientExpired, isQuotaExceeded } from './constants.js';
import type { InboundSpec, UserInboundLink, UserSpec, WorkerInfo } from './types.js';

const props = withDefaults(
  defineProps<{
    users: UserSpec[];
    inbounds: InboundSpec[];
    workers: WorkerInfo[];
    filterInboundId?: string;
    boundProfileMap?: Record<string, { id: string; name: string; linkId?: string }>;
  }>(),
  {
    filterInboundId: '',
    boundProfileMap: () => ({}),
  },
);

const emit = defineEmits<{
  create: [];
  edit: [user: UserSpec];
  'edit-inbounds': [user: UserSpec];
  'user-qr': [user: UserSpec, link: UserInboundLink];
  'open-subscription': [user: UserSpec];
  'clear-inbound-filter': [];
  refresh: [];
  flash: [message: string, isError?: boolean];
}>();

const searchQuery = ref('');
const statusFilter = ref<'all' | 'active' | 'disabled' | 'expired' | 'quota'>('all');
const linksModalUserId = ref('');
const selectedIds = ref<string[]>([]);
const togglingUserId = ref('');
const batchBusy = ref(false);

const { t } = useI18n();
const linksModalUser = computed(() => props.users.find((u) => u.id === linksModalUserId.value) || null);

const STATUS_FILTER_OPTIONS = computed(() => [
  { value: 'all', label: t('agents.users.statusAll') },
  { value: 'active', label: t('agents.users.statusActive') },
  { value: 'disabled', label: t('agents.users.statusDisabled') },
  { value: 'expired', label: t('agents.users.statusExpired') },
  { value: 'quota', label: t('agents.users.statusQuota') },
]);

const activeFilterInbound = computed(() => {
  if (!props.filterInboundId) return null;
  return props.inbounds.find((ib) => ib.id === props.filterInboundId) || null;
});

const workerById = computed(() => new Map(props.workers.map((w) => [w.id, w])));

function workerNameById(workerId: string): string {
  return workerById.value.get(workerId)?.name || workerId;
}

const filteredUsers = computed(() => {
  const q = searchQuery.value.trim().toLowerCase();
  return props.users.filter((u) => {
    if (props.filterInboundId) {
      const hasEffective = (u.links || []).some((l) => l.inboundId === props.filterInboundId);
      const hasManual = (u.inboundIds || []).includes(props.filterInboundId);
      if (!hasEffective && !hasManual) return false;
    }
    if (q) {
      const hay = `${u.email} ${u.note || ''}`.toLowerCase();
      if (!hay.includes(q)) return false;
    }
    if (statusFilter.value === 'active') {
      return u.enable && !isClientExpired(u) && !isQuotaExceeded(u);
    }
    if (statusFilter.value === 'disabled') {
      return !u.enable && !isClientExpired(u) && !isQuotaExceeded(u);
    }
    if (statusFilter.value === 'expired') {
      return isClientExpired(u);
    }
    if (statusFilter.value === 'quota') {
      return isQuotaExceeded(u);
    }
    return true;
  });
});

const selectedIdSet = computed(() => new Set(selectedIds.value));

const {
  containerRef,
  isVirtualized,
  visibleItems: visibleUsers,
  topSpacerHeight,
  bottomSpacerHeight,
  handleScroll,
} = useVirtualList({
  items: filteredUsers,
  itemHeight: 60,
  overscan: 8,
  threshold: 50,
});

watch([searchQuery, statusFilter, () => props.filterInboundId], () => {
  if (containerRef.value) {
    containerRef.value.scrollTop = 0;
  }
  handleScroll();
});

watch(
  () => props.users,
  (list) => {
    const valid = new Set(list.map((u) => u.id));
    selectedIds.value = selectedIds.value.filter((id) => valid.has(id));
  },
);

const allSelected = computed(
  () => filteredUsers.value.length > 0 && filteredUsers.value.every((u) => selectedIdSet.value.has(u.id)),
);
const someSelected = computed(
  () => filteredUsers.value.some((u) => selectedIdSet.value.has(u.id)) && !allSelected.value,
);

function toggleSelectAll() {
  if (allSelected.value) {
    const visibleSet = new Set(filteredUsers.value.map((u) => u.id));
    selectedIds.value = selectedIds.value.filter((id) => !visibleSet.has(id));
  } else {
    const next = new Set(selectedIds.value);
    for (const u of filteredUsers.value) next.add(u.id);
    selectedIds.value = Array.from(next);
  }
}

function toggleSelectId(id: string) {
  if (selectedIdSet.value.has(id)) {
    selectedIds.value = selectedIds.value.filter((x) => x !== id);
  } else {
    selectedIds.value = [...selectedIds.value, id];
  }
}

function openLinksModal(user: UserSpec) {
  linksModalUserId.value = user.id;
}

async function toggleUserEnable(user: UserSpec) {
  togglingUserId.value = user.id;
  try {
    const nextEnabled = !user.enable;
    const res = await toggleAgentUser<{ success: boolean; error?: string }>(user.id, nextEnabled);
    if (res.success) {
      emit(
        'flash',
        t('agents.users.toggleSuccess', {
          email: user.email,
          action: nextEnabled ? t('agents.users.actionEnable') : t('agents.users.actionDisable'),
        }),
      );
      emit('refresh');
    } else {
      emit('flash', res.error || t('agents.users.toggleFailed'), true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    togglingUserId.value = '';
  }
}

const kickingUserId = ref('');

async function kickUser(user: UserSpec, disable = false) {
  kickingUserId.value = user.id;
  try {
    const res = await kickAgentUser<{ success: boolean; kickedWorkers?: number; error?: string }>(user.id, { disable });
    if (!res.success) {
      emit('flash', res.error || t('agents.users.kickFailed'), true);
      return;
    }
    emit(
      'flash',
      disable
        ? t('agents.users.kickDisabledSuccess', { email: user.email })
        : t('agents.users.kickSuccess', { email: user.email, count: res.kickedWorkers ?? 0 }),
    );
    emit('refresh');
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    kickingUserId.value = '';
  }
}

async function resetUserTraffic(user: UserSpec) {
  try {
    const reEnable = isQuotaExceeded(user) && !isClientExpired(user);
    const res = await resetAgentUserTraffic<{ success: boolean; error?: string }>(user.id, { reEnable });
    if (!res.success) {
      emit('flash', res.error || t('agents.users.resetTrafficFailed'), true);
      return;
    }
    emit(
      'flash',
      reEnable
        ? t('agents.users.resetTrafficReEnabled', { email: user.email })
        : t('agents.users.resetTrafficSuccess', { email: user.email }),
    );
    emit('refresh');
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  }
}

async function deleteUser(user: UserSpec) {
  try {
    const res = await deleteAgentUser<{ success: boolean; error?: string }>(user.id);
    if (!res.success) {
      emit('flash', res.error || t('agents.users.deleteFailed'), true);
      return;
    }
    emit('flash', t('agents.users.deleteSuccess', { email: user.email }));
    emit('refresh');
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  }
}

async function runBatchAction(action: 'enable' | 'disable' | 'reset-traffic' | 'delete') {
  if (selectedIds.value.length === 0 || batchBusy.value) return;
  batchBusy.value = true;
  try {
    const res = await batchAgentUsers<{
      success: boolean;
      updatedUsers?: UserSpec[];
      deletedIds?: string[];
      error?: string;
    }>({ action, ids: selectedIds.value });
    if (!res.success) {
      emit('flash', res.error || t('agents.users.batchFailed'), true);
      return;
    }
    const okCount = action === 'delete' ? (res.deletedIds?.length ?? 0) : (res.updatedUsers?.length ?? 0);
    const labelMap: Record<typeof action, string> = {
      enable: t('agents.users.actionEnable'),
      disable: t('agents.users.actionDisable'),
      'reset-traffic': t('agents.users.actionResetTraffic'),
      delete: t('agents.users.actionDelete'),
    };
    emit('flash', t('agents.users.batchSuccess', { action: labelMap[action], count: okCount }));
    selectedIds.value = [];
    emit('refresh');
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    batchBusy.value = false;
  }
}

async function copyShareLink(link?: string) {
  if (!link) return;
  const ok = await copyTextToClipboard(link);
  emit('flash', ok ? t('agents.users.copySuccess') : t('agents.users.copyFailed'), !ok);
}

async function copyAllLinks(user: UserSpec) {
  const links = (user.links || []).map((l) => l.shareLink?.trim()).filter((s): s is string => Boolean(s));
  if (links.length === 0) {
    emit('flash', t('agents.users.noLinksToCopy'), true);
    return;
  }
  const ok = await copyTextToClipboard(links.join('\n'));
  emit('flash', ok ? t('agents.users.copyAllSuccess', { count: links.length }) : t('agents.users.copyFailed'), !ok);
}
</script>

<template>
  <div class="space-y-4">
    <!-- Top Filter + Action Bar Card -->
    <div class="rounded-md border border-line bg-surface card-shadow p-3.5 sm:p-4">
      <div
        class="flex flex-col sm:flex-row sm:flex-wrap sm:items-center sm:justify-between gap-2.5"
        data-testid="user-toolbar"
      >
        <div class="flex flex-col sm:flex-row sm:flex-wrap sm:items-center gap-2 sm:flex-1 sm:min-w-0">
          <div class="relative w-full sm:w-60">
            <Search class="h-3.5 w-3.5 text-fg-muted absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
            <input
              v-model="searchQuery"
              :placeholder="t('agents.users.searchPlaceholder')"
              class="w-full h-8 pl-8 pr-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
              type="text"
            />
          </div>
          <div class="flex flex-wrap items-center gap-2">
            <div class="min-w-0 flex-1 sm:flex-none sm:w-32 sm:shrink-0">
              <Select
                :model-value="statusFilter"
                @update:model-value="
                  (val) => {
                    statusFilter = String(val) as typeof statusFilter;
                  }
                "
              >
                <SelectTrigger :aria-label="t('agents.users.filterStatusAria')" size="sm">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem v-for="opt in STATUS_FILTER_OPTIONS" :key="opt.value" :value="opt.value">
                    {{ opt.label }}
                  </SelectItem>
                </SelectContent>
              </Select>
            </div>
            <div
              v-if="filterInboundId"
              class="inline-flex h-8 max-w-full min-w-0 items-center gap-1.5 rounded-md border border-line-strong bg-inset px-2.5 text-xs text-fg"
            >
              <span class="text-fg-muted shrink-0">{{ t('agents.users.inboundFilterLabel') }}</span>
              <span class="font-medium truncate">
                {{
                  activeFilterInbound
                    ? `${workerNameById(activeFilterInbound.workerId)} / ${activeFilterInbound.remark}`
                    : filterInboundId
                }}
              </span>
              <button
                :aria-label="t('agents.users.clearInboundFilterAria')"
                class="text-fg-muted hover:text-fg transition-colors shrink-0"
                type="button"
                @click="emit('clear-inbound-filter')"
              >
                <X class="h-3.5 w-3.5" />
              </button>
            </div>
          </div>
        </div>

        <button
          class="inline-flex h-8 px-3 w-full sm:w-auto sm:shrink-0 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors"
          type="button"
          @click="emit('create')"
        >
          <Plus class="h-3.5 w-3.5" />
          {{ t('agents.users.createUser') }}
        </button>
      </div>
    </div>

    <!-- Empty State -->
    <div
      v-if="filteredUsers.length === 0"
      class="py-12 px-4 flex flex-col items-center justify-center text-center gap-3 rounded-md border border-line bg-surface card-shadow"
    >
      <div class="h-10 w-10 rounded-full border border-line bg-inset flex items-center justify-center text-fg-muted">
        <Users class="h-5 w-5" />
      </div>
      <div class="space-y-1 max-w-md">
        <p class="text-sm font-medium text-fg">
          {{ users.length === 0 ? t('agents.users.emptyNoUsers') : t('agents.users.emptyNoMatch') }}
        </p>
        <p class="text-xs text-fg-muted leading-relaxed">
          {{ users.length === 0 ? t('agents.users.emptyNoUsersDesc') : t('agents.users.emptyNoMatchDesc') }}
        </p>
      </div>
      <button
        v-if="users.length === 0"
        class="inline-flex h-8 px-3.5 items-center gap-1.5 rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors"
        type="button"
        @click="emit('create')"
      >
        <Plus class="h-3.5 w-3.5" />
        {{ t('agents.users.createFirstUser') }}
      </button>
    </div>

    <div v-else class="rounded-md border border-line bg-surface card-shadow overflow-hidden">
      <!-- Contextual Batch Toolbar -->
      <div
        v-if="selectedIds.length > 0"
        class="flex flex-wrap items-center justify-between gap-2 border-b border-line bg-inset/70 px-3.5 py-2 text-xs"
      >
        <span class="font-medium text-fg">{{ t('agents.users.selectedCount', { count: selectedIds.length }) }}</span>
        <div class="flex flex-wrap items-center gap-1.5">
          <button
            :disabled="batchBusy"
            class="inline-flex h-7 px-2.5 items-center justify-center rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50"
            type="button"
            @click="runBatchAction('enable')"
          >
            {{ t('agents.users.batchEnable') }}
          </button>
          <button
            :disabled="batchBusy"
            class="inline-flex h-7 px-2.5 items-center justify-center rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50"
            type="button"
            @click="runBatchAction('disable')"
          >
            {{ t('agents.users.batchDisable') }}
          </button>
          <button
            :disabled="batchBusy"
            class="inline-flex h-7 px-2.5 items-center justify-center rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50"
            type="button"
            @click="runBatchAction('reset-traffic')"
          >
            {{ t('agents.users.batchResetTraffic') }}
          </button>
          <button
            :disabled="batchBusy"
            class="inline-flex h-7 px-2.5 items-center justify-center rounded-md border border-line bg-transparent text-xs font-medium text-status-danger hover:border-status-danger-border hover:bg-status-danger-bg transition-colors disabled:opacity-50"
            type="button"
            @click="runBatchAction('delete')"
          >
            {{ t('agents.users.batchDelete') }}
          </button>
          <button
            class="inline-flex h-7 px-2 items-center justify-center rounded-md text-xs text-fg-muted hover:text-fg transition-colors"
            type="button"
            @click="selectedIds = []"
          >
            {{ t('agents.users.clearSelection') }}
          </button>
        </div>
      </div>

      <!-- Global Users Table -->
      <div
        ref="containerRef"
        :class="isVirtualized ? 'max-h-160 overflow-auto contain-[layout_paint]' : 'overflow-x-auto'"
        data-testid="user-table-scroll-container"
        @scroll="handleScroll"
      >
        <table class="w-full text-left text-xs border-collapse">
          <thead :class="isVirtualized ? 'sticky top-0 z-10 bg-inset shadow-[inset_0_-1px_0_var(--line)]' : ''">
            <tr class="border-b border-line bg-inset/60 text-[11px] text-fg-muted">
              <th class="w-10 py-2.5 px-3 font-medium whitespace-nowrap">
                <button
                  :aria-checked="allSelected ? 'true' : someSelected ? 'mixed' : 'false'"
                  :aria-label="t('agents.users.selectAllAria')"
                  :class="
                    allSelected || someSelected
                      ? 'border-accent bg-accent text-accent-fg'
                      : 'border-line-strong bg-inset hover:border-fg-muted'
                  "
                  class="inline-flex h-4 w-4 items-center justify-center rounded-md border align-middle transition-colors"
                  role="checkbox"
                  type="button"
                  @click="toggleSelectAll"
                >
                  <Check v-if="allSelected" class="h-3 w-3 stroke-[2.5]" />
                  <Minus v-else-if="someSelected" class="h-3 w-3 stroke-[2.5]" />
                </button>
              </th>
              <th class="py-2.5 px-3 font-medium">{{ t('agents.users.colUser') }}</th>
              <th class="py-2.5 px-3 font-medium whitespace-nowrap">{{ t('agents.users.colInbounds') }}</th>
              <th class="py-2.5 px-3 font-medium min-w-50">{{ t('agents.users.colQuota') }}</th>
              <th class="py-2.5 px-3 font-medium whitespace-nowrap">{{ t('agents.users.colExpiry') }}</th>
              <th class="py-2.5 px-3 font-medium whitespace-nowrap">{{ t('agents.users.colSubSync') }}</th>
              <th class="w-16 py-2.5 px-3 font-medium whitespace-nowrap">{{ t('agents.users.colEnabled') }}</th>
              <th class="py-2.5 px-3 font-medium text-right whitespace-nowrap">{{ t('agents.users.colActions') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="topSpacerHeight > 0" aria-hidden="true" class="border-0">
              <td :style="{ height: `${topSpacerHeight}px` }" class="p-0 border-0" colspan="8"></td>
            </tr>
            <tr
              v-for="u in visibleUsers"
              :key="u.id"
              :class="u.enable ? '' : 'opacity-70'"
              class="border-b border-line/60 last:border-b-0 hover:bg-hover/40 transition-colors"
            >
              <td class="py-2.5 px-3 whitespace-nowrap">
                <button
                  :aria-checked="selectedIdSet.has(u.id) ? 'true' : 'false'"
                  :aria-label="t('agents.users.selectRowAria', { email: u.email })"
                  :class="
                    selectedIdSet.has(u.id)
                      ? 'border-accent bg-accent text-accent-fg'
                      : 'border-line-strong bg-inset hover:border-fg-muted'
                  "
                  class="inline-flex h-4 w-4 items-center justify-center rounded-md border align-middle transition-colors"
                  role="checkbox"
                  type="button"
                  @click="toggleSelectId(u.id)"
                >
                  <Check v-if="selectedIdSet.has(u.id)" class="h-3 w-3 stroke-[2.5]" />
                </button>
              </td>

              <td class="py-2.5 px-3 min-w-40">
                <div class="flex flex-col gap-0.5">
                  <div class="inline-flex items-center gap-1.5 flex-wrap">
                    <button
                      :title="t('agents.users.viewLinksTip')"
                      class="font-semibold text-fg hover:underline text-left"
                      type="button"
                      @click="openLinksModal(u)"
                    >
                      {{ u.email }}
                    </button>
                    <span
                      v-if="isQuotaExceeded(u) || isClientExpired(u)"
                      class="inline-flex items-center px-1.5 py-0.5 rounded border text-[10px] font-medium bg-status-danger-bg text-status-danger border-status-danger-border"
                    >
                      {{ isQuotaExceeded(u) ? t('agents.users.statusQuota') : t('agents.users.statusExpired') }}
                    </span>
                    <span
                      v-if="u.online"
                      :title="
                        (u.onlineWorkers || []).length > 0
                          ? t('agents.users.activeWorkersTip', { hosts: (u.onlineWorkers || []).join(', ') })
                          : t('agents.users.onlineNowTip')
                      "
                      class="inline-flex items-center gap-1 px-1.5 py-0.5 rounded border border-status-success-border bg-status-success-bg text-status-success text-[10px] font-medium"
                    >
                      <span class="h-1.5 w-1.5 rounded-full bg-emerald-500 animate-pulse" />
                      {{ t('agents.users.onlineBadge')
                      }}{{ (u.onlineWorkers || []).length > 1 ? ` · ${u.onlineWorkers?.length}` : '' }}
                    </span>
                    <span
                      v-if="(u.onlineIps || []).length > 0"
                      :title="
                        t('agents.users.onlineIpsTip', {
                          count: u.onlineIps!.length,
                          ips: u.onlineIps!.join(', '),
                        })
                      "
                      class="px-1.5 py-0.5 rounded border border-sky-500/30 bg-sky-500/10 text-sky-400 font-mono text-[10px]"
                      data-testid="user-online-ips-badge"
                    >
                      {{ u.onlineIps!.length }} IP
                    </span>
                    <span
                      v-if="(u.maxOnlineIps || 0) > 0"
                      :title="
                        u.maxIpAction === 'disable'
                          ? t('agents.users.maxIpDisableTip', { count: u.maxOnlineIps })
                          : t('agents.users.maxIpTip', { count: u.maxOnlineIps })
                      "
                      class="px-1.5 py-0.5 rounded border border-line bg-hover text-fg-muted font-mono text-[10px]"
                    >
                      ≤ {{ u.maxOnlineIps }} IP{{ u.maxIpAction === 'disable' ? ' · 停用' : '' }}
                    </span>
                  </div>
                  <span v-if="u.note" class="text-[11px] text-fg-muted truncate max-w-60">
                    {{ u.note }}
                  </span>
                  <button
                    v-if="boundProfileMap?.[u.id]"
                    :title="t('agents.users.dedicatedSubTip')"
                    class="inline-flex w-fit items-center gap-1 rounded border border-sky-500/30 bg-sky-500/10 px-1.5 py-0.5 text-[10px] font-medium text-sky-400 hover:bg-sky-500/20 transition-colors"
                    data-testid="user-bound-profile-badge"
                    type="button"
                    @click="emit('open-subscription', u)"
                  >
                    <Share2 class="h-2.5 w-2.5" />
                    {{ t('agents.users.dedicatedSubBoundBadge', { name: boundProfileMap[u.id].name }) }}
                  </button>
                </div>
              </td>

              <td class="py-2.5 px-3 whitespace-nowrap">
                <button
                  :title="t('agents.users.editScopeTip')"
                  class="inline-flex items-center gap-1.5 px-2 py-0.5 rounded-md border border-line bg-inset/60 text-xs font-mono text-fg hover:border-line-strong hover:bg-hover transition-colors"
                  type="button"
                  @click="emit('edit-inbounds', u)"
                >
                  <Layers class="h-3 w-3 text-fg-muted" />
                  <span>
                    {{
                      u.inboundScope === 'all'
                        ? t('agents.users.scopeAll', { count: (u.links || []).length })
                        : u.inboundScope === 'workers'
                          ? t('agents.users.scopeWorkers', { count: (u.links || []).length })
                          : u.inboundScope === 'protocols'
                            ? t('agents.users.scopeProtocols', { count: (u.links || []).length })
                            : t('agents.users.scopeManual', { count: (u.links || []).length })
                    }}
                  </span>
                </button>
              </td>

              <td class="py-2.5 px-3">
                <div class="flex items-center justify-between gap-2 text-[11px] font-mono tabular-nums">
                  <span class="whitespace-nowrap">
                    <span class="text-fg-muted mr-1">↑</span><span class="text-fg">{{ formatBytes(u.up || 0) }}</span>
                    <span class="text-fg-subtle mx-1.5">/</span>
                    <span class="text-fg-muted mr-1">↓</span><span class="text-fg">{{ formatBytes(u.down || 0) }}</span>
                  </span>
                  <span class="text-fg-muted">
                    {{
                      u.totalGB > 0
                        ? `${formatBytes((u.up || 0) + (u.down || 0))} / ${formatBytes(u.totalGB)}`
                        : t('agents.users.totalUnlimited', { bytes: formatBytes((u.up || 0) + (u.down || 0)) })
                    }}
                  </span>
                </div>
                <div v-if="u.totalGB > 0" class="mt-1 h-1.5 w-full rounded-full bg-line overflow-hidden">
                  <div
                    :class="
                      getUsagePercent(u) >= 100
                        ? 'bg-rose-500'
                        : getUsagePercent(u) >= 80
                          ? 'bg-amber-500'
                          : 'bg-emerald-500'
                    "
                    :style="{ width: `${getUsagePercent(u)}%` }"
                    class="h-full rounded-full transition-all"
                  />
                </div>
                <div v-if="(u.resetDay || 0) > 0" class="mt-1 text-[10px] text-fg-muted font-mono">
                  {{ t('agents.users.resetDayMonthly', { day: u.resetDay }) }}
                </div>
              </td>

              <td class="py-2.5 px-3 whitespace-nowrap">
                <span
                  :class="getExpiryBadge(u.expiryTime).cls"
                  :title="u.expiryTime > 0 ? new Date(u.expiryTime).toLocaleString() : t('agents.users.neverExpires')"
                  class="px-2 py-0.5 rounded-md text-[11px]"
                >
                  {{ getExpiryBadge(u.expiryTime).label }}
                </span>
              </td>

              <td class="py-2.5 px-3 whitespace-nowrap">
                <span :class="u.subSync ? 'text-fg font-medium' : 'text-fg-muted'">
                  {{ u.subSync ? t('agents.users.subSyncOn') : t('agents.users.subSyncOff') }}
                </span>
              </td>

              <td class="py-2.5 px-3 whitespace-nowrap align-middle">
                <div class="flex items-center h-7">
                  <Switch
                    :aria-label="t('agents.users.toggleAria', { email: u.email })"
                    :disabled="togglingUserId === u.id"
                    :model-value="u.enable"
                    @update:model-value="toggleUserEnable(u)"
                  />
                </div>
              </td>

              <td class="py-2.5 px-3 text-right whitespace-nowrap">
                <div class="inline-flex items-center justify-end gap-1.5">
                  <button
                    :title="t('agents.users.dedicatedSubTip')"
                    class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
                    data-testid="user-dedicated-sub-btn"
                    type="button"
                    @click="emit('open-subscription', u)"
                  >
                    <Share2 class="h-3 w-3" />
                    {{ t('agents.users.dedicatedSubBtn') }}
                  </button>
                  <button
                    :title="t('agents.users.viewLinksTip')"
                    class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
                    type="button"
                    @click="openLinksModal(u)"
                  >
                    <Link2 class="h-3 w-3" />
                    {{ t('agents.users.linksBtn') }}
                  </button>
                  <button
                    class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
                    type="button"
                    @click="emit('edit', u)"
                  >
                    <Pencil class="h-3 w-3" />
                    {{ t('agents.users.edit') }}
                  </button>
                  <MoreActionsMenu
                    :aria-label="t('agents.users.moreActionsAria', { email: u.email })"
                    menu-width-class="w-44"
                    trigger-class="h-7 w-7 border-line"
                  >
                    <template #menu="{ close }">
                      <button
                        class="more-menu-item"
                        type="button"
                        @click="
                          close();
                          copyAllLinks(u);
                        "
                      >
                        <Copy />
                        {{ t('agents.users.copyAllLinks') }}
                      </button>
                      <button
                        class="more-menu-item"
                        type="button"
                        @click="
                          close();
                          resetUserTraffic(u);
                        "
                      >
                        <RotateCcw />
                        {{ t('agents.users.resetUserTraffic') }}
                      </button>
                      <button
                        :disabled="kickingUserId === u.id"
                        class="more-menu-item"
                        data-testid="user-kick-btn"
                        type="button"
                        @click="
                          close();
                          kickUser(u, false);
                        "
                      >
                        <UserX />
                        {{ t('agents.users.kickBtn') }}
                      </button>
                      <button
                        :disabled="kickingUserId === u.id"
                        class="more-menu-item"
                        type="button"
                        @click="
                          close();
                          kickUser(u, true);
                        "
                      >
                        <UserX />
                        {{ t('agents.users.kickDisableBtn') }}
                      </button>
                      <div class="more-menu-separator" />
                      <button
                        class="more-menu-item more-menu-item-destructive"
                        type="button"
                        @click="
                          close();
                          deleteUser(u);
                        "
                      >
                        <Trash2 />
                        {{ t('agents.users.deleteUser') }}
                      </button>
                    </template>
                  </MoreActionsMenu>
                </div>
              </td>
            </tr>
            <tr v-if="bottomSpacerHeight > 0" aria-hidden="true" class="border-0">
              <td :style="{ height: `${bottomSpacerHeight}px` }" class="p-0 border-0" colspan="8"></td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <!-- User Authorized Inbounds & Share Links Modal -->
    <Dialog
      :open="Boolean(linksModalUser)"
      @update:open="
        (val) => {
          if (!val) linksModalUserId = '';
        }
      "
    >
      <DialogContent :aria-describedby="undefined" size="2xl">
        <DialogHeader>
          <div v-if="linksModalUser" class="flex flex-wrap items-center justify-between gap-2.5 pr-1">
            <div class="min-w-0">
              <div class="flex items-center gap-2 flex-wrap">
                <DialogTitle class="truncate">{{ linksModalUser.email }}</DialogTitle>
                <span
                  :class="
                    isQuotaExceeded(linksModalUser) || isClientExpired(linksModalUser)
                      ? 'bg-status-danger-bg text-status-danger border-status-danger-border'
                      : linksModalUser.enable
                        ? 'bg-status-success-bg text-status-success border-status-success-border'
                        : 'bg-hover text-fg-muted border-line'
                  "
                  class="inline-flex items-center px-2 py-0.5 rounded-md border text-[11px] font-medium"
                >
                  {{
                    isQuotaExceeded(linksModalUser)
                      ? t('agents.users.statusQuota')
                      : isClientExpired(linksModalUser)
                        ? t('agents.users.statusExpired')
                        : linksModalUser.enable
                          ? t('agents.users.statusActive')
                          : t('agents.users.statusDisabled')
                  }}
                </span>
              </div>
              <p class="text-xs text-fg-muted mt-0.5">
                {{ t('agents.users.authorizedCount', { count: (linksModalUser.links || []).length }) }}
                <span v-if="linksModalUser.note" class="ml-1.5">· {{ linksModalUser.note }}</span>
              </p>
            </div>
            <div class="flex items-center gap-2 shrink-0">
              <button
                class="inline-flex h-7 px-2.5 items-center gap-1 rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
                data-testid="links-modal-dedicated-sub-btn"
                type="button"
                @click="
                  const target = linksModalUser;
                  linksModalUserId = '';
                  emit('open-subscription', target);
                "
              >
                <Share2 class="h-3 w-3" />
                {{ t('agents.users.dedicatedSubBtn') }}
              </button>
              <button
                :disabled="(linksModalUser.links || []).length === 0"
                class="inline-flex h-7 px-2.5 items-center gap-1 rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors disabled:opacity-40 shrink-0"
                type="button"
                @click="copyAllLinks(linksModalUser)"
              >
                <Copy class="h-3 w-3" />
                {{ t('agents.users.copyAllLinks') }}
              </button>
            </div>
          </div>
          <DialogTitle v-else class="sr-only">{{ t('agents.users.linksModalFallbackTitle') }}</DialogTitle>
        </DialogHeader>

        <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
          <div v-if="linksModalUser">
            <div
              v-if="(linksModalUser.links || []).length === 0"
              class="modal-inset-surface rounded-md p-6 text-center space-y-2.5 text-xs text-fg-muted"
            >
              <p>{{ t('agents.users.noAuthorizedInbounds') }}</p>
              <button
                class="inline-flex h-8 px-3 items-center gap-1.5 rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors"
                type="button"
                @click="
                  const target = linksModalUser;
                  linksModalUserId = '';
                  emit('edit-inbounds', target);
                "
              >
                <Layers class="h-3.5 w-3.5" />
                {{ t('agents.users.assignInbounds') }}
              </button>
            </div>

            <div v-else class="rounded-md border border-line bg-elevated-card overflow-hidden">
              <div class="overflow-x-auto">
                <table class="w-full text-left text-xs border-collapse">
                  <thead>
                    <tr class="border-b border-line bg-inset/60 text-[11px] text-fg-muted">
                      <th class="py-2 px-3 font-medium">{{ t('agents.users.colHost') }}</th>
                      <th class="py-2 px-3 font-medium">{{ t('agents.users.colInboundName') }}</th>
                      <th class="py-2 px-3 font-medium">{{ t('agents.users.colProtocolPort') }}</th>
                      <th class="py-2 px-3 font-medium">{{ t('agents.users.colInboundStatus') }}</th>
                      <th class="py-2 px-3 font-medium text-right">{{ t('agents.users.colNodeLink') }}</th>
                    </tr>
                  </thead>
                  <tbody>
                    <tr
                      v-for="(link, idx) in linksModalUser.links || []"
                      :key="`${link.inboundId}-${link.hostOverrideId || 'primary'}-${idx}`"
                      class="border-b border-line/60 last:border-0 hover:bg-hover/40 transition-colors"
                    >
                      <td class="py-2 px-3 font-medium text-fg whitespace-nowrap">
                        {{ link.workerName }}
                      </td>
                      <td class="py-2 px-3 text-fg">
                        {{ link.remark }}
                      </td>
                      <td class="py-2 px-3 whitespace-nowrap font-mono">
                        <span class="px-1.5 py-0.5 rounded border border-line bg-hover text-fg uppercase text-[11px]">
                          {{ link.protocol }}
                        </span>
                        <span class="ml-1.5 text-fg-muted">:{{ link.port }}</span>
                      </td>
                      <td class="py-2 px-3 whitespace-nowrap">
                        <span
                          :class="
                            link.enabled
                              ? 'bg-status-success-bg text-status-success border-status-success-border'
                              : 'bg-hover text-fg-muted border-line'
                          "
                          class="inline-flex items-center px-2 py-0.5 rounded-md border text-[11px]"
                        >
                          {{ link.enabled ? t('agents.users.running') : t('agents.users.statusDisabled') }}
                        </span>
                      </td>
                      <td class="py-2 px-3 text-right whitespace-nowrap">
                        <div class="inline-flex items-center justify-end gap-1">
                          <button
                            v-if="link.shareLink"
                            :aria-label="t('agents.users.viewQrTip')"
                            :title="t('agents.users.viewQrTip')"
                            class="inline-flex h-7 w-7 items-center justify-center rounded-md border border-line bg-transparent text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
                            type="button"
                            @click="emit('user-qr', linksModalUser, link)"
                          >
                            <QrCode class="h-3.5 w-3.5" />
                          </button>
                          <button
                            :disabled="!link.shareLink"
                            class="inline-flex h-7 px-2.5 items-center justify-center gap-1 rounded-md border border-line bg-transparent text-xs text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-40"
                            type="button"
                            @click="copyShareLink(link.shareLink)"
                          >
                            <Copy class="h-3 w-3" />
                            {{ t('agents.users.copyLink') }}
                          </button>
                        </div>
                      </td>
                    </tr>
                  </tbody>
                </table>
              </div>
            </div>
          </div>
        </div>
        <DialogFooter>
          <Button type="button" variant="secondary" @click="linksModalUserId = ''"
            >{{ t('agents.users.close') }}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  </div>
</template>

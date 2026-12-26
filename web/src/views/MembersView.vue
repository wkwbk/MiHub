<script lang="ts" setup>
import { computed, defineAsyncComponent, inject, nextTick, onMounted, onUnmounted, reactive, ref } from 'vue';
import { routerKey } from 'vue-router';
import {
  Activity,
  ArrowRight,
  BarChart3,
  Copy,
  Link2,
  Loader2,
  Pencil,
  Plus,
  QrCode,
  RefreshCw,
  RotateCcw,
  Trash2,
  UserPlus,
  Users,
  WifiOff,
} from '@lucide/vue';
import PanelHeaderCard from '@/components/shared/PanelHeaderCard.vue';
import { FilterChip } from '@/components/ui/filter-chip/index.js';
import { Badge } from '@/components/ui/badge/index.js';
import { SearchInput } from '@/components/ui/search-input/index.js';
import type { ProfileConfig } from '@/core/types.js';
import type { InboundSpec, WorkerInfo } from '@/components/agents/types.js';
import {
  createMember,
  deleteMember,
  fetchMembers,
  fetchMemberTrafficHistory,
  kickMember,
  resetMemberTraffic,
  updateMember,
  type GlobalMemberBoundProfile,
  type GlobalMemberItem,
  type MemberTrafficHistoryResponse,
} from '@/lib/api/members.js';
import { fetchAgentInbounds, fetchAgentWorkers } from '@/lib/agent-api.js';
import { formatBytes } from '@/core/utils/format-utils.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import { normalizeSubPath } from '@/core/domain/reserved-paths.js';
import { buildPanelPath } from '@/utils/panel-path.js';
import { useDataStore } from '@/stores/useDataStore.js';
import { useSettingsStore } from '@/stores/useSettingsStore.js';
import { useAgentStore } from '@/stores/useAgentStore.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { useSwrCache } from '@/composables/useSwrCache.js';
import { useListPagination } from '@/composables/useListPagination.js';
import { useI18n } from '@/i18n/index.js';
import { QUERY_KEYS } from '@/lib/query-client.js';
import { scrollToPaginationStart } from '@/utils/scroll.js';
import { Button } from '@/components/ui/button/index.js';
import EmptyState from '@/components/ui/EmptyState.vue';
import PanelPagination from '@/components/shared/PanelPagination.vue';
import TrafficPair from '@/components/shared/TrafficPair.vue';
import { Checkbox } from '@/components/ui/checkbox/index.js';
import { Input } from '@/components/ui/input/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import {
  Dialog,
  DialogBody,
  DialogCloseButton,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogSection,
  DialogSubheader,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
import { ScrollArea } from '@/components/ui/scroll-area/index.js';
import { confirmAction } from '@/composables/useConfirm.js';
import MoreActionsMenu from '@/components/shared/MoreActionsMenu.vue';
import TabSkeleton from '@/components/ui/TabSkeleton.vue';
import { DropdownMenuItem, DropdownMenuSeparator } from '@/components/ui/dropdown-menu/index.js';

const QRCodeModal = defineAsyncComponent(() => import('@/components/modals/QRCodeModal.vue'));

const BYTES_PER_GB = 1024 ** 3;

const { t, locale } = useI18n();
const dataStore = useDataStore();
const settingsStore = useSettingsStore();
const agentStore = useAgentStore();
const { showToast } = useToastStore();
const router = inject(routerKey, null);

function goToProfiles() {
  if (router && typeof router.push === 'function') {
    void router.push({ path: buildPanelPath('/subscriptions'), query: { tab: 'profiles' } });
  }
}

interface MembersCacheSnapshot {
  items: GlobalMemberItem[];
  workers: WorkerInfo[];
  inbounds: InboundSpec[];
}

const membersSwr = useSwrCache<MembersCacheSnapshot>(QUERY_KEYS.members);
const initialMembersCache = membersSwr.read();
const hasLoaded = ref(Boolean(initialMembersCache));
const loading = ref(!initialMembersCache);
const busyId = ref('');
const items = ref<GlobalMemberItem[]>(initialMembersCache?.items ?? []);
const workers = ref<WorkerInfo[]>(initialMembersCache?.workers ?? []);
const inbounds = ref<InboundSpec[]>(initialMembersCache?.inbounds ?? []);

const searchQuery = ref('');
const statusFilter = ref<'all' | 'online' | 'disabled'>('all');

// Traffic history dialog state
const historyDialogOpen = ref(false);
const historyTargetMember = ref<GlobalMemberItem | null>(null);
const historyWindowHours = ref<number>(24);
const historyLoading = ref(false);
const historyCache = ref<Record<string, MemberTrafficHistoryResponse>>({});

// QR code modal state
const qrModalOpen = ref(false);
const qrTitle = ref('');
const qrUrl = ref('');

// Create / Edit user dialog
const memberDialogOpen = ref(false);
const editingMemberId = ref<string | null>(null);
const savingMember = ref(false);
const memberForm = reactive({
  profileIds: [] as string[],
  email: '',
  note: '',
  totalGBInput: 0,
  resetDay: 0,
  expiryDate: '',
  maxOnlineIps: 0,
  enable: true,
});

const profiles = computed<ProfileConfig[]>(() => (dataStore.profiles || []) as ProfileConfig[]);
const subPath = computed(() => normalizeSubPath(settingsStore.config?.profileToken || '', 'sub'));
const originBase = computed(() =>
  typeof window !== 'undefined' && window.location?.origin ? window.location.origin : 'https://your-domain',
);

const workerNameMap = computed(() => {
  const map = new Map<string, string>();
  for (const w of workers.value) map.set(w.id, w.name || w.id);
  return map;
});
const inboundNameMap = computed(() => {
  const map = new Map<string, string>();
  for (const ib of inbounds.value) map.set(ib.id, ib.remark || ib.tag || ib.id);
  return map;
});

const onlineCount = computed(() => items.value.filter((x) => x.member.online).length);
const disabledCount = computed(() => items.value.filter((x) => !x.member.enable).length);
const statusFilterTabs = computed(() => {
  const tabs: Array<{ id: 'all' | 'online' | 'disabled'; label: string; count: number }> = [
    { id: 'all', label: t('members.filterAll'), count: items.value.length },
    { id: 'online', label: t('members.filterOnline'), count: onlineCount.value },
    { id: 'disabled', label: t('members.filterDisabled'), count: disabledCount.value },
  ];
  return tabs;
});

const filteredItems = computed(() => {
  const q = searchQuery.value.trim().toLowerCase();
  return items.value.filter((item) => {
    if (statusFilter.value === 'online' && !item.member.online) return false;
    if (statusFilter.value === 'disabled' && item.member.enable) return false;
    if (q) {
      const profileNames = item.profiles.map((p) => p.profileName).join(' ');
      const hay = `${item.member.email} ${item.member.note || ''} ${item.member.id} ${profileNames}`.toLowerCase();
      if (!hay.includes(q)) return false;
    }
    return true;
  });
});

const listStartRef = ref<HTMLElement | null>(null);
const {
  currentPage,
  itemsPerPage,
  totalPages,
  paginatedItems: paginatedMembers,
  changePage,
} = useListPagination(filteredItems, {
  storageKey: 'mihub:members:perPage',
  resetDeps: [searchQuery, statusFilter],
});

const handleChangePage = (page: number | string) => {
  changePage(page);
  nextTick(() => {
    scrollToPaginationStart(listStartRef.value);
  });
};

function usedBytes(item: GlobalMemberItem): number {
  return (item.member.up || 0) + (item.member.down || 0);
}

function quotaPercent(item: GlobalMemberItem): number {
  const total = item.member.totalGB || 0;
  if (total <= 0) return 0;
  return Math.min(100, Math.round((usedBytes(item) / total) * 100));
}

function uploadSharePercent(item: GlobalMemberItem): number {
  const total = usedBytes(item);
  if (total <= 0) return 0;
  return Math.round(((item.member.up || 0) / total) * 100);
}

function formatExpiry(tsMs?: number): string {
  if (!tsMs || tsMs <= 0) return t('members.expiryNever');
  try {
    return new Date(tsMs).toLocaleDateString(locale.value);
  } catch {
    return '-';
  }
}

function formatDateInput(tsMs?: number): string {
  if (!tsMs || tsMs <= 0) return '';
  try {
    return new Date(tsMs).toISOString().slice(0, 10);
  } catch {
    return '';
  }
}

function parseDateEndOfDayMs(dateStr: string): number {
  const trimmed = dateStr.trim();
  if (!trimmed) return 0;
  const parsed = Date.parse(`${trimmed}T23:59:59.999Z`);
  return Number.isFinite(parsed) ? parsed : 0;
}

function shareUrlForToken(shareToken?: string): string {
  if (!shareToken) return '';
  return `${originBase.value}/${subPath.value}/${shareToken}`;
}

function primaryShareBinding(item: GlobalMemberItem): GlobalMemberBoundProfile | null {
  const valid = item.profiles.filter((bp) => Boolean(bp.shareToken));
  return valid.length === 1 ? valid[0] : null;
}

function toggleDialogProfile(profileId: string, checked?: boolean) {
  const exists = memberForm.profileIds.includes(profileId);
  const next = typeof checked === 'boolean' ? checked : !exists;
  if (next && !exists) {
    memberForm.profileIds = [...memberForm.profileIds, profileId];
  } else if (!next && exists) {
    memberForm.profileIds = memberForm.profileIds.filter((id) => id !== profileId);
  }
}

async function loadAll(silent = false) {
  if (!silent) loading.value = true;
  try {
    const [memberList, wkRes, ibRes] = await Promise.all([
      fetchMembers(),
      fetchAgentWorkers<{ success?: boolean; workers?: WorkerInfo[] }>().catch(() => null),
      fetchAgentInbounds<{ success?: boolean; inbounds?: InboundSpec[] }>().catch(() => null),
    ]);
    items.value = memberList;
    if (wkRes?.success && Array.isArray(wkRes.workers)) workers.value = wkRes.workers;
    if (ibRes?.success && Array.isArray(ibRes.inbounds)) inbounds.value = ibRes.inbounds;
    membersSwr.write({
      items: items.value,
      workers: workers.value,
      inbounds: inbounds.value,
    });
  } catch (err) {
    if (!silent) showToast(err instanceof Error ? err.message : t('members.toastLoadFailed'), 'error');
  } finally {
    hasLoaded.value = true;
    if (!silent) loading.value = false;
  }
}

function openCreateDialog() {
  editingMemberId.value = null;
  memberForm.profileIds = [];
  memberForm.email = '';
  memberForm.note = '';
  memberForm.totalGBInput = 0;
  memberForm.resetDay = 0;
  memberForm.expiryDate = '';
  memberForm.maxOnlineIps = 0;
  memberForm.enable = true;
  memberDialogOpen.value = true;
}

function openEditDialog(item: GlobalMemberItem) {
  editingMemberId.value = item.member.id;
  memberForm.profileIds = item.profiles.map((p) => p.profileId);
  memberForm.email = item.member.email || '';
  memberForm.note = item.member.note || '';
  memberForm.totalGBInput = item.member.totalGB ? Number((item.member.totalGB / BYTES_PER_GB).toFixed(2)) : 0;
  memberForm.resetDay = item.member.resetDay || 0;
  memberForm.expiryDate = formatDateInput(item.member.expiryTime);
  memberForm.maxOnlineIps = item.member.maxOnlineIps || 0;
  memberForm.enable = item.member.enable !== false;
  memberDialogOpen.value = true;
}

async function submitMemberDialog() {
  if (savingMember.value) return;
  if (!memberForm.email.trim()) {
    showToast(t('members.toastEmailRequired'), 'warning');
    return;
  }
  savingMember.value = true;
  try {
    const payload = {
      email: memberForm.email.trim(),
      note: memberForm.note.trim(),
      totalGB: memberForm.totalGBInput > 0 ? Math.round(memberForm.totalGBInput * BYTES_PER_GB) : 0,
      resetDay: Math.max(0, Math.min(28, Number(memberForm.resetDay) || 0)),
      expiryTime: parseDateEndOfDayMs(memberForm.expiryDate),
      maxOnlineIps: Math.max(0, Number(memberForm.maxOnlineIps) || 0),
      enable: memberForm.enable,
      profileIds: [...memberForm.profileIds],
    };
    if (editingMemberId.value) {
      await updateMember(editingMemberId.value, payload);
      showToast(t('members.toastUpdated'), 'success');
    } else {
      await createMember(payload);
      showToast(
        payload.profileIds.length > 0 ? t('members.toastCreatedWithProfiles') : t('members.toastCreatedUnbound'),
        'success',
      );
    }
    memberDialogOpen.value = false;
    dataStore.markDataStale();
    await loadAll(true);
  } catch (err) {
    showToast(err instanceof Error ? err.message : t('members.toastSaveFailed'), 'error');
  } finally {
    savingMember.value = false;
  }
}

async function handleCopyProfileShareLink(shareToken?: string) {
  const url = shareUrlForToken(shareToken);
  if (!url) {
    showToast(t('members.toastMissingToken'), 'warning');
    return;
  }
  const ok = await copyTextToClipboard(url);
  showToast(ok ? t('members.toastLinkCopied') : t('members.toastCopyFailed'), ok ? 'success' : 'error');
}

function handleOpenProfileShareQR(userEmail: string, profileName: string, shareToken?: string) {
  const url = shareUrlForToken(shareToken);
  if (!url) {
    showToast(t('members.toastMissingToken'), 'warning');
    return;
  }
  qrTitle.value = profileName ? `${userEmail} · ${profileName}` : userEmail;
  qrUrl.value = url;
  qrModalOpen.value = true;
}

async function handleToggleEnable(item: GlobalMemberItem) {
  if (busyId.value) return;
  busyId.value = item.member.id;
  try {
    const next = !item.member.enable;
    await updateMember(item.member.id, { enable: next });
    showToast(next ? t('members.toastEnabled') : t('members.toastDisabled'), 'success');
    await loadAll(true);
  } catch (err) {
    showToast(err instanceof Error ? err.message : t('members.toastActionFailed'), 'error');
  } finally {
    busyId.value = '';
  }
}

async function handleResetTraffic(item: GlobalMemberItem) {
  if (busyId.value) return;
  busyId.value = item.member.id;
  try {
    await resetMemberTraffic(item.member.id);
    showToast(t('members.toastResetSuccess', { email: item.member.email }), 'success');
    await loadAll(true);
  } catch (err) {
    showToast(err instanceof Error ? err.message : t('members.toastResetFailed'), 'error');
  } finally {
    busyId.value = '';
  }
}

async function handleKick(item: GlobalMemberItem) {
  if (busyId.value) return;
  busyId.value = item.member.id;
  try {
    const res = await kickMember(item.member.id, { disable: false });
    showToast(t('members.toastKickSuccess', { count: res.kickedWorkers ?? 0 }), 'success');
    await loadAll(true);
  } catch (err) {
    showToast(err instanceof Error ? err.message : t('members.toastKickFailed'), 'error');
  } finally {
    busyId.value = '';
  }
}

async function confirmDeleteMember(item: GlobalMemberItem) {
  if (busyId.value) return;
  const confirmed = await confirmAction({
    title: t('members.deleteConfirmTitle'),
    message: t('members.deleteConfirmMessage'),
    confirmText: t('members.deleteConfirmBtn'),
    cancelText: t('members.cancel'),
    variant: 'danger',
  });
  if (!confirmed) return;
  await handleDelete(item);
}

async function handleDelete(item: GlobalMemberItem) {
  if (busyId.value) return;
  busyId.value = item.member.id;
  try {
    await deleteMember(item.member.id);
    showToast(t('members.toastDeleteSuccess', { email: item.member.email }), 'success');
    dataStore.markDataStale();
    await loadAll(true);
  } catch (err) {
    showToast(err instanceof Error ? err.message : t('members.toastDeleteFailed'), 'error');
  } finally {
    busyId.value = '';
  }
}

async function loadTrafficHistory(memberId: string, hours = historyWindowHours.value) {
  historyLoading.value = true;
  try {
    const res = await fetchMemberTrafficHistory(memberId, hours);
    historyCache.value = { ...historyCache.value, [`${memberId}:${hours}`]: res };
  } catch (err) {
    showToast(err instanceof Error ? err.message : t('members.toastHistoryLoadFailed'), 'error');
  } finally {
    historyLoading.value = false;
  }
}

async function openTrafficHistoryDialog(item: GlobalMemberItem) {
  historyTargetMember.value = item;
  historyDialogOpen.value = true;
  await loadTrafficHistory(item.member.id, historyWindowHours.value);
}

async function changeHistoryWindow(memberId: string, hours: number) {
  historyWindowHours.value = hours;
  await loadTrafficHistory(memberId, hours);
}

let unregisterStream: (() => void) | null = null;

onMounted(() => {
  if (!initialMembersCache) {
    void loadAll(false);
  } else if (!membersSwr.isFresh()) {
    void loadAll(true);
  }
  unregisterStream = agentStore.registerStreamListener({
    onResourcesChanged: () => {
      void loadAll(true);
    },
    onReconnected: () => {
      void loadAll(true);
    },
  });
});

onUnmounted(() => {
  unregisterStream?.();
});
</script>

<template>
  <div class="w-full space-y-4 text-xs" data-testid="members-view">
    <TabSkeleton
      v-if="!hasLoaded"
      :columns="2"
      :filter-rows="1"
      :label="t('members.loading')"
      data-testid="members-view-loading"
      variant="cards"
    />

    <template v-else>
      <!-- Top Header Card -->
      <PanelHeaderCard data-testid="members-header-card" :subtitle="t('members.subtitle')" :title="t('members.title')">
        <template #meta>
          <Badge class="px-2 font-mono" size="sm" variant="default">
            {{ items.length }}
          </Badge>
        </template>

        <template #actions>
          <Button class="shrink-0" size="sm" type="button" variant="secondary" @click="loadAll(false)">
            <RefreshCw :class="{ 'animate-spin': loading }" class="h-3.5 w-3.5 shrink-0" stroke-width="1.5" />
            <span>{{ t('members.refresh') }}</span>
          </Button>
          <Button
            class="shrink-0"
            data-testid="members-view-create-btn"
            size="sm"
            type="button"
            variant="default"
            @click="openCreateDialog"
          >
            <UserPlus class="h-3.5 w-3.5 shrink-0" stroke-width="2" />
            <span>{{ t('members.createUser') }}</span>
          </Button>
        </template>

        <template #tray>
          <div class="bezel-card-filter-tray">
            <SearchInput
              v-model="searchQuery"
              :clear-label="t('members.clearSearch')"
              :count-text="`${filteredItems.length}/${items.length}`"
              :placeholder="t('members.searchPlaceholder')"
            />

            <div class="flex flex-wrap items-center gap-1.5">
              <FilterChip
                v-for="tab in statusFilterTabs"
                :key="tab.id"
                :active="statusFilter === tab.id"
                :count="tab.count"
                @click="statusFilter = tab.id"
              >
                <span>{{ tab.label }}</span>
              </FilterChip>
            </div>
          </div>
        </template>
      </PanelHeaderCard>

      <div v-if="filteredItems.length === 0" class="bezel-card" data-testid="members-view-empty">
        <div class="bezel-card-inner py-2">
          <EmptyState
            :description="
              items.length === 0
                ? profiles.length === 0
                  ? t('members.emptyDescNoProfiles')
                  : t('members.emptyDescReady')
                : t('members.emptyNoMatchDesc')
            "
            :title="items.length === 0 ? t('members.emptyTitle') : t('members.emptyNoMatchTitle')"
          >
            <template #icon>
              <Users aria-hidden="true" class="h-5 w-5" stroke-width="1.5" />
            </template>
            <Button
              v-if="items.length > 0"
              size="default"
              type="button"
              variant="secondary"
              @click="
                searchQuery = '';
                statusFilter = 'all';
              "
            >
              <RefreshCw aria-hidden="true" class="h-3.5 w-3.5" />
              <span>{{ t('members.resetFilters') }}</span>
            </Button>
            <template v-else>
              <Button
                data-testid="members-empty-create-member-btn"
                size="default"
                type="button"
                variant="default"
                @click="openCreateDialog"
              >
                <UserPlus aria-hidden="true" class="h-3.5 w-3.5" stroke-width="2" />
                <span>{{ t('members.createUser') }}</span>
              </Button>
              <Button
                v-if="profiles.length === 0"
                data-testid="members-empty-create-profile-btn"
                size="default"
                type="button"
                variant="secondary"
                @click="goToProfiles"
              >
                <span>{{ t('members.goCreateProfile') }}</span>
                <ArrowRight aria-hidden="true" class="h-3.5 w-3.5" />
              </Button>
            </template>
          </EmptyState>
        </div>
      </div>

      <div v-else ref="listStartRef" class="space-y-4">
        <div class="grid grid-cols-1 lg:grid-cols-2 gap-4">
          <div
            v-for="item in paginatedMembers"
            :key="item.member.id"
            :class="item.member.enable ? '' : 'opacity-70'"
            class="bezel-card bezel-card-interactive flex h-full flex-col"
            data-testid="global-member-card"
          >
            <div class="bezel-card-inner bezel-sections flex flex-1 flex-col overflow-hidden">
              <div class="flex flex-1 flex-col gap-3">
                <!-- Row Header -->
                <div class="flex items-start justify-between gap-2">
                  <div class="min-w-0 flex-1 space-y-0.5">
                    <div class="flex items-center gap-2 min-w-0">
                      <span
                        :class="
                          item.member.online
                            ? 'bg-emerald-500 animate-pulse'
                            : item.member.enable
                              ? 'bg-fg-subtle'
                              : 'bg-red-500'
                        "
                        class="h-2 w-2 rounded-full shrink-0"
                      />
                      <span class="font-semibold text-sm text-fg truncate">{{ item.member.email }}</span>
                      <Badge v-if="item.member.online" class="px-2 shrink-0" size="xs" variant="success">
                        <Activity class="h-3 w-3" />
                        {{
                          item.member.onlineIps?.length
                            ? t('members.onlineBadgeWithIps', { count: item.member.onlineIps.length })
                            : t('members.onlineBadge')
                        }}
                      </Badge>
                    </div>
                    <p v-if="item.member.note" class="text-xs text-fg-muted truncate">{{ item.member.note }}</p>
                  </div>

                  <div class="flex items-center gap-0.5 shrink-0">
                    <button
                      :aria-label="t('members.trafficHistoryAria')"
                      :title="t('members.trafficHistoryAria')"
                      class="inline-flex h-7 w-7 items-center justify-center rounded-md border border-transparent text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors cursor-pointer"
                      data-testid="member-traffic-history-btn"
                      type="button"
                      @click="openTrafficHistoryDialog(item)"
                    >
                      <BarChart3 class="h-3.5 w-3.5" />
                    </button>
                    <button
                      :aria-label="t('members.editUserAria')"
                      :title="t('members.editUserAria')"
                      class="inline-flex h-7 w-7 items-center justify-center rounded-md border border-transparent text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors cursor-pointer"
                      data-testid="member-edit-btn"
                      type="button"
                      @click="openEditDialog(item)"
                    >
                      <Pencil class="h-3.5 w-3.5" />
                    </button>
                    <MoreActionsMenu
                      :aria-label="t('members.moreActionsAria')"
                      menu-width-class="w-36"
                      trigger-class="h-7 w-7 border-transparent"
                    >
                      <template #menu>
                        <DropdownMenuItem :disabled="busyId === item.member.id" @select="handleResetTraffic(item)">
                          <RotateCcw />
                          <span>{{ t('members.resetTraffic') }}</span>
                        </DropdownMenuItem>
                        <DropdownMenuItem :disabled="busyId === item.member.id" @select="handleKick(item)">
                          <WifiOff />
                          <span>{{ t('members.kickOffline') }}</span>
                        </DropdownMenuItem>
                        <DropdownMenuSeparator />
                        <DropdownMenuItem
                          :disabled="busyId === item.member.id"
                          variant="destructive"
                          @select="confirmDeleteMember(item)"
                        >
                          <Trash2 />
                          <span>{{ t('members.deleteUser') }}</span>
                        </DropdownMenuItem>
                      </template>
                    </MoreActionsMenu>
                  </div>
                </div>

                <!-- Traffic & Quota Summary (Full Width, Vertically Centered for Equal-Height Cards) -->
                <div class="my-auto space-y-2 text-[11px] text-fg-muted">
                  <div class="flex items-center justify-between gap-2 font-mono text-xs tabular-nums">
                    <span class="min-w-0 truncate">
                      <span class="font-medium text-fg">{{ formatBytes(usedBytes(item)) }}</span>
                      <template v-if="item.member.totalGB > 0"> / {{ formatBytes(item.member.totalGB) }}</template>
                      <template v-else> / {{ t('members.unlimited') }}</template>
                      <TrafficPair
                        :down="formatBytes(item.member.down || 0)"
                        :up="formatBytes(item.member.up || 0)"
                        class="ml-2 text-[11px] text-fg-subtle"
                        density="compact"
                        icon-class="text-fg-subtle"
                      />
                    </span>
                    <span
                      v-if="item.member.totalGB > 0"
                      :class="
                        quotaPercent(item) >= 95
                          ? 'text-status-danger'
                          : quotaPercent(item) >= 80
                            ? 'text-status-warning'
                            : 'text-fg'
                      "
                      class="shrink-0 font-semibold"
                    >
                      {{ quotaPercent(item) }}%
                    </span>
                  </div>
                  <div
                    v-if="item.member.totalGB > 0"
                    :aria-valuenow="quotaPercent(item)"
                    aria-valuemax="100"
                    aria-valuemin="0"
                    class="h-1.5 w-full rounded-full bg-line overflow-hidden"
                    role="progressbar"
                  >
                    <div
                      :class="
                        quotaPercent(item) >= 95
                          ? 'bg-red-500'
                          : quotaPercent(item) >= 80
                            ? 'bg-amber-500'
                            : 'bg-emerald-500'
                      "
                      :style="{ width: `${quotaPercent(item)}%` }"
                      class="h-full rounded-full transition-all duration-300"
                    />
                  </div>
                  <div
                    v-else
                    :title="
                      t('members.unlimitedTrafficTitle', {
                        up: formatBytes(item.member.up || 0),
                        down: formatBytes(item.member.down || 0),
                      })
                    "
                    class="flex h-1.5 w-full overflow-hidden rounded-full bg-line/45"
                  >
                    <template v-if="usedBytes(item) > 0">
                      <div
                        :style="{ width: `${uploadSharePercent(item)}%` }"
                        class="h-full bg-sky-500/80 transition-all duration-300"
                      />
                      <div
                        :style="{ width: `${100 - uploadSharePercent(item)}%` }"
                        class="h-full bg-emerald-500/80 transition-all duration-300"
                      />
                    </template>
                  </div>
                  <div class="flex flex-wrap items-center gap-x-3 gap-y-1 font-mono text-[11px] text-fg-subtle">
                    <span>{{ t('members.expiryLabel', { date: formatExpiry(item.member.expiryTime) }) }}</span>
                    <span v-if="item.member.resetDay">{{
                      t('members.resetDayLabel', { day: item.member.resetDay })
                    }}</span>
                    <span v-if="item.member.maxOnlineIps">{{
                      t('members.maxIpsLabel', { count: item.member.maxOnlineIps })
                    }}</span>
                  </div>
                </div>
              </div>

              <!-- Bound Profiles (Fixed Single-Line Row — opens Edit Dialog to manage) -->
              <div class="flex items-center justify-between gap-2 bg-inset/20 text-xs">
                <div class="flex min-w-0 items-center gap-1.5 overflow-hidden">
                  <span class="text-[11px] text-fg-muted shrink-0">{{ t('members.boundProfilesLabel') }}</span>

                  <span
                    v-if="item.profiles.length === 0"
                    class="inline-flex h-6 shrink-0 items-center px-2 rounded-md border border-line bg-card-inner text-[11px] text-fg-subtle"
                    data-testid="member-unbound-badge"
                  >
                    {{ t('members.unboundBadge') }}
                  </span>

                  <template v-else>
                    <div
                      v-for="bp in item.profiles.slice(0, 2)"
                      :key="bp.profileId"
                      class="inline-flex h-6 min-w-0 items-center gap-1.5 px-2 rounded-md border border-line bg-card-inner text-xs text-fg"
                    >
                      <Link2 class="h-3 w-3 shrink-0 text-fg-muted" />
                      <span class="truncate">{{ bp.profileName || bp.profileId }}</span>
                      <button
                        v-if="bp.shareToken"
                        :title="t('members.copyProfileLinkTitle')"
                        class="ml-0.5 shrink-0 text-fg-muted hover:text-fg transition-colors cursor-pointer"
                        data-testid="member-copy-profile-link"
                        type="button"
                        @click="handleCopyProfileShareLink(bp.shareToken)"
                      >
                        <Copy class="h-3 w-3" />
                      </button>
                      <button
                        v-if="bp.shareToken"
                        :title="t('members.qrProfileLinkTitle')"
                        class="shrink-0 text-fg-muted hover:text-fg transition-colors cursor-pointer"
                        data-testid="member-qr-profile-link"
                        type="button"
                        @click="
                          handleOpenProfileShareQR(item.member.email, bp.profileName || bp.profileId, bp.shareToken)
                        "
                      >
                        <QrCode class="h-3 w-3" />
                      </button>
                    </div>
                    <span
                      v-if="item.profiles.length > 2"
                      class="inline-flex h-6 shrink-0 items-center rounded-md border border-line bg-card-inner px-1.5 font-mono text-[11px] text-fg-muted"
                    >
                      +{{ item.profiles.length - 2 }}
                    </span>
                  </template>
                </div>

                <button
                  v-if="profiles.length > 0"
                  class="inline-flex h-6 shrink-0 px-2 items-center gap-1 rounded-md border border-dashed border-line-strong bg-card-inner text-[11px] text-fg-muted hover:bg-hover hover:text-fg transition-colors cursor-pointer"
                  data-testid="member-attach-profile-btn"
                  type="button"
                  @click="openEditDialog(item)"
                >
                  <Plus class="h-3 w-3" />
                  <span>{{ t('members.manage') }}</span>
                </button>

                <button
                  v-else
                  class="inline-flex h-6 shrink-0 px-2 items-center gap-1 rounded-md border border-line bg-card-inner text-[11px] text-fg-muted hover:bg-hover hover:text-fg transition-colors cursor-pointer"
                  data-testid="member-card-goto-profiles-btn"
                  type="button"
                  @click="goToProfiles"
                >
                  <span>{{ t('members.goCreateShort') }}</span>
                  <ArrowRight class="h-3 w-3" />
                </button>
              </div>
            </div>

            <!-- Bottom Tray: Enable Switch (Left) + Primary Share Actions (Right) -->
            <div class="bezel-card-tray flex-wrap">
              <label class="inline-flex items-center gap-2 cursor-pointer select-none">
                <Switch
                  :aria-label="t('members.toggleAria', { email: item.member.email })"
                  :disabled="busyId === item.member.id"
                  :model-value="item.member.enable"
                  @update:model-value="handleToggleEnable(item)"
                />
                <span class="text-xs font-medium text-fg-muted whitespace-nowrap shrink-0">
                  {{ item.member.enable ? t('members.statusEnabled') : t('members.statusDisabled') }}
                </span>
              </label>

              <div v-if="primaryShareBinding(item)" class="flex items-center gap-1.5">
                <button
                  :aria-label="t('members.qrTitle')"
                  :title="t('members.qrTitle')"
                  class="inline-flex h-7 w-7 items-center justify-center rounded-md border border-line bg-card-inner text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors cursor-pointer"
                  data-testid="member-qr-primary-link"
                  type="button"
                  @click="
                    handleOpenProfileShareQR(
                      item.member.email,
                      primaryShareBinding(item)?.profileName || '',
                      primaryShareBinding(item)?.shareToken,
                    )
                  "
                >
                  <QrCode class="h-3.5 w-3.5" />
                </button>
                <button
                  :title="t('members.copyLinkTitle')"
                  class="inline-flex h-7 px-2.5 items-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong bg-card-inner text-xs font-medium text-fg hover:bg-hover transition-colors cursor-pointer"
                  data-testid="member-copy-primary-link"
                  type="button"
                  @click="handleCopyProfileShareLink(primaryShareBinding(item)?.shareToken)"
                >
                  <Copy class="h-3.5 w-3.5 shrink-0" />
                  <span>{{ t('members.copyLink') }}</span>
                </button>
              </div>
            </div>
          </div>
        </div>

        <PanelPagination
          :current-page="currentPage"
          :items-per-page="itemsPerPage"
          :show-items-per-page="true"
          :show-total-items="true"
          :total-items="filteredItems.length"
          :total-pages="totalPages"
          variant="panel"
          @change-page="handleChangePage"
          @update:items-per-page="(n) => (itemsPerPage = n)"
        />
      </div>
    </template>

    <!-- Create / Edit User Dialog -->
    <Dialog :open="memberDialogOpen" @update:open="memberDialogOpen = $event">
      <DialogContent :aria-describedby="undefined" size="lg">
        <DialogHeader>
          <div class="flex items-center justify-between gap-3">
            <DialogTitle class="truncate">{{
              editingMemberId ? t('members.editUser') : t('members.createUser')
            }}</DialogTitle>
            <DialogCloseButton @click="memberDialogOpen = false" />
          </div>
        </DialogHeader>
        <DialogBody flush>
          <div class="bezel-sections text-xs">
            <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <label class="flex flex-col gap-1.5">
                <span class="text-fg-muted">{{ t('members.dialogEmailLabel') }}</span>
                <Input
                  v-model="memberForm.email"
                  :placeholder="t('members.dialogEmailPlaceholder')"
                  data-testid="member-dialog-email-input"
                />
              </label>
              <label class="flex flex-col gap-1.5">
                <span class="text-fg-muted">{{ t('members.dialogNoteLabel') }}</span>
                <Input v-model="memberForm.note" :placeholder="t('members.dialogNotePlaceholder')" />
              </label>
              <label class="flex flex-col gap-1.5">
                <span class="text-fg-muted">{{ t('members.dialogQuotaLabel') }}</span>
                <Input v-model.number="memberForm.totalGBInput" min="0" step="1" type="number" />
              </label>
              <label class="flex flex-col gap-1.5">
                <span class="text-fg-muted">{{ t('members.dialogResetDayLabel') }}</span>
                <Input v-model.number="memberForm.resetDay" max="28" min="0" type="number" />
              </label>
              <label class="flex flex-col gap-1.5">
                <span class="text-fg-muted">{{ t('members.dialogExpiryLabel') }}</span>
                <Input v-model="memberForm.expiryDate" type="date" />
              </label>
              <label class="flex flex-col gap-1.5">
                <span class="text-fg-muted">{{ t('members.dialogMaxIpsLabel') }}</span>
                <Input v-model.number="memberForm.maxOnlineIps" min="0" type="number" />
              </label>
            </div>

            <div class="space-y-1.5">
              <div class="flex items-center justify-between gap-2">
                <span class="font-medium text-fg">
                  {{
                    t('members.dialogProfilesTitle', {
                      selected: memberForm.profileIds.length,
                      total: profiles.length,
                    })
                  }}
                </span>
                <div v-if="profiles.length > 1" class="flex items-center gap-1.5">
                  <button
                    class="h-5 inline-flex items-center justify-center rounded-sm border border-line bg-surface px-2 text-[11px] text-fg-muted hover:border-line-strong hover:text-fg transition-colors cursor-pointer"
                    type="button"
                    @click="memberForm.profileIds = profiles.map((p) => p.id)"
                  >
                    {{ t('members.selectAll') }}
                  </button>
                  <button
                    class="h-5 inline-flex items-center justify-center rounded-sm border border-line bg-surface px-2 text-[11px] text-fg-muted hover:border-line-strong hover:text-fg transition-colors cursor-pointer"
                    type="button"
                    @click="memberForm.profileIds = []"
                  >
                    {{ t('members.clearSelection') }}
                  </button>
                </div>
              </div>
              <div
                v-if="profiles.length === 0"
                class="flex flex-wrap items-center justify-between gap-2 rounded-md border border-dashed border-line bg-inset/30 px-3 py-2.5 text-[11px] text-fg-muted"
                data-testid="member-dialog-no-profiles-hint"
              >
                <span>{{ t('members.dialogNoProfilesHint') }}</span>
                <Button
                  class="shrink-0"
                  size="xs"
                  type="button"
                  variant="secondary"
                  @click="
                    memberDialogOpen = false;
                    goToProfiles();
                  "
                >
                  <span>{{ t('members.goCreateProfile') }}</span>
                  <ArrowRight
                    aria-hidden="true"
                    class="h-3 w-3 shrink-0 transition-transform group-hover:translate-x-0.5"
                  />
                </Button>
              </div>
              <div
                v-else
                class="rounded-md border border-line bg-inset/25 overflow-hidden"
                data-testid="member-dialog-profiles-list"
              >
                <ScrollArea class="max-h-36" content-class="grid grid-cols-1 sm:grid-cols-2 gap-1.5 p-2">
                  <label
                    v-for="p in profiles"
                    :key="p.id"
                    class="flex items-center gap-2 rounded-md px-2 py-1.5 hover:bg-hover cursor-pointer transition-colors"
                  >
                    <Checkbox
                      :data-testid="`member-dialog-profile-checkbox-${p.id}`"
                      :model-value="memberForm.profileIds.includes(p.id)"
                      @update:model-value="(checked) => toggleDialogProfile(p.id, Boolean(checked))"
                    />
                    <span class="truncate text-xs text-fg">{{ p.name }}</span>
                  </label>
                </ScrollArea>
              </div>
            </div>
          </div>
        </DialogBody>
        <DialogFooter>
          <Button type="button" variant="secondary" @click="memberDialogOpen = false">{{ t('members.cancel') }}</Button>
          <Button
            :disabled="savingMember"
            data-testid="member-dialog-submit-btn"
            type="button"
            variant="default"
            @click="submitMemberDialog"
          >
            <Loader2 v-if="savingMember" class="h-3.5 w-3.5 animate-spin" />
            <span>{{ editingMemberId ? t('members.saveChanges') : t('members.confirmCreate') }}</span>
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>

    <!-- Traffic History Dialog -->
    <Dialog :open="historyDialogOpen" @update:open="historyDialogOpen = $event">
      <DialogContent :aria-describedby="undefined" data-testid="member-traffic-history-dialog" size="2xl">
        <DialogHeader>
          <div class="flex items-center justify-between gap-3">
            <DialogTitle class="truncate">
              {{ t('members.historyDialogTitle')
              }}{{ historyTargetMember ? ` · ${historyTargetMember.member.email}` : '' }}
            </DialogTitle>
            <DialogCloseButton :aria-label="t('members.historyCloseAria')" @click="historyDialogOpen = false" />
          </div>
        </DialogHeader>
        <DialogSubheader v-if="historyTargetMember" class="flex flex-wrap items-center gap-1.5 px-1">
          <FilterChip
            v-for="win in [
              { hours: 24, label: t('members.historyWindow24h') },
              { hours: 168, label: t('members.historyWindow7d') },
              { hours: 720, label: t('members.historyWindow30d') },
            ]"
            :key="win.hours"
            :active="historyWindowHours === win.hours"
            size="sm"
            @click="changeHistoryWindow(historyTargetMember.member.id, win.hours)"
          >
            {{ win.label }}
          </FilterChip>
        </DialogSubheader>
        <DialogBody flush>
          <div v-if="historyLoading" class="flex items-center justify-center gap-2 py-10 text-xs text-fg-muted">
            <Loader2 class="h-3.5 w-3.5 animate-spin" />
            <span>{{ t('members.historyLoading') }}</span>
          </div>

          <div
            v-else-if="historyTargetMember && historyCache[`${historyTargetMember.member.id}:${historyWindowHours}`]"
            class="grid grid-cols-1 sm:grid-cols-2 text-xs"
            data-testid="member-traffic-history-panel"
          >
            <!-- By Worker -->
            <DialogSection :title="t('members.historyByWorkerTitle')" body-class="space-y-2" class="min-w-0">
              <div
                v-if="historyCache[`${historyTargetMember.member.id}:${historyWindowHours}`].byWorker.length === 0"
                class="py-4 text-[11px] text-fg-subtle"
              >
                {{ t('members.historyByWorkerEmpty') }}
              </div>
              <div
                v-for="wkRow in historyCache[`${historyTargetMember.member.id}:${historyWindowHours}`].byWorker"
                :key="wkRow.id"
                class="flex items-center justify-between gap-2 text-[11px] font-mono"
              >
                <span class="truncate text-fg">{{ workerNameMap.get(wkRow.id) || wkRow.id }}</span>
                <TrafficPair
                  :down="formatBytes(wkRow.down)"
                  :up="formatBytes(wkRow.up)"
                  class="shrink-0 text-[11px] text-fg-muted"
                  density="compact"
                />
              </div>
            </DialogSection>

            <!-- By Inbound -->
            <DialogSection
              :title="t('members.historyByInboundTitle')"
              body-class="space-y-2"
              class="min-w-0 border-t border-line-subtle sm:border-t-0 sm:border-l"
            >
              <div
                v-if="historyCache[`${historyTargetMember.member.id}:${historyWindowHours}`].byInbound.length === 0"
                class="py-4 text-[11px] text-fg-subtle"
              >
                {{ t('members.historyByInboundEmpty') }}
              </div>
              <div
                v-for="ibRow in historyCache[`${historyTargetMember.member.id}:${historyWindowHours}`].byInbound"
                :key="ibRow.id"
                class="flex items-center justify-between gap-2 text-[11px] font-mono"
              >
                <span class="truncate text-fg">{{ inboundNameMap.get(ibRow.id) || ibRow.id }}</span>
                <TrafficPair
                  :down="formatBytes(ibRow.down)"
                  :up="formatBytes(ibRow.up)"
                  class="shrink-0 text-[11px] text-fg-muted"
                  density="compact"
                />
              </div>
            </DialogSection>
          </div>
        </DialogBody>
      </DialogContent>
    </Dialog>

    <QRCodeModal v-if="qrModalOpen" v-model:show="qrModalOpen" :title="qrTitle" :url="qrUrl" />
  </div>
</template>

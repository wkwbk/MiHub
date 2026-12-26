<script lang="ts" setup>
import { computed, defineAsyncComponent, inject, onMounted, onUnmounted, reactive, ref } from 'vue';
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
import { Button } from '@/components/ui/button/index.js';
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
import { DropdownMenuItem, DropdownMenuSeparator } from '@/components/ui/dropdown-menu/index.js';

const QRCodeModal = defineAsyncComponent(() => import('@/components/modals/QRCodeModal.vue'));

const BYTES_PER_GB = 1024 ** 3;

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

const loading = ref(false);
const busyId = ref('');
const items = ref<GlobalMemberItem[]>([]);
const workers = ref<WorkerInfo[]>([]);
const inbounds = ref<InboundSpec[]>([]);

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
    { id: 'all', label: '全部', count: items.value.length },
    { id: 'online', label: '在线', count: onlineCount.value },
    { id: 'disabled', label: '已停用', count: disabledCount.value },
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
  if (!tsMs || tsMs <= 0) return '永久';
  try {
    return new Date(tsMs).toLocaleDateString();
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
  } catch (err) {
    if (!silent) showToast(err instanceof Error ? err.message : '加载用户列表失败', 'error');
  } finally {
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
    showToast('请填写用户标识或邮箱', 'warning');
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
      showToast('用户信息已更新', 'success');
    } else {
      await createMember(payload);
      showToast(
        payload.profileIds.length > 0 ? '已新建用户并关联所选订阅组' : '已新建用户，可随时为其关联订阅组',
        'success',
      );
    }
    memberDialogOpen.value = false;
    dataStore.markDataStale();
    await loadAll(true);
  } catch (err) {
    showToast(err instanceof Error ? err.message : '保存用户失败', 'error');
  } finally {
    savingMember.value = false;
  }
}

async function handleCopyProfileShareLink(shareToken?: string) {
  const url = shareUrlForToken(shareToken);
  if (!url) {
    showToast('该绑定暂无分享令牌', 'warning');
    return;
  }
  const ok = await copyTextToClipboard(url);
  showToast(ok ? '已复制用户订阅链接' : '复制失败', ok ? 'success' : 'error');
}

function handleOpenProfileShareQR(userEmail: string, profileName: string, shareToken?: string) {
  const url = shareUrlForToken(shareToken);
  if (!url) {
    showToast('该绑定暂无分享令牌', 'warning');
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
    showToast(next ? '已启用用户' : '已停用用户并踢下线', 'success');
    await loadAll(true);
  } catch (err) {
    showToast(err instanceof Error ? err.message : '操作失败', 'error');
  } finally {
    busyId.value = '';
  }
}

async function handleResetTraffic(item: GlobalMemberItem) {
  if (busyId.value) return;
  busyId.value = item.member.id;
  try {
    await resetMemberTraffic(item.member.id);
    showToast(`已重置 ${item.member.email} 流量`, 'success');
    await loadAll(true);
  } catch (err) {
    showToast(err instanceof Error ? err.message : '重置失败', 'error');
  } finally {
    busyId.value = '';
  }
}

async function handleKick(item: GlobalMemberItem) {
  if (busyId.value) return;
  busyId.value = item.member.id;
  try {
    const res = await kickMember(item.member.id, { disable: false });
    showToast(`已下发断连指令（覆盖 ${res.kickedWorkers ?? 0} 台在线服务器）`, 'success');
    await loadAll(true);
  } catch (err) {
    showToast(err instanceof Error ? err.message : '踢下线失败', 'error');
  } finally {
    busyId.value = '';
  }
}

async function confirmDeleteMember(item: GlobalMemberItem) {
  if (busyId.value) return;
  const confirmed = await confirmAction({
    title: '彻底删除此用户？',
    message: '将级联解除所有订阅组关联、吊销全部专属订阅链接，并立即从各服务器剔除凭据。',
    confirmText: '彻底删除',
    cancelText: '取消',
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
    showToast(`已彻底删除用户 ${item.member.email}`, 'success');
    dataStore.markDataStale();
    await loadAll(true);
  } catch (err) {
    showToast(err instanceof Error ? err.message : '删除用户失败', 'error');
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
    showToast(err instanceof Error ? err.message : '加载流量历史失败', 'error');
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
  void loadAll(false);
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
    <!-- Top Header Card -->
    <div class="bezel-card min-w-0" data-testid="members-header-card">
      <div class="bezel-card-inner p-3.5 sm:p-4">
        <div class="flex min-w-0 flex-col gap-4 lg:flex-row lg:items-center lg:justify-between">
          <div class="min-w-0 flex-1">
            <div class="flex items-center gap-3 shrink-0">
              <h2 class="text-lg font-semibold text-fg">用户管理</h2>
              <span
                class="rounded-sm border border-line bg-transparent px-2 py-0.5 text-xs font-mono font-medium text-fg-muted"
              >
                {{ items.length }}
              </span>
            </div>
            <p
              class="mt-1 truncate text-xs text-fg-muted"
              title="创建用户并关联订阅组，为每位用户生成独立订阅链接、独立节点凭据与流量限额。"
            >
              创建用户并关联订阅组，为每位用户生成独立订阅链接、独立节点凭据与流量限额。
            </p>
          </div>
          <div class="flex flex-wrap items-center justify-end gap-2 sm:w-auto lg:shrink-0">
            <button
              class="inline-flex h-8 px-3 items-center justify-center gap-1.5 whitespace-nowrap shrink-0 rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted transition-colors hover:border-line-strong hover:bg-hover hover:text-fg shadow-none cursor-pointer"
              type="button"
              @click="loadAll(false)"
            >
              <RefreshCw :class="{ 'animate-spin': loading }" class="h-3.5 w-3.5 shrink-0" stroke-width="1.5" />
              <span>刷新</span>
            </button>
            <button
              class="inline-flex h-8 px-3 items-center justify-center gap-1.5 whitespace-nowrap shrink-0 rounded-md border border-transparent bg-accent text-xs font-semibold text-accent-fg transition-opacity hover:opacity-90 shadow-none cursor-pointer"
              data-testid="members-view-create-btn"
              type="button"
              @click="openCreateDialog"
            >
              <UserPlus class="h-3.5 w-3.5 shrink-0" stroke-width="2" />
              <span>新建用户</span>
            </button>
          </div>
        </div>
      </div>

      <div class="bezel-card-filter-tray">
        <SearchInput
          v-model="searchQuery"
          :count-text="`${filteredItems.length}/${items.length}`"
          clear-label="清空搜索"
          placeholder="搜索用户标识、备注或订阅组..."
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
    </div>

    <!-- Loading / Empty / List -->
    <div v-if="loading && items.length === 0" class="bezel-card">
      <div class="bezel-card-inner px-6 py-12 text-center text-xs text-fg-muted">
        <Loader2 class="mx-auto mb-2 h-5 w-5 animate-spin text-fg-muted" />
        <span>正在加载用户...</span>
      </div>
    </div>

    <div v-else-if="filteredItems.length === 0" class="bezel-card" data-testid="members-view-empty">
      <div class="bezel-card-inner py-2">
        <div aria-live="polite" class="flex flex-col items-center justify-center px-6 py-10 text-center" role="status">
          <div
            class="mb-5 flex h-10 w-10 items-center justify-center rounded-md border border-line bg-transparent text-fg-muted"
          >
            <Users aria-hidden="true" class="h-5 w-5" stroke-width="1.5" />
          </div>
          <div class="mb-6 max-w-sm space-y-1.5">
            <h3 class="text-base font-semibold text-fg">
              {{ items.length === 0 ? '暂无用户' : '没有符合筛选条件的用户' }}
            </h3>
            <p class="text-xs leading-relaxed text-fg-muted">
              {{
                items.length === 0
                  ? profiles.length === 0
                    ? '可以先直接新建用户（支持先建用户再关联订阅组），或先去创建订阅组整理节点来源。'
                    : '新建用户并关联订阅组后，即可生成专属订阅链接，并为其配置独立节点凭据与流量限额。'
                  : '请调整搜索关键词或状态筛选条件。'
              }}
            </p>
          </div>
          <div class="flex flex-wrap items-center justify-center gap-2.5">
            <button
              v-if="items.length > 0"
              class="inline-flex items-center gap-2 rounded-md border border-line bg-transparent px-4 py-2 text-xs font-medium text-fg-muted transition-colors hover:border-line-strong hover:bg-hover hover:text-fg cursor-pointer"
              type="button"
              @click="
                searchQuery = '';
                statusFilter = 'all';
              "
            >
              <RefreshCw aria-hidden="true" class="h-3.5 w-3.5" />
              <span>重置筛选</span>
            </button>
            <template v-else>
              <button
                class="h-9 inline-flex items-center gap-2 rounded-md bg-accent px-4 text-xs font-semibold text-accent-fg transition-opacity hover:opacity-90 cursor-pointer"
                data-testid="members-empty-create-member-btn"
                type="button"
                @click="openCreateDialog"
              >
                <UserPlus aria-hidden="true" class="h-3.5 w-3.5" stroke-width="2" />
                <span>新建用户</span>
              </button>
              <button
                v-if="profiles.length === 0"
                class="h-9 inline-flex items-center gap-2 rounded-md border border-line bg-transparent px-4 text-xs font-medium text-fg-muted transition-colors hover:border-line-strong hover:bg-hover hover:text-fg cursor-pointer"
                data-testid="members-empty-create-profile-btn"
                type="button"
                @click="goToProfiles"
              >
                <span>去创建订阅组</span>
                <ArrowRight aria-hidden="true" class="h-3.5 w-3.5" />
              </button>
            </template>
          </div>
        </div>
      </div>
    </div>

    <div v-else class="grid grid-cols-1 lg:grid-cols-2 gap-4">
      <div
        v-for="item in filteredItems"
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
                    在线{{ item.member.onlineIps?.length ? ` · ${item.member.onlineIps.length} IP` : '' }}
                  </Badge>
                </div>
                <p v-if="item.member.note" class="text-xs text-fg-muted truncate">{{ item.member.note }}</p>
              </div>

              <div class="flex items-center gap-0.5 shrink-0">
                <button
                  aria-label="流量明细"
                  class="inline-flex h-7 w-7 items-center justify-center rounded-md border border-transparent text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors cursor-pointer"
                  data-testid="member-traffic-history-btn"
                  title="流量明细"
                  type="button"
                  @click="openTrafficHistoryDialog(item)"
                >
                  <BarChart3 class="h-3.5 w-3.5" />
                </button>
                <button
                  aria-label="编辑用户"
                  class="inline-flex h-7 w-7 items-center justify-center rounded-md border border-transparent text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors cursor-pointer"
                  data-testid="member-edit-btn"
                  title="编辑用户"
                  type="button"
                  @click="openEditDialog(item)"
                >
                  <Pencil class="h-3.5 w-3.5" />
                </button>
                <MoreActionsMenu
                  aria-label="更多操作"
                  menu-width-class="w-36"
                  trigger-class="h-7 w-7 border-transparent"
                >
                  <template #menu>
                    <DropdownMenuItem :disabled="busyId === item.member.id" @select="handleResetTraffic(item)">
                      <RotateCcw />
                      <span>重置流量</span>
                    </DropdownMenuItem>
                    <DropdownMenuItem :disabled="busyId === item.member.id" @select="handleKick(item)">
                      <WifiOff />
                      <span>踢下线</span>
                    </DropdownMenuItem>
                    <DropdownMenuSeparator />
                    <DropdownMenuItem
                      :disabled="busyId === item.member.id"
                      variant="destructive"
                      @select="confirmDeleteMember(item)"
                    >
                      <Trash2 />
                      <span>删除用户</span>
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
                  <template v-else> / 不限</template>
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
                :title="`不限流量 · ↑ ${formatBytes(item.member.up || 0)} / ↓ ${formatBytes(item.member.down || 0)}`"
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
                <span>到期: {{ formatExpiry(item.member.expiryTime) }}</span>
                <span v-if="item.member.resetDay">每月 {{ item.member.resetDay }} 日重置</span>
                <span v-if="item.member.maxOnlineIps">限 {{ item.member.maxOnlineIps }} IP</span>
              </div>
            </div>
          </div>

          <!-- Bound Profiles (Fixed Single-Line Row — opens Edit Dialog to manage) -->
          <div class="flex items-center justify-between gap-2 bg-inset/20 text-xs">
            <div class="flex min-w-0 items-center gap-1.5 overflow-hidden">
              <span class="text-[11px] text-fg-muted shrink-0">关联订阅组:</span>

              <span
                v-if="item.profiles.length === 0"
                class="inline-flex h-6 shrink-0 items-center px-2 rounded-md border border-line bg-card-inner text-[11px] text-fg-subtle"
                data-testid="member-unbound-badge"
              >
                暂未关联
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
                    class="ml-0.5 shrink-0 text-fg-muted hover:text-fg transition-colors cursor-pointer"
                    data-testid="member-copy-profile-link"
                    title="复制此订阅组的专属链接"
                    type="button"
                    @click="handleCopyProfileShareLink(bp.shareToken)"
                  >
                    <Copy class="h-3 w-3" />
                  </button>
                  <button
                    v-if="bp.shareToken"
                    class="shrink-0 text-fg-muted hover:text-fg transition-colors cursor-pointer"
                    data-testid="member-qr-profile-link"
                    title="显示此订阅组的二维码"
                    type="button"
                    @click="handleOpenProfileShareQR(item.member.email, bp.profileName || bp.profileId, bp.shareToken)"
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
              <span>管理</span>
            </button>

            <button
              v-else
              class="inline-flex h-6 shrink-0 px-2 items-center gap-1 rounded-md border border-line bg-card-inner text-[11px] text-fg-muted hover:bg-hover hover:text-fg transition-colors cursor-pointer"
              data-testid="member-card-goto-profiles-btn"
              type="button"
              @click="goToProfiles"
            >
              <span>去创建</span>
              <ArrowRight class="h-3 w-3" />
            </button>
          </div>
        </div>

        <!-- Bottom Tray: Enable Switch (Left) + Primary Share Actions (Right) -->
        <div class="bezel-card-tray flex-wrap">
          <label class="inline-flex items-center gap-2 cursor-pointer select-none">
            <Switch
              :aria-label="`启停 ${item.member.email}`"
              :disabled="busyId === item.member.id"
              :model-value="item.member.enable"
              @update:model-value="handleToggleEnable(item)"
            />
            <span class="text-xs font-medium text-fg-muted whitespace-nowrap shrink-0">
              {{ item.member.enable ? '已启用' : '已停用' }}
            </span>
          </label>

          <div v-if="primaryShareBinding(item)" class="flex items-center gap-1.5">
            <button
              aria-label="订阅二维码"
              class="inline-flex h-7 w-7 items-center justify-center rounded-md border border-line bg-card-inner text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors cursor-pointer"
              data-testid="member-qr-primary-link"
              title="订阅二维码"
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
              class="inline-flex h-7 px-2.5 items-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong bg-card-inner text-xs font-medium text-fg hover:bg-hover transition-colors cursor-pointer"
              data-testid="member-copy-primary-link"
              title="复制用户专属订阅链接"
              type="button"
              @click="handleCopyProfileShareLink(primaryShareBinding(item)?.shareToken)"
            >
              <Copy class="h-3.5 w-3.5 shrink-0" />
              <span>复制链接</span>
            </button>
          </div>
        </div>
      </div>
    </div>

    <!-- Create / Edit User Dialog -->
    <Dialog :open="memberDialogOpen" @update:open="memberDialogOpen = $event">
      <DialogContent :aria-describedby="undefined" size="lg">
        <DialogHeader>
          <div class="flex items-center justify-between gap-3">
            <DialogTitle class="truncate">{{ editingMemberId ? '编辑用户' : '新建用户' }}</DialogTitle>
            <DialogCloseButton @click="memberDialogOpen = false" />
          </div>
        </DialogHeader>
        <DialogBody flush>
          <div class="bezel-sections text-xs">
            <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <label class="flex flex-col gap-1.5">
                <span class="text-fg-muted">用户标识 / 邮箱 *</span>
                <Input
                  v-model="memberForm.email"
                  data-testid="member-dialog-email-input"
                  placeholder="如: bob 或 bob@example.com"
                />
              </label>
              <label class="flex flex-col gap-1.5">
                <span class="text-fg-muted">备注</span>
                <Input v-model="memberForm.note" placeholder="可选备注" />
              </label>
              <label class="flex flex-col gap-1.5">
                <span class="text-fg-muted">总流量配额 GB（0 不限）</span>
                <Input v-model.number="memberForm.totalGBInput" min="0" step="1" type="number" />
              </label>
              <label class="flex flex-col gap-1.5">
                <span class="text-fg-muted">每月重置日（1-28，0 不重置）</span>
                <Input v-model.number="memberForm.resetDay" max="28" min="0" type="number" />
              </label>
              <label class="flex flex-col gap-1.5">
                <span class="text-fg-muted">到期日期</span>
                <Input v-model="memberForm.expiryDate" type="date" />
              </label>
              <label class="flex flex-col gap-1.5">
                <span class="text-fg-muted">最大在线 IP 数（0 不限）</span>
                <Input v-model.number="memberForm.maxOnlineIps" min="0" type="number" />
              </label>
            </div>

            <div class="space-y-1.5">
              <div class="flex items-center justify-between gap-2">
                <span class="font-medium text-fg">
                  关联订阅组（可选 {{ memberForm.profileIds.length }}/{{ profiles.length }}）
                </span>
                <div v-if="profiles.length > 1" class="flex items-center gap-1.5">
                  <button
                    class="h-5 inline-flex items-center justify-center rounded-sm border border-line bg-surface px-2 text-[11px] text-fg-muted hover:border-line-strong hover:text-fg transition-colors cursor-pointer"
                    type="button"
                    @click="memberForm.profileIds = profiles.map((p) => p.id)"
                  >
                    全选
                  </button>
                  <button
                    class="h-5 inline-flex items-center justify-center rounded-sm border border-line bg-surface px-2 text-[11px] text-fg-muted hover:border-line-strong hover:text-fg transition-colors cursor-pointer"
                    type="button"
                    @click="memberForm.profileIds = []"
                  >
                    清空
                  </button>
                </div>
              </div>
              <div
                v-if="profiles.length === 0"
                class="flex flex-wrap items-center justify-between gap-2 rounded-md border border-dashed border-line bg-inset/30 px-3 py-2.5 text-[11px] text-fg-muted"
                data-testid="member-dialog-no-profiles-hint"
              >
                <span>暂无可用订阅组，可直接先创建用户，稍后再关联订阅组。</span>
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
                  <span>去创建订阅组</span>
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
          <Button type="button" variant="secondary" @click="memberDialogOpen = false">取消</Button>
          <Button
            :disabled="savingMember"
            data-testid="member-dialog-submit-btn"
            type="button"
            variant="default"
            @click="submitMemberDialog"
          >
            <Loader2 v-if="savingMember" class="h-3.5 w-3.5 animate-spin" />
            <span>{{ editingMemberId ? '保存修改' : '确认创建' }}</span>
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
              流量明细{{ historyTargetMember ? ` · ${historyTargetMember.member.email}` : '' }}
            </DialogTitle>
            <DialogCloseButton aria-label="关闭" @click="historyDialogOpen = false" />
          </div>
        </DialogHeader>
        <DialogSubheader v-if="historyTargetMember" class="flex flex-wrap items-center gap-1.5 px-1">
          <FilterChip
            v-for="win in [
              { hours: 24, label: '24 小时' },
              { hours: 168, label: '7 天' },
              { hours: 720, label: '30 天' },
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
            <span>加载历史流量...</span>
          </div>

          <div
            v-else-if="historyTargetMember && historyCache[`${historyTargetMember.member.id}:${historyWindowHours}`]"
            class="grid grid-cols-1 sm:grid-cols-2 text-xs"
            data-testid="member-traffic-history-panel"
          >
            <!-- By Worker -->
            <DialogSection body-class="space-y-2" class="min-w-0" title="按服务器统计">
              <div
                v-if="historyCache[`${historyTargetMember.member.id}:${historyWindowHours}`].byWorker.length === 0"
                class="py-4 text-[11px] text-fg-subtle"
              >
                该时间窗暂无服务器流量记录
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
              body-class="space-y-2"
              class="min-w-0 border-t border-line-subtle sm:border-t-0 sm:border-l"
              title="按入站统计"
            >
              <div
                v-if="historyCache[`${historyTargetMember.member.id}:${historyWindowHours}`].byInbound.length === 0"
                class="py-4 text-[11px] text-fg-subtle"
              >
                该时间窗暂无细分入站记录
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

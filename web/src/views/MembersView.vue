<script lang="ts" setup>
import { computed, defineAsyncComponent, inject, onMounted, onUnmounted, reactive, ref } from 'vue';
import { routerKey } from 'vue-router';
import {
  Activity,
  AlertTriangle,
  ArrowRight,
  BarChart3,
  CheckCircle2,
  Copy,
  Link2,
  Loader2,
  Pencil,
  Plus,
  QrCode,
  RefreshCw,
  RotateCcw,
  Search,
  Trash2,
  UserPlus,
  Users,
  WifiOff,
  X,
} from '@lucide/vue';
import type { ProfileConfig } from '@/core/types.js';
import type { InboundSpec, WorkerInfo } from '@/components/agents/types.js';
import {
  addProfileMember,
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
} from '@/lib/api.js';
import { fetchAgentInbounds, fetchAgentWorkers } from '@/lib/agent-api.js';
import { formatBytes } from '@/core/utils/format-utils.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import { normalizeSubPath } from '@/core/domain/reserved-paths.js';
import { notifyAppDataStale } from '@/utils/data-stale-bus.js';
import { buildPanelPath } from '@/utils/panel-path.js';
import { useDataStore } from '@/stores/useDataStore.js';
import { useSettingsStore } from '@/stores/useSettingsStore.js';
import { useAgentStore } from '@/stores/useAgentStore.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { Button } from '@/components/ui/button/index.js';
import { Checkbox } from '@/components/ui/checkbox/index.js';
import { Input } from '@/components/ui/input/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import ConfirmPopover from '@/components/ui/ConfirmPopover.vue';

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
const statusFilter = ref<'all' | 'online' | 'unassigned' | 'disabled'>('all');

// Expandable traffic history state
const expandedHistoryMemberId = ref<string | null>(null);
const historyWindowHours = ref<number>(24);
const historyLoading = ref(false);
const historyCache = ref<Record<string, MemberTrafficHistoryResponse>>({});

// Attach Profile inline state
const attachingMemberId = ref<string | null>(null);
const selectedAttachProfileId = ref<string>('');
const attachBusy = ref(false);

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

const unassignedCount = computed(() => items.value.filter((x) => x.needsProfileAssignment).length);
const onlineCount = computed(() => items.value.filter((x) => x.member.online).length);
const statusFilterTabs = computed(() => {
  const tabs: Array<{ id: 'all' | 'online' | 'unassigned' | 'disabled'; label: string }> = [
    { id: 'all', label: `全部 (${items.value.length})` },
    { id: 'online', label: `在线 (${onlineCount.value})` },
  ];
  if (unassignedCount.value > 0) {
    tabs.push({ id: 'unassigned', label: `未关联 (${unassignedCount.value})` });
  }
  tabs.push({ id: 'disabled', label: '已停用' });
  return tabs;
});

const filteredItems = computed(() => {
  const q = searchQuery.value.trim().toLowerCase();
  return items.value.filter((item) => {
    if (statusFilter.value === 'online' && !item.member.online) return false;
    if (statusFilter.value === 'unassigned' && !item.needsProfileAssignment) return false;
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

function availableProfilesToAttach(item: GlobalMemberItem): ProfileConfig[] {
  const bound = new Set(item.profiles.map((p) => p.profileId));
  return profiles.value.filter((p) => !bound.has(p.id));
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
    notifyAppDataStale();
    await loadAll(true);
  } catch (err) {
    showToast(err instanceof Error ? err.message : '保存用户失败', 'error');
  } finally {
    savingMember.value = false;
  }
}

function startAttachProfile(item: GlobalMemberItem) {
  const candidates = availableProfilesToAttach(item);
  attachingMemberId.value = item.member.id;
  selectedAttachProfileId.value = candidates[0]?.id || '';
}

async function confirmAttachProfile(item: GlobalMemberItem, convertDirectToProfile = false) {
  if (!selectedAttachProfileId.value || attachBusy.value) return;
  attachBusy.value = true;
  try {
    await addProfileMember(selectedAttachProfileId.value, { memberId: item.member.id });
    if (convertDirectToProfile && item.needsProfileAssignment) {
      await updateMember(item.member.id, { authMode: 'profile' });
    }
    showToast(
      convertDirectToProfile ? '已关联订阅组并切换为订阅组授权' : '已关联到所选订阅组',
      'success',
    );
    attachingMemberId.value = null;
    selectedAttachProfileId.value = '';
    notifyAppDataStale();
    await loadAll(true);
  } catch (err) {
    showToast(err instanceof Error ? err.message : '关联订阅组失败', 'error');
  } finally {
    attachBusy.value = false;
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

async function handleDelete(item: GlobalMemberItem) {
  if (busyId.value) return;
  busyId.value = item.member.id;
  try {
    await deleteMember(item.member.id);
    showToast(`已彻底删除用户 ${item.member.email}`, 'success');
    notifyAppDataStale();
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

async function toggleTrafficHistory(memberId: string) {
  if (expandedHistoryMemberId.value === memberId) {
    expandedHistoryMemberId.value = null;
    return;
  }
  expandedHistoryMemberId.value = memberId;
  await loadTrafficHistory(memberId, historyWindowHours.value);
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
    <div class="min-w-0 rounded-md border border-line bg-surface card-shadow p-4" data-testid="members-header-card">
      <div class="flex min-w-0 flex-col gap-4 lg:flex-row lg:items-center lg:justify-between">
        <div class="min-w-0 flex-1">
          <div class="flex items-center gap-3 shrink-0">
            <h2 class="text-lg font-semibold text-fg">用户管理</h2>
            <span
              class="rounded-md border border-line bg-transparent px-2 py-0.5 text-xs font-mono font-medium text-fg-muted"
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

      <div class="relative mt-4">
        <Search
          aria-hidden="true"
          class="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-fg-subtle"
        />
        <input
          v-model="searchQuery"
          class="w-full rounded-md border border-line bg-transparent py-2 pl-9 pr-20 text-xs text-fg outline-none transition focus:border-line-strong placeholder:text-fg-subtle"
          placeholder="搜索用户标识、备注或订阅组..."
          type="text"
        />
        <div v-if="searchQuery" class="absolute right-2.5 top-1/2 flex -translate-y-1/2 items-center gap-1.5">
          <span class="pointer-events-none text-xs font-mono text-fg-muted">
            {{ filteredItems.length }}/{{ items.length }}
          </span>
          <button
            aria-label="清空搜索"
            class="rounded p-0.5 text-fg-muted transition-colors hover:bg-hover hover:text-fg cursor-pointer"
            type="button"
            @click="searchQuery = ''"
          >
            <X class="h-3.5 w-3.5" />
          </button>
        </div>
      </div>

      <div class="mt-3 flex flex-wrap items-center gap-1.5">
        <button
          v-for="tab in statusFilterTabs"
          :key="tab.id"
          :class="
            statusFilter === tab.id
              ? 'border-line-strong bg-active text-fg font-medium'
              : 'border-line bg-transparent text-fg-muted hover:text-fg hover:bg-hover'
          "
          class="h-7 px-2.5 rounded-md border text-xs transition-colors cursor-pointer"
          type="button"
          @click="statusFilter = tab.id"
        >
          {{ tab.label }}
        </button>
      </div>
    </div>

    <!-- Unassigned legacy direct-mode alert -->
    <div
      v-if="unassignedCount > 0"
      class="flex flex-wrap items-center justify-between gap-2 rounded-md border border-amber-500/35 bg-amber-500/10 px-3.5 py-2.5 text-xs text-amber-700 dark:text-amber-300"
      data-testid="members-unassigned-banner"
    >
      <div class="flex items-center gap-2">
        <AlertTriangle class="h-4 w-4 text-amber-500 shrink-0" />
        <span>
          检测到 <strong>{{ unassignedCount }}</strong> 位历史直连用户尚未关联订阅组（当前仍可正常连接，建议为其关联订阅组以便统一管理）。
        </span>
      </div>
      <button
        class="px-2.5 py-1 rounded border border-amber-500/40 bg-surface text-xs font-medium text-fg hover:bg-hover transition-colors cursor-pointer"
        type="button"
        @click="statusFilter = 'unassigned'"
      >
        仅看未关联 ({{ unassignedCount }})
      </button>
    </div>

    <!-- Loading / Empty / List -->
    <div
      v-if="loading && items.length === 0"
      class="rounded-md border border-line bg-surface card-shadow px-6 py-12 text-center text-xs text-fg-muted"
    >
      <Loader2 class="mx-auto mb-2 h-5 w-5 animate-spin text-fg-muted" />
      <span>正在加载用户...</span>
    </div>

    <div
      v-else-if="filteredItems.length === 0"
      class="rounded-md border border-line bg-surface card-shadow py-2"
      data-testid="members-view-empty"
    >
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
            class="inline-flex items-center gap-2 rounded-md border border-line bg-transparent px-4 py-2 text-xs font-medium text-fg-muted transition-colors hover:border-line-strong hover:bg-hover hover:text-fg focus-visible:outline-none cursor-pointer"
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
              class="inline-flex items-center gap-2 rounded-md bg-accent px-4 py-2 text-xs font-semibold text-accent-fg transition-opacity hover:opacity-90 focus-visible:outline-none cursor-pointer"
              data-testid="members-empty-create-member-btn"
              type="button"
              @click="openCreateDialog"
            >
              <UserPlus aria-hidden="true" class="h-3.5 w-3.5" stroke-width="2" />
              <span>新建用户</span>
            </button>
            <button
              v-if="profiles.length === 0"
              class="inline-flex items-center gap-2 rounded-md border border-line bg-transparent px-4 py-2 text-xs font-medium text-fg-muted transition-colors hover:border-line-strong hover:bg-hover hover:text-fg focus-visible:outline-none cursor-pointer"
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

    <div v-else class="space-y-2.5">
      <div
        v-for="item in filteredItems"
        :key="item.member.id"
        :class="item.member.enable ? '' : 'opacity-70'"
        class="rounded-md border border-line bg-surface card-shadow p-3.5 space-y-3"
        data-testid="global-member-card"
      >
        <!-- Row Header -->
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="flex flex-wrap items-center gap-2 min-w-0">
            <span
              :class="
                item.member.online
                  ? 'bg-emerald-500 animate-pulse'
                  : item.member.enable
                    ? 'bg-zinc-400'
                    : 'bg-red-500'
              "
              class="h-2 w-2 rounded-full shrink-0"
            />
            <span class="font-semibold text-sm text-fg">{{ item.member.email }}</span>
            <span v-if="item.member.note" class="text-xs text-fg-muted">({{ item.member.note }})</span>
            <span
              v-if="item.needsProfileAssignment"
              class="inline-flex items-center gap-1 px-2 py-0.5 rounded-md border border-amber-500/40 bg-amber-500/15 text-amber-600 dark:text-amber-300 text-[11px] font-medium"
              data-testid="member-needs-profile-badge"
            >
              <AlertTriangle class="h-3 w-3" />
              未关联订阅组
            </span>
            <span
              v-if="item.member.online"
              class="inline-flex items-center gap-1 px-2 py-0.5 rounded-md border border-emerald-500/30 bg-emerald-500/10 text-emerald-600 dark:text-emerald-400 font-mono text-[11px]"
            >
              <Activity class="h-3 w-3" />
              在线{{ item.member.onlineIps?.length ? ` · ${item.member.onlineIps.length} IP` : '' }}
            </span>
          </div>

          <div class="flex flex-wrap items-center gap-1.5 shrink-0">
            <template v-if="primaryShareBinding(item)">
              <button
                class="inline-flex h-7 px-2.5 items-center gap-1 rounded-md border border-line-strong bg-elevated-card text-xs font-medium text-fg hover:bg-hover transition-colors cursor-pointer"
                data-testid="member-copy-primary-link"
                title="复制用户专属订阅链接"
                type="button"
                @click="handleCopyProfileShareLink(primaryShareBinding(item)?.shareToken)"
              >
                <Copy class="h-3 w-3 shrink-0" />
                <span>复制链接</span>
              </button>
              <button
                class="inline-flex h-7 w-7 items-center justify-center rounded-md border border-line text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors cursor-pointer"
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
            </template>
            <Switch
              :aria-label="`启停 ${item.member.email}`"
              :disabled="busyId === item.member.id"
              :model-value="item.member.enable"
              @update:model-value="handleToggleEnable(item)"
            />
            <button
              class="inline-flex h-7 px-2 items-center gap-1 rounded-md border border-line text-xs text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
              data-testid="member-traffic-history-btn"
              type="button"
              @click="toggleTrafficHistory(item.member.id)"
            >
              <BarChart3 class="h-3.5 w-3.5" />
              <span>流量明细</span>
            </button>
            <button
              class="inline-flex h-7 w-7 items-center justify-center rounded-md border border-line text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
              data-testid="member-edit-btn"
              title="编辑用户"
              type="button"
              @click="openEditDialog(item)"
            >
              <Pencil class="h-3.5 w-3.5" />
            </button>
            <button
              :disabled="busyId === item.member.id"
              class="inline-flex h-7 w-7 items-center justify-center rounded-md border border-line text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50"
              title="重置流量"
              type="button"
              @click="handleResetTraffic(item)"
            >
              <RotateCcw class="h-3.5 w-3.5" />
            </button>
            <button
              :disabled="busyId === item.member.id"
              class="inline-flex h-7 w-7 items-center justify-center rounded-md border border-line text-fg-muted hover:border-amber-500/40 hover:bg-amber-500/10 hover:text-amber-500 transition-colors disabled:opacity-50"
              title="踢下线"
              type="button"
              @click="handleKick(item)"
            >
              <WifiOff class="h-3.5 w-3.5" />
            </button>
            <ConfirmPopover
              confirm-text="彻底删除"
              description="将级联解除所有订阅组关联、吊销全部专属订阅链接，并立即从各服务器剔除凭据。"
              title="彻底删除此用户？"
              @confirm="handleDelete(item)"
            >
              <template #trigger="{ toggle }">
                <button
                  :disabled="busyId === item.member.id"
                  class="inline-flex h-7 w-7 items-center justify-center rounded-md border border-line text-fg-muted hover:border-status-danger-border hover:bg-status-danger-bg hover:text-status-danger transition-colors disabled:opacity-50"
                  title="删除用户"
                  type="button"
                  @click.stop="toggle"
                >
                  <Trash2 class="h-3.5 w-3.5" />
                </button>
              </template>
            </ConfirmPopover>
          </div>
        </div>

        <!-- Traffic & Quota Summary -->
        <div class="grid grid-cols-1 md:grid-cols-3 gap-3 items-center text-[11px] text-fg-muted">
          <div class="md:col-span-2 space-y-1.5">
            <div class="flex items-center justify-between gap-2 font-mono text-xs tabular-nums">
              <span>
                ↑ {{ formatBytes(item.member.up || 0) }} · ↓ {{ formatBytes(item.member.down || 0) }}
                （合计 <span class="font-medium text-fg">{{ formatBytes(usedBytes(item)) }}</span>
                <template v-if="item.member.totalGB > 0"> / {{ formatBytes(item.member.totalGB) }}</template>
                <template v-else> / 不限</template>）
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
              class="h-2 w-full rounded-full bg-line ring-1 ring-inset ring-line overflow-hidden"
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
          </div>
          <div class="flex flex-wrap items-center md:justify-end gap-2 font-mono">
            <span>到期: {{ formatExpiry(item.member.expiryTime) }}</span>
            <span v-if="item.member.resetDay">每月 {{ item.member.resetDay }} 日重置</span>
            <span v-if="item.member.maxOnlineIps">限 {{ item.member.maxOnlineIps }} IP</span>
          </div>
        </div>

        <!-- Bound Profiles & N:M Attach / Direct Assignment -->
        <div class="flex flex-wrap items-center gap-2 pt-2 border-t border-line/60">
          <span class="text-[11px] text-fg-muted shrink-0">关联订阅组:</span>

          <span
            v-if="item.profiles.length === 0 && !item.needsProfileAssignment"
            class="inline-flex items-center px-2 py-0.5 rounded-md border border-line bg-inset/40 text-[11px] text-fg-subtle"
            data-testid="member-unbound-badge"
          >
            暂未关联订阅组
          </span>

          <div
            v-for="bp in item.profiles"
            :key="bp.profileId"
            class="inline-flex items-center gap-1.5 px-2 py-0.5 rounded-md border border-line bg-inset/60 text-xs text-fg"
          >
            <Link2 class="h-3 w-3 text-fg-muted" />
            <span>{{ bp.profileName || bp.profileId }}</span>
            <button
              v-if="bp.shareToken"
              class="ml-0.5 text-fg-muted hover:text-fg transition-colors cursor-pointer"
              data-testid="member-copy-profile-link"
              title="复制此订阅组的专属链接"
              type="button"
              @click="handleCopyProfileShareLink(bp.shareToken)"
            >
              <Copy class="h-3 w-3" />
            </button>
            <button
              v-if="bp.shareToken"
              class="text-fg-muted hover:text-fg transition-colors cursor-pointer"
              data-testid="member-qr-profile-link"
              title="显示此订阅组的二维码"
              type="button"
              @click="handleOpenProfileShareQR(item.member.email, bp.profileName || bp.profileId, bp.shareToken)"
            >
              <QrCode class="h-3 w-3" />
            </button>
          </div>

          <!-- Inline Attach / Convert Direct User Selector -->
          <div
            v-if="attachingMemberId === item.member.id"
            class="inline-flex flex-wrap items-center gap-1.5"
            data-testid="member-attach-profile-inline"
          >
            <Select v-model="selectedAttachProfileId">
              <SelectTrigger class="w-44 h-7 text-xs" size="sm">
                <SelectValue placeholder="选择订阅组..." />
              </SelectTrigger>
              <SelectContent>
                <SelectItem v-for="p in availableProfilesToAttach(item)" :key="p.id" :value="p.id">
                  {{ p.name }}
                </SelectItem>
              </SelectContent>
            </Select>
            <Button
              :disabled="!selectedAttachProfileId || attachBusy"
              size="sm"
              type="button"
              variant="primary"
              @click="confirmAttachProfile(item, item.needsProfileAssignment)"
            >
              <CheckCircle2 class="h-3 w-3" />
              <span>{{ item.needsProfileAssignment ? '关联并启用' : '确认添加' }}</span>
            </Button>
            <Button size="sm" type="button" variant="secondary" @click="attachingMemberId = null">取消</Button>
          </div>

          <button
            v-else-if="availableProfilesToAttach(item).length > 0"
            class="inline-flex h-6 px-2 items-center gap-1 rounded-md border border-dashed border-line-strong text-[11px] text-fg-muted hover:bg-hover hover:text-fg transition-colors cursor-pointer"
            data-testid="member-attach-profile-btn"
            type="button"
            @click="startAttachProfile(item)"
          >
            <Plus class="h-3 w-3" />
            <span>{{ item.profiles.length === 0 ? '关联订阅组' : '关联更多订阅组' }}</span>
          </button>

          <button
            v-else-if="profiles.length === 0"
            class="inline-flex h-6 px-2 items-center gap-1 rounded-md border border-line text-[11px] text-fg-muted hover:bg-hover hover:text-fg transition-colors cursor-pointer"
            data-testid="member-card-goto-profiles-btn"
            type="button"
            @click="goToProfiles"
          >
            <span>去创建订阅组</span>
            <ArrowRight class="h-3 w-3" />
          </button>
        </div>

        <!-- Expandable Cross-Dimensional Traffic History (Worker & Inbound) -->
        <div
          v-if="expandedHistoryMemberId === item.member.id"
          class="rounded-md border border-line bg-inset/35 p-3 space-y-2.5"
          data-testid="member-traffic-history-panel"
        >
          <div class="flex flex-wrap items-center justify-between gap-2">
            <span class="font-medium text-fg">按服务器 / 入站流量明细</span>
            <div class="inline-flex items-center gap-1">
              <button
                v-for="win in [
                  { hours: 24, label: '24 小时' },
                  { hours: 168, label: '7 天' },
                  { hours: 720, label: '30 天' },
                ]"
                :key="win.hours"
                :class="
                  historyWindowHours === win.hours
                    ? 'border-line-strong bg-active text-fg font-medium'
                    : 'border-line bg-surface text-fg-muted hover:text-fg'
                "
                class="px-2 py-0.5 rounded border text-[11px] transition-colors cursor-pointer"
                type="button"
                @click="changeHistoryWindow(item.member.id, win.hours)"
              >
                {{ win.label }}
              </button>
            </div>
          </div>

          <div v-if="historyLoading" class="py-4 flex items-center justify-center gap-2 text-fg-muted">
            <Loader2 class="h-3.5 w-3.5 animate-spin" />
            <span>加载历史流量...</span>
          </div>

          <template v-else-if="historyCache[`${item.member.id}:${historyWindowHours}`]">
            <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <!-- By Worker -->
              <div class="rounded border border-line bg-surface p-2.5 space-y-1.5">
                <div class="text-[11px] font-medium text-fg-muted">按服务器统计</div>
                <div
                  v-if="historyCache[`${item.member.id}:${historyWindowHours}`].byWorker.length === 0"
                  class="text-[11px] text-fg-subtle py-2"
                >
                  该时间窗暂无服务器流量记录
                </div>
                <div
                  v-for="wkRow in historyCache[`${item.member.id}:${historyWindowHours}`].byWorker"
                  :key="wkRow.id"
                  class="flex items-center justify-between gap-2 text-[11px] font-mono"
                >
                  <span class="truncate text-fg">{{ workerNameMap.get(wkRow.id) || wkRow.id }}</span>
                  <span class="text-fg-muted shrink-0">
                    ↑{{ formatBytes(wkRow.up) }} / ↓{{ formatBytes(wkRow.down) }}
                  </span>
                </div>
              </div>

              <!-- By Inbound -->
              <div class="rounded border border-line bg-surface p-2.5 space-y-1.5">
                <div class="text-[11px] font-medium text-fg-muted">按入站统计</div>
                <div
                  v-if="historyCache[`${item.member.id}:${historyWindowHours}`].byInbound.length === 0"
                  class="text-[11px] text-fg-subtle py-2"
                >
                  该时间窗暂无细分入站记录
                </div>
                <div
                  v-for="ibRow in historyCache[`${item.member.id}:${historyWindowHours}`].byInbound"
                  :key="ibRow.id"
                  class="flex items-center justify-between gap-2 text-[11px] font-mono"
                >
                  <span class="truncate text-fg">{{ inboundNameMap.get(ibRow.id) || ibRow.id }}</span>
                  <span class="text-fg-muted shrink-0">
                    ↑{{ formatBytes(ibRow.up) }} / ↓{{ formatBytes(ibRow.down) }}
                  </span>
                </div>
              </div>
            </div>
          </template>
        </div>
      </div>
    </div>

    <!-- Create / Edit User Dialog -->
    <Dialog :open="memberDialogOpen" @update:open="memberDialogOpen = $event">
      <DialogContent :aria-describedby="undefined" size="lg">
        <DialogHeader>
          <DialogTitle>{{ editingMemberId ? '编辑用户' : '新建用户' }}</DialogTitle>
        </DialogHeader>
        <div class="px-5 py-4 space-y-3 text-xs">
          <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <label class="space-y-1">
              <span class="block text-fg-muted">用户标识 / 邮箱 *</span>
              <Input v-model="memberForm.email" data-testid="member-dialog-email-input" placeholder="如: bob 或 bob@example.com" />
            </label>
            <label class="space-y-1">
              <span class="block text-fg-muted">备注</span>
              <Input v-model="memberForm.note" placeholder="可选备注" />
            </label>
            <label class="space-y-1">
              <span class="block text-fg-muted">总流量配额 GB（0 不限）</span>
              <Input v-model.number="memberForm.totalGBInput" min="0" step="1" type="number" />
            </label>
            <label class="space-y-1">
              <span class="block text-fg-muted">每月重置日（1-28，0 不重置）</span>
              <Input v-model.number="memberForm.resetDay" max="28" min="0" type="number" />
            </label>
            <label class="space-y-1">
              <span class="block text-fg-muted">到期日期</span>
              <Input v-model="memberForm.expiryDate" type="date" />
            </label>
            <label class="space-y-1">
              <span class="block text-fg-muted">最大在线 IP 数（0 不限）</span>
              <Input v-model.number="memberForm.maxOnlineIps" min="0" type="number" />
            </label>
          </div>

          <div class="space-y-1.5 pt-2 border-t border-line/60">
            <div class="flex items-center justify-between gap-2">
              <span class="font-medium text-fg">
                关联订阅组（可选 {{ memberForm.profileIds.length }}/{{ profiles.length }}）
              </span>
              <div v-if="profiles.length > 1" class="flex items-center gap-1.5">
                <button
                  class="rounded border border-line bg-surface px-2 py-0.5 text-[11px] text-fg-muted hover:border-line-strong hover:text-fg transition-colors cursor-pointer"
                  type="button"
                  @click="memberForm.profileIds = profiles.map((p) => p.id)"
                >
                  全选
                </button>
                <button
                  class="rounded border border-line bg-surface px-2 py-0.5 text-[11px] text-fg-muted hover:border-line-strong hover:text-fg transition-colors cursor-pointer"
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
              <button
                class="inline-flex items-center gap-1 font-medium text-fg hover:underline cursor-pointer"
                type="button"
                @click="
                  memberDialogOpen = false;
                  goToProfiles();
                "
              >
                <span>去创建订阅组</span>
                <ArrowRight class="h-3 w-3" />
              </button>
            </div>
            <div
              v-else
              class="max-h-36 overflow-y-auto grid grid-cols-1 sm:grid-cols-2 gap-1.5 rounded-md border border-line bg-inset/25 p-2"
              data-testid="member-dialog-profiles-list"
            >
              <label
                v-for="p in profiles"
                :key="p.id"
                class="flex items-center gap-2 rounded px-2 py-1.5 hover:bg-hover cursor-pointer transition-colors"
              >
                <Checkbox
                  :data-testid="`member-dialog-profile-checkbox-${p.id}`"
                  :model-value="memberForm.profileIds.includes(p.id)"
                  @update:model-value="(checked) => toggleDialogProfile(p.id, Boolean(checked))"
                />
                <span class="truncate text-xs text-fg">{{ p.name }}</span>
              </label>
            </div>
          </div>
        </div>
        <DialogFooter>
          <Button size="sm" type="button" variant="secondary" @click="memberDialogOpen = false">取消</Button>
          <Button
            :disabled="savingMember"
            data-testid="member-dialog-submit-btn"
            size="sm"
            type="button"
            variant="primary"
            @click="submitMemberDialog"
          >
            <Loader2 v-if="savingMember" class="h-3.5 w-3.5 animate-spin" />
            <span>{{ editingMemberId ? '保存修改' : '确认创建' }}</span>
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>

    <QRCodeModal v-if="qrModalOpen" v-model:show="qrModalOpen" :title="qrTitle" :url="qrUrl" />
  </div>
</template>

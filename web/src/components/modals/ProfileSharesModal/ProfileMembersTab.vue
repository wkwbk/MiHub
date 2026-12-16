<script lang="ts" setup>
import { computed, reactive, ref, watch } from 'vue';
import {
  Copy,
  Loader2,
  Pencil,
  Plus,
  QrCode,
  RotateCcw,
  Trash2,
  UserMinus,
  UserPlus,
  Users,
  WifiOff,
} from '@lucide/vue';
import type { ProfileConfig } from '@/core/types.js';
import {
  addProfileMember,
  fetchMembers,
  fetchProfileMembers,
  kickMember,
  removeProfileMember,
  resetMemberTraffic,
  updateProfileMember,
  type GlobalMemberItem,
  type ProfileMemberItem,
} from '@/lib/api.js';
import { formatBytes } from '@/core/utils/format-utils.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import { normalizeSubPath } from '@/core/domain/reserved-paths.js';
import { getActivePinia } from 'pinia';
import { useToastStore } from '@/stores/useToastStore.js';
import { useDataStore } from '@/stores/useDataStore.js';
import { Button } from '@/components/ui/button/index.js';
import { Checkbox } from '@/components/ui/checkbox/index.js';
import { Input } from '@/components/ui/input/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import ConfirmPopover from '@/components/ui/ConfirmPopover.vue';

const BYTES_PER_GB = 1024 ** 3;

const props = withDefaults(
  defineProps<{
    profile: ProfileConfig | null;
    profileToken?: string | null;
    active?: boolean;
  }>(),
  {
    profileToken: '',
    active: false,
  },
);

const emit = defineEmits<{
  'open-qrcode': [payload: { title: string; url: string }];
  changed: [];
}>();

const { showToast } = useToastStore();

const profileId = computed(() => String(props.profile?.id || ''));
const subPath = computed(() => normalizeSubPath(props.profileToken || '', 'sub'));
const originBase = computed(() =>
  typeof window !== 'undefined' && window.location?.origin ? window.location.origin : 'https://your-domain',
);

const loading = ref(false);
const saving = ref(false);
const busyMemberId = ref('');
const members = ref<ProfileMemberItem[]>([]);
const allMembers = ref<GlobalMemberItem[]>([]);

const showAddPanel = ref(false);
const addMode = ref<'create' | 'attach'>('create');
const attachMemberId = ref('');
const editingMemberId = ref<string | null>(null);
const deleteUserOnRemove = ref(false);

const form = reactive({
  email: '',
  note: '',
  totalGBInput: 0,
  resetDay: 0,
  expiryDate: '',
  maxOnlineIps: 0,
  enable: true,
});

const attachableMembers = computed(() => {
  const existing = new Set(members.value.map((m) => m.memberId));
  return allMembers.value.filter((item) => !existing.has(item.member.id));
});

function formatDateInput(tsMs?: number): string {
  if (!tsMs || tsMs <= 0) return '';
  try {
    return new Date(tsMs).toISOString().slice(0, 10);
  } catch {
    return '';
  }
}

function parseDateInputToEndOfDayMs(dateStr: string): number {
  const trimmed = dateStr.trim();
  if (!trimmed) return 0;
  const parsed = Date.parse(`${trimmed}T23:59:59.999Z`);
  return Number.isFinite(parsed) ? parsed : 0;
}

function formatExpiryLabel(tsMs?: number): string {
  if (!tsMs || tsMs <= 0) return '永久';
  try {
    return new Date(tsMs).toLocaleDateString();
  } catch {
    return '-';
  }
}

function isMemberExpired(item: ProfileMemberItem): boolean {
  const exp = item.member.expiryTime || 0;
  return exp > 0 && exp <= Date.now();
}

function usedBytes(item: ProfileMemberItem): number {
  return (item.member.up || 0) + (item.member.down || 0);
}

function quotaPercent(item: ProfileMemberItem): number {
  const total = item.member.totalGB || 0;
  if (total <= 0) return 0;
  return Math.min(100, Math.round((usedBytes(item) / total) * 100));
}

function buildMemberSubUrl(item: ProfileMemberItem): string {
  const token = item.primaryShare?.token || '';
  if (!token) return '';
  return `${originBase.value}/${subPath.value}/${token}`;
}

async function loadMembers() {
  if (!profileId.value) {
    members.value = [];
    return;
  }
  loading.value = true;
  try {
    const [profileList, globalList] = await Promise.all([
      fetchProfileMembers(profileId.value),
      fetchMembers().catch(() => [] as GlobalMemberItem[]),
    ]);
    members.value = profileList;
    allMembers.value = globalList;
  } catch (err) {
    showToast(err instanceof Error ? err.message : '加载关联用户列表失败', 'error');
  } finally {
    loading.value = false;
  }
}

function resetForm() {
  editingMemberId.value = null;
  attachMemberId.value = '';
  form.email = '';
  form.note = '';
  form.totalGBInput = 0;
  form.resetDay = 0;
  form.expiryDate = '';
  form.maxOnlineIps = 0;
  form.enable = true;
}

function openCreatePanel() {
  resetForm();
  addMode.value = 'create';
  showAddPanel.value = true;
}

function openEditPanel(item: ProfileMemberItem) {
  editingMemberId.value = item.memberId;
  addMode.value = 'create';
  form.email = item.member.email || '';
  form.note = item.member.note || '';
  form.totalGBInput = item.member.totalGB ? Number((item.member.totalGB / BYTES_PER_GB).toFixed(2)) : 0;
  form.resetDay = item.member.resetDay || 0;
  form.expiryDate = formatDateInput(item.member.expiryTime);
  form.maxOnlineIps = item.member.maxOnlineIps || 0;
  form.enable = item.member.enable !== false;
  showAddPanel.value = true;
}

async function handleSubmit() {
  if (!profileId.value || saving.value) return;
  saving.value = true;
  try {
    if (editingMemberId.value) {
      await updateProfileMember(profileId.value, editingMemberId.value, {
        email: form.email.trim(),
        note: form.note.trim(),
        totalGB: form.totalGBInput > 0 ? Math.round(form.totalGBInput * BYTES_PER_GB) : 0,
        resetDay: Math.max(0, Math.min(28, Number(form.resetDay) || 0)),
        expiryTime: parseDateInputToEndOfDayMs(form.expiryDate),
        maxOnlineIps: Math.max(0, Number(form.maxOnlineIps) || 0),
        enable: form.enable,
      });
      showToast('用户配置已更新并同步下发', 'success');
    } else if (addMode.value === 'attach') {
      if (!attachMemberId.value) {
        showToast('请选择要关联的已有用户', 'warning');
        return;
      }
      await addProfileMember(profileId.value, { memberId: attachMemberId.value });
      showToast('已关联用户并生成专属订阅链接', 'success');
    } else {
      if (!form.email.trim()) {
        showToast('请填写用户名称或标识', 'warning');
        return;
      }
      await addProfileMember(profileId.value, {
        email: form.email.trim(),
        note: form.note.trim(),
        totalGB: form.totalGBInput > 0 ? Math.round(form.totalGBInput * BYTES_PER_GB) : 0,
        resetDay: Math.max(0, Math.min(28, Number(form.resetDay) || 0)),
        expiryTime: parseDateInputToEndOfDayMs(form.expiryDate),
        maxOnlineIps: Math.max(0, Number(form.maxOnlineIps) || 0),
        enable: form.enable,
      });
      showToast('已添加用户并下发凭据', 'success');
    }
    showAddPanel.value = false;
    resetForm();
    if (getActivePinia()) {
      useDataStore().markDataStale();
    }
    emit('changed');
    await loadMembers();
  } catch (err) {
    showToast(err instanceof Error ? err.message : '保存用户失败', 'error');
  } finally {
    saving.value = false;
  }
}

async function handleToggleEnable(item: ProfileMemberItem) {
  if (!profileId.value || busyMemberId.value) return;
  busyMemberId.value = item.memberId;
  try {
    const next = !item.member.enable;
    await updateProfileMember(profileId.value, item.memberId, { enable: next });
    showToast(next ? '已启用用户并恢复节点权限' : '已停用用户并踢下线', 'success');
    if (getActivePinia()) {
      useDataStore().markDataStale();
    }
    emit('changed');
    await loadMembers();
  } catch (err) {
    showToast(err instanceof Error ? err.message : '操作失败', 'error');
  } finally {
    busyMemberId.value = '';
  }
}

async function handleResetTraffic(item: ProfileMemberItem) {
  if (busyMemberId.value) return;
  busyMemberId.value = item.memberId;
  try {
    await resetMemberTraffic(item.memberId);
    showToast(`已重置 ${item.member.email} 流量统计`, 'success');
    emit('changed');
    await loadMembers();
  } catch (err) {
    showToast(err instanceof Error ? err.message : '重置流量失败', 'error');
  } finally {
    busyMemberId.value = '';
  }
}

async function handleKick(item: ProfileMemberItem) {
  if (busyMemberId.value) return;
  busyMemberId.value = item.memberId;
  try {
    const res = await kickMember(item.memberId, { disable: false });
    showToast(`已下发断连指令（覆盖 ${res.kickedWorkers ?? 0} 台在线服务器）`, 'success');
    await loadMembers();
  } catch (err) {
    showToast(err instanceof Error ? err.message : '踢下线失败', 'error');
  } finally {
    busyMemberId.value = '';
  }
}

async function handleRemove(item: ProfileMemberItem) {
  if (!profileId.value || busyMemberId.value) return;
  busyMemberId.value = item.memberId;
  try {
    const res = await removeProfileMember(profileId.value, item.memberId, { deleteUser: deleteUserOnRemove.value });
    if (res.userDeleted) {
      showToast('已移出并清理用户账号', 'success');
    } else if (deleteUserOnRemove.value) {
      showToast('已从该订阅组移出用户（该用户仍关联其他订阅组，账号已保留）', 'success');
    } else {
      showToast('已从该订阅组移出用户', 'success');
    }
    deleteUserOnRemove.value = false;
    if (getActivePinia()) {
      useDataStore().markDataStale();
    }
    emit('changed');
    await loadMembers();
  } catch (err) {
    showToast(err instanceof Error ? err.message : '移出用户失败', 'error');
  } finally {
    busyMemberId.value = '';
  }
}

async function handleCopyLink(item: ProfileMemberItem) {
  const url = buildMemberSubUrl(item);
  if (!url) {
    showToast('当前用户暂无有效订阅链接', 'warning');
    return;
  }
  const ok = await copyTextToClipboard(url);
  showToast(ok ? '已复制用户专属订阅链接' : '复制失败', ok ? 'success' : 'error');
}

function handleOpenQr(item: ProfileMemberItem) {
  const url = buildMemberSubUrl(item);
  if (!url) return;
  emit('open-qrcode', {
    title: `${props.profile?.name || ''} · ${item.member.email}`,
    url,
  });
}

watch(
  () => [props.active, profileId.value] as const,
  ([isActive, pid]) => {
    if (isActive && pid) {
      void loadMembers();
    }
  },
  { immediate: true },
);

defineExpose({ openCreatePanel, reload: loadMembers, memberCount: computed(() => members.value.length) });
</script>

<template>
  <div class="space-y-4 text-xs" data-testid="profile-members-tab">
    <!-- Action Header -->
    <div class="flex flex-wrap items-center justify-between gap-2">
      <p class="text-fg-muted">
        每位关联用户拥有独立的订阅链接、专属自建节点凭据（UUID/密码）与独立流量限额；停用、超额或到期后自动从服务器踢除。
      </p>
      <Button
        v-if="!showAddPanel"
        data-testid="profile-member-add-btn"
        size="sm"
        type="button"
        variant="primary"
        @click="openCreatePanel"
      >
        <UserPlus class="h-3.5 w-3.5 shrink-0" />
        <span>添加用户</span>
      </Button>
    </div>

    <!-- Add / Attach / Edit Member Form -->
    <div
      v-if="showAddPanel"
      class="rounded-lg border border-line-strong bg-inset/40 p-4 space-y-3"
      data-testid="profile-member-form"
    >
      <div class="flex flex-wrap items-center justify-between gap-2">
        <span class="font-semibold text-fg">
          {{ editingMemberId ? '编辑用户' : '添加用户' }}
        </span>
        <div v-if="!editingMemberId" class="inline-flex rounded-md border border-line bg-surface p-0.5">
          <button
            :class="addMode === 'create' ? 'bg-active text-fg font-medium' : 'text-fg-muted hover:text-fg'"
            class="px-2.5 py-1 rounded text-[11px] transition-colors cursor-pointer"
            data-testid="profile-member-mode-create"
            type="button"
            @click="addMode = 'create'"
          >
            新建用户
          </button>
          <button
            :class="addMode === 'attach' ? 'bg-active text-fg font-medium' : 'text-fg-muted hover:text-fg'"
            class="px-2.5 py-1 rounded text-[11px] transition-colors cursor-pointer"
            data-testid="profile-member-mode-attach"
            type="button"
            @click="addMode = 'attach'"
          >
            关联已有用户 ({{ attachableMembers.length }})
          </button>
        </div>
      </div>

      <!-- Attach Existing Member -->
      <div v-if="!editingMemberId && addMode === 'attach'" class="space-y-2">
        <div v-if="attachableMembers.length === 0" class="py-3 text-center text-fg-subtle">
          暂无其他可关联的用户，请切换至「新建用户」创建。
        </div>
        <div v-else class="space-y-1.5">
          <span class="block text-[11px] text-fg-muted">选择要关联至此订阅组的已有用户（将为其生成该订阅组的专属链接）</span>
          <Select v-model="attachMemberId">
            <SelectTrigger data-testid="profile-member-attach-select" size="sm">
              <SelectValue placeholder="选择一个已有用户..." />
            </SelectTrigger>
            <SelectContent>
              <SelectItem v-for="item in attachableMembers" :key="item.member.id" :value="item.member.id">
                {{ item.member.email }}{{ item.member.note ? ` (${item.member.note})` : '' }}
              </SelectItem>
            </SelectContent>
          </Select>
        </div>
      </div>

      <!-- Create / Edit Member Fields -->
      <div v-else class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-3">
        <label class="space-y-1">
          <span class="block text-[11px] text-fg-muted">用户标识 / 邮箱 *</span>
          <Input v-model="form.email" data-testid="profile-member-email-input" placeholder="如: alice 或 alice@example.com" />
        </label>
        <label class="space-y-1">
          <span class="block text-[11px] text-fg-muted">备注（可选）</span>
          <Input v-model="form.note" placeholder="设备/人员备注" />
        </label>
        <label class="space-y-1">
          <span class="block text-[11px] text-fg-muted">总流量配额 GB（0 为不限）</span>
          <Input v-model.number="form.totalGBInput" min="0" step="1" type="number" />
        </label>
        <label class="space-y-1">
          <span class="block text-[11px] text-fg-muted">每月重置日（1-28，0 不重置）</span>
          <Input v-model.number="form.resetDay" max="28" min="0" type="number" />
        </label>
        <label class="space-y-1">
          <span class="block text-[11px] text-fg-muted">到期日期（留空永不过期）</span>
          <Input v-model="form.expiryDate" type="date" />
        </label>
        <label class="space-y-1">
          <span class="block text-[11px] text-fg-muted">最大在线 IP 数（0 为不限）</span>
          <Input v-model.number="form.maxOnlineIps" min="0" type="number" />
        </label>
      </div>

      <div class="flex items-center justify-end gap-2 pt-1">
        <Button size="sm" type="button" variant="secondary" @click="showAddPanel = false">取消</Button>
        <Button
          :disabled="saving"
          data-testid="profile-member-submit-btn"
          size="sm"
          type="button"
          variant="primary"
          @click="handleSubmit"
        >
          <Loader2 v-if="saving" class="h-3.5 w-3.5 animate-spin shrink-0" />
          <span>{{ editingMemberId ? '保存修改' : addMode === 'attach' ? '确认添加' : '创建并下发' }}</span>
        </Button>
      </div>
    </div>

    <!-- Loading -->
    <div v-if="loading && members.length === 0" class="py-10 flex items-center justify-center gap-2 text-fg-muted">
      <Loader2 class="h-4 w-4 animate-spin" />
      <span>正在加载用户列表...</span>
    </div>

    <!-- Empty -->
    <div
      v-else-if="members.length === 0"
      class="py-10 px-4 flex flex-col items-center justify-center text-center gap-2.5 rounded-md border border-dashed border-line bg-inset/20"
      data-testid="profile-members-empty"
    >
      <Users class="h-6 w-6 text-fg-subtle" />
      <div class="space-y-1 max-w-md">
        <p class="text-sm font-medium text-fg">暂无关联用户</p>
        <p class="text-xs text-fg-muted">
          关联用户后，系统会为每位用户生成独立订阅链接、专属自建节点凭据与流量限额。
        </p>
      </div>
      <Button size="sm" type="button" variant="secondary" @click="openCreatePanel">
        <Plus class="h-3.5 w-3.5" />
        <span>添加用户</span>
      </Button>
    </div>

    <!-- Member Rows -->
    <div v-else class="divide-y divide-line rounded-md border border-line bg-surface">
      <div
        v-for="item in members"
        :key="item.memberId"
        :class="item.member.enable ? '' : 'opacity-65'"
        class="p-3.5 flex flex-col gap-2.5"
        data-testid="profile-member-row"
      >
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="flex items-center gap-2 min-w-0">
            <span
              :class="item.member.online ? 'bg-emerald-500 animate-pulse' : item.member.enable ? 'bg-zinc-400' : 'bg-red-500'"
              :title="item.member.online ? '当前在线' : '离线'"
              class="h-2 w-2 rounded-full shrink-0"
            />
            <span class="font-semibold text-sm text-fg truncate">{{ item.member.email }}</span>
            <span v-if="item.member.note" class="text-[11px] text-fg-muted truncate">({{ item.member.note }})</span>
            <span
              v-if="item.member.online && (item.member.onlineIps?.length || 0) > 0"
              class="px-1.5 py-0.5 rounded border border-emerald-500/30 bg-emerald-500/10 text-emerald-600 dark:text-emerald-400 font-mono text-[10px]"
            >
              在线 {{ item.member.onlineIps?.length }} IP
            </span>
            <span
              v-if="item.member.quotaDisabled"
              class="px-1.5 py-0.5 rounded border border-status-danger-border bg-status-danger-bg text-status-danger text-[10px] font-medium"
            >
              已超流量
            </span>
            <span
              v-else-if="isMemberExpired(item)"
              class="px-1.5 py-0.5 rounded border border-status-warning-border bg-status-warning-bg text-status-warning text-[10px] font-medium"
            >
              已到期
            </span>
          </div>

          <div class="flex flex-wrap items-center gap-1.5 shrink-0">
            <Switch
              :aria-label="`启停 ${item.member.email}`"
              :disabled="busyMemberId === item.memberId"
              :model-value="item.member.enable"
              @update:model-value="handleToggleEnable(item)"
            />
            <button
              class="inline-flex h-7 px-2 items-center gap-1 rounded-md border border-line bg-inset/60 text-xs font-medium text-fg hover:border-line-strong hover:bg-hover transition-colors"
              data-testid="profile-member-copy-link"
              title="复制用户专属订阅链接"
              type="button"
              @click="handleCopyLink(item)"
            >
              <Copy class="h-3 w-3" />
              <span>专属链接</span>
            </button>
            <button
              class="inline-flex h-7 w-7 items-center justify-center rounded-md border border-line text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
              title="二维码"
              type="button"
              @click="handleOpenQr(item)"
            >
              <QrCode class="h-3.5 w-3.5" />
            </button>
            <button
              class="inline-flex h-7 w-7 items-center justify-center rounded-md border border-line text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
              title="编辑配额与到期时间"
              type="button"
              @click="openEditPanel(item)"
            >
              <Pencil class="h-3.5 w-3.5" />
            </button>
            <button
              :disabled="busyMemberId === item.memberId"
              class="inline-flex h-7 w-7 items-center justify-center rounded-md border border-line text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50"
              title="重置流量"
              type="button"
              @click="handleResetTraffic(item)"
            >
              <RotateCcw class="h-3.5 w-3.5" />
            </button>
            <button
              :disabled="busyMemberId === item.memberId"
              class="inline-flex h-7 w-7 items-center justify-center rounded-md border border-line text-fg-muted hover:border-amber-500/40 hover:bg-amber-500/10 hover:text-amber-500 transition-colors disabled:opacity-50"
              title="踢下线"
              type="button"
              @click="handleKick(item)"
            >
              <WifiOff class="h-3.5 w-3.5" />
            </button>
            <ConfirmPopover
              confirm-text="确认移出"
              title="从此订阅组移出用户？"
              @confirm="handleRemove(item)"
            >
              <template #description>
                <div class="space-y-2">
                  <p>移出后将吊销该用户在此订阅组的专属订阅链接并回收对应自建节点权限。</p>
                  <label class="flex items-center gap-2 text-xs text-fg cursor-pointer">
                    <Checkbox
                      :model-value="deleteUserOnRemove"
                      @update:model-value="deleteUserOnRemove = Boolean($event)"
                    />
                    <span>若未绑定其他订阅组，同时彻底删除用户账号</span>
                  </label>
                </div>
              </template>
              <template #trigger="{ toggle }">
                <button
                  :disabled="busyMemberId === item.memberId"
                  class="inline-flex h-7 w-7 items-center justify-center rounded-md border border-line text-fg-muted hover:border-status-danger-border hover:bg-status-danger-bg hover:text-status-danger transition-colors disabled:opacity-50"
                  title="移出用户"
                  type="button"
                  @click.stop="toggle"
                >
                  <UserMinus v-if="!deleteUserOnRemove" class="h-3.5 w-3.5" />
                  <Trash2 v-else class="h-3.5 w-3.5" />
                </button>
              </template>
            </ConfirmPopover>
          </div>
        </div>

        <!-- Traffic & Metadata Bar -->
        <div class="grid grid-cols-1 sm:grid-cols-3 gap-2 items-center text-[11px] text-fg-muted">
          <div class="sm:col-span-2 space-y-1.5">
            <div class="flex items-center justify-between gap-2 font-mono text-xs tabular-nums">
              <span>
                已用 <span class="font-medium text-fg">{{ formatBytes(usedBytes(item)) }}</span>
                <template v-if="item.member.totalGB > 0"> / {{ formatBytes(item.member.totalGB) }}</template>
                <template v-else> / 不限</template>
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
          <div class="flex flex-wrap items-center justify-start sm:justify-end gap-2 font-mono">
            <span>到期: {{ formatExpiryLabel(item.member.expiryTime) }}</span>
            <span v-if="item.member.maxOnlineIps">限 {{ item.member.maxOnlineIps }} IP</span>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script lang="ts" setup>
import { computed, ref, watch } from 'vue';
import type {
  ProfileConfig,
  ProfileShareClientPolicy,
  ProfileShareExpireMode,
  ProfileShareFailAction,
  ProfileShareIPItem,
  ProfileShareItem,
  ProfileSharePayload,
} from '@/core/types.js';
import {
  AlertTriangle,
  ChevronDown,
  Copy,
  Flame,
  KeyRound,
  Link2,
  Lock,
  Network,
  Pencil,
  Plus,
  QrCode,
  RefreshCw,
  RotateCcw,
  Share2,
  Shield,
  Sparkles,
  Trash2,
  Users,
  UserX,
  X,
} from '@lucide/vue';
import { Dialog, DialogBody, DialogContent, DialogHeader, DialogTitle } from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Checkbox } from '@/components/ui/checkbox/index.js';
import { Input } from '@/components/ui/input/index.js';
import { Label } from '@/components/ui/label/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import ConfirmPopover from '@/components/ui/ConfirmPopover.vue';
import DatePicker from '@/components/ui/DatePicker.vue';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import ProfileMembersTab from '@/components/modals/ProfileSharesModal/ProfileMembersTab.vue';
import { useProfileSharesQuery } from '@/queries/useProfileSharesQuery.js';
import { createShortLink } from '@/lib/api/resources.js';
import { batchProfileShares, fetchProfileShareIPs, kickProfileShareIP } from '@/lib/api/shares.js';
import { QUERY_KEYS, resolveComponentQueryClient } from '@/lib/query-client.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { useI18n } from '@/i18n/index.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import { normalizeSubPath } from '@/core/domain/reserved-paths.js';

const LOCKED_TARGET_AUTO = '__auto__';

const CLIENT_FAMILY_OPTIONS = [
  { id: 'clash', label: 'Clash / Mihomo' },
  { id: 'singbox', label: 'Sing-Box' },
  { id: 'shadowrocket', label: 'Shadowrocket' },
  { id: 'surge', label: 'Surge' },
  { id: 'loon', label: 'Loon' },
  { id: 'quanx', label: 'Quantumult X' },
  { id: 'v2ray', label: 'V2Ray / v2rayN' },
] as const;

const LOCKED_TARGET_OPTIONS = [
  { value: LOCKED_TARGET_AUTO, labelKey: 'profileShares.targetAuto' },
  { value: 'clash', label: 'Clash / Mihomo' },
  { value: 'singbox', label: 'Sing-Box' },
  { value: 'surge', label: 'Surge' },
  { value: 'loon', label: 'Loon' },
  { value: 'quanx', label: 'Quantumult X' },
  { value: 'base64', label: 'V2Ray / Base64' },
  { value: 'nodes', label: 'Plain Nodes' },
] as const;

const props = withDefaults(
  defineProps<{
    show?: boolean;
    profile?: ProfileConfig | null;
    profileToken?: string | null;
  }>(),
  {
    show: false,
    profile: null,
    profileToken: '',
  },
);

const emit = defineEmits<{
  'update:show': [value: boolean];
  'open-qrcode': [payload: { title: string; url: string }];
}>();

const { t } = useI18n();
const { showToast } = useToastStore();

const profileId = computed(() => String(props.profile?.id || ''));
const modalOpen = computed(() => Boolean(props.show && profileId.value));
const subPath = computed(() => normalizeSubPath(props.profileToken || '', 'sub'));
const originBase = computed(() =>
  typeof window !== 'undefined' && window.location?.origin ? window.location.origin : 'https://your-domain',
);

const { sharesQuery, createMutation, updateMutation, rotateTokenMutation, resetUsageMutation, deleteMutation } =
  useProfileSharesQuery(profileId, { enabled: modalOpen });

const allShares = computed<ProfileShareItem[]>(() => sharesQuery.data.value || []);
const shares = computed<ProfileShareItem[]>(() => allShares.value.filter((s) => s.shareKind !== 'member'));
const hasSelfHostedSource = computed(() => Boolean(props.profile?.selfHostedSource?.enabled));
const activeModalTab = ref<'members' | 'temporary'>('temporary');

function resolveDefaultModalTab(): 'members' | 'temporary' {
  if (hasSelfHostedSource.value || Number(props.profile?.memberCount || 0) > 0) {
    return 'members';
  }
  return 'temporary';
}

watch(
  () => [props.show, props.profile?.id] as const,
  ([open]) => {
    if (open) {
      activeModalTab.value = resolveDefaultModalTab();
    }
  },
  { immediate: true },
);
const isLoading = computed(() => sharesQuery.isLoading.value);
const isMutating = computed(
  () =>
    createMutation.isPending.value ||
    updateMutation.isPending.value ||
    rotateTokenMutation.isPending.value ||
    resetUsageMutation.isPending.value ||
    deleteMutation.isPending.value,
);

const showForm = ref(false);
const showFormAdvanced = ref(false);
const editingShareId = ref<string | null>(null);
const selectedIds = ref<string[]>([]);
const batchBusy = ref(false);
const expandedIPShareId = ref<string | null>(null);
const loadingIPShareId = ref('');
const kickingIPKey = ref('');
const shareIPsMap = ref<Record<string, ProfileShareIPItem[]>>({});
const shortlinkLoadingId = ref('');
const shareShortLinks = ref<Record<string, string>>({});
const queryClient = resolveComponentQueryClient();

watch(shares, (list) => {
  const valid = new Set(list.map((s) => s.id));
  selectedIds.value = selectedIds.value.filter((id) => valid.has(id));
});

function toggleSelectShare(shareId: string) {
  if (selectedIds.value.includes(shareId)) {
    selectedIds.value = selectedIds.value.filter((id) => id !== shareId);
  } else {
    selectedIds.value = [...selectedIds.value, shareId];
  }
}

async function handleBatchDisable() {
  if (!profileId.value || selectedIds.value.length === 0 || batchBusy.value) return;
  batchBusy.value = true;
  try {
    const res = await batchProfileShares(profileId.value, { action: 'disable', ids: selectedIds.value });
    selectedIds.value = [];
    await queryClient.invalidateQueries({ queryKey: QUERY_KEYS.profileShares(profileId.value) });
    showToast(t('profileShares.batchDisableSuccess', { count: res.count ?? 0 }), 'success');
  } catch (err) {
    showToast(err instanceof Error ? err.message : t('profileShares.actionFailed'), 'error');
  } finally {
    batchBusy.value = false;
  }
}

async function handleCleanExpired() {
  if (!profileId.value || batchBusy.value) return;
  batchBusy.value = true;
  try {
    const res = await batchProfileShares(profileId.value, { action: 'clean_expired' });
    await queryClient.invalidateQueries({ queryKey: QUERY_KEYS.profileShares(profileId.value) });
    showToast(t('profileShares.cleanExpiredSuccess', { count: res.count ?? 0 }), 'success');
  } catch (err) {
    showToast(err instanceof Error ? err.message : t('profileShares.actionFailed'), 'error');
  } finally {
    batchBusy.value = false;
  }
}

async function toggleShareIPsPanel(item: ProfileShareItem) {
  if (expandedIPShareId.value === item.id) {
    expandedIPShareId.value = null;
    return;
  }
  expandedIPShareId.value = item.id;
  loadingIPShareId.value = item.id;
  try {
    const rows = await fetchProfileShareIPs(profileId.value, item.id);
    shareIPsMap.value = { ...shareIPsMap.value, [item.id]: rows };
  } catch (err) {
    showToast(err instanceof Error ? err.message : t('profileShares.actionFailed'), 'error');
  } finally {
    loadingIPShareId.value = '';
  }
}

async function handleKickShareIP(item: ProfileShareItem, ipKey: string) {
  kickingIPKey.value = `${item.id}:${ipKey}`;
  try {
    await kickProfileShareIP(profileId.value, item.id, ipKey);
    const nextRows = (shareIPsMap.value[item.id] || []).filter((r) => r.ipKey !== ipKey);
    shareIPsMap.value = { ...shareIPsMap.value, [item.id]: nextRows };
    await queryClient.invalidateQueries({ queryKey: QUERY_KEYS.profileShares(profileId.value) });
    showToast(t('profileShares.kickIpSuccess', { ip: ipKey }), 'success');
  } catch (err) {
    showToast(err instanceof Error ? err.message : t('profileShares.actionFailed'), 'error');
  } finally {
    kickingIPKey.value = '';
  }
}

async function handleCreateShareShortLink(item: ProfileShareItem) {
  if (!profileId.value || shortlinkLoadingId.value) return;
  shortlinkLoadingId.value = item.id;
  try {
    const res = await createShortLink({
      url: buildShareImportUrl(item),
      profileId: profileId.value,
      shareId: item.id,
      saveToProfile: false,
    });
    if (!res.success || !('shortUrl' in res) || !res.shortUrl) {
      showToast(
        ('error' in res && res.error) || ('message' in res && res.message) || t('profileShares.shortlinkFailed'),
        'error',
      );
      return;
    }
    shareShortLinks.value = { ...shareShortLinks.value, [item.id]: res.shortUrl };
    await copyTextToClipboard(res.shortUrl);
    showToast(t('profileShares.shortlinkCreated', { url: res.shortUrl }), 'success');
  } catch (err) {
    showToast(err instanceof Error ? err.message : t('profileShares.shortlinkFailed'), 'error');
  } finally {
    shortlinkLoadingId.value = '';
  }
}

interface ShareFormState {
  remark: string;
  displayName: string;
  token: string;
  enabled: boolean;
  burnAfterRead: boolean;
  maxUses: number;
  graceSeconds: number;
  expireMode: ProfileShareExpireMode;
  durationAmount: number;
  durationUnit: 'hours' | 'days';
  fixedDate: string;
  passcode: string;
  lockedTarget: string;
  hideTrafficInfo: boolean;
  clientPolicy: ProfileShareClientPolicy;
  allowedClients: string[];
  maxUniqueIps: number;
  ipWindowHours: number;
  failAction: ProfileShareFailAction;
}

function defaultFormState(): ShareFormState {
  return {
    remark: '',
    displayName: '',
    token: '',
    enabled: true,
    burnAfterRead: false,
    maxUses: 0,
    graceSeconds: 60,
    expireMode: 'never',
    durationAmount: 24,
    durationUnit: 'hours',
    fixedDate: '',
    passcode: '',
    lockedTarget: LOCKED_TARGET_AUTO,
    hideTrafficInfo: false,
    clientPolicy: 'inherit',
    allowedClients: [],
    maxUniqueIps: 0,
    ipWindowHours: 24,
    failAction: 'disguise',
  };
}

const form = ref<ShareFormState>(defaultFormState());

watch(
  () => [props.show, props.profile?.id],
  ([shown]) => {
    if (!shown) {
      showForm.value = false;
      showFormAdvanced.value = false;
      editingShareId.value = null;
      form.value = defaultFormState();
    }
  },
);

const tokenPreviewUrl = computed(() => {
  const tok = form.value.token.trim() || 'sh_xxxxxxxx';
  return `${originBase.value}/${subPath.value}/${tok}`;
});

const datePresets = computed(() => [
  { label: t('profileModal.expiresPreset7d'), days: 7 },
  { label: t('profileModal.expiresPreset30d'), days: 30 },
  { label: t('profileModal.expiresPreset90d'), days: 90 },
]);

function formatDateFromMs(ms: number | null): string {
  if (!ms || ms <= 0) return '';
  const d = new Date(ms);
  if (Number.isNaN(d.getTime())) return '';
  const yyyy = d.getFullYear();
  const mm = String(d.getMonth() + 1).padStart(2, '0');
  const dd = String(d.getDate()).padStart(2, '0');
  return `${yyyy}-${mm}-${dd}`;
}

function formatDateTime(ms: number | null): string {
  if (!ms || ms <= 0) return '-';
  try {
    return new Date(ms).toLocaleString();
  } catch {
    return String(ms);
  }
}

function openCreateForm() {
  editingShareId.value = null;
  form.value = defaultFormState();
  showFormAdvanced.value = false;
  showForm.value = true;
}

function openEditForm(item: ProfileShareItem) {
  editingShareId.value = item.id;
  const sec = Number(item.expireDurationSec || 0);
  const useDays = sec >= 86400 && sec % 86400 === 0;
  form.value = {
    remark: item.remark || '',
    displayName: item.displayName || '',
    token: item.token || '',
    enabled: item.enabled !== false,
    burnAfterRead: Boolean(item.burnAfterRead),
    maxUses: item.burnAfterRead ? 1 : Number(item.maxUses || 0),
    graceSeconds: Number(item.graceSeconds ?? 60),
    expireMode: item.expireMode || 'never',
    durationAmount: sec > 0 ? (useDays ? sec / 86400 : Math.max(1, Math.round(sec / 3600))) : 24,
    durationUnit: useDays ? 'days' : 'hours',
    fixedDate: item.expireMode === 'fixed' ? formatDateFromMs(item.expiresAt) : '',
    passcode: item.passcode || '',
    lockedTarget: item.lockedTarget ? item.lockedTarget : LOCKED_TARGET_AUTO,
    hideTrafficInfo: Boolean(item.hideTrafficInfo),
    clientPolicy: item.clientPolicy || 'inherit',
    allowedClients: Array.isArray(item.allowedClients) ? [...item.allowedClients] : [],
    maxUniqueIps: Number(item.maxUniqueIps || 0),
    ipWindowHours: Number(item.ipWindowHours || 24),
    failAction: item.failAction || 'disguise',
  };
  showFormAdvanced.value = Boolean(
    item.passcode ||
    item.lockedTarget ||
    item.hideTrafficInfo ||
    item.clientPolicy === 'proxy_only' ||
    (item.allowedClients && item.allowedClients.length > 0) ||
    item.maxUniqueIps > 0 ||
    item.failAction !== 'disguise',
  );
  showForm.value = true;
}

function cancelForm() {
  showForm.value = false;
  editingShareId.value = null;
  form.value = defaultFormState();
}

function applyPreset(preset: 'burn' | 'temp3' | 'week2ip' | 'permanent') {
  if (preset === 'burn') {
    form.value.burnAfterRead = true;
    form.value.maxUses = 1;
    form.value.graceSeconds = 60;
    form.value.expireMode = 'duration';
    form.value.durationAmount = 24;
    form.value.durationUnit = 'hours';
    form.value.maxUniqueIps = 0;
  } else if (preset === 'temp3') {
    form.value.burnAfterRead = false;
    form.value.maxUses = 3;
    form.value.graceSeconds = 60;
    form.value.expireMode = 'after_first_use';
    form.value.durationAmount = 24;
    form.value.durationUnit = 'hours';
    form.value.maxUniqueIps = 0;
  } else if (preset === 'week2ip') {
    form.value.burnAfterRead = false;
    form.value.maxUses = 0;
    form.value.graceSeconds = 60;
    form.value.expireMode = 'duration';
    form.value.durationAmount = 7;
    form.value.durationUnit = 'days';
    form.value.maxUniqueIps = 2;
    form.value.ipWindowHours = 24;
    showFormAdvanced.value = true;
  } else {
    form.value.burnAfterRead = false;
    form.value.maxUses = 0;
    form.value.graceSeconds = 60;
    form.value.expireMode = 'never';
    form.value.maxUniqueIps = 0;
  }
}

function onToggleBurnAfterRead(val: boolean) {
  form.value.burnAfterRead = val;
  if (val) {
    form.value.maxUses = 1;
  }
}

function generateRandomPasscode() {
  const chars = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghjkmnpqrstuvwxyz23456789';
  let out = '';
  for (let i = 0; i < 6; i++) {
    out += chars[Math.floor(Math.random() * chars.length)];
  }
  form.value.passcode = out;
}

function toggleAllowedClient(clientId: string) {
  const idx = form.value.allowedClients.indexOf(clientId);
  if (idx >= 0) {
    form.value.allowedClients.splice(idx, 1);
  } else {
    form.value.allowedClients.push(clientId);
  }
}

async function handleSaveForm() {
  const pid = profileId.value;
  if (!pid || isMutating.value) return;

  const isDurationMode = form.value.expireMode === 'duration' || form.value.expireMode === 'after_first_use';
  const unitSec = form.value.durationUnit === 'days' ? 86400 : 3600;
  const amount = Math.max(1, Math.floor(Number(form.value.durationAmount) || 1));

  if (form.value.expireMode === 'fixed' && !form.value.fixedDate.trim()) {
    showToast(t('profileShares.fixedDateRequired'), 'error');
    return;
  }

  const payload: ProfileSharePayload = {
    remark: form.value.remark.trim(),
    displayName: form.value.displayName.trim(),
    enabled: form.value.enabled,
    burnAfterRead: form.value.burnAfterRead,
    maxUses: form.value.burnAfterRead ? 1 : Math.max(0, Math.floor(Number(form.value.maxUses) || 0)),
    graceSeconds: Math.min(600, Math.max(0, Math.floor(Number(form.value.graceSeconds) || 0))),
    expireMode: form.value.expireMode,
    expireDurationSec: isDurationMode ? amount * unitSec : 0,
    expiresAt: form.value.expireMode === 'fixed' ? form.value.fixedDate.trim() : null,
    passcode: form.value.passcode.trim(),
    lockedTarget: form.value.lockedTarget === LOCKED_TARGET_AUTO ? '' : form.value.lockedTarget,
    hideTrafficInfo: form.value.hideTrafficInfo,
    clientPolicy: form.value.clientPolicy,
    allowedClients: [...form.value.allowedClients],
    maxUniqueIps: Math.max(0, Math.floor(Number(form.value.maxUniqueIps) || 0)),
    ipWindowHours: Math.min(720, Math.max(1, Math.floor(Number(form.value.ipWindowHours) || 24))),
    failAction: form.value.failAction,
  };

  if (form.value.token.trim()) {
    payload.token = form.value.token.trim();
  }

  try {
    if (editingShareId.value) {
      await updateMutation.mutateAsync({ pid, shareId: editingShareId.value, payload });
      showToast(t('profileShares.updatedSuccess'), 'success');
    } else {
      await createMutation.mutateAsync({ pid, payload });
      showToast(t('profileShares.createdSuccess'), 'success');
    }
    cancelForm();
  } catch (err) {
    showToast(err instanceof Error ? err.message : t('profileShares.saveFailed'), 'error');
  }
}

async function handleToggleShareEnabled(item: ProfileShareItem, enabled: boolean) {
  try {
    await updateMutation.mutateAsync({
      pid: profileId.value,
      shareId: item.id,
      payload: { enabled },
    });
  } catch (err) {
    showToast(err instanceof Error ? err.message : t('profileShares.saveFailed'), 'error');
  }
}

async function handleRotateToken(item: ProfileShareItem) {
  try {
    await rotateTokenMutation.mutateAsync({ pid: profileId.value, shareId: item.id });
    showToast(t('profileShares.tokenRotated'), 'success');
  } catch (err) {
    showToast(err instanceof Error ? err.message : t('profileShares.actionFailed'), 'error');
  }
}

async function handleResetUsage(item: ProfileShareItem) {
  try {
    await resetUsageMutation.mutateAsync({ pid: profileId.value, shareId: item.id });
    showToast(t('profileShares.usageReset'), 'success');
  } catch (err) {
    showToast(err instanceof Error ? err.message : t('profileShares.actionFailed'), 'error');
  }
}

async function handleDeleteShare(item: ProfileShareItem) {
  try {
    await deleteMutation.mutateAsync({ pid: profileId.value, shareId: item.id });
    showToast(t('profileShares.deletedSuccess'), 'success');
  } catch (err) {
    showToast(err instanceof Error ? err.message : t('profileShares.actionFailed'), 'error');
  }
}

function buildShareBaseUrl(item: ProfileShareItem): string {
  return `${originBase.value}/${subPath.value}/${item.token}`;
}

function buildShareImportUrl(item: ProfileShareItem): string {
  const base = buildShareBaseUrl(item);
  if (!item.passcode) return base;
  return `${base}?key=${encodeURIComponent(item.passcode)}`;
}

async function handleCopyShareUrl(item: ProfileShareItem) {
  const ok = await copyTextToClipboard(buildShareImportUrl(item));
  showToast(ok ? t('profileShares.linkCopied') : t('copyLink.copyFailed'), ok ? 'success' : 'error');
}

async function handleCopyShareWithPasscode(item: ProfileShareItem) {
  const text = item.passcode
    ? `${buildShareBaseUrl(item)}\n${t('profileShares.passcodeLabel')}: ${item.passcode}`
    : buildShareBaseUrl(item);
  const ok = await copyTextToClipboard(text);
  showToast(ok ? t('profileShares.linkWithKeyCopied') : t('copyLink.copyFailed'), ok ? 'success' : 'error');
}

function handleOpenQr(item: ProfileShareItem) {
  const label = item.remark ? `${props.profile?.name || ''} · ${item.remark}` : props.profile?.name || item.token;
  emit('open-qrcode', {
    title: label,
    url: buildShareImportUrl(item),
  });
}

function statusDotClass(status: string): string {
  if (status === 'active') return 'bg-emerald-500';
  if (status === 'pending') return 'bg-amber-500';
  if (status === 'disabled') return 'bg-fg-subtle';
  return 'bg-red-500';
}

function statusBadgeLabel(status: string): string {
  switch (status) {
    case 'active':
      return t('profileShares.statusActive');
    case 'pending':
      return t('profileShares.statusPending');
    case 'disabled':
      return t('profileShares.statusDisabled');
    case 'expired':
      return t('profileShares.statusExpired');
    case 'burned':
      return t('profileShares.statusBurned');
    case 'exhausted':
      return t('profileShares.statusExhausted');
    default:
      return status;
  }
}

function formatDurationLabel(sec: number): string {
  if (!sec || sec <= 0) return '';
  if (sec >= 86400 && sec % 86400 === 0) {
    return t('profileShares.durationDays', { count: sec / 86400 });
  }
  return t('profileShares.durationHours', { count: Math.max(1, Math.round(sec / 3600)) });
}

function describeShareExpiry(item: ProfileShareItem): string {
  if (item.expireMode === 'never') return t('profileShares.expireNever');
  if (item.expireMode === 'after_first_use' && !item.firstUsedAt) {
    return t('profileShares.expireAfterFirstUsePreview', { duration: formatDurationLabel(item.expireDurationSec) });
  }
  if (item.expiresAt) {
    return formatDateTime(item.expiresAt);
  }
  return t('profileShares.expireNever');
}
</script>

<template>
  <Dialog :open="show" @update:open="emit('update:show', $event)">
    <DialogContent :aria-describedby="undefined" data-testid="profile-shares-modal" size="4xl">
      <DialogHeader>
        <div class="flex items-center justify-between gap-3">
          <div class="flex items-center gap-2.5 min-w-0">
            <Share2 class="h-5 w-5 text-fg-muted shrink-0" />
            <div class="min-w-0">
              <DialogTitle class="truncate">
                {{ t('profileShares.modalTitle', { name: profile?.name || '' }) }}
              </DialogTitle>
              <p class="mt-0.5 text-xs text-fg-muted truncate">
                {{ t('profileShares.modalSubtitle') }}
              </p>
            </div>
          </div>
          <div class="flex items-center gap-2 shrink-0">
            <Button
              v-if="activeModalTab === 'temporary' && !showForm"
              data-testid="share-create-toggle-btn"
              size="sm"
              type="button"
              variant="default"
              @click="openCreateForm"
            >
              <Plus class="h-3.5 w-3.5 shrink-0" />
              <span>{{ t('profileShares.createBtn') }}</span>
            </Button>
            <button
              :aria-label="t('common.close')"
              class="flex h-8 w-8 shrink-0 items-center justify-center rounded-md border border-transparent text-fg-muted transition-colors hover:border-line hover:bg-hover hover:text-fg"
              type="button"
              @click="emit('update:show', false)"
            >
              <X class="h-4 w-4" />
            </button>
          </div>
        </div>
        <div class="mt-3">
          <Tabs
            :model-value="activeModalTab"
            @update:model-value="(val) => (activeModalTab = val === 'members' ? 'members' : 'temporary')"
          >
            <TabsList variant="modal">
              <TabsTrigger data-testid="profile-shares-tab-members" value="members" variant="modal">
                <Users class="h-3.5 w-3.5 mr-1.5" />
                <span>关联用户</span>
              </TabsTrigger>
              <TabsTrigger data-testid="profile-shares-tab-temporary" value="temporary" variant="modal">
                <Flame class="h-3.5 w-3.5 mr-1.5" />
                <span>临时分享</span>
                <span v-if="shares.length > 0" class="ml-1 font-mono text-[10px] opacity-80"
                  >({{ shares.length }})</span
                >
              </TabsTrigger>
            </TabsList>
          </Tabs>
        </div>
      </DialogHeader>

      <DialogBody class="space-y-5">
        <ProfileMembersTab
          v-if="activeModalTab === 'members'"
          :active="show && activeModalTab === 'members'"
          :profile="profile"
          :profile-token="profileToken"
          @open-qrcode="emit('open-qrcode', $event)"
        />

        <template v-else>
          <!-- Mandatory Security Warning when Self-Hosted Source is enabled -->
          <div
            v-if="hasSelfHostedSource"
            class="flex flex-wrap items-center justify-between gap-2.5 rounded-md border border-amber-500/35 bg-amber-500/10 px-3.5 py-2.5 text-xs text-amber-700 dark:text-amber-300"
            data-testid="temporary-share-self-hosted-warning"
          >
            <div class="flex items-start gap-2 min-w-0 flex-1">
              <AlertTriangle class="h-4 w-4 shrink-0 mt-0.5 text-amber-500" />
              <span>
                订阅组裸链与临时分享仅包含机场订阅、独立节点及无认证协议；如需包含自建节点，请通过「关联用户」复制用户专属链接。
              </span>
            </div>
            <button
              class="inline-flex h-7 shrink-0 items-center gap-1 rounded-md border border-amber-500/40 bg-surface px-2.5 text-xs font-medium text-fg hover:bg-hover transition-colors cursor-pointer"
              data-testid="temporary-share-switch-to-members-btn"
              type="button"
              @click="activeModalTab = 'members'"
            >
              <Users class="h-3.5 w-3.5" />
              <span>切换至关联用户</span>
            </button>
          </div>

          <!-- Create / Edit Form -->
          <div
            v-if="showForm"
            class="rounded-lg border border-line-strong bg-inset/40 p-4 space-y-4"
            data-testid="share-editor-form"
          >
            <div class="flex flex-wrap items-center justify-between gap-2">
              <h3 class="text-xs font-semibold uppercase tracking-wider text-fg">
                {{ editingShareId ? t('profileShares.editTitle') : t('profileShares.createTitle') }}
              </h3>
              <div class="flex flex-wrap items-center gap-1.5">
                <button
                  class="h-7 inline-flex items-center justify-center rounded-md border border-line bg-surface px-2 text-[11px] font-medium text-fg-muted hover:border-line-strong hover:text-fg transition-colors cursor-pointer"
                  data-testid="share-preset-burn"
                  type="button"
                  @click="applyPreset('burn')"
                >
                  {{ t('profileShares.presetBurn') }}
                </button>
                <button
                  class="h-7 inline-flex items-center justify-center rounded-md border border-line bg-surface px-2 text-[11px] font-medium text-fg-muted hover:border-line-strong hover:text-fg transition-colors cursor-pointer"
                  data-testid="share-preset-temp3"
                  type="button"
                  @click="applyPreset('temp3')"
                >
                  {{ t('profileShares.presetTemp3') }}
                </button>
                <button
                  class="h-7 inline-flex items-center justify-center rounded-md border border-line bg-surface px-2 text-[11px] font-medium text-fg-muted hover:border-line-strong hover:text-fg transition-colors cursor-pointer"
                  data-testid="share-preset-7d-2ip"
                  type="button"
                  @click="applyPreset('week2ip')"
                >
                  {{ t('profileShares.presetWeek2Ip') }}
                </button>
                <button
                  class="h-7 inline-flex items-center justify-center rounded-md border border-line bg-surface px-2 text-[11px] font-medium text-fg-muted hover:border-line-strong hover:text-fg transition-colors cursor-pointer"
                  data-testid="share-preset-permanent"
                  type="button"
                  @click="applyPreset('permanent')"
                >
                  {{ t('profileShares.presetPermanent') }}
                </button>
              </div>
            </div>

            <div class="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
              <div>
                <Label class="mb-1" for="share-remark">{{ t('profileShares.remarkLabel') }}</Label>
                <Input size="sm"
                  id="share-remark"
                  v-model="form.remark"
                  :placeholder="t('profileShares.remarkPlaceholder')"
                />
              </div>
              <div>
                <Label class="mb-1" for="share-display-name">{{ t('profileShares.displayNameLabel') }}</Label>
                <Input size="sm"
                  id="share-display-name"
                  v-model="form.displayName"
                  :placeholder="t('profileShares.displayNamePlaceholder')"
                />
              </div>
              <div class="sm:col-span-2">
                <Label class="mb-1" for="share-custom-token">{{ t('profileShares.tokenLabel') }}</Label>
                <Input size="sm"
                  id="share-custom-token"
                  v-model="form.token"
                  :placeholder="t('profileShares.tokenPlaceholder')"
                  class="font-mono"
                />
                <p class="mt-1 text-[11px] text-fg-subtle font-mono truncate">
                  {{ tokenPreviewUrl }}
                </p>
              </div>
            </div>

            <!-- Burn & Usage Limits -->
            <div class="grid grid-cols-1 sm:grid-cols-3 gap-3.5 pt-2 border-t border-line">
              <div class="flex items-center justify-between gap-2 rounded-md border border-line bg-surface px-3 py-2">
                <div class="flex items-center gap-1 min-w-0">
                  <span class="text-xs font-medium text-fg truncate">{{ t('profileShares.burnAfterReadLabel') }}</span>
                  <SettingHelpTip :content="t('profileShares.burnAfterReadHint')" />
                </div>
                <Switch
                  :aria-label="t('profileShares.burnAfterReadLabel')"
                  :model-value="form.burnAfterRead"
                  class="shrink-0"
                  data-testid="share-burn-switch"
                  @update:model-value="onToggleBurnAfterRead"
                />
              </div>
              <div>
                <div class="flex items-center gap-1.5 mb-1">
                  <Label for="share-max-uses">{{ t('profileShares.maxUsesLabel') }}</Label>
                  <SettingHelpTip :content="t('profileShares.maxUsesHint')" />
                </div>
                <Input size="sm"
                  id="share-max-uses"
                  v-model.number="form.maxUses"
                  :disabled="form.burnAfterRead"
                  class="font-mono"
                  data-testid="share-max-uses-input"
                  min="0"
                  type="number"
                />
              </div>
              <div>
                <div class="flex items-center gap-1.5 mb-1">
                  <Label for="share-grace-seconds">{{ t('profileShares.graceSecondsLabel') }}</Label>
                  <SettingHelpTip :content="t('profileShares.graceSecondsHint')" />
                </div>
                <Input size="sm"
                  id="share-grace-seconds"
                  v-model.number="form.graceSeconds"
                  class="font-mono"
                  max="600"
                  min="0"
                  type="number"
                />
              </div>
            </div>

            <!-- Expiry Policy -->
            <div class="grid grid-cols-1 sm:grid-cols-3 gap-3.5 pt-2 border-t border-line">
              <div>
                <Label class="mb-1">{{ t('profileShares.expireModeLabel') }}</Label>
                <Select
                  :model-value="form.expireMode"
                  @update:model-value="form.expireMode = String($event) as ProfileShareExpireMode"
                >
                  <SelectTrigger data-testid="share-expire-mode-select" size="sm">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="never">{{ t('profileShares.expireModeNever') }}</SelectItem>
                    <SelectItem value="duration">{{ t('profileShares.expireModeDuration') }}</SelectItem>
                    <SelectItem value="after_first_use">{{ t('profileShares.expireModeAfterFirstUse') }}</SelectItem>
                    <SelectItem value="fixed">{{ t('profileShares.expireModeFixed') }}</SelectItem>
                  </SelectContent>
                </Select>
              </div>

              <template v-if="form.expireMode === 'duration' || form.expireMode === 'after_first_use'">
                <div>
                  <Label class="mb-1" for="share-duration-amount">{{ t('profileShares.durationAmountLabel') }}</Label>
                  <Input size="sm"
                    id="share-duration-amount"
                    v-model.number="form.durationAmount"
                    class="font-mono"
                    min="1"
                    type="number"
                  />
                </div>
                <div>
                  <Label class="mb-1">{{ t('profileShares.durationUnitLabel') }}</Label>
                  <Select
                    :model-value="form.durationUnit"
                    @update:model-value="form.durationUnit = String($event) as 'hours' | 'days'"
                  >
                    <SelectTrigger size="sm">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="hours">{{ t('profileShares.unitHours') }}</SelectItem>
                      <SelectItem value="days">{{ t('profileShares.unitDays') }}</SelectItem>
                    </SelectContent>
                  </Select>
                </div>
              </template>

              <div v-else-if="form.expireMode === 'fixed'" class="sm:col-span-2">
                <Label class="mb-1">{{ t('profileShares.fixedDateLabel') }}</Label>
                <DatePicker
                  :model-value="form.fixedDate"
                  :placeholder="t('profileModal.expiresPlaceholder')"
                  :presets="datePresets"
                  size="sm"
                  @update:model-value="form.fixedDate = $event"
                />
              </div>
            </div>

            <!-- Collapsible Advanced Security & Overrides -->
            <div class="rounded-md border border-line bg-surface overflow-hidden">
              <button
                :aria-expanded="showFormAdvanced"
                class="flex w-full items-center justify-between gap-2 px-3 py-2 text-left text-xs font-medium text-fg hover:bg-hover/40 transition-colors cursor-pointer"
                type="button"
                @click="showFormAdvanced = !showFormAdvanced"
              >
                <span class="inline-flex items-center gap-1.5">
                  <Shield class="h-3.5 w-3.5 text-fg-muted" />
                  {{ t('profileShares.advancedTitle') }}
                </span>
                <ChevronDown
                  :class="{ 'rotate-180': showFormAdvanced }"
                  class="h-3.5 w-3.5 text-fg-muted transition-transform"
                />
              </button>

              <div v-show="showFormAdvanced" class="border-t border-line p-3 space-y-3.5">
                <div class="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
                  <div>
                    <Label class="mb-1" for="share-passcode">{{ t('profileShares.passcodeLabel') }}</Label>
                    <div class="flex items-center gap-1.5">
                      <Input size="sm"
                        id="share-passcode"
                        v-model="form.passcode"
                        :placeholder="t('profileShares.passcodePlaceholder')"
                        class="font-mono"
                      />
                      <Button class="shrink-0" size="sm" type="button" variant="secondary" @click="generateRandomPasscode">
                        <KeyRound class="h-3.5 w-3.5" />
                        <span>{{ t('profileShares.generatePasscode') }}</span>
                      </Button>
                    </div>
                  </div>

                  <div>
                    <Label class="mb-1">{{ t('profileShares.lockedTargetLabel') }}</Label>
                    <Select :model-value="form.lockedTarget" @update:model-value="form.lockedTarget = String($event)">
                      <SelectTrigger size="sm">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem v-for="opt in LOCKED_TARGET_OPTIONS" :key="opt.value" :value="opt.value">
                          {{ 'labelKey' in opt ? t(opt.labelKey) : opt.label }}
                        </SelectItem>
                      </SelectContent>
                    </Select>
                  </div>

                  <div
                    class="flex items-center justify-between gap-2 rounded-md border border-line bg-inset/40 px-3 py-2"
                  >
                    <div class="flex items-center gap-1 min-w-0">
                      <span class="text-xs font-medium text-fg truncate">{{ t('profileShares.hideTrafficLabel') }}</span>
                      <SettingHelpTip :content="t('profileShares.hideTrafficHint')" />
                    </div>
                    <Switch
                      :aria-label="t('profileShares.hideTrafficLabel')"
                      :model-value="form.hideTrafficInfo"
                      class="shrink-0"
                      @update:model-value="form.hideTrafficInfo = Boolean($event)"
                    />
                  </div>

                  <div>
                    <Label class="mb-1">{{ t('profileShares.clientPolicyLabel') }}</Label>
                    <Select
                      :model-value="form.clientPolicy"
                      @update:model-value="form.clientPolicy = String($event) as ProfileShareClientPolicy"
                    >
                      <SelectTrigger size="sm">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="inherit">{{ t('profileShares.clientPolicyInherit') }}</SelectItem>
                        <SelectItem value="proxy_only">{{ t('profileShares.clientPolicyProxyOnly') }}</SelectItem>
                      </SelectContent>
                    </Select>
                  </div>

                  <div>
                    <Label class="mb-1" for="share-max-ips">{{ t('profileShares.maxUniqueIpsLabel') }}</Label>
                    <Input size="sm"
                      id="share-max-ips"
                      v-model.number="form.maxUniqueIps"
                      class="font-mono"
                      min="0"
                      type="number"
                    />
                  </div>

                  <div>
                    <Label class="mb-1" for="share-ip-window">{{ t('profileShares.ipWindowHoursLabel') }}</Label>
                    <Input size="sm"
                      id="share-ip-window"
                      v-model.number="form.ipWindowHours"
                      class="font-mono"
                      max="720"
                      min="1"
                      type="number"
                    />
                  </div>

                  <div class="sm:col-span-2">
                    <Label class="mb-1">{{ t('profileShares.failActionLabel') }}</Label>
                    <Select
                      :model-value="form.failAction"
                      @update:model-value="form.failAction = String($event) as ProfileShareFailAction"
                    >
                      <SelectTrigger size="sm">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="disguise">{{ t('profileShares.failActionDisguise') }}</SelectItem>
                        <SelectItem value="notice_node">{{ t('profileShares.failActionNoticeNode') }}</SelectItem>
                      </SelectContent>
                    </Select>
                  </div>

                  <div class="sm:col-span-2">
                    <div class="flex items-center gap-1.5 mb-1.5">
                      <Label>{{ t('profileShares.allowedClientsLabel') }}</Label>
                      <SettingHelpTip :content="t('profileShares.allowedClientsHint')" />
                    </div>
                    <div class="flex flex-wrap gap-1.5">
                      <button
                        v-for="clientOpt in CLIENT_FAMILY_OPTIONS"
                        :key="clientOpt.id"
                        :class="
                          form.allowedClients.includes(clientOpt.id)
                            ? 'border-accent bg-accent text-accent-fg'
                            : 'border-line bg-transparent text-fg-muted hover:border-line-strong hover:text-fg'
                        "
                        class="h-7 inline-flex items-center justify-center rounded-md border px-2 text-[11px] font-medium transition-colors cursor-pointer"
                        type="button"
                        @click="toggleAllowedClient(clientOpt.id)"
                      >
                        {{ clientOpt.label }}
                      </button>
                    </div>
                  </div>
                </div>
              </div>
            </div>

            <div class="flex items-center justify-end gap-2 pt-2">
              <Button size="sm" type="button" variant="secondary" @click="cancelForm">
                {{ t('actions.cancel') }}
              </Button>
              <Button
                :disabled="isMutating"
                data-testid="share-form-submit"
                size="sm"
                type="button"
                variant="default"
                @click="handleSaveForm"
              >
                {{ editingShareId ? t('actions.save') : t('profileShares.createConfirmBtn') }}
              </Button>
            </div>
          </div>

          <!-- Shares List -->
          <div v-if="isLoading" class="py-8 text-center text-xs text-fg-muted">
            {{ t('common.loading') }}
          </div>
          <div
            v-else-if="shares.length === 0"
            class="rounded-lg border border-dashed border-line px-6 py-10 text-center space-y-2"
            data-testid="profile-shares-empty"
          >
            <p class="text-sm font-medium text-fg">{{ t('profileShares.emptyTitle') }}</p>
            <p class="text-xs text-fg-muted">{{ t('profileShares.emptyDesc') }}</p>
          </div>
          <div v-else class="space-y-3">
            <div
              class="flex flex-wrap items-center justify-between gap-2 rounded-md border border-line bg-inset/40 px-3 py-2"
            >
              <div class="flex flex-wrap items-center gap-2 text-xs text-fg-muted">
                <span v-if="selectedIds.length > 0">{{
                  t('profileShares.selectedCount', { count: selectedIds.length })
                }}</span>
                <span v-else>{{ t('profileShares.totalCount', { count: shares.length }) }}</span>
              </div>
              <div class="flex flex-wrap items-center gap-1.5">
                <Button
                  v-if="selectedIds.length > 0"
                  :disabled="batchBusy"
                  data-testid="shares-batch-disable-btn"
                  size="sm"
                  type="button"
                  variant="secondary"
                  @click="handleBatchDisable"
                >
                  <span>{{ t('profileShares.batchDisableBtn') }}</span>
                </Button>
                <Button
                  :disabled="batchBusy"
                  data-testid="shares-clean-expired-btn"
                  size="sm"
                  type="button"
                  variant="secondary"
                  @click="handleCleanExpired"
                >
                  <Sparkles class="h-3.5 w-3.5" />
                  <span>{{ t('profileShares.cleanExpiredBtn') }}</span>
                </Button>
              </div>
            </div>

            <div
              v-for="item in shares"
              :key="item.id"
              :data-testid="`share-item-${item.id}`"
              class="rounded-lg border border-line bg-surface p-3.5 space-y-2.5"
            >
              <div class="flex flex-wrap items-start justify-between gap-2">
                <div class="min-w-0 flex-1 space-y-1">
                  <div class="flex flex-wrap items-center gap-1.5">
                    <Checkbox
                      :aria-label="t('profileShares.selectShareAria')"
                      :model-value="selectedIds.includes(item.id)"
                      class="h-3.5 w-3.5"
                      @update:model-value="toggleSelectShare(item.id)"
                    />
                    <span
                      class="inline-flex h-5 items-center gap-1.5 rounded-sm border border-line px-2 text-[11px] font-medium text-fg"
                    >
                      <span :class="statusDotClass(item.status)" class="h-1.5 w-1.5 rounded-full"></span>
                      <span>{{ statusBadgeLabel(item.status) }}</span>
                    </span>
                    <span class="text-sm font-semibold text-fg truncate">
                      {{ item.remark || item.displayName || item.token }}
                    </span>
                    <span
                      v-if="item.burnAfterRead"
                      class="inline-flex h-5 items-center gap-1 rounded-sm border border-amber-500/40 bg-amber-500/10 px-1.5 text-[11px] font-medium text-amber-600 dark:text-amber-400"
                    >
                      <Flame class="h-3 w-3" />
                      <span>{{ t('profileShares.burnBadge') }}</span>
                    </span>
                    <span
                      v-if="item.passcode"
                      class="inline-flex h-5 items-center gap-1 rounded-sm border border-line px-1.5 text-[11px] font-mono text-fg-muted"
                    >
                      <Lock class="h-3 w-3" />
                      <span>{{ item.passcode }}</span>
                    </span>
                    <span
                      v-if="item.lockedTarget"
                      class="inline-flex h-5 items-center rounded-sm border border-line px-1.5 text-[11px] font-mono text-fg-muted"
                    >
                      {{ item.lockedTarget }}
                    </span>
                    <span
                      v-if="item.hideTrafficInfo"
                      class="inline-flex h-5 items-center rounded-sm border border-line px-1.5 text-[11px] text-fg-muted"
                    >
                      {{ t('profileShares.hideTrafficBadge') }}
                    </span>
                  </div>
                  <div class="text-xs font-mono text-fg-muted truncate select-all">
                    {{ buildShareBaseUrl(item) }}
                  </div>
                </div>

                <div class="flex items-center gap-1.5 shrink-0">
                  <Switch
                    :aria-label="t('profiles.enable')"
                    :model-value="item.enabled"
                    @update:model-value="handleToggleShareEnabled(item, Boolean($event))"
                  />
                </div>
              </div>

              <div class="flex flex-wrap items-center gap-x-4 gap-y-1 text-[11px] text-fg-muted font-mono">
                <span>
                  {{ t('profileShares.usageCounter') }}: {{ item.usedCount }} /
                  {{ item.burnAfterRead ? 1 : item.maxUses > 0 ? item.maxUses : '∞' }}
                </span>
                <span v-if="item.maxUniqueIps > 0">
                  {{ t('profileShares.ipCounter') }}: {{ item.activeIpCount }} / {{ item.maxUniqueIps }} ({{
                    item.ipWindowHours
                  }}h)
                </span>
                <span>{{ t('profileShares.expiryLabel') }}: {{ describeShareExpiry(item) }}</span>
                <span v-if="item.lastUsedAt">
                  {{ t('profileShares.lastUsedLabel') }}: {{ item.lastUsedIp || '-' }} ·
                  {{ formatDateTime(item.lastUsedAt) }}
                </span>
              </div>

              <div class="flex flex-wrap items-center justify-between gap-2 pt-2 border-t border-line">
                <div class="flex flex-wrap items-center gap-1.5">
                  <Button size="sm" type="button" variant="secondary" @click="handleCopyShareUrl(item)">
                    <Copy class="h-3.5 w-3.5" />
                    <span>{{ t('profileShares.copyLinkBtn') }}</span>
                  </Button>
                  <Button
                    v-if="item.passcode"
                    size="sm"
                    type="button"
                    variant="secondary"
                    @click="handleCopyShareWithPasscode(item)"
                  >
                    <KeyRound class="h-3.5 w-3.5" />
                    <span>{{ t('profileShares.copyWithKeyBtn') }}</span>
                  </Button>
                  <Button size="sm" type="button" variant="secondary" @click="handleOpenQr(item)">
                    <QrCode class="h-3.5 w-3.5" />
                    <span>{{ t('actions.showQrCode') }}</span>
                  </Button>
                  <Button
                    :disabled="shortlinkLoadingId === item.id"
                    data-testid="share-shortlink-btn"
                    size="sm"
                    type="button"
                    variant="secondary"
                    @click="handleCreateShareShortLink(item)"
                  >
                    <Link2 class="h-3.5 w-3.5" />
                    <span>{{
                      shareShortLinks[item.id] ? t('profileShares.shortlinkReadyBtn') : t('profileShares.shortlinkBtn')
                    }}</span>
                  </Button>
                  <Button
                    data-testid="share-ips-toggle-btn"
                    size="sm"
                    type="button"
                    variant="secondary"
                    @click="toggleShareIPsPanel(item)"
                  >
                    <Network class="h-3.5 w-3.5" />
                    <span>{{ t('profileShares.ipsBtn', { count: item.activeIpCount || 0 }) }}</span>
                  </Button>
                </div>

                <div class="flex items-center gap-1">
                  <ConfirmPopover
                    :confirm-text="t('profileShares.resetUsageConfirmBtn')"
                    :description="t('profileShares.resetUsageConfirmDesc')"
                    :title="t('profileShares.resetUsageConfirmTitle')"
                    variant="primary"
                    @confirm="handleResetUsage(item)"
                  >
                    <template #trigger="{ toggle }">
                      <button
                        :title="t('profileShares.resetUsageBtn')"
                        class="flex h-7 w-7 items-center justify-center rounded-md border border-transparent text-fg-muted hover:border-line hover:bg-hover hover:text-fg transition-colors cursor-pointer"
                        type="button"
                        @click.stop="toggle"
                      >
                        <RotateCcw class="h-3.5 w-3.5" />
                      </button>
                    </template>
                  </ConfirmPopover>

                  <ConfirmPopover
                    :confirm-text="t('profileShares.rotateTokenConfirmBtn')"
                    :description="t('profileShares.rotateTokenConfirmDesc')"
                    :title="t('profileShares.rotateTokenConfirmTitle')"
                    @confirm="handleRotateToken(item)"
                  >
                    <template #trigger="{ toggle }">
                      <button
                        :title="t('profileShares.rotateTokenBtn')"
                        class="flex h-7 w-7 items-center justify-center rounded-md border border-transparent text-fg-muted hover:border-line hover:bg-hover hover:text-fg transition-colors cursor-pointer"
                        type="button"
                        @click.stop="toggle"
                      >
                        <RefreshCw class="h-3.5 w-3.5" />
                      </button>
                    </template>
                  </ConfirmPopover>

                  <button
                    :title="t('actions.edit')"
                    class="flex h-7 w-7 items-center justify-center rounded-md border border-transparent text-fg-muted hover:border-line hover:bg-hover hover:text-fg transition-colors cursor-pointer"
                    type="button"
                    @click="openEditForm(item)"
                  >
                    <Pencil class="h-3.5 w-3.5" />
                  </button>

                  <ConfirmPopover
                    :confirm-text="t('actions.delete')"
                    :description="t('profileShares.deleteConfirmDesc')"
                    :title="t('profileShares.deleteConfirmTitle')"
                    @confirm="handleDeleteShare(item)"
                  >
                    <template #trigger="{ toggle }">
                      <button
                        :title="t('actions.delete')"
                        class="flex h-7 w-7 items-center justify-center rounded-md border border-transparent text-fg-muted hover:border-red-500/40 hover:bg-red-500/10 hover:text-red-500 transition-colors cursor-pointer"
                        type="button"
                        @click.stop="toggle"
                      >
                        <Trash2 class="h-3.5 w-3.5" />
                      </button>
                    </template>
                  </ConfirmPopover>
                </div>
              </div>

              <div v-if="shareShortLinks[item.id]" class="text-[11px] font-mono text-sky-400 truncate">
                Sink: {{ shareShortLinks[item.id] }}
              </div>

              <div
                v-if="expandedIPShareId === item.id"
                class="rounded-md border border-line bg-inset/50 p-2.5 space-y-1.5"
                data-testid="share-ips-panel"
              >
                <div v-if="loadingIPShareId === item.id" class="text-[11px] text-fg-muted">
                  {{ t('common.loading') }}
                </div>
                <div v-else-if="(shareIPsMap[item.id] || []).length === 0" class="text-[11px] text-fg-muted">
                  {{ t('profileShares.ipsEmpty') }}
                </div>
                <div
                  v-for="ipRow in shareIPsMap[item.id] || []"
                  v-else
                  :key="ipRow.ipKey"
                  class="flex items-center justify-between gap-2 text-[11px] font-mono"
                >
                  <div class="min-w-0 truncate text-fg">
                    {{ ipRow.ipKey }}
                    <span class="text-fg-muted ml-2">{{
                      t('profileShares.ipHitCount', { count: ipRow.hitCount })
                    }}</span>
                  </div>
                  <button
                    :disabled="kickingIPKey === `${item.id}:${ipRow.ipKey}`"
                    class="inline-flex h-6 px-2 items-center gap-1 rounded-sm border border-red-500/30 bg-red-500/10 text-[10px] font-medium text-red-400 hover:bg-red-500/20 transition-colors cursor-pointer"
                    data-testid="share-ip-kick-btn"
                    type="button"
                    @click="handleKickShareIP(item, ipRow.ipKey)"
                  >
                    <UserX class="h-3 w-3" />
                    <span>{{ t('profileShares.kickIpBtn') }}</span>
                  </button>
                </div>
              </div>
            </div>
          </div>
        </template>
      </DialogBody>
    </DialogContent>
  </Dialog>
</template>

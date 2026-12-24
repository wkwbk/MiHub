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
import { useProfileSharesQuery } from '@/queries/useProfileSharesQuery.js';
import { createShortLink } from '@/lib/api/resources.js';
import { batchProfileShares, fetchProfileShareIPs, kickProfileShareIP } from '@/lib/api/shares.js';
import { QUERY_KEYS, resolveComponentQueryClient } from '@/lib/query-client.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { useI18n } from '@/i18n/index.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import { normalizeSubPath } from '@/core/domain/reserved-paths.js';

export const LOCKED_TARGET_AUTO = '__auto__';

export const CLIENT_FAMILY_OPTIONS = [
  { id: 'clash', label: 'Clash / Mihomo' },
  { id: 'singbox', label: 'Sing-Box' },
  { id: 'shadowrocket', label: 'Shadowrocket' },
  { id: 'surge', label: 'Surge' },
  { id: 'loon', label: 'Loon' },
  { id: 'quanx', label: 'Quantumult X' },
  { id: 'v2ray', label: 'V2Ray / v2rayN' },
] as const;

export const LOCKED_TARGET_OPTIONS = [
  { value: LOCKED_TARGET_AUTO, labelKey: 'profileShares.targetAuto' },
  { value: 'clash', label: 'Clash / Mihomo' },
  { value: 'singbox', label: 'Sing-Box' },
  { value: 'surge', label: 'Surge' },
  { value: 'loon', label: 'Loon' },
  { value: 'quanx', label: 'Quantumult X' },
  { value: 'base64', label: 'V2Ray / Base64' },
  { value: 'nodes', label: 'Plain Nodes' },
] as const;

export interface ProfileSharesModalProps {
  show: boolean;
  profile: ProfileConfig | null;
  profileToken: string | null;
}

export interface ProfileSharesModalEmit {
  (event: 'update:show', value: boolean): void;
  (event: 'open-qrcode', payload: { title: string; url: string }): void;
}

export interface ShareFormState {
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

export function useProfileSharesModal(props: ProfileSharesModalProps, emit: ProfileSharesModalEmit) {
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

  const shares = computed<ProfileShareItem[]>(() =>
    (sharesQuery.data.value || []).filter((s) => s.shareKind !== 'member'),
  );
  const hasSelfHostedSource = computed(() => Boolean(props.profile?.selfHostedSource?.enabled));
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
    const length = 6;
    let out = '';
    if (typeof globalThis.crypto?.getRandomValues === 'function') {
      const randomBytes = new Uint32Array(length);
      globalThis.crypto.getRandomValues(randomBytes);
      for (let i = 0; i < length; i++) {
        out += chars[randomBytes[i] % chars.length];
      }
    } else {
      for (let i = 0; i < length; i++) {
        out += chars[Math.floor(Math.random() * chars.length)];
      }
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

  function describeShareMeta(item: ProfileShareItem): string {
    const maxLabel = item.burnAfterRead ? 1 : item.maxUses > 0 ? item.maxUses : '∞';
    const parts: string[] = [t('profileShares.usageCount', { used: item.usedCount, max: maxLabel })];
    if (item.maxUniqueIps > 0) {
      parts.push(`${item.activeIpCount}/${item.maxUniqueIps} IP (${item.ipWindowHours}h)`);
    }
    parts.push(describeShareExpiry(item));
    if (item.burnAfterRead) parts.push(t('profileShares.burnBadge'));
    if (item.passcode) parts.push(`${t('profileShares.passcodeLabel')} ${item.passcode}`);
    if (item.lockedTarget) parts.push(item.lockedTarget);
    if (item.hideTrafficInfo) parts.push(t('profileShares.hideTrafficBadge'));
    if (item.lastUsedAt && item.lastUsedIp) parts.push(item.lastUsedIp);
    return parts.join(' · ');
  }

  return {
    t,
    subPath,
    shares,
    hasSelfHostedSource,
    isLoading,
    isMutating,
    showForm,
    showFormAdvanced,
    editingShareId,
    selectedIds,
    batchBusy,
    expandedIPShareId,
    loadingIPShareId,
    kickingIPKey,
    shareIPsMap,
    shortlinkLoadingId,
    shareShortLinks,
    form,
    datePresets,
    toggleSelectShare,
    handleBatchDisable,
    handleCleanExpired,
    toggleShareIPsPanel,
    handleKickShareIP,
    handleCreateShareShortLink,
    formatDateTime,
    openCreateForm,
    openEditForm,
    cancelForm,
    applyPreset,
    onToggleBurnAfterRead,
    generateRandomPasscode,
    toggleAllowedClient,
    handleSaveForm,
    handleToggleShareEnabled,
    handleRotateToken,
    handleResetUsage,
    handleDeleteShare,
    buildShareBaseUrl,
    handleCopyShareUrl,
    handleCopyShareWithPasscode,
    handleOpenQr,
    statusDotClass,
    statusBadgeLabel,
    describeShareMeta,
  };
}

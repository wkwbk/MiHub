<script lang="ts" setup>
import { computed, defineAsyncComponent, inject, nextTick, reactive, ref, watch } from 'vue';
import { routeLocationKey, routerKey } from 'vue-router';
import {
  ArrowRight,
  ChevronDown,
  Copy,
  Download,
  FileText,
  FlaskConical,
  Globe,
  KeyRound,
  Link2,
  Loader2,
  Pencil,
  Plus,
  QrCode,
  RefreshCw,
  Share2,
  Shield,
  Trash2,
  X,
} from '@lucide/vue';
import PanelHeaderCard from '@/components/shared/PanelHeaderCard.vue';
import { FilterChip } from '@/components/ui/filter-chip/index.js';
import { Badge } from '@/components/ui/badge/index.js';
import { SearchInput } from '@/components/ui/search-input/index.js';
import type {
  ProfileConfig,
  SubUserKind,
  UserSubClientPolicy,
  UserSubExpireMode,
  UserSubFailAction,
} from '@/core/types.js';
import {
  createSubUser,
  deleteSubUser,
  updateSubUser,
  type SubUserOutletItem,
  type UpsertSubUserPayload,
} from '@/lib/api/members.js';
import { normalizeSubPath } from '@/core/domain/reserved-paths.js';
import { buildPanelPath } from '@/utils/panel-path.js';
import { useDataStore } from '@/stores/useDataStore.js';
import { useSettingsStore } from '@/stores/useSettingsStore.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { useMembersSnapshotQuery } from '@/queries/useMembersQueries.js';
import { useListPagination } from '@/composables/useListPagination.js';
import { useI18n } from '@/i18n/index.js';
import { resolveComponentQueryClient } from '@/lib/query-client.js';
import { scrollToPaginationStart } from '@/utils/scroll.js';
import { Button } from '@/components/ui/button/index.js';
import EmptyState from '@/components/ui/EmptyState.vue';
import PanelPagination from '@/components/shared/PanelPagination.vue';
import { Input } from '@/components/ui/input/index.js';
import { Label } from '@/components/ui/label/index.js';
import { Textarea } from '@/components/ui/textarea/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import DatePicker from '@/components/ui/DatePicker.vue';
import TagInput from '@/components/ui/TagInput.vue';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import { isValidHttpUrlString } from '@/core/utils/url-validators.js';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import {
  Dialog,
  DialogBody,
  DialogCloseButton,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogSubheader,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
import { confirmAction } from '@/composables/useConfirm.js';
import { openContextMenu, type ContextMenuItem } from '@/composables/useContextMenu.js';
import MoreActionsMenu from '@/components/shared/MoreActionsMenu.vue';
import TabSkeleton from '@/components/ui/TabSkeleton.vue';
import { DropdownMenuItem, DropdownMenuSeparator } from '@/components/ui/dropdown-menu/index.js';

const QRCodeModal = defineAsyncComponent(() => import('@/components/modals/QRCodeModal.vue'));
const LogModal = defineAsyncComponent(() => import('@/components/modals/LogModal.vue'));
const SubscriptionSimulateModal = defineAsyncComponent(
  () => import('@/components/modals/SubscriptionSimulateModal.vue'),
);
const UserSubscriptionLinkModal = defineAsyncComponent(
  () => import('@/components/modals/UserSubscriptionLinkModal.vue'),
);
const UserTokenSecurityModal = defineAsyncComponent(() => import('@/components/modals/UserTokenSecurityModal.vue'));
const ResourceExportModal = defineAsyncComponent(() => import('@/components/modals/ResourceExportModal.vue'));

const exportModalOpen = ref(false);

const { t, locale } = useI18n();
const dataStore = useDataStore();
const settingsStore = useSettingsStore();
const { showToast } = useToastStore();
const router = inject(routerKey, null);
const route = inject(routeLocationKey, null);

function goToProfiles() {
  if (router && typeof router.push === 'function') {
    void router.push({ path: buildPanelPath('/subscriptions'), query: { tab: 'profiles' } });
  }
}

const queryClient = resolveComponentQueryClient();
const membersQuery = useMembersSnapshotQuery({ queryClient });
const hasLoaded = computed(() => membersQuery.data.value !== undefined || membersQuery.isFetched.value);
const loading = computed(() => membersQuery.isFetching.value);
const busyId = ref('');
const items = computed<SubUserOutletItem[]>(() => membersQuery.data.value?.items ?? []);

watch(
  () => membersQuery.error.value,
  (err) => {
    if (err && membersQuery.data.value === undefined) {
      showToast(err instanceof Error ? err.message : t('members.toastLoadFailed'), 'error');
    }
  },
);

const searchQuery = ref('');
const kindFilter = ref<'all' | SubUserKind>('all');

const planFilterId = computed(() => {
  const raw = route?.query?.planId;
  return typeof raw === 'string' ? raw.trim() : '';
});

function clearPlanFilter() {
  if (!router || typeof router.replace !== 'function' || !route) return;
  const nextQuery = { ...route.query };
  delete nextQuery.planId;
  void router.replace({ query: nextQuery });
}

// QR code modal state
const qrModalOpen = ref(false);
const qrTitle = ref('');
const qrUrl = ref('');

// User subscription link & token security modal states
const linkModalOpen = ref(false);
const linkModalMemberId = ref('');
const linkModalItem = computed<SubUserOutletItem | null>(
  () => items.value.find((x) => x.user.id === linkModalMemberId.value) || null,
);

const securityModalOpen = ref(false);
const securityModalMemberId = ref('');
const securityModalItem = computed<SubUserOutletItem | null>(
  () => items.value.find((x) => x.user.id === securityModalMemberId.value) || null,
);

// Per-user access log modal state
const logModalOpen = ref(false);
const logModalUserId = ref('');
const logModalUserName = ref('');

function openUserLogs(item: SubUserOutletItem) {
  logModalUserId.value = item.user.id;
  logModalUserName.value = item.user.name || item.user.id;
  logModalOpen.value = true;
}

// Per-user client simulation modal state
const simulateModalOpen = ref(false);
const simulateModalMemberId = ref('');
const simulateModalMember = computed<SubUserOutletItem | null>(
  () => items.value.find((x) => x.user.id === simulateModalMemberId.value) || null,
);

function openSimulateModal(item: SubUserOutletItem) {
  simulateModalMemberId.value = item.user.id;
  simulateModalOpen.value = true;
}

function openLinkModal(item: SubUserOutletItem) {
  linkModalMemberId.value = item.user.id;
  linkModalOpen.value = true;
}

function openSecurityModal(item: SubUserOutletItem) {
  securityModalMemberId.value = item.user.id;
  securityModalOpen.value = true;
}

// Create / Edit subscription user dialog
const UNBOUND_PLAN_VALUE = '__unbound__';
const memberDialogOpen = ref(false);
const memberDialogTab = ref<'basic' | 'policies'>('basic');
const editingMemberId = ref<string | null>(null);
const savingMember = ref(false);
const showAdvancedPolicies = ref(false);

const CLIENT_FAMILY_OPTIONS = [
  { id: 'clash', label: 'Clash / Mihomo' },
  { id: 'singbox', label: 'Sing-Box' },
  { id: 'shadowrocket', label: 'Shadowrocket' },
  { id: 'surge', label: 'Surge' },
  { id: 'loon', label: 'Loon' },
  { id: 'quanx', label: 'Quantumult X' },
  { id: 'v2ray', label: 'V2Ray / v2rayN' },
] as const;

const subExpiryPresets = computed(() => [
  { label: t('profileModal.expiresPreset7d'), days: 7 },
  { label: t('profileModal.expiresPreset30d'), days: 30 },
  { label: t('profileModal.expiresPreset90d'), days: 90 },
  { label: t('profileModal.expiresPreset1y'), years: 1 },
]);

const memberForm = reactive({
  kind: 'standard' as SubUserKind,
  planId: '',
  name: '',
  description: '',
  enabled: true,
  token: '',
  tags: [] as string[],
  burnAfterRead: false,
  maxUses: 0,
  graceSeconds: 0,
  expireMode: 'never' as UserSubExpireMode,
  expireDurationHours: 24,
  subExpiryDate: '',
  maxUniqueIps: 0,
  ipWindowHours: 24,
  passcode: '',
  lockedTarget: 'auto',
  clientPolicy: 'inherit' as UserSubClientPolicy,
  allowedClients: [] as string[],
  failAction: 'notice_node' as UserSubFailAction,
  hideTrafficInfo: false,
  notifyOnAccess: true,
  fetchMinIntervalInput: '' as string | number,
  fetchLimitMode: 'cache' as 'cache' | 'strict',
  portalMode: 'inherit' as 'inherit' | 'portal' | 'redirect' | 'raw',
  portalRedirectUrl: '',
  portalNotice: '',
});

const hasPolicyOverrides = computed(() => {
  return Boolean(
    !memberForm.notifyOnAccess ||
    memberForm.hideTrafficInfo ||
    memberForm.burnAfterRead ||
    memberForm.maxUses > 0 ||
    memberForm.expireMode !== 'never' ||
    memberForm.maxUniqueIps > 0 ||
    memberForm.passcode.trim() ||
    (memberForm.lockedTarget && memberForm.lockedTarget !== 'auto') ||
    memberForm.clientPolicy !== 'inherit' ||
    memberForm.allowedClients.length > 0 ||
    String(memberForm.fetchMinIntervalInput ?? '').trim() !== '' ||
    memberForm.portalMode !== 'inherit' ||
    memberForm.portalRedirectUrl.trim() ||
    memberForm.portalNotice.trim(),
  );
});

function toggleAllowedClient(clientId: string) {
  memberForm.allowedClients = memberForm.allowedClients.includes(clientId)
    ? memberForm.allowedClients.filter((c) => c !== clientId)
    : [...memberForm.allowedClients, clientId];
}

const profiles = computed<ProfileConfig[]>(() => (dataStore.profiles || []) as ProfileConfig[]);
const planNameMap = computed(() => {
  const map = new Map<string, string>();
  for (const p of profiles.value) map.set(p.id, p.name || p.id);
  return map;
});
const filteredPlanName = computed(() =>
  planFilterId.value ? planNameMap.value.get(planFilterId.value) || planFilterId.value : '',
);

const subPath = computed(() => normalizeSubPath(settingsStore.config?.profileToken || '', 'sub'));
const originBase = computed(() =>
  typeof window !== 'undefined' && window.location?.origin ? window.location.origin : 'https://your-domain',
);

function itemKind(item: SubUserOutletItem): SubUserKind {
  return (item.user.kind as SubUserKind) || 'standard';
}

const kindCounts = computed(() => {
  const counts: Record<'all' | SubUserKind, number> = { all: items.value.length, standard: 0, temporary: 0, public: 0 };
  for (const item of items.value) {
    counts[itemKind(item)] += 1;
  }
  return counts;
});

const kindFilterTabs = computed(() => [
  { id: 'all' as const, label: t('members.kindAll'), count: kindCounts.value.all },
  { id: 'standard' as const, label: t('members.kindStandard'), count: kindCounts.value.standard },
  { id: 'temporary' as const, label: t('members.kindTemporary'), count: kindCounts.value.temporary },
  { id: 'public' as const, label: t('members.kindPublic'), count: kindCounts.value.public },
]);

const memberFormPlanSelectValue = computed({
  get: () => memberForm.planId || UNBOUND_PLAN_VALUE,
  set: (value: string) => {
    memberForm.planId = value === UNBOUND_PLAN_VALUE ? '' : value;
  },
});

const filteredItems = computed(() => {
  const q = searchQuery.value.trim().toLowerCase();
  const planId = planFilterId.value;
  return items.value.filter((item) => {
    if (kindFilter.value !== 'all' && itemKind(item) !== kindFilter.value) return false;
    const itemPlanId = item.plan?.planId || item.user.planId || '';
    if (planId && itemPlanId !== planId) return false;
    if (q) {
      const planName = item.plan?.planName || itemPlanId;
      const hay =
        `${item.user.name} ${item.user.description || ''} ${item.user.id} ${itemKind(item)} ${item.user.token || ''} ${(item.user.tags || []).join(' ')} ${planName}`.toLowerCase();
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
  resetDeps: [searchQuery, kindFilter, planFilterId],
});

const handleChangePage = (page: number | string) => {
  changePage(page);
  nextTick(() => {
    scrollToPaginationStart(listStartRef.value);
  });
};

function formatExpiry(tsMs?: number | null): string {
  if (!tsMs || tsMs <= 0) return t('members.expiryNever');
  try {
    return new Date(tsMs).toLocaleDateString(locale.value);
  } catch {
    return '-';
  }
}

function formatDateInput(tsMs?: number | null): string {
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

function buildUserSubUrl(item: SubUserOutletItem): string {
  const token = item.user.token || '';
  if (!token) return '';
  const base = `${originBase.value}/${subPath.value}/${token}`;
  const passcode = item.user.passcode?.trim();
  return passcode ? `${base}?key=${encodeURIComponent(passcode)}` : base;
}

function subscriptionStatusBadge(item: SubUserOutletItem): { label: string; variant: 'danger' | 'warning' } | null {
  const st = item.user.status;
  if (st === 'burned') return { label: t('members.statusBurned'), variant: 'danger' };
  if (st === 'exhausted') return { label: t('members.statusExhausted'), variant: 'danger' };
  if (st === 'expired') return { label: t('members.statusExpired'), variant: 'warning' };
  if (item.user.expireMode === 'after_first_use' && !item.user.firstUsedAt) {
    return { label: t('members.pendingFirstPull'), variant: 'warning' };
  }
  return null;
}

function usageProgressPercent(item: SubUserOutletItem): number {
  if (!item.user.maxUses || item.user.maxUses <= 0) return 0;
  return Math.min(100, Math.round(((item.user.usedCount || 0) / item.user.maxUses) * 100));
}

async function loadAll(silent = false) {
  const res = await membersQuery.refetch();
  if (res.error && !silent) {
    showToast(res.error instanceof Error ? res.error.message : t('members.toastLoadFailed'), 'error');
  }
}

function applyTemporaryPreset(preset: 'burn' | 'temp3' | 'week2ip') {
  memberForm.kind = 'temporary';
  if (preset === 'burn') {
    memberForm.burnAfterRead = true;
    memberForm.maxUses = 1;
    memberForm.graceSeconds = 60;
    memberForm.expireMode = 'never';
    memberForm.maxUniqueIps = 0;
    memberForm.failAction = 'disguise';
  } else if (preset === 'temp3') {
    memberForm.burnAfterRead = false;
    memberForm.maxUses = 3;
    memberForm.graceSeconds = 60;
    memberForm.expireMode = 'after_first_use';
    memberForm.expireDurationHours = 72;
    memberForm.maxUniqueIps = 0;
    memberForm.failAction = 'disguise';
  } else {
    memberForm.burnAfterRead = false;
    memberForm.maxUses = 0;
    memberForm.graceSeconds = 60;
    memberForm.expireMode = 'after_first_use';
    memberForm.expireDurationHours = 168;
    memberForm.maxUniqueIps = 2;
    memberForm.ipWindowHours = 24;
    memberForm.failAction = 'disguise';
  }
}

function kindShortLabel(kind: SubUserKind): string {
  if (kind === 'temporary') return t('members.kindTemporary');
  if (kind === 'public') return t('members.kindPublic');
  return t('members.kindStandard');
}

function openCreateDialog(kind: SubUserKind = 'standard') {
  editingMemberId.value = null;
  memberDialogTab.value = 'basic';
  showAdvancedPolicies.value = false;
  memberForm.kind = kind;
  memberForm.planId = planFilterId.value || '';
  memberForm.name =
    kind === 'temporary'
      ? `temp-${Math.random().toString(36).slice(2, 6)}`
      : kind === 'public'
        ? `public-${Math.random().toString(36).slice(2, 6)}`
        : '';
  memberForm.description = '';
  memberForm.enabled = true;
  memberForm.token = '';
  memberForm.tags = [];
  memberForm.passcode = '';
  memberForm.lockedTarget = 'auto';
  memberForm.clientPolicy = 'inherit';
  memberForm.allowedClients = [];
  memberForm.ipWindowHours = 24;
  memberForm.subExpiryDate = '';
  memberForm.expireDurationHours = 24;
  memberForm.notifyOnAccess = true;
  memberForm.fetchMinIntervalInput = '';
  memberForm.fetchLimitMode = 'cache';
  memberForm.portalMode = 'inherit';
  memberForm.portalRedirectUrl = '';
  memberForm.portalNotice = '';
  if (kind === 'temporary') {
    applyTemporaryPreset('temp3');
    memberForm.hideTrafficInfo = false;
  } else if (kind === 'public') {
    memberForm.burnAfterRead = false;
    memberForm.maxUses = 0;
    memberForm.graceSeconds = 0;
    memberForm.expireMode = 'never';
    memberForm.maxUniqueIps = 0;
    memberForm.failAction = 'disguise';
    memberForm.hideTrafficInfo = true;
  } else {
    memberForm.burnAfterRead = false;
    memberForm.maxUses = 0;
    memberForm.graceSeconds = 0;
    memberForm.expireMode = 'never';
    memberForm.maxUniqueIps = 0;
    memberForm.failAction = 'notice_node';
    memberForm.hideTrafficInfo = false;
  }
  memberDialogOpen.value = true;
}

function openEditDialog(item: SubUserOutletItem, tab: 'basic' | 'policies' = 'basic') {
  editingMemberId.value = item.user.id;
  memberDialogTab.value = tab;
  const kind = itemKind(item);
  const sub = item.user;
  memberForm.kind = kind;
  memberForm.planId = item.plan?.planId || sub.planId || '';
  memberForm.name = sub.name || '';
  memberForm.description = sub.description || '';
  memberForm.enabled = sub.enabled !== false;
  memberForm.token = sub.token || '';
  memberForm.tags = Array.isArray(sub.tags) ? [...sub.tags] : [];
  memberForm.burnAfterRead = Boolean(sub.burnAfterRead);
  memberForm.maxUses = sub.maxUses || 0;
  memberForm.graceSeconds = sub.graceSeconds || 0;
  memberForm.expireMode = sub.expireMode || 'never';
  memberForm.expireDurationHours = sub.expireDurationSec ? Math.max(1, Math.round(sub.expireDurationSec / 3600)) : 24;
  memberForm.subExpiryDate = formatDateInput(sub.expiresAt ?? null);
  memberForm.maxUniqueIps = sub.maxUniqueIps || 0;
  memberForm.ipWindowHours = sub.ipWindowHours || 24;
  memberForm.passcode = sub.passcode || '';
  memberForm.lockedTarget = sub.lockedTarget || 'auto';
  memberForm.clientPolicy = sub.clientPolicy === 'proxy_only' ? 'proxy_only' : 'inherit';
  memberForm.allowedClients = Array.isArray(sub.allowedClients) ? [...sub.allowedClients] : [];
  memberForm.failAction = sub.failAction || (kind === 'standard' ? 'notice_node' : 'disguise');
  memberForm.hideTrafficInfo = Boolean(sub.hideTrafficInfo);
  memberForm.notifyOnAccess = sub.notifyOnAccess !== false;
  memberForm.fetchMinIntervalInput =
    typeof sub.fetchMinInterval === 'number' && sub.fetchMinInterval >= 0 ? sub.fetchMinInterval : '';
  memberForm.fetchLimitMode = sub.fetchLimitMode === 'strict' ? 'strict' : 'cache';
  memberForm.portalMode = sub.portalMode || 'inherit';
  memberForm.portalRedirectUrl = sub.portalRedirectUrl || '';
  memberForm.portalNotice = sub.portalNotice || '';
  showAdvancedPolicies.value = Boolean(
    (typeof sub.fetchMinInterval === 'number' && sub.fetchMinInterval >= 0) ||
    (sub.portalMode && sub.portalMode !== 'inherit') ||
    sub.portalRedirectUrl ||
    sub.portalNotice,
  );

  memberDialogOpen.value = true;
}

async function submitMemberDialog() {
  if (savingMember.value) return;
  if (!memberForm.name.trim()) {
    showToast(t('members.toastNameRequired'), 'warning');
    return;
  }
  const redirectUrlTrimmed = memberForm.portalRedirectUrl.trim();
  if (memberForm.portalMode === 'redirect' && (!redirectUrlTrimmed || !isValidHttpUrlString(redirectUrlTrimmed))) {
    showToast(t('members.invalidHttpUrl'), 'warning');
    return;
  }
  if (redirectUrlTrimmed && !isValidHttpUrlString(redirectUrlTrimmed)) {
    showToast(t('members.invalidHttpUrl'), 'warning');
    return;
  }
  const rawIntervalStr = String(memberForm.fetchMinIntervalInput ?? '').trim();
  let fetchMinInterval: number | null = null;
  if (rawIntervalStr !== '') {
    const parsedInterval = Number.parseInt(rawIntervalStr, 10);
    if (!Number.isNaN(parsedInterval)) {
      fetchMinInterval = Math.min(1440, Math.max(0, parsedInterval));
    }
  }

  savingMember.value = true;
  try {
    const payload: UpsertSubUserPayload = {
      kind: memberForm.kind,
      name: memberForm.name.trim(),
      description: memberForm.description.trim(),
      enabled: memberForm.enabled,
      planId: memberForm.planId,
      token: memberForm.token.trim() || undefined,
      tags: [...memberForm.tags],
      burnAfterRead: memberForm.burnAfterRead,
      maxUses: Math.max(0, Number(memberForm.maxUses) || 0),
      graceSeconds: Math.max(0, Math.min(86400, Number(memberForm.graceSeconds) || 0)),
      expireMode: memberForm.expireMode,
      expireDurationSec:
        memberForm.expireMode === 'after_first_use' || memberForm.expireMode === 'duration'
          ? Math.max(3600, Math.round((Number(memberForm.expireDurationHours) || 24) * 3600))
          : 0,
      expiresAt: memberForm.expireMode === 'fixed' ? parseDateEndOfDayMs(memberForm.subExpiryDate) || null : null,
      maxUniqueIps: Math.max(0, Number(memberForm.maxUniqueIps) || 0),
      ipWindowHours: Math.max(1, Number(memberForm.ipWindowHours) || 24),
      passcode: memberForm.passcode.trim(),
      lockedTarget: memberForm.lockedTarget === 'auto' ? '' : memberForm.lockedTarget,
      clientPolicy: memberForm.clientPolicy,
      allowedClients: [...memberForm.allowedClients],
      failAction: memberForm.failAction,
      hideTrafficInfo: memberForm.hideTrafficInfo,
      notifyOnAccess: memberForm.notifyOnAccess,
      fetchMinInterval,
      fetchLimitMode: memberForm.fetchLimitMode,
      portalMode: memberForm.portalMode,
      portalRedirectUrl: redirectUrlTrimmed,
      portalNotice: memberForm.portalNotice.trim(),
    };

    if (editingMemberId.value) {
      await updateSubUser(editingMemberId.value, payload);
      showToast(t('members.toastUpdated'), 'success');
    } else {
      await createSubUser(payload);
      showToast(payload.planId ? t('members.toastCreatedWithProfiles') : t('members.toastCreatedUnbound'), 'success');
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

function handleOpenUserQR(userLabel: string, url: string, planName?: string) {
  if (!url) {
    showToast(t('members.toastMissingToken'), 'warning');
    return;
  }
  qrTitle.value = planName ? `${userLabel} · ${planName}` : userLabel;
  qrUrl.value = url;
  qrModalOpen.value = true;
}

function handleLinkModalOpenQR(payload: { title: string; url: string }) {
  qrTitle.value = payload.title;
  qrUrl.value = payload.url;
  qrModalOpen.value = true;
}

async function handleToggleEnable(item: SubUserOutletItem) {
  if (busyId.value) return;
  busyId.value = item.user.id;
  try {
    const next = !item.user.enabled;
    await updateSubUser(item.user.id, { enabled: next });
    showToast(next ? t('members.toastEnabled') : t('members.toastDisabled'), 'success');
    await loadAll(true);
  } catch (err) {
    showToast(err instanceof Error ? err.message : t('members.toastActionFailed'), 'error');
  } finally {
    busyId.value = '';
  }
}

async function confirmDeleteMember(item: SubUserOutletItem) {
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

async function handleDelete(item: SubUserOutletItem) {
  if (busyId.value) return;
  busyId.value = item.user.id;
  try {
    await deleteSubUser(item.user.id);
    showToast(t('members.toastDeleteSuccess', { email: item.user.name || item.user.id }), 'success');
    dataStore.markDataStale();
    await loadAll(true);
  } catch (err) {
    showToast(err instanceof Error ? err.message : t('members.toastDeleteFailed'), 'error');
  } finally {
    busyId.value = '';
  }
}

function handleMemberCardContextMenu(event: MouseEvent, item: SubUserOutletItem): void {
  const isBusy = busyId.value === item.user.id;
  const menuItems: ContextMenuItem[] = [];

  if (item.user.token) {
    menuItems.push(
      {
        label: t('members.copySubscription'),
        icon: Copy,
        action: () => openLinkModal(item),
      },
      {
        label: t('members.qrTitle'),
        icon: QrCode,
        action: () => handleOpenUserQR(item.user.name || item.user.id, buildUserSubUrl(item)),
      },
      {
        label: t('members.openLinksModal'),
        icon: Shield,
        action: () => openSecurityModal(item),
      },
      { type: 'separator' },
    );
  }

  menuItems.push(
    {
      label: t('actions.simulateClient'),
      icon: FlaskConical,
      action: () => openSimulateModal(item),
    },
    {
      label: t('actions.viewLogs'),
      icon: FileText,
      action: () => openUserLogs(item),
    },
    {
      label: t('members.editUserAria'),
      icon: Pencil,
      action: () => openEditDialog(item),
    },
    { type: 'separator' },
    {
      label: t('members.deleteUser'),
      icon: Trash2,
      destructive: true,
      disabled: isBusy,
      action: () => confirmDeleteMember(item),
    },
  );

  openContextMenu(event, menuItems);
}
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
          <Button
            class="shrink-0"
            data-testid="members-view-create-btn"
            size="sm"
            type="button"
            variant="default"
            @click="openCreateDialog('standard')"
          >
            <Plus class="h-3.5 w-3.5 shrink-0" stroke-width="2" />
            <span>{{ t('members.createUser') }}</span>
          </Button>
          <MoreActionsMenu menu-width-class="w-44">
            <template #menu>
              <DropdownMenuItem data-testid="members-view-create-temp-btn" @select="openCreateDialog('temporary')">
                <Share2 />
                <span>{{ t('members.createTemporary') }}</span>
              </DropdownMenuItem>
              <DropdownMenuItem data-testid="members-view-create-public-btn" @select="openCreateDialog('public')">
                <Globe />
                <span>{{ t('members.createPublic') }}</span>
              </DropdownMenuItem>
              <DropdownMenuSeparator />
              <DropdownMenuItem
                :disabled="items.length === 0"
                data-testid="members-view-export-btn"
                @select="exportModalOpen = true"
              >
                <Download />
                <span>{{ t('resourceExport.memberTitle') }}</span>
              </DropdownMenuItem>
              <DropdownMenuItem :disabled="loading" @select="loadAll(false)">
                <RefreshCw :class="{ 'animate-spin': loading }" />
                <span>{{ t('members.refresh') }}</span>
              </DropdownMenuItem>
            </template>
          </MoreActionsMenu>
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
                v-for="tab in kindFilterTabs"
                :key="tab.id"
                :active="kindFilter === tab.id"
                :count="tab.count"
                :data-testid="`members-kind-filter-${tab.id}`"
                @click="kindFilter = tab.id"
              >
                <span>{{ tab.label }}</span>
              </FilterChip>

              <button
                v-if="planFilterId"
                class="inline-flex h-6 items-center gap-1 rounded-full border border-indigo-500/40 bg-indigo-500/10 px-2.5 text-[11px] font-medium text-indigo-600 dark:text-indigo-400 hover:bg-indigo-500/20 transition-colors cursor-pointer"
                data-testid="members-plan-filter-chip"
                :title="t('members.clearPlanFilter')"
                type="button"
                @click="clearPlanFilter"
              >
                <Link2 class="h-3 w-3 shrink-0" />
                <span>{{ t('members.filterPlanChip', { name: filteredPlanName }) }}</span>
                <X class="h-3 w-3 shrink-0" />
              </button>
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
              <Link2 aria-hidden="true" class="h-5 w-5" stroke-width="1.5" />
            </template>
            <Button
              v-if="items.length > 0"
              size="default"
              type="button"
              variant="secondary"
              @click="
                searchQuery = '';
                kindFilter = 'all';
                clearPlanFilter();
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
                @click="openCreateDialog('standard')"
              >
                <Plus aria-hidden="true" class="h-3.5 w-3.5" stroke-width="2" />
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
        <div class="grid grid-cols-1 md:grid-cols-2 gap-4">
          <div
            v-for="item in paginatedMembers"
            :key="item.user.id"
            :class="item.user.enabled ? '' : 'opacity-70'"
            class="bezel-card bezel-card-interactive flex h-full flex-col"
            data-testid="global-member-card"
            @contextmenu="handleMemberCardContextMenu($event, item)"
          >
            <div class="bezel-card-inner bezel-sections flex flex-1 flex-col overflow-hidden">
              <div class="flex flex-1 flex-col gap-3">
                <!-- Row Header -->
                <div class="flex items-center justify-between gap-2">
                  <div class="flex min-w-0 flex-1 items-center gap-2">
                    <span
                      :class="item.user.enabled ? 'bg-emerald-500' : 'bg-red-500'"
                      class="h-2 w-2 rounded-full shrink-0"
                    />
                    <span
                      :title="[item.user.name, item.user.description].filter(Boolean).join(' · ')"
                      class="font-semibold text-sm text-fg truncate"
                    >
                      {{ item.user.name || item.user.id }}
                    </span>
                    <Badge
                      v-if="itemKind(item) !== 'standard'"
                      :variant="itemKind(item) === 'public' ? 'info' : 'warning'"
                      class="shrink-0"
                      size="xs"
                    >
                      {{ kindShortLabel(itemKind(item)) }}
                    </Badge>
                    <Badge
                      v-if="subscriptionStatusBadge(item)"
                      :variant="subscriptionStatusBadge(item)!.variant"
                      class="shrink-0"
                      size="xs"
                    >
                      {{ subscriptionStatusBadge(item)!.label }}
                    </Badge>
                  </div>

                  <div class="flex items-center gap-0.5 shrink-0">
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
                      menu-width-class="w-40"
                      trigger-class="h-7 w-7 border-transparent"
                    >
                      <template #menu>
                        <DropdownMenuItem @select="openSecurityModal(item)">
                          <Shield />
                          <span>{{ t('members.openLinksModal') }}</span>
                        </DropdownMenuItem>
                        <DropdownMenuItem data-testid="member-menu-simulate" @select="openSimulateModal(item)">
                          <FlaskConical />
                          <span>{{ t('actions.simulateClient') }}</span>
                        </DropdownMenuItem>
                        <DropdownMenuItem data-testid="member-menu-logs" @select="openUserLogs(item)">
                          <FileText />
                          <span>{{ t('actions.viewLogs') }}</span>
                        </DropdownMenuItem>
                        <DropdownMenuSeparator />
                        <DropdownMenuItem
                          :disabled="busyId === item.user.id"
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

                <!-- Subscription Delivery Telemetry & Guardrails -->
                <div class="my-auto space-y-2 text-[11px] text-fg-muted">
                  <div v-if="item.user.maxUses > 0" class="space-y-1">
                    <div class="flex items-center justify-between gap-2 font-mono text-xs tabular-nums">
                      <span class="text-fg">
                        {{ t('members.usageSummary', { used: item.user.usedCount || 0, max: item.user.maxUses }) }}
                      </span>
                      <span
                        :class="
                          usageProgressPercent(item) >= 95
                            ? 'text-status-danger'
                            : usageProgressPercent(item) >= 80
                              ? 'text-status-warning'
                              : 'text-fg-muted'
                        "
                        class="font-semibold"
                      >
                        {{ usageProgressPercent(item) }}%
                      </span>
                    </div>
                    <div
                      :aria-valuenow="usageProgressPercent(item)"
                      aria-valuemax="100"
                      aria-valuemin="0"
                      class="h-1.5 w-full rounded-full bg-line overflow-hidden"
                      role="progressbar"
                    >
                      <div
                        :class="
                          usageProgressPercent(item) >= 95
                            ? 'bg-red-500'
                            : usageProgressPercent(item) >= 80
                              ? 'bg-amber-500'
                              : 'bg-emerald-500'
                        "
                        :style="{ width: `${usageProgressPercent(item)}%` }"
                        class="h-full rounded-full transition-all duration-300"
                      />
                    </div>
                  </div>

                  <div class="flex flex-wrap items-center gap-x-3 gap-y-1 font-mono text-[11px] text-fg-subtle">
                    <span v-if="!item.user.maxUses">
                      {{ t('members.pullsCountLabel', { count: item.user.usedCount || 0 }) }}
                    </span>
                    <span>{{ t('members.expiryLabel', { date: formatExpiry(item.user.expiresAt) }) }}</span>
                    <span v-if="item.user.maxUniqueIps > 0">
                      {{
                        t('members.uniqueIpsSummary', {
                          active: item.user.activeIpCount || 0,
                          max: item.user.maxUniqueIps,
                        })
                      }}
                    </span>
                    <span v-else-if="item.user.activeIpCount > 0">
                      {{ t('members.activeIpsOnly', { count: item.user.activeIpCount }) }}
                    </span>
                    <span v-if="item.user.burnAfterRead" class="text-amber-600 dark:text-amber-400">
                      {{ t('members.burnAfterReadLabel') }}
                    </span>
                    <span v-if="item.user.passcode" class="inline-flex items-center gap-1 text-fg-muted">
                      <KeyRound class="h-3 w-3" />
                      {{ t('members.passcodeEnabled') }}
                    </span>
                  </div>

                  <div v-if="(item.user.tags || []).length > 0" class="flex flex-wrap items-center gap-1.5">
                    <span
                      v-for="tag in (item.user.tags || []).slice(0, 4)"
                      :key="tag"
                      class="inline-flex h-5 items-center rounded-sm border border-line bg-transparent px-2 text-[11px] text-fg-muted"
                    >
                      {{ tag }}
                    </span>
                  </div>
                </div>
              </div>

              <!-- Single Inline Meta Row: Bound Plan (Left) + Description (Right) -->
              <div class="flex items-center justify-between gap-3 text-xs">
                <div class="flex min-w-0 max-w-52 items-center gap-1.5 shrink-0">
                  <span class="text-[11px] text-fg-subtle shrink-0">{{ t('members.boundPlanLabel') }}</span>

                  <button
                    v-if="profiles.length === 0 && !(item.plan?.planId || item.user.planId)"
                    class="inline-flex h-6 shrink-0 items-center gap-1 rounded-md border border-line bg-card-inner px-2 text-[11px] text-fg-muted hover:bg-hover hover:text-fg transition-colors cursor-pointer"
                    data-testid="member-card-goto-profiles-btn"
                    type="button"
                    @click="goToProfiles"
                  >
                    <span>{{ t('members.goCreateShort') }}</span>
                    <ArrowRight class="h-3 w-3 shrink-0" />
                  </button>

                  <button
                    v-else
                    class="flex min-w-0 items-center text-left cursor-pointer group/plans"
                    data-testid="member-attach-profile-btn"
                    type="button"
                    @click="openEditDialog(item, 'basic')"
                  >
                    <span
                      v-if="!(item.plan?.planId || item.user.planId)"
                      class="inline-flex h-6 shrink-0 items-center rounded-md border border-dashed border-line-strong bg-card-inner px-2 text-[11px] text-fg-subtle group-hover/plans:text-fg transition-colors"
                      data-testid="member-unbound-badge"
                    >
                      {{ t('members.unboundBadge') }}
                    </span>
                    <span
                      v-else
                      class="inline-flex h-6 min-w-0 items-center gap-1.5 rounded-md border border-line bg-card-inner px-2 text-xs text-fg group-hover/plans:border-line-strong transition-colors"
                      data-testid="member-bound-plan-pill"
                    >
                      <Link2 class="h-3 w-3 shrink-0 text-fg-muted" />
                      <span class="truncate">{{ item.plan?.planName || item.plan?.planId || item.user.planId }}</span>
                    </span>
                  </button>
                </div>

                <span
                  v-if="item.user.description"
                  :title="item.user.description"
                  class="min-w-0 flex-1 truncate text-right text-[11px] text-fg-subtle"
                >
                  {{ item.user.description }}
                </span>
              </div>
            </div>

            <!-- Bottom Tray: Enable Switch (Left) + Subscription Actions (Right) -->
            <div class="bezel-card-tray flex-wrap">
              <label class="inline-flex items-center gap-2 cursor-pointer select-none">
                <Switch
                  :aria-label="t('members.toggleAria', { email: item.user.name || item.user.id })"
                  :disabled="busyId === item.user.id"
                  :model-value="item.user.enabled"
                  @update:model-value="handleToggleEnable(item)"
                />
                <span class="text-xs font-medium text-fg-muted whitespace-nowrap shrink-0">
                  {{ item.user.enabled ? t('members.statusEnabled') : t('members.statusDisabled') }}
                </span>
              </label>

              <div v-if="item.user.token" class="flex items-center gap-1.5">
                <button
                  :aria-label="t('members.qrTitle')"
                  :title="t('members.qrTitle')"
                  class="inline-flex h-7 w-7 items-center justify-center rounded-md border border-line bg-card-inner text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors cursor-pointer"
                  data-testid="member-qr-primary-link"
                  type="button"
                  @click="handleOpenUserQR(item.user.name || item.user.id, buildUserSubUrl(item))"
                >
                  <QrCode class="h-3.5 w-3.5" />
                </button>
                <button
                  :title="t('members.copyLinkTitle')"
                  class="inline-flex h-7 items-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong bg-card-inner px-3 text-xs font-medium text-fg hover:bg-hover transition-colors cursor-pointer"
                  data-testid="member-copy-primary-link"
                  type="button"
                  @click="openLinkModal(item)"
                >
                  <Copy class="h-3.5 w-3.5 shrink-0" />
                  <span>{{ t('members.copySubscription') }}</span>
                </button>
              </div>
              <div v-else />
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

    <!-- Create / Edit Subscription User Dialog (2 Sections) -->
    <Dialog :open="memberDialogOpen" @update:open="memberDialogOpen = $event">
      <DialogContent :aria-describedby="undefined" size="xl">
        <DialogHeader>
          <div class="flex items-start justify-between gap-3">
            <div class="flex items-center gap-3 min-w-0">
              <Link2 class="h-5 w-5 text-fg-muted shrink-0" />
              <div class="min-w-0">
                <DialogTitle class="truncate">
                  {{ editingMemberId ? t('members.editUser') : t('members.createUser') }}
                </DialogTitle>
                <p class="mt-0.5 text-xs text-fg-muted">
                  {{ t('members.dialogSubtitle') }}
                </p>
              </div>
            </div>
            <DialogCloseButton @click="memberDialogOpen = false" />
          </div>
        </DialogHeader>
        <DialogSubheader>
          <Tabs :model-value="memberDialogTab" @update:model-value="(val) => (memberDialogTab = val as any)">
            <TabsList class="flex w-full" variant="modal">
              <TabsTrigger data-testid="member-dialog-tab-basic" value="basic" variant="modal">
                <span>{{ t('members.dialogTabBasic') }}</span>
              </TabsTrigger>
              <TabsTrigger data-testid="member-dialog-tab-policies" value="policies" variant="modal">
                <span>{{ t('members.dialogTabPolicies') }}</span>
                <span
                  v-if="hasPolicyOverrides"
                  aria-hidden="true"
                  class="h-1.5 w-1.5 rounded-full bg-emerald-500 shrink-0"
                ></span>
              </TabsTrigger>
            </TabsList>
          </Tabs>
        </DialogSubheader>
        <DialogBody flush>
          <!-- Section 1: Basic Info, Kind & Plan Binding -->
          <div v-if="memberDialogTab === 'basic'" class="bezel-sections text-xs">
            <div v-if="memberForm.kind === 'temporary'" class="flex flex-col gap-1.5">
              <span class="text-fg-muted">{{ t('members.presetLabel') }}</span>
              <div class="flex flex-wrap gap-1.5">
                <Button size="xs" type="button" variant="secondary" @click="applyTemporaryPreset('burn')">
                  {{ t('members.presetBurn') }}
                </Button>
                <Button size="xs" type="button" variant="secondary" @click="applyTemporaryPreset('temp3')">
                  {{ t('members.presetTemp3') }}
                </Button>
                <Button size="xs" type="button" variant="secondary" @click="applyTemporaryPreset('week2ip')">
                  {{ t('members.presetWeek2Ip') }}
                </Button>
              </div>
            </div>

            <div class="space-y-3">
              <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div class="flex flex-col gap-1.5">
                  <span class="text-fg-muted">{{ t('members.kindLabel') }}</span>
                  <Select
                    :model-value="memberForm.kind"
                    @update:model-value="(v) => (memberForm.kind = v as SubUserKind)"
                  >
                    <SelectTrigger data-testid="member-dialog-kind-select" size="sm">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="standard">{{ t('members.kindStandard') }}</SelectItem>
                      <SelectItem value="temporary">{{ t('members.kindTemporary') }}</SelectItem>
                      <SelectItem value="public">{{ t('members.kindPublic') }}</SelectItem>
                    </SelectContent>
                  </Select>
                </div>
                <div class="flex flex-col gap-1.5">
                  <span class="text-fg-muted">{{ t('members.planLabel') }}</span>
                  <Select v-model="memberFormPlanSelectValue">
                    <SelectTrigger data-testid="member-dialog-plan-select" size="sm">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem :value="UNBOUND_PLAN_VALUE">{{ t('members.planUnboundOption') }}</SelectItem>
                      <SelectItem v-for="p in profiles" :key="p.id" :value="p.id">
                        {{ p.name || p.id }}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                </div>
                <label class="flex flex-col gap-1.5">
                  <span class="text-fg-muted">{{ t('members.dialogNameLabel') }}</span>
                  <Input
                    v-model="memberForm.name"
                    :placeholder="t('members.dialogNamePlaceholder')"
                    data-testid="member-dialog-name-input"
                    size="sm"
                  />
                </label>
                <label class="flex flex-col gap-1.5">
                  <span class="text-fg-muted">{{ t('members.tokenLabel') }}</span>
                  <Input
                    v-model="memberForm.token"
                    :placeholder="t('members.tokenPlaceholder')"
                    class="font-mono"
                    size="sm"
                  />
                </label>

                <div class="sm:col-span-2 space-y-1.5">
                  <Label class="text-fg-muted">{{ t('members.tagsLabel') }}</Label>
                  <TagInput
                    v-model="memberForm.tags"
                    :placeholder="t('members.tagsPlaceholder')"
                    data-testid="member-dialog-tags-input"
                    size="sm"
                  />
                </div>

                <label class="flex flex-col gap-1.5 sm:col-span-2">
                  <span class="text-fg-muted">{{ t('members.dialogDescLabel') }}</span>
                  <Textarea
                    v-model="memberForm.description"
                    :placeholder="t('members.dialogDescPlaceholder')"
                    class="px-3 py-2 text-xs text-fg placeholder:text-fg-subtle"
                    data-testid="member-dialog-description-input"
                    rows="2"
                  />
                </label>
              </div>

              <div
                v-if="profiles.length === 0"
                class="flex flex-wrap items-center justify-between gap-2 rounded-md border border-dashed border-line bg-inset/30 px-3 py-2 text-[11px] text-fg-muted"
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
                  <ArrowRight aria-hidden="true" class="h-3 w-3 shrink-0" />
                </Button>
              </div>

              <div
                v-if="memberForm.kind === 'public'"
                class="rounded-md border border-line bg-inset/30 px-3 py-2 text-[11px] text-fg-muted"
              >
                {{ t('members.publicSubHint') }}
              </div>
            </div>
          </div>

          <!-- Section 2: Subscription Delivery Guardrails -->
          <div v-else class="bezel-sections text-xs">
            <div class="flex flex-wrap items-center gap-4">
              <label class="inline-flex items-center gap-2 cursor-pointer">
                <Switch
                  data-testid="member-dialog-notify-on-access-switch"
                  :model-value="memberForm.notifyOnAccess"
                  @update:model-value="(v) => (memberForm.notifyOnAccess = Boolean(v))"
                />
                <span class="text-fg">{{ t('members.notifyOnAccessLabel') }}</span>
              </label>
              <label class="inline-flex items-center gap-2 cursor-pointer">
                <Switch
                  :model-value="memberForm.hideTrafficInfo"
                  @update:model-value="(v) => (memberForm.hideTrafficInfo = Boolean(v))"
                />
                <span class="text-fg">{{ t('members.hideTrafficLabel') }}</span>
              </label>
              <label class="inline-flex items-center gap-2 cursor-pointer">
                <Switch
                  :model-value="memberForm.burnAfterRead"
                  @update:model-value="(v) => (memberForm.burnAfterRead = Boolean(v))"
                />
                <span class="text-fg">{{ t('members.burnAfterReadLabel') }}</span>
              </label>
            </div>

            <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <label class="flex flex-col gap-1.5">
                <span class="text-fg-muted">{{ t('members.maxUsesLabel') }}</span>
                <Input v-model.number="memberForm.maxUses" min="0" size="sm" type="number" />
              </label>
              <label class="flex flex-col gap-1.5">
                <span class="text-fg-muted">{{ t('members.graceSecondsLabel') }}</span>
                <Input v-model.number="memberForm.graceSeconds" max="86400" min="0" size="sm" type="number" />
              </label>
              <div class="flex flex-col gap-1.5">
                <span class="text-fg-muted">{{ t('members.expireModeLabel') }}</span>
                <Select
                  :model-value="memberForm.expireMode"
                  data-testid="member-dialog-expire-mode-select"
                  @update:model-value="(v) => (memberForm.expireMode = v as UserSubExpireMode)"
                >
                  <SelectTrigger size="sm">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="never">{{ t('members.expireModeNever') }}</SelectItem>
                    <SelectItem value="duration">{{ t('members.expireModeDuration') }}</SelectItem>
                    <SelectItem value="after_first_use">{{ t('members.expireModeAfterFirstUse') }}</SelectItem>
                    <SelectItem value="fixed">{{ t('members.expireModeFixed') }}</SelectItem>
                  </SelectContent>
                </Select>
              </div>
              <label
                v-if="memberForm.expireMode === 'after_first_use' || memberForm.expireMode === 'duration'"
                class="flex flex-col gap-1.5"
              >
                <span class="text-fg-muted">{{ t('members.expireDurationHoursLabel') }}</span>
                <Input v-model.number="memberForm.expireDurationHours" min="1" size="sm" type="number" />
              </label>
              <div v-else-if="memberForm.expireMode === 'fixed'" class="flex flex-col gap-1.5">
                <span class="text-fg-muted">{{ t('members.dialogExpiryLabel') }}</span>
                <DatePicker
                  v-model="memberForm.subExpiryDate"
                  :aria-label="t('members.dialogExpiryLabel')"
                  :placeholder="t('members.expiryNever')"
                  :presets="subExpiryPresets"
                  clearable
                  data-testid="member-dialog-expiry-picker"
                  size="sm"
                />
              </div>

              <label class="flex flex-col gap-1.5">
                <span class="text-fg-muted">{{ t('members.maxUniqueIpsLabel') }}</span>
                <Input v-model.number="memberForm.maxUniqueIps" min="0" size="sm" type="number" />
              </label>
              <label class="flex flex-col gap-1.5">
                <span class="text-fg-muted">{{ t('members.ipWindowHoursLabel') }}</span>
                <Input v-model.number="memberForm.ipWindowHours" min="1" size="sm" type="number" />
              </label>
              <label class="flex flex-col gap-1.5">
                <span class="text-fg-muted">{{ t('members.passcodeLabel') }}</span>
                <Input v-model="memberForm.passcode" :placeholder="t('members.passcodePlaceholder')" size="sm" />
              </label>
              <label class="flex flex-col gap-1.5">
                <span class="text-fg-muted">{{ t('members.lockedTargetLabel') }}</span>
                <Select
                  :model-value="memberForm.lockedTarget"
                  @update:model-value="(v) => (memberForm.lockedTarget = String(v || 'auto'))"
                >
                  <SelectTrigger size="sm">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="auto">{{ t('members.targetAuto') }}</SelectItem>
                    <SelectItem value="nodes">Raw Nodes</SelectItem>
                    <SelectItem value="base64">Base64</SelectItem>
                    <SelectItem value="clash">Clash</SelectItem>
                    <SelectItem value="singbox">Sing-Box</SelectItem>
                    <SelectItem value="surge">Surge</SelectItem>
                    <SelectItem value="loon">Loon</SelectItem>
                    <SelectItem value="quanx">Quantumult X</SelectItem>
                  </SelectContent>
                </Select>
              </label>
              <label class="flex flex-col gap-1.5">
                <span class="text-fg-muted">{{ t('members.clientPolicyLabel') }}</span>
                <Select
                  :model-value="memberForm.clientPolicy"
                  @update:model-value="(v) => (memberForm.clientPolicy = v as UserSubClientPolicy)"
                >
                  <SelectTrigger size="sm">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="inherit">{{ t('members.clientPolicyInherit') }}</SelectItem>
                    <SelectItem value="proxy_only">{{ t('members.clientPolicyProxyOnly') }}</SelectItem>
                  </SelectContent>
                </Select>
              </label>
              <label class="flex flex-col gap-1.5">
                <span class="text-fg-muted">{{ t('members.failActionLabel') }}</span>
                <Select
                  :model-value="memberForm.failAction"
                  @update:model-value="(v) => (memberForm.failAction = v as UserSubFailAction)"
                >
                  <SelectTrigger size="sm">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="notice_node">{{ t('members.failActionNoticeNode') }}</SelectItem>
                    <SelectItem value="disguise">{{ t('members.failActionDisguise') }}</SelectItem>
                  </SelectContent>
                </Select>
              </label>
              <div class="sm:col-span-2 space-y-1.5">
                <div class="flex items-center gap-1.5">
                  <Label class="text-fg-muted">{{ t('members.allowedClientsLabel') }}</Label>
                  <SettingHelpTip :content="t('members.allowedClientsHint')" />
                </div>
                <div class="flex flex-wrap gap-1.5">
                  <button
                    v-for="clientOpt in CLIENT_FAMILY_OPTIONS"
                    :key="clientOpt.id"
                    :class="
                      memberForm.allowedClients.includes(clientOpt.id)
                        ? 'border-accent bg-accent text-accent-fg'
                        : 'border-line bg-transparent text-fg-muted hover:border-line-strong hover:text-fg'
                    "
                    :data-testid="`member-dialog-client-allow-${clientOpt.id}`"
                    class="h-7 inline-flex items-center justify-center rounded-md border px-2 text-xs font-medium transition-colors cursor-pointer"
                    type="button"
                    @click="toggleAllowedClient(clientOpt.id)"
                  >
                    {{ clientOpt.label }}
                  </button>
                </div>
              </div>
            </div>

            <!-- Collapsible Rate-Limit & Portal Overrides -->
            <div>
              <button
                :aria-expanded="showAdvancedPolicies"
                class="flex w-full items-center justify-between gap-2 rounded-md py-1 text-left font-medium text-fg-muted hover:text-fg transition-colors cursor-pointer"
                data-testid="member-dialog-advanced-toggle"
                type="button"
                @click="showAdvancedPolicies = !showAdvancedPolicies"
              >
                <span>{{ t('members.advancedPoliciesTitle') }}</span>
                <ChevronDown
                  :class="showAdvancedPolicies ? 'rotate-180' : ''"
                  class="h-4 w-4 shrink-0 transition-transform duration-200"
                />
              </button>

              <div v-if="showAdvancedPolicies" class="mt-3 grid grid-cols-1 sm:grid-cols-2 gap-3">
                <label class="flex flex-col gap-1.5">
                  <span class="text-fg-muted">{{ t('members.fetchMinIntervalLabel') }}</span>
                  <Input
                    v-model="memberForm.fetchMinIntervalInput"
                    :placeholder="t('members.fetchMinIntervalPlaceholder')"
                    data-testid="member-dialog-fetch-min-interval-input"
                    max="1440"
                    min="0"
                    size="sm"
                    type="number"
                  />
                </label>
                <label class="flex flex-col gap-1.5">
                  <span class="text-fg-muted">{{ t('members.fetchLimitModeLabel') }}</span>
                  <Select
                    :model-value="memberForm.fetchLimitMode"
                    @update:model-value="(v) => (memberForm.fetchLimitMode = v === 'strict' ? 'strict' : 'cache')"
                  >
                    <SelectTrigger data-testid="member-dialog-fetch-limit-mode-select" size="sm">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="cache">{{ t('members.fetchLimitCache') }}</SelectItem>
                      <SelectItem value="strict">{{ t('members.fetchLimitStrict') }}</SelectItem>
                    </SelectContent>
                  </Select>
                </label>
                <label class="flex flex-col gap-1.5">
                  <span class="text-fg-muted">{{ t('members.portalModeLabel') }}</span>
                  <Select
                    :model-value="memberForm.portalMode"
                    @update:model-value="
                      (v) => (memberForm.portalMode = v as 'inherit' | 'portal' | 'redirect' | 'raw')
                    "
                  >
                    <SelectTrigger data-testid="member-dialog-portal-mode-select" size="sm">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="inherit">{{ t('members.portalModeInherit') }}</SelectItem>
                      <SelectItem value="portal">{{ t('members.portalModePortal') }}</SelectItem>
                      <SelectItem value="redirect">{{ t('members.portalModeRedirect') }}</SelectItem>
                      <SelectItem value="raw">{{ t('members.portalModeRaw') }}</SelectItem>
                    </SelectContent>
                  </Select>
                </label>
                <label v-if="memberForm.portalMode === 'redirect'" class="flex flex-col gap-1.5">
                  <span class="text-fg-muted">{{ t('members.portalRedirectUrlLabel') }}</span>
                  <Input
                    v-model="memberForm.portalRedirectUrl"
                    data-testid="member-dialog-portal-redirect-input"
                    placeholder="https://example.com"
                    size="sm"
                    type="url"
                  />
                </label>
                <label class="flex flex-col gap-1.5 sm:col-span-2">
                  <span class="text-fg-muted">{{ t('members.portalNoticeLabel') }}</span>
                  <Textarea
                    v-model="memberForm.portalNotice"
                    :placeholder="t('members.portalNoticePlaceholder')"
                    class="px-3 py-2 text-xs text-fg placeholder:text-fg-subtle"
                    data-testid="member-dialog-portal-notice-input"
                    rows="2"
                  />
                </label>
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

    <UserSubscriptionLinkModal
      v-if="linkModalOpen"
      v-model:show="linkModalOpen"
      :item="linkModalItem"
      @open-qrcode="handleLinkModalOpenQR"
      @updated="loadAll(true)"
    />

    <UserTokenSecurityModal
      v-if="securityModalOpen"
      v-model:show="securityModalOpen"
      :item="securityModalItem"
      @open-qrcode="handleLinkModalOpenQR"
      @updated="loadAll(true)"
    />

    <QRCodeModal v-if="qrModalOpen" v-model:show="qrModalOpen" :title="qrTitle" :url="qrUrl" />

    <LogModal
      v-if="logModalOpen"
      v-model:show="logModalOpen"
      :filter-user-id="logModalUserId"
      :filter-user-name="logModalUserName"
    />

    <SubscriptionSimulateModal
      v-if="simulateModalOpen"
      v-model:show="simulateModalOpen"
      :member="simulateModalMember"
    />

    <ResourceExportModal
      v-if="exportModalOpen"
      v-model:show="exportModalOpen"
      :filtered-members="filteredItems"
      :has-active-filters="Boolean(searchQuery.trim() || kindFilter !== 'all' || planFilterId)"
      :initial-scope="searchQuery.trim() || kindFilter !== 'all' || planFilterId ? 'filtered' : 'all'"
      :members="items"
      :profile-token="subPath"
      kind="member"
    />
  </div>
</template>

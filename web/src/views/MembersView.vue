<script lang="ts" setup>
import { computed, defineAsyncComponent, inject, nextTick, onMounted, onUnmounted, reactive, ref, watch } from 'vue';
import { routeLocationKey, routerKey } from 'vue-router';
import {
  Activity,
  ArrowRight,
  BarChart3,
  ChevronDown,
  Copy,
  Download,
  FileText,
  FlaskConical,
  Globe,
  Link2,
  Loader2,
  Pencil,
  Plus,
  QrCode,
  RefreshCw,
  RotateCcw,
  Share2,
  Shield,
  Trash2,
  UserPlus,
  Users,
  WifiOff,
  X,
} from '@lucide/vue';
import PanelHeaderCard from '@/components/shared/PanelHeaderCard.vue';
import { FilterChip } from '@/components/ui/filter-chip/index.js';
import { Badge } from '@/components/ui/badge/index.js';
import { SearchInput } from '@/components/ui/search-input/index.js';
import type { ProfileConfig, UserSubClientPolicy, UserSubExpireMode, UserSubFailAction } from '@/core/types.js';
import type { UserKind } from '@/core/agent-types.js';
import type { InboundSpec, WorkerInfo } from '@/components/agents/types.js';
import {
  createMember,
  deleteMember,
  fetchMemberTrafficHistory,
  kickMember,
  resetMemberTraffic,
  updateMember,
  type GlobalMemberItem,
  type MemberTrafficHistoryResponse,
  type UpsertMemberPayload,
} from '@/lib/api/members.js';
import { formatBytes } from '@/core/utils/format-utils.js';
import { normalizeSubPath } from '@/core/domain/reserved-paths.js';
import { buildPanelPath } from '@/utils/panel-path.js';
import { useDataStore } from '@/stores/useDataStore.js';
import { useSettingsStore } from '@/stores/useSettingsStore.js';
import { useAgentStore } from '@/stores/useAgentStore.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { useMembersSnapshotQuery } from '@/queries/useMembersQueries.js';
import { useListPagination } from '@/composables/useListPagination.js';
import { useI18n } from '@/i18n/index.js';
import { resolveComponentQueryClient } from '@/lib/query-client.js';
import { scrollToPaginationStart } from '@/utils/scroll.js';
import { Button } from '@/components/ui/button/index.js';
import EmptyState from '@/components/ui/EmptyState.vue';
import PanelPagination from '@/components/shared/PanelPagination.vue';
import TrafficPair from '@/components/shared/TrafficPair.vue';
import { Input } from '@/components/ui/input/index.js';
import { Label } from '@/components/ui/label/index.js';
import { Textarea } from '@/components/ui/textarea/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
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
  DialogSection,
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

const BYTES_PER_GB = 1024 ** 3;

const { t, locale } = useI18n();
const dataStore = useDataStore();
const settingsStore = useSettingsStore();
const agentStore = useAgentStore();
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
const items = computed<GlobalMemberItem[]>(() => membersQuery.data.value?.items ?? []);
const workers = computed<WorkerInfo[]>(() => membersQuery.data.value?.workers ?? []);
const inbounds = computed<InboundSpec[]>(() => membersQuery.data.value?.inbounds ?? []);

watch(
  () => membersQuery.error.value,
  (err) => {
    if (err && membersQuery.data.value === undefined) {
      showToast(err instanceof Error ? err.message : t('members.toastLoadFailed'), 'error');
    }
  },
);

const searchQuery = ref('');
const kindFilter = ref<'all' | UserKind>('all');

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

// User subscription link & token security modal states
const linkModalOpen = ref(false);
const linkModalMemberId = ref('');
const linkModalItem = computed<GlobalMemberItem | null>(
  () => items.value.find((x) => x.member.id === linkModalMemberId.value) || null,
);

const securityModalOpen = ref(false);
const securityModalMemberId = ref('');
const securityModalItem = computed<GlobalMemberItem | null>(
  () => items.value.find((x) => x.member.id === securityModalMemberId.value) || null,
);

// Per-user access log modal state
const logModalOpen = ref(false);
const logModalUserId = ref('');
const logModalUserName = ref('');

function openUserLogs(item: GlobalMemberItem) {
  logModalUserId.value = item.member.id;
  logModalUserName.value = item.subscription?.displayName || item.member.email || item.member.id;
  logModalOpen.value = true;
}

// Per-user client simulation modal state
const simulateModalOpen = ref(false);
const simulateModalMemberId = ref('');
const simulateModalMember = computed<GlobalMemberItem | null>(
  () => items.value.find((x) => x.member.id === simulateModalMemberId.value) || null,
);

function openSimulateModal(item: GlobalMemberItem) {
  simulateModalMemberId.value = item.member.id;
  simulateModalOpen.value = true;
}

function openLinkModal(item: GlobalMemberItem) {
  linkModalMemberId.value = item.member.id;
  linkModalOpen.value = true;
}

function openSecurityModal(item: GlobalMemberItem) {
  securityModalMemberId.value = item.member.id;
  securityModalOpen.value = true;
}

// Create / Edit user dialog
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

const memberForm = reactive({
  kind: 'standard' as UserKind,
  planId: '',
  email: '',
  note: '',
  description: '',
  totalGBInput: 0,
  resetDay: 0,
  expiryDate: '',
  maxOnlineIps: 0,
  enable: true,
  token: '',
  displayName: '',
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
    (memberForm.kind !== 'public' &&
      (memberForm.totalGBInput > 0 ||
        memberForm.resetDay > 0 ||
        memberForm.expiryDate ||
        memberForm.maxOnlineIps > 0)) ||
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

function itemKind(item: GlobalMemberItem): UserKind {
  return (item.member.kind as UserKind) || 'standard';
}

const kindCounts = computed(() => {
  const counts: Record<'all' | UserKind, number> = { all: items.value.length, standard: 0, temporary: 0, public: 0 };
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
    const itemPlanId = item.plan?.planId || item.subscription?.planId || '';
    if (planId && itemPlanId !== planId) return false;
    if (q) {
      const planName = item.plan?.planName || itemPlanId;
      const subToken = item.subscription?.token || '';
      const subName = item.subscription?.displayName || '';
      const hay =
        `${item.member.email} ${item.member.note || ''} ${item.member.id} ${itemKind(item)} ${subToken} ${subName} ${planName}`.toLowerCase();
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

function memberSubtitle(item: GlobalMemberItem): string {
  return [item.subscription?.displayName ? item.member.email : '', item.member.note || ''].filter(Boolean).join(' · ');
}

function formatExpiry(tsMs?: number): string {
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

function buildUserSubUrl(item: GlobalMemberItem): string {
  const token = item.subscription?.token || '';
  if (!token) return '';
  const base = `${originBase.value}/${subPath.value}/${token}`;
  const passcode = item.subscription?.passcode?.trim();
  return passcode ? `${base}?key=${encodeURIComponent(passcode)}` : base;
}

function subscriptionStatusBadge(item: GlobalMemberItem): { label: string; variant: 'danger' | 'warning' } | null {
  const st = item.subscription?.status;
  if (st === 'burned') return { label: t('members.statusBurned'), variant: 'danger' };
  if (st === 'exhausted') return { label: t('members.statusExhausted'), variant: 'danger' };
  if (st === 'expired') return { label: t('members.statusExpired'), variant: 'warning' };
  if (item.subscription?.expireMode === 'after_first_use' && !item.subscription?.firstUsedAt) {
    return { label: t('members.pendingFirstPull'), variant: 'warning' };
  }
  return null;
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

function kindShortLabel(kind: UserKind): string {
  if (kind === 'temporary') return t('members.kindTemporary');
  if (kind === 'public') return t('members.kindPublic');
  return t('members.kindStandard');
}

function openCreateDialog(kind: UserKind = 'standard') {
  editingMemberId.value = null;
  memberDialogTab.value = 'basic';
  showAdvancedPolicies.value = kind === 'temporary';
  memberForm.kind = kind;
  memberForm.planId = planFilterId.value || '';
  memberForm.email =
    kind === 'temporary'
      ? `temp-${Math.random().toString(36).slice(2, 6)}@share.local`
      : kind === 'public'
        ? `public-${Math.random().toString(36).slice(2, 6)}`
        : '';
  memberForm.note = '';
  memberForm.description = '';
  memberForm.totalGBInput = 0;
  memberForm.resetDay = 0;
  memberForm.expiryDate = '';
  memberForm.maxOnlineIps = 0;
  memberForm.enable = true;
  memberForm.token = '';
  memberForm.displayName = '';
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

function openEditDialog(item: GlobalMemberItem, tab: 'basic' | 'policies' = 'basic') {
  editingMemberId.value = item.member.id;
  memberDialogTab.value = tab;
  const kind = itemKind(item);
  const sub = item.subscription;
  memberForm.kind = kind;
  memberForm.planId = item.plan?.planId || sub?.planId || '';
  memberForm.email = item.member.email || '';
  memberForm.note = item.member.note || '';
  memberForm.description = sub?.description || '';
  memberForm.totalGBInput = item.member.totalGB ? Number((item.member.totalGB / BYTES_PER_GB).toFixed(2)) : 0;
  memberForm.resetDay = item.member.resetDay || 0;
  memberForm.expiryDate = formatDateInput(item.member.expiryTime);
  memberForm.maxOnlineIps = item.member.maxOnlineIps || 0;
  memberForm.enable = item.member.enable !== false;

  memberForm.token = sub?.token || '';
  memberForm.displayName = sub?.displayName || '';
  memberForm.tags = Array.isArray(sub?.tags) ? [...sub.tags] : [];
  memberForm.burnAfterRead = Boolean(sub?.burnAfterRead);
  memberForm.maxUses = sub?.maxUses || 0;
  memberForm.graceSeconds = sub?.graceSeconds || 0;
  memberForm.expireMode = sub?.expireMode || 'never';
  memberForm.expireDurationHours = sub?.expireDurationSec ? Math.max(1, Math.round(sub.expireDurationSec / 3600)) : 24;
  memberForm.subExpiryDate = formatDateInput(sub?.expiresAt ?? null);
  memberForm.maxUniqueIps = sub?.maxUniqueIps || 0;
  memberForm.ipWindowHours = sub?.ipWindowHours || 24;
  memberForm.passcode = sub?.passcode || '';
  memberForm.lockedTarget = sub?.lockedTarget || 'auto';
  memberForm.clientPolicy = sub?.clientPolicy === 'proxy_only' ? 'proxy_only' : 'inherit';
  memberForm.allowedClients = Array.isArray(sub?.allowedClients) ? [...sub.allowedClients] : [];
  memberForm.failAction = sub?.failAction || (kind === 'standard' ? 'notice_node' : 'disguise');
  memberForm.hideTrafficInfo = Boolean(sub?.hideTrafficInfo);
  memberForm.notifyOnAccess = sub ? sub.notifyOnAccess !== false : true;
  memberForm.fetchMinIntervalInput =
    sub && typeof sub.fetchMinInterval === 'number' && sub.fetchMinInterval >= 0 ? sub.fetchMinInterval : '';
  memberForm.fetchLimitMode = sub?.fetchLimitMode === 'strict' ? 'strict' : 'cache';
  memberForm.portalMode = sub?.portalMode || 'inherit';
  memberForm.portalRedirectUrl = sub?.portalRedirectUrl || '';
  memberForm.portalNotice = sub?.portalNotice || '';
  showAdvancedPolicies.value =
    kind === 'temporary' ||
    Boolean(
      sub?.burnAfterRead ||
      (sub?.maxUses && sub.maxUses > 0) ||
      (sub?.graceSeconds && sub.graceSeconds > 0 && sub.graceSeconds !== 60) ||
      (sub?.expireMode && sub.expireMode !== 'never') ||
      (sub?.maxUniqueIps && sub.maxUniqueIps > 0) ||
      sub?.passcode ||
      sub?.lockedTarget ||
      (sub?.clientPolicy && sub.clientPolicy !== 'inherit') ||
      (sub?.allowedClients && sub.allowedClients.length > 0) ||
      (sub?.failAction && sub.failAction !== (kind === 'standard' ? 'notice_node' : 'disguise')) ||
      (typeof sub?.fetchMinInterval === 'number' && sub.fetchMinInterval >= 0) ||
      (sub?.portalMode && sub.portalMode !== 'inherit') ||
      sub?.portalRedirectUrl ||
      sub?.portalNotice,
    );

  memberDialogOpen.value = true;
}

async function submitMemberDialog() {
  if (savingMember.value) return;
  if (!memberForm.email.trim()) {
    showToast(t('members.toastEmailRequired'), 'warning');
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
    const payload: UpsertMemberPayload = {
      kind: memberForm.kind,
      email: memberForm.email.trim(),
      note: memberForm.note.trim(),
      totalGB:
        memberForm.kind !== 'public' && memberForm.totalGBInput > 0
          ? Math.round(memberForm.totalGBInput * BYTES_PER_GB)
          : 0,
      resetDay: memberForm.kind !== 'public' ? Math.max(0, Math.min(28, Number(memberForm.resetDay) || 0)) : 0,
      expiryTime: memberForm.kind !== 'public' ? parseDateEndOfDayMs(memberForm.expiryDate) : 0,
      maxOnlineIps: memberForm.kind !== 'public' ? Math.max(0, Number(memberForm.maxOnlineIps) || 0) : 0,
      enable: memberForm.enable,
      planId: memberForm.planId,
      token: memberForm.token.trim() || undefined,
      displayName: memberForm.displayName.trim(),
      description: memberForm.description.trim(),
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
      await updateMember(editingMemberId.value, payload);
      showToast(t('members.toastUpdated'), 'success');
    } else {
      await createMember(payload);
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

async function confirmResetTraffic(item: GlobalMemberItem) {
  if (busyId.value) return;
  const confirmed = await confirmAction({
    title: t('members.resetTrafficConfirmTitle'),
    message: t('members.resetTrafficConfirmMessage', { email: item.member.email }),
    confirmText: t('members.resetTrafficConfirmBtn'),
    cancelText: t('members.cancel'),
    variant: 'warning',
  });
  if (!confirmed) return;
  await handleResetTraffic(item);
}

async function confirmKick(item: GlobalMemberItem) {
  if (busyId.value) return;
  const confirmed = await confirmAction({
    title: t('members.kickConfirmTitle'),
    message: t('members.kickConfirmMessage', { email: item.member.email }),
    confirmText: t('members.kickConfirmBtn'),
    cancelText: t('members.cancel'),
    variant: 'warning',
  });
  if (!confirmed) return;
  await handleKick(item);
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

function handleMemberCardContextMenu(event: MouseEvent, item: GlobalMemberItem): void {
  const isBusy = busyId.value === item.member.id;
  const isPublic = itemKind(item) === 'public';
  const menuItems: ContextMenuItem[] = [];

  if (item.subscription?.token) {
    menuItems.push(
      {
        label: t('members.copySubscription'),
        icon: Copy,
        action: () => openLinkModal(item),
      },
      {
        label: t('members.qrTitle'),
        icon: QrCode,
        action: () => handleOpenUserQR(item.member.email, buildUserSubUrl(item)),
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
  );

  if (!isPublic) {
    menuItems.push({
      label: t('members.trafficHistoryAria'),
      icon: BarChart3,
      action: () => openTrafficHistoryDialog(item),
    });
  }

  menuItems.push({
    label: t('members.editUserAria'),
    icon: Pencil,
    action: () => openEditDialog(item),
  });

  if (!isPublic) {
    menuItems.push(
      { type: 'separator' },
      {
        label: t('members.resetTraffic'),
        icon: RotateCcw,
        disabled: isBusy,
        action: () => confirmResetTraffic(item),
      },
      {
        label: t('members.kickOffline'),
        icon: WifiOff,
        disabled: isBusy,
        action: () => confirmKick(item),
      },
    );
  }

  menuItems.push(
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

let unregisterStream: (() => void) | null = null;

onMounted(() => {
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
              <Users aria-hidden="true" class="h-5 w-5" stroke-width="1.5" />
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
        <div class="grid grid-cols-1 md:grid-cols-2 gap-4">
          <div
            v-for="item in paginatedMembers"
            :key="item.member.id"
            :class="item.member.enable ? '' : 'opacity-70'"
            class="bezel-card bezel-card-interactive flex h-full flex-col"
            data-testid="global-member-card"
            @contextmenu="handleMemberCardContextMenu($event, item)"
          >
            <div class="bezel-card-inner bezel-sections flex flex-1 flex-col overflow-hidden">
              <div class="flex flex-1 flex-col gap-3">
                <!-- Row Header (Fixed Single-Line) -->
                <div class="flex items-center justify-between gap-2">
                  <div class="flex min-w-0 flex-1 items-center gap-2">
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
                    <span
                      :title="
                        [item.subscription?.displayName || item.member.email, memberSubtitle(item)]
                          .filter(Boolean)
                          .join(' · ')
                      "
                      class="font-semibold text-sm text-fg truncate"
                    >
                      {{ item.subscription?.displayName || item.member.email }}
                    </span>
                    <Badge
                      v-if="itemKind(item) !== 'standard'"
                      :variant="itemKind(item) === 'public' ? 'info' : 'warning'"
                      class="shrink-0"
                      size="xs"
                    >
                      {{ kindShortLabel(itemKind(item)) }}
                    </Badge>
                    <Badge v-if="item.member.online" class="px-2 shrink-0" size="xs" variant="success">
                      <Activity class="h-3 w-3" />
                      {{
                        item.member.onlineIps?.length
                          ? t('members.onlineBadgeWithIps', { count: item.member.onlineIps.length })
                          : t('members.onlineBadge')
                      }}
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
                      v-if="itemKind(item) !== 'public'"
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
                        <template v-if="itemKind(item) !== 'public'">
                          <DropdownMenuItem @select="openTrafficHistoryDialog(item)">
                            <BarChart3 />
                            <span>{{ t('members.trafficHistoryAria') }}</span>
                          </DropdownMenuItem>
                          <DropdownMenuItem :disabled="busyId === item.member.id" @select="confirmResetTraffic(item)">
                            <RotateCcw />
                            <span>{{ t('members.resetTraffic') }}</span>
                          </DropdownMenuItem>
                          <DropdownMenuItem :disabled="busyId === item.member.id" @select="confirmKick(item)">
                            <WifiOff />
                            <span>{{ t('members.kickOffline') }}</span>
                          </DropdownMenuItem>
                        </template>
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
                <div v-if="itemKind(item) !== 'public'" class="my-auto space-y-2 text-[11px] text-fg-muted">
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
                    <span v-if="item.subscription?.burnAfterRead" class="text-amber-600 dark:text-amber-400">
                      {{ t('members.burnAfterReadLabel') }}
                    </span>
                    <span v-if="item.subscription && item.subscription.maxUses > 0">
                      {{
                        t('members.usageSummary', { used: item.subscription.usedCount, max: item.subscription.maxUses })
                      }}
                    </span>
                  </div>
                </div>

                <!-- Compact summary for public showcase kind -->
                <div v-else class="my-auto flex flex-wrap items-center gap-1.5 text-xs text-fg-muted">
                  <span class="text-[11px] text-fg-subtle">{{ t('members.publicShortLabel') }}</span>
                  <span
                    v-for="tag in (item.subscription?.tags || []).slice(0, 4)"
                    :key="tag"
                    class="inline-flex h-5 items-center rounded-sm border border-line bg-transparent px-2 text-[11px] text-fg-muted"
                  >
                    {{ tag }}
                  </span>
                </div>
              </div>

              <!-- Fixed-Height Single Inline Meta Row (Full-Bleed Divider Band): Bound Plan (Left) + Subtitle/Note (Right) -->
              <div class="flex items-center justify-between gap-3 text-xs">
                <div class="flex min-w-0 max-w-52 items-center gap-1.5 shrink-0">
                  <span class="text-[11px] text-fg-subtle shrink-0">{{ t('members.boundPlanLabel') }}</span>

                  <button
                    v-if="profiles.length === 0 && !(item.plan?.planId || item.subscription?.planId)"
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
                      v-if="!(item.plan?.planId || item.subscription?.planId)"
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
                      <span class="truncate">{{
                        item.plan?.planName || item.plan?.planId || item.subscription?.planId
                      }}</span>
                    </span>
                  </button>
                </div>

                <span
                  v-if="memberSubtitle(item)"
                  :title="memberSubtitle(item)"
                  class="min-w-0 flex-1 truncate text-right text-[11px] text-fg-subtle"
                >
                  {{ memberSubtitle(item) }}
                </span>
              </div>
            </div>

            <!-- Bottom Tray: Enable Switch (Left) + Subscription Actions (Right) -->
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

              <div v-if="item.subscription?.token" class="flex items-center gap-1.5">
                <button
                  :aria-label="t('members.qrTitle')"
                  :title="t('members.qrTitle')"
                  class="inline-flex h-7 w-7 items-center justify-center rounded-md border border-line bg-card-inner text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors cursor-pointer"
                  data-testid="member-qr-primary-link"
                  type="button"
                  @click="handleOpenUserQR(item.member.email, buildUserSubUrl(item))"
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

    <!-- Create / Edit User & Subscription Dialog (2 Sections) -->
    <Dialog :open="memberDialogOpen" @update:open="memberDialogOpen = $event">
      <DialogContent :aria-describedby="undefined" size="xl">
        <DialogHeader>
          <div class="flex items-start justify-between gap-3">
            <div class="flex items-center gap-3 min-w-0">
              <Users class="h-5 w-5 text-fg-muted shrink-0" />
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
          <!-- Section 1: Basic Info, Kind & Single Plan Binding -->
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
                  <Select :model-value="memberForm.kind" @update:model-value="(v) => (memberForm.kind = v as UserKind)">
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
                  <span class="text-fg-muted">{{ t('members.dialogEmailLabel') }}</span>
                  <Input
                    v-model="memberForm.email"
                    :placeholder="t('members.dialogEmailPlaceholder')"
                    data-testid="member-dialog-email-input"
                  />
                </label>
                <label class="flex flex-col gap-1.5">
                  <span class="text-fg-muted">{{ t('members.displayNameLabel') }}</span>
                  <Input v-model="memberForm.displayName" :placeholder="t('members.displayNamePlaceholder')" />
                </label>
                <label class="flex flex-col gap-1.5 sm:col-span-2">
                  <span class="text-fg-muted">{{ t('members.tokenLabel') }}</span>
                  <Input v-model="memberForm.token" :placeholder="t('members.tokenPlaceholder')" class="font-mono" />
                </label>

                <div v-if="memberForm.kind === 'public'" class="sm:col-span-2 space-y-1.5">
                  <Label class="text-fg-muted">{{ t('members.tagsLabel') }}</Label>
                  <TagInput
                    v-model="memberForm.tags"
                    :placeholder="t('members.tagsPlaceholder')"
                    data-testid="member-dialog-tags-input"
                  />
                </div>

                <label v-if="memberForm.kind === 'public'" class="flex flex-col gap-1.5 sm:col-span-2">
                  <span class="text-fg-muted">{{ t('members.publicDescLabel') }}</span>
                  <Textarea
                    v-model="memberForm.description"
                    :placeholder="t('members.publicDescPlaceholder')"
                    class="px-3 py-2 text-xs text-fg placeholder:text-fg-subtle"
                    data-testid="member-dialog-description-input"
                    rows="2"
                  />
                </label>

                <label class="flex flex-col gap-1.5 sm:col-span-2">
                  <span class="text-fg-muted">{{ t('members.dialogNoteLabel') }}</span>
                  <Textarea
                    v-model="memberForm.note"
                    :placeholder="t('members.dialogNotePlaceholder')"
                    class="px-3 py-2 text-xs text-fg placeholder:text-fg-subtle"
                    data-testid="member-dialog-note-input"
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

          <!-- Section 2: Quota & Subscription Guardrails (core visible + collapsible advanced policies) -->
          <div v-else class="bezel-sections text-xs">
            <div v-if="memberForm.kind !== 'public'" class="grid grid-cols-1 sm:grid-cols-2 gap-3">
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
            </div>

            <!-- Collapsible Advanced Access / Rate-Limit / Portal Policies -->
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

              <div v-if="showAdvancedPolicies" class="mt-3 space-y-4">
                <div class="flex flex-wrap items-center gap-4">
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
                    <Input v-model.number="memberForm.maxUses" min="0" type="number" />
                  </label>
                  <label class="flex flex-col gap-1.5">
                    <span class="text-fg-muted">{{ t('members.graceSecondsLabel') }}</span>
                    <Input v-model.number="memberForm.graceSeconds" max="86400" min="0" type="number" />
                  </label>
                  <label class="flex flex-col gap-1.5">
                    <span class="text-fg-muted">{{ t('members.expireModeLabel') }}</span>
                    <Select
                      :model-value="memberForm.expireMode"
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
                  </label>
                  <label
                    v-if="memberForm.expireMode === 'after_first_use' || memberForm.expireMode === 'duration'"
                    class="flex flex-col gap-1.5"
                  >
                    <span class="text-fg-muted">{{ t('members.expireDurationHoursLabel') }}</span>
                    <Input v-model.number="memberForm.expireDurationHours" min="1" type="number" />
                  </label>
                  <label v-else-if="memberForm.expireMode === 'fixed'" class="flex flex-col gap-1.5">
                    <span class="text-fg-muted">{{ t('members.dialogExpiryLabel') }}</span>
                    <Input v-model="memberForm.subExpiryDate" type="date" />
                  </label>

                  <label class="flex flex-col gap-1.5">
                    <span class="text-fg-muted">{{ t('members.maxUniqueIpsLabel') }}</span>
                    <Input v-model.number="memberForm.maxUniqueIps" min="0" type="number" />
                  </label>
                  <label class="flex flex-col gap-1.5">
                    <span class="text-fg-muted">{{ t('members.ipWindowHoursLabel') }}</span>
                    <Input v-model.number="memberForm.ipWindowHours" min="1" type="number" />
                  </label>
                  <label class="flex flex-col gap-1.5">
                    <span class="text-fg-muted">{{ t('members.passcodeLabel') }}</span>
                    <Input v-model="memberForm.passcode" :placeholder="t('members.passcodePlaceholder')" />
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

                <div class="grid grid-cols-1 sm:grid-cols-2 gap-3 border-t border-line-subtle pt-3">
                  <label class="flex flex-col gap-1.5">
                    <span class="text-fg-muted">{{ t('members.fetchMinIntervalLabel') }}</span>
                    <Input
                      v-model="memberForm.fetchMinIntervalInput"
                      :placeholder="t('members.fetchMinIntervalPlaceholder')"
                      data-testid="member-dialog-fetch-min-interval-input"
                      max="1440"
                      min="0"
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

<script lang="ts" setup>
import { computed, ref } from 'vue';
import type { SubscriptionItem } from '@/core/types.js';
import {
  AlertCircle,
  Check,
  Clock,
  Copy,
  ExternalLink,
  Eye,
  FileCode2,
  Link2,
  Lock,
  Pencil,
  QrCode,
  RefreshCw,
  Shield,
  ShieldAlert,
  ShieldCheck,
  Trash2,
} from '@lucide/vue';
import { formatBytes } from '@/core/utils/format-utils.js';
import { getItemTags } from '@/utils/tags.js';
import { isAutoUpdatePaused } from '@/core/domain/auto-update.js';
import { isLocalSubscriptionItem } from '@/core/utils/url-validators.js';
import type { StoreResourceItem } from '@/queries/useAppDataQueries.js';
import { TIMING } from '@/constants/timing.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { Switch } from '@/components/ui/switch/index.js';
import MoreActionsMenu from '@/components/shared/MoreActionsMenu.vue';
import { DropdownMenuItem, DropdownMenuSeparator } from '@/components/ui/dropdown-menu/index.js';
import { useI18n } from '@/i18n/index.js';
import { normalizeWebsiteUrl } from '@/utils/url-origin.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import { openContextMenu } from '@/composables/useContextMenu.js';

const props = withDefaults(
  defineProps<{
    subscription:
      | StoreResourceItem
      | (SubscriptionItem & {
          detectedName?: string;
          website?: string;
          excludeTraffic?: boolean;
        });
    isSelectionMode?: boolean;
    isSelected?: boolean;
  }>(),
  {
    isSelectionMode: false,
    isSelected: false,
  },
);

const emit = defineEmits<{
  delete: [];
  change: [enabled?: boolean];
  update: [];
  edit: [];
  preview: [];
  qrcode: [];
  applyDetectedName: [name: string];
  'filter-tag': [tag: string];
  'toggle-select': [];
}>();
const { t } = useI18n();
const { showToast } = useToastStore();

const copiedUrl = ref(false);
const copySubscriptionUrl = async () => {
  if (!props.subscription?.url) return;
  const copied = await copyTextToClipboard(props.subscription.url);
  if (copied) {
    copiedUrl.value = true;
    showToast(t('notices.copied'), 'success');
    setTimeout(() => {
      copiedUrl.value = false;
    }, 1500);
  } else {
    showToast(t('notices.copyFailed'), 'error');
  }
};

const isLocalSub = computed(() => isLocalSubscriptionItem(props.subscription));

const localContentSummary = computed(() => {
  if (!isLocalSub.value) return '';
  const content = String(props.subscription.content || '');
  const bytes = new TextEncoder().encode(content).length;
  return t('subscriptions.localInlineSummary', { size: formatBytes(bytes) });
});

function handleCardContextMenu(event: MouseEvent): void {
  if (props.isSelectionMode) return;
  const items: Parameters<typeof openContextMenu>[1] = [
    {
      label: isLocalSub.value ? t('subscriptions.reparseContent') : t('subscriptions.updateNodeInfo'),
      icon: RefreshCw,
      disabled: Boolean(props.subscription.isUpdating),
      action: () => emit('update'),
    },
    {
      label: t('actions.previewNodes'),
      icon: Eye,
      action: () => emit('preview'),
    },
  ];
  if (!isLocalSub.value && props.subscription?.url) {
    items.push(
      {
        label: t('actions.copyLink'),
        icon: Copy,
        action: copySubscriptionUrl,
      },
      {
        label: t('actions.showQrCode'),
        icon: QrCode,
        action: () => emit('qrcode'),
      },
    );
  }
  items.push(
    {
      label: t('actions.edit'),
      icon: Pencil,
      action: () => emit('edit'),
    },
    { type: 'separator' },
    {
      label: t('actions.delete'),
      icon: Trash2,
      destructive: true,
      action: () => emit('delete'),
    },
  );
  openContextMenu(event, items);
}

const subTags = computed(() => getItemTags(props.subscription));
const visibleTags = computed(() => subTags.value.slice(0, 2));
const overflowCount = computed(() => Math.max(0, subTags.value.length - 2));

const getProtocol = (url?: string) => {
  try {
    if (!url) return 'unknown';
    const lowerUrl = url.toLowerCase();
    if (lowerUrl.startsWith('https://')) return 'https';
    if (lowerUrl.startsWith('http://')) return 'http';
    if (lowerUrl.includes('clash')) return 'clash';
  } catch {
    return 'unknown';
  }
  return 'unknown';
};

const protocol = computed(() => getProtocol(props.subscription.url));

// 机场自报名称（订阅响应头的 Profile-Title / Content-Disposition），仅用于展示提示
const detectedName = computed(() => {
  const value = props.subscription?.detectedName;
  return typeof value === 'string' ? value.trim() : '';
});

// 展示优先级：响应头自报名称（仅作提示，不覆盖用户命名）
const normalizedSubscriptionName = computed(() => String(props.subscription?.name || '').trim());
const hasDifferentDetectedName = computed(
  () => Boolean(detectedName.value) && detectedName.value !== normalizedSubscriptionName.value,
);

const protocolStyle = computed(() => {
  if (isLocalSub.value) {
    return {
      text: t('subscriptions.localBadge'),
      dot: 'bg-violet-500',
      style: 'border-violet-500/35 bg-violet-500/10 text-violet-500',
    };
  }
  const p = protocol.value;
  switch (p) {
    case 'https':
      return {
        text: 'HTTPS',
        dot: 'bg-emerald-500',
        style: 'border-line bg-transparent text-fg-muted',
      };
    case 'clash':
      return {
        text: 'CLASH',
        dot: 'bg-sky-500',
        style: 'border-line bg-transparent text-fg-muted',
      };
    case 'http':
      return {
        text: 'HTTP',
        dot: 'bg-amber-500',
        style: 'border-line bg-transparent text-fg-muted',
      };
    default:
      return {
        text: 'SUB',
        dot: 'bg-fg-subtle',
        style: 'border-line bg-transparent text-fg-muted',
      };
  }
});

const trafficInfo = computed(() => {
  const info = props.subscription.userInfo;
  const REASONABLE_TRAFFIC_LIMIT_BYTES = 10 * 1024 * 1024 * 1024 * 1024 * 1024;
  if (
    !info ||
    info.total === undefined ||
    info.download === undefined ||
    info.upload === undefined ||
    info.total >= REASONABLE_TRAFFIC_LIMIT_BYTES
  ) {
    return null;
  }
  const total = info.total;
  const used = info.download + info.upload;
  const percentage = total > 0 ? Math.min((used / total) * 100, 100) : 0;
  return {
    used: formatBytes(used),
    total: formatBytes(total),
    percentage: percentage,
  };
});

const expiryInfo = computed(() => {
  const expireTimestamp = props.subscription.userInfo?.expire;
  if (!expireTimestamp) return null;
  const REASONABLE_EXPIRY_LIMIT_DAYS = 365 * 10;
  const expiryDate = new Date(expireTimestamp * TIMING.SECOND_IN_MS);
  const now = new Date();
  expiryDate.setHours(0, 0, 0, 0);
  now.setHours(0, 0, 0, 0);
  const diffDays = Math.ceil((expiryDate.getTime() - now.getTime()) / (1000 * 60 * 60 * 24));
  if (diffDays > REASONABLE_EXPIRY_LIMIT_DAYS) {
    return null;
  }
  let style = 'text-fg-muted';
  if (diffDays < 0) {
    style = 'text-status-danger font-semibold';
  } else if (diffDays <= 7) {
    style = 'text-status-warning font-semibold';
  }
  return {
    date: expiryDate.toLocaleDateString(),
    daysRemaining:
      diffDays < 0
        ? t('subscriptions.expired')
        : diffDays === 0
          ? t('subscriptions.expiresToday')
          : t('subscriptions.expiresInDays', { count: diffDays }),
    style,
  };
});

const websiteUrl = computed(() => {
  const explicitWebsite = normalizeWebsiteUrl(props.subscription.website);
  if (explicitWebsite) return explicitWebsite;

  const notes = props.subscription.notes;
  if (!notes) return null;
  const urlRegex = /(https?:\/\/[^\s]+)/g;
  const matches = notes.match(urlRegex);
  return matches ? matches[0] : null;
});

const noteWithoutUrl = computed(() => {
  const notes = props.subscription.notes;
  if (!notes) return '';
  const urlRegex = /(https?:\/\/[^\s]+)/g;
  return notes.replace(urlRegex, '').trim();
});

const ONE_DAY_MS = 24 * 60 * 60 * 1000;

function padTwoDigits(num: number): string {
  return String(num).padStart(2, '0');
}

function formatCardTimestamp(rawValue: unknown): { label: string; fullDateTime: string } | null {
  const parsedMs =
    typeof rawValue === 'number'
      ? rawValue
      : typeof rawValue === 'string' && rawValue.trim()
        ? Date.parse(rawValue)
        : Number.NaN;
  if (!Number.isFinite(parsedMs)) return null;

  const now = new Date();
  const targetDate = new Date(parsedMs);
  const timePart = `${padTwoDigits(targetDate.getHours())}:${padTwoDigits(targetDate.getMinutes())}`;

  const todayStart = new Date(now);
  todayStart.setHours(0, 0, 0, 0);
  const targetDayStart = new Date(targetDate);
  targetDayStart.setHours(0, 0, 0, 0);
  const calendarDayDiff = Math.round((todayStart.getTime() - targetDayStart.getTime()) / ONE_DAY_MS);

  let label = timePart;
  if (calendarDayDiff === 1) {
    label = `${t('subscriptions.nodeCacheYesterday')} ${timePart}`;
  } else if (calendarDayDiff === 2) {
    label = `${t('subscriptions.nodeCacheDayBeforeYesterday')} ${timePart}`;
  } else if (calendarDayDiff >= 3 && calendarDayDiff <= 7) {
    label = `${t('subscriptions.nodeCacheDaysAgo', { count: calendarDayDiff })} ${timePart}`;
  } else if (calendarDayDiff > 7) {
    const monthDay = `${padTwoDigits(targetDate.getMonth() + 1)}-${padTwoDigits(targetDate.getDate())} ${timePart}`;
    label = targetDate.getFullYear() === now.getFullYear() ? monthDay : `${targetDate.getFullYear()}-${monthDay}`;
  }

  const fullDateTime = `${targetDate.getFullYear()}-${padTwoDigits(targetDate.getMonth() + 1)}-${padTwoDigits(targetDate.getDate())} ${timePart}:${padTwoDigits(targetDate.getSeconds())}`;
  return { label, fullDateTime };
}

const lastErrorText = computed(() => {
  const raw = props.subscription.lastError;
  return typeof raw === 'string' ? raw.trim() : '';
});

const protectiveCacheIndicator = computed(() => {
  if (props.subscription.enableNodeCache !== true || lastErrorText.value) return null;

  const formatted = formatCardTimestamp(props.subscription.nodeCacheUpdatedAt);
  if (!formatted) {
    return {
      hasCache: false as const,
      tooltip: t('subscriptions.nodeCacheEmptyTooltip'),
    };
  }

  const count = props.subscription.nodeCacheCount;
  const countLabel =
    typeof count === 'number' && Number.isFinite(count) && count > 0
      ? t('subscriptions.nodeCacheTooltipCount', { count })
      : '';
  return {
    hasCache: true as const,
    tooltip: [t('subscriptions.nodeCacheEnabledTooltip'), formatted.fullDateTime, countLabel]
      .filter(Boolean)
      .join(' · '),
  };
});

const errorStatusInfo = computed(() => {
  if (!lastErrorText.value) return null;

  const enableCache = props.subscription.enableNodeCache === true;
  const formattedCache = enableCache ? formatCardTimestamp(props.subscription.nodeCacheUpdatedAt) : null;
  const isFallback = enableCache && (Boolean(formattedCache) || (props.subscription.nodeCount ?? 0) > 0);
  const headline = isFallback
    ? formattedCache
      ? t('subscriptions.updateFailedFallbackWithTime', { time: formattedCache.label })
      : t('subscriptions.updateFailedFallbackCached')
    : t('subscriptions.updateFailedBadge');
  const tooltip = [headline, formattedCache?.fullDateTime, lastErrorText.value].filter(Boolean).join(' · ');

  return {
    isFallback,
    headline,
    detail: lastErrorText.value,
    tooltip,
  };
});

const lastUpdateInfo = computed(() => {
  const formatted = formatCardTimestamp(props.subscription.lastUpdate);
  if (!formatted) return null;
  return {
    label: formatted.label,
    tooltip: `${t('subscriptions.lastUpdateLabel')} · ${formatted.fullDateTime}`,
  };
});
</script>

<template>
  <div
    :class="{ 'cursor-pointer': isSelectionMode }"
    class="group relative h-full hover:z-10"
    @click="isSelectionMode ? emit('toggle-select') : null"
    @contextmenu="handleCardContextMenu"
  >
    <div
      :class="[
        isSelectionMode && isSelected ? 'bezel-card-selected' : '',
        {
          'opacity-60': !subscription.enabled && !isSelectionMode,
        },
      ]"
      class="bezel-card bezel-card-interactive relative flex h-full flex-col overflow-hidden"
    >
      <div class="bezel-card-inner relative z-10 flex flex-1 flex-col overflow-hidden">
        <div class="p-3.5 pb-2.5">
          <div class="flex items-center justify-between gap-2">
            <div class="flex h-7 min-w-0 flex-1 items-center gap-2 overflow-hidden">
              <div v-if="isSelectionMode" class="shrink-0">
                <div
                  :class="isSelected ? 'bg-accent border-accent text-accent-fg' : 'border-line-strong bg-transparent'"
                  class="w-4 h-4 rounded-sm border flex items-center justify-center transition-colors"
                >
                  <Check v-if="isSelected" class="h-3 w-3" stroke-width="3" />
                </div>
              </div>

              <h3
                :class="noteWithoutUrl || hasDifferentDetectedName ? 'max-w-[65%] shrink-0' : 'min-w-0'"
                :title="subscription.name || t('subscriptions.unnamed')"
                class="truncate text-base font-semibold leading-snug text-fg"
              >
                {{ subscription.name || t('subscriptions.unnamed') }}
              </h3>

              <div
                v-if="hasDifferentDetectedName"
                :title="t('subscriptions.detectedNameHint')"
                class="flex min-w-0 shrink items-center gap-1 text-xs text-fg-muted"
              >
                <Lock aria-hidden="true" class="h-3 w-3 shrink-0" />
                <span class="truncate">{{ detectedName }}</span>
                <button
                  :title="t('subscriptions.applyDetectedName')"
                  class="shrink-0 font-medium text-fg hover:text-fg-muted underline underline-offset-2 transition-colors"
                  type="button"
                  @click.stop="emit('applyDetectedName', detectedName)"
                >
                  {{ t('subscriptions.applyDetectedNameShort') }}
                </button>
              </div>

              <span
                v-if="noteWithoutUrl"
                :title="noteWithoutUrl"
                class="min-w-0 flex-1 truncate text-xs text-fg-muted"
                data-testid="subscription-notes"
              >
                {{ noteWithoutUrl }}
              </span>
            </div>

            <div
              v-if="!isSelectionMode"
              class="shrink-0 flex items-center gap-0.5 opacity-100 md:opacity-75 md:group-hover:opacity-100 md:focus-within:opacity-100 transition-opacity duration-200"
            >
              <a
                v-if="websiteUrl"
                :aria-label="t('subscriptions.visitWebsite')"
                :href="websiteUrl"
                :title="t('subscriptions.visitWebsite')"
                class="flex h-7 w-7 items-center justify-center rounded-md border border-transparent hover:border-line-strong hover:bg-hover text-fg-muted hover:text-fg transition-colors"
                data-testid="subscription-website-link"
                rel="noopener noreferrer"
                target="_blank"
                @click.stop
              >
                <ExternalLink class="h-4 w-4" />
              </a>
              <button
                :aria-label="t('actions.edit')"
                :title="t('actions.edit')"
                class="flex h-7 w-7 items-center justify-center rounded-md border border-transparent hover:border-line-strong hover:bg-hover text-fg-muted hover:text-fg transition-colors"
                type="button"
                @click.stop="emit('edit')"
              >
                <Pencil class="w-4 h-4" />
              </button>
              <MoreActionsMenu
                :aria-label="t('actions.moreActions')"
                menu-width-class="w-40"
                trigger-class="h-7 w-7 border-transparent"
              >
                <template #menu>
                  <DropdownMenuItem data-testid="subscription-menu-preview" @select="emit('preview')">
                    <Eye />
                    <span>{{ t('actions.previewNodes') }}</span>
                  </DropdownMenuItem>
                  <DropdownMenuItem
                    v-if="!isLocalSub && subscription.url"
                    data-testid="subscription-menu-qrcode"
                    @select="emit('qrcode')"
                  >
                    <QrCode stroke-width="1.5" />
                    <span>{{ t('actions.showQrCode') }}</span>
                  </DropdownMenuItem>
                  <DropdownMenuSeparator />
                  <DropdownMenuItem
                    data-testid="subscription-menu-delete"
                    variant="destructive"
                    @select="emit('delete')"
                  >
                    <Trash2 />
                    <span>{{ t('actions.delete') }}</span>
                  </DropdownMenuItem>
                </template>
              </MoreActionsMenu>
            </div>
          </div>

          <div class="mt-2 flex flex-wrap items-center gap-1.5">
            <span
              :class="protocolStyle.style"
              class="inline-flex h-5 items-center gap-1.5 shrink-0 rounded-sm border px-2 text-xs font-mono leading-none uppercase tracking-wider"
            >
              <span :class="protocolStyle.dot" class="h-1.5 w-1.5 rounded-full shrink-0"></span>
              {{ protocolStyle.text }}
            </span>

            <span
              v-if="subscription.clashProxyProvider && !isLocalSub"
              :title="t('subscriptions.clashProxyProviderDesc')"
              class="inline-flex h-5 items-center gap-1 shrink-0 rounded-sm border border-sky-500/35 bg-sky-500/10 px-2 text-xs font-medium leading-none text-sky-600 dark:text-sky-400"
              data-testid="subscription-clash-provider-badge"
            >
              {{ t('subscriptions.clashProxyProviderBadge') }}
            </span>

            <div
              v-if="subTags.length > 0"
              class="flex flex-wrap items-center gap-1.5"
              data-testid="subscription-card-tags"
            >
              <button
                v-for="tag in visibleTags"
                :key="tag"
                :title="tag"
                class="inline-flex h-5 max-w-27.5 shrink-0 items-center rounded-sm border border-line bg-transparent px-2 text-xs font-medium leading-none text-fg-muted transition-colors hover:bg-hover hover:text-fg cursor-pointer"
                data-testid="subscription-tag-badge"
                type="button"
                @click.stop="emit('filter-tag', tag)"
              >
                <span class="truncate">{{ tag }}</span>
              </button>
              <span
                v-if="overflowCount > 0"
                :title="subTags.join(', ')"
                class="inline-flex h-5 shrink-0 items-center rounded-sm border border-line bg-transparent px-2 text-xs font-mono leading-none text-fg-subtle"
              >
                +{{ overflowCount }}
              </span>
            </div>

            <span
              v-if="!isLocalSub && isAutoUpdatePaused(subscription)"
              :title="t('subscriptions.autoUpdatePausedHint')"
              class="inline-flex h-5 items-center gap-1.5 shrink-0 rounded-sm border border-amber-500/40 bg-amber-500/10 px-2 text-xs font-medium leading-none text-status-warning"
              data-testid="subscription-auto-update-paused-badge"
            >
              <span class="h-1.5 w-1.5 rounded-full shrink-0 bg-amber-400"></span>
              {{ t('subscriptions.autoUpdatePausedBadge') }}
            </span>
          </div>
        </div>

        <div
          v-if="!isLocalSub"
          :class="{ 'pointer-events-none': isSelectionMode }"
          class="border-t border-line-subtle flex h-9 items-center gap-1.5 px-3.5"
        >
          <Link2 class="h-3.5 w-3.5 shrink-0 text-fg-subtle" />
          <span
            :aria-label="t('subscriptions.urlLabel')"
            :title="subscription.url"
            class="min-w-0 flex-1 truncate font-mono text-xs text-fg-muted select-all"
          >
            {{ subscription.url }}
          </span>
          <button
            :aria-label="t('actions.copyLink')"
            :title="t('actions.copyLink')"
            class="flex h-6 w-6 shrink-0 items-center justify-center rounded-sm text-fg-subtle transition-colors hover:bg-hover hover:text-fg"
            type="button"
            @click.stop="copySubscriptionUrl"
          >
            <Check v-if="copiedUrl" class="h-3.5 w-3.5 text-emerald-500" stroke-width="2.5" />
            <Copy v-else class="h-3.5 w-3.5" />
          </button>
        </div>
        <div
          v-else
          class="border-t border-line-subtle flex h-9 items-center gap-1.5 px-3.5"
          data-testid="subscription-local-summary"
        >
          <FileCode2 class="h-3.5 w-3.5 shrink-0 text-violet-500" />
          <span class="min-w-0 flex-1 truncate font-mono text-xs text-fg-muted">
            {{ localContentSummary }}
          </span>
        </div>

        <div class="border-t border-line-subtle flex flex-1 flex-col justify-center gap-2 px-3.5 py-3 text-xs">
          <!-- Unified Traffic, Expiry & Node Count Block -->
          <div class="flex items-center justify-between gap-2 text-xs min-w-0">
            <div class="flex min-w-0 items-center gap-1.5 font-mono tabular-nums text-fg-muted">
              <span v-if="trafficInfo" class="truncate">
                <span class="font-semibold text-fg">{{ trafficInfo.used }}</span> / {{ trafficInfo.total }}
              </span>
              <span v-else class="font-sans text-fg-subtle truncate">{{ t('subscriptions.noTrafficData') }}</span>

              <template v-if="expiryInfo">
                <span class="text-fg-subtle shrink-0">·</span>
                <span :class="expiryInfo.style" class="shrink-0">{{ expiryInfo.daysRemaining }}</span>
              </template>
            </div>

            <span class="font-mono font-semibold text-fg shrink-0 tabular-nums">
              {{
                subscription.isUpdating
                  ? t('subscriptions.updating')
                  : t('subscriptions.nodeCount', { count: subscription.nodeCount || 0 })
              }}
            </span>
          </div>

          <div class="h-1.5 w-full overflow-hidden rounded-full bg-line/45">
            <div
              v-if="trafficInfo"
              :class="
                trafficInfo.percentage >= 95
                  ? 'bg-red-500'
                  : trafficInfo.percentage >= 80
                    ? 'bg-amber-500'
                    : 'bg-emerald-500'
              "
              :style="{ width: trafficInfo.percentage + '%' }"
              class="h-full rounded-full transition-all duration-300"
            ></div>
          </div>
        </div>

        <!-- Fixed h-9 Full-bleed Status Bar (healthy update info OR error banner) -->
        <div
          v-if="errorStatusInfo"
          :class="
            errorStatusInfo.isFallback
              ? 'border-status-warning-border bg-status-warning-bg text-status-warning'
              : 'border-status-danger-border bg-status-danger-bg text-status-danger'
          "
          :title="errorStatusInfo.tooltip"
          class="flex h-9 items-center justify-between gap-2.5 border-t px-3.5 text-xs min-w-0"
          data-testid="subscription-error-banner"
        >
          <div class="flex min-w-0 flex-1 items-center gap-1.5">
            <ShieldAlert v-if="errorStatusInfo.isFallback" class="h-3.5 w-3.5 shrink-0" />
            <AlertCircle v-else class="h-3.5 w-3.5 shrink-0" />
            <span class="shrink-0 font-medium">{{ errorStatusInfo.headline }}</span>
            <span class="min-w-0 truncate opacity-80 font-mono">{{ errorStatusInfo.detail }}</span>
          </div>
          <span
            v-if="lastUpdateInfo"
            :title="lastUpdateInfo.tooltip"
            class="inline-flex shrink-0 items-center gap-1.5 font-mono opacity-85"
            data-testid="subscription-last-update"
          >
            <Clock class="h-3.5 w-3.5 shrink-0" />
            <span>{{ lastUpdateInfo.label }}</span>
          </span>
        </div>
        <div
          v-else
          class="flex h-9 items-center justify-between gap-2.5 border-t border-line-subtle px-3.5 text-xs text-fg-muted min-w-0"
        >
          <span v-if="lastUpdateInfo" class="inline-flex min-w-0 items-center gap-1.5">
            <span class="truncate">{{ t('subscriptions.lastUpdateLabel') }}</span>
            <span
              v-if="protectiveCacheIndicator"
              :aria-label="protectiveCacheIndicator.tooltip"
              :class="protectiveCacheIndicator.hasCache ? 'text-status-success' : 'text-fg-subtle'"
              :title="protectiveCacheIndicator.tooltip"
              class="inline-flex items-center"
              data-testid="subscription-node-cache-indicator"
            >
              <ShieldCheck v-if="protectiveCacheIndicator.hasCache" class="h-3.5 w-3.5 shrink-0" />
              <Shield v-else class="h-3.5 w-3.5 shrink-0" />
            </span>
          </span>
          <span v-else></span>

          <span
            v-if="lastUpdateInfo"
            :title="lastUpdateInfo.tooltip"
            class="inline-flex shrink-0 items-center gap-1.5 font-mono"
            data-testid="subscription-last-update"
          >
            <Clock class="h-3.5 w-3.5 shrink-0" />
            <span>{{ lastUpdateInfo.label }}</span>
          </span>
        </div>
      </div>

      <div :class="{ 'pointer-events-none': isSelectionMode }" class="bezel-card-tray flex-wrap">
        <label class="inline-flex items-center gap-2 cursor-pointer select-none">
          <Switch
            :model-value="Boolean(subscription.enabled)"
            @update:model-value="(val: boolean) => emit('change', val)"
          />
          <span class="text-xs font-medium text-fg-muted whitespace-nowrap shrink-0">
            {{ subscription.enabled ? t('common.enabled') : t('common.disabled') }}
          </span>
        </label>

        <div class="flex items-center gap-2">
          <button
            :aria-label="
              subscription.isUpdating
                ? t('subscriptions.updating')
                : isLocalSub
                  ? t('subscriptions.reparseContent')
                  : t('subscriptions.updateNodeInfo')
            "
            :disabled="Boolean(subscription.isUpdating)"
            :title="
              subscription.isUpdating
                ? t('subscriptions.updating')
                : isLocalSub
                  ? t('subscriptions.reparseContent')
                  : t('subscriptions.updateNodeInfo')
            "
            class="h-7 inline-flex items-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-card-inner px-2.5 text-xs font-medium text-fg-muted transition-colors hover:border-line-strong hover:bg-hover hover:text-fg disabled:opacity-50"
            @click.stop="emit('update')"
          >
            <RefreshCw :class="{ 'animate-spin text-fg': subscription.isUpdating }" class="w-3.5 h-3.5 shrink-0" />
            <span>
              {{
                subscription.isUpdating
                  ? t('subscriptions.updating')
                  : isLocalSub
                    ? t('subscriptions.reparseContent')
                    : t('subscriptions.updateNodeInfo')
              }}
            </span>
          </button>
        </div>
      </div>
    </div>
  </div>
</template>

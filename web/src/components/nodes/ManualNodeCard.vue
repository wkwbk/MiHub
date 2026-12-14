<script lang="ts" setup>
import { computed } from 'vue';
import { ArrowRight, Check, Copy, CornerDownRight, Info, Pencil, Server, Trash2, Zap } from '@lucide/vue';
import { isAgentManagedNode } from '@/core/types.js';
import { extractHostAndPort } from '@/lib/utils.js';
import { getItemTags } from '@/utils/tags.js';
import {
  getEffectiveCountryInfo,
  getIpFamily,
  getManualNodeProtocol,
  isDualStackDirectInspect,
  type NodeInspectInfo,
  normalizeIp,
} from '@/composables/manual-nodes/filters.js';
import { formatInspectCountryDisplay } from '@/composables/manual-nodes/country-display.js';
import type { PingResult } from '@/composables/useManualNodes.js';
import type { StoreResourceItem } from '@/queries/useAppDataQueries.js';
import { useI18n } from '@/i18n/index.js';
import { formatSpeedMBs } from '@/utils/ping.js';
import NodeClientBadges from '@/components/nodes/NodeClientBadges.vue';
import CountryFlag from '@/components/shared/CountryFlag.vue';
import { useHorizontalScrollFade } from '@/composables/useHorizontalScrollFade.js';
import { bindElementRef } from '@/utils/template-ref.js';
import { openContextMenu } from '@/composables/useContextMenu.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import { useToastStore } from '@/stores/useToastStore.js';

const props = withDefaults(
  defineProps<{
    node: StoreResourceItem;
    isSelectionMode?: boolean;
    isSelected?: boolean;
    pingResult?: PingResult;
    isPinging?: boolean;
    inspectInfo?: NodeInspectInfo | null;
  }>(),
  {
    isSelectionMode: false,
    isSelected: false,
    pingResult: undefined,
    isPinging: false,
    inspectInfo: null,
  },
);

const emit = defineEmits<{
  delete: [];
  edit: [];
  detail: [];
  'toggle-select': [];
  'filter-tag': [tag: string];
  'filter-protocol': [protocol: string];
  'filter-country': [countryCode: string];
  'filter-network': [networkType: string];
  ping: [];
  'open-agent': [];
}>();
const { t } = useI18n();
const { showToast } = useToastStore();
const isAgentManaged = computed(() => isAgentManagedNode(props.node));

function handleCardContextMenu(event: MouseEvent): void {
  if (props.isSelectionMode) return;
  const baseItems: Parameters<typeof openContextMenu>[1] = [
    {
      label: t('actions.ping'),
      icon: Zap,
      disabled: props.isPinging,
      action: () => emit('ping'),
    },
    {
      label: t('actions.viewDetail'),
      icon: Info,
      action: () => emit('detail'),
    },
    {
      label: t('actions.copyLink'),
      icon: Copy,
      disabled: !props.node?.url,
      action: async () => {
        if (!props.node?.url) return;
        const ok = await copyTextToClipboard(props.node.url);
        showToast(ok ? t('notices.copied') : t('notices.copyFailed'), ok ? 'success' : 'error');
      },
    },
  ];
  if (isAgentManaged.value) {
    baseItems.push(
      { type: 'separator' },
      {
        label: t('manualNodes.openAgentHub'),
        icon: Server,
        action: () => emit('open-agent'),
      },
    );
  } else {
    baseItems.push(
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
  }
  openContextMenu(event, baseItems);
}

const nodeTags = computed(() => getItemTags(props.node));
const visibleTags = computed(() => nodeTags.value.slice(0, 2));
const overflowCount = computed(() => Math.max(0, nodeTags.value.length - 2));

const protocol = computed(() => getManualNodeProtocol(props.node.url));
const hostAndPort = computed(() => extractHostAndPort(props.node.url));

function formatEndpointSummary(
  prefix: string,
  countryCode: string,
  countryLabel: string,
  ip: string,
  asn: string,
  org: string,
): string {
  const regionPart = [countryCode, countryLabel && countryLabel !== countryCode ? countryLabel : '']
    .filter(Boolean)
    .join(' ');
  const detailPart = [ip, asn, org].filter(Boolean).join(' · ');
  const body = detailPart ? `${regionPart ? `${regionPart} ` : ''}(${detailPart})` : regionPart;
  return body ? `${prefix}: ${body}` : '';
}

const entrySummary = computed(() => {
  const info = props.inspectInfo;
  if (!info) return '';
  const code = String(info.countryCode || '')
    .trim()
    .toUpperCase();
  const { name } = code
    ? formatInspectCountryDisplay({
        countryCode: code,
        country: info.country,
        flag: info.flag,
      })
    : { name: '' };
  const ip = typeof info.ip === 'string' ? info.ip.trim() : '';
  const asn = typeof info.asn === 'string' ? info.asn : '';
  const org = typeof info.org === 'string' ? info.org : '';
  return formatEndpointSummary(t('manualNodes.entryLabel'), code, name, ip, asn, org);
});

const exitSummary = computed(() => {
  const info = props.inspectInfo;
  if (!info) return '';
  const code = String(info.exitCountryCode || '')
    .trim()
    .toUpperCase();
  const { name } = code
    ? formatInspectCountryDisplay({ countryCode: code, country: info.exitCountry, flag: info.exitFlag })
    : { name: '' };
  const ip = typeof info.exitIp === 'string' ? info.exitIp.trim() : '';
  const asn = typeof info.exitAsn === 'string' ? info.exitAsn : '';
  const org = typeof info.exitOrg === 'string' ? info.exitOrg : '';
  return formatEndpointSummary(t('manualNodes.exitLabel'), code, name, ip, asn, org);
});

const countryBadge = computed(() => {
  const info = props.inspectInfo;
  const eff = getEffectiveCountryInfo(info);
  if (!eff) return null;

  const { name } = formatInspectCountryDisplay(eff);
  const asn = eff.isExit
    ? typeof info?.exitAsn === 'string'
      ? info.exitAsn
      : ''
    : typeof info?.asn === 'string'
      ? info.asn
      : '';
  const org = eff.isExit
    ? typeof info?.exitOrg === 'string'
      ? info.exitOrg
      : ''
    : typeof info?.org === 'string'
      ? info.org
      : '';
  const prefix = eff.isExit ? `${t('manualNodes.exitLabel')}: ` : '';
  return {
    code: eff.countryCode,
    label: name || eff.countryCode,
    title: `${prefix}${name || eff.countryCode}${asn ? ` · ${asn}` : ''}${org ? ` (${org})` : ''}`,
    className: 'border-line bg-transparent text-fg-muted',
  };
});

const networkBadge = computed(() => {
  const info = props.inspectInfo;
  if (!info) return null;
  const cdnProvider = typeof info.cdnProvider === 'string' ? info.cdnProvider : '';
  const asn = typeof info.asn === 'string' ? info.asn : '';
  const org = typeof info.org === 'string' ? info.org : '';
  const isRelay = Boolean(info.isRelay || info.networkType === 'relay');

  if (isRelay) {
    const text = t('manualNodes.badgeRelay');
    const title = [entrySummary.value, exitSummary.value].filter(Boolean).join(' → ') || text;
    return {
      filterType: 'relay',
      text,
      title,
      className: 'border-amber-500/40 bg-amber-500/10 text-amber-500',
    };
  }
  if (info.networkType === 'cdn') {
    const provider = cdnProvider && cdnProvider !== 'CDN' ? cdnProvider : '';
    const baseTitle = provider ? `CDN (${provider})${asn ? ` · ${asn}` : ''}` : 'CDN';
    return {
      filterType: 'cdn',
      text: provider === 'Cloudflare' ? 'CF CDN' : t('manualNodes.badgeCdn'),
      title: exitSummary.value ? `${baseTitle} → ${exitSummary.value}` : baseTitle,
      className: 'border-sky-500/40 bg-sky-500/10 text-status-info',
    };
  }
  if (info.networkType === 'direct') {
    const verifiedSuffix = info.relayReason === 'verified_direct' ? ` (${t('manualNodes.routeVerifiedDirect')})` : '';
    return {
      filterType: 'direct',
      text: t('manualNodes.badgeDirect'),
      title: `${t('manualNodes.badgeDirect')}${verifiedSuffix}${asn ? ` · ${asn}` : ''}${org ? ` (${org})` : ''}`,
      className: 'border-emerald-500/35 bg-emerald-500/10 text-emerald-500',
    };
  }
  return null;
});

const isDualStackDirect = computed(() => isDualStackDirectInspect(props.inspectInfo, hostAndPort.value.host || ''));

const unifiedIpTooltip = computed(() => {
  const info = props.inspectInfo;
  if (!info) return '';
  const entryIp = typeof info.ip === 'string' ? info.ip.trim() : '';
  const exitIp = typeof info.exitIp === 'string' ? info.exitIp.trim() : '';
  const hostIp = hostAndPort.value.host ? hostAndPort.value.host.trim() : '';
  const effectiveEntry = entryIp || (getIpFamily(hostIp) !== 0 ? hostIp : '');
  const hasDifferentExit = Boolean(exitIp && normalizeIp(exitIp) !== normalizeIp(effectiveEntry || hostIp));
  const isRelay = Boolean(info.isRelay || info.networkType === 'relay');
  const cdnProvider = typeof info.cdnProvider === 'string' ? info.cdnProvider : '';

  const entryCode = String(info.countryCode || '')
    .trim()
    .toUpperCase();
  const entryName = entryCode
    ? formatInspectCountryDisplay({ countryCode: entryCode, country: info.country, flag: info.flag }).name
    : '';
  const entryAsn = typeof info.asn === 'string' ? info.asn : '';
  const entryOrg = typeof info.org === 'string' ? info.org : '';

  if (isDualStackDirect.value) {
    const exitCode = String(info.exitCountryCode || entryCode)
      .trim()
      .toUpperCase();
    const exitName = exitCode
      ? formatInspectCountryDisplay({
          countryCode: exitCode,
          country: info.exitCountry || info.country,
          flag: info.exitFlag || info.flag,
        }).name
      : '';
    const exitAsn = typeof info.exitAsn === 'string' && info.exitAsn ? info.exitAsn : entryAsn;
    const exitOrg = typeof info.exitOrg === 'string' && info.exitOrg ? info.exitOrg : entryOrg;

    const entryFamily = getIpFamily(effectiveEntry);
    const v4Line =
      entryFamily === 4
        ? formatEndpointSummary('IPv4', entryCode, entryName, effectiveEntry, entryAsn, entryOrg)
        : formatEndpointSummary('IPv4', exitCode, exitName, exitIp, exitAsn, exitOrg);
    const v6Line =
      entryFamily === 6
        ? formatEndpointSummary('IPv6', entryCode, entryName, effectiveEntry, entryAsn, entryOrg)
        : formatEndpointSummary('IPv6', exitCode, exitName, exitIp, exitAsn, exitOrg);
    const header = `${t('manualNodes.badgeDirect')} (${t('manualNodes.routeVerifiedDirect')} · ${t('manualNodes.dualStackLabel')})`;
    return [header, v4Line, v6Line].filter(Boolean).join('\n');
  }

  if (hasDifferentExit) {
    return (
      [entrySummary.value, exitSummary.value].filter(Boolean).join('\n') || `${t('manualNodes.exitIp')}: ${exitIp}`
    );
  }

  let prefix = t('manualNodes.resolvedIp');
  if (isRelay) {
    prefix = t('manualNodes.entryLabel');
  } else if (info.networkType === 'cdn') {
    const provider = cdnProvider && cdnProvider !== 'CDN' ? cdnProvider : '';
    prefix = provider ? `CDN (${provider})` : t('manualNodes.badgeCdn');
  } else if (info.networkType === 'direct') {
    const verifiedSuffix = info.relayReason === 'verified_direct' ? ` (${t('manualNodes.routeVerifiedDirect')})` : '';
    prefix = `${t('manualNodes.badgeDirect')}${verifiedSuffix}`;
  }

  return formatEndpointSummary(prefix, entryCode, entryName, effectiveEntry, entryAsn, entryOrg);
});

const hostTitle = computed(() => {
  if (!hostAndPort.value.host) return '';
  const base = `${hostAndPort.value.host}:${hostAndPort.value.port || ''}`;
  return unifiedIpTooltip.value ? `${base}\n${unifiedIpTooltip.value}` : base;
});

type IpLineDescriptor =
  | { kind: 'dual-stack-domain'; primaryIp: string; badge: string; title: string }
  | { kind: 'dual-stack-literal'; badge: string; secondaryIp: string; title: string }
  | { kind: 'route'; entryIp: string; exitIp: string; title: string }
  | { kind: 'exit-only'; exitIp: string; title: string }
  | { kind: 'single'; ip: string; title: string };

const ipLine = computed<IpLineDescriptor | null>(() => {
  const info = props.inspectInfo;
  if (!info) return null;
  const entryIp = typeof info.ip === 'string' ? info.ip.trim() : '';
  const exitIp = typeof info.exitIp === 'string' ? info.exitIp.trim() : '';
  const hostIp = hostAndPort.value.host ? hostAndPort.value.host.trim() : '';
  const hasDifferentExit = Boolean(exitIp && normalizeIp(exitIp) !== normalizeIp(entryIp || hostIp));
  const title = unifiedIpTooltip.value;

  if (isDualStackDirect.value) {
    const exitFamily = getIpFamily(exitIp);
    if (info.isDomain && entryIp) {
      const primaryIp = getIpFamily(entryIp) === 4 ? entryIp : exitFamily === 4 ? exitIp : entryIp;
      return {
        kind: 'dual-stack-domain',
        primaryIp,
        badge: t('manualNodes.dualStackShort'),
        title,
      };
    }
    return {
      kind: 'dual-stack-literal',
      badge: exitFamily === 6 ? 'IPv6' : 'IPv4',
      secondaryIp: exitIp,
      title,
    };
  }

  if (hasDifferentExit) {
    if (info.isDomain && entryIp) {
      return { kind: 'route', entryIp, exitIp, title };
    }
    return { kind: 'exit-only', exitIp, title };
  }
  if (info.isDomain && entryIp) {
    return { kind: 'single', ip: entryIp, title };
  }
  return null;
});

function formatTestedAtRelative(testedAt?: string): string {
  if (!testedAt) return '';
  const ts = Date.parse(testedAt);
  if (!Number.isFinite(ts)) return '';
  const diffSec = Math.max(0, Math.floor((Date.now() - ts) / 1000));
  if (diffSec < 60) return t('manualNodes.testedJustNow');
  const diffMin = Math.floor(diffSec / 60);
  if (diffMin < 60) return t('manualNodes.testedMinutesAgo', { count: diffMin });
  const diffHour = Math.floor(diffMin / 60);
  if (diffHour < 24) return t('manualNodes.testedHoursAgo', { count: diffHour });
  const diffDay = Math.floor(diffHour / 24);
  return t('manualNodes.testedDaysAgo', { count: diffDay });
}

const pingTooltip = computed(() => {
  const r = props.pingResult;
  if (!r) return '';
  const timeLabel = formatTestedAtRelative(r.testedAt);
  if (r.mode === 'agent') {
    if (r.status === 'unsupported') {
      return [r.message || t('manualNodes.pingAgentUnsupported'), timeLabel].filter(Boolean).join(' · ');
    }
    const engineLabel =
      r.probeMode === 'tcp-fallback' ? '真连接 (TCP降级)' : r.coreEngine ? `真连接 (${r.coreEngine})` : '真连接测速';
    if (r.status === 'ok') {
      return [
        `${engineLabel}: ${r.latency}ms`,
        r.country ? `落地 ${r.country}` : '',
        r.exitIp || '',
        r.speedMbps ? formatSpeedMBs(r.speedMbps) : '',
        timeLabel,
      ]
        .filter(Boolean)
        .join(' · ');
    }
    return [`${engineLabel}: ${r.message || t('manualNodes.connectivityFailed')}`, timeLabel]
      .filter(Boolean)
      .join(' · ');
  }
  const baseMsg =
    r.message ||
    (r.status === 'ok'
      ? `${t('manualNodes.pingModeTcping')}: ${r.latency}ms`
      : `${t('manualNodes.pingModeTcping')}: ${t('manualNodes.connectivityFailed')}`);
  return [baseMsg, timeLabel].filter(Boolean).join(' · ');
});

const protocolStyle = computed(() => {
  const p = protocol.value;
  switch (p) {
    case 'anytls':
      return { text: 'AnyTLS', dot: 'bg-zinc-400' };
    case 'vless':
      return { text: 'VLESS', dot: 'bg-sky-500' };
    case 'hysteria2':
      return { text: 'HY2', dot: 'bg-purple-500' };
    case 'hysteria':
      return { text: 'Hysteria', dot: 'bg-fuchsia-500' };
    case 'tuic':
      return { text: 'TUIC', dot: 'bg-cyan-500' };
    case 'trojan':
      return { text: 'TROJAN', dot: 'bg-red-500' };
    case 'ssr':
      return { text: 'SSR', dot: 'bg-rose-500' };
    case 'ss':
      return { text: 'SS', dot: 'bg-amber-500' };
    case 'vmess':
      return { text: 'VMESS', dot: 'bg-emerald-500' };
    case 'wireguard':
      return { text: 'WG', dot: 'bg-teal-500' };
    case 'juicity':
      return { text: 'Juicity', dot: 'bg-indigo-500' };
    case 'mieru':
      return { text: 'Mieru', dot: 'bg-teal-500' };
    case 'ssh':
      return { text: 'SSH', dot: 'bg-zinc-500' };
    case 'socks5':
      return { text: 'SOCKS5', dot: 'bg-lime-500' };
    case 'http':
      return { text: 'HTTP', dot: 'bg-emerald-500' };
    case 'snell':
      return { text: 'SNELL', dot: 'bg-indigo-500' };
    case 'naive':
      return { text: 'NAIVE', dot: 'bg-pink-500' };
    default:
      return { text: 'LINK', dot: 'bg-zinc-500' };
  }
});

const {
  scrollRef: badgesScrollRef,
  scrollFadeClass: badgesScrollFadeClass,
  updateScrollFade: updateBadgesScrollFade,
} = useHorizontalScrollFade({
  deps: () => [
    protocol.value,
    countryBadge.value?.label,
    networkBadge.value?.text,
    visibleTags.value.join(','),
    overflowCount.value,
    Boolean(props.pingResult),
    props.isSelectionMode,
  ],
});
const setBadgesScrollRef = bindElementRef(badgesScrollRef);
</script>

<template>
  <div
    :class="[
      isSelectionMode && isSelected ? 'border-line-strong bg-active' : 'border-line bg-surface',
      {
        'opacity-50': !node.enabled && !isSelectionMode,
        'cursor-pointer': isSelectionMode,
      },
    ]"
    class="group relative flex h-full flex-col justify-between rounded-md border card-shadow p-3 hover:-translate-y-0.5 hover:z-10 transition-all duration-200 min-h-24"
    @click="isSelectionMode ? emit('toggle-select') : null"
    @contextmenu="handleCardContextMenu"
  >
    <div class="flex items-center justify-between gap-2">
      <div class="flex min-w-0 flex-1 items-center gap-1.5">
        <div v-if="isSelectionMode" class="shrink-0 mr-0.5">
          <div
            :class="isSelected ? 'bg-accent border-accent text-accent-fg' : 'border-line-strong bg-transparent'"
            class="w-4 h-4 rounded-sm border flex items-center justify-center transition-colors"
          >
            <Check v-if="isSelected" class="h-3 w-3" stroke-width="3" />
          </div>
        </div>

        <div
          :ref="setBadgesScrollRef"
          :class="badgesScrollFadeClass"
          class="flex min-w-0 flex-1 items-center gap-1.5 overflow-x-auto no-scrollbar"
          @scroll.passive="updateBadgesScrollFade"
        >
          <button
            class="inline-flex h-5 items-center gap-1.5 shrink-0 rounded-md border border-line bg-transparent px-2 text-xs font-mono leading-none text-fg-muted transition-colors hover:bg-hover hover:text-fg cursor-pointer"
            data-testid="manual-node-protocol-badge"
            type="button"
            @click.stop="emit('filter-protocol', protocol)"
          >
            <span :class="protocolStyle.dot" class="h-1.5 w-1.5 rounded-full shrink-0"></span>
            {{ protocolStyle.text }}
          </button>

          <button
            v-if="isAgentManaged"
            :title="t('manualNodes.agentManagedBadgeTip')"
            class="inline-flex h-5 shrink-0 items-center gap-1 rounded-md border border-sky-500/35 bg-sky-500/10 px-2 text-xs font-medium leading-none text-sky-400 transition-colors hover:bg-sky-500/20 cursor-pointer"
            data-testid="manual-node-agent-badge"
            type="button"
            @click.stop="emit('open-agent')"
          >
            <Server class="h-3 w-3 shrink-0" />
            <span>{{ t('manualNodes.agentManagedBadge') }}</span>
          </button>

          <button
            v-if="countryBadge"
            :class="countryBadge.className"
            :title="countryBadge.title"
            class="inline-flex h-5 shrink-0 items-center gap-1 rounded-md border px-2 text-xs font-medium leading-none transition-colors hover:bg-hover hover:text-fg cursor-pointer"
            data-testid="manual-node-country-badge"
            type="button"
            @click.stop="emit('filter-country', countryBadge.code)"
          >
            <CountryFlag :code="countryBadge.code" decorative size="xs" />
            <span>{{ countryBadge.label }}</span>
          </button>

          <button
            v-if="networkBadge"
            :class="networkBadge.className"
            :title="networkBadge.title"
            class="inline-flex h-5 shrink-0 items-center rounded-md border px-2 text-xs font-medium leading-none transition-colors hover:opacity-85 cursor-pointer"
            data-testid="manual-node-network-badge"
            type="button"
            @click.stop="emit('filter-network', networkBadge.filterType)"
          >
            {{ networkBadge.text }}
          </button>

          <div
            v-for="tag in visibleTags"
            :key="tag"
            :title="tag"
            class="inline-flex h-5 max-w-24 sm:max-w-27.5 shrink-0 items-center truncate rounded-md border border-line bg-transparent px-2 text-xs font-medium leading-none text-fg-muted transition-colors hover:bg-hover hover:text-fg cursor-pointer"
            data-testid="manual-node-tag-badge"
            @click.stop="emit('filter-tag', tag)"
          >
            <span class="truncate">{{ tag }}</span>
          </div>
          <span
            v-if="overflowCount > 0"
            :title="nodeTags.join(', ')"
            class="inline-flex h-5 shrink-0 items-center rounded-md border border-line bg-transparent px-2 text-xs font-mono leading-none text-fg-subtle"
          >
            +{{ overflowCount }}
          </span>
        </div>
      </div>

      <div
        v-if="pingResult"
        :title="pingTooltip"
        class="flex h-5 shrink-0 items-center gap-1.5 rounded-md border border-line bg-transparent px-2 text-xs font-mono leading-none text-fg-muted"
      >
        <span
          :class="{
            'bg-emerald-500': pingResult.status === 'ok' && pingResult.latency < 300,
            'bg-amber-500': pingResult.status === 'ok' && pingResult.latency >= 300,
            'bg-red-500': pingResult.status === 'error' || pingResult.status === 'timeout',
            'bg-zinc-400': pingResult.status === 'unsupported',
            'bg-sky-500 animate-pulse': pingResult.status === 'loading',
          }"
          class="h-1.5 w-1.5 rounded-full shrink-0"
        ></span>
        <span v-if="pingResult.status === 'loading'">{{ t('manualNodes.pinging') }}</span>
        <template v-else-if="pingResult.status === 'ok'">
          <span v-if="pingResult.country && !inspectInfo?.exitCountryCode" class="text-fg-subtle">{{
            pingResult.country
          }}</span>
          <span>{{ pingResult.latency }}ms</span>
          <span v-if="pingResult.speedMbps" class="text-sky-500">{{ formatSpeedMBs(pingResult.speedMbps, true) }}</span>
        </template>
        <span v-else-if="pingResult.status === 'unsupported'">{{
          pingResult.mode === 'agent' ? t('manualNodes.pingUnsupportedCoreShort') : 'UDP'
        }}</span>
        <span v-else>{{ t('manualNodes.unreachable') }}</span>
      </div>
    </div>

    <div class="my-1.5 min-w-0">
      <h4 :title="node.name || t('manualNodes.unnamed')" class="truncate text-sm font-medium text-fg transition-colors">
        {{ node.name || t('manualNodes.unnamed') }}
      </h4>
    </div>

    <NodeClientBadges :url="node.url" class="mb-2" compact />

    <div class="mt-auto flex items-center justify-between gap-2 border-t border-line pt-2">
      <div class="flex min-h-9 min-w-0 flex-1 flex-col justify-center">
        <span v-if="hostAndPort.host" :title="hostTitle" class="block truncate font-mono text-xs text-fg-subtle">
          {{ hostAndPort.host }}:{{ hostAndPort.port || 'N/A' }}
        </span>
        <span v-else class="text-xs font-mono text-fg-subtle">-</span>
        <span
          v-if="ipLine"
          :title="ipLine.title"
          class="mt-0.5 flex min-w-0 items-center gap-1 font-mono text-xs text-fg-subtle/80"
          data-testid="manual-node-resolved-ip"
        >
          <template v-if="ipLine.kind === 'dual-stack-domain'">
            <CornerDownRight aria-hidden="true" class="h-3 w-3 shrink-0 text-fg-subtle/60" />
            <span class="truncate">{{ ipLine.primaryIp }}</span>
            <span
              class="shrink-0 rounded border border-line px-1 text-[10px] leading-4 text-fg-subtle"
              data-testid="manual-node-dual-stack-badge"
            >
              {{ ipLine.badge }}
            </span>
          </template>
          <template v-else-if="ipLine.kind === 'dual-stack-literal'">
            <CornerDownRight aria-hidden="true" class="h-3 w-3 shrink-0 text-fg-subtle/60" />
            <span
              class="shrink-0 rounded border border-line px-1 text-[10px] leading-4 text-fg-subtle"
              data-testid="manual-node-dual-stack-badge"
            >
              {{ ipLine.badge }}
            </span>
            <span class="truncate">{{ ipLine.secondaryIp }}</span>
          </template>
          <template v-else-if="ipLine.kind === 'route'">
            <CornerDownRight aria-hidden="true" class="h-3 w-3 shrink-0 text-fg-subtle/60" />
            <span class="shrink-0">{{ ipLine.entryIp }}</span>
            <ArrowRight
              aria-hidden="true"
              class="h-3 w-3 shrink-0 text-fg-subtle/60"
              data-testid="manual-node-ip-arrow"
            />
            <span class="min-w-0 truncate">{{ ipLine.exitIp }}</span>
          </template>
          <template v-else-if="ipLine.kind === 'exit-only'">
            <ArrowRight
              aria-hidden="true"
              class="h-3 w-3 shrink-0 text-fg-subtle/60"
              data-testid="manual-node-ip-arrow"
            />
            <span class="min-w-0 truncate">{{ ipLine.exitIp }}</span>
          </template>
          <template v-else>
            <CornerDownRight aria-hidden="true" class="h-3 w-3 shrink-0 text-fg-subtle/60" />
            <span class="truncate">{{ ipLine.ip }}</span>
          </template>
        </span>
      </div>

      <div
        v-if="!isSelectionMode"
        class="flex shrink-0 items-center gap-0.5 transition-opacity duration-150 md:opacity-55 md:group-hover:opacity-100 md:focus-within:opacity-100"
      >
        <button
          :aria-label="t('actions.ping')"
          :class="{ 'animate-pulse text-fg': isPinging }"
          :disabled="isPinging"
          :title="t('actions.ping')"
          class="flex h-7 w-7 items-center justify-center rounded-md border border-transparent text-fg-muted transition-colors hover:border-line-strong hover:bg-hover hover:text-fg"
          @click.stop="emit('ping')"
        >
          <Zap class="h-3.5 w-3.5" />
        </button>
        <button
          :aria-label="t('actions.viewDetail')"
          :title="t('actions.viewDetail')"
          class="flex h-7 w-7 items-center justify-center rounded-md border border-transparent text-fg-muted transition-colors hover:border-line-strong hover:bg-hover hover:text-fg"
          @click.stop="emit('detail')"
        >
          <Info class="h-3.5 w-3.5" />
        </button>
        <template v-if="isAgentManaged">
          <button
            :aria-label="t('manualNodes.openAgentHub')"
            :title="t('manualNodes.agentManagedBadgeTip')"
            class="flex h-7 w-7 items-center justify-center rounded-md border border-transparent text-sky-400 transition-colors hover:border-sky-500/35 hover:bg-sky-500/10"
            data-testid="manual-node-open-agent-btn"
            @click.stop="emit('open-agent')"
          >
            <Server class="h-3.5 w-3.5" />
          </button>
        </template>
        <template v-else>
          <button
            :aria-label="t('actions.edit')"
            :title="t('actions.edit')"
            class="flex h-7 w-7 items-center justify-center rounded-md border border-transparent text-fg-muted transition-colors hover:border-line-strong hover:bg-hover hover:text-fg"
            @click.stop="emit('edit')"
          >
            <Pencil class="h-3.5 w-3.5" />
          </button>
          <button
            :aria-label="t('actions.delete')"
            :title="t('actions.delete')"
            class="flex h-7 w-7 items-center justify-center rounded-md border border-transparent text-fg-muted transition-colors hover:border-status-danger-border hover:bg-status-danger-bg hover:text-status-danger"
            @click.stop="emit('delete')"
          >
            <Trash2 class="h-3.5 w-3.5" />
          </button>
        </template>
      </div>
    </div>
  </div>
</template>

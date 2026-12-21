<script lang="ts" setup>
import { computed } from 'vue';
import { ArrowRight, Check, CornerDownRight } from '@lucide/vue';
import { extractHostAndPort } from '@/lib/utils.js';
import {
  getEffectiveCountryInfo,
  getIpFamily,
  getManualNodeProtocol,
  isDualStackDirectInspect,
  type NodeInspectInfo,
  normalizeIp,
} from '@/composables/manual-nodes/filters.js';
import { formatInspectCountryDisplay } from '@/composables/manual-nodes/country-display.js';
import { COUNTRY_CATALOG, REGION_ZH_TO_CODE } from '@/core/node/country-catalog.js';
import { countryCodeToFlagEmoji } from '@/utils/country-flag.js';
import type { ClientCompatibilityItem } from '@/core/types.js';
import type { PingResult } from '@/composables/useNodeProbe.js';
import { useI18n } from '@/i18n/index.js';
import { formatSpeedMBs } from '@/utils/ping.js';
import NodeClientBadges from '@/components/nodes/NodeClientBadges.vue';
import CountryFlag from '@/components/shared/CountryFlag.vue';
import { useHorizontalScrollFade } from '@/composables/useHorizontalScrollFade.js';
import { bindElementRef } from '@/utils/template-ref.js';

interface InteractiveBadgesConfig {
  protocol?: boolean;
  country?: boolean;
  region?: boolean;
  network?: boolean;
  tag?: boolean;
}

const props = withDefaults(
  defineProps<{
    name?: string;
    url: string;
    protocol?: string;
    host?: string;
    port?: string | number;
    rawFormat?: string;
    rawConfig?: Record<string, unknown>;
    clientCompat?: readonly ClientCompatibilityItem[];
    fallbackRegion?: string;
    tags?: string[];
    enabled?: boolean;
    flat?: boolean;
    isSelectionMode?: boolean;
    isSelected?: boolean;
    pingResult?: PingResult;
    inspectInfo?: NodeInspectInfo | null;
    interactiveBadges?: InteractiveBadgesConfig;
    testIdPrefix?: string;
  }>(),
  {
    name: '',
    protocol: '',
    host: '',
    port: '',
    rawFormat: '',
    rawConfig: undefined,
    clientCompat: () => [],
    fallbackRegion: '',
    tags: () => [],
    enabled: true,
    flat: false,
    isSelectionMode: false,
    isSelected: false,
    pingResult: undefined,
    inspectInfo: null,
    interactiveBadges: () => ({
      protocol: true,
      country: true,
      region: false,
      network: true,
      tag: true,
    }),
    testIdPrefix: 'manual-node',
  },
);

const emit = defineEmits<{
  'toggle-select': [];
  contextmenu: [event: MouseEvent];
  'filter-tag': [tag: string];
  'filter-protocol': [protocol: string];
  'filter-country': [countryCode: string];
  'filter-region': [region: string];
  'filter-network': [networkType: string];
}>();

const { t } = useI18n();

const visibleTags = computed(() => (props.tags || []).slice(0, 2));
const overflowCount = computed(() => Math.max(0, (props.tags || []).length - 2));

const protocol = computed(() => getManualNodeProtocol(props.url, props.protocol));

const hostAndPort = computed(() => {
  const parsed = props.url ? extractHostAndPort(props.url) : { host: '', port: '' };
  return {
    host: String(props.host || parsed.host || '').trim(),
    port: props.port ? String(props.port).trim() : String(parsed.port || '').trim(),
  };
});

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

function resolveFallbackCountryCode(region: string): string {
  const trimmed = region.trim();
  if (!trimmed) return '';
  let candidate = REGION_ZH_TO_CODE[trimmed] || '';
  if (!candidate) {
    const lower = trimmed.toLowerCase();
    for (const entry of COUNTRY_CATALOG) {
      if (
        entry.zh.toLowerCase() === lower ||
        (entry.displayZh && entry.displayZh.toLowerCase() === lower) ||
        entry.code.toLowerCase() === lower ||
        entry.altCodes?.some((c) => c.toLowerCase() === lower) ||
        entry.searchAliases?.some((a) => a.toLowerCase() === lower) ||
        entry.searchCodes?.some((c) => c.toLowerCase() === lower)
      ) {
        candidate = entry.templateCode || entry.code;
        break;
      }
    }
  }
  if (!candidate || !countryCodeToFlagEmoji(candidate)) return '';
  return candidate;
}

const fallbackRegionBadge = computed(() => {
  const trimmed = String(props.fallbackRegion || '').trim();
  if (!trimmed) return null;
  const code = resolveFallbackCountryCode(trimmed);
  return {
    label: trimmed,
    code,
    title: t('nodePreview.regionFromNameTooltip', { region: trimmed }),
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
        r.speedMbps
          ? formatSpeedMBs(r.speedMbps)
          : r.speedError
            ? t('manualNodes.speedTestFailedReason', { reason: r.speedError })
            : '',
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
    case 'masque':
      return { text: 'MASQUE', dot: 'bg-violet-500' };
    case 'openvpn':
      return { text: 'OPENVPN', dot: 'bg-amber-500' };
    case 'tailscale':
      return { text: 'TAILSCALE', dot: 'bg-zinc-500' };
    case 'juicity':
      return { text: 'Juicity', dot: 'bg-indigo-500' };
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
    props.fallbackRegion,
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
    :class="{ 'cursor-pointer': isSelectionMode }"
    class="group relative h-full hover:z-10"
    @click="isSelectionMode ? emit('toggle-select') : null"
    @contextmenu="emit('contextmenu', $event)"
  >
    <div
      :class="[
        flat
          ? [
              isSelectionMode && isSelected ? 'border-line-strong bg-active' : 'border-line bg-surface',
              'rounded-md border p-3 shadow-none hover:border-line-strong group-hover:-translate-y-0.5 transition-all duration-200',
            ]
          : ['bezel-card bezel-card-interactive', isSelectionMode && isSelected ? 'bezel-card-selected' : ''],
        {
          'opacity-50': !enabled && !isSelectionMode,
        },
      ]"
      class="relative flex h-full flex-col justify-between min-h-24"
    >
      <div :class="flat ? 'flex flex-1 flex-col justify-between' : 'bezel-card-inner flex flex-1 flex-col p-2.5'">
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
                v-if="interactiveBadges.protocol"
                :data-testid="`${testIdPrefix}-protocol-badge`"
                class="inline-flex h-5 items-center gap-1.5 shrink-0 rounded-md border border-line bg-transparent px-2 text-xs font-mono leading-none text-fg-muted transition-colors hover:bg-hover hover:text-fg cursor-pointer"
                type="button"
                @click.stop="emit('filter-protocol', protocol)"
              >
                <span :class="protocolStyle.dot" class="h-1.5 w-1.5 rounded-full shrink-0"></span>
                {{ protocolStyle.text }}
              </button>
              <span
                v-else
                :data-testid="`${testIdPrefix}-protocol-badge`"
                class="inline-flex h-5 items-center gap-1.5 shrink-0 rounded-md border border-line bg-transparent px-2 text-xs font-mono leading-none text-fg-muted"
              >
                <span :class="protocolStyle.dot" class="h-1.5 w-1.5 rounded-full shrink-0"></span>
                {{ protocolStyle.text }}
              </span>

              <button
                v-if="countryBadge && interactiveBadges.country"
                :class="countryBadge.className"
                :data-testid="`${testIdPrefix}-country-badge`"
                :title="countryBadge.title"
                class="inline-flex h-5 shrink-0 items-center gap-1 rounded-md border px-2 text-xs font-medium leading-none transition-colors hover:bg-hover hover:text-fg cursor-pointer"
                type="button"
                @click.stop="emit('filter-country', countryBadge.code)"
              >
                <CountryFlag :code="countryBadge.code" decorative size="xs" />
                <span>{{ countryBadge.label }}</span>
              </button>
              <span
                v-else-if="countryBadge"
                :class="countryBadge.className"
                :data-testid="`${testIdPrefix}-country-badge`"
                :title="countryBadge.title"
                class="inline-flex h-5 shrink-0 items-center gap-1 rounded-md border px-2 text-xs font-medium leading-none"
              >
                <CountryFlag :code="countryBadge.code" decorative size="xs" />
                <span>{{ countryBadge.label }}</span>
              </span>
              <button
                v-else-if="fallbackRegionBadge && interactiveBadges.region"
                :data-testid="`${testIdPrefix}-region-badge`"
                :title="fallbackRegionBadge.title"
                class="inline-flex h-5 max-w-28 shrink-0 items-center gap-1 rounded-md border border-dashed border-line bg-transparent px-2 text-xs font-medium leading-none text-fg-muted transition-colors hover:bg-hover hover:text-fg cursor-pointer"
                type="button"
                @click.stop="emit('filter-region', fallbackRegionBadge.label)"
              >
                <CountryFlag v-if="fallbackRegionBadge.code" :code="fallbackRegionBadge.code" decorative size="xs" />
                <span class="truncate">{{ fallbackRegionBadge.label }}</span>
              </button>
              <span
                v-else-if="fallbackRegionBadge"
                :data-testid="`${testIdPrefix}-region-badge`"
                :title="fallbackRegionBadge.title"
                class="inline-flex h-5 max-w-28 shrink-0 items-center gap-1 rounded-md border border-dashed border-line bg-transparent px-2 text-xs font-medium leading-none text-fg-muted"
              >
                <CountryFlag v-if="fallbackRegionBadge.code" :code="fallbackRegionBadge.code" decorative size="xs" />
                <span class="truncate">{{ fallbackRegionBadge.label }}</span>
              </span>

              <button
                v-if="networkBadge && interactiveBadges.network"
                :class="networkBadge.className"
                :data-testid="`${testIdPrefix}-network-badge`"
                :title="networkBadge.title"
                class="inline-flex h-5 shrink-0 items-center rounded-md border px-2 text-xs font-medium leading-none transition-colors hover:opacity-85 cursor-pointer"
                type="button"
                @click.stop="emit('filter-network', networkBadge.filterType)"
              >
                {{ networkBadge.text }}
              </button>
              <span
                v-else-if="networkBadge"
                :class="networkBadge.className"
                :data-testid="`${testIdPrefix}-network-badge`"
                :title="networkBadge.title"
                class="inline-flex h-5 shrink-0 items-center rounded-md border px-2 text-xs font-medium leading-none"
              >
                {{ networkBadge.text }}
              </span>

              <template v-for="tag in visibleTags" :key="tag">
                <div
                  v-if="interactiveBadges.tag"
                  :data-testid="`${testIdPrefix}-tag-badge`"
                  :title="tag"
                  class="inline-flex h-5 max-w-24 sm:max-w-27.5 shrink-0 items-center truncate rounded-md border border-line bg-transparent px-2 text-xs font-medium leading-none text-fg-muted transition-colors hover:bg-hover hover:text-fg cursor-pointer"
                  @click.stop="emit('filter-tag', tag)"
                >
                  <span class="truncate">{{ tag }}</span>
                </div>
                <div
                  v-else
                  :data-testid="`${testIdPrefix}-tag-badge`"
                  :title="tag"
                  class="inline-flex h-5 max-w-24 sm:max-w-27.5 shrink-0 items-center truncate rounded-md border border-line bg-transparent px-2 text-xs font-medium leading-none text-fg-muted"
                >
                  <span class="truncate">{{ tag }}</span>
                </div>
              </template>

              <span
                v-if="overflowCount > 0"
                :title="(tags || []).join(', ')"
                class="inline-flex h-5 shrink-0 items-center rounded-md border border-line bg-transparent px-2 text-xs font-mono leading-none text-fg-subtle"
              >
                +{{ overflowCount }}
              </span>
            </div>
          </div>

          <div
            v-if="pingResult"
            :data-testid="`${testIdPrefix}-ping-pill`"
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
              <span v-if="pingResult.speedMbps" class="text-sky-500">{{
                formatSpeedMBs(pingResult.speedMbps, true)
              }}</span>
            </template>
            <span v-else-if="pingResult.status === 'unsupported'">{{
              pingResult.mode === 'agent' ? t('manualNodes.pingUnsupportedCoreShort') : 'UDP'
            }}</span>
            <span v-else>{{ t('manualNodes.unreachable') }}</span>
          </div>
        </div>

        <div class="my-1.5 min-w-0">
          <h4 :title="name || t('manualNodes.unnamed')" class="truncate text-sm font-medium text-fg transition-colors">
            {{ name || t('manualNodes.unnamed') }}
          </h4>
        </div>

        <NodeClientBadges :clients="clientCompat" class="mb-0.5" compact />
      </div>

      <div
        :class="
          flat
            ? 'mt-auto flex items-center justify-between gap-2 border-t border-line pt-2'
            : 'bezel-card-tray pt-1.5 pb-1 px-2'
        "
      >
        <div class="flex min-h-8 min-w-0 flex-1 flex-col justify-center">
          <span v-if="hostAndPort.host" :title="hostTitle" class="block truncate font-mono text-xs text-fg-subtle">
            {{ hostAndPort.host }}:{{ hostAndPort.port || 'N/A' }}
          </span>
          <span v-else class="text-xs font-mono text-fg-subtle">-</span>
          <span
            v-if="ipLine"
            :data-testid="`${testIdPrefix}-resolved-ip`"
            :title="ipLine.title"
            class="mt-0.5 flex min-w-0 items-center gap-1 font-mono text-xs text-fg-subtle/80"
          >
            <template v-if="ipLine.kind === 'dual-stack-domain'">
              <CornerDownRight aria-hidden="true" class="h-3 w-3 shrink-0 text-fg-subtle/60" />
              <span class="truncate">{{ ipLine.primaryIp }}</span>
              <span
                :data-testid="`${testIdPrefix}-dual-stack-badge`"
                class="shrink-0 rounded border border-line px-1 text-[10px] leading-4 text-fg-subtle"
              >
                {{ ipLine.badge }}
              </span>
            </template>
            <template v-else-if="ipLine.kind === 'dual-stack-literal'">
              <CornerDownRight aria-hidden="true" class="h-3 w-3 shrink-0 text-fg-subtle/60" />
              <span
                :data-testid="`${testIdPrefix}-dual-stack-badge`"
                class="shrink-0 rounded border border-line px-1 text-[10px] leading-4 text-fg-subtle"
              >
                {{ ipLine.badge }}
              </span>
              <span class="truncate">{{ ipLine.secondaryIp }}</span>
            </template>
            <template v-else-if="ipLine.kind === 'route'">
              <CornerDownRight aria-hidden="true" class="h-3 w-3 shrink-0 text-fg-subtle/60" />
              <span class="shrink-0">{{ ipLine.entryIp }}</span>
              <ArrowRight
                :data-testid="`${testIdPrefix}-ip-arrow`"
                aria-hidden="true"
                class="h-3 w-3 shrink-0 text-fg-subtle/60"
              />
              <span class="min-w-0 truncate">{{ ipLine.exitIp }}</span>
            </template>
            <template v-else-if="ipLine.kind === 'exit-only'">
              <ArrowRight
                :data-testid="`${testIdPrefix}-ip-arrow`"
                aria-hidden="true"
                class="h-3 w-3 shrink-0 text-fg-subtle/60"
              />
              <span class="min-w-0 truncate">{{ ipLine.exitIp }}</span>
            </template>
            <template v-else>
              <CornerDownRight aria-hidden="true" class="h-3 w-3 shrink-0 text-fg-subtle/60" />
              <span class="truncate">{{ ipLine.ip }}</span>
            </template>
          </span>
        </div>

        <div v-if="!isSelectionMode" class="flex shrink-0 items-center gap-1.5">
          <slot name="actions" />
        </div>
      </div>
    </div>
  </div>
</template>

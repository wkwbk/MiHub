import type { StoreProfileConfig, StoreResourceItem } from '@/queries/useAppDataQueries.js';
import type { GlobalMemberItem } from '@/lib/api/members.js';
import { normalizeSubPath } from '@/core/domain/reserved-paths.js';
import { computeUtf8ByteSize, truncateExportPreview } from '@/composables/common/export-utils.js';
import { getItemTags } from '@/utils/tags.js';

export type ResourceExportKind = 'subscription' | 'profile' | 'member';
export type ResourceExportFormat = 'urls' | 'named' | 'csv' | 'json';

export interface ResourceExportResult {
  format: ResourceExportFormat;
  content: string;
  previewContent: string;
  isTruncated: boolean;
  exportedCount: number;
  skippedCount: number;
  byteSize: number;
  mimeType: string;
  extension: string;
}

const PREVIEW_MAX_CHARS = 12000;

function finalizeResourceExportResult(params: {
  format: ResourceExportFormat;
  content: string;
  exportedCount: number;
  skippedCount: number;
  mimeType: string;
  extension: string;
}): ResourceExportResult {
  const { previewContent, isTruncated } = truncateExportPreview(params.content, {
    maxChars: PREVIEW_MAX_CHARS,
    ellipsis: '\n...',
  });
  return {
    format: params.format,
    content: params.content,
    previewContent,
    isTruncated,
    exportedCount: params.exportedCount,
    skippedCount: params.skippedCount,
    byteSize: computeUtf8ByteSize(params.content),
    mimeType: params.mimeType,
    extension: params.extension,
  };
}

function escapeCsvField(value: unknown): string {
  const str = String(value ?? '');
  if (/[",\r\n]/.test(str)) {
    return `"${str.replace(/"/g, '""')}"`;
  }
  return str;
}

export function buildMemberSubscriptionUrl(
  item: GlobalMemberItem,
  options: {
    origin?: string;
    profileToken?: string;
  } = {},
): string {
  const token = String(item.subscription?.token || '').trim();
  if (!token) return '';
  const origin = (options.origin || (typeof window !== 'undefined' ? window.location.origin : '')).replace(/\/+$/, '');
  const subPath = normalizeSubPath(options.profileToken || '', 'sub');
  const base = origin ? `${origin}/${subPath}/${token}` : `/${subPath}/${token}`;
  const passcode = String(item.subscription?.passcode || '').trim();
  return passcode ? `${base}?key=${encodeURIComponent(passcode)}` : base;
}

export function buildSubscriptionsExportPayload(
  subscriptions: StoreResourceItem[],
  options: { format: ResourceExportFormat },
): ResourceExportResult {
  const { format } = options;
  let content = '';
  let exportedCount = 0;
  let skippedCount = 0;
  let mimeType = 'text/plain;charset=utf-8';
  let extension = 'txt';

  if (format === 'urls') {
    const lines: string[] = [];
    for (const sub of subscriptions) {
      const url = String(sub.url || '').trim();
      if (!url) {
        skippedCount += 1;
        continue;
      }
      lines.push(url);
      exportedCount += 1;
    }
    content = lines.join('\n');
  } else if (format === 'named') {
    const blocks: string[] = [];
    for (const sub of subscriptions) {
      const url = String(sub.url || '').trim();
      if (!url) {
        skippedCount += 1;
        continue;
      }
      const name = String(sub.name || '').trim();
      blocks.push(name ? `# ${name}\n${url}` : url);
      exportedCount += 1;
    }
    content = blocks.join('\n\n');
  } else if (format === 'csv') {
    mimeType = 'text/csv;charset=utf-8';
    extension = 'csv';
    const rows = ['name,url,enabled,tags,nodeCount,notes'];
    for (const sub of subscriptions) {
      const url = String(sub.url || '').trim();
      if (!url) {
        skippedCount += 1;
        continue;
      }
      rows.push(
        [
          escapeCsvField(sub.name || ''),
          escapeCsvField(url),
          escapeCsvField(sub.enabled !== false),
          escapeCsvField(getItemTags(sub).join(';')),
          escapeCsvField(Number(sub.nodeCount) || 0),
          escapeCsvField(sub.notes || ''),
        ].join(','),
      );
      exportedCount += 1;
    }
    content = rows.join('\n');
  } else {
    mimeType = 'application/json;charset=utf-8';
    extension = 'json';
    const cleanItems = subscriptions
      .filter((sub) => {
        const hasUrl = Boolean(String(sub.url || '').trim());
        if (!hasUrl) skippedCount += 1;
        return hasUrl;
      })
      .map((sub) => ({
        name: String(sub.name || '').trim(),
        url: String(sub.url || '').trim(),
        enabled: sub.enabled !== false,
        tags: getItemTags(sub),
        ...(sub.exclude ? { exclude: sub.exclude } : {}),
        ...(sub.customUserAgent ? { customUserAgent: sub.customUserAgent } : {}),
        ...(sub.customHeaders && Object.keys(sub.customHeaders).length > 0 ? { customHeaders: sub.customHeaders } : {}),
        ...(sub.notes ? { notes: sub.notes } : {}),
      }));
    exportedCount = cleanItems.length;
    content = JSON.stringify(cleanItems, null, 2);
  }

  return finalizeResourceExportResult({
    format,
    content,
    exportedCount,
    skippedCount,
    mimeType,
    extension,
  });
}

export function buildProfilesExportPayload(
  profiles: StoreProfileConfig[],
  options: {
    format: ResourceExportFormat;
  },
): ResourceExportResult {
  const effectiveFormat: ResourceExportFormat = options.format === 'csv' ? 'csv' : 'json';
  let content = '';
  let exportedCount = 0;
  let mimeType = 'application/json;charset=utf-8';
  let extension = 'json';

  if (effectiveFormat === 'csv') {
    mimeType = 'text/csv;charset=utf-8';
    extension = 'csv';
    const rows = [
      'id,name,enabled,target,transformMode,tags,subscriptionsCount,manualNodesCount,selfHostedEnabled,description',
    ];
    for (const profile of profiles) {
      rows.push(
        [
          escapeCsvField(profile.id || ''),
          escapeCsvField(profile.name || ''),
          escapeCsvField(profile.enabled !== false),
          escapeCsvField(profile.target || ''),
          escapeCsvField(profile.transformMode || ''),
          escapeCsvField(getItemTags(profile).join(';')),
          escapeCsvField(Array.isArray(profile.subscriptions) ? profile.subscriptions.length : 0),
          escapeCsvField(Array.isArray(profile.manualNodes) ? profile.manualNodes.length : 0),
          escapeCsvField(Boolean(profile.selfHostedSource?.enabled)),
          escapeCsvField(profile.description || ''),
        ].join(','),
      );
      exportedCount += 1;
    }
    content = rows.join('\n');
  } else {
    const cleanItems = profiles.map((profile) => ({
      id: String(profile.id || '').trim(),
      name: String(profile.name || '').trim(),
      enabled: profile.enabled !== false,
      ...(profile.target ? { target: profile.target } : {}),
      ...(profile.transformMode ? { transformMode: profile.transformMode } : {}),
      ...(profile.smartPreset ? { smartPreset: profile.smartPreset } : {}),
      tags: getItemTags(profile),
      ...(profile.description ? { description: profile.description } : {}),
      subscriptions: Array.isArray(profile.subscriptions) ? profile.subscriptions : [],
      manualNodes: Array.isArray(profile.manualNodes) ? profile.manualNodes : [],
      ...(profile.selfHostedSource ? { selfHostedSource: profile.selfHostedSource } : {}),
      ...(Array.isArray(profile.operators) && profile.operators.length > 0 ? { operators: profile.operators } : {}),
      ...(profile.prefixSettings ? { prefixSettings: profile.prefixSettings } : {}),
    }));
    exportedCount = cleanItems.length;
    content = JSON.stringify(cleanItems, null, 2);
  }

  return finalizeResourceExportResult({
    format: effectiveFormat,
    content,
    exportedCount,
    skippedCount: 0,
    mimeType,
    extension,
  });
}

export function buildMembersExportPayload(
  members: GlobalMemberItem[],
  options: {
    format: ResourceExportFormat;
    origin?: string;
    profileToken?: string;
    preferShortLink?: boolean;
  },
): ResourceExportResult {
  const { format, origin, profileToken, preferShortLink = false } = options;
  let content = '';
  let exportedCount = 0;
  let skippedCount = 0;
  let mimeType = 'text/plain;charset=utf-8';
  let extension = 'txt';

  const resolveLink = (item: GlobalMemberItem): string => {
    const shortLink = String(item.subscription?.shortLink || '').trim();
    if (preferShortLink && shortLink) return shortLink;
    return buildMemberSubscriptionUrl(item, { origin, profileToken });
  };

  if (format === 'urls') {
    const lines: string[] = [];
    for (const item of members) {
      const link = resolveLink(item);
      if (!link) {
        skippedCount += 1;
        continue;
      }
      lines.push(link);
      exportedCount += 1;
    }
    content = lines.join('\n');
  } else if (format === 'named') {
    const blocks: string[] = [];
    for (const item of members) {
      const link = resolveLink(item);
      if (!link) {
        skippedCount += 1;
        continue;
      }
      const label = String(item.subscription?.displayName || item.member.email || '').trim();
      blocks.push(label ? `# ${label}\n${link}` : link);
      exportedCount += 1;
    }
    content = blocks.join('\n\n');
  } else if (format === 'csv') {
    mimeType = 'text/csv;charset=utf-8';
    extension = 'csv';
    const rows = ['email,displayName,kind,planName,url,shortLink,enabled,tags'];
    for (const item of members) {
      const subUrl = buildMemberSubscriptionUrl(item, { origin, profileToken });
      const tags = Array.isArray(item.subscription?.tags) ? item.subscription.tags : [];
      rows.push(
        [
          escapeCsvField(item.member.email || ''),
          escapeCsvField(item.subscription?.displayName || ''),
          escapeCsvField(item.member.kind || 'standard'),
          escapeCsvField(item.plan?.planName || ''),
          escapeCsvField(subUrl),
          escapeCsvField(item.subscription?.shortLink || ''),
          escapeCsvField(item.member.enable !== false),
          escapeCsvField(tags.join(';')),
        ].join(','),
      );
      exportedCount += 1;
    }
    content = rows.join('\n');
  } else {
    mimeType = 'application/json;charset=utf-8';
    extension = 'json';
    const cleanItems = members.map((item) => {
      const subUrl = buildMemberSubscriptionUrl(item, { origin, profileToken });
      const shortLink = String(item.subscription?.shortLink || '').trim();
      const tags = Array.isArray(item.subscription?.tags) ? item.subscription.tags : [];
      return {
        email: String(item.member.email || '').trim(),
        ...(item.subscription?.displayName ? { displayName: item.subscription.displayName } : {}),
        kind: item.member.kind || 'standard',
        enabled: item.member.enable !== false,
        ...(item.plan?.planId ? { planId: item.plan.planId } : {}),
        ...(item.plan?.planName ? { planName: item.plan.planName } : {}),
        ...(subUrl ? { url: subUrl } : {}),
        ...(shortLink ? { shortLink } : {}),
        tags,
      };
    });
    exportedCount = cleanItems.length;
    content = JSON.stringify(cleanItems, null, 2);
  }

  return finalizeResourceExportResult({
    format,
    content,
    exportedCount,
    skippedCount,
    mimeType,
    extension,
  });
}

export function buildResourceExportFilename(
  kind: ResourceExportKind,
  format: ResourceExportFormat,
  date: Date = new Date(),
): string {
  const pad = (n: number) => String(n).padStart(2, '0');
  const stamp = `${date.getFullYear()}${pad(date.getMonth() + 1)}${pad(date.getDate())}-${pad(date.getHours())}${pad(date.getMinutes())}`;
  const prefix =
    kind === 'subscription' ? 'mihub-subscriptions' : kind === 'member' ? 'mihub-members' : 'mihub-profiles';
  const ext = format === 'csv' ? 'csv' : format === 'json' ? 'json' : 'txt';
  return `${prefix}-${format}-${stamp}.${ext}`;
}

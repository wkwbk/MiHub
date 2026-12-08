import { getProfileLinkId } from '@/core/domain/profile-link.js';
import type { StoreProfileConfig, StoreResourceItem } from '@/queries/useAppDataQueries.js';
import { computeUtf8ByteSize, truncateExportPreview } from '@/composables/common/export-utils.js';
import { getItemTags } from '@/utils/tags.js';

export type ResourceExportKind = 'subscription' | 'profile';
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

function buildProfileShareUrl(
  profile: StoreProfileConfig,
  options: {
    origin?: string;
    profileToken?: string;
  } = {},
): string {
  const origin = (options.origin || (typeof window !== 'undefined' ? window.location.origin : '')).replace(/\/+$/, '');
  const token =
    String(options.profileToken || '')
      .trim()
      .replace(/^\/+|\/+$/g, '') || 'sub';
  const idToUse = getProfileLinkId(profile);
  if (!origin) return `/${token}/${idToUse}`;
  return `${origin}/${token}/${idToUse}`;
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

  const resolveLink = (profile: StoreProfileConfig): string => {
    const shortLink = typeof profile.shortLink === 'string' ? profile.shortLink.trim() : '';
    if (preferShortLink && shortLink) return shortLink;
    return buildProfileShareUrl(profile, { origin, profileToken });
  };

  if (format === 'urls') {
    const lines: string[] = [];
    for (const profile of profiles) {
      const link = resolveLink(profile);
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
    for (const profile of profiles) {
      const link = resolveLink(profile);
      if (!link) {
        skippedCount += 1;
        continue;
      }
      const name = String(profile.name || '').trim();
      blocks.push(name ? `# ${name}\n${link}` : link);
      exportedCount += 1;
    }
    content = blocks.join('\n\n');
  } else if (format === 'csv') {
    mimeType = 'text/csv;charset=utf-8';
    extension = 'csv';
    const rows = ['name,url,shortLink,enabled,isPublic,tags,subscriptionsCount,manualNodesCount,description'];
    for (const profile of profiles) {
      const shareUrl = buildProfileShareUrl(profile, { origin, profileToken });
      rows.push(
        [
          escapeCsvField(profile.name || ''),
          escapeCsvField(shareUrl),
          escapeCsvField(profile.shortLink || ''),
          escapeCsvField(profile.enabled !== false),
          escapeCsvField(Boolean(profile.isPublic)),
          escapeCsvField(getItemTags(profile).join(';')),
          escapeCsvField(Array.isArray(profile.subscriptions) ? profile.subscriptions.length : 0),
          escapeCsvField(Array.isArray(profile.manualNodes) ? profile.manualNodes.length : 0),
          escapeCsvField(profile.description || ''),
        ].join(','),
      );
      exportedCount += 1;
    }
    content = rows.join('\n');
  } else {
    mimeType = 'application/json;charset=utf-8';
    extension = 'json';
    const cleanItems = profiles.map((profile) => ({
      name: String(profile.name || '').trim(),
      ...(profile.linkId ? { linkId: profile.linkId } : {}),
      url: buildProfileShareUrl(profile, { origin, profileToken }),
      ...(profile.shortLink ? { shortLink: profile.shortLink } : {}),
      enabled: profile.enabled !== false,
      isPublic: Boolean(profile.isPublic),
      tags: getItemTags(profile),
      ...(profile.description ? { description: profile.description } : {}),
      subscriptions: Array.isArray(profile.subscriptions) ? profile.subscriptions : [],
      manualNodes: Array.isArray(profile.manualNodes) ? profile.manualNodes : [],
      ...(profile.expiresAt ? { expiresAt: profile.expiresAt } : {}),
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

export function buildResourceExportFilename(
  kind: ResourceExportKind,
  format: ResourceExportFormat,
  date: Date = new Date(),
): string {
  const pad = (n: number) => String(n).padStart(2, '0');
  const stamp = `${date.getFullYear()}${pad(date.getMonth() + 1)}${pad(date.getDate())}-${pad(date.getHours())}${pad(date.getMinutes())}`;
  const prefix = kind === 'subscription' ? 'mihub-subscriptions' : 'mihub-profiles';
  const ext = format === 'csv' ? 'csv' : format === 'json' ? 'json' : 'txt';
  return `${prefix}-${format}-${stamp}.${ext}`;
}

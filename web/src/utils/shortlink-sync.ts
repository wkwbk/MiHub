import { t } from '@/i18n/index.js';

export interface ShortLinkSyncSummary {
  enabled?: boolean;
  matched?: number;
  updated?: number;
  deleted?: number;
  failed?: number;
  errors?: string[];
}

type ToastType = 'info' | 'success' | 'warning' | 'error';
type ShowToastFn = (message: string, type?: ToastType) => void;

export function notifyShortLinkSync(
  response: unknown,
  showToast: ShowToastFn,
  silent = false,
): void {
  if (silent || !response || typeof response !== 'object') return;
  const sync = (response as { shortLinkSync?: ShortLinkSyncSummary }).shortLinkSync;
  if (!sync || !sync.enabled) return;

  const deleted = Number(sync.deleted) || 0;
  const updated = Number(sync.updated) || 0;
  const failed = Number(sync.failed) || 0;

  if (failed > 0 && deleted > 0) {
    showToast(t('settings.shortLinkSyncDeletePartial', { deleted, failed }), 'warning');
  } else if (failed > 0 && updated > 0) {
    showToast(t('settings.shortLinkSyncUpdatePartial', { updated, failed }), 'warning');
  } else if (failed > 0) {
    showToast(t('settings.shortLinkSyncFailed', { failed }), 'warning');
  } else if (deleted > 0) {
    showToast(t('settings.shortLinkSyncDeleted', { count: deleted }), 'info');
  } else if (updated > 0) {
    showToast(t('settings.shortLinkSyncUpdated', { count: updated }), 'info');
  }
}

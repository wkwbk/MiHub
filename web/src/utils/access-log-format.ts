const REJECT_REASON_KEY_MAP: Record<string, string> = {
  crawler_blocked: 'logsCenter.access.rejectReasons.crawlerBlocked',
  browser_blocked: 'logsCenter.access.rejectReasons.browserBlocked',
  portal_browser_blocked: 'logsCenter.access.rejectReasons.portalBrowserBlocked',
  client_whitelist_blocked: 'logsCenter.access.rejectReasons.clientWhitelistBlocked',
  cn_cloud_ip_blocked: 'logsCenter.access.rejectReasons.cnCloudIpBlocked',
  profile_disabled: 'logsCenter.access.rejectReasons.profileDisabled',
  profile_not_found: 'logsCenter.access.rejectReasons.profileNotFound',
  profile_lookup_error: 'logsCenter.access.rejectReasons.profileLookupError',
  share_parent_not_found: 'logsCenter.access.rejectReasons.shareParentNotFound',
  share_parent_disabled: 'logsCenter.access.rejectReasons.shareParentDisabled',
  share_proxy_only: 'logsCenter.access.rejectReasons.shareProxyOnly',
  share_client_not_allowed: 'logsCenter.access.rejectReasons.shareClientNotAllowed',
  share_passcode_locked: 'logsCenter.access.rejectReasons.sharePasscodeLocked',
  rate_limited: 'logsCenter.access.rejectReasons.rateLimited',
  'share_denied:disabled': 'logsCenter.access.rejectReasons.shareDisabled',
  'share_denied:expired': 'logsCenter.access.rejectReasons.shareExpired',
  'share_denied:burned': 'logsCenter.access.rejectReasons.shareBurned',
  'share_denied:exhausted': 'logsCenter.access.rejectReasons.shareExhausted',
  'share_denied:ip_limit': 'logsCenter.access.rejectReasons.shareIpLimit',
  'share_denied:passcode_invalid': 'logsCenter.access.rejectReasons.sharePasscodeInvalid',
  share_denied: 'logsCenter.access.rejectReasons.shareDenied',
};

export function formatRejectReason(reason: string | undefined, t: (key: string) => string): string {
  const code = (reason || '').trim();
  if (!code) return t('logsCenter.access.rejectReasons.unknown');
  const key = REJECT_REASON_KEY_MAP[code];
  return key ? t(key) : code;
}

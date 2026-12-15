import type { CertKeyType, CloudflareDnsRecord, ManagedCertInfo } from '../types.js';

export type DomainsSubTab = 'dns' | 'certs';
export type CertKind = 'dns' | 'custom' | 'worker';
export type CertFilter = 'all' | CertKind;

export interface UnifiedCertRow {
  id: string;
  kind: CertKind;
  domain: string;
  domains: string[];
  keyType?: string;
  issuer: string;
  notAfter?: string;
  daysLeft: number;
  autoRenew: boolean;
  autoSyncNewWorkers: boolean;
  usedByPanelTls: boolean;
  dnsProviderId?: string;
  dnsProviderName?: string;
  lastError?: string;
  targetWorkerIds: string[];
  workerOnlyWorkerId?: string;
  workerOnlyEmail?: string;
  rawManagedCert?: ManagedCertInfo;
}

export function isIpRecord(rec: CloudflareDnsRecord): boolean {
  return rec.type === 'A' || rec.type === 'AAAA';
}

export function formatExpiryDate(iso?: string): string {
  if (!iso) return '';
  const idx = iso.indexOf('T');
  return idx > 0 ? iso.slice(0, idx) : iso;
}

export function getDaysBadgeClass(daysLeft: number): string {
  if (daysLeft <= 7) {
    return 'bg-status-danger-bg text-status-danger border border-status-danger-border';
  }
  if (daysLeft <= 30) {
    return 'bg-status-warning-bg text-status-warning border border-status-warning-border';
  }
  return 'bg-status-success-bg text-status-success border border-status-success-border';
}

export function isSupportedCertKeyType(value?: string): value is CertKeyType {
  const norm = (value || '').trim().toLowerCase();
  return norm === 'ecdsa256' || norm === 'ecdsa384' || norm === 'rsa2048';
}

export function formatCertKeyType(keyType?: string): string {
  const norm = (keyType || '').trim().toLowerCase();
  if (!norm) return '';
  if (norm === 'ecdsa256') return 'ECDSA P-256';
  if (norm === 'ecdsa384') return 'ECDSA P-384';
  if (norm === 'ecdsa521') return 'ECDSA P-521';
  if (norm === 'ed25519') return 'Ed25519';
  const rsaMatch = /^rsa(\d+)$/.exec(norm);
  if (rsaMatch) return `RSA ${rsaMatch[1]}`;
  return norm.toUpperCase();
}

export function formatCertIssuer(issuer?: string): string {
  const raw = (issuer || '').trim();
  if (!raw) return '';
  if (/^(?:R3|R1[0-4]|E[5-9]|YE[1-3]|YR[1-3])$/.test(raw)) {
    return `Let's Encrypt (${raw})`;
  }
  if (/^(?:WE[1-3]|WR[1-5])$/.test(raw)) {
    return `Google Trust Services (${raw})`;
  }
  return raw;
}

export function getKindBadgeClass(kind: CertKind): string {
  if (kind === 'dns') {
    return 'bg-status-success-bg/70 text-status-success border border-status-success-border';
  }
  if (kind === 'custom') {
    return 'bg-active text-fg border border-line-strong';
  }
  return 'bg-hover text-fg-muted border border-line';
}

export function getDnsProviderTypeLabelKey(pType?: string): string {
  switch ((pType || 'cloudflare').trim().toLowerCase()) {
    case 'aliyun':
      return 'agents.modals.cloudflare.providerTypeAliyun';
    case 'dnspod':
      return 'agents.modals.cloudflare.providerTypeDNSPod';
    default:
      return 'agents.modals.cloudflare.providerTypeCloudflare';
  }
}

export function getDnsProviderCredentialHint(provider: {
  type?: string;
  tokenHint?: string;
  accessKeyHint?: string;
}): string {
  if ((provider.type || '').trim().toLowerCase() === 'aliyun' && provider.accessKeyHint) {
    return `${provider.accessKeyHint} · ${provider.tokenHint || '••••'}`;
  }
  return provider.tokenHint || '••••';
}

import { formatBytes } from '@/core/utils/format-utils.js';
import type { ClientSpec, ProtocolCapability, ProtocolName, WorkerMetrics } from './types.js';

export const BYTES_PER_GB = 1024 * 1024 * 1024;
const MASKED_IP_TEXT = '•••.•••.•••.•••';
export const HIDE_IP_STORAGE_KEY = 'mihub_agent_hide_ip';

const SS_METHODS = [
  '2022-blake3-aes-128-gcm',
  '2022-blake3-aes-256-gcm',
  'aes-256-gcm',
  'aes-128-gcm',
  'chacha20-ietf-poly1305',
];

const FINGERPRINTS = ['chrome', 'firefox', 'safari', 'ios', 'android', 'edge', 'random'];
const XHTTP_MODES = ['auto', 'packet-up', 'stream-up', 'stream-one'] as const;

export const PROBE_MODE_OPTIONS = [
  { value: 'latency', label: '仅真实延迟 (URLTest)' },
  { value: 'geo', label: '延迟 + 落地 IP / 国家' },
  { value: 'speed', label: '延迟 + 落地 + 下载测速' },
];

export const OUTBOUND_PROTOCOL_OPTIONS = [
  { value: 'socks', label: 'SOCKS5 代理出站' },
  { value: 'wireguard', label: 'WireGuard / WARP' },
  { value: 'freedom', label: 'Freedom 直连' },
  { value: 'blackhole', label: 'Blackhole 黑洞' },
];

export const OUTBOUND_IP_STRATEGY_OPTIONS = [
  { value: 'auto', label: '自动 (双栈默认)' },
  { value: 'prefer_ipv4', label: '优先 IPv4' },
  { value: 'prefer_ipv6', label: '优先 IPv6' },
  { value: 'ipv4_only', label: '仅 IPv4' },
  { value: 'ipv6_only', label: '仅 IPv6' },
];

export const HOST_SECURITY_OPTIONS = [
  { value: 'same', label: '沿用入站原配置' },
  { value: 'tls', label: 'TLS (套 CDN / 中转常用)' },
  { value: 'reality', label: 'REALITY' },
  { value: 'none', label: 'None (明文)' },
];

export const BALANCER_STRATEGY_OPTIONS = [
  { value: 'random', label: 'random（随机分配）' },
  { value: 'roundRobin', label: 'roundRobin（轮询分配）' },
  { value: 'leastPing', label: 'leastPing（最低延迟优先 · 需 Observatory）' },
  { value: 'leastLoad', label: 'leastLoad（最低负载优先 · BurstObservatory）' },
];

export function countryCodeToFlag(code?: string): string {
  const cc = (code || '').trim().toUpperCase();
  if (!/^[A-Z]{2}$/.test(cc)) return '🌐';
  return String.fromCodePoint(...Array.from(cc).map((ch) => 127397 + ch.charCodeAt(0)));
}

export function formatLatencyBadgeClass(ms: number, ok: boolean): string {
  if (!ok) {
    return 'border-status-danger-border bg-status-danger-bg text-status-danger';
  }
  if (ms <= 150) {
    return 'border-status-success-border bg-status-success-bg text-status-success';
  }
  if (ms <= 400) {
    return 'border-status-warning-border bg-status-warning-bg text-status-warning';
  }
  return 'border-status-danger-border bg-status-danger-bg text-status-danger';
}

export function formatIPStrategyLabel(strategy?: string): string {
  const key = (strategy || 'auto').trim();
  const matched = OUTBOUND_IP_STRATEGY_OPTIONS.find((opt) => opt.value === key);
  return matched ? matched.label : '自动 (双栈默认)';
}

export const PROTOCOL_CAPABILITIES: Record<ProtocolName, ProtocolCapability> = {
  vless: {
    canTransport: true,
    canSecurity: true,
    allowedSecurities: ['none', 'tls', 'reality'],
    canSniffing: true,
    usesUUID: true,
    usesPassword: false,
    supportsFlow: true,
    supportsSelfSignedTls: false,
    defaultPort: 24443,
    defaultSecurity: 'reality',
  },
  vmess: {
    canTransport: true,
    canSecurity: true,
    allowedSecurities: ['none', 'tls'],
    canSniffing: true,
    usesUUID: true,
    usesPassword: false,
    supportsFlow: false,
    supportsSelfSignedTls: false,
    defaultPort: 24445,
    defaultSecurity: 'none',
  },
  trojan: {
    canTransport: true,
    canSecurity: true,
    allowedSecurities: ['none', 'tls', 'reality'],
    canSniffing: true,
    usesUUID: false,
    usesPassword: true,
    supportsFlow: false,
    supportsSelfSignedTls: false,
    defaultPort: 24446,
    defaultSecurity: 'tls',
  },
  shadowsocks: {
    canTransport: false,
    canSecurity: false,
    allowedSecurities: ['none'],
    canSniffing: true,
    usesUUID: false,
    usesPassword: true,
    supportsFlow: false,
    supportsSelfSignedTls: false,
    defaultPort: 24447,
    defaultSecurity: 'none',
  },
  hysteria2: {
    canTransport: false,
    canSecurity: true,
    allowedSecurities: ['tls'],
    canSniffing: false,
    usesUUID: false,
    usesPassword: true,
    supportsFlow: false,
    supportsSelfSignedTls: true,
    defaultPort: 8443,
    defaultSecurity: 'tls',
  },
  tuic: {
    canTransport: false,
    canSecurity: true,
    allowedSecurities: ['tls'],
    canSniffing: false,
    usesUUID: true,
    usesPassword: true,
    supportsFlow: false,
    supportsSelfSignedTls: true,
    defaultPort: 9443,
    defaultSecurity: 'tls',
  },
  anytls: {
    canTransport: false,
    canSecurity: true,
    allowedSecurities: ['tls'],
    canSniffing: false,
    usesUUID: false,
    usesPassword: true,
    supportsFlow: false,
    supportsSelfSignedTls: true,
    defaultPort: 10443,
    defaultSecurity: 'tls',
  },
  wireguard: {
    canTransport: false,
    canSecurity: false,
    allowedSecurities: ['none'],
    canSniffing: false,
    usesUUID: false,
    usesPassword: false,
    supportsFlow: false,
    supportsSelfSignedTls: false,
    defaultPort: 51820,
    defaultSecurity: 'none',
  },
  mixed: {
    canTransport: false,
    canSecurity: false,
    allowedSecurities: ['none'],
    canSniffing: true,
    usesUUID: false,
    usesPassword: false,
    supportsFlow: false,
    supportsSelfSignedTls: false,
    defaultPort: 1080,
    defaultSecurity: 'none',
  },
  http: {
    canTransport: false,
    canSecurity: false,
    allowedSecurities: ['none'],
    canSniffing: true,
    usesUUID: false,
    usesPassword: false,
    supportsFlow: false,
    supportsSelfSignedTls: false,
    defaultPort: 8080,
    defaultSecurity: 'none',
  },
  'dokodemo-door': {
    canTransport: false,
    canSecurity: false,
    allowedSecurities: ['none'],
    canSniffing: true,
    usesUUID: false,
    usesPassword: false,
    supportsFlow: false,
    supportsSelfSignedTls: false,
    defaultPort: 12345,
    defaultSecurity: 'none',
  },
};

export const INBOUND_PROTOCOL_OPTIONS = [
  { value: 'vless', label: 'VLESS (Xray)' },
  { value: 'vmess', label: 'VMess (Xray)' },
  { value: 'trojan', label: 'Trojan (Xray)' },
  { value: 'shadowsocks', label: 'Shadowsocks / SS2022 (Xray)' },
  { value: 'hysteria2', label: 'Hysteria2 (sing-box QUIC)' },
  { value: 'tuic', label: 'TUIC v5 (sing-box QUIC)' },
  { value: 'anytls', label: 'AnyTLS (sing-box Anti-Fingerprint)' },
  { value: 'wireguard', label: 'WireGuard (Xray)' },
  { value: 'mixed', label: 'Mixed SOCKS+HTTP (Xray)' },
  { value: 'http', label: 'HTTP Proxy (Xray)' },
  { value: 'dokodemo-door', label: 'Dokodemo-door 端口转发 / TProxy (Xray)' },
];

export const SS_METHOD_OPTIONS = SS_METHODS.map((m) => ({ value: m, label: m }));

export const HY2_OBFS_OPTIONS = [
  { value: '', label: '不启用混淆（直连推荐）' },
  { value: 'salamander', label: 'Salamander 混淆' },
];

export const TUIC_CC_OPTIONS = [
  { value: 'bbr', label: 'BBR（推荐）' },
  { value: 'cubic', label: 'CUBIC' },
  { value: 'new_reno', label: 'New Reno' },
];

export const NETWORK_OPTIONS = [
  { value: 'tcp', label: 'TCP (Raw)' },
  { value: 'kcp', label: 'mKCP (UDP)' },
  { value: 'ws', label: 'WebSocket (WS)' },
  { value: 'grpc', label: 'gRPC' },
  { value: 'xhttp', label: 'XHTTP' },
  { value: 'httpupgrade', label: 'HTTPUpgrade (轻量 CDN)' },
  { value: 'xdrive', label: 'XDrive (云存储应急通道)' },
];

export const TRAFFIC_RESET_OPTIONS = [
  { value: 'never', label: '不自动重置' },
  { value: 'daily', label: '每日重置' },
  { value: 'weekly', label: '每周重置（周一）' },
  { value: 'monthly', label: '每月重置（1 日）' },
];

export const KCP_HEADER_OPTIONS = [
  { value: 'none', label: 'none（不伪装）' },
  { value: 'srtp', label: 'srtp（视频通话）' },
  { value: 'utp', label: 'utp（BT 下载）' },
  { value: 'wechat-video', label: 'wechat-video（微信视频）' },
  { value: 'dtls', label: 'dtls（DTLS 1.2）' },
  { value: 'wireguard', label: 'wireguard' },
  { value: 'dns', label: 'dns' },
];

export const TLS_VERSION_OPTIONS = [
  { value: '', label: '自动默认' },
  { value: '1.2', label: 'TLS 1.2' },
  { value: '1.3', label: 'TLS 1.3' },
];

export const TPROXY_OPTIONS = [
  { value: 'off', label: 'Off' },
  { value: 'redirect', label: 'Redirect' },
  { value: 'tproxy', label: 'TProxy' },
];

export const TCP_CONGESTION_OPTIONS = [
  { value: '', label: '系统默认' },
  { value: 'bbr', label: 'bbr' },
  { value: 'cubic', label: 'cubic' },
  { value: 'reno', label: 'reno' },
];

export const SNIFFING_DEST_OPTIONS = ['http', 'tls', 'quic', 'fakedns'] as const;

export const ROUTING_QUICK_DOMAINS = [
  'geosite:openai',
  'geosite:anthropic',
  'geosite:google',
  'geosite:youtube',
  'geosite:netflix',
  'geosite:disney',
  'geosite:tiktok',
  'geosite:telegram',
  'geosite:cn',
  'geosite:geolocation-!cn',
  'geosite:category-ads-all',
];

export const ROUTING_QUICK_IPS = [
  'geoip:cn',
  'geoip:private',
  'geoip:telegram',
  'geoip:netflix',
  'geoip:us',
  'geoip:jp',
];

export const SECURITY_OPTIONS = [
  { value: 'none', label: 'None' },
  { value: 'tls', label: 'TLS' },
  { value: 'reality', label: 'REALITY' },
];

export const XHTTP_MODE_OPTIONS = XHTTP_MODES.map((m) => ({ value: m, label: m }));
export const FINGERPRINT_OPTIONS = FINGERPRINTS.map((fp) => ({ value: fp, label: fp }));
export const FLOW_OPTIONS = [
  { value: '', label: '无' },
  { value: 'xtls-rprx-vision', label: 'xtls-rprx-vision' },
];

export function toDatetimeLocal(ms: number): string {
  if (!ms || ms <= 0) return '';
  const d = new Date(ms);
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

export function fromDatetimeLocal(val: string): number {
  if (!val || !val.trim()) return 0;
  const t = new Date(val).getTime();
  return Number.isFinite(t) && t > 0 ? t : 0;
}

export function getUsagePercent(c: Pick<ClientSpec, 'totalGB' | 'up' | 'down'>): number {
  if (!c.totalGB || c.totalGB <= 0) return 0;
  const used = (c.up || 0) + (c.down || 0);
  return Math.min(100, Math.round((used / c.totalGB) * 100));
}

export function formatRate(bytesPerSec?: number): string {
  const val = Math.max(0, Number(bytesPerSec) || 0);
  return `${formatBytes(val, 1)}/s`;
}

export function getMemPercent(m?: WorkerMetrics): number {
  if (!m || !m.memTotalBytes || m.memTotalBytes <= 0) return 0;
  return Math.min(100, Math.round((m.memUsedBytes / m.memTotalBytes) * 100));
}

export function getSwapPercent(m?: WorkerMetrics): number {
  if (!m || !m.swapTotalBytes || m.swapTotalBytes <= 0) return 0;
  return Math.min(100, Math.round(((m.swapUsedBytes || 0) / m.swapTotalBytes) * 100));
}

export function getDiskPercent(m?: WorkerMetrics): number {
  if (!m || !m.diskTotalBytes || m.diskTotalBytes <= 0) return 0;
  return Math.min(100, Math.round(((m.diskUsedBytes || 0) / m.diskTotalBytes) * 100));
}

export const BLURRED_IP_CLASS = 'blur-xs select-none transition-[filter] duration-150';

export function getPublicHostText(host: string | undefined): string {
  const trimmed = (host || '').trim();
  return trimmed || '-';
}

export function formatPublicHost(host: string | undefined, hideIp: boolean): string {
  const trimmed = (host || '').trim();
  if (!trimmed) return '-';
  return hideIp ? MASKED_IP_TEXT : trimmed;
}

export function formatCoreVersion(raw?: string): string {
  const trimmed = (raw || '').trim();
  if (!trimmed) return '';
  const firstLine = trimmed.split(/\r?\n/)[0]?.trim() || trimmed;
  const match = firstLine.match(/\bv?(\d+\.\d+(?:\.\d+)?(?:-[0-9A-Za-z.-]+)?)\b/i);
  if (match?.[1]) {
    return `v${match[1]}`;
  }
  return firstLine;
}

export function isQuotaExceeded(c: Pick<ClientSpec, 'totalGB' | 'up' | 'down'>): boolean {
  return Boolean(c.totalGB && c.totalGB > 0 && (c.up || 0) + (c.down || 0) >= c.totalGB);
}

export function getExpiryBadge(ms: number): { label: string; cls: string } {
  if (!ms || ms <= 0) {
    return { label: '永不过期', cls: 'bg-hover text-fg-muted border border-line' };
  }
  const diffMs = ms - Date.now();
  if (diffMs <= 0) {
    return { label: '已过期', cls: 'bg-status-danger-bg text-status-danger border border-status-danger-border' };
  }
  const days = Math.ceil(diffMs / (24 * 60 * 60 * 1000));
  if (days <= 3) {
    return { label: `剩 ${days} 天`, cls: 'bg-status-warning-bg text-status-warning border border-status-warning-border' };
  }
  return { label: `剩 ${days} 天`, cls: 'bg-status-success-bg text-status-success border border-status-success-border' };
}

export function isClientExpired(c: Pick<ClientSpec, 'expiryTime'>): boolean {
  return Boolean(c.expiryTime && c.expiryTime > 0 && c.expiryTime <= Date.now());
}

export function splitCommaList(raw: string): string[] {
  return raw
    .split(',')
    .map((s) => s.trim())
    .filter(Boolean);
}

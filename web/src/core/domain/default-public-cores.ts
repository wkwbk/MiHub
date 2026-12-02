/**
 * Default public proxy cores (Xray-core, sing-box, Mihomo, Hysteria 2, etc.).
 * 共享单一数据源，供前端 src/ 与后端 functions/ 共同复用。
 */

export const PUBLIC_CORE_CATEGORIES = [
  { value: 'multipurpose', labelKey: 'publicCores.categories.multipurpose' },
  { value: 'rule', labelKey: 'publicCores.categories.rule' },
  { value: 'transport', labelKey: 'publicCores.categories.transport' },
  { value: 'other', labelKey: 'publicCores.categories.other' },
];

export const DEFAULT_PUBLIC_CORES = [
  {
    id: 'xray-core',
    name: 'Xray-core',
    category: 'multipurpose',
    tags: ['VLESS', 'REALITY', 'XTLS Vision', 'VMess'],
    description: 'XTLS 官方开源的超强网络代理内核，原生支持 VLESS、REALITY、XTLS Vision 与多种传输协议。',
    url: 'https://github.com/XTLS/Xray-core/releases',
    icon: '/icons/cores/xray-core.webp',
    enabled: true,
  },
  {
    id: 'sing-box',
    name: 'sing-box',
    category: 'multipurpose',
    tags: ['通用平台', 'TUN', 'Hysteria2', 'VLESS'],
    description: '新一代通用代理内核平台，性能卓越、架构现代，支持全主流协议与透明代理/TUN 模式。',
    url: 'https://github.com/SagerNet/sing-box/releases',
    icon: '/icons/cores/sing-box.svg',
    enabled: true,
  },
  {
    id: 'mihomo',
    name: 'Mihomo (Clash.Meta)',
    category: 'rule',
    tags: ['Clash.Meta', '规则分流', 'TUN', 'GeoSite'],
    description: '开源活跃的 Clash.Meta 核心（现名 Mihomo），提供强大的规则分流引擎与丰富的现代协议支持。',
    url: 'https://github.com/MetaCubeX/mihomo/releases',
    icon: '/icons/cores/mihomo.webp',
    enabled: true,
  },
  {
    id: 'hysteria-2',
    name: 'Hysteria 2',
    category: 'transport',
    tags: ['QUIC', 'UDP 加速', 'Brutal 拥塞控制'],
    description: '基于 QUIC 协议的高性能抗丢包代理内核，在弱网与高丢包环境下仍能保持极佳吞吐表现。',
    url: 'https://github.com/apernet/hysteria/releases',
    icon: '/icons/cores/hysteria.svg',
    enabled: true,
  },
  {
    id: 'v2ray-core',
    name: 'V2Ray-core (v2fly)',
    category: 'multipurpose',
    tags: ['VMess', 'VLESS', 'Trojan', 'Shadowsocks'],
    description: 'V2Fly 社区维护的经典模块化代理内核，生态成熟稳定，支持多种入站与出站传输协议。',
    url: 'https://github.com/v2fly/v2ray-core/releases',
    icon: '/icons/cores/v2ray-core.webp',
    enabled: true,
  },
  {
    id: 'naiveproxy',
    name: 'NaiveProxy',
    category: 'transport',
    tags: ['Chrome 网络栈', 'HTTP/2', 'QUIC', '抗审查'],
    description: '基于 Chromium 网络栈构建的高隐蔽性代理内核，具备与真实浏览器一致的 TLS 指纹与流量特征。',
    url: 'https://github.com/klzgrad/naiveproxy/releases',
    icon: '/icons/cores/naiveproxy.webp',
    enabled: true,
  },
  {
    id: 'tuic',
    name: 'TUIC',
    category: 'transport',
    tags: ['QUIC', '0-RTT', 'UDP 中继'],
    description: '基于 QUIC 的轻量级低延迟代理内核，支持 0-RTT 握手与原生 UDP 无状态转发。',
    url: 'https://github.com/EAimTY/tuic/releases',
    icon: '/icons/cores/tuic.webp',
    enabled: true,
  },
  {
    id: 'shadowtls',
    name: 'ShadowTLS',
    category: 'transport',
    tags: ['TLS 握手伪装', 'Shadowsocks', '无特征'],
    description: '通过借用真实可信域名完成 TLS 握手的轻量级传输包装内核，有效提升基础代理协议的隐蔽性。',
    url: 'https://github.com/ihciah/shadow-tls/releases',
    icon: '/icons/cores/shadowtls.webp',
    enabled: true,
  },
];

export interface PublicCoreItem {
  id: string;
  name: string;
  category: string;
  tags: string[];
  description: string;
  url: string;
  icon: string;
  enabled: boolean;
}

export interface PublicCoresConfig {
  enabled: boolean;
  items: PublicCoreItem[];
}

export const DEFAULT_PUBLIC_CORES_CONFIG: PublicCoresConfig = {
  enabled: true,
  items: DEFAULT_PUBLIC_CORES,
};

function isRecord(value: unknown): value is Record<string, unknown> {
  return Boolean(value && typeof value === 'object' && !Array.isArray(value));
}

export function normalizeCoreTags(tags: unknown): string[] {
  if (Array.isArray(tags)) {
    return tags.map((tag) => String(tag || '').trim()).filter(Boolean);
  }
  if (typeof tags === 'string') {
    return tags
      .split(/[,，]/)
      .map((tag) => tag.trim())
      .filter(Boolean);
  }
  return [];
}

export function resolvePublicCoreIcon(core: Partial<PublicCoreItem> | null | undefined): string {
  const rawIcon = String(core?.icon || '').trim();
  if (rawIcon) return rawIcon;
  try {
    const hostname = new URL(core?.url || '').hostname;
    if (hostname) {
      return `https://www.google.com/s2/favicons?domain=${encodeURIComponent(hostname)}&sz=128`;
    }
  } catch {}
  return '';
}

export function normalizePublicCoresConfig(value: unknown): PublicCoresConfig {
  const raw = isRecord(value) ? value : {};
  const useDefaults = !Array.isArray(raw.items);

  const items: PublicCoreItem[] = useDefaults
    ? DEFAULT_PUBLIC_CORES.map((item) => ({ ...item, tags: [...(item.tags || [])] }))
    : (raw.items as unknown[])
        .filter((item): item is Record<string, unknown> => isRecord(item) && Boolean(String(item.name || '').trim()))
        .map((item, index) => {
          const id = String(item.id || `core-${index + 1}`).trim();
          const icon = String(item.icon || '').trim();

          return {
            id,
            name: String(item.name || '').trim(),
            category: String(item.category || 'other').trim() || 'other',
            tags: normalizeCoreTags(item.tags),
            description: String(item.description || '').trim(),
            url: String(item.url || '').trim(),
            icon,
            enabled: item.enabled !== false,
          };
        });

  return {
    enabled: raw.enabled !== false,
    items,
  };
}

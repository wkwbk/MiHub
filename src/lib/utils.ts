import { clsx, type ClassValue } from 'clsx';
import { twMerge } from 'tailwind-merge';
import { t } from '@/i18n/index.js';
import { cleanNodeUrl, cleanNodeUrlsText } from '@/core/node/node-cleaner.js';
import { parseNodeInfo } from '@/core/node/geo-utils.js';
import { extractNodeName } from '@/core/node/node-name.js';

export { cleanNodeUrl, cleanNodeUrlsText, extractNodeName };

/**
 * Merge Tailwind CSS class names safely with clsx and tailwind-merge.
 */
export function cn(...inputs: ClassValue[]): string {
  return twMerge(clsx(inputs));
}

export interface HostAndPort {
  host: string;
  port: string;
}

export interface ClientInfo {
  name: string;
  className: string;
}

/**
 * 从节点链接中提取主机和端口（统一复用 parseNodeInfo，支持 VMess / SS / SSR / Mieru / WireGuard / v2rayN 等）
 * @param url - 节点链接
 * @returns 解析失败时返回 { host: '解析失败', port: 'N/A' }
 */
export function extractHostAndPort(url: string): HostAndPort {
  if (!url || typeof url !== 'string') return { host: '', port: '' };
  const trimmed = url.trim();
  if (!trimmed) return { host: '', port: '' };

  if (!trimmed.includes('://')) {
    return { host: t('utils.parseHostFailed'), port: 'N/A' };
  }

  const info = parseNodeInfo(trimmed);
  const host = String(info?.server || '')
    .trim()
    .replace(/^\[|\]$/g, '');
  if (!host) {
    return { host: t('utils.parseHostFailed'), port: 'N/A' };
  }

  const port = info?.port !== undefined && info?.port !== null ? String(info.port).trim() : '';
  return { host, port };
}

/**
 * 解析User-Agent以获取客户端信息
 */
export function getClientInfo(userAgent: string): ClientInfo {
  if (!userAgent)
    return {
      name: 'Unknown',
      className: 'bg-gray-100 text-gray-700 dark:bg-gray-700 dark:text-gray-300',
    };
  const ua = userAgent.toLowerCase();

  // === 优先级最高：复合型客户端/内核 ===
  // Karing - 包含 sing-box, mihomo 等关键字，必须最优先匹配
  if (ua.includes('karing'))
    return {
      name: 'Karing',
      className:
        'bg-gradient-to-r from-pink-100 to-orange-100 text-pink-700 dark:from-pink-900/30 dark:to-orange-900/30 dark:text-pink-300',
    };

  // Mihomo - 可能包含 ClashMeta，需优先于 Meta 匹配
  if (ua.includes('mihomo'))
    return {
      name: 'Mihomo',
      className: 'bg-teal-100 text-teal-700 dark:bg-teal-900/30 dark:text-teal-300',
    };

  // === Sing-Box 衍生客户端 (需优先于通用 Sing-Box) ===
  if (ua.includes('nekobox'))
    return {
      name: 'NekoBox',
      className: 'bg-pink-100 text-pink-700 dark:bg-pink-900/30 dark:text-pink-300',
    };
  if (ua.includes('nekoray'))
    return {
      name: 'Nekoray',
      className: 'bg-fuchsia-50 text-fuchsia-600 dark:bg-fuchsia-900/20 dark:text-fuchsia-300',
    };
  if (ua.includes('hiddify'))
    return {
      name: 'Hiddify',
      className: 'bg-sky-50 text-sky-600 dark:bg-sky-900/20 dark:text-sky-300',
    };

  // === Clash 具体变种 (按特异性排序) ===
  if (ua.includes('clashx pro'))
    return {
      name: 'ClashX Pro',
      className: 'bg-violet-100 text-violet-700 dark:bg-violet-900/30 dark:text-violet-300',
    };
  if (ua.includes('clashx'))
    return {
      name: 'ClashX',
      className: 'bg-purple-100 text-purple-700 dark:bg-purple-900/30 dark:text-purple-300',
    };
  // FlyClash (必须在 Clash Verge 之前匹配，因为其 UA 包含 "clash-verge" 字样)
  if (ua.includes('flyclash') || ua.includes('flclash'))
    return {
      name: 'FlClash',
      className: 'bg-lime-100 text-lime-700 dark:bg-lime-900/30 dark:text-lime-300',
    };
  // Clash Verge (移除 'verge' 单独匹配，避免误匹配)
  if (ua.includes('clash-verge') || ua.includes('clash.verge'))
    return {
      name: 'Clash Verge',
      className: 'bg-rose-100 text-rose-700 dark:bg-rose-900/30 dark:text-rose-300',
    };
  if (ua.includes('nyanpasu'))
    return {
      name: 'Nyanpasu',
      className: 'bg-fuchsia-100 text-fuchsia-700 dark:bg-fuchsia-900/30 dark:text-fuchsia-300',
    };

  // === 通用内核匹配 ===
  // Clash Meta 核心 (放在具体客户端之后)
  if (ua.includes('clash.meta') || ua.includes('clash-meta') || ua.includes('meta'))
    return {
      name: 'Clash Meta',
      className: 'bg-amber-100 text-amber-700 dark:bg-amber-900/30 dark:text-amber-300',
    };

  // Sing-Box 通用
  if (ua.includes('sing-box') || ua.includes('singbox'))
    return {
      name: 'Sing-Box',
      className: 'bg-orange-100 text-orange-700 dark:bg-orange-900/30 dark:text-orange-300',
    };

  // Clash 通用 (兜底)
  if (ua.includes('clash'))
    return {
      name: 'Clash',
      className: 'bg-blue-100 text-blue-700 dark:bg-blue-900/30 dark:text-blue-300',
    };

  // === iOS/macOS 客户端 (Shadowrocket, Surge, Loon, etc) ===
  if (ua.includes('shadowrocket'))
    return {
      name: 'Shadowrocket',
      className: 'bg-sky-100 text-sky-700 dark:bg-sky-900/30 dark:text-sky-300',
    };
  if (ua.includes('surge'))
    return {
      name: 'Surge',
      className: 'bg-indigo-100 text-indigo-700 dark:bg-indigo-900/30 dark:text-indigo-300',
    };
  if (ua.includes('loon'))
    return {
      name: 'Loon',
      className: 'bg-yellow-100 text-yellow-700 dark:bg-yellow-900/30 dark:text-yellow-300',
    };
  if (ua.includes('quanx') || ua.includes('quantumult'))
    return {
      name: 'QuanX',
      className: 'bg-red-100 text-red-700 dark:bg-red-900/30 dark:text-red-300',
    };
  if (ua.includes('stash'))
    return {
      name: 'Stash',
      className: 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300',
    };

  // === Windows/安卓/其他 ===
  if (ua.includes('v2rayn'))
    return {
      name: 'v2rayN',
      className: 'bg-green-100 text-green-700 dark:bg-green-900/30 dark:text-green-300',
    };
  if (ua.includes('v2rayng'))
    return {
      name: 'v2rayNG',
      className: 'bg-green-50 text-green-600 dark:bg-green-900/20 dark:text-green-300',
    };
  if (ua.includes('surfboard'))
    return {
      name: 'Surfboard',
      className: 'bg-cyan-100 text-cyan-700 dark:bg-cyan-900/30 dark:text-cyan-300',
    };

  // === 浏览器/工具 ===
  if (
    ua.includes('chrome') ||
    ua.includes('firefox') ||
    ua.includes('safari') ||
    ua.includes('edge') ||
    ua.includes('mozilla')
  )
    return {
      name: t('utils.browser'),
      className: 'bg-indigo-50 text-indigo-600 dark:bg-indigo-900/20 dark:text-indigo-300',
    };

  if (ua.includes('curl') || ua.includes('wget') || ua.includes('python') || ua.includes('go-http-client'))
    return {
      name: t('utils.commandLine'),
      className: 'bg-gray-100 text-gray-700 dark:bg-gray-800 dark:text-gray-300',
    };

  return {
    name: 'Other',
    className: 'bg-gray-50 text-gray-500 dark:bg-gray-800/50 dark:text-gray-500',
  };
}

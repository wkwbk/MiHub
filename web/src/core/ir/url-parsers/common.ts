/**
 * NodeIR URL 解析公共工具函数
 */
import type { NodeIREch } from '../../types.js';
import { base64ToUtf8 } from '../../utils/base64.js';

const VIRTUAL_INFO_NODE_PASSWORD = '00000000-0000-0000-0000-000000000000';

/**
 * 判断节点对象（兼容 NodeIR 与 ClashProxy）是否为订阅流量/到期虚拟提示节点
 */
export function isVirtualInfoNode(node: unknown): boolean {
  if (!node || typeof node !== 'object') return false;
  const n = node as Record<string, unknown>;
  const auth = n.auth && typeof n.auth === 'object' && !Array.isArray(n.auth)
    ? (n.auth as Record<string, unknown>)
    : null;

  const protocol = String(n.protocol || n.type || '').toLowerCase();
  const server = String(n.server || '')
    .trim()
    .toLowerCase();
  const password = String(auth?.password ?? n.password ?? '').trim();
  const name = String(n.name || '').trim();

  return (
    protocol === 'trojan' &&
    server === '127.0.0.1' &&
    Number(n.port) === 443 &&
    password === VIRTUAL_INFO_NODE_PASSWORD &&
    /(?:流量剩余|到期时间|您的订阅已到期)/.test(name)
  );
}

export const isVirtualInfoProxy = isVirtualInfoNode;

/**
 * 解析 URL 查询参数
 */
export function parseQueryParams(url: string): URLSearchParams {
  const queryIndex = url.indexOf('?');
  if (queryIndex === -1) return new URLSearchParams();

  const hashIndex = url.indexOf('#');
  const queryString = hashIndex > queryIndex ? url.substring(queryIndex + 1, hashIndex) : url.substring(queryIndex + 1);

  return new URLSearchParams(queryString);
}

/**
 * 从 URL 提取节点名称
 */
export function extractName(url: string): string {
  const hashIndex = url.lastIndexOf('#');
  if (hashIndex === -1) return '';
  try {
    return decodeURIComponent(url.substring(hashIndex + 1));
  } catch {
    return url.substring(hashIndex + 1);
  }
}

/**
 * Base64 解码支持 (处理 URL Safe)
 */
export function base64Decode(str: string): string {
  try {
    return base64ToUtf8(str);
  } catch {
    try {
      return atob(str.replace(/-/g, '+').replace(/_/g, '/'));
    } catch {
      return str;
    }
  }
}

/**
 * 解析服务器和端口
 */
export function parseHostPort(hostPort: string): { server: string; port: number } {
  if (hostPort.startsWith('[')) {
    const closeBracket = hostPort.indexOf(']');
    if (closeBracket !== -1) {
      const server = hostPort.substring(1, closeBracket);
      const after = hostPort.substring(closeBracket + 1);
      const port = after.startsWith(':') ? parseInt(after.substring(1), 10) : 443;
      return { server, port };
    }
  }

  const parts = hostPort.split(':');
  if (parts.length > 2 && parts[0] === '') {
    const port = parseInt(parts[parts.length - 1], 10) || 443;
    return { server: parts.slice(0, -1).join(':'), port };
  }
  return {
    server: parts[0],
    port: parseInt(parts[1], 10) || 443,
  };
}

/**
 * 解析 ECH 参数为标准化 NodeIREch 对象
 */
export function buildEchConfig(echRaw: string | null | undefined): NodeIREch | undefined {
  const raw = String(echRaw || '').trim();
  if (!raw || raw === '0' || raw.toLowerCase() === 'false') return undefined;

  if (raw === '1' || raw.toLowerCase() === 'true') {
    return { enabled: true };
  }

  const domainDohMatch = raw.match(/^([a-zA-Z0-9.-]+\.[a-zA-Z]{2,})[+\s]+((?:https?|udp|tcp|tls|quic):\/\/.+)$/i);
  if (domainDohMatch) {
    return {
      enabled: true,
      queryServerName: domainDohMatch[1],
    };
  }

  if (/^[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}$/.test(raw)) {
    return {
      enabled: true,
      queryServerName: raw,
    };
  }

  return {
    enabled: true,
    config: raw,
  };
}

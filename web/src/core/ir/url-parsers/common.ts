/**
 * NodeIR URL 解析公共工具函数
 */
import type { NodeIREch } from '../../types.js';
import { base64ToUtf8 } from '../../utils/base64.js';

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

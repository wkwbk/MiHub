/**
 * 节点 URL 转 Clash 代理对象（基于 NodeIR 的薄门面层）
 */

import { nodeIRToClashProxy } from '../ir/clash-ir.js';
import { parseUrlToNodeIR } from '../ir/url-ir.js';
import type { ClashProxy } from '../types.js';

const CLASH_UNSUPPORTED_URL_PREFIXES = ['naive+https://', 'naive+quic://', 'naive+http://', 'hysteria://'];

function isSupportedClashUrl(url: string): boolean {
  const lower = url.trim().toLowerCase();
  return !CLASH_UNSUPPORTED_URL_PREFIXES.some((prefix) => lower.startsWith(prefix));
}

/**
 * 将节点 URL 转换为严格合法的 Clash / Mihomo 代理对象
 */
export function urlToClashProxy(url: string): ClashProxy | null {
  if (!url || typeof url !== 'string') return null;
  if (!isSupportedClashUrl(url)) return null;

  const ir = parseUrlToNodeIR(url, { validate: false });
  return nodeIRToClashProxy(ir);
}

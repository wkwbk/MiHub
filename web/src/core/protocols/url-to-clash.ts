/**
 * 节点 URL 转 Clash 代理对象（基于 NodeIR 的薄门面层，供前后端共用）
 */

import { nodeIRToClashProxy } from '../ir/clash-ir.js';
import { parseUrlToNodeIR, parseUrlsToNodeIRs } from '../ir/url-ir.js';
import type { ClashProxy, NodeIRBatchParseOptions } from '../types.js';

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

/**
 * 批量将节点 URL 转换为 Clash / Mihomo 代理列表
 */
export function urlsToClashProxies(urls: string[], options: NodeIRBatchParseOptions = {}): ClashProxy[] {
  if (!Array.isArray(urls)) return [];

  const supportedUrls = urls.filter((url) => typeof url === 'string' && isSupportedClashUrl(url));
  const irs = parseUrlsToNodeIRs(supportedUrls, options);

  return irs
    .map((ir) => nodeIRToClashProxy(ir))
    .filter((proxy): proxy is ClashProxy => proxy !== null);
}

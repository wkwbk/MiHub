/**
 * Clash 代理对象转标准代理 URI（委托 clashProxyToNodeIR + serializeNodeIRToUrl 实现单一事实来源）
 */

import { clashProxyToNodeIR } from '../ir/clash-ir.js';
import { serializeNodeIRToUrl } from '../ir/ir-to-url.js';

export function convertClashProxyToUrl(rawProxy: unknown): string | null {
  try {
    const proxy = rawProxy && typeof rawProxy === 'object' ? (rawProxy as Record<string, unknown>) : null;
    const ir = clashProxyToNodeIR(rawProxy as Record<string, unknown>, { validate: false });
    if (!ir) {
      const type = String(proxy?.type || '').toLowerCase();
      if (proxy?.server && proxy?.port && type) {
        console.warn(`不支持的代理类型: ${type}`);
      }
      return null;
    }
    return serializeNodeIRToUrl(ir);
  } catch (e) {
    console.error('Error converting proxy:', e);
    return null;
  }
}

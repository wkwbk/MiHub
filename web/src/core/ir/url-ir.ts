import type { NodeIR } from '../types.js';
import { parseUrlToNodeIRRaw } from './url-parsers/index.js';

export interface NodeIRValidateOptions {
  validate?: boolean;
}

/**
 * 将单条节点分享 URL 解析为标准 NodeIR
 */
export function parseUrlToNodeIR(url: string, options: NodeIRValidateOptions = {}): NodeIR | null {
  const ir = parseUrlToNodeIRRaw(url);
  if (!ir) return null;

  if (options.validate === false) return ir;
  if (!ir.name || !ir.protocol || !ir.server || !Number.isInteger(ir.port) || ir.port < 1 || ir.port > 65535) {
    return null;
  }
  return ir;
}

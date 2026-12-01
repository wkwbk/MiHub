import type { NodeIR, NodeIRBatchParseOptions } from '../types.js';
import { NodeIRSchema } from '../schemas/node-ir.js';
import { extractValidNodes } from '../node/node-parser.js';
import { extractNodeMetadata } from '../node/metadata-extractor.js';
import { isLocalProxyEndpoint } from '../node/node-cleaner.js';
import { isVirtualInfoNode, parseUrlToNodeIRRaw } from './url-parsers/index.js';
import { serializeNodeIRToUrl } from './ir-to-url.js';

export type { NodeIRBatchParseOptions };

const HAS_EMOJI_REGEX = /([\u{1F1E6}-\u{1F1FF}]{2}|[\u{1F30D}-\u{1F30F}])/u;

/**
 * 将单条代理 URI 直接解析为标准化 NodeIR（不经过 ClashProxy 中转）
 */
export function parseUrlToNodeIR(
  url: string,
  options: { validate?: boolean; extractMetadata?: boolean } = {},
): NodeIR | null {
  if (!url || typeof url !== 'string') return null;
  const trimmed = url.trim();
  if (!trimmed) return null;

  const ir = parseUrlToNodeIRRaw(trimmed);
  if (!ir) return null;

  if (options.extractMetadata && !ir.metadata) {
    ir.metadata = { ...extractNodeMetadata(ir.name) };
  }
  ir.sourceUrl = trimmed;

  if (options.validate === false) return ir;
  const parsed = NodeIRSchema.safeParse(ir);
  return parsed.success ? parsed.data : null;
}

/**
 * 将标准 NodeIR 直接序列化为代理 URI（不经过 ClashProxy 中转）
 */
export function nodeIRToUrl(ir: NodeIR): string | null {
  return serializeNodeIRToUrl(ir);
}

/**
 * 批量将节点 URL 列表解析并增强为标准 NodeIR 数组
 */
export function parseUrlsToNodeIRs(urls: string[], options: NodeIRBatchParseOptions = {}): NodeIR[] {
  if (!Array.isArray(urls)) return [];

  return urls
    .map((url): NodeIR | null => {
      const ir = parseUrlToNodeIR(url, { extractMetadata: true });
      if (!ir) return null;
      if (!isVirtualInfoNode(ir) && isLocalProxyEndpoint(ir)) return null;

      if (options.enableTfo !== undefined) ir.tfo = options.enableTfo;
      if (options.enableUdp !== undefined) {
        const isNativeUdp = ['hysteria2', 'tuic', 'hysteria', 'wireguard'].includes(ir.protocol);
        ir.udp = isNativeUdp ? true : Boolean(options.enableUdp);
      }
      if (options.skipCertVerify) {
        ir.tls = {
          ...(ir.tls || { enabled: false, security: 'none' }),
          skipCertVerify: true,
        };
      }
      if (options.supportX25519mlkem768 !== undefined && ir.tls?.reality) {
        if (options.supportX25519mlkem768) {
          ir.tls.reality.supportX25519mlkem768 = true;
        } else {
          delete ir.tls.reality.supportX25519mlkem768;
        }
      }

      if (options.addFlagEmoji !== false && ir.metadata?.flag && !HAS_EMOJI_REGEX.test(ir.name)) {
        ir.name = `${ir.metadata.flag} ${ir.name}`;
      }

      return ir;
    })
    .filter((ir): ir is NodeIR => ir !== null);
}

/**
 * 批量将 NodeIR 数组导出为节点 URI 数组
 */
export function nodeIRsToUrls(irs: NodeIR[]): string[] {
  if (!Array.isArray(irs)) return [];
  return irs.map((ir) => nodeIRToUrl(ir)).filter((url): url is string => Boolean(url));
}

/**
 * 从任意订阅文本（Clash YAML / Sing-box JSON / Base64 / Surge / Quantumult X / URI 列表）提取标准 NodeIR[]
 */
export function parseTextToNodeIRs(text: string, options: NodeIRBatchParseOptions = {}): NodeIR[] {
  const urls = extractValidNodes(text);
  return parseUrlsToNodeIRs(urls, options);
}

/**
 * 节点清洗与名称改写工具
 */

import { base64ToUtf8, utf8ToBase64 } from '../utils/base64.js';
import { isV2raynUrl, renameV2raynNodeUrl } from '../protocols/v2rayn-utils.js';

function base64UrlSafeEncodeUtf8(str: string): string {
  return utf8ToBase64(str).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/g, '');
}

function updateSsrRemarks(link: string, updater: (name: string) => string): string {
  if (!link || !link.toLowerCase().startsWith('ssr://')) return link;
  try {
    const rawPayload = link.substring('ssr://'.length).split('#')[0];
    const decoded = base64ToUtf8(rawPayload);
    const queryMarker = '/?';
    const queryIndex = decoded.indexOf(queryMarker);
    if (queryIndex === -1) {
      const newRemarks = updater('');
      if (!newRemarks) return link;
      const base = decoded.endsWith('/') ? decoded.slice(0, -1) : decoded;
      const params = new URLSearchParams();
      params.set('remarks', base64UrlSafeEncodeUtf8(newRemarks));
      return `ssr://${base64UrlSafeEncodeUtf8(`${base}${queryMarker}${params.toString()}`)}`;
    }

    const mainPart = decoded.substring(0, queryIndex + queryMarker.length);
    const params = new URLSearchParams(decoded.substring(queryIndex + queryMarker.length));
    const remarksParam = params.get('remarks');
    const oldRemarks = remarksParam ? base64ToUtf8(remarksParam) : '';
    const newRemarks = updater(oldRemarks);
    if (!newRemarks || newRemarks === oldRemarks) return `ssr://${base64UrlSafeEncodeUtf8(decoded)}`;
    params.set('remarks', base64UrlSafeEncodeUtf8(newRemarks));
    return `ssr://${base64UrlSafeEncodeUtf8(mainPart + params.toString())}`;
  } catch {
    return link;
  }
}

/**
 * 导入节点前对单条节点链接做清洗：
 * - 去除首尾空白
 * - 恢复 @ 前面（userinfo 段）被错误 URL 编码的冒号（%3A / %3a -> :）
 */
export function cleanNodeUrl(url: string): string {
  if (!url || typeof url !== 'string') return '';
  const trimmed = url.trim();
  if (!trimmed) return '';

  const protocolEnd = trimmed.indexOf('://');
  if (protocolEnd === -1) return trimmed;

  const protocol = trimmed.slice(0, protocolEnd).toLowerCase();
  if (protocol === 'vmess' || protocol === 'ssr') return trimmed;

  const rest = trimmed.slice(protocolEnd + 3);
  const authorityEnd = rest.search(/[/?#]/);
  const authority = authorityEnd === -1 ? rest : rest.slice(0, authorityEnd);
  const atIndex = authority.lastIndexOf('@');
  if (atIndex === -1) return trimmed;

  const userInfo = authority.slice(0, atIndex);
  const cleanedUserInfo = userInfo.replace(/%3a/gi, ':');
  if (cleanedUserInfo === userInfo) return trimmed;

  return `${trimmed.slice(0, protocolEnd + 3)}${cleanedUserInfo}${rest.slice(atIndex)}`;
}

/**
 * 将手动节点的自定义名称应用到节点链接中
 */
export function applyManualNodeName(
  nodeUrl: string,
  customName: string,
  options: { decodeFragment?: boolean } = {},
): string {
  if (!customName || !nodeUrl) return nodeUrl;

  const trimmedName = customName.replace(/[\r\n]+/g, ' ').trim();
  if (!trimmedName) return nodeUrl;

  if (isV2raynUrl(nodeUrl)) {
    return renameV2raynNodeUrl(nodeUrl, trimmedName);
  }

  if (nodeUrl.toLowerCase().startsWith('ssr://')) {
    return updateSsrRemarks(nodeUrl, () => trimmedName);
  }

  if (nodeUrl.startsWith('vmess://')) {
    try {
      const hashIndex = nodeUrl.indexOf('#');
      const base64Part = hashIndex !== -1 ? nodeUrl.substring(8, hashIndex) : nodeUrl.substring(8);
      const jsonStr = base64ToUtf8(base64Part);
      const config = JSON.parse(jsonStr);
      if (config && typeof config === 'object') {
        config.ps = trimmedName;
        return 'vmess://' + utf8ToBase64(JSON.stringify(config));
      }
    } catch {
      // 解码失败时降级按通用 fragment 更新
    }
  }

  if (options.decodeFragment) {
    const safeFragment = trimmedName.replace(/#/g, ' ');
    const hashIndex = nodeUrl.lastIndexOf('#');
    const baseUrl = hashIndex === -1 ? nodeUrl : nodeUrl.substring(0, hashIndex);
    return `${baseUrl}#${safeFragment}`;
  }

  const encodedName = encodeURIComponent(trimmedName);

  if (
    nodeUrl.startsWith('trojan://') ||
    nodeUrl.startsWith('vless://') ||
    nodeUrl.startsWith('hysteria2://') ||
    nodeUrl.startsWith('hy2://') ||
    nodeUrl.startsWith('tuic://')
  ) {
    try {
      const urlObj = new URL(nodeUrl);
      urlObj.hash = '#' + encodedName;
      return urlObj.toString();
    } catch {
      // 回退到末尾 fragment 替换
    }
  }

  const hashIndex = nodeUrl.lastIndexOf('#');
  const baseUrl = hashIndex === -1 ? nodeUrl : nodeUrl.substring(0, hashIndex);
  return `${baseUrl}#${encodedName}`;
}

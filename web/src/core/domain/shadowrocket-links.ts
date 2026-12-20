import { utf8ToBase64 } from '../utils/base64.js';

function shadowrocketNodesUrl(baseUrl: string): string {
  const url = new URL(baseUrl);
  url.searchParams.set('target', 'base64');
  url.searchParams.set('node-order', 'manual-region');
  url.searchParams.delete('client');
  url.searchParams.delete('list');
  return url.toString();
}

export function shadowrocketQrPayload(baseUrl: string, mode = 'universal', profileName = ''): string {
  if (!baseUrl) return '';
  if (mode === 'shadowrocket-nodes') {
    const encoded = utf8ToBase64(shadowrocketNodesUrl(baseUrl));
    const remark = profileName ? `?remark=${encodeURIComponent(`${profileName} 节点`)}` : '';
    return `shadowrocket://add/sub://${encoded}${remark}`;
  }
  return baseUrl;
}

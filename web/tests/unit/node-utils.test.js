import { describe, expect, it } from 'vitest';
import { urlToClashProxy } from '@/core/protocols/url-to-clash.js';
import { cleanNodeUrl } from '@/core/node/node-cleaner.js';

describe('node-utils', () => {
  it('cleanNodeUrl 应恢复 @ 前面被 URL 编码的冒号且保留后缀参数，并能转换为 ClashProxy', () => {
    const raw =
      'tuic://ecb7b51b-3e4f-448b-89a4-6fd2ceef8257%3Aecb7b51b-3e4f-448b-89a4-6fd2ceef8257@no.okra.ijg.cc:51888?alpn=h3&congestion_control=bbr#OKRA%7CTU5';
    const expected =
      'tuic://ecb7b51b-3e4f-448b-89a4-6fd2ceef8257:ecb7b51b-3e4f-448b-89a4-6fd2ceef8257@no.okra.ijg.cc:51888?alpn=h3&congestion_control=bbr#OKRA%7CTU5';

    expect(cleanNodeUrl(raw)).toBe(expected);

    const proxy = urlToClashProxy(raw);
    expect(proxy).toMatchObject({
      type: 'tuic',
      server: 'no.okra.ijg.cc',
      port: 51888,
      uuid: 'ecb7b51b-3e4f-448b-89a4-6fd2ceef8257',
      password: 'ecb7b51b-3e4f-448b-89a4-6fd2ceef8257',
      alpn: ['h3'],
      'congestion-controller': 'bbr',
    });
  });

  it('urlToClashProxy 应解析 VLESS XHTTP 参数与额外选项', () => {
    const url =
      'vless://11111111-1111-1111-1111-111111111111@1.2.3.4:443?type=xhttp&path=%2Fargo&host=example.org&mode=packet-up#XHTTPNode';
    const proxy = urlToClashProxy(url);
    expect(proxy).toMatchObject({
      name: 'XHTTPNode',
      type: 'vless',
      server: '1.2.3.4',
      port: 443,
      'xhttp-opts': {
        path: '/argo',
        host: 'example.org',
        mode: 'packet-up',
      },
    });
  });
});

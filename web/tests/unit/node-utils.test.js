import { describe, expect, it } from 'vitest';
import { cleanNodeUrl } from '@/core/node/node-cleaner.js';

describe('node-utils', () => {
  it('cleanNodeUrl 应恢复 @ 前面被 URL 编码的冒号且保留后缀参数', () => {
    const raw =
      'tuic://ecb7b51b-3e4f-448b-89a4-6fd2ceef8257%3Aecb7b51b-3e4f-448b-89a4-6fd2ceef8257@no.okra.ijg.cc:51888?alpn=h3&congestion_control=bbr#OKRA%7CTU5';
    const expected =
      'tuic://ecb7b51b-3e4f-448b-89a4-6fd2ceef8257:ecb7b51b-3e4f-448b-89a4-6fd2ceef8257@no.okra.ijg.cc:51888?alpn=h3&congestion_control=bbr#OKRA%7CTU5';

    expect(cleanNodeUrl(raw)).toBe(expected);
  });
});

/**
 * 机场主域名推断（前后端共享纯逻辑）
 *
 * 机场订阅常挂在子域名上，去掉子域前缀后取主域名，用于品牌识别与官网跳转。
 * 注意：CDN / 托管平台域名（pages.dev、workers.dev、githubusercontent.com 等）
 * 不属于机场自有域名，返回空字符串。
 */

const NON_AIRPORT_HOSTS = [
  /(^|\.)pages\.dev$/i,
  /(^|\.)workers\.dev$/i,
  /(^|\.)vercel\.app$/i,
  /(^|\.)netlify\.app$/i,
  /(^|\.)githubusercontent\.com$/i,
  /(^|\.)github\.io$/i,
  /(^|\.)gitlab\.io$/i,
  /(^|\.)r2\.dev$/i,
  /(^|\.)trafficmanager\.net$/i,
  /(^|\.)cloudfront\.net$/i,
  /(^|\.)herokuapp\.com$/i,
  /(^|\.)onrender\.com$/i,
  /(^|\.)trycloudflare\.com$/i,
  /(^|\.)cfargotunnel\.com$/i,
  /(^|\.)hf\.space$/i,
  /(^|\.)deno\.dev$/i,
  /(^|\.)fly\.dev$/i,
  /(^|\.)zeabur\.app$/i,
  /(^|\.)koyeb\.app$/i,
  /(^|\.)railway\.app$/i,
  /(^|\.)web\.app$/i,
  /(^|\.)firebaseapp\.com$/i,
  /(^|\.)azurewebsites\.net$/i,
];

const MULTI_LABEL_PUBLIC_SUFFIXES = new Set([
  // Free / community multi-label public suffixes
  'eu.org',
  'us.kg',
  'dpdns.org',
  'pp.ua',
  'js.org',
  'ddns.net',
  'dynv6.net',
  'cloudns.org',
  'cloudns.cc',
  'cloudns.ch',
  'cloudns.cl',
  'cloudns.eu',
  'cloudns.nz',
  'cloudns.pro',
  // Common ccTLD / platform 2nd-level suffixes
  'com.cn',
  'net.cn',
  'org.cn',
  'gov.cn',
  'edu.cn',
  'ac.cn',
  'com.hk',
  'org.hk',
  'net.hk',
  'edu.hk',
  'gov.hk',
  'idv.hk',
  'com.tw',
  'org.tw',
  'net.tw',
  'edu.tw',
  'gov.tw',
  'idv.tw',
  'co.uk',
  'org.uk',
  'me.uk',
  'ac.uk',
  'gov.uk',
  'com.au',
  'net.au',
  'org.au',
  'edu.au',
  'gov.au',
  'co.jp',
  'ne.jp',
  'or.jp',
  'ac.jp',
  'go.jp',
  'ed.jp',
  'gr.jp',
  'co.kr',
  'or.kr',
  'ne.kr',
  'go.kr',
  'ac.kr',
  're.kr',
  'co.nz',
  'org.nz',
  'net.nz',
  'com.sg',
  'org.sg',
  'net.sg',
  'edu.sg',
  'gov.sg',
  'com.mo',
  'com.br',
  'net.br',
  'org.br',
  'com.my',
  'net.my',
  'org.my',
  'com.vn',
  'net.vn',
  'org.vn',
  'co.in',
  'net.in',
  'org.in',
  'co.id',
  'or.id',
  'web.id',
  'my.id',
  'co.th',
  'in.th',
  'or.th',
  'com.tr',
  'net.tr',
  'org.tr',
  'com.ua',
  'org.ua',
  'net.ua',
  'in.ua',
  'com.mx',
  'org.mx',
  'com.ar',
  'com.co',
  'com.pe',
  'com.pl',
  'com.ru',
  'org.ru',
  'net.ru',
  'co.za',
  'co.il',
  'com.sa',
  'com.eg',
  'com.ph',
  'com.pk',
  'com.ng',
  'appspot.com',
]);

/**
 * 从订阅 URL 推断机场主域名
 */
export function inferAirportRootDomain(sourceUrl: string): string {
  const raw = String(sourceUrl || '').trim();
  if (!/^https?:\/\//i.test(raw)) return '';

  try {
    const host = new URL(raw).hostname.toLowerCase().replace(/\.+$/, '');
    if (!host.includes('.') || host.includes(':') || /^\d{1,3}(\.\d{1,3}){3}$/.test(host)) return '';
    if (NON_AIRPORT_HOSTS.some((re) => re.test(host))) return '';
    if (MULTI_LABEL_PUBLIC_SUFFIXES.has(host)) return '';

    const parts = host.split('.');
    const suffix = parts.slice(-2).join('.');
    const rootLabelCount = MULTI_LABEL_PUBLIC_SUFFIXES.has(suffix) ? 3 : 2;
    if (parts.length < rootLabelCount) return '';

    const root = parts.slice(-rootLabelCount).join('.');
    return root.split('.').length >= 2 ? root : '';
  } catch {
    return '';
  }
}

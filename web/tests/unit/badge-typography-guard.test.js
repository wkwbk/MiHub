import { readdirSync, readFileSync, statSync } from 'node:fs';
import { join, relative, resolve } from 'node:path';
import { describe, expect, it } from 'vitest';

const WEB_ROOT = resolve(__dirname, '../..');
const SRC_DIR = resolve(WEB_ROOT, 'src');
const ZH_PUBLIC_LOCALE_PATH = resolve(SRC_DIR, 'i18n/locales/zh-CN-public.ts');
const ZH_ADMIN_LOCALE_PATH = resolve(SRC_DIR, 'i18n/locales/zh-CN-admin.ts');

const CJK_RE = /[\u4e00-\u9fff]/;

function collectVueFiles(dir) {
  const entries = readdirSync(dir);
  const files = [];
  for (const entry of entries) {
    const fullPath = join(dir, entry);
    const stat = statSync(fullPath);
    if (stat.isDirectory()) {
      files.push(...collectVueFiles(fullPath));
      continue;
    }
    if (entry.endsWith('.vue')) {
      files.push(fullPath);
    }
  }
  return files;
}

function findSpanOpeningTags(template) {
  const tags = [];
  let i = 0;
  while (i < template.length) {
    const lt = template.indexOf('<', i);
    if (lt < 0) break;
    if (template.startsWith('<!--', lt)) {
      const commentEnd = template.indexOf('-->', lt + 4);
      i = commentEnd < 0 ? template.length : commentEnd + 3;
      continue;
    }
    const match = /^<span\b/.exec(template.slice(lt));
    if (!match) {
      i = lt + 1;
      continue;
    }
    let j = lt + match[0].length;
    let quote = null;
    while (j < template.length) {
      const ch = template[j];
      if (quote) {
        if (ch === quote) quote = null;
      } else if (ch === '"' || ch === "'") {
        quote = ch;
      } else if (ch === '>') {
        break;
      }
      j++;
    }
    if (j >= template.length) break;
    tags.push({
      raw: template.slice(lt, j + 1),
      end: j + 1,
      start: lt,
    });
    i = j + 1;
  }
  return tags;
}

function extractMatchingSpanInner(template, startOffset) {
  let depth = 1;
  let i = startOffset;
  while (i < template.length && depth > 0) {
    const lt = template.indexOf('<', i);
    if (lt < 0) break;
    if (template.startsWith('<!--', lt)) {
      const commentEnd = template.indexOf('-->', lt + 4);
      i = commentEnd < 0 ? template.length : commentEnd + 3;
      continue;
    }
    const closeMatch = /^<\/span\s*>/.exec(template.slice(lt));
    if (closeMatch) {
      depth--;
      if (depth === 0) {
        return template.slice(startOffset, lt);
      }
      i = lt + closeMatch[0].length;
      continue;
    }
    const openMatch = /^<span\b/.exec(template.slice(lt));
    if (openMatch) {
      let j = lt + openMatch[0].length;
      let quote = null;
      while (j < template.length) {
        const ch = template[j];
        if (quote) {
          if (ch === quote) quote = null;
        } else if (ch === '"' || ch === "'") {
          quote = ch;
        } else if (ch === '>') {
          break;
        }
        j++;
      }
      const isSelfClosing = j > lt && template[j - 1] === '/';
      if (!isSelfClosing) depth++;
      i = j + 1;
      continue;
    }
    i = lt + 1;
  }
  return template.slice(startOffset, startOffset + 240);
}

function stripHtmlTags(html) {
  let out = '';
  let i = 0;
  while (i < html.length) {
    const lt = html.indexOf('<', i);
    if (lt < 0) {
      out += html.slice(i);
      break;
    }
    out += html.slice(i, lt);
    let j = lt + 1;
    let quote = null;
    while (j < html.length) {
      const ch = html[j];
      if (quote) {
        if (ch === quote) quote = null;
      } else if (ch === '"' || ch === "'") {
        quote = ch;
      } else if (ch === '>') {
        break;
      }
      j++;
    }
    i = j >= html.length ? html.length : j + 1;
  }
  return out;
}

function extractZhLocaleStrings(zhSource) {
  const leafValues = new Map();
  const lines = zhSource.split(/\r?\n/);
  for (const line of lines) {
    const m = /^\s*([a-zA-Z0-9_]+)\s*:\s*['"`](.+?)['"`]\s*,?\s*$/.exec(line);
    if (!m) continue;
    const [, key, val] = m;
    if (!leafValues.has(key)) {
      leafValues.set(key, []);
    }
    leafValues.get(key).push(val);
  }
  return leafValues;
}

describe('Badge typography guard', () => {
  it('prevents CJK or localized pill badges from combining font-mono with hand-written py-0.5/py-px', () => {
    const zhSource = `${readFileSync(ZH_PUBLIC_LOCALE_PATH, 'utf8')}\n${readFileSync(ZH_ADMIN_LOCALE_PATH, 'utf8')}`;
    const zhLeafMap = extractZhLocaleStrings(zhSource);
    const vueFiles = collectVueFiles(SRC_DIR);
    const violations = [];

    for (const filePath of vueFiles) {
      const source = readFileSync(filePath, 'utf8');
      const tplStart = source.indexOf('<template');
      const tplEnd = source.lastIndexOf('</template>');
      if (tplStart < 0 || tplEnd < 0) continue;

      const template = source.slice(tplStart, tplEnd);
      for (const tag of findSpanOpeningTags(template)) {
        const hasFontMono = /\bfont-mono\b/.test(tag.raw);
        const hasManualPy = /\bpy-(?:0\.5|px)\b/.test(tag.raw);
        if (!hasFontMono || !hasManualPy) continue;

        const inner = extractMatchingSpanInner(template, tag.end);
        const textContent = stripHtmlTags(inner);
        const hasLiteralCjk = CJK_RE.test(textContent);
        const i18nKeys = [...textContent.matchAll(/\bt\(\s*['"]([^'"]+)['"]/g)].map((m) => m[1]);
        const hasCjkI18n = i18nKeys.some((fullKey) => {
          const leaf = fullKey.split('.').pop();
          const vals = leaf ? zhLeafMap.get(leaf) : undefined;
          return Array.isArray(vals) && vals.some((v) => CJK_RE.test(v));
        });

        if (hasLiteralCjk || hasCjkI18n) {
          const line = source.slice(0, tplStart + tag.start).split(/\r?\n/).length;
          violations.push({
            file: relative(WEB_ROOT, filePath).replace(/\\/g, '/'),
            line,
            inner: inner.replace(/\s+/g, ' ').trim().slice(0, 120),
          });
        }
      }
    }

    expect(violations).toEqual([]);
  });
});

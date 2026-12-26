import DOMPurify from 'dompurify';
import { ensureDomPurifyBlankTargetHook } from '@/utils/sanitize.js';

interface ParsedCustomPageScript {
  src: string;
  content: string;
}

export interface ParsedCustomPageSource {
  html: string;
  css: string;
  title: string;
  description: string;
  stylesheets: string[];
  scripts: ParsedCustomPageScript[];
  hadFullDocument: boolean;
  extractedStyles: boolean;
  strippedScripts: boolean;
}

export const CUSTOM_PAGE_DOMPURIFY_CONFIG = {
  USE_PROFILES: { html: true },
  ADD_ATTR: ['data-slot', 'target'],
  FORBID_TAGS: ['script', 'object', 'embed', 'link', 'style'],
  FORBID_ATTR: ['onerror', 'onload', 'onclick', 'onmouseover', 'onfocus', 'style'],
};

export const CUSTOM_PAGE_COMPONENT_PLACEHOLDERS = [
  'profiles',
  'announcements',
  'hero',
  'guestbook',
  'theme_toggle',
] as const;

export const PORTAL_PAGE_COMPONENT_PLACEHOLDERS = ['overview', 'quick_import', 'multi_socks', 'theme_toggle'] as const;

function decodeCssEscapes(value: string): string {
  return value.replace(/\\([0-9a-fA-F]{1,6})\s?|\\([^\r\n\f0-9a-fA-F])/g, (_match, hex: string, literal: string) => {
    if (hex) {
      const code = Number.parseInt(hex, 16);
      if (code > 0 && code <= 0x10ffff) {
        return String.fromCodePoint(code);
      }
      return '';
    }
    return literal || '';
  });
}

function isDangerousCssUrlExpr(expr: string): boolean {
  const normalized = decodeCssEscapes(expr);
  return /(?:javascript|vbscript)\s*:|data\s*:\s*text\/html/i.test(normalized);
}

export function sanitizeCustomPageCss(cssText: string | null | undefined): string {
  const raw = typeof cssText === 'string' ? cssText : '';
  if (!raw.trim()) return '';

  return raw
    .replaceAll('\0', '')
    .replace(/\/\*[\s\S]*?\*\//g, '')
    .replace(/@import\b[^;\r\n]*(?:;|\r?\n|$)/gi, '')
    .replace(/((?:url|image-set)\(\s*(?:[^()]|\([^()]*\))*\))/gi, (expr) =>
      isDangerousCssUrlExpr(expr) ? 'none' : expr,
    )
    .replace(/(?:javascript|vbscript)\s*:/gi, '')
    .replace(/expression\s*\([^)]*(?:\([^)]*\)[^)]*)?\)/gi, '')
    .replace(/(^|[;\s{])(?:behavior|-moz-binding)\s*:[^;]*(?:;|$)/gi, '$1')
    .trim();
}

export function sanitizeCustomPageHtml(html: string): string {
  ensureDomPurifyBlankTargetHook();
  return DOMPurify.sanitize(html || '', CUSTOM_PAGE_DOMPURIFY_CONFIG);
}

export function escapeCustomPageText(value: unknown): string {
  return String(value ?? '')
    .replace(/&/g, '&amp;')
    .replace(/"/g, '&quot;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;');
}

export function renderCustomPageHtml(
  parsedHtml: string,
  textVars: Record<string, string | number>,
  options: {
    componentPlaceholders?: readonly string[];
  } = {},
): string {
  let html = parsedHtml || '';
  const componentPlaceholders = options.componentPlaceholders ?? CUSTOM_PAGE_COMPONENT_PLACEHOLDERS;

  for (const [key, val] of Object.entries(textVars)) {
    const regex = new RegExp(`{{\\s*${key}\\s*}}`, 'gi');
    html = html.replace(regex, escapeCustomPageText(val));
  }

  componentPlaceholders.forEach((p) => {
    const regex = new RegExp(`{{\\s*${p}\\s*}}`, 'gi');
    html = html.replace(regex, `<div data-slot="${p}"></div>`);
  });

  return sanitizeCustomPageHtml(html);
}

export function parseCustomPageSource(content: string | null | undefined, css = ''): ParsedCustomPageSource {
  const rawContent = typeof content === 'string' ? content : '';
  const rawCss = typeof css === 'string' ? css : '';

  if (!rawContent.trim()) {
    return {
      html: '',
      css: sanitizeCustomPageCss(rawCss),
      title: '',
      description: '',
      stylesheets: [],
      scripts: [],
      hadFullDocument: false,
      extractedStyles: false,
      strippedScripts: false,
    };
  }

  if (typeof DOMParser === 'undefined') {
    return {
      html: rawContent,
      css: sanitizeCustomPageCss(rawCss),
      title: '',
      description: '',
      stylesheets: [],
      scripts: [],
      hadFullDocument: /<!DOCTYPE|<html|<head|<body/i.test(rawContent),
      extractedStyles: false,
      strippedScripts: false,
    };
  }

  const parser = new DOMParser();
  const doc = parser.parseFromString(rawContent, 'text/html');
  const hadFullDocument = /<!DOCTYPE|<html|<head|<body/i.test(rawContent);
  const title = doc.querySelector('title')?.textContent?.trim() || '';
  const description = doc.querySelector('meta[name="description"]')?.getAttribute('content')?.trim() || '';

  const styleBlocks = Array.from(doc.querySelectorAll('style')).map((node) => node.textContent || '');
  const stylesheetLinks = Array.from(doc.querySelectorAll('link[rel~="stylesheet"]'))
    .map((node) => node.getAttribute('href'))
    .filter((href): href is string => Boolean(href))
    .map(normalizeUrl);

  const scriptNodes = Array.from(doc.querySelectorAll('script'));
  const scripts: ParsedCustomPageScript[] = scriptNodes.map((node) => {
    const srcAttr = node.getAttribute('src');
    return {
      src: srcAttr ? normalizeUrl(srcAttr) : '',
      content: node.textContent || '',
    };
  });
  const strippedScripts = scriptNodes.length > 0;
  scriptNodes.forEach((node) => node.remove());

  doc.querySelectorAll('style, link[rel~="stylesheet"], meta, title').forEach((node) => node.remove());

  const body = doc.body;
  const extractedCss = normalizeDocumentCss([...styleBlocks, rawCss].filter(Boolean).join('\n\n'));
  const needsWrapper =
    hadFullDocument || body.attributes.length > 0 || /(^|[^\w-])(html|body|:root)(?=[^\w-]|$)/i.test(extractedCss);
  const html = needsWrapper ? wrapBodyContent(body) : body.innerHTML;

  return {
    html,
    css: extractedCss,
    title,
    description,
    stylesheets: stylesheetLinks,
    scripts,
    hadFullDocument,
    extractedStyles: styleBlocks.length > 0,
    strippedScripts,
  };
}

function normalizeUrl(value: string): string {
  return String(value || '')
    .trim()
    .replace(/^http:\/\//i, 'https://');
}

function wrapBodyContent(body: HTMLElement): string {
  const attrs: string[] = [];
  const classes = ['custom-page-document', 'custom-page-html', 'custom-page-body'];

  Array.from(body.attributes).forEach((attr) => {
    if (attr.name === 'class') {
      classes.push(...String(attr.value).split(/\s+/).filter(Boolean));
      return;
    }
    attrs.push(`${attr.name}="${escapeHtmlAttribute(attr.value)}"`);
  });

  return `<div class="${Array.from(new Set(classes)).join(' ')}" ${attrs.join(' ')}>${body.innerHTML}</div>`;
}

function normalizeDocumentCss(cssText: string): string {
  const sanitized = sanitizeCustomPageCss(cssText);
  if (!sanitized) return '';

  return sanitized
    .replace(/:root\b/g, '.custom-page-body')
    .replace(/(^|[\s,{>+~])html(?=($|[\s.#:[,{>+~]))/gm, '$1.custom-page-html')
    .replace(/(^|[\s,{>+~])body(?=($|[\s.#:[,{>+~]))/gm, '$1.custom-page-body');
}

function escapeHtmlAttribute(value: string): string {
  return String(value).replace(/&/g, '&amp;').replace(/"/g, '&quot;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
}

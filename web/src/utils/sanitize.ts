import DOMPurify from 'dompurify';

export const ANNOUNCEMENT_ALLOWED_TAGS = ['b', 'i', 'em', 'strong', 'a', 'p', 'br', 'ul', 'li', 'code', 'pre'];
export const ANNOUNCEMENT_ALLOWED_ATTR = ['href', 'target', 'rel', 'class'];

export const INLINE_HTML_ALLOWED_TAGS = ['b', 'i', 'em', 'strong', 'code', 'br'];
export const INLINE_HTML_ALLOWED_ATTR: string[] = [];

let blankTargetHookRegistered = false;

export function ensureDomPurifyBlankTargetHook(): void {
  if (blankTargetHookRegistered) return;
  blankTargetHookRegistered = true;
  DOMPurify.addHook('afterSanitizeAttributes', (node) => {
    if (node.tagName === 'A') {
      const target = (node.getAttribute('target') || '').trim();
      if (target && target.toLowerCase() !== '_self') {
        const existing = (node.getAttribute('rel') || '').split(/\s+/).filter(Boolean);
        const next = new Set(existing);
        next.add('noopener');
        next.add('noreferrer');
        node.setAttribute('rel', Array.from(next).join(' '));
      }
    }
  });
}

export function sanitizeAnnouncementHtml(html: string | null | undefined): string {
  ensureDomPurifyBlankTargetHook();
  return DOMPurify.sanitize(html || '', {
    ALLOWED_TAGS: ANNOUNCEMENT_ALLOWED_TAGS,
    ALLOWED_ATTR: ANNOUNCEMENT_ALLOWED_ATTR,
  });
}

export function sanitizeInlineHtml(html: string | null | undefined): string {
  ensureDomPurifyBlankTargetHook();
  return DOMPurify.sanitize(html || '', {
    ALLOWED_TAGS: INLINE_HTML_ALLOWED_TAGS,
    ALLOWED_ATTR: INLINE_HTML_ALLOWED_ATTR,
  });
}

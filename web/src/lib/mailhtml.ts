import DOMPurify from 'dompurify';
import { escapeHtml } from './format';
import { setPlaceholder, showImage, type ImageState } from './placeholder';

/** Same test as desktop.IsHTML. */
export const isHtml = (s: string) =>
  /<\/?(html|head|body|div|p|br|span|table|tbody|tr|td|th|a|b|i|u|strong|em|ul|ol|li|h[1-6]|blockquote|img|font|center|pre|hr|style|meta)(\s[^>]*)?\/?>|<!doctype|<!--/i.test(s);

const linkify = (s: string) =>
  escapeHtml(s).replace(/https?:\/\/[^\s<>"']+[^\s<>"'.,;:!?)\]]/g, (u) => `<a href="${u}">${u}</a>`);

/** Plain text as HTML; an "On … wrote:" or first ">" line starts a foldable quote. */
export function plainToHtml(text: string): string {
  const lines = text.replace(/\r\n?/g, '\n').split('\n');
  const q = lines.findIndex((l) => /^\s*>/.test(l) || /^On .+wrote:\s*$/.test(l));
  const block = (ls: string[]) => `<div style="white-space:pre-wrap">${linkify(ls.join('\n'))}</div>`;
  if (q <= 0 || !lines.slice(0, q).join('').trim()) return block(lines);
  return block(lines.slice(0, q)) + `<div class="gmail_quote">${block(lines.slice(q))}</div>`;
}

const QUOTE_SELECTOR = 'blockquote, .gmail_quote, .yahoo_quoted, .moz-cite-prefix, #divRplyFwdMsg, #appendonsend';

function hasContentBefore(body: Element, el: Element): boolean {
  const range = body.ownerDocument.createRange();
  range.setStart(body, 0);
  range.setEndBefore(el);
  const frag = range.cloneContents();
  frag.querySelectorAll('style, script').forEach((n) => n.remove());
  return !!frag.textContent?.trim() || !!frag.querySelector('img');
}

/** Marks the first quoted block with data-quote so it can be folded. */
function markQuote(body: HTMLElement): boolean {
  const el = body.querySelector(QUOTE_SELECTOR);
  if (!el || !hasContentBefore(body, el)) return false;
  const nodes: Element[] = [el];
  if (el.id === 'divRplyFwdMsg' || el.id === 'appendonsend' || el.classList.contains('moz-cite-prefix')) {
    for (let n = el.nextElementSibling; n; n = n.nextElementSibling) nodes.push(n);
  }
  nodes.forEach((n) => n.setAttribute('data-quote', ''));
  return true;
}

export interface MailDoc { srcdoc: string; hasQuote: boolean; empty: boolean }

export interface MailColors { bg: string; fg: string; link: string }
export const mailColors = (theme: 'light' | 'dark'): MailColors =>
  theme === 'dark' ? { bg: '#2d2e30', fg: '#e3e3e3', link: '#5aa9ff' } : { bg: '#ffffff', fg: '#1c1c1e', link: '#0b57d0' };

export function sanitizeToBody(html: string): HTMLElement {
  return DOMPurify.sanitize(html, {
    WHOLE_DOCUMENT: true,
    RETURN_DOM: true,
    ADD_TAGS: ['style'],
    FORBID_TAGS: ['script', 'form', 'iframe', 'object', 'embed', 'base', 'meta', 'link', 'input', 'button', 'textarea', 'select', 'svg', 'math', 'video', 'audio', 'dialog'],
    FORBID_ATTR: ['ping', 'action', 'formaction', 'srcset', 'poster', 'autofocus', 'background'],
  }) as unknown as HTMLElement;
}

/** An image the server has cached; the only kind of remote image ever shown. */
const CACHED = /^\/api\/image\?k=[0-9a-f]{64}$/;

/**
 * Disables CSS that can fetch (url(), image-set(), @import), except url() of a
 * cached image. Escapes are decoded first so `u\72l(` is caught.
 */
function noCssFetch(css: string): string {
  const plain = css.replace(/\\(?:([0-9a-f]{1,6})\s?|([^\n]))/gi, (_m, hex, ch) =>
    hex ? String.fromCodePoint(Math.min(parseInt(hex, 16), 0x10ffff)) : ch);
  const fetching = /(url(?!\(\s*["']?\/api\/image\?k=[0-9a-f]{64}["']?\s*\))|src|image|image-set)\(|@import/gi;
  return plain.search(fetching) >= 0 ? plain.replace(fetching, 'blocked-') : css;
}

const isHidden = (el: Element | null): boolean =>
  !!el && (/display\s*:\s*none|visibility\s*:\s*hidden/i.test(el.getAttribute('style') ?? '') || isHidden(el.parentElement));

/**
 * Builds the sandboxed frame document for a message. Nothing remote loads: the
 * server has already pointed allowed images at its cache, and any other external
 * image shows a placeholder of its size. shown tells which were clicked before.
 */
export function buildMailDoc(html: string, opts: { theme: 'light' | 'dark'; foldQuote?: boolean; shown?: (k: string) => boolean }): MailDoc {
  const root = sanitizeToBody(html);
  const doc = root.ownerDocument;
  const body = root.querySelector('body') ?? (root as HTMLElement);

  root.querySelectorAll('img').forEach((img) => {
    const src = img.getAttribute('src')?.trim() ?? '';
    const tiny = ['width', 'height'].some((a) => /^[0-2](px)?$/.test(img.getAttribute(a) ?? img.style.getPropertyValue(a)));
    if (tiny || isHidden(img)) return img.remove();
    const state = img.getAttribute('data-noimg') as ImageState | null;
    const k = img.getAttribute('data-k') ?? '';
    if (state === 'click' && /^[0-9a-f]{64}$/.test(k) && opts.shown?.(k)) return showImage(img, k);
    if (state) return setPlaceholder(img, state);
    if (/^data:image\//i.test(src) || src.startsWith('/api/attachment') || CACHED.test(src)) return;
    if (/^(https?:)?\/\//i.test(src)) return setPlaceholder(img, 'quoted'); // never fetched by the browser
    img.replaceWith(doc.createTextNode(`[${img.getAttribute('alt') || 'image'}]`));
  });
  root.querySelectorAll('a, area').forEach((a) => {
    const href = a.getAttribute('href')?.trim() ?? '';
    if (/^(https?:|mailto:)/i.test(href) || href.startsWith('/api/attachment')) {
      a.setAttribute('target', '_blank');
      a.setAttribute('rel', 'noopener noreferrer');
    } else a.removeAttribute('href');
  });

  root.querySelectorAll('[style]').forEach((el) => el.setAttribute('style', noCssFetch(el.getAttribute('style')!)));
  root.querySelectorAll('style').forEach((el) => { el.textContent = noCssFetch(el.textContent ?? ''); });
  if (body.hasAttribute('style')) body.setAttribute('style', noCssFetch(body.getAttribute('style')!));

  const hasQuote = opts.foldQuote !== false && markQuote(body);
  const c = mailColors(opts.theme);
  const csp = "default-src 'none'; style-src 'unsafe-inline'; img-src 'self' data:";
  const styles = [...root.querySelectorAll('head style')].map((s) => s.outerHTML).join('');
  const attrs = [...body.attributes].map((a) => `${a.name}="${escapeHtml(a.value)}"`).join(' ');
  const srcdoc = `<!doctype html><html><head><meta http-equiv="Content-Security-Policy" content="${csp}">
<style>html,body{margin:0;padding:0;height:auto!important;min-height:0!important}
html{overflow-x:auto;overflow-y:hidden;background:${c.bg}}
body{font:14px/1.6 "Noto Sans",-apple-system,"Segoe UI",sans-serif;color:${c.fg};overflow-wrap:break-word;display:flow-root}
a{color:${c.link}}img{max-width:100%}img[data-noimg=click]{cursor:pointer}p{margin:0 0 .6em}
blockquote{margin:0 0 0 .8ex;border-left:1px solid #ccc;padding-left:1ex}
[data-quote]{border-left:1px solid #ccc;padding-left:8px;margin:7px 0 8px}
body.fold [data-quote]{display:none!important}</style>${styles}</head>
<body ${attrs}>${body.innerHTML}</body></html>`;
  const empty = !body.textContent?.trim() && !body.querySelector('img, table, hr');
  return { srcdoc: hasQuote ? srcdoc.replace(/<body ([^>]*)>/, (_m, a) => `<body ${addClass(a, 'fold')}>`) : srcdoc, hasQuote, empty };
}

const addClass = (attrs: string, cls: string) =>
  /\bclass="/.test(attrs) ? attrs.replace(/\bclass="/, `class="${cls} `) : `${attrs} class="${cls}"`;

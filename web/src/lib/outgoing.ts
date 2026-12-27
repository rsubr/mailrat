// Turns editor HTML into the Gmail-style structure of ui-spec 7.2, and splits
// stored bodies into the editable part and the quoted original.

export const QUOTE_STYLE = 'margin:0 0 0 0.8ex;border-left:1px solid #ccc;padding-left:1ex';

const parse = (html: string) => new DOMParser().parseFromString(`<body>${html}</body>`, 'text/html');

export function toGmailHtml(editorHtml: string): string {
  const doc = parse(editorHtml);
  const body = doc.body;
  body.querySelectorAll('p').forEach((p) => {
    const inLi = p.parentElement?.tagName === 'LI';
    if (inLi && p.parentElement!.firstElementChild === p) {
      p.replaceWith(...p.childNodes);
      return;
    }
    const div = doc.createElement('div');
    for (const a of [...p.attributes]) div.setAttribute(a.name, a.value);
    div.append(...p.childNodes);
    if (!div.childNodes.length || div.querySelector(':scope > br.ProseMirror-trailingBreak:only-child')) div.innerHTML = '<br>';
    p.replaceWith(div);
  });
  body.querySelectorAll('ul, ol').forEach((l) => l.setAttribute('style', 'margin-top:0;margin-bottom:0'));
  body.querySelectorAll('li').forEach((l) => l.setAttribute('style', 'margin-left:15px'));
  body.querySelectorAll('blockquote').forEach((q) => q.setAttribute('style', QUOTE_STYLE));
  return body.innerHTML;
}

/** Splits at the first div.gmail_quote: the editor gets the rest, the quote is kept verbatim. */
export function splitQuote(html: string): { body: string; quote: string } {
  const doc = parse(html);
  const q = doc.body.querySelector('div.gmail_quote');
  if (!q) return { body: doc.body.innerHTML, quote: '' };
  const quote: string[] = [q.outerHTML];
  // Anything after the quote (and after its ancestors) belongs with it.
  let node: Element | null = q;
  while (node && node !== doc.body) {
    let s = node.nextSibling;
    while (s) {
      const next: ChildNode | null = s.nextSibling;
      quote.push(s instanceof Element ? s.outerHTML : (s.textContent ?? ''));
      s.remove();
      s = next;
    }
    const parent: Element | null = node.parentElement;
    if (node === q) q.remove();
    node = parent;
  }
  return { body: doc.body.innerHTML, quote: quote.join('') };
}

export const joinQuote = (body: string, quote: string) => (quote ? body + quote : body);

/** Editor content for a fresh message: empty line, blank line, signature. */
export const withSignature = (body: string, signature: string) =>
  signature ? `${body || '<p></p>'}<p></p><div class="gmail_signature">${signature}</div>` : body || '<p></p>';

/** Normalises a link URL; null means it is not allowed. "" removes the link. */
export function cleanLink(raw: string): string | null {
  const s = raw.trim();
  if (!s) return '';
  if (/^(https?|mailto):/i.test(s)) return s;
  if (/^[^\s@/:]+@[^\s@/:]+\.[^\s@/:]+$/.test(s)) return 'mailto:' + s;
  if (/^[\w-]+(\.[\w-]+)+(:\d+)?([/?#]\S*)?$/.test(s)) return 'https://' + s;
  return null;
}

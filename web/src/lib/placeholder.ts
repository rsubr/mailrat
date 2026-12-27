/**
 * The picture shown in place of an external image that is not loaded. The img
 * element keeps its own attributes and styles; only its src is this SVG.
 */
export type ImageState = 'click' | 'loading' | 'insecure' | 'failed' | 'blocked' | 'blank' | 'quoted';

/** Full and short wording; the full one is also the tooltip. */
const TEXT: Record<ImageState, [string, string]> = {
  click: ['Click to load external image', 'Load image'],
  loading: ['Loading external image…', 'Loading…'],
  insecure: ['Image could not be loaded securely', 'Not secure'],
  failed: ['Image could not be loaded', 'Failed'],
  blocked: ['External image blocked', 'Blocked'],
  quoted: ['External image', 'Image'],
  blank: ['', ''],
};

export const imageLabel = (state: ImageState) => TEXT[state]?.[0] ?? TEXT.blocked[0];

/** The declared size in pixels, else a default; percentages are left to the element. */
export function intrinsicSize(img: HTMLImageElement): [number, number] {
  const px = (dim: 'width' | 'height') => {
    const v = /^\s*(\d+(?:\.\d+)?)\s*(px)?\s*$/.exec(img.style.getPropertyValue(dim) || img.getAttribute(dim) || '');
    return v ? Number(v[1]) : 0;
  };
  const w = px('width'), h = px('height');
  return [w || (h ? Math.min(h, 200) : 200), h || (w ? Math.min(w, 80) : 80)];
}

/**
 * size is the natural size, which decides the layout where none is declared;
 * box is the size on screen, in whose pixels the label is drawn.
 */
export function placeholderSrc(state: ImageState, size: [number, number], box: [number, number] = size): string {
  const [w, h] = box;
  const [full, short] = TEXT[state] ?? TEXT.blocked;
  const font = Math.min(12, h - 2);
  const fits = (s: string) => s.length * font * 0.58 <= w - 4;
  const label = font < 8 ? '' : fits(full) ? full : fits(short) ? short : fits('↓') ? (state === 'click' ? '↓' : '×') : '';
  const body = state === 'blank' ? '' :
    `<rect x="0.5" y="0.5" width="${Math.max(w - 1, 0)}" height="${Math.max(h - 1, 0)}" fill="#808080" fill-opacity="0.12" stroke="#808080" stroke-dasharray="4 3"/>` +
    (label ? `<text x="${w / 2}" y="${h / 2}" text-anchor="middle" dominant-baseline="central" font-family="sans-serif" font-size="${font}" fill="#808080">${label}</text>` : '');
  return 'data:image/svg+xml,' + encodeURIComponent(
    `<svg xmlns="http://www.w3.org/2000/svg" width="${size[0]}" height="${size[1]}" viewBox="0 0 ${w} ${h}" preserveAspectRatio="none">${body}</svg>`);
}

/** Puts an img element in a state; data-size remembers its natural size. */
export function setPlaceholder(img: HTMLImageElement, state: ImageState) {
  if (!img.hasAttribute('data-size')) {
    img.setAttribute('data-size', intrinsicSize(img).join('x'));
    img.setAttribute('data-title', img.getAttribute('title') ?? '');
  }
  img.setAttribute('data-noimg', state);
  if (state !== 'click') img.removeAttribute('data-k');
  if (state === 'click') { img.setAttribute('tabindex', '0'); img.setAttribute('role', 'button'); }
  else { img.removeAttribute('tabindex'); img.removeAttribute('role'); }
  if (state !== 'blank') img.setAttribute('title', imageLabel(state));
  paint(img);
}

/** Redraws the label to fit the size the element actually has. */
export function paint(img: HTMLImageElement) {
  const size = img.getAttribute('data-size')!.split('x').map(Number) as [number, number];
  const box: [number, number] = img.width && img.height ? [img.width, img.height] : size;
  const src = placeholderSrc(img.getAttribute('data-noimg') as ImageState, size, box);
  if (img.getAttribute('src') !== src) img.setAttribute('src', src);
}

export function showImage(img: HTMLImageElement, k: string) {
  const title = img.getAttribute('data-title');
  if (title) img.setAttribute('title', title);
  else img.removeAttribute('title');
  for (const a of ['data-noimg', 'data-k', 'data-size', 'data-title', 'tabindex', 'role']) img.removeAttribute(a);
  img.setAttribute('src', `/api/image?k=${k}`);
}

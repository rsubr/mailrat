import { useEffect, useRef } from 'react';
import { openMenu } from '../../ui-state';
import { handleKey } from '../../keyboard';
import { paint, setPlaceholder, showImage, type ImageState } from '../../lib/placeholder';

/** Has the server fetch one external image; resolves to the state to show. */
export type LoadImage = (k: string) => Promise<ImageState | 'ok'>;

/**
 * A mail body in a sandboxed iframe: no scripts (never add allow-scripts).
 * allow-same-origin lets the parent measure it, forward keys and fold quotes.
 */
export function MailFrame({ srcdoc, folded, title, keys = true, onReady, loadImage }: { srcdoc: string; folded?: boolean; title: string; keys?: boolean; onReady?: () => void; loadImage?: LoadImage }) {
  const ref = useRef<HTMLIFrameElement>(null);
  const cleanup = useRef<() => void>(undefined);
  const resize = () => {
    const f = ref.current, body = f?.contentDocument?.body;
    if (!f || !body) return;
    const root = f.contentDocument!.documentElement;
    body.querySelectorAll<HTMLImageElement>('img[data-size]').forEach(paint);
    const scrollbar = root.scrollWidth > root.clientWidth ? 16 : 0;
    f.style.height = Math.ceil(Math.max(body.scrollHeight, body.getBoundingClientRect().height)) + scrollbar + 'px';
  };
  const applyFold = () => {
    const body = ref.current?.contentDocument?.body;
    if (body && folded !== undefined) { body.classList.toggle('fold', folded); resize(); }
  };
  useEffect(applyFold, [folded]);
  useEffect(() => () => cleanup.current?.(), []);
  // A stalled image must not keep the message off screen for ever.
  useEffect(() => {
    if (!onReady) return;
    const t = setTimeout(onReady, 8000);
    return () => clearTimeout(t);
  }, []);

  const onLoad = () => {
    cleanup.current?.();
    const f = ref.current!, doc = f.contentDocument;
    if (!doc?.body) return;
    applyFold();
    resize();
    onReady?.(); // load has waited for the images, so the height is final
    const ro = new ResizeObserver(resize);
    ro.observe(doc.body);
    ro.observe(f.parentElement!);
    doc.addEventListener('load', resize, true); // images
    // A placeholder never follows the link around it. The listeners are the
    // parent's, so the frame still runs no script of its own.
    const activate = (e: Event) => {
      const img = (e.target as Element).closest<HTMLImageElement>('img[data-noimg]');
      if (!img || img.getAttribute('data-noimg') === 'blank') return;
      const key = e.type === 'keydown' ? (e as KeyboardEvent).key : '';
      if (e.type === 'keydown' && key !== 'Enter' && key !== ' ') return;
      e.preventDefault();
      e.stopImmediatePropagation();
      const k = img.getAttribute('data-k');
      if (e.type === 'auxclick' || img.getAttribute('data-noimg') !== 'click' || !k || !loadImage) return;
      const same = [...doc.querySelectorAll<HTMLImageElement>(`img[data-k="${CSS.escape(k)}"]`)];
      same.forEach((i) => { setPlaceholder(i, 'loading'); i.setAttribute('data-k', k); });
      loadImage(k).catch(() => 'click' as const).then((state) => {
        same.forEach((i) => {
          if (state === 'ok') return showImage(i, k);
          if (state === 'click') i.setAttribute('data-k', k);
          setPlaceholder(i, state);
        });
      });
    };
    doc.addEventListener('click', activate, true);
    doc.addEventListener('auxclick', activate, true);
    doc.addEventListener('keydown', activate, true);
    // A cached image evicted since the body was made can be asked for again.
    const lost = (img: Element) => {
      const k = /^\/api\/image\?k=([0-9a-f]{64})$/.exec(img.getAttribute('src') ?? '')?.[1];
      if (!k) return;
      img.setAttribute('data-k', k);
      setPlaceholder(img as HTMLImageElement, 'click');
    };
    doc.addEventListener('error', (e) => lost(e.target as Element), true);
    doc.querySelectorAll('img').forEach((i) => i.complete && !i.naturalWidth && lost(i));
    if (keys) doc.addEventListener('keydown', handleKey);
    doc.addEventListener('contextmenu', (e) => {
      if ((e.target as Element).closest('a[href], img')) return; // keep the browser's link and image menus
      e.preventDefault();
      const r = f.getBoundingClientRect();
      const sel = doc.getSelection();
      openMenu({ x: r.left + e.clientX, y: r.top + e.clientY }, [
        { label: 'Copy', disabled: !sel || sel.isCollapsed, onClick: () => doc.execCommand('copy') },
        { label: 'Select All', onClick: () => { f.contentWindow!.focus(); doc.getSelection()!.selectAllChildren(doc.body); } },
      ]);
    });
    cleanup.current = () => ro.disconnect();
  };
  return (
    <iframe ref={ref} className="mailframe" title={title} srcDoc={srcdoc} onLoad={onLoad}
      sandbox="allow-same-origin allow-popups allow-popups-to-escape-sandbox" />
  );
}

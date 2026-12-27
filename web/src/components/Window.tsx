import { useEffect, useRef, useState, type ReactNode } from 'react';
import { ui, raiseWindow, modalOpen } from '../ui-state';

/** An in-app, draggable, non-modal window for compose, settings and contacts. */
export function Window({ id, title, width, height, onClose, children, escCloses, offset = 0 }: {
  id: string; title: string; width: number; height: number; onClose: () => void; children: ReactNode; escCloses?: boolean; offset?: number;
}) {
  const order = ui.use((s) => s.windowOrder.indexOf(id));
  const [pos, setPos] = useState(() => ({
    x: Math.max(0, (innerWidth - width) / 2 + offset * 28), y: Math.max(0, (innerHeight - height - 30) / 2 + offset * 28),
  }));
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    raiseWindow(id);
    if (!ref.current!.contains(document.activeElement)) ref.current!.focus();
  }, [id]);
  const drag = (e: React.MouseEvent) => {
    if ((e.target as Element).closest('button')) return;
    e.preventDefault();
    const dx = e.clientX - pos.x, dy = e.clientY - pos.y;
    const move = (m: MouseEvent) => setPos({ x: Math.max(80 - width, Math.min(m.clientX - dx, innerWidth - 80)), y: Math.max(0, Math.min(m.clientY - dy, innerHeight - 30)) });
    const up = () => { removeEventListener('mousemove', move); removeEventListener('mouseup', up); };
    addEventListener('mousemove', move);
    addEventListener('mouseup', up);
  };
  return (
    <div ref={ref} className="win" data-win={id} data-esc={escCloses || undefined} role="dialog" aria-label={title} tabIndex={-1}
      style={{ left: pos.x, top: pos.y, width, height: height + 30, zIndex: 20 + order }} onMouseDown={() => raiseWindow(id)}
      onKeyDown={(e) => {
        if (e.key === 'Escape' && escCloses && !e.defaultPrevented && !modalOpen()) { e.preventDefault(); e.stopPropagation(); onClose(); }
      }}>
      <div className="win-title" onMouseDown={drag}>
        <span>{title}</span>
        <button type="button" className="win-close" aria-label="Close window" onClick={onClose}>×</button>
      </div>
      <div className="win-body">{children}</div>
    </div>
  );
}

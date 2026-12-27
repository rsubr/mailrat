import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import { iconPaths, type IconName } from './icons';
import { avatarColor, initials } from '../lib/format';
import { ui, closeDialog, closeMenu, type DialogSpec, type MenuItem } from '../ui-state';

export function Icon({ name, size = 20, color, className }: { name: IconName; size?: number; color?: string; className?: string }) {
  return (
    <svg className={className} width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.6"
      strokeLinecap="round" strokeLinejoin="round" style={color ? { color } : undefined} aria-hidden="true"
      dangerouslySetInnerHTML={{ __html: iconPaths[name] }} />
  );
}

/** Buttons must not take focus from the list or the editor when clicked. */
export const noFocus = (e: React.MouseEvent) => e.preventDefault();

export function IconButton({ icon, tip, onClick, disabled, color, className = '', spin }: {
  icon: IconName; tip: string; onClick: (e: React.MouseEvent<HTMLButtonElement>) => void;
  disabled?: boolean; color?: string; className?: string; spin?: boolean;
}) {
  return (
    <button type="button" className={'iconbtn ' + className} data-tip={tip} aria-label={tip} disabled={disabled} onMouseDown={noFocus} onClick={onClick}>
      <Icon name={icon} color={color} className={spin ? 'spin' : undefined} />
    </button>
  );
}

export function Avatar({ seed, label, size }: { seed: string; label: string; size: number }) {
  return (
    <span className="avatar" style={{ width: size, height: size, fontSize: size * 0.38, background: avatarColor(seed) }}>
      {initials(label)}
    </span>
  );
}

export function Check({ checked, onClick, label }: { checked: boolean; onClick: (e: React.MouseEvent) => void; label: string }) {
  return <input type="checkbox" className="check" aria-label={label} checked={checked} onChange={() => {}} onClick={(e) => { e.stopPropagation(); onClick(e); }} />;
}

export function Tooltip() {
  const [tip, setTip] = useState<{ text: string; rect: DOMRect } | null>(null);
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    let timer = 0, current: Element | null = null;
    const hide = () => { clearTimeout(timer); current = null; setTip(null); };
    const over = (e: MouseEvent) => {
      const el = (e.target as Element).closest?.('[data-tip]') ?? null;
      if (el === current) return;
      hide();
      current = el;
      if (el) timer = window.setTimeout(() => el.isConnected && setTip({ text: el.getAttribute('data-tip')!, rect: el.getBoundingClientRect() }), 500);
    };
    const down = () => { clearTimeout(timer); setTip(null); };
    document.addEventListener('mouseover', over);
    document.addEventListener('mousedown', down, true);
    return () => { hide(); document.removeEventListener('mouseover', over); document.removeEventListener('mousedown', down, true); };
  }, []);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el || !tip) return;
    const { rect } = tip, h = el.offsetHeight, w = el.offsetWidth;
    el.style.top = (rect.bottom + 4 + h <= innerHeight ? rect.bottom + 4 : rect.top - h - 4) + 'px';
    el.style.left = Math.max(4, Math.min(rect.left, innerWidth - w - 4)) + 'px';
  }, [tip]);
  return tip && <div ref={ref} className="tooltip">{tip.text}</div>;
}

function DialogView({ d }: { d: DialogSpec }) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const el = ref.current!;
    if (!el.contains(document.activeElement)) (el.querySelector<HTMLElement>('[autofocus], input[type=text], .btn.primary') ?? el).focus();
  }, []);
  return (
    <div className="overlay">
      <div ref={ref} className="dialog" role="dialog" aria-label={d.title} tabIndex={-1} style={{ width: d.width ?? 420, height: d.height }}>
        <div className="dialog-title">{d.title}</div>
        {d.render(() => closeDialog(d.id))}
      </div>
    </div>
  );
}

export const Dialogs = () => <>{ui.use((s) => s.dialogs).map((d) => <DialogView key={d.id} d={d} />)}</>;

export function Buttons({ children }: { children: ReactNode }) {
  return <div className="dialog-buttons">{children}</div>;
}

export function ContextMenu() {
  const menu = ui.use((s) => s.menu);
  const ref = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el || !menu) return;
    el.style.left = Math.max(4, Math.min(menu.x, innerWidth - el.offsetWidth - 4)) + 'px';
    el.style.top = Math.max(4, Math.min(menu.y, innerHeight - el.offsetHeight - 4)) + 'px';
  }, [menu]);
  if (!menu) return null;
  const pick = (it: MenuItem) => { closeMenu(); it.onClick?.(); };
  return (
    <div className="menu-backdrop" onMouseDown={(e) => { e.preventDefault(); closeMenu(); }} onContextMenu={(e) => { e.preventDefault(); closeMenu(); }}>
      <div ref={ref} className="menu" role="menu" onMouseDown={(e) => { e.preventDefault(); e.stopPropagation(); }}>
        {menu.items.map((it, i) =>
          it.separator ? <div key={i} className="menu-sep" /> : (
            <button type="button" role="menuitem" key={i} className="menu-item" disabled={it.disabled} onClick={() => pick(it)}>
              <span className="menu-mark">{it.checked ? '✓' : ''}</span>
              {it.swatch && <span className="swatch" style={{ background: it.swatch }} />}
              {it.label}
            </button>
          ))}
      </div>
    </div>
  );
}

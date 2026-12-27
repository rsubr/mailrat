import { useEffect, useRef, useState } from 'react';
import { app } from '../../app';
import { bareAddress, displayName, shortName, splitAddrs } from '../../lib/format';
import type { Message } from '../../api/types';

const full = (a: string) => {
  const name = displayName(a), email = bareAddress(a);
  return name === email || !a.includes('<') ? email : `${name} <${email}>`;
};

/** Gmail's "to me, Alice cc: Bob" line, with a details card behind the arrow. */
export function Recipients({ m }: { m: Message }) {
  const own = app.use((s) => s.accounts?.find((a) => a.ID === m.AccountID)?.Email ?? '');
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return;
    const close = () => setOpen(false);
    const down = (e: MouseEvent) => { if (!ref.current?.contains(e.target as Node)) close(); };
    const key = (e: KeyboardEvent) => { if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); close(); } };
    document.addEventListener('mousedown', down);
    document.addEventListener('keydown', key, true);
    window.addEventListener('blur', close); // a click into the mail body's iframe
    return () => {
      document.removeEventListener('mousedown', down);
      document.removeEventListener('keydown', key, true);
      window.removeEventListener('blur', close);
    };
  }, [open]);

  const [to, cc, bcc, replyTo] = [m.ToAddr, m.CcAddr, m.BccAddr, m.ReplyTo].map((s) => splitAddrs(s ?? ''));
  const names = (l: string[]) => l.map((a) => shortName(a, own)).join(', ');
  const rows: [string, string[]][] = [
    ['from', [full(m.FromAddr)]], ['reply-to', replyTo.map(full)], ['to', to.map(full)], ['cc', cc.map(full)], ['bcc', bcc.map(full)],
    ['date', [m.Date ? new Date(m.Date).toLocaleString(undefined, { dateStyle: 'full', timeStyle: 'short' }) : '']],
    ['subject', [m.Subject]],
  ];
  return (
    <div ref={ref} className="rcpt" onClick={(e) => e.stopPropagation()}>
      <div className="rcpt-line">
        {(to.length > 0 || (!cc.length && !bcc.length)) && <span className="rcpt-to"><span className="rcpt-label">to:</span> {names(to)}</span>}
        {cc.length > 0 && <span className="rcpt-cc"><span className="rcpt-label">cc:</span> {names(cc)}</span>}
        {bcc.length > 0 && <span className="rcpt-bcc"><span className="rcpt-label">bcc:</span> {names(bcc)}</span>}
      </div>
      <button type="button" className="rcpt-toggle" aria-label="Show details" aria-expanded={open} onClick={() => setOpen(!open)}>▾</button>
      {open && (
        <dl className="rcpt-card">
          {rows.filter(([, v]) => v.some(Boolean)).map(([label, v]) => (
            <div key={label} style={{ display: 'contents' }}>
              <dt>{label}:</dt>
              <dd>{v.map((a, i) => <div key={i}>{a}</div>)}</dd>
            </div>
          ))}
        </dl>
      )}
    </div>
  );
}

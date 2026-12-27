import { useRef, useState, type ReactNode } from 'react';
import { api } from '../../api/client';
import type { Contact } from '../../api/types';
import { displayName, splitAddrs } from '../../lib/format';
import { logClientError } from '../../app';

export type RecipientValue = { chips: string[]; text: string };
export const toValue = (s: string): RecipientValue => ({ chips: splitAddrs(s), text: '' });
export const fromValue = (v: RecipientValue) => [...v.chips, v.text.trim()].filter(Boolean).join(', ');

export function formatContact(c: Contact): string {
  if (!c.Name || c.Name === c.Email) return c.Email;
  const name = /[()<>[\]:;@\\,."]/.test(c.Name) ? `"${c.Name.replace(/["\\]/g, '\\$&')}"` : c.Name;
  return `${name} <${c.Email}>`;
}

const FIELDS = ['To', 'Cc', 'Bcc'] as const;
export type Field = (typeof FIELDS)[number];

/** To, Cc and Bcc as chip inputs; suggestions are listed inline under the form. */
export function Recipients({ accountId, values, onChange, children }: {
  accountId: string; values: Record<Field, RecipientValue>; onChange: (f: Field, v: RecipientValue) => void; children: ReactNode;
}) {
  const [sugg, setSugg] = useState<{ field: Field; items: Contact[]; index: number } | null>(null);
  const gen = useRef(0);
  const close = () => { gen.current++; setSugg(null); };
  const search = async (field: Field, token: string) => {
    const n = ++gen.current;
    if (!token.trim()) return setSugg(null);
    try {
      const items = await api.searchContacts(accountId, token.trim(), 8);
      if (n === gen.current) setSugg(items.length ? { field, items, index: 0 } : null);
    } catch (e) { logClientError(`contact search: ${(e as Error).message}`); }
  };
  const accept = (field: Field, c: Contact) => {
    onChange(field, { chips: [...values[field].chips, formatContact(c)], text: '' });
    close();
  };
  const input = (field: Field, text: string) => {
    const v = values[field];
    const parts = splitAddrs(text);
    const open = (text.match(/"/g)?.length ?? 0) % 2 === 1;
    if (!open && /[,;]\s*$/.test(text)) {
      onChange(field, { chips: [...v.chips, ...splitAddrs(text.replace(/[,;]\s*$/, ''))], text: '' });
      return close();
    }
    if (parts.length > 1) {
      const rest = parts.pop()!;
      onChange(field, { chips: [...v.chips, ...parts], text: rest });
      return search(field, rest);
    }
    onChange(field, { chips: v.chips, text });
    search(field, text);
  };
  const keyDown = (field: Field, e: React.KeyboardEvent<HTMLInputElement>) => {
    const v = values[field];
    if (sugg?.field === field) {
      const n = sugg.items.length;
      if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
        e.preventDefault();
        return setSugg({ ...sugg, index: (sugg.index + (e.key === 'ArrowDown' ? 1 : n - 1)) % n });
      }
      if ((e.key === 'Enter' && !e.ctrlKey && !e.metaKey) || (e.key === 'Tab' && !e.shiftKey)) { e.preventDefault(); return accept(field, sugg.items[sugg.index]); }
      if (e.key === 'Escape') { e.preventDefault(); return close(); }
    }
    if (e.key === 'Backspace' && !v.text && v.chips.length) onChange(field, { chips: v.chips.slice(0, -1), text: '' });
  };
  return (
    <>
      {FIELDS.map((f) => (
        <div className="cfield" key={f}>
          <label>{f}</label>
          <div className="chips-input" onClick={(e) => e.currentTarget.querySelector('input')!.focus()}>
            {values[f].chips.map((c, i) => (
              <span className="rchip" key={i + c} title={c}>
                {displayName(c)}
                <button type="button" tabIndex={-1} aria-label={`Remove ${c}`}
                  onClick={() => onChange(f, { ...values[f], chips: values[f].chips.filter((_, j) => j !== i) })}>×</button>
              </span>
            ))}
            <input type="text" data-recipient={f} aria-label={f} autoComplete="off" placeholder={values[f].chips.length ? '' : f} value={values[f].text}
              onChange={(e) => input(f, e.target.value)} onKeyDown={(e) => keyDown(f, e)}
              onBlur={() => {
                close();
                const v = values[f];
                if (v.text.trim()) onChange(f, { chips: [...v.chips, ...splitAddrs(v.text)], text: '' });
              }} />
          </div>
        </div>
      ))}
      {children}
      {sugg && (
        <div className="suggestions" role="listbox">
          {sugg.items.map((c, i) => (
            <button type="button" role="option" aria-selected={i === sugg.index} key={c.Email + i} tabIndex={-1}
              onMouseDown={(e) => { e.preventDefault(); accept(sugg.field, c); }}>
              {c.Name ? `${c.Name} <${c.Email}>` : c.Email}
            </button>
          ))}
        </div>
      )}
    </>
  );
}

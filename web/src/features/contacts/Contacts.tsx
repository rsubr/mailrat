import { useEffect, useState } from 'react';
import { app, compose, UNIFIED } from '../../app';
import { api } from '../../api/client';
import type { Contact } from '../../api/types';
import { confirmDialog, showError, ui } from '../../ui-state';
import { Window } from '../../components/Window';
import { Avatar, Check, Icon } from '../../components/ui';

const key = (c: Contact) => c.ID ? c.AccountID + '|' + c.ID : 'other|' + c.Email.toLowerCase();
type Form = { ID: string; AccountID: string; Name: string; Email: string; Phone: string };

export function Contacts({ accountId }: { accountId: string }) {
  const accounts = app.use((s) => s.accounts) ?? [];
  const [saved, setSaved] = useState<Contact[]>([]);
  const [frequent, setFrequent] = useState<Contact[]>([]);
  const [q, setQ] = useState('');
  const [ticked, setTicked] = useState<Set<string>>(new Set());
  const [sel, setSel] = useState<Contact | null>(null);
  const [form, setForm] = useState<Form | null>(null);
  const [error, setError] = useState('');

  const load = async () => {
    try {
      const [a, b] = await Promise.all([api.contacts(accountId), api.frequent(accountId, 200)]);
      setSaved(a);
      setFrequent(b);
      setTicked((t) => new Set([...t].filter((k) => a.some((c) => key(c) === k))));
      setSel((s) => (s ? [...a, ...b].find((c) => key(c) === key(s)) ?? null : null));
    } catch (e) { showError(e); }
  };
  useEffect(() => { load(); }, [accountId]);

  const byEmail = new Map(saved.map((c) => [c.Email.toLowerCase(), c]));
  const sections: [string, Contact[]][] = [];
  const needle = q.trim().toLowerCase();
  const others = frequent.filter((c) => !byEmail.has(c.Email.toLowerCase()));
  if (needle) {
    sections.push(['', [...saved, ...others].filter((c) => [c.Name, c.Email, c.Phone].some((v) => v?.toLowerCase().includes(needle)))]);
  } else {
    sections.push(['Frequently contacted', frequent.flatMap((c) => byEmail.get(c.Email.toLowerCase()) ?? []).slice(0, 8)]);
    sections.push([`Contacts (${saved.length})`, saved]);
    sections.push(['Other contacts', others]);
  }

  const remove = (list: Contact[], text: string) => confirmDialog('Delete', text, async () => {
    try { for (const c of list) await api.deleteContact(c.AccountID, c.ID); } catch (e) { showError(e); }
    setSel(null);
    load();
  });
  const newForm = (c?: Contact): Form => ({
    ID: c?.ID ?? '', AccountID: c?.AccountID || (accountId !== UNIFIED ? accountId : accounts[0]?.ID ?? ''),
    Name: c?.Name ?? '', Email: c?.Email ?? '', Phone: c?.Phone ?? '',
  });
  const edit = (f: Form) => { setError(''); setForm(f); };
  const save = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!form!.Email.trim()) return setError("enter the contact's email address");
    try {
      const c = await api.saveContact({ ...form!, Email: form!.Email.trim() });
      setForm(null);
      setSel(c);
      load();
    } catch (err) { setError((err as Error).message); }
  };
  const field = (name: 'Name' | 'Email' | 'Phone') => (
    <div className="field">
      <label htmlFor={'c-' + name}>{name}</label>
      <input id={'c-' + name} type="text" autoFocus={name === 'Name'} value={form![name]} onChange={(e) => setForm({ ...form!, [name]: e.target.value })} />
    </div>
  );

  return (
    <Window id="contacts" title={ui.get().contacts?.title ?? 'Contacts'} width={960} height={620} escCloses onClose={() => ui.set({ contacts: null })}>
      <div className="contacts">
        <div className="contact-list">
          <div className="contact-top">
            <input type="text" placeholder="Search contacts" aria-label="Search contacts" autoFocus value={q} onChange={(e) => setQ(e.target.value)} />
            {ticked.size > 0 && (
              <button type="button" className="btn danger" onClick={() => {
                const list = saved.filter((c) => ticked.has(key(c)));
                remove(list, `Delete ${list.length} contact(s)?`);
              }}>Delete ({ticked.size})</button>
            )}
            <button type="button" className="btn primary" onClick={() => edit(newForm())}><Icon name="person" size={18} />Create contact</button>
          </div>
          <div className="contact-rows">
            {needle && !sections[0][1].length && <div className="empty">No contacts match</div>}
            {sections.map(([title, list]) => list.length > 0 && (
              <div key={title}>
                {title && <div className="contact-head">{title}</div>}
                {list.map((c) => (
                  <div key={key(c)} className={'contact-row' + (sel && key(sel) === key(c) ? ' active' : '')}
                    onClick={() => { setSel(c); setForm(null); }}>
                    {c.ID
                      ? <Check label={`Select ${c.Name || c.Email}`} checked={ticked.has(key(c))} onClick={() => {
                          const n = new Set(ticked);
                          n.has(key(c)) ? n.delete(key(c)) : n.add(key(c));
                          setTicked(n);
                        }} />
                      : <span className="check-space" />}
                    <Avatar seed={c.Email} label={c.Name || c.Email} size={28} />
                    <span>{c.Name || c.Email}</span><span>{c.Email}</span><span>{c.Phone}</span>
                  </div>
                ))}
              </div>
            ))}
          </div>
        </div>
        <div className="contact-detail">
          {form ? (
            <form onSubmit={save}>
              <h3>{form.ID ? 'Edit contact' : 'Create contact'}</h3>
              {!form.ID && accounts.length > 1 && (
                <div className="field">
                  <label htmlFor="c-acct">Save to</label>
                  <select id="c-acct" value={form.AccountID} onChange={(e) => setForm({ ...form, AccountID: e.target.value })}>
                    {accounts.map((a) => <option key={a.ID} value={a.ID}>{a.Email}</option>)}
                  </select>
                </div>
              )}
              {field('Name')}{field('Email')}{field('Phone')}
              {error && <div className="field-error">{error}</div>}
              <div className="row-buttons end">
                <button type="button" className="btn" onClick={() => setForm(null)}>Cancel</button>
                <button type="submit" className="btn primary">Save</button>
              </div>
            </form>
          ) : sel ? (
            <>
              <div className="contact-name"><Avatar seed={sel.Email} label={sel.Name || sel.Email} size={72} /><span>{sel.Name || sel.Email}</span></div>
              <p>{sel.Email}</p>
              <p>{sel.Phone}</p>
              <div className="row-buttons">
                <button type="button" className="btn" onClick={() => compose({ To: sel.Name ? `${/[",<>@;:]/.test(sel.Name) ? `"${sel.Name.replace(/"/g, '\\"')}"` : sel.Name} <${sel.Email}>` : sel.Email })}>
                  <Icon name="compose" size={18} />Send email
                </button>
                {sel.ID ? (
                  <>
                    <button type="button" className="btn" onClick={() => edit(newForm(sel))}>Edit</button>
                    <button type="button" className="btn" onClick={() => remove([sel], `Delete ${sel.Name || sel.Email}?`)}>Delete</button>
                  </>
                ) : null}
              </div>
              {!sel.ID && (
                <>
                  <p className="hint">Not in your contacts yet</p>
                  <button type="button" className="btn" onClick={() => edit(newForm(sel))}>Add to contacts</button>
                </>
              )}
            </>
          ) : <div className="empty">Select a contact</div>}
        </div>
      </div>
    </Window>
  );
}

import { useEffect, useState } from 'react';
import { app, checkedThreads, labelThreads, logClientError, clientErrors, oneAccount, selectLabel, loadLabels } from '../app';
import { api } from '../api/client';
import type { APIErrorEntry, Label, Thread } from '../api/types';
import { openDialog, showError } from '../ui-state';
import { Buttons } from '../components/ui';
import { mailboxes, userLabels } from '../lib/labels';
import { logDate } from '../lib/format';
import { isMac } from '../lib/platform';

// ── Go to label ─────────────────────────────────────────────────────────────
function GoToLabel({ close }: { close: () => void }) {
  const [q, setQ] = useState('');
  const { favorites, user } = mailboxes(app.get().labels);
  const all = [{ ID: 'INBOX', Name: 'Inbox' } as Label, ...favorites, ...user];
  const matches = all.filter((l) => l.Name.toLowerCase().includes(q.trim().toLowerCase())).slice(0, 8);
  const pick = (l: Label) => { close(); selectLabel(l.ID); };
  return (
    <form onSubmit={(e) => { e.preventDefault(); if (matches[0]) pick(matches[0]); }} className="dialog-form">
      <input type="text" autoFocus placeholder="Go to label…" value={q} onChange={(e) => setQ(e.target.value)} />
      <div className="pick-list">{matches.map((l) => <button type="button" key={l.ID} className="pick" onClick={() => pick(l)}>{l.Name}</button>)}</div>
      <Buttons><button type="button" className="btn" onClick={close}>Cancel</button></Buttons>
    </form>
  );
}
export const goToLabel = () => openDialog({ title: 'Go to label', width: 360, height: 380, render: (close) => <GoToLabel close={close} /> });

// ── Label as ────────────────────────────────────────────────────────────────
function LabelAs({ close, targets, labels: initial, have }: { close: () => void; targets: Thread[]; labels: Label[]; have: Set<string> }) {
  const [labels, setLabels] = useState(initial);
  const [want, setWant] = useState(have);
  const [q, setQ] = useState('');
  const name = q.trim(), needle = name.toLowerCase();
  const shown = labels.filter((l) => l.Name.toLowerCase().includes(needle));
  const exact = labels.some((l) => l.Name.toLowerCase() === needle);
  const tick = (id: string, on: boolean) => setWant((w) => { const n = new Set(w); on ? n.add(id) : n.delete(id); return n; });
  const apply = (w: Set<string>) => {
    close();
    const changes: [string, boolean][] = labels.filter((l) => w.has(l.ID) !== have.has(l.ID)).map((l) => [l.ID, w.has(l.ID)]);
    if (changes.length) labelThreads(targets, changes);
  };
  const create = async () => {
    try {
      const l = await api.createLabel(targets[0].AccountID, name);
      setLabels((x) => [...x, l]);
      tick(l.ID, true);
      setQ('');
      loadLabels();
    } catch (e) { showError(e); }
  };
  return (
    <form className="dialog-form" onSubmit={(e) => { e.preventDefault(); apply(shown.length === 1 ? new Set(want).add(shown[0].ID) : want); }}>
      <input type="text" autoFocus placeholder="Label as…" value={q} onChange={(e) => setQ(e.target.value)} />
      <div className="pick-list grow">
        {shown.map((l) => (
          <label key={l.ID} className="pick"><input type="checkbox" className="check" checked={want.has(l.ID)} onChange={(e) => tick(l.ID, e.target.checked)} />{l.Name}</label>
        ))}
        {name && !exact && <button type="button" className="pick" onClick={create}>Create "{name}"</button>}
      </div>
      <Buttons>
        <button type="button" className="btn" onClick={close}>Cancel</button>
        <button type="submit" className="btn primary">Apply</button>
      </Buttons>
    </form>
  );
}
export async function labelPicker(open: Thread[]) {
  // The picker prefers ticked rows, also from the reader toolbar.
  const targets = checkedThreads().length ? checkedThreads() : open;
  if (!targets.length || !oneAccount(targets)) return;
  try {
    const labels = userLabels(await api.labels(targets[0].AccountID));
    // A label only some targets carry starts unticked and untouched.
    const have = new Set(targets[0].LabelIDs.filter((id) => targets.every((t) => t.LabelIDs.includes(id))));
    openDialog({ title: 'Label as', width: 360, height: 420, render: (close) => <LabelAs close={close} targets={targets} labels={labels} have={have} /> });
  } catch (e) { showError(e); }
}

// ── Error log ───────────────────────────────────────────────────────────────
function ErrorLog({ close }: { close: () => void }) {
  const [entries, setEntries] = useState<APIErrorEntry[] | null>(null);
  useEffect(() => {
    api.errors().catch((e) => (logClientError(`could not load errors: ${e.message}`), []))
      .then((server) => setEntries([...server, ...clientErrors].sort((a, b) => b.Timestamp - a.Timestamp)));
  }, []);
  const clear = async () => {
    try { await api.clearErrors(); } catch (e) { return showError(e); }
    clientErrors.length = 0;
    app.set({ errCount: 0 });
    setEntries([]);
  };
  return (
    <>
      <pre className="errlog">{entries === null ? 'Loading…' : entries.length ? entries.map((e) => `${logDate(e.Timestamp)}  ${e.Message}`).join('\n') : 'No errors.'}</pre>
      <Buttons>
        <button type="button" className="btn" onClick={clear}>Clear</button>
        <button type="button" className="btn primary" onClick={close}>Close</button>
      </Buttons>
    </>
  );
}
export const showErrorLog = () => openDialog({ title: 'Error Log', width: 560, height: 360, render: (close) => <ErrorLog close={close} /> });

// ── Keyboard shortcuts (verbatim from ui/shortcut.go:shortcutHelp) ──────────
export const shortcutHelp: [string, [string, string][]][] = [
  ['Navigation', [
    ['g then i', 'Go to Inbox'], ['g then s', 'Go to Starred'], ['g then t', 'Go to Sent Mail'],
    ['g then d', 'Go to Drafts'], ['g then a', 'Go to All Mail'], ['g then l', 'Go to label…'],
    ['Esc', 'Back to conversation list'], ['j', 'Next (older) conversation'], ['k', 'Previous (newer) conversation'],
    ['o  or  Enter', 'Open conversation / expand message'],
    ['n', 'Next message'], ['p', 'Previous message'],
    ['x', 'Select conversation'],
  ]],
  ['Actions', [
    ['c  or  d', 'Compose'], ['/', 'Search'], ['e  or  y', 'Archive / remove from view'],
    ['#', 'Move to Trash'], ['!', 'Report spam'], ['s', 'Star / unstar'], ['l', 'Label as…'],
    ['+  or  =', 'Mark important'], ['-', 'Mark not important'],
    ['r  or  Shift+r', 'Reply'], ['a  or  Shift+a', 'Reply all'], ['f  or  Shift+f', 'Forward'],
    ['Shift+i', 'Mark as read'], ['Shift+u  or  _', 'Mark as unread'],
    ['u', 'Check for new mail'], ['Shift+n', 'Check for new mail'],
    ['⌘Enter', 'Send (in a message window)'], ['⌘Shift+a', 'Attach files (in a message window)'],
    ['v', 'Switch mail between light and dark'],
    ['⌘r  /  ⌘Shift+r', 'Reply  /  reply all'], ['⌘Shift+f', 'Forward'],
    ['⌘Backspace', 'Move to Trash'], ['⌘,', 'Settings'],
    ['?', 'Show this list'],
  ]],
];
export const showShortcutHelp = () =>
  openDialog({
    title: 'Keyboard shortcuts', width: 520, height: 560,
    render: (close) => (
      <>
        <div className="help">
          {shortcutHelp.map(([title, rows]) => (
            <section key={title}>
              <b>{title}</b>
              {rows.map(([k, v]) => <div key={k} className="help-row"><kbd>{k.replace(/⌘/g, isMac ? '⌘' : 'Ctrl+')}</kbd><span>{v}</span></div>)}
            </section>
          ))}
        </div>
        <Buttons><button type="button" className="btn primary" onClick={close}>Close</button></Buttons>
      </>
    ),
  });

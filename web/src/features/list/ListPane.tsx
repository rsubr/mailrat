import { useEffect, useRef } from 'react';
import {
  app, UNIFIED, accountLabel, checkedThreads, selectRow, selectWhere, rangeCheck, toggleCheck, syncNow, archive, spam, trash,
  moveTo, labelThreads, oneAccount, bulkRead, setFilter, filterOf, loadMore, threadKey, type AppState, type Filter,
} from '../../app';
import { Check, Icon, IconButton } from '../../components/ui';
import { openMenu, type MenuItem } from '../../ui-state';
import { isMod } from '../../lib/platform';
import { listDate, participants } from '../../lib/format';
import { labelName, userLabels } from '../../lib/labels';
import type { Label, Thread } from '../../api/types';
import { api } from '../../api/client';

/** Labels of the ticked rows' account (label IDs are per account). */
async function labelsFor(list: Thread[]): Promise<Label[]> {
  try { return userLabels(await api.labels(list[0].AccountID)); } catch { return userLabels(app.get().labels); }
}

async function openMoveMenu(el: Element) {
  const list = checkedThreads(), label = app.get().label;
  if (!oneAccount(list)) return;
  const items: MenuItem[] = [{ label: 'Inbox', onClick: () => moveTo(list, 'INBOX') }];
  if (label !== 'SPAM') items.push({ label: 'Spam', onClick: () => moveTo(list, 'SPAM') });
  if (label !== 'TRASH') items.push({ label: 'Trash', onClick: () => moveTo(list, 'TRASH') });
  items.push({ separator: true });
  for (const l of await labelsFor(list)) items.push({ label: l.Name, onClick: () => moveTo(list, l.ID) });
  openMenu(el, items);
}

async function openLabelMenu(el: Element) {
  const list = checkedThreads();
  if (!oneAccount(list)) return;
  const items: MenuItem[] = (await labelsFor(list)).map((l) => {
    const all = list.every((t) => t.LabelIDs.includes(l.ID));
    return { label: l.Name, checked: all, onClick: () => labelThreads(checkedThreads(), [[l.ID, !all]]) };
  });
  openMenu(el, items.length ? items : [{ label: 'No labels', disabled: true }]);
}

function openMoreMenu(el: Element) {
  const disabled = !checkedThreads().length;
  const item = (label: string, fn: (l: Thread[]) => void): MenuItem => ({ label, disabled, onClick: () => fn(checkedThreads()) });
  openMenu(el, [
    item('Mark as read', (l) => bulkRead(l, true)),
    item('Mark as unread', (l) => bulkRead(l, false)),
    { separator: true },
    item('Add star', (l) => labelThreads(l, [['STARRED', true]])),
    item('Remove star', (l) => labelThreads(l, [['STARRED', false]])),
    item('Mark as important', (l) => labelThreads(l, [['IMPORTANT', true]])),
    item('Mark as not important', (l) => labelThreads(l, [['IMPORTANT', false]])),
  ]);
}

const openSelectMenu = (el: Element) => openMenu(el, ([
  ['All', () => true], ['None', () => false], ['Read', (t: Thread) => !t.IsUnread], ['Unread', (t: Thread) => t.IsUnread],
  ['Starred', (t: Thread) => t.IsStarred], ['Unstarred', (t: Thread) => !t.IsStarred],
] as [string, (t: Thread) => boolean][]).map(([label, pred]) => ({ label, onClick: () => selectWhere(pred) })));

const FILTERS: [Filter, string][] = [['', 'All'], ['unread', 'Unread'], ['starred', 'Starred'], ['attachments', 'With attachments']];

function title(s: AppState): string {
  if (s.search) return `Search: ${s.search}`;
  const name = labelName(s.labels, s.label);
  const a = s.accounts?.find((x) => x.ID === s.account);
  return s.account !== UNIFIED && a ? `${name}: ${accountLabel(a)}` : name;
}

function Toolbar() {
  const s = app.use((x) => x);
  const ticked = checkedThreads(s);
  const all = s.threads.length > 0 && s.threads.every((t) => s.checked.has(threadKey(t)));
  const filter = filterOf(s);
  return (
    <div className="topbar listbar">
      <Check label="Select all" checked={all} onClick={() => selectWhere(() => !all)} />
      <IconButton icon="chevrondown" tip="Select" onClick={(e) => openSelectMenu(e.currentTarget)} />
      <IconButton icon="sync" tip="Refresh" onClick={syncNow} />
      {ticked.length ? (
        <>
          <span className="gap" />
          <IconButton icon="archive" tip="Archive" onClick={() => archive(checkedThreads())} />
          <IconButton icon="spam" tip={s.label === 'SPAM' ? 'Not spam' : 'Report spam'} onClick={() => spam(checkedThreads())} />
          <IconButton icon="trash" tip="Delete" onClick={() => trash(checkedThreads())} />
          <span className="gap" />
          <IconButton icon="move" tip="Move to" onClick={(e) => openMoveMenu(e.currentTarget)} />
          <IconButton icon="tag" tip="Labels" onClick={(e) => openLabelMenu(e.currentTarget)} />
          <IconButton icon="more" tip="More" onClick={(e) => openMoreMenu(e.currentTarget)} />
        </>
      ) : (
        <>
          <IconButton icon="more" tip="More" onClick={(e) => openMoreMenu(e.currentTarget)} />
          <h1 className="list-title">{title(s)}</h1>
          <IconButton icon="filter" tip="Filter conversations" className={filter ? 'accent' : ''}
            onClick={(e) => openMenu(e.currentTarget, FILTERS.map(([f, label]) => ({ label, checked: filter === f, onClick: () => setFilter(f) })))} />
        </>
      )}
    </div>
  );
}

function Row({ t, i, s, chips }: { t: Thread; i: number; s: AppState; chips: Label[] }) {
  const key = threadKey(t);
  const ticked = s.checked.has(key);
  const open = !!s.selected && threadKey(s.selected) === key;
  const cls = ['row', t.IsUnread && 'unread', ticked && 'ticked', open && 'open', s.focusRow === i && 'focus'].filter(Boolean).join(' ');
  const gutter = (
    <span className="gutter">
      <Check label="Select conversation" checked={ticked} onClick={(e) => (e.shiftKey ? rangeCheck(i, isMod(e)) : toggleCheck(i))} />
      <span className={t.IsUnread ? 'dot' : 'dot off'} />
    </span>
  );
  const sender = (
    <span className="sender"><span className="names">{participants(t.Participants)}</span>{t.MessageCount > 1 && <span className="msgcount">{t.MessageCount}</span>}</span>
  );
  const text = (
    <span className="text"><span className="subject">{t.Subject}</span><span className="snippet">{t.Snippet && ` - ${t.Snippet}`}</span></span>
  );
  const marks = (
    <>
      {t.IsStarred && <Icon name="starfill" size={14} color="#ffc107" />}
      {t.HasAttachments && <Icon name="clip" size={14} color="var(--subtle)" />}
    </>
  );
  const chipEls = chips.map((l) => (
    <span key={l.ID} className="chip" style={l.BackgroundColor ? { background: l.BackgroundColor, color: l.TextColor || 'rgba(0,0,0,.82)' } : undefined}>{l.Name}</span>
  ));
  const date = <span className="date">{listDate(t.Date)}</span>;
  return (
    <div className={cls} role="option" aria-selected={open} data-row={i} data-last={i === Math.max(0, s.threads.length - 5) || undefined}
      onClick={(e) => {
        if (e.shiftKey) rangeCheck(i, isMod(e));
        else if (isMod(e)) toggleCheck(i);
        else selectRow(i);
      }}
      onMouseDown={(e) => e.shiftKey && e.preventDefault()}>
      {gutter}
      {s.mini ? (
        <span className="line">{sender}{text}{chipEls}{marks}{date}</span>
      ) : (
        <span className="lines">
          <span className="line">{sender}{marks}{date}</span>
          <span className="line">{text}{chipEls}</span>
        </span>
      )}
    </div>
  );
}

function emptyText(s: AppState): string {
  const f = filterOf(s);
  const kind = f === 'attachments' ? 'attachment' : f;
  if (s.loading) return s.search ? 'Searching…' : 'Loading…';
  if (s.search) return kind ? `No ${kind} results for “${s.search}”` : `No results for “${s.search}”`;
  if (kind) return `No ${kind} conversations`;
  return s.label === 'DRAFT' ? 'No drafts' : 'No conversations';
}

export function ListPane({ width }: { width: number }) {
  const s = app.use((x) => x);
  const scroller = useRef<HTMLDivElement>(null);
  const user = new Map(userLabels(s.labels).map((l) => [l.ID, l]));

  // Showing any of the last five rows loads the next page.
  useEffect(() => {
    const last = scroller.current?.querySelector('[data-last]');
    if (!last || s.footer !== 'more') return;
    const io = new IntersectionObserver((es) => es[0].isIntersecting && loadMore(), { root: scroller.current });
    io.observe(last);
    return () => io.disconnect();
  }, [s.threads, s.footer, s.mini]);
  useEffect(() => {
    if (s.listScroll) scroller.current?.querySelector(`[data-row="${s.listScroll.index}"]`)?.scrollIntoView({ block: 'nearest' });
  }, [s.listScroll]);

  return (
    <section className="listpane" style={{ width }}>
      <Toolbar />
      {s.loadError && <div className="loaderror">Could not load mail: {s.loadError}</div>}
      <div ref={scroller} className={'rows' + (s.mini ? ' mini' : '')} role="listbox" aria-label="Conversations" tabIndex={0}
        onKeyDown={(e) => {
          if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
            e.preventDefault();
            const i = Math.max(0, Math.min(s.focusRow + (e.key === 'ArrowDown' ? 1 : -1), s.threads.length - 1));
            app.set({ focusRow: i, listScroll: { index: i, n: Date.now() } });
          } else if (e.key === ' ') {
            e.preventDefault();
            if (s.focusRow >= 0) selectRow(s.focusRow);
          }
        }}>
        {s.threads.map((t, i) => (
          <Row key={threadKey(t)} t={t} i={i} s={s} chips={t.LabelIDs.map((id) => user.get(id)).filter((l): l is Label => !!l).slice(0, 2)} />
        ))}
        {s.threads.length > 0 && (
          <div className="list-footer">
            {s.footer === 'loading' ? <><span>Loading older emails…</span><div className="progress" /></>
              : s.footer === 'done' ? 'No more emails'
              : (
                <>
                  {s.footer === 'failed' && <span>Could not fetch older emails</span>}
                  <button type="button" className="btn" onClick={() => { app.set({ footer: 'more' }); loadMore(); }}>Fetch more</button>
                </>
              )}
          </div>
        )}
        {!s.threads.length && !!s.accounts?.length && !s.loadError && <div className="empty">{emptyText(s)}</div>}
      </div>
    </section>
  );
}

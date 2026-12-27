import { memo, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import {
  app, mailTheme, targets, openTargets, archive, trash, spam, markUnread, toggleStar, toggleMailMode, runSearch, setSearchText,
  selectLabel, setThreadLabel, toggleMessage, showAllMessages, isExpanded, reply, editDraft, draftWindow, fetchBody, loadImages, loadImage, imageShown,
  isDraftThread, threadKey, type AppState,
} from '../../app';
import { Avatar, Icon, IconButton, noFocus } from '../../components/ui';
import { focusWindow, openMenu, ui } from '../../ui-state';
import { labelPicker } from '../dialogs';
import { addAccount } from '../auth/accounts';
import { bareAddress, displayName, humanSize, messageDate } from '../../lib/format';
import { buildMailDoc } from '../../lib/mailhtml';
import { chipColors } from '../../lib/labels';
import { download } from '../../lib/platform';
import { api } from '../../api/client';
import type { Attachment, Message } from '../../api/types';
import { MailFrame } from './MailFrame';
import { Recipients } from './Recipients';

function Toolbar() {
  const s = app.use((x) => x);
  const t = s.selected;
  const dis = !t;
  const dark = mailTheme(s) === 'dark';
  return (
    <div className="topbar readerbar">
      <IconButton icon="archive" tip="Archive" disabled={dis} onClick={() => archive(openTargets())} />
      <IconButton icon="trash" tip="Trash" disabled={dis} onClick={() => trash(openTargets())} />
      <IconButton icon="unread" tip="Mark unread" disabled={dis} onClick={markUnread} />
      <span className="gap" />
      <IconButton icon="spam" tip="Spam" disabled={dis} onClick={() => spam(openTargets())} />
      <span className="gap" />
      <IconButton icon={t?.IsStarred ? 'starfill' : 'star'} tip={t?.IsStarred ? 'Unstar' : 'Star'} color={t?.IsStarred ? '#ffc107' : undefined} disabled={dis} onClick={toggleStar} />
      <IconButton icon="tag" tip="Labels" disabled={dis} onClick={() => labelPicker(targets())} />
      <span className="spacer" />
      <form className="search" onSubmit={(e) => { e.preventDefault(); runSearch(s.searchText); }}>
        <input id="search" type="text" placeholder="Search" aria-label="Search" autoComplete="off" value={s.searchText}
          onChange={(e) => setSearchText(e.target.value)} onKeyDown={(e) => e.key === 'Escape' && (e.preventDefault(), e.stopPropagation(), e.currentTarget.blur())} />
        <Icon name="search" size={18} />
      </form>
      <IconButton icon={dark ? 'sun' : 'moon'} tip={dark ? 'Switch mail to light mode' : 'Switch mail to dark mode'} onClick={toggleMailMode} />
    </div>
  );
}

const KINDS: [string, string, RegExp, RegExp][] = [
  ['PDF', '#d93a2f', /^pdf$/, /pdf/], ['DOC', '#2a5ad6', /^(docx?|odt|rtf|pages)$/, /word|opendocument\.text/],
  ['XLS', '#1e8e4a', /^(xlsx?|ods|csv|numbers)$/, /sheet|excel|csv/], ['PPT', '#e06a1b', /^(pptx?|odp|key)$/, /presentation|powerpoint/],
  ['IMG', '#8e44ad', /^(png|jpe?g|gif|webp|bmp|heic|svg|tiff?)$/, /^image\//], ['ZIP', '#b08a1a', /^(zip|gz|tgz|tar|rar|7z|bz2|xz)$/, /zip|compressed|tar/],
  ['AUD', '#0e8f8f', /^(mp3|wav|m4a|flac|ogg|aac)$/, /^audio\//], ['VID', '#c23a7a', /^(mp4|mov|avi|mkv|webm)$/, /^video\//],
  ['</>', '#3d4f6b', /^(html?|css|js|ts|json|xml|go|py|java|c|h|cpp|rs|sh|ya?ml)$/, /json|xml|javascript|html/],
  ['TXT', '#757b85', /^(txt|md|log)$/, /^text\//],
];
function kindOf(a: Attachment): [string, string] {
  const ext = a.Name.split('.').pop()!.toLowerCase();
  const k = KINDS.find((k) => k[2].test(ext)) ?? KINDS.find((k) => k[3].test(a.MimeType));
  return k ? [k[0], k[1]] : ['FILE', '#5f6b7a'];
}

const INLINE = /^(image\/(png|jpeg|gif|webp)|application\/pdf)$/;
function Attachments({ m }: { m: Message }) {
  const atts = m.Attachments ?? [];
  if (!atts.length) return null;
  const href = (a: Attachment, d: 'inline' | 'attachment') => api.attachmentUrl(m.AccountID, m.ID, a.AttachmentID, d);
  const save = (a: Attachment) => download(href(a, 'attachment'), a.Name);
  const open = (a: Attachment) => (INLINE.test(a.MimeType) ? window.open(href(a, 'inline'), '_blank', 'noopener') : save(a));
  return (
    <div className="attachments">
      <div className="att-title">{atts.length === 1 ? '1 Attachment' : `${atts.length} Attachments`}</div>
      <div className="att-tiles">
        {atts.map((a) => {
          const [badge, color] = kindOf(a);
          return (
            <button type="button" key={a.AttachmentID + a.Name} className="att" title={a.Name} onClick={() => open(a)}
              onContextMenu={(e) => {
                e.preventDefault();
                openMenu({ x: e.clientX, y: e.clientY }, [
                  { label: 'Save', onClick: () => save(a) },
                  ...(atts.length > 1 ? [{ label: 'Save all to folder…', onClick: () => atts.forEach((x, i) => setTimeout(() => save(x), i * 300)) }] : []),
                ]);
              }}>
              <span className="att-badge" style={{ background: color }}>{badge}</span>
              <span className="att-info"><span className="att-name">{a.Name}</span><span className="att-size">{humanSize(a.Size)}</span></span>
            </button>
          );
        })}
      </div>
    </div>
  );
}

/** onReady fires once what is shown has its final size. */
function MessageBody({ view, m, onReady }: { view: AppState; m: Message; onReady: () => void }) {
  const body = view.bodies[m.ID];
  const theme = mailTheme(view);
  const [folded, setFolded] = useState(true);
  const html = body?.state === 'ok' ? body.html : '';
  const doc = useMemo(() => buildMailDoc(html, { theme, shown: (k) => imageShown(m, k) }), [html, theme]);
  const unframed = body?.state === 'error' || (body?.state === 'ok' && (!html || doc.empty));
  useLayoutEffect(() => { if (unframed) onReady(); }, [unframed, onReady]);
  if (!body || body.state === 'loading') return null;
  if (body.state === 'error') {
    return <div className="body-note">Could not load this message: {body.error} <button type="button" className="btn" onClick={() => fetchBody(m)}>Retry</button></div>;
  }
  if (!html || doc.empty) return <div className="body-note plain">{m.Snippet || '(This message has no content.)'}</div>;
  return (
    <>
      {body.action && (
        <button type="button" className="images-btn" onClick={() => loadImages(m)}>
          <Icon name="image" size={18} />Load {body.held} remote image(s)
        </button>
      )}
      {body.junk && body.held > 0 && <div className="body-note">Images are not loaded for mail in Spam or Trash.</div>}
      <MailFrame title="Message body" srcdoc={doc.srcdoc} folded={doc.hasQuote ? folded : undefined} onReady={onReady}
        loadImage={body.junk ? undefined : (k) => loadImage(m, k)} />
      {doc.hasQuote && (
        <button type="button" className="quote-btn" data-tip={folded ? 'Show trimmed content' : 'Hide trimmed content'}
          aria-expanded={!folded} onClick={() => setFolded(!folded)}>…</button>
      )}
    </>
  );
}

/** An expanded card is laid out out of sight and opens only when complete. */
function Card({ view, m, i, onChange }: { view: AppState; m: Message; i: number; onChange: () => void }) {
  const expanded = isExpanded(view, m, i);
  const cursor = view.messages.length > 1 && view.msgCursor === i;
  const [ready, setReady] = useState(false);
  const onReady = useCallback(() => setReady(true), []);
  if (!expanded && ready) setReady(false);
  const open = expanded && ready;
  const pending = expanded && !ready;
  useLayoutEffect(onChange, [pending, onChange]);
  const name = displayName(m.FromAddr);
  const email = bareAddress(m.FromAddr);
  return (
    <article className={'card' + (cursor ? ' cursor' : '')} data-msg={i} data-pending={pending || undefined}>
      <header className="card-head" onClick={() => toggleMessage(i)}>
        <Avatar seed={m.FromAddr} label={name} size={40} />
        <div className="card-who">
          <div className="card-line">
            <span className="card-name" title={email}>
              {name}{open && email !== name && <span className="card-email"> &lt;{email}&gt;</span>}
            </span>
            <span className="card-date">{messageDate(m.Date)}</span>
            {open && <IconButton icon="reply" tip="Reply" onClick={(e) => { e.stopPropagation(); reply('reply', m); }} />}
          </div>
          {open ? <Recipients m={m} /> : <div className="card-sub">{m.Snippet}</div>}
        </div>
      </header>
      {expanded && (
        <div className={'card-body mail-area' + (ready ? '' : ' staging')} data-theme={mailTheme(view)}>
          <MessageBody view={view} m={m} onReady={onReady} />
          <Attachments m={m} />
        </div>
      )}
      {pending && <div className="progress late" />}
    </article>
  );
}

function ReplyBar({ view: s }: { view: AppState }) {
  const composes = ui.use((x) => x.composes);
  const last = s.messages.at(-1);
  if (!last) return null;
  if (isDraftThread(s)) {
    const open = composes.length ? draftWindow(last.ID) : undefined;
    return (
      <div className="replybar">
        {open
          ? <><span>You're already editing this draft</span><button type="button" className="btn" onClick={() => focusWindow(open.key)}>Switch to window</button></>
          : <button type="button" className="btn" onMouseDown={noFocus} onClick={editDraft}><Icon name="draft" size={18} />Edit draft</button>}
      </div>
    );
  }
  return (
    <div className="replybar">
      {([['reply', 'Reply'], ['reply-all', 'Reply all'], ['forward', 'Forward']] as const).map(([mode, label]) => (
        <button type="button" key={mode} className="btn" onMouseDown={noFocus} onClick={() => reply(mode)}>
          <Icon name={mode === 'reply-all' ? 'replyall' : mode} size={18} />{label}
        </button>
      ))}
    </div>
  );
}

interface PaneProps { id: string; view: AppState; hidden: boolean; inert: boolean; onReady: (id: string) => void }

/** One conversation. Memoised on its view, so a superseded one stays as it was. */
const Conversation = memo(function Conversation({ id, view: s, hidden: invisible, inert, onReady }: PaneProps) {
  const scroller = useRef<HTMLDivElement>(null);
  const frame = useRef(0);
  const scrolled = useRef(s.scrollTo); // an older request belongs to another conversation
  const t = s.selected!;
  // Ready once no card is pending, two frames later so that resizes have settled.
  const check = useCallback(() => {
    cancelAnimationFrame(frame.current);
    if (!scroller.current || scroller.current.querySelector('[data-pending]')) return;
    frame.current = requestAnimationFrame(() => { frame.current = requestAnimationFrame(() => onReady(id)); });
  }, [id, onReady]);
  useLayoutEffect(check);
  useEffect(() => () => cancelAnimationFrame(frame.current), []);
  useEffect(() => {
    if (!s.scrollTo || s.scrollTo === scrolled.current) return;
    scrolled.current = s.scrollTo;
    requestAnimationFrame(() => scroller.current?.querySelector(`[data-msg="${s.scrollTo!.index}"]`)?.scrollIntoView({ block: 'nearest' }));
  }, [s.scrollTo]);
  const chips = s.labels.filter((l) => t.LabelIDs.includes(l.ID) && (l.Type === 'user' || l.ID === 'INBOX'));
  const fold = s.messages.length > 3 && !s.showAll;
  const n = s.messages.length;
  return (
    <div ref={scroller} className={'conversation' + (invisible ? ' staging' : '')} inert={inert}>
      <h2 className="subject-head">
        {t.Subject}
        {chips.map((l) => (
          <span key={l.ID} className="chip head" style={chipColors(l)}>
            <button type="button" onClick={() => selectLabel(l.ID)}>{l.Name}</button>
            <button type="button" aria-label={`Remove label ${l.Name}`} onClick={() => setThreadLabel(l.ID, false)}>×</button>
          </span>
        ))}
      </h2>
      {s.messages.map((m, i) => {
        if (fold && i > 0 && i < n - 2) {
          return i === 1 && (
            <button type="button" key="hidden" className="hidden-bar" onClick={showAllMessages}><span className="hidden-count">{n - 3}</span></button>
          );
        }
        return <Card key={t.AccountID + m.ID} view={s} m={m} i={i} onChange={check} />;
      })}
      <ReplyBar view={s} />
    </div>
  );
});

/** Reopening a conversation refetches it; keep what is on screen until then. */
const refetching = (seen: AppState, now: AppState) =>
  now.messages.some((m) => seen.bodies[m.ID]?.state === 'ok' && (now.bodies[m.ID]?.state ?? 'loading') === 'loading');

/**
 * Swaps conversations in one paint: the next one is laid out invisibly while the
 * previous one stays up (blank with a progress bar if that takes long).
 */
function Conversations() {
  const s = app.use((x) => x);
  const key = threadKey(s.selected!);
  const [shown, setShown] = useState('');
  const [slow, setSlow] = useState(false);
  const views = useRef(new Map<string, AppState>());
  const seen = views.current.get(key);
  if (!s.threadLoading && !(seen && refetching(seen, s))) views.current.set(key, s);
  for (const k of views.current.keys()) if (k !== key && k !== shown) views.current.delete(k);
  const pending = shown !== key;
  useEffect(() => {
    if (!pending) return setSlow(false);
    const t = setTimeout(() => setSlow(true), 250);
    return () => clearTimeout(t);
  }, [pending]);
  return (
    <div className="convs">
      {[...new Set([shown, key])].filter((k) => views.current.has(k)).map((k) => (
        <Conversation key={k} id={k} view={views.current.get(k)!} hidden={k !== shown || (pending && slow)} inert={k !== key} onReady={setShown} />
      ))}
      {pending && slow && <div className="progress" role="status" aria-label="Loading message" />}
    </div>
  );
}

export function Reader() {
  const accounts = app.use((s) => s.accounts);
  const selected = app.use((s) => !!s.selected);
  const theme = app.use(mailTheme);
  return (
    <main className="reader" data-theme={theme}>
      <Toolbar />
      {accounts && !accounts.length ? (
        <div className="welcome">
          <h2>Welcome to mailrat</h2>
          <p>Sign in with Google to read and send mail.</p>
          <button type="button" className="btn primary" onClick={addAccount}><Icon name="person" size={18} />Add Account…</button>
        </div>
      ) : selected ? <Conversations /> : <div className="nosel">No Conversation Selected</div>}
    </main>
  );
}

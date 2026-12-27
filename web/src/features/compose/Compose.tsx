import { useEffect, useRef, useState } from 'react';
import { useEditor, EditorContent } from '@tiptap/react';
import { app, appTheme, UNIFIED, syncNow, logClientError, draftWindows } from '../../app';
import { api, ApiError } from '../../api/client';
import type { Upload } from '../../api/types';
import { confirmDialog, message, showError, ui, type ComposeSpec } from '../../ui-state';
import { Window } from '../../components/Window';
import { Icon, noFocus } from '../../components/ui';
import { humanSize } from '../../lib/format';
import { splitQuote, joinQuote, toGmailHtml } from '../../lib/outgoing';
import { buildMailDoc } from '../../lib/mailhtml';
import { isMac, isMod } from '../../lib/platform';
import { MailFrame } from '../reader/MailFrame';
import { Recipients, toValue, fromValue, type Field, type RecipientValue } from './Recipients';
import { extensions } from './extensions';
import { FormatBar, editLink } from './Editor';
import { toast } from '../toast';

const MAX_BYTES = 25 * 1024 * 1024;
const encodedSize = (n: number) => Math.ceil(Math.ceil(n / 3) * 4 * (78 / 76));
type Att = Upload & { key: number; progress?: number; file?: File };
let attKey = 0;

/** Compose windows with unsaved text; the page warns before unloading. */
export const dirtyComposes = new Set<string>();

const closeWindow = (key: string) => {
  dirtyComposes.delete(key);
  ui.set((s) => ({ composes: s.composes.filter((c) => c.key !== key), windowOrder: s.windowOrder.filter((w) => w !== key) }));
};
/** Editor paragraphs stand for Gmail's per-line divs. */
const forEditor = (html: string) => html.replace(/<div><br\s*\/?><\/div>/gi, '<p></p>');

export function Compose({ spec, offset }: { spec: ComposeSpec; offset: number }) {
  const { draft } = spec;
  const accounts = app.use((s) => s.accounts) ?? [];
  const theme = app.use(appTheme);
  const [initial] = useState(() => {
    const s = app.get();
    const parts = splitQuote(draft.Body ?? '');
    return {
      account: draft.AccountID || (s.account !== UNIFIED ? s.account : ''),
      parts,
      fresh: !draft.DraftID && !parts.body.replace(/<[^>]*>|\s/g, ''),
    };
  });
  const [from, setFrom] = useState(initial.account || (accounts[0]?.ID ?? ''));
  const [rcpt, setRcpt] = useState<Record<Field, RecipientValue>>({ To: toValue(draft.To ?? ''), Cc: toValue(draft.Cc ?? ''), Bcc: toValue(draft.Bcc ?? '') });
  const [subject, setSubject] = useState(draft.Subject ?? '');
  const [quote, setQuote] = useState(initial.parts.quote);
  const [showQuote, setShowQuote] = useState(false);
  const [atts, setAtts] = useState<Att[]>(() => (draft.Attachments ?? []).map((a) => ({ ...a, key: ++attKey })));
  const [body, setBody] = useState('');
  const [sending, setSending] = useState(false);
  const fileInput = useRef<HTMLInputElement>(null);
  const root = useRef<HTMLDivElement>(null);
  const localId = useRef(draft.DraftID ?? '');
  const chain = useRef<Promise<unknown>>(Promise.resolve());
  const saved = useRef<string | null>(null);
  const done = useRef(false);
  const signature = useRef(''); // serialized signature node as inserted
  const addFiles = useRef<(f: File[]) => void>(() => {});
  const insertImage = useRef<(f: File) => void>(() => {});

  const editor = useEditor({
    extensions,
    content: forEditor(initial.parts.body) || '<p></p>',
    autofocus: draft.To ? 'start' : false,
    onCreate: ({ editor }) => setBody(editor.getHTML()),
    onUpdate: ({ editor }) => setBody(editor.getHTML()),
    editorProps: {
      attributes: { 'aria-label': 'Message body', role: 'textbox' },
      transformPastedHTML: (html) => {
        if (html.length > 2 * 1024 * 1024) return '';
        const doc = new DOMParser().parseFromString(html, 'text/html');
        doc.querySelectorAll<HTMLElement>('[style], font[color], font[size]').forEach((el) => {
          el.removeAttribute('color');
          el.removeAttribute('size');
          for (const p of ['color', 'background-color', 'background', 'font-size', 'font-family']) el.style?.removeProperty(p);
        });
        return doc.body.innerHTML;
      },
      handlePaste: (_v, e) => takeFiles(e.clipboardData?.files, e.clipboardData?.types.includes('text/html')),
      handleDrop: (_v, e) => {
        const taken = takeFiles((e as DragEvent).dataTransfer?.files);
        if (taken) e.stopPropagation();
        return taken;
      },
    },
  });

  /** Images pasted or dropped into the text go inline; other files are attached. */
  function takeFiles(list: FileList | undefined, hasHtml = false): boolean {
    const files = [...(list ?? [])];
    if (!files.length || hasHtml) return false;
    files.filter((f) => /^image\/(png|jpe?g|gif|webp)$/.test(f.type)).forEach((f) => insertImage.current(f));
    const rest = files.filter((f) => !/^image\/(png|jpe?g|gif|webp)$/.test(f.type));
    if (rest.length) addFiles.current(rest);
    return true;
  }
  insertImage.current = (file) => {
    if (encodedSize(file.size) + total + body.length > MAX_BYTES) return message('Error', `${file.name}: too large to fit in a 25 MB message`);
    const r = new FileReader();
    r.onload = () => editor.chain().focus().insertContent({ type: 'image', attrs: { src: r.result as string, alt: file.name } }).run();
    r.readAsDataURL(file);
  };

  const total = atts.reduce((n, a) => n + encodedSize(a.Size), 0);
  addFiles.current = (files) => {
    const rejected: string[] = [];
    let used = total + body.length + quote.length;
    for (const file of files) {
      if (used + encodedSize(file.size) > MAX_BYTES) { rejected.push(`${file.name}: too large to fit in a 25 MB message`); continue; }
      used += encodedSize(file.size);
      const key = ++attKey;
      setAtts((a) => [...a, { key, UploadID: '', Filename: file.name, MIMEType: file.type, Size: file.size, progress: 0, file }]);
      api.upload(file, (p) => setAtts((a) => a.map((x) => (x.key === key ? { ...x, progress: p } : x)))).then(
        (u) => setAtts((a) => a.map((x) => (x.key === key ? { ...u, key, file } : x))),
        (e) => { setAtts((a) => a.filter((x) => x.key !== key)); message('Error', `${file.name}: ${e.message}`); },
      );
    }
    if (rejected.length) message('Error', rejected.join('\n'));
  };

  const removeAtt = (a: Att, focusNext = false) => {
    const i = atts.findIndex((x) => x.key === a.key);
    setAtts((x) => x.filter((y) => y.key !== a.key));
    if (a.UploadID && !localId.current) api.removeUpload(a.UploadID).catch((e) => logClientError(`remove upload: ${e.message}`));
    if (focusNext) {
      const next = atts[i + 1] ?? atts[i - 1];
      requestAnimationFrame(() => (next ? root.current?.querySelector<HTMLElement>(`[data-att="${next.key}"]`)?.focus() : editor.commands.focus()));
    }
  };

  const build = (list: Att[] = atts) => ({
    AccountID: from, To: fromValue(rcpt.To), Cc: fromValue(rcpt.Cc), Bcc: fromValue(rcpt.Bcc), Subject: subject,
    Body: body || quote ? joinQuote(toGmailHtml(body), quote) : '',
    InReplyTo: draft.InReplyTo ?? '', References: draft.References ?? '', ThreadID: draft.ThreadID ?? '',
    DraftID: localId.current, Attachments: list.filter((a) => a.UploadID).map((a) => ({ UploadID: a.UploadID })),
  });
  const fingerprint = () => JSON.stringify({ ...build(), DraftID: '' });
  const latest = useRef({ build, fingerprint });
  latest.current = { build, fingerprint };

  // The baseline is the untouched window, signature included.
  const [ready, setReady] = useState(false);
  useEffect(() => { if (ready && saved.current === null) saved.current = fingerprint(); });
  const dirty = saved.current !== null && saved.current !== fingerprint();
  dirty ? dirtyComposes.add(spec.key) : dirtyComposes.delete(spec.key);

  /** Saves if changed; writes run strictly in order. */
  const save = () => {
    const { build, fingerprint } = latest.current;
    const print = fingerprint();
    if (saved.current === null || saved.current === print) return chain.current;
    const previous = saved.current;
    saved.current = print;
    chain.current = chain.current.then(async () => {
      try {
        const r = await api.saveDraft(localId.current, { ...build(), DraftID: localId.current });
        localId.current = r.localId;
        draftWindows.set(r.localId, spec.key);
      } catch (e) {
        saved.current = previous; // retried on the next tick
        logClientError(`could not save draft: ${(e as Error).message}`);
        if (done.current) showError(e);
      }
    });
    return chain.current;
  };
  const saveRef = useRef(save);
  saveRef.current = save;
  useEffect(() => {
    const t = setInterval(() => !done.current && saveRef.current(), 10000);
    return () => clearInterval(t);
  }, []);

  useEffect(() => { if (localId.current) draftWindows.set(localId.current, spec.key); }, []);

  const close = () => { done.current = true; save(); closeWindow(spec.key); };

  // Signature: inserted for new, reply and forward; swapped on From unless edited.
  const signatureNode = () => {
    let found: { from: number; to: number; json: string } | null = null;
    editor.state.doc.forEach((node, pos) => {
      if (node.type.name === 'signature') found = { from: pos, to: pos + node.nodeSize, json: JSON.stringify(node.toJSON()) };
    });
    return found as { from: number; to: number; json: string } | null;
  };
  useEffect(() => {
    let live = true;
    const email = accounts.find((a) => a.ID === from)?.Email ?? '';
    if (!initial.fresh) { setReady(true); return; }
    api.signature(from, email).catch((e) => { logClientError(`signature: ${e.message}`); return ''; }).then((sig) => {
      if (!live || editor.isDestroyed) return;
      const node = signatureNode();
      // Edited or deleted by the user: leave it alone.
      if (node ? node.json !== signature.current : signature.current !== '') return setReady(true);
      const typedEarly = saved.current === null && editor.state.doc.textContent.trim() !== '' && !node;
      const untouched = saved.current !== null && saved.current === latest.current.fingerprint();
      const content = sig ? `<div class="gmail_signature">${forEditor(sig)}</div>` : '';
      const chainCmd = editor.chain().command(({ tr }) => { tr.setMeta('addToHistory', false); return true; });
      if (node) content ? chainCmd.insertContentAt(node, content, { updateSelection: false }).run() : chainCmd.deleteRange(node).run();
      else if (content) chainCmd.insertContentAt(editor.state.doc.content.size, '<p></p>' + content, { updateSelection: false }).run();
      signature.current = signatureNode()?.json ?? '';
      setBody(editor.getHTML());
      if (untouched || saved.current === null) saved.current = typedEarly ? '' : null; // re-baseline after render
      setReady(true);
      if (draft.To) editor.commands.focus('start');
    });
    return () => { live = false; };
  }, [from]);

  useEffect(() => {
    if (!draft.To) root.current?.querySelector<HTMLInputElement>('[data-recipient="To"]')?.focus();
    if (!from) api.settings().then((s) => setFrom((f) => f || s.DefaultAccountID || accounts[0]?.ID || ''), showError);
    else if (!initial.account) api.settings().then((s) => s.DefaultAccountID && accounts.some((a) => a.ID === s.DefaultAccountID) && setFrom(s.DefaultAccountID), showError);
  }, []);

  const changeFrom = (id: string) => {
    const old = from;
    chain.current = chain.current.then(async () => {
      if (!localId.current) return;
      const gone = localId.current;
      localId.current = '';
      try { await api.discardDraft(old, gone); } catch (e) { showError(e); }
    });
    if (localId.current) saved.current = ''; // save again under the new account
    setFrom(id);
  };

  const discard = () => confirmDialog('Discard draft?', 'This draft will be deleted.', async () => {
    done.current = true;
    await chain.current;
    try { if (localId.current) await api.discardDraft(from, localId.current); } catch (e) { showError(e); }
    closeWindow(spec.key);
  });

  const send = async (archive = false) => {
    if (sending) return;
    if (![rcpt.To, rcpt.Cc, rcpt.Bcc].some((v) => fromValue(v))) return message('Error', 'add at least one recipient');
    if (atts.some((a) => !a.UploadID)) return message('Error', 'attachments are still uploading');
    setSending(true);
    done.current = true;
    await chain.current;
    try {
      await api.send(build());
    } catch (e) {
      done.current = false;
      setSending(false);
      if (e instanceof ApiError && e.status === 409) return reupload();
      return showError(e);
    }
    closeWindow(spec.key);
    toast('Message sent');
    if (archive && draft.ThreadID) await api.archive(from, draft.ThreadID).catch(showError);
    syncNow();
  };

  /** The server lost the uploads (restart): send local files again, ask for the others. */
  const reupload = () => {
    const files = atts.flatMap((a) => a.file ?? []);
    const lost = atts.filter((a) => !a.file).map((a) => a.Filename);
    setAtts([]);
    setTimeout(() => addFiles.current(files));
    message('Error', lost.length ? `The server lost these attachments; attach them again: ${lost.join(', ')}` : 'The server lost the uploaded files; they are being uploaded again. Send once they finish.');
  };

  const drop = async (e: React.DragEvent) => {
    if (!e.dataTransfer.types.includes('Files')) return;
    e.preventDefault();
    const folders = [...e.dataTransfer.items].map((i) => i.webkitGetAsEntry?.()).filter((x) => x?.isDirectory).map((x) => x!.name);
    addFiles.current([...e.dataTransfer.files].filter((f) => !folders.includes(f.name)));
    if (folders.length) message('Error', folders.map((n) => `${n}: is a folder; attach files, not folders`).join('\n'));
  };

  const keys = (e: React.KeyboardEvent) => {
    const take = () => { e.preventDefault(); e.stopPropagation(); };
    if (isMod(e) && e.key === 'Enter') { take(); send(); }
    else if ((isMod(e) || e.altKey) && e.shiftKey && e.code === 'KeyA') { take(); fileInput.current!.click(); }
    else if ((isMod(e) || (isMac && e.ctrlKey)) && !e.shiftKey && e.code === 'KeyK') { take(); editLink(editor); }
  };

  const quoteDoc = quote && showQuote ? buildMailDoc(quote, { theme, foldQuote: false }) : null;
  const isReply = !!draft.ThreadID && !!draft.InReplyTo;

  return (
    <Window id={spec.key} title="New Message" width={760} height={600} onClose={close} offset={offset}>
      <div ref={root} className="compose" onKeyDownCapture={keys} onDragOver={(e) => e.dataTransfer.types.includes('Files') && e.preventDefault()} onDrop={drop}>
        <div className="cfields">
          <div className="cfield">
            <label htmlFor={spec.key + 'from'}>From</label>
            <select id={spec.key + 'from'} value={from} tabIndex={-1} onChange={(e) => changeFrom(e.target.value)}>
              {accounts.map((a) => <option key={a.ID} value={a.ID}>{a.Email}</option>)}
            </select>
          </div>
          <Recipients accountId={from} values={rcpt} onChange={(f, v) => setRcpt((r) => ({ ...r, [f]: v }))}>
            <div className="cfield">
              <label htmlFor={spec.key + 'subject'}>Subject</label>
              <input id={spec.key + 'subject'} type="text" value={subject} onChange={(e) => setSubject(e.target.value)}
                onKeyDown={(e) => e.key === 'Tab' && !e.shiftKey && (e.preventDefault(), editor.commands.focus())} />
            </div>
          </Recipients>
        </div>
        <FormatBar editor={editor} />
        <div className="editor" onClick={(e) => e.target === e.currentTarget && editor.commands.focus('end')}>
          <EditorContent editor={editor} />
          {quote && (
            <div className="quote-area">
              <button type="button" className="quote-btn" data-tip={showQuote ? 'Hide trimmed content' : 'Show trimmed content'} aria-expanded={showQuote} onClick={() => setShowQuote(!showQuote)}>…</button>
              {showQuote && <button type="button" className="btn" onClick={() => setQuote('')}>Remove quote</button>}
              {quoteDoc && <div className="mail-area" data-theme={theme}><MailFrame keys={false} title="Quoted message" srcdoc={quoteDoc.srcdoc} /></div>}
            </div>
          )}
        </div>
        {atts.length > 0 && (
          <div className="catts">
            <div className="catt-chips">
              {atts.map((a) => (
                <div key={a.key} data-att={a.key} className="catt" tabIndex={0}
                  onKeyDown={(e) => (e.key === 'Delete' || e.key === 'Backspace') && (e.preventDefault(), removeAtt(a, true))}>
                  <Icon name={a.MIMEType.startsWith('image/') ? 'image' : 'file'} size={18} />
                  <span className="att-name">{a.Filename}</span>
                  <span className="att-size">{a.UploadID ? humanSize(a.Size) : `${Math.round((a.progress ?? 0) * 100)}%`}</span>
                  <button type="button" tabIndex={-1} aria-label={`Remove ${a.Filename}`} onClick={() => removeAtt(a)}>×</button>
                </div>
              ))}
            </div>
            <div className="att-total">{atts.length} file(s), {humanSize(total)} of 25 MB</div>
          </div>
        )}
        <div className="cbottom">
          <input ref={fileInput} type="file" multiple hidden onChange={(e) => { addFiles.current([...e.target.files!]); e.target.value = ''; }} />
          <button type="button" className="iconbtn" data-tip="Attach files" aria-label="Attach files" onClick={() => fileInput.current!.click()}><Icon name="clip" /></button>
          <span className="spacer" />
          <button type="button" className="btn" disabled={sending} onMouseDown={noFocus} onClick={discard}>Discard</button>
          {isReply && <button type="button" className="btn" disabled={sending} onClick={() => send(true)}><Icon name="archive" size={18} />Send &amp; archive</button>}
          <button type="button" className="btn primary" disabled={sending} onClick={() => send()}><Icon name="send" size={18} />Send</button>
        </div>
      </div>
    </Window>
  );
}

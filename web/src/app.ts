// The main window's state and actions, mirroring internal/ui.
import { api, ApiError, type ThreadQuery } from './api/client';
import type { Account, Label, Message, Outbound, Thread, MessageBody } from './api/types';
import { createStore } from './lib/store';
import { plainToHtml, isHtml } from './lib/mailhtml';
import { ui, openDialog, showError, message as infoDialog, focusWindow, type ComposeSpec } from './ui-state';

export const UNIFIED = 'unified';
const PAGE = 60;
const SEARCH_LIMIT = 50;
export type Filter = '' | 'unread' | 'starred' | 'attachments';
export type Body = { state: 'loading' } | { state: 'error'; error: string } | ({ state: 'ok' } & MessageBody);
type Footer = 'more' | 'loading' | 'done' | 'failed';

const pref = (k: string) => { try { return localStorage.getItem(k) ?? ''; } catch { return ''; } };
const setPref = (k: string, v: string) => { try { v ? localStorage.setItem(k, v) : localStorage.removeItem(k); } catch { /* private mode */ } };
const media = typeof matchMedia === 'function' ? matchMedia('(prefers-color-scheme: dark)') : null;

export interface AppState {
  accounts: Account[] | null;
  account: string;
  label: string;
  search: string;
  searchText: string;
  labels: Label[];
  unread: Record<string, number>;
  openLabels: Set<string>;
  threads: Thread[];
  loading: boolean;
  loadError: string;
  footer: Footer;
  filters: Record<string, Filter>;
  checked: Set<string>;
  anchor: number;
  focusRow: number;
  cursor: number;
  cursorNext: boolean;
  selected: Thread | null;
  messages: Message[];
  threadLoading: boolean;
  collapsed: Record<string, boolean>;
  showAll: boolean;
  msgCursor: number;
  bodies: Record<string, Body>;
  remoteImages: Set<string>;
  scrollTo: { index: number; n: number } | null;
  listScroll: { index: number; n: number } | null;
  mini: boolean;
  labelsHidden: boolean;
  themeMode: string;
  mailMode: string;
  systemDark: boolean;
  split: number | null;
  syncStatus: string;
  errCount: number;
  undo: { text: string; run: () => Promise<void>; n: number } | null;
}

export const app = createStore<AppState>({
  accounts: null, account: UNIFIED, label: 'INBOX', search: '', searchText: '', labels: [], unread: {}, openLabels: new Set(),
  threads: [], loading: true, loadError: '', footer: 'more', filters: {}, checked: new Set(), anchor: -1, focusRow: -1,
  cursor: -1, cursorNext: true, selected: null, messages: [], threadLoading: false, collapsed: {}, showAll: false, msgCursor: -1,
  bodies: {}, remoteImages: new Set(), scrollTo: null, listScroll: null,
  mini: pref('sidebar.mini') === 'true', labelsHidden: pref('sidebar.labelsHidden') === 'true',
  themeMode: pref('theme.mode'), mailMode: pref('mail.mode'), systemDark: media?.matches ?? false, split: null,
  syncStatus: '', errCount: 0, undo: null,
});
media?.addEventListener('change', (e) => { app.set({ systemDark: e.matches }); refreshBodies(); });
const S = app.get;

export const appTheme = (s: AppState): 'light' | 'dark' => (s.themeMode || (s.systemDark ? 'dark' : 'light')) as 'light' | 'dark';
export const mailTheme = (s: AppState): 'light' | 'dark' => (s.mailMode || appTheme(s)) as 'light' | 'dark';
export const threadKey = (t: { ID: string; AccountID: string }) => t.AccountID + '|' + t.ID;
export const checkedThreads = (s: AppState = S()) => s.threads.filter((t) => s.checked.has(threadKey(t)));
export const accountLabel = (a: Account) => a.DisplayName || a.Email;
export const viewKey = (s: AppState) => s.account + '|' + s.label;
export const filterOf = (s: AppState): Filter => s.filters[viewKey(s)] ?? '';
let seq = 0;

// ── preferences ─────────────────────────────────────────────────────────────
export function toggleSidebar() { const mini = !S().mini; setPref('sidebar.mini', mini ? 'true' : ''); app.set({ mini, split: null }); }
export function toggleLabelsSection() { const v = !S().labelsHidden; setPref('sidebar.labelsHidden', v ? 'true' : ''); app.set({ labelsHidden: v }); }
export function toggleTheme() { const v = appTheme(S()) === 'dark' ? 'light' : 'dark'; setPref('theme.mode', v); setPref('mail.mode', ''); app.set({ themeMode: v, mailMode: '', split: null }); refreshBodies(); }
export function toggleMailMode() { const v = mailTheme(S()) === 'dark' ? 'light' : 'dark'; setPref('mail.mode', v); app.set({ mailMode: v }); refreshBodies(); }

// ── loading ─────────────────────────────────────────────────────────────────
export const labelAccountID = (s: AppState = S()) => (s.account === UNIFIED ? (s.accounts?.[0]?.ID ?? '') : s.account);

function loadFailed(what: string, e: unknown) {
  logClientError(`could not load ${what}: ${(e as Error).message}`);
}
export const clientErrors: { Timestamp: number; Message: string }[] = [];
export function logClientError(msg: string) {
  clientErrors.push({ Timestamp: Date.now(), Message: msg });
  if (clientErrors.length > 200) clientErrors.shift();
  app.set((s) => ({ errCount: s.errCount + 1 }));
}

export async function loadAccounts(): Promise<Account[]> {
  try {
    const accounts = await api.accounts();
    const s = S();
    app.set({ accounts, account: s.account === UNIFIED || accounts.some((a) => a.ID === s.account) ? s.account : UNIFIED });
    return accounts;
  } catch (e) {
    loadFailed('accounts', e);
    app.set((s) => ({ accounts: s.accounts ?? [] }));
    return S().accounts!;
  }
}

export async function loadLabels() {
  const id = labelAccountID();
  if (!id) return app.set({ labels: [], unread: {} });
  try { app.set({ labels: await api.labels(id) }); } catch (e) { loadFailed('labels', e); }
  try { app.set({ unread: await api.unreadCounts(S().account) }); } catch (e) { loadFailed('unread counts', e); }
}

export async function reloadAll() {
  await loadAccounts();
  await Promise.all([loadLabels(), reloadThreads()]);
}

function query(s: AppState, offset: number, limit: number): ThreadQuery {
  const filter = filterOf(s);
  if (s.search) return { accountId: UNIFIED, q: s.search, filter, labelId: filter ? s.label : undefined, limit: filter ? PAGE : SEARCH_LIMIT };
  return { accountId: s.account, labelId: s.label === 'INBOX' && !filter ? undefined : s.label, filter, limit, offset };
}

let generation = 0;
/** Reloads the current view, keeping as many rows as were already loaded. */
export async function reloadThreads(fresh = false) {
  const gen = ++generation;
  if (fresh) app.set({ threads: [], loading: true, loadError: '', footer: 'more' });
  const s = S();
  const want = Math.max(PAGE, s.threads.length);
  try {
    const threads = await api.threads(query(s, 0, want));
    if (gen !== generation) return;
    const keys = new Set(threads.map(threadKey));
    app.set((cur) => ({
      threads, loading: false, loadError: '',
      footer: cur.search ? 'done' : cur.footer === 'loading' ? 'more' : cur.footer,
      checked: new Set([...cur.checked].filter((k) => keys.has(k))),
    }));
    syncOpenThread();
  } catch (e) {
    if (gen !== generation) return;
    app.set({ loading: false, loadError: (e as Error).message });
  }
}

export async function loadMore() {
  const s = S();
  if (s.footer === 'loading' || s.footer === 'done' || s.loading || s.search || !s.threads.length) return;
  const gen = generation;
  app.set({ footer: 'loading' });
  const have = new Set(s.threads.map(threadKey));
  const append = async () => {
    const more = await api.threads(query(S(), S().threads.length, PAGE));
    if (gen !== generation) return -1;
    const add = more.filter((t) => !have.has(threadKey(t)));
    add.forEach((t) => have.add(threadKey(t)));
    app.set((c) => ({ threads: [...c.threads, ...add] }));
    return add.length;
  };
  try {
    let n = await append();
    if (n === 0) {
      const { added } = await api.loadOlder(s.account, s.label);
      if (gen !== generation) return;
      n = added > 0 ? await append() : 0;
      if (n === 0) return app.set({ footer: 'done' });
    }
    if (gen === generation) app.set({ footer: 'more' });
  } catch (e) {
    if (gen !== generation) return;
    app.set({ footer: 'failed' });
    loadFailed('older mail', e);
  }
}

// ── navigation ──────────────────────────────────────────────────────────────
function resetCursor() { return { cursor: -1, cursorNext: true, checked: new Set<string>(), anchor: -1, focusRow: -1 }; }

function changeView(patch: Partial<AppState>) {
  clearSelection();
  app.set({ ...resetCursor(), ...patch });
  reloadThreads(true);
}
export function selectAccount(account: string) {
  const s = S();
  if (s.account === account && s.label === 'INBOX' && !s.search) return;
  changeView({ account, label: 'INBOX', search: '', searchText: '' });
  loadLabels();
}
export const selectLabel = (label: string) => changeView({ label, search: '', searchText: '' });
export function runSearch(q: string) {
  q = q.trim();
  if (q === S().search) return;
  changeView({ search: q });
}
export function setSearchText(v: string) {
  app.set({ searchText: v });
  if (!v && S().search) runSearch('');
}
export function setFilter(f: Filter) { changeView({ filters: { ...S().filters, [viewKey(S())]: f } }); }

// ── selection ───────────────────────────────────────────────────────────────
export function toggleCheck(i: number) {
  const t = S().threads[i];
  if (!t) return;
  const checked = new Set(S().checked), k = threadKey(t);
  checked.has(k) ? checked.delete(k) : checked.add(k);
  app.set({ checked, anchor: i });
}
export function rangeCheck(i: number, add: boolean) {
  const s = S();
  const a = s.anchor >= 0 ? s.anchor : Math.max(0, s.cursorNext ? 0 : s.cursor);
  const checked = new Set(add ? s.checked : []);
  for (let j = Math.min(a, i); j <= Math.max(a, i); j++) if (s.threads[j]) checked.add(threadKey(s.threads[j]));
  app.set({ checked, anchor: a });
}
export const selectWhere = (pred: (t: Thread) => boolean) => app.set({ checked: new Set(S().threads.filter(pred).map(threadKey)) });

// ── conversation ────────────────────────────────────────────────────────────
let openGen = 0;
let readTimer = 0;
const cancelMarkRead = () => clearTimeout(readTimer);

export function clearSelection() {
  openGen++;
  cancelMarkRead();
  openedUnread.clear();
  app.set({ selected: null, messages: [], threadLoading: false, collapsed: {}, showAll: false, msgCursor: -1, bodies: {} });
}

export function selectRow(i: number) {
  const t = S().threads[i];
  if (!t) return;
  app.set((s) => ({ cursor: i, cursorNext: false, focusRow: i, listScroll: { index: i, n: ++seq }, anchor: s.anchor }));
  openThread(t);
}

async function openThread(t: Thread) {
  if (S().selected && threadKey(S().selected!) === threadKey(t)) return;
  clearSelection();
  const gen = openGen;
  app.set({ selected: t, threadLoading: true });
  try {
    const messages = await api.thread(t.AccountID, t.ID);
    if (gen !== openGen) return;
    app.set({ messages, threadLoading: false, msgCursor: messages.length - 1 });
    scheduleMarkRead();
    fetchBodies();
  } catch (e) {
    if (gen !== openGen) return;
    clearSelection();
    showError(e);
  }
}

/** Keeps the open conversation current after a list reload. */
async function syncOpenThread() {
  const s = S();
  if (!s.selected) return;
  const gen = openGen, key = threadKey(s.selected);
  const row = s.threads.findIndex((t) => threadKey(t) === key);
  if (row >= 0) app.set({ selected: s.threads[row], cursor: row, cursorNext: false });
  try {
    const messages = await api.thread(s.selected.AccountID, s.selected.ID);
    if (gen !== openGen) return;
    if (!messages.length) return clearSelection();
    const old = new Map(S().messages.map((m) => [m.ID, m]));
    app.set({
      messages: messages.map((m) => ({ ...m, Body: m.Body || old.get(m.ID)?.Body || '' })),
      msgCursor: Math.min(Math.max(S().msgCursor, 0), messages.length - 1),
    });
    fetchBodies();
  } catch {
    if (gen === openGen && row < 0 && s.selected.LabelIDs.includes('DRAFT')) clearSelection();
  }
}

export const isExpanded = (s: AppState, m: Message, i: number) => s.collapsed[m.ID] !== undefined ? !s.collapsed[m.ID] : i === s.messages.length - 1 || m.IsUnread || openedUnread.has(m.ID);
const openedUnread = new Set<string>(); // stays expanded after being marked read

export function toggleMessage(i: number) {
  const s = S(), m = s.messages[i];
  if (!m) return;
  app.set({ collapsed: { ...s.collapsed, [m.ID]: isExpanded(s, m, i) }, msgCursor: i });
  fetchBodies();
}
export function showAllMessages() { app.set({ showAll: true }); fetchBodies(); }

const inFlight = new Set<string>();
let running = 0;
const queue: (() => Promise<void>)[] = [];
function pump() {
  while (running < 6 && queue.length) {
    running++;
    queue.shift()!().finally(() => { running--; pump(); });
  }
}

function setBody(id: string, b: Body) { app.set((s) => ({ bodies: { ...s.bodies, [id]: b } })); }

export function fetchBodies() {
  const s = S();
  s.messages.forEach((m, i) => {
    if (m.IsUnread) openedUnread.add(m.ID);
    const hidden = s.messages.length > 3 && !s.showAll && i > 0 && i < s.messages.length - 2;
    if (!hidden && isExpanded(s, m, i) && !s.bodies[m.ID]) fetchBody(m);
  });
}

const headersAsked = new Map<string, Promise<void>>(); // in flight or answered; failures are dropped
/** Refetches recipients the store does not have in full (older synced mail). */
function fetchHeaders(m: Message): Promise<void> | undefined {
  const key = `${m.AccountID}|${m.ID}`;
  if (m.RecipientsKnown) return;
  let p = headersAsked.get(key);
  if (!p) headersAsked.set(key, p = loadHeaders(m, key));
  return p;
}
async function loadHeaders(m: Message, key: string) {
  try {
    const { ToAddr, CcAddr, BccAddr, ReplyTo, RecipientsKnown } = await api.messageHeaders(m.AccountID, m.ID);
    if (!RecipientsKnown) return void headersAsked.delete(key);
    app.set((s) => ({ messages: s.messages.map((x) => (x.ID === m.ID && x.AccountID === m.AccountID ? { ...x, ToAddr, CcAddr, BccAddr, ReplyTo, RecipientsKnown } : x)) }));
  } catch {
    headersAsked.delete(key); // the stored headers stay on screen; retried on next open
  }
}

export function fetchBody(m: Message) {
  const gen = openGen, theme = mailTheme(S()), load = S().remoteImages.has(m.ID), key = `${gen}|${m.ID}|${theme}|${load}`;
  if (inFlight.has(key)) return;
  inFlight.add(key);
  if (S().bodies[m.ID]?.state !== 'ok') setBody(m.ID, { state: 'loading' });
  queue.push(async () => {
    try {
      let msg = m;
      if (!msg.Body) {
        msg = await api.message(m.AccountID, m.ID);
        if (gen !== openGen) return;
        app.set((s) => ({ messages: s.messages.map((x) => (x.ID === m.ID ? { ...x, ...msg, IsUnread: x.IsUnread } : x)) }));
      }
      // The reader shows a message only once complete, so recipients are awaited too.
      const headers = fetchHeaders(msg);
      // Plain text is rendered here; HTML comes adapted from the server.
      let body: MessageBody = { html: '', held: 0, action: '', junk: false };
      if (msg.Body && isHtml(msg.Body)) body = await api.messageBody(m.AccountID, m.ID, theme, load);
      else if (msg.Body) body.html = plainToHtml(msg.Body);
      await headers;
      if (gen === openGen && theme === mailTheme(S()) && load === S().remoteImages.has(m.ID)) setBody(m.ID, { state: 'ok', ...body });
    } catch (e) {
      if (gen !== openGen) return;
      if (e instanceof ApiError && (e.status === 404 || e.status === 410)) {
        app.set((s) => ({ messages: s.messages.filter((x) => x.ID !== m.ID) }));
        if (!S().messages.length) { clearSelection(); reloadThreads(); }
      } else setBody(m.ID, { state: 'error', error: (e as Error).message });
    } finally {
      inFlight.delete(key);
    }
  });
  pump();
}

function refreshBodies() {
  const s = S();
  // Refetch for the new mail theme; old HTML stays on screen until it arrives.
  s.messages.forEach((m) => s.bodies[m.ID] && fetchBody(m));
}

/** Images loaded by clicking their placeholder, so that a refetched body keeps them. */
const clicked = new Set<string>();
export const imageShown = (m: Message, k: string) => clicked.has(`${m.AccountID}|${m.ID}|${k}`);
export async function loadImage(m: Message, k: string) {
  try {
    const { state } = await api.loadImage(m.AccountID, m.ID, k);
    if (state === 'ok') clicked.add(`${m.AccountID}|${m.ID}|${k}`);
    return state;
  } catch (e) {
    if (e instanceof ApiError && e.status === 403) return 'blocked' as const; // moved to Spam or Trash
    throw e;
  }
}
export function loadImages(m: Message) {
  app.set((s) => ({ remoteImages: new Set(s.remoteImages).add(m.ID) }));
  fetchBody(m);
}
/** After the image setting changes: forget button presses and reload what is open. */
export function reloadImages() {
  clicked.clear();
  app.set({ remoteImages: new Set() });
  refreshBodies();
}

function scheduleMarkRead() {
  cancelMarkRead();
  const gen = openGen;
  if (!S().messages.some((m) => m.IsUnread)) return;
  readTimer = window.setTimeout(() => gen === openGen && markRead(), 3000);
}

export async function markRead() {
  const s = S(), t = s.selected;
  if (!t) return;
  cancelMarkRead();
  try {
    for (const m of s.messages.filter((x) => x.IsUnread)) await api.markRead(m.AccountID, m.ID);
    patchThread(t, (x) => ({ ...x, IsUnread: false }));
    app.set((c) => ({ messages: c.messages.map((m) => ({ ...m, IsUnread: false })) }));
    loadLabels();
  } catch (e) {
    logClientError(`could not mark as read: ${(e as Error).message}`);
  }
}

export async function markUnread() {
  const s = S(), t = s.selected, last = s.messages.at(-1);
  if (!t || !last) return;
  cancelMarkRead();
  try {
    await api.markUnread(last.AccountID, last.ID);
    patchThread(t, (x) => ({ ...x, IsUnread: true }));
    app.set((c) => ({ messages: c.messages.map((m) => (m.ID === last.ID ? { ...m, IsUnread: true } : m)) }));
    loadLabels();
  } catch (e) { showError(e); }
}

// ── thread actions ──────────────────────────────────────────────────────────
function patchThread(t: Thread, fn: (t: Thread) => Thread) {
  const k = threadKey(t);
  app.set((s) => ({
    threads: s.threads.map((x) => (threadKey(x) === k ? fn(x) : x)),
    selected: s.selected && threadKey(s.selected) === k ? fn(s.selected) : s.selected,
  }));
}

/** Drops rows; if the open one went, opens the next (else previous) conversation. */
function removeThreads(gone: Thread[]) {
  const s = S(), keys = new Set(gone.map(threadKey));
  const selKey = s.selected && threadKey(s.selected);
  const at = s.threads.findIndex((t) => threadKey(t) === selKey);
  const threads = s.threads.filter((t) => !keys.has(threadKey(t)));
  const before = (n: number) => s.threads.slice(0, n).filter((t) => !keys.has(threadKey(t))).length;
  app.set({ threads, checked: new Set([...s.checked].filter((k) => !keys.has(k))), anchor: -1 });
  if (selKey && keys.has(selKey)) {
    clearSelection();
    if (at >= 0 && threads.length) selectRow(Math.min(before(at), threads.length - 1));
    else app.set({ cursorNext: true, cursor: -1 });
  } else if (s.cursor >= 0) app.set({ cursor: before(s.cursor), cursorNext: s.cursorNext });
}

export function showUndo(text: string, run: () => Promise<void>) {
  const n = ++seq;
  app.set({ undo: { text, run, n } });
  setTimeout(() => S().undo?.n === n && app.set({ undo: null }), 10000);
}
export async function runUndo() {
  const u = S().undo;
  if (!u) return;
  app.set({ undo: null });
  try { await u.run(); } catch (e) { showError(e); }
  reloadThreads();
  loadLabels();
}

const conversations = (n: number, what: string) => `${n === 1 ? 'Conversation' : `${n} conversations`} ${what}`;

/** Runs op per thread; returns the ones that worked and shows the first error. */
async function each(targets: Thread[], op: (t: Thread) => Promise<unknown>): Promise<Thread[]> {
  const ok: Thread[] = [];
  let first: unknown;
  for (const t of targets) {
    try { await op(t); ok.push(t); } catch (e) { first ??= e; }
  }
  if (first) showError(first);
  return ok;
}

export async function archive(targets: Thread[]) {
  if (!targets.length) return;
  const inInbox = new Set(targets.filter((t) => t.LabelIDs.includes('INBOX')).map(threadKey));
  const ok = await each(targets, (t) => api.archive(t.AccountID, t.ID));
  if (S().label === 'INBOX') removeThreads(ok);
  else ok.forEach((t) => patchThread(t, (x) => ({ ...x, LabelIDs: x.LabelIDs.filter((l) => l !== 'INBOX') })));
  const back = ok.filter((t) => inInbox.has(threadKey(t)));
  if (back.length) showUndo(conversations(back.length, 'archived'), async () => { for (const t of back) await api.setThreadLabel(t.AccountID, t.ID, 'INBOX', true); });
  loadLabels();
}

export async function trash(targets: Thread[]) {
  if (!targets.length) return;
  removeThreads(targets); // optimistic
  const ok = await each(targets, (t) => api.trash(t.AccountID, t.ID));
  if (ok.length < targets.length) reloadThreads();
  if (ok.length) showUndo(conversations(ok.length, 'moved to Trash'), async () => { for (const t of ok) await api.untrash(t.AccountID, t.ID); });
  loadLabels();
}

export async function spam(targets: Thread[]) {
  if (!targets.length) return;
  const notSpam = S().label === 'SPAM';
  const ok = await each(targets, (t) => (notSpam ? api.notSpam : api.spam)(t.AccountID, t.ID));
  removeThreads(ok);
  if (ok.length && !notSpam) showUndo(conversations(ok.length, 'marked as spam'), async () => { for (const t of ok) await api.notSpam(t.AccountID, t.ID); });
  loadLabels();
}

/** The ticked rows, else the open conversation (keyboard e # !). */
export const targets = () => (checkedThreads().length ? checkedThreads() : S().selected ? [S().selected!] : []);
export const openTargets = () => (S().selected ? [S().selected!] : []);

export async function setThreadLabel(labelId: string, on: boolean) {
  const t = S().selected;
  if (!t) return;
  const set = (v: boolean) => patchThread(t, (x) => ({
    ...x, IsStarred: labelId === 'STARRED' ? v : x.IsStarred,
    LabelIDs: [...x.LabelIDs.filter((l) => l !== labelId), ...(v ? [labelId] : [])],
  }));
  if (labelId === 'STARRED') set(on); // optimistic, rolled back on failure
  try {
    await api.setThreadLabel(t.AccountID, t.ID, labelId, on);
  } catch (e) {
    if (labelId === 'STARRED') set(!on);
    return showError(e);
  }
  if (labelId !== 'STARRED') set(on);
  if (!on && S().label === labelId) removeThreads([t]);
  loadLabels();
}
export const toggleStar = () => { const t = S().selected; if (t) setThreadLabel('STARRED', !t.IsStarred); };
export function removeFromView() {
  if (S().label === 'INBOX') archive(openTargets());
  else if (S().label === 'STARRED') setThreadLabel('STARRED', false);
}

export function oneAccount(list: Thread[]): boolean {
  if (new Set(list.map((t) => t.AccountID)).size <= 1) return true;
  infoDialog('Labels', 'Select conversations from a single account to move or label them.');
  return false;
}

/** Adds or removes a label on several threads; drops rows leaving the view. */
export async function labelThreads(list: Thread[], changes: [string, boolean][]) {
  const done: Thread[] = [];
  let first: unknown;
  for (const t of list) {
    const applied: [string, boolean][] = [];
    for (const [id, on] of changes) {
      try { await api.setThreadLabel(t.AccountID, t.ID, id, on); applied.push([id, on]); } catch (e) { first ??= e; }
    }
    if (!applied.length) continue;
    patchThread(t, (x) => {
      let ids = x.LabelIDs;
      for (const [id, on] of applied) ids = [...ids.filter((l) => l !== id), ...(on ? [id] : [])];
      return { ...x, LabelIDs: ids, IsStarred: ids.includes('STARRED') };
    });
    if (applied.some(([id, on]) => !on && id === S().label)) done.push(t);
  }
  if (first) showError(first);
  if (done.length) removeThreads(done);
  loadLabels();
}

export async function moveTo(list: Thread[], dest: string) {
  if (!list.length || !oneAccount(list)) return;
  if (dest === 'SPAM') return spam(list);
  if (dest === 'TRASH') return trash(list);
  const ok = await each(list, async (t) => {
    await api.setThreadLabel(t.AccountID, t.ID, dest, true);
    if (dest !== 'INBOX') await api.archive(t.AccountID, t.ID);
  });
  if (dest !== 'INBOX' && S().label === 'INBOX') removeThreads(ok);
  else reloadThreads();
  loadLabels();
}

export async function bulkRead(list: Thread[], read: boolean) {
  await each(list, async (t) => {
    const msgs = await api.thread(t.AccountID, t.ID);
    if (read) for (const m of msgs.filter((x) => x.IsUnread)) await api.markRead(m.AccountID, m.ID);
    else if (msgs.length) await api.markUnread(t.AccountID, msgs.at(-1)!.ID);
    patchThread(t, (x) => ({ ...x, IsUnread: !read }));
  });
  loadLabels();
}

// ── sync ────────────────────────────────────────────────────────────────────
export async function syncNow() {
  if (S().syncStatus) return;
  app.set({ syncStatus: 'Syncing…' });
  try { await api.sync(S().account); } catch (e) { app.set({ syncStatus: '' }); logClientError(`sync: ${(e as Error).message}`); }
}

// ── keyboard cursor ─────────────────────────────────────────────────────────
export function moveCursor(dir: 1 | -1) {
  const s = S();
  if (!s.threads.length) return;
  let i = s.cursor;
  if (dir > 0 || !s.cursorNext) i += dir;
  selectRow(Math.max(0, Math.min(i, s.threads.length - 1)));
}
export const isDraftThread = (s: AppState = S()) => !!s.selected?.LabelIDs.includes('DRAFT');
export function openOrToggle() {
  const s = S();
  if (!s.selected) {
    if (!s.threads.length) return;
    return selectRow(Math.max(0, Math.min(s.cursorNext ? s.cursor + 1 : s.cursor, s.threads.length - 1)));
  }
  if (isDraftThread()) return editDraft();
  if (s.msgCursor >= 0 && s.msgCursor < s.messages.length) {
    toggleMessage(s.msgCursor);
    app.set({ scrollTo: { index: s.msgCursor, n: ++seq } });
  }
}
export function moveMessage(dir: 1 | -1) {
  const s = S(), n = s.messages.length;
  if (!s.selected || !n) return;
  const i = Math.max(0, Math.min(s.msgCursor + dir, n - 1));
  app.set({
    msgCursor: i, showAll: s.showAll || (n > 3 && i >= 1 && i < n - 2),
    collapsed: { ...s.collapsed, [s.messages[i].ID]: false }, scrollTo: { index: i, n: ++seq },
  });
  fetchBodies();
}
export function backToList() {
  if (!S().selected) return;
  clearSelection();
  reloadThreads();
}

// ── compose ─────────────────────────────────────────────────────────────────
let composeSeq = 0;
export function compose(draft: Partial<Outbound> = {}, messageId?: string) {
  if (!S().accounts?.length) return showError('no accounts connected — add one in Settings');
  const spec: ComposeSpec = { key: 'compose-' + ++composeSeq, draft, messageId };
  ui.set((s) => ({ composes: [...s.composes, spec] }));
}
export async function reply(mode: 'reply' | 'reply-all' | 'forward', m: Message | undefined = S().messages.at(-1)) {
  if (!S().selected || !m) return;
  try {
    compose(await api.prefill(m.AccountID, m.ID, mode));
  } catch (e) { showError(e); }
}
const opening = new Set<string>();
/** Local draft ID to compose window key: one window per draft. */
export const draftWindows = new Map<string, string>();
export const draftWindow = (messageId: string) => ui.get().composes.find((c) => c.messageId === messageId);
export async function editDraft() {
  const m = S().messages.at(-1);
  if (!m) return;
  const open = draftWindow(m.ID);
  if (open) return focusWindow(open.key);
  if (opening.has(m.ID)) return;
  opening.add(m.ID);
  try {
    const draft = await api.openDraft(m.AccountID, m.ID);
    const key = draftWindows.get(draft.DraftID);
    if (key && ui.get().composes.some((c) => c.key === key)) focusWindow(key);
    else compose(draft, m.ID);
  } catch (e) { showError(e); } finally { opening.delete(m.ID); }
}

export function showContacts() {
  const s = S(), a = s.accounts?.find((x) => x.ID === s.account);
  ui.set({ contacts: { accountId: s.account, title: a ? `Contacts – ${accountLabel(a)}` : 'Contacts' } });
  requestAnimationFrame(() => focusWindow('contacts'));
}
export function showSettings() {
  ui.set({ settings: true });
  requestAnimationFrame(() => focusWindow('settings'));
}

export { openDialog };

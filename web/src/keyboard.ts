// All keyboard shortcuts (ui-spec 13; reference internal/ui/shortcut.go).
//
// Browser-reserved chords keep their binding and get an Alt fallback:
//   Ctrl/Cmd+N (new message)      Chrome never delivers it        -> Alt+N
//   Ctrl+Shift+A (attach files)   Chrome "Search tabs"            -> Alt+Shift+A
//   Cmd+, (settings)              macOS browser preferences       -> Alt+,
// Ctrl/Cmd+R, +Shift+R, +Shift+F, +G, +Backspace and +Enter can be intercepted by the page.
// Ctrl/Cmd+Shift+V (paste plain) is left to the browser, which already pastes plain text.
import {
  app, targets, openTargets, checkedThreads, archive, trash, spam, removeFromView, toggleStar, setThreadLabel, reply, markRead,
  markUnread, syncNow, toggleMailMode, moveCursor, openOrToggle, moveMessage, toggleCheck, backToList, compose, selectLabel, showSettings,
} from './app';
import { closeTopModal, modalOpen, ui } from './ui-state';
import { goToLabel, labelPicker, showShortcutHelp } from './features/dialogs';
import { isMod } from './lib/platform';

const SEQUENCE_WAIT = 3000;
let pendingG = 0;

const GOTO: Record<string, string> = { i: 'INBOX', s: 'STARRED', t: 'SENT', d: 'DRAFT', a: 'ALL_MAIL' };

const toggleCursorRow = () => { const s = app.get(); toggleCheck(s.cursor >= 0 && !s.cursorNext ? s.cursor : Math.max(0, s.focusRow)); };
const single: Record<string, () => void> = {
  c: () => compose(), d: () => compose(),
  '/': () => document.getElementById('search')?.focus(),
  '?': showShortcutHelp,
  j: () => moveCursor(1), k: () => moveCursor(-1), o: openOrToggle,
  x: toggleCursorRow,
  u: syncNow, N: syncNow,
  n: () => moveMessage(1), p: () => moveMessage(-1),
  e: () => archive(targets()), y: removeFromView,
  '#': () => trash(targets()), '!': () => spam(targets()),
  s: toggleStar, l: () => labelPicker(openTargets()),
  '+': () => setThreadLabel('IMPORTANT', true), '=': () => setThreadLabel('IMPORTANT', true), '-': () => setThreadLabel('IMPORTANT', false),
  r: () => reply('reply'), R: () => reply('reply'),
  a: () => reply('reply-all'), A: () => reply('reply-all'),
  f: () => reply('forward'), F: () => reply('forward'),
  I: markRead, U: markUnread, _: markUnread,
  v: toggleMailMode,
};

const isTyping = (el: Element | null) =>
  !!el && (el.matches('textarea, select, input:not([type=checkbox]):not([type=radio]):not([type=button])') || (el as HTMLElement).isContentEditable);

/** Handles a modifier chord; reports whether it was ours. */
function chord(e: KeyboardEvent, inWindow: boolean): boolean {
  const mod = isMod(e) && !e.altKey;
  const alt = e.altKey && !e.ctrlKey && !e.metaKey;
  if (!mod && !alt) return false;
  if (alt && e.code !== 'KeyN' && e.code !== 'Comma') return false;
  if (e.code === 'KeyN' && !e.shiftKey) compose();
  else if (e.code === 'KeyG' && !e.shiftKey) syncNow();
  else if (e.code === 'Comma' && !e.shiftKey) showSettings();
  // Reply and forward act on the main window only; elsewhere just stop the browser reloading.
  else if (inWindow) return e.code === 'KeyR';
  else if (e.code === 'KeyR') reply(e.shiftKey ? 'reply-all' : 'reply');
  else if (e.code === 'KeyF' && e.shiftKey) reply('forward');
  else if (e.code === 'Backspace' && !e.shiftKey && !isTyping(e.target as Element)) trash(checkedThreads().length ? checkedThreads() : openTargets());
  else return false;
  return true;
}

export function handleKey(e: KeyboardEvent) {
  if (e.defaultPrevented || e.isComposing) return;
  const el = e.target as HTMLElement;
  // Compose, Settings and Contacts behave like separate windows.
  const inWindow = !!el.closest?.('.win');
  if (modalOpen()) {
    if (e.key === 'Escape') { e.preventDefault(); closeTopModal(); }
    // Keep browser accelerators we own from reloading the page over a dialog.
    else if (isMod(e) && e.code === 'KeyR') e.preventDefault();
    return;
  }
  // Alt alone still types characters such as "#" on some layouts, so only our chords stop here.
  if (chord(e, inWindow)) return e.preventDefault();
  if (e.ctrlKey || e.metaKey || inWindow) return;
  if (ui.get().menu) return;
  if (e.key === 'Escape') {
    pendingG = 0;
    if (isTyping(el)) { el.blur(); return; }
    (document.activeElement as HTMLElement | null)?.blur();
    backToList();
    return;
  }
  if (isTyping(el)) return;
  if (e.key === 'Enter') {
    if (el.closest?.('button, a, input')) return; // let the control act
    e.preventDefault();
    openOrToggle();
    return;
  }
  if (e.key.length !== 1) return;
  if (pendingG) {
    const fresh = Date.now() - pendingG < SEQUENCE_WAIT;
    pendingG = 0;
    if (fresh) {
      e.preventDefault(); // an unknown second key is swallowed
      if (GOTO[e.key]) selectLabel(GOTO[e.key]);
      else if (e.key === 'l') goToLabel();
      return;
    }
  }
  if (e.key === 'g') { pendingG = Date.now(); e.preventDefault(); return; }
  const fn = single[e.key];
  if (fn) { e.preventDefault(); fn(); }
}

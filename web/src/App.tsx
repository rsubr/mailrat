import { useEffect, useRef, useState } from 'react';
import { api, ApiError, setUnauthorizedHandler } from './api/client';
import { app, appTheme, loadAccounts, loadLabels, reloadThreads, runUndo } from './app';
import { ContextMenu, Dialogs, Tooltip } from './components/ui';
import { ui } from './ui-state';
import { handleKey } from './keyboard';
import { connectEvents } from './events';
import { Sidebar } from './features/sidebar/Sidebar';
import { ListPane } from './features/list/ListPane';
import { Reader } from './features/reader/Reader';
import { Compose, dirtyComposes } from './features/compose/Compose';
import { Settings } from './features/settings/Settings';
import { Contacts } from './features/contacts/Contacts';
import { TokenScreen } from './features/auth/TokenScreen';
import { toasts } from './features/toast';

function Main() {
  const mini = app.use((s) => s.mini);
  const split = app.use((s) => s.split);
  const undo = app.use((s) => s.undo);
  const toastText = toasts.use((s) => s.text);
  const { composes, settings, contacts } = ui.use((s) => s);
  const [viewport, setViewport] = useState(innerWidth);
  const panes = useRef<HTMLDivElement>(null);
  const [reconnect, setReconnect] = useState(0);

  useEffect(() => {
    (async () => {
      // The server syncs once at its own start, so no sync is triggered here.
      await loadAccounts();
      await Promise.all([loadLabels(), reloadThreads()]);
      api.errors().then((e) => app.set({ errCount: e.length }), () => {});
    })();
    const resize = () => setViewport(innerWidth);
    const unload = (e: BeforeUnloadEvent) => { if (dirtyComposes.size) e.preventDefault(); };
    addEventListener('keydown', handleKey);
    addEventListener('resize', resize);
    addEventListener('beforeunload', unload);
    return () => { removeEventListener('keydown', handleKey); removeEventListener('resize', resize); removeEventListener('beforeunload', unload); };
  }, []);
  useEffect(() => connectEvents(() => setReconnect((n) => n + 1)), [reconnect]);

  // Outer padding 4px, sidebar 240 or 48, gap 4, divider 5.
  const side = mini ? 48 : 240;
  const available = viewport - 8 - side - 4;
  const listWidth = Math.max(200, Math.min(split ?? Math.round(available * (mini ? 0.5 : 0.34)), available - 300));
  const drag = (e: React.MouseEvent) => {
    e.preventDefault();
    const start = e.clientX - listWidth;
    panes.current!.classList.add('dragging');
    const move = (m: MouseEvent) => app.set({ split: Math.max(200, m.clientX - start) });
    const up = () => { panes.current?.classList.remove('dragging'); removeEventListener('mousemove', move); removeEventListener('mouseup', up); };
    addEventListener('mousemove', move);
    addEventListener('mouseup', up);
  };
  return (
    <div ref={panes} className="layout">
      <Sidebar />
      <ListPane width={listWidth} />
      <div className="divider" role="separator" aria-orientation="vertical" onMouseDown={drag} />
      <Reader />
      {undo && (
        <div className="undobar" role="status">
          <span>{undo.text}</span>
          <button type="button" className="btn" onClick={runUndo}>Undo</button>
        </div>
      )}
      {toastText && <div className="toast" role="status">{toastText}</div>}
      {composes.map((c, i) => <Compose key={c.key} spec={c} offset={i} />)}
      {settings && <Settings />}
      {contacts && <Contacts key={contacts.accountId} accountId={contacts.accountId} />}
    </div>
  );
}

type Auth = { state: 'checking' } | { state: 'in' } | { state: 'out'; error: string };

export function App() {
  const [auth, setAuth] = useState<Auth>({ state: 'checking' });
  const theme = app.use(appTheme);
  useEffect(() => {
    const root = document.documentElement;
    root.dataset.theme = theme;
    // The installed app's title bar follows the app theme, not only the system's.
    const bg = getComputedStyle(root).getPropertyValue('--bg').trim();
    if (bg) document.querySelectorAll<HTMLMetaElement>('meta[name="theme-color"]').forEach((m) => { m.content = bg; });
  }, [theme]);
  useEffect(() => {
    setUnauthorizedHandler(() => setAuth((a) => (a.state === 'out' ? a : { state: 'out', error: '' })));
    const token = /^#token=(.+)$/.exec(location.hash)?.[1];
    // The token leaves the address bar as soon as it is read.
    if (token) history.replaceState(null, '', location.pathname + location.search);
    (token ? api.login(token) : api.session()).then(
      () => setAuth({ state: 'in' }),
      (e: ApiError) => setAuth({ state: 'out', error: token || e.status !== 401 ? e.message : '' }),
    );
  }, []);
  if (auth.state === 'checking') return null;
  return (
    <>
      {auth.state === 'in' ? <Main /> : <TokenScreen initialError={auth.error} onDone={() => setAuth({ state: 'in' })} />}
      <Dialogs />
      <ContextMenu />
      <Tooltip />
    </>
  );
}

import { app, loadAccounts, loadLabels, reloadAll, reloadThreads, syncNow, showSettings } from './app';
import { showError, message } from './ui-state';
import { finishLogin, login } from './features/auth/accounts';
import { api } from './api/client';

/** Subscribes to /api/events; returns a disposer. */
export function connectEvents(onClosed: () => void): () => void {
  let debounce = 0, lost = false;
  const source = new EventSource('/api/events');
  const on = (name: string, fn: (data: any) => void) =>
    source.addEventListener(name, (e) => fn(JSON.parse((e as MessageEvent).data || 'null')));
  on('inbox:updated', () => {
    clearTimeout(debounce);
    debounce = window.setTimeout(() => { reloadThreads(); loadLabels(); }, 300);
  });
  on('sync:progress', (d) => app.set({ syncStatus: d?.account ? `Syncing ${d.account}…` : 'Syncing…' }));
  on('sync:complete', () => { app.set({ syncStatus: '' }); loadLabels(); });
  on('accounts:updated', async () => {
    const signedIn = finishLogin();
    await reloadAll();
    if (signedIn) { showSettings(); syncNow(); }
  });
  on('account:add:retry', (msg: string) => (login.get().dialog ? login.set({ error: msg }) : showError(msg)));
  on('account:add:error', (msg: string) => { finishLogin(); if (msg) message('Error', msg); });
  on('api:error', () => app.set((s) => ({ errCount: s.errCount + 1 })));
  // Events are not replayed: reload after a reconnect.
  source.onopen = () => { if (lost) { lost = false; app.set({ syncStatus: '' }); loadAccounts().then(() => { loadLabels(); reloadThreads(); }); } };
  source.onerror = () => {
    lost = true;
    api.session().catch(() => {}); // a 401 shows the token screen
    if (source.readyState === EventSource.CLOSED) setTimeout(onClosed, 5000);
  };
  return () => { clearTimeout(debounce); source.close(); };
}

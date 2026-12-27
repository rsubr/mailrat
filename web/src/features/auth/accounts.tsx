// Add-account flow: credentials.json upload, then Google sign-in by pasting the failed redirect URL.
import { useRef, useState } from 'react';
import { api } from '../../api/client';
import { app, loadAccounts } from '../../app';
import { openDialog, closeDialog, showError } from '../../ui-state';
import { Buttons } from '../../components/ui';
import { copyText } from '../../lib/platform';
import { createStore } from '../../lib/store';

/** Reports whether Google credentials are configured, for the Settings footer. */
export const credentials = createStore<{ configured: boolean | null }>({ configured: null });
export async function refreshCredentials(): Promise<boolean> {
  const configured = !!(await api.hasCredentials());
  credentials.set({ configured });
  return configured;
}

export function pickCredentials(after?: () => void) {
  const input = document.createElement('input');
  input.type = 'file';
  input.accept = '.json,application/json';
  input.onchange = async () => {
    const file = input.files?.[0];
    if (!file) return;
    try {
      await api.importCredentials(file);
      await refreshCredentials();
      after?.();
    } catch (e) { showError(e); }
  };
  input.click();
}

export async function addAccount() {
  try {
    if (await refreshCredentials()) return beginLogin();
  } catch (e) { return showError(e); }
  openDialog({
    title: 'Google credentials needed', width: 460,
    render: (close) => (
      <>
        <div className="dialog-text">
          <p>mailrat signs in through your own Google Cloud OAuth client.</p>
          <ol>
            <li>Enable the Gmail API and People API.</li>
            <li>Create an OAuth client ID of type “Desktop app”.</li>
            <li>On the OAuth consent screen, add your Google address as a test user.</li>
            <li>Set the consent screen to “In production”. While it is in “Testing”, sign-ins expire after 7 days.</li>
            <li>Download the client JSON and choose it here.</li>
          </ol>
        </div>
        <Buttons>
          <button type="button" className="btn" onClick={close}>Cancel</button>
          <button type="button" className="btn primary"
            onClick={() => pickCredentials(() => { close(); if (!app.get().accounts?.length) beginLogin(); })}>Choose credentials.json…</button>
        </Buttons>
      </>
    ),
  });
}

export const login = createStore<{ dialog: number; error: string }>({ dialog: 0, error: '' });

/** Closes the sign-in dialog without cancelling the sign-in on the server. */
export function finishLogin(): boolean {
  const id = login.get().dialog;
  if (!id) return false;
  login.set({ dialog: 0, error: '' });
  closeDialog(id);
  return true;
}

function SignIn({ authUrl, close }: { authUrl: string; close: () => void }) {
  const [url, setUrl] = useState('');
  const [copied, setCopied] = useState(false);
  const [busy, setBusy] = useState(false);
  const error = login.use((s) => s.error);
  const link = useRef<HTMLInputElement>(null);
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!url.trim()) return;
    setBusy(true);
    login.set({ error: '' });
    try {
      await api.submitLoginCode(url.trim());
      // accounts:updated closes this dialog; poll once in case the event was missed.
      setTimeout(() => login.get().dialog && loadAccounts(), 4000);
    } catch (err) { login.set({ error: (err as Error).message }); }
    setBusy(false);
  };
  return (
    <form className="dialog-form" onSubmit={submit}>
      <p>Finish signing in with Google in your browser. This window closes when you're done.</p>
      <div className="row-buttons">
        <a className="btn primary" href={authUrl} target="_blank" rel="noopener noreferrer">Open Browser</a>
        <button type="button" className="btn" onClick={() => {
          const ok = copyText(authUrl);
          setCopied(ok);
          if (!ok) link.current?.select();
        }}>{copied ? 'Copied' : 'Copy Link'}</button>
      </div>
      <input ref={link} type="text" readOnly value={authUrl} aria-label="Sign-in link" onFocus={(e) => e.target.select()} />
      <hr />
      <p className="hint">Browser on another device? After approving, copy the full address from its address bar (the page may fail to load) and paste it here.</p>
      <input type="text" autoFocus placeholder="Paste the address from the browser after sign-in" value={url} onChange={(e) => setUrl(e.target.value)} />
      {error && <div className="field-error">{error}</div>}
      <Buttons>
        <button type="button" className="btn" onClick={close}>Cancel</button>
        <button type="submit" className="btn primary" disabled={busy}>Continue</button>
      </Buttons>
    </form>
  );
}

export async function beginLogin() {
  if (login.get().dialog) return;
  try {
    const { authUrl } = await api.beginLogin();
    const id = openDialog({
      title: 'Sign in with Google', width: 480,
      render: (close) => <SignIn authUrl={authUrl} close={close} />,
      // Esc or Cancel; finishLogin zeroes `dialog` first, so success does not cancel.
      onClose: () => {
        if (login.get().dialog !== id) return;
        login.set({ dialog: 0, error: '' });
        api.cancelLogin().catch(showError);
      },
    });
    login.set({ dialog: id, error: '' });
  } catch (e) { showError(e); }
}

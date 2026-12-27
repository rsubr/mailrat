import { useState } from 'react';
import { api } from '../../api/client';

export function TokenScreen({ initialError, onDone }: { initialError: string; onDone: () => void }) {
  const [token, setToken] = useState('');
  const [error, setError] = useState(initialError);
  const [busy, setBusy] = useState(false);
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    try {
      // Accept the bare token or the whole printed link.
      await api.login(token.trim().replace(/^.*#token=/, ''));
      onDone();
    } catch (err) { setError((err as Error).message); setBusy(false); }
  };
  return (
    <form className="token-screen" onSubmit={submit}>
      <h2>mailrat</h2>
      <p>Enter the access token printed by the mailrat server, or open the link it printed.</p>
      <input type="password" autoFocus aria-label="Access token" placeholder="Access token" value={token} onChange={(e) => setToken(e.target.value)} />
      {error && <div className="field-error">{error}</div>}
      <button type="submit" className="btn primary" disabled={busy || !token.trim()}>Continue</button>
    </form>
  );
}

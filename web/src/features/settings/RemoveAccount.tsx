import { useState } from 'react';
import { app, selectAccount, reloadAll, UNIFIED } from '../../app';
import { api } from '../../api/client';
import type { Account } from '../../api/types';
import { openDialog, showError } from '../../ui-state';
import { Buttons } from '../../components/ui';

const PermissionsLink = () => (
  <a href="https://myaccount.google.com/permissions" target="_blank" rel="noreferrer">myaccount.google.com/permissions</a>
);

async function removeAccount(a: Account, revoke: boolean) {
  try {
    const { revokeFailed } = await api.removeAccount(a.ID, revoke);
    if (revokeFailed) revokeWarning(a.Email);
    if (app.get().account === a.ID) selectAccount(UNIFIED);
    await reloadAll();
  } catch (e) { showError(e); }
}

const revokeWarning = (email: string) =>
  openDialog({
    title: 'Google access not revoked',
    render: (close) => (
      <>
        <div className="dialog-text">
          <p>{email} was removed, but revoking Google access failed. Revoke it yourself at <PermissionsLink />.</p>
        </div>
        <Buttons><button type="button" className="btn primary" onClick={close}>OK</button></Buttons>
      </>
    ),
  });

function Confirm({ a, close }: { a: Account; close: () => void }) {
  const [revoke, setRevoke] = useState(false);
  return (
    <>
      <div className="dialog-text">
        <p>Delete {a.Email} and all its local mail?</p>
        <p>Deleting the account does not revoke mailrat's access to your Google account. To remove that access, revoke it below or at <PermissionsLink />.</p>
        <p>Revoking also signs out every other device or app using the same Google credentials for this account.</p>
      </div>
      <label className="check-row">
        <input type="checkbox" className="check" checked={revoke} onChange={(e) => setRevoke(e.target.checked)} />
        Also revoke Google access
      </label>
      <Buttons>
        <button type="button" className="btn" autoFocus onClick={close}>Cancel</button>
        <button type="button" className="btn danger" onClick={() => { close(); removeAccount(a, revoke); }}>Remove</button>
      </Buttons>
    </>
  );
}

export const removeAccountDialog = (a: Account) =>
  openDialog({ title: 'Remove account', render: (close) => <Confirm a={a} close={close} /> });

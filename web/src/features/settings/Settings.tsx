import { useEffect, useRef, useState } from 'react';
import { app, loadAccounts, reloadAll, accountLabel, logClientError, reloadImages } from '../../app';
import { api } from '../../api/client';
import type { Account, GlobalSettings, SyncConfig } from '../../api/types';
import { confirmDialog, message, showError, ui } from '../../ui-state';
import { Window } from '../../components/Window';
import { removeAccountDialog } from './RemoveAccount';
import { addAccount, credentials, pickCredentials, refreshCredentials } from '../auth/accounts';

function AccountCard({ a }: { a: Account }) {
  const [name, setName] = useState(a.DisplayName);
  const [period, setPeriod] = useState('all');
  useEffect(() => { api.accountSettings(a.ID).then((s) => setPeriod(s.SyncPeriod || 'all'), showError); }, [a.ID]);
  const rename = async (e: React.FormEvent) => {
    e.preventDefault();
    try { await api.renameAccount(a.ID, name.trim()); await loadAccounts(); } catch (err) { showError(err); }
  };
  const refetch = () => confirmDialog('Refetch all mail',
    `This deletes all local mail for ${a.Email} and downloads it again. Local changes that have not synced will be lost.`,
    async () => {
      try {
        await api.refetchAccount(a.ID);
        message('Refetching', `Downloading all mail for ${a.Email} again. This can take a while; progress shows in the sidebar.`);
        reloadAll();
      } catch (e) { showError(e); }
    });
  const remove = () => removeAccountDialog(a);
  return (
    <div className="acct-card">
      <h3>{a.DisplayName ? `${a.DisplayName}  ·  ${a.Email}` : a.Email}</h3>
      <form className="field" onSubmit={rename}>
        <label htmlFor={'n' + a.ID}>Name</label>
        <input id={'n' + a.ID} type="text" placeholder="Display name" value={name} onChange={(e) => setName(e.target.value)} />
        <button type="submit" className="btn">Rename</button>
      </form>
      <div className="field">
        <label htmlFor={'p' + a.ID}>Sync mail from</label>
        <select id={'p' + a.ID} value={period} onChange={(e) => {
          setPeriod(e.target.value);
          api.setAccountSettings({ AccountID: a.ID, SyncPeriod: e.target.value }).catch(showError);
        }}>
          <option value="all">All time</option><option value="1y">Past year</option><option value="90d">Past 90 days</option><option value="30d">Past 30 days</option>
        </select>
      </div>
      <div className="row-buttons end">
        <button type="button" className="btn" onClick={refetch}>Refetch all mail</button>
        <button type="button" className="btn danger" onClick={remove}>Remove</button>
      </div>
    </div>
  );
}

function AccountsTab({ accounts }: { accounts: Account[] }) {
  const configured = credentials.use((s) => s.configured);
  useEffect(() => { refreshCredentials().catch(showError); }, []);
  return (
    <>
      <div className="tab-scroll">
        {accounts.length ? accounts.map((a) => <AccountCard key={a.ID + a.DisplayName} a={a} />) : <p>No accounts yet. Add a Google account to get started.</p>}
      </div>
      <div className="row-buttons">
        <button type="button" className="btn primary" onClick={addAccount}>Add Account…</button>
        <button type="button" className="btn" onClick={() => pickCredentials()}>Import credentials.json…</button>
        <span>Google credentials: {configured ? 'configured' : 'not configured'}</span>
      </div>
    </>
  );
}

function SyncRow({ accountId, config }: { accountId: string; config: SyncConfig }) {
  const [mode, setMode] = useState(config.Mode || 'all');
  const [value, setValue] = useState(String(config.Value || 30));
  const timer = useRef(0);
  useEffect(() => () => clearTimeout(timer.current), []);
  const valid = /^\d+$/.test(value) && +value >= 1;
  const save = (m: SyncConfig['Mode'], v: string) => {
    clearTimeout(timer.current);
    if (m !== 'all' && !(/^\d+$/.test(v) && +v >= 1)) return;
    api.setSyncConfig(accountId, { ...config, Mode: m, Value: m === 'all' ? 0 : +v }).catch(showError);
  };
  return (
    <div className="sync-row">
      <span className="sync-name">{config.LabelName}</span>
      <select aria-label={`${config.LabelName} sync mode`} value={mode} onChange={(e) => { const m = e.target.value as SyncConfig['Mode']; setMode(m); save(m, value); }}>
        <option value="all">Everything</option><option value="days">Last N days</option><option value="count">Last N emails</option>
      </select>
      <input className="num" aria-label={`${config.LabelName} sync value`} inputMode="numeric" style={{ visibility: mode === 'all' ? 'hidden' : 'visible' }} value={value}
        onChange={(e) => {
          const v = e.target.value;
          setValue(v);
          clearTimeout(timer.current);
          timer.current = window.setTimeout(() => save(mode, v), 700);
        }} />
      {mode !== 'all' && !valid && <span className="field-error">enter a number of 1 or more</span>}
    </div>
  );
}

function LabelsTab({ accounts }: { accounts: Account[] }) {
  const [account, setAccount] = useState(accounts[0]?.ID ?? '');
  const [configs, setConfigs] = useState<SyncConfig[]>([]);
  const id = accounts.some((a) => a.ID === account) ? account : (accounts[0]?.ID ?? '');
  useEffect(() => {
    setConfigs([]);
    let live = true;
    if (id) api.syncConfigs(id).then((c) => live && setConfigs(c), showError);
    return () => { live = false; };
  }, [id]);
  if (!accounts.length) return <p>Add an account to choose what to sync.</p>;
  return (
    <>
      <p>Choose how much mail to keep synced per label. Older mail loads on demand as you scroll.</p>
      <select aria-label="Account" value={id} onChange={(e) => setAccount(e.target.value)}>
        {accounts.map((a) => <option key={a.ID} value={a.ID}>{a.Email}</option>)}
      </select>
      <div className="tab-scroll">{configs.map((c) => <SyncRow key={id + c.LabelID} accountId={id} config={c} />)}</div>
    </>
  );
}

function GeneralTab({ accounts }: { accounts: Account[] }) {
  const [s, setS] = useState<GlobalSettings | null>(null);
  useEffect(() => { api.settings().then(setS, (e) => { logClientError(`could not load settings: ${e.message}`); showError(e); }); }, []);
  if (!s) return null;
  const save = (patch: Partial<GlobalSettings>) => {
    const next = { ...s, ...patch };
    setS(next);
    api.setSettings(next).then(patch.ImageMode ? reloadImages : undefined, showError);
  };
  return (
    <>
      <div className="field wide">
        <label htmlFor="freq">Check for new mail</label>
        <select id="freq" value={s.SyncFrequency || '15m'} onChange={(e) => save({ SyncFrequency: e.target.value })}>
          <option value="15m">Every 15 minutes</option><option value="1h">Every hour</option><option value="manual">Manually</option>
        </select>
      </div>
      <div className="field wide">
        <label htmlFor="images">Image loading</label>
        <select id="images" value={s.ImageMode || 'secure'} onChange={(e) => save({ ImageMode: e.target.value as GlobalSettings['ImageMode'] })}>
          <option value="off">Do not load images</option><option value="secure">Secure loading</option><option value="always">Always load external images</option>
        </select>
      </div>
      <div className="field wide">
        <label htmlFor="from">Send new mail from</label>
        <select id="from" value={s.DefaultAccountID} onChange={(e) => save({ DefaultAccountID: e.target.value })}>
          {!accounts.some((a) => a.ID === s.DefaultAccountID) && <option value={s.DefaultAccountID}></option>}
          {accounts.map((a) => <option key={a.ID} value={a.ID} title={accountLabel(a)}>{a.Email}</option>)}
        </select>
      </div>
    </>
  );
}

const TABS = ['Accounts', 'Labels', 'General'] as const;
let lastTab: (typeof TABS)[number] = 'Accounts';

export function Settings() {
  const accounts = app.use((s) => s.accounts) ?? [];
  const [tab, setTab] = useState(lastTab);
  const Body = { Accounts: AccountsTab, Labels: LabelsTab, General: GeneralTab }[tab];
  return (
    <Window id="settings" title="Settings" width={620} height={460} escCloses onClose={() => ui.set({ settings: false })}>
      <div className="tabs" role="tablist">
        {TABS.map((t) => <button type="button" role="tab" aria-selected={t === tab} key={t} onClick={() => { lastTab = t; setTab(t); }}>{t}</button>)}
      </div>
      <div className="tab-body"><Body accounts={accounts} /></div>
    </Window>
  );
}

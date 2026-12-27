import { app, UNIFIED, accountLabel, selectAccount, selectLabel, toggleSidebar, toggleLabelsSection, toggleTheme, appTheme, compose, showContacts, showSettings, syncNow } from '../../app';
import { Avatar, Icon, IconButton, noFocus } from '../../components/ui';
import { mailboxes, userLabelRows, SYSTEM_ICONS, type LabelRow } from '../../lib/labels';
import type { Label } from '../../api/types';
import { showErrorLog } from '../dialogs';

export function Sidebar() {
  const s = app.use((x) => x);
  const { mini } = s;
  const accounts = s.accounts ?? [];
  const { favorites, user } = mailboxes(s.labels);
  const inbox: Label = { ID: 'INBOX', Name: 'Inbox', Type: 'system', TextColor: '', BackgroundColor: '' };
  const active = (id: string) => !s.search && s.label === id;

  const icon = (l: Label) => {
    const [name, color] = SYSTEM_ICONS[l.ID] ?? ['tag', l.BackgroundColor || 'var(--subtle)'];
    return <Icon name={name} color={color} />;
  };
  const navRow = (l: Label, row?: LabelRow) => (
    <button type="button" key={l.ID} className={'navrow' + (active(l.ID) ? ' active' : '')} onMouseDown={noFocus}
      style={row ? { paddingLeft: 4 + row.depth * 16 } : undefined} aria-current={active(l.ID)}
      onClick={() => {
        if (row?.hasChildren) {
          const openLabels = new Set(s.openLabels);
          openLabels.has(l.Name) ? openLabels.delete(l.Name) : openLabels.add(l.Name);
          app.set({ openLabels });
        }
        selectLabel(l.ID);
      }}>
      <span className="disclosure">{row?.hasChildren && <Icon name={row.open ? 'chevrondown' : 'chevron'} size={14} />}</span>
      {icon(l)}
      {!mini && <span className="navname">{row ? row.leaf : l.Name}</span>}
      {!mini && !!s.unread[l.ID] && <span className="count">{s.unread[l.ID]}</span>}
    </button>
  );

  const tile = (id: string, name: string, avatar: React.ReactNode) => (
    <button type="button" key={id} className={(mini ? 'badge' : 'tile') + (s.account === id ? ' active' : '')} onMouseDown={noFocus}
      onClick={() => selectAccount(id)} aria-label={name}>
      {avatar}
      {!mini && <span className="tile-name">{name}</span>}
    </button>
  );
  const size = 26;
  const tiles = [
    tile(UNIFIED, 'Unified', <span className="avatar" style={{ width: size, height: size, background: '#0a84ff' }}><Icon name="inbox" size={16} color="#fff" /></span>),
    ...accounts.map((a) => tile(a.ID, a.DisplayName || a.Email.split('@')[0],
      <Avatar seed={a.Email} label={mini ? accountLabel(a) : a.DisplayName || a.Email.split('@')[0]} size={size} />)),
  ];

  const dark = appTheme(s) === 'dark';
  const footerButtons = (
    <>
      <IconButton icon="person" tip="Contacts" onClick={showContacts} />
      <IconButton icon="settings" tip="Settings" onClick={showSettings} />
      <IconButton icon={dark ? 'sun' : 'moon'} tip="Toggle app theme" onClick={toggleTheme} />
    </>
  );
  const errorBadge = s.errCount > 0 && (
    <button type="button" className="errbadge" data-tip="Error Log" aria-label="Error Log" onClick={showErrorLog}>
      <Icon name="warning" size={16} />{s.errCount}
    </button>
  );
  const sync = <IconButton icon="sync" tip={s.syncStatus || 'Check for new mail'} spin={!!s.syncStatus} onClick={syncNow} />;

  if (mini) {
    return (
      <nav className="sidebar mini">
        <IconButton icon="menu" tip="Expand sidebar" onClick={toggleSidebar} />
        <IconButton icon="compose" tip="New message" onClick={() => compose()} />
        {tiles}
        <div className="navlist">{[inbox, ...favorites].map((l) => navRow(l))}</div>
        <div className="footer">{footerButtons}{errorBadge}{sync}</div>
      </nav>
    );
  }
  return (
    <nav className="sidebar">
      <div className="side-top">
        <IconButton icon="menu" tip="Collapse sidebar" onClick={toggleSidebar} />
        <IconButton icon="compose" tip="New message" onClick={() => compose()} />
      </div>
      <div className="tiles">{tiles}</div>
      <div className="navlist">
        <div className="caption">Inboxes</div>
        {navRow(inbox)}
        <div className="caption">Favorites</div>
        {favorites.map((l) => navRow(l))}
        {user.length > 0 && (
          <button type="button" className="caption labels-head" onMouseDown={noFocus} onClick={toggleLabelsSection} aria-expanded={!s.labelsHidden}>
            <span className="disclosure"><Icon name={s.labelsHidden ? 'chevron' : 'chevrondown'} size={14} /></span>Labels
          </button>
        )}
        {!s.labelsHidden && userLabelRows(user, s.openLabels).map((r) => navRow(r.label, r))}
      </div>
      <div className="footer">
        {footerButtons}
        <span className="status">{s.syncStatus}</span>
        {errorBadge}
        {sync}
      </div>
    </nav>
  );
}

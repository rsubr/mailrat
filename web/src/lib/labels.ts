import type { Label } from '../api/types';
import type { IconName } from '../components/icons';
import { contrastText } from './format';

const HIDDEN = new Set(['UNREAD', 'CATEGORY_PERSONAL', 'CATEGORY_SOCIAL', 'CATEGORY_PROMOTIONS', 'CATEGORY_UPDATES', 'CATEGORY_FORUMS',
  'YELLOW_STAR', 'BLUE_STAR', 'RED_STAR', 'PURPLE_STAR', 'GREEN_STAR', 'RED_BANGBANG', 'ORANGE_GUILLEMET', 'GREEN_CHECK', 'BLUE_INFO',
  'PURPLE_QUESTION', 'GREEN_CIRCLE', 'ORANGE_CIRCLE', 'RED_CIRCLE', 'PURPLE_CIRCLE', 'CHAT', 'IMPORTANT']);
const FAVORITES = ['STARRED', 'DRAFT', 'SENT', 'ALL_MAIL', 'SPAM', 'TRASH'];
const SYSTEM_NAMES: Record<string, string> = { INBOX: 'Inbox', STARRED: 'Starred', DRAFT: 'Drafts', SENT: 'Sent', ALL_MAIL: 'All Mail', SPAM: 'Spam', TRASH: 'Trash', IMPORTANT: 'Important' };

export const SYSTEM_ICONS: Record<string, [IconName, string]> = {
  INBOX: ['inbox', '#0a84ff'], STARRED: ['star', '#ffd60a'], DRAFT: ['draft', '#64d2ff'], SENT: ['send', '#30d158'],
  ALL_MAIL: ['allmail', '#bf5af2'], IMPORTANT: ['important', '#ff9f0a'], SPAM: ['spam', '#ff9f0a'], TRASH: ['trash', '#ff453a'],
};

export const labelName = (labels: Label[], id: string) => SYSTEM_NAMES[id] ?? labels.find((l) => l.ID === id)?.Name ?? id;

export function userLabels(labels: Label[]): Label[] {
  const key = (l: Label) => l.Name.toLowerCase();
  return labels.filter((l) => l.Type === 'user').sort((a, b) => (key(a) < key(b) ? -1 : key(a) > key(b) ? 1 : 0));
}

export function mailboxes(labels: Label[]): { favorites: Label[]; user: Label[] } {
  const byId = new Map(labels.map((l) => [l.ID, l]));
  const favorites: Label[] = [];
  for (const id of FAVORITES) {
    const l = byId.get(id) ?? (id === 'ALL_MAIL' ? null : { ID: id, Name: SYSTEM_NAMES[id], Type: 'system', TextColor: '', BackgroundColor: '' });
    if (l) favorites.push({ ...l, Name: SYSTEM_NAMES[id] });
  }
  for (const l of labels) if (l.ID !== 'INBOX' && !FAVORITES.includes(l.ID) && !HIDDEN.has(l.ID) && l.Type !== 'user') favorites.push(l);
  return { favorites, user: userLabels(labels) };
}

export interface LabelRow { label: Label; depth: number; leaf: string; hasChildren: boolean; open: boolean }
/** Visible rows of the "Parent/Child" tree: a row shows only if every "/" prefix is expanded. */
export function userLabelRows(user: Label[], openSet: Set<string>): LabelRow[] {
  const names = new Set(user.map((l) => l.Name));
  const rows: LabelRow[] = [];
  for (const l of user) {
    const parts = l.Name.split('/');
    let visible = true;
    for (let i = 1; i < parts.length; i++) {
      const prefix = parts.slice(0, i).join('/');
      if (!openSet.has(prefix) || !names.has(prefix)) visible = false;
    }
    if (!visible) continue;
    rows.push({ label: l, depth: parts.length - 1, leaf: parts[parts.length - 1], hasChildren: user.some((o) => o.Name.startsWith(l.Name + '/')), open: openSet.has(l.Name) });
  }
  return rows;
}

/** Reader chip colours. */
export function chipColors(l: Label): { background: string; color: string } {
  const background = l.BackgroundColor || '#e7e7e7';
  return { background, color: l.TextColor || contrastText(background) };
}

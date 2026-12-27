import type * as T from './types';

export class ApiError extends Error {
  constructor(public status: number, message: string) { super(message); }
}

let onUnauthorized = () => {};
export const setUnauthorizedHandler = (fn: () => void) => { onUnauthorized = fn; };

type Query = Record<string, string | number | undefined>;
export function url(path: string, q?: Query): string {
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(q ?? {})) if (v !== undefined && v !== '') p.set(k, String(v));
  const s = p.toString();
  return '/api' + path + (s ? '?' + s : '');
}

async function raw(method: string, path: string, opts: { query?: Query; body?: unknown; form?: FormData } = {}): Promise<Response> {
  const headers: Record<string, string> = {};
  if (method !== 'GET') headers['X-Mailrat'] = '1';
  let body: BodyInit | undefined = opts.form;
  if (opts.body !== undefined) { headers['Content-Type'] = 'application/json'; body = JSON.stringify(opts.body); }
  const res = await fetch(url(path, opts.query), { method, headers, body, credentials: 'same-origin' });
  if (!res.ok) {
    let msg = res.statusText || `HTTP ${res.status}`;
    try { const j = await res.json(); if (j?.error) msg = j.error; } catch { /* not JSON */ }
    if (res.status === 401 && path !== '/session') onUnauthorized();
    throw new ApiError(res.status, msg);
  }
  return res;
}

async function json<R>(method: string, path: string, opts?: Parameters<typeof raw>[2]): Promise<R> {
  const text = await (await raw(method, path, opts)).text();
  return (text ? JSON.parse(text) : null) as R;
}
const get = <R>(path: string, query?: Query) => json<R>('GET', path, { query });
const post = <R = void>(path: string, body?: unknown) => json<R>('POST', path, { body });
const put = (path: string, body: unknown) => json<void>('PUT', path, { body });
const del = (path: string, query?: Query) => json<void>('DELETE', path, { query });
const list = async <R>(p: Promise<R[] | null>) => (await p) ?? [];
/** Accepts a bare value or a one-field wrapper object. */
const unwrap = <R>(v: unknown, type: string): R =>
  (v !== null && typeof v === 'object' ? Object.values(v as object).find((x) => typeof x === type) : v) as R;

export interface ThreadQuery { accountId: string; labelId?: string; q?: string; filter?: string; limit?: number; offset?: number }
const ref = (accountId: string, threadId: string) => ({ accountId, threadId });
const msg = (accountId: string, messageId: string) => ({ accountId, messageId });

export const api = {
  session: () => get('/session'),
  login: (token: string) => post('/session', { token }),
  logout: () => del('/session'),
  hasCredentials: async () => unwrap<boolean>(await get('/credentials'), 'boolean'),
  importCredentials: (file: File) => { const form = new FormData(); form.append('file', file); return json<void>('POST', '/credentials', { form }); },
  beginLogin: () => post<{ authUrl: string }>('/login'),
  submitLoginCode: (redirectUrl: string) => post('/login/code', { redirectUrl }),
  cancelLogin: () => del('/login'),

  accounts: () => list(get<T.Account[] | null>('/accounts')),
  renameAccount: (accountId: string, name: string) => json<void>('PATCH', '/accounts', { body: { accountId, name } }),
  removeAccount: (accountId: string, revoke: boolean) =>
    json<{ revokeFailed: boolean }>('DELETE', '/accounts', { query: { accountId, revoke: revoke ? 1 : undefined } }),
  refetchAccount: (accountId: string) => post('/accounts/refetch', { accountId }),
  accountSettings: (accountId: string) => get<T.AccountSettings>('/accounts/settings', { accountId }),
  setAccountSettings: (s: T.AccountSettings) => put('/accounts/settings', s),
  settings: () => get<T.GlobalSettings>('/settings'),
  setSettings: (s: T.GlobalSettings) => put('/settings', s),
  syncConfigs: (accountId: string) => list(get<T.SyncConfig[] | null>('/sync-configs', { accountId })),
  setSyncConfig: (accountId: string, item: T.SyncConfig) => put('/sync-configs', { accountId, item }),
  signature: async (accountId: string, from: string) => unwrap<string>(await get('/accounts/signature', { accountId, from }), 'string') ?? '',

  threads: (q: ThreadQuery) => list(get<T.Thread[] | null>('/threads', { ...q })),
  loadOlder: (accountId: string, labelId: string) => post<{ added: number }>('/threads/older', { accountId, labelId }),
  thread: (accountId: string, threadId: string) => list(get<T.Message[] | null>('/thread', ref(accountId, threadId))),
  message: (accountId: string, messageId: string) => get<T.Message>('/message', msg(accountId, messageId)),
  messageHeaders: (accountId: string, messageId: string) => get<T.Message>('/message/headers', msg(accountId, messageId)),
  messageBody: (accountId: string, messageId: string, theme: 'light' | 'dark', loadImages: boolean) =>
    get<T.MessageBody>('/message/body', { ...msg(accountId, messageId), theme, ...(loadImages ? { load: '1' } : {}) }),
  loadImage: (accountId: string, messageId: string, k: string) =>
    post<{ state: T.ImageState }>('/image/load', { ...msg(accountId, messageId), k }),
  attachmentUrl: (accountId: string, messageId: string, attachmentId: string, disposition: 'inline' | 'attachment') =>
    url('/attachment', { accountId, messageId, attachmentId, disposition }),
  markRead: (a: string, m: string) => post('/messages/read', msg(a, m)),
  markUnread: (a: string, m: string) => post('/messages/unread', msg(a, m)),
  trash: (a: string, t: string) => post('/threads/trash', ref(a, t)),
  untrash: (a: string, t: string) => post('/threads/untrash', ref(a, t)),
  archive: (a: string, t: string) => post('/threads/archive', ref(a, t)),
  spam: (a: string, t: string) => post('/threads/spam', ref(a, t)),
  notSpam: (a: string, t: string) => post('/threads/not-spam', ref(a, t)),
  setThreadLabel: (a: string, t: string, labelId: string, on: boolean) => post('/threads/label', { ...ref(a, t), labelId, on }),
  labels: (accountId: string) => list(get<T.Label[] | null>('/labels', { accountId })),
  createLabel: (accountId: string, name: string) => post<T.Label>('/labels', { accountId, name }),
  unreadCounts: async (accountId: string) => (await get<Record<string, number> | null>('/labels/unread', { accountId })) ?? {},
  sync: (accountId: string) => post('/sync', { accountId }),
  errors: () => list(get<T.APIErrorEntry[] | null>('/errors')),
  clearErrors: () => del('/errors'),

  /** Multipart upload with progress (fetch has no upload progress events). */
  upload: (file: File, onProgress: (fraction: number) => void) =>
    new Promise<T.Upload>((resolve, reject) => {
      const xhr = new XMLHttpRequest();
      xhr.open('POST', '/api/uploads');
      xhr.setRequestHeader('X-Mailrat', '1');
      xhr.upload.onprogress = (e) => e.lengthComputable && onProgress(e.loaded / e.total);
      xhr.onerror = () => reject(new ApiError(0, 'upload failed'));
      xhr.onload = () => {
        let j: any = null;
        try { j = JSON.parse(xhr.responseText); } catch { /* not JSON */ }
        if (xhr.status >= 200 && xhr.status < 300 && j) resolve(Array.isArray(j) ? j[0] : j);
        else { if (xhr.status === 401) onUnauthorized(); reject(new ApiError(xhr.status, j?.error ?? xhr.statusText)); }
      };
      const form = new FormData();
      form.append('file', file);
      xhr.send(form);
    }),
  removeUpload: (id: string) => del('/uploads', { id }),
  prefill: (accountId: string, messageId: string, mode: 'reply' | 'reply-all' | 'forward') =>
    get<T.Outbound>('/compose/prefill', { accountId, messageId, mode }),
  saveDraft: (localId: string, m: unknown) => post<{ localId: string }>('/drafts', { localId, msg: m }),
  openDraft: (accountId: string, messageId: string) => post<T.Outbound>('/drafts/open', { accountId, messageId }),
  discardDraft: (accountId: string, localId: string) => del('/drafts', { accountId, localId }),
  send: (m: unknown) => post('/send', m),

  contacts: (accountId: string) => list(get<T.Contact[] | null>('/contacts', { accountId })),
  searchContacts: (accountId: string, q: string, limit: number) => list(get<T.Contact[] | null>('/contacts/search', { accountId, q, limit })),
  frequent: (accountId: string, limit: number) => list(get<T.Contact[] | null>('/contacts/frequent', { accountId, limit })),
  saveContact: (c: Partial<T.Contact>) => post<T.Contact>('/contacts', c),
  deleteContact: (accountId: string, id: string) => del('/contacts', { accountId, id }),
};

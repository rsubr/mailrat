# MailRat web UI (branch `wails-ui`) - design

## 1. Goal and decisions

Bring back the Wails-era UI as a React app, served by a Go web backend on this Linux server at
`http://100.122.132.2:9000` (tailscale), used from a browser on macOS or any other OS. Two Gmail
accounts are signed in from that browser. Improve HTML mail rendering and compose.

The native Fyne app (`cmd/mailrat`) stays unchanged and buildable. The web server is a second binary,
`cmd/mailrat-web`, over the same `internal/desktop` facade.

### Architecture: plain Go `net/http` + JSON + SSE, Vite React app embedded in the binary

Wails was checked and rejected (Context7 docs plus the v3.2.0 module source).

- Wails v2 serves a normal browser only through `wails dev` (a development server on localhost:34115).
- Wails v3.2.0 has a documented server mode (`-tags server`), so it can serve remote browsers. It does
  not fit here:
  - No built-in authentication.
  - `pkg/application/application_server.go` `createHandler` registers `/wails/events` and
    `/wails/stream/ws` on its own mux, outside the asset server. `AssetOptions.Middleware` therefore
    cannot put a token check on the event WebSocket, and there is no hook to wrap the whole handler.
  - `host_guard_server.go` checks the Host header only for loopback binds. We bind a tailscale IP, so
    a DNS-rebound page would pass the same-origin check.
  - Binary downloads and uploads (attachments, inline images) need plain HTTP handlers anyway.

`net/http` needs no new Go dependency and gives one middleware chain over every route. The old Wails
`web` subcommand already used this shape (`git show cee768a~1:cmd/mailrat/main.go`).

## 2. Current state (verified on this server)

- Toolchain: Go 1.27.4, Node 26.14.0, npm 11.21.3, gcc and GL headers, Playwright Chromium in
  `~/.cache/ms-playwright`. Nothing listens on :9000.
- Backend packages (`accounts`, `contacts`, `desktop`, `gmail`, `mail`, `mail/darkmode`, `storage`,
  `sync`) have no Fyne or cgo dependency. With `CGO_ENABLED=0`, `go vet` and `go test` pass
  (238 tests). SQLite is `modernc.org/sqlite` (pure Go).
- UI-only, with cgo or OS dependencies: `internal/ui` (Fyne), `internal/richclip`. The web binary must
  not import them.
- `internal/desktop.App` is the facade. The native UI depends on it through `internal/ui/backend.go`.
- Data: `$MAILRAT_DATA_DIR`, else `~/.mailrat` (neither `~/.mailrat` nor any config exists yet).
  `mailrat.db` (mail, contacts, OAuth tokens in plaintext, chmod 0600; no keychain) and
  `credentials.json`.

### Old frontend (last commit containing it: `cee768a~1` = `ac57e37`)

Files under `cmd/mailrat/frontend/`: `index.html` (1291 lines, Alpine + Tailwind runtime), `js/app.js`
(995), `css/app.css`, `css/icons.svg`, `js/wails-compat.js`.

Reuse: colour tokens in `app.css` (light and dark), `icons.svg`, the three-pane layout, and the
behaviours in `app.js` (per-folder list cache, instant folder switching, recipient chips and
autocomplete, send-and-archive, attachment viewer, error log). Do not reuse Alpine, the Tailwind
runtime, the Wails shim or its unauthenticated server.

Read with `git show cee768a~1:cmd/mailrat/frontend/<file>`.

## 3. Package layout

```
cmd/mailrat-web/main.go      flags, start desktop.App, serve, graceful shutdown
internal/web/
  server.go                  mux, middleware chain, embed of dist/
  auth.go                    access token, session cookie, Host and CSRF checks
  events.go                  SSE hub
  api_accounts.go            session, credentials, login, accounts, settings
  api_mail.go                threads, messages, actions, labels, sync, errors
  api_compose.go             uploads, reply/forward prefill, drafts, send
  api_contacts.go
  files.go                   attachment and inline-image download
  dist/                      Vite output (gitignored except .gitkeep), //go:embed all:dist
web/                         Vite + React + TypeScript source
  src/api/  src/components/  src/features/{sidebar,list,reader,compose,settings,contacts}/
internal/desktop/reply.go    reply/forward/quote logic moved from internal/ui/format.go
```

Frontend: React 19, Vite 8 (current npm versions 19.3.1 and 8.4.6), TipTap for compose, DOMPurify for
incoming HTML, plain CSS from the old tokens. No router or state library unless a task needs one.
Check TipTap and Vite APIs in Context7 before writing code against them.

Small changes to `internal/desktop`:

- `App.Ready() error`: `Start` only logs when the database fails to open; the server must exit instead.
- An option to not open a browser on `BeginLogin` (the server must not run `xdg-open`). Do not use
  `MAILRAT_OAUTH_HEADLESS`, which also starts the file-based handoff.

## 4. API

JSON over `/api`. DTOs are the existing structs in `internal/desktop/types.go`; they have no json tags,
so field names are the Go names (`AccountID`, `ThreadID`, ...). TypeScript types mirror them.
`accountId=unified` means all accounts. IDs travel as query or body fields, not path segments
(attachment IDs can be `name:<filename>`). Errors: non-2xx with `{"error": "..."}`.
All non-GET requests require header `X-Mailrat: 1`.

### Session, accounts, settings

| Method and path | Backend call / behaviour |
|---|---|
| `POST /api/session` `{token}` | set session cookie |
| `GET /api/session` | 200 or 401 |
| `DELETE /api/session` | clear cookie |
| `GET /api/credentials` | `HasCredentials` |
| `POST /api/credentials` (multipart `file`) | write to temp file, `ImportCredentials`, delete temp. Max 64 KiB |
| `POST /api/login` | `BeginLogin`, returns `{authUrl}` |
| `POST /api/login/code` `{redirectUrl}` | `SubmitLoginCode` |
| `DELETE /api/login` | `CancelLogin` |
| `GET /api/accounts` | `GetAccounts` |
| `PATCH /api/accounts` `{accountId,name}` | `RenameAccount` |
| `DELETE /api/accounts?accountId=` | `RemoveAccount` |
| `POST /api/accounts/refetch` | `RefetchAccount` |
| `GET, PUT /api/accounts/settings` | `Get/SetAccountSettings` |
| `GET, PUT /api/settings` | `Get/SetGlobalSettings` |
| `GET, PUT /api/sync-configs` | `GetSyncConfigs`, `SetSyncConfig` |
| `GET /api/accounts/signature?accountId=&from=` | `Signature` |
| `GET /api/accounts/aliases?accountId=` | `Aliases` |

`OpenLoginBrowser` is not exposed; the browser opens `authUrl` itself.

### Mail

| Method and path | Backend call |
|---|---|
| `GET /api/threads?accountId=&labelId=&q=&filter=&limit=&offset=` | `GetInbox` (no labelId), `GetLabelThreads`, `SearchInbox` (q), `FilterThreads` (filter=unread, starred, attachments) |
| `POST /api/threads/older` `{accountId,labelId}` | `LoadOlder`, returns `{added}` |
| `GET /api/thread?accountId=&threadId=` | `GetThread` |
| `GET /api/message?accountId=&messageId=` | `GetMessage` (fetches the body on demand) |
| `GET /api/message/body?accountId=&messageId=&theme=light\|dark[&load=1]` | display HTML: `cid:` rewritten to file URLs, remote images to `/api/image`, `darkmode.Adapt` for dark |
| `GET /api/image?k=` | a cached remote image; never fetches |
| `POST /api/image/load` | fetch one image of a stored message, returns `{state}` |
| `GET /api/attachment?accountId=&messageId=&attachmentId=&disposition=` | `GetAttachmentData`, binary |
| `POST /api/messages/read`, `/unread` | `MarkMessageRead`, `MarkMessageUnread` |
| `POST /api/threads/trash`, `/untrash` | `TrashThread`, `UndoTrashThread` (10 s window) |
| `POST /api/threads/archive`, `/spam`, `/not-spam` | `ArchiveThread`, `MarkThreadSpam`, `MarkThreadNotSpam` |
| `POST /api/threads/label` `{accountId,threadId,labelId,on}` | `SetThreadLabel` (also star, important) |
| `GET, POST /api/labels` | `GetLabels`, `CreateLabel` |
| `GET /api/labels/unread?accountId=` | `GetLabelUnreadCounts` |
| `POST /api/sync` `{accountId}` | `Sync` in a goroutine, returns 202 |
| `GET, DELETE /api/errors` | `GetAPIErrors`, `ClearAPIErrors` |

Bulk actions are repeated single calls from the client, as in the native app. `DrainPendingOps`,
`Start` and `Shutdown` are server-internal.

### Wire format details (implemented; the frontend relies on these)

- DTO bodies and responses use Go field names (`AccountID`); request wrapper fields are lower camel case
  as written here (`accountId`). Empty lists are `[]`, never `null`. Request field names are matched
  case-insensitively.
- Every successful response is JSON. Calls with nothing to return answer `200 {}`; `POST /api/sync`
  answers `202 {}`. Errors: 400 bad input, 401 no session, 403 Host/CSRF, 404, 409 unknown upload,
  413 too large, 500 otherwise.
- `GET /api/credentials` → `{"hasCredentials": bool}`
- `POST /api/login` → `{"authUrl": "..."}`
- `POST /api/login/code`: the value must be the redirect URL (`http://127.0.0.1:...`; the scheme may be
  omitted). A bare code is refused, because its `state` cannot be checked.
- `POST /api/accounts/refetch` `{accountId}`
- `GET /api/accounts/settings?accountId=` → `{AccountID,SyncPeriod}`; `PUT` takes the same object.
- `GET /api/settings` → `{SyncFrequency,DefaultAccountID}`; `PUT` takes the same object.
- `GET /api/sync-configs?accountId=` → `[{LabelID,LabelName,Mode,Value}]`;
  `PUT /api/sync-configs` `{accountId, item: {LabelID,LabelName,Mode,Value}}`
- `GET /api/accounts/signature` → `{"signature": "<html>"}`; `GET /api/accounts/aliases` → `["a@b"]`
- `GET /api/threads`: an empty `labelId` means INBOX. `q` searches all accounts (limit default 50, no
  paging). Default limit otherwise 60.
- `POST /api/threads/older` → `{"added": n}`
- `GET /api/thread` → `[MessageItem]`; `GET /api/message` → `MessageItem`
- `GET /api/message/body` → `{"html", "held", "action", "junk"}` (see "Remote images"). Plain-text mail is already escaped, with links and
  line breaks preserved. `cid:` sources are rewritten to `/api/attachment?...&disposition=inline`.
  The HTML is **not** sanitised: the client must run DOMPurify and use the sandboxed frame.
- `POST /api/messages/read|unread` `{accountId,messageId}`
- `POST /api/threads/trash|untrash|archive|spam|not-spam` `{accountId,threadId}`
- `GET /api/labels?accountId=` → `[LabelItem]`; `POST /api/labels` `{accountId,name}` → `LabelItem`
- `GET /api/labels/unread?accountId=` → `{"<labelID>": n}`
- `POST /api/sync` `{accountId}` (`""` or `unified` = all). The server also syncs once at startup.
- `GET /api/errors` → `[{Timestamp,Message}]`
- `POST /api/uploads`: multipart with one `file` field per request.
- Compose message (`msg`) =
  `{AccountID,To,Cc,Bcc,Subject,Body,InReplyTo,References,ThreadID,DraftID,Attachments:[{UploadID,Filename,MIMEType,Size}]}`.
  In requests only `UploadID` of an attachment is read.
- `GET /api/compose/prefill` → compose message. `Body` is only the quoted or forwarded block
  (`<div class="gmail_quote">...`); the signature is not included. Inline images of the original are
  `data:` URLs. Forward attachments are already uploaded.
- `POST /api/drafts` `{localId,msg}` → `{"localId": "..."}`; `POST /api/drafts/open` → compose message
  (`DraftID` set, `Body` as stored, inline images as `data:` URLs).
- `POST /api/send`: the body is the compose message itself (not wrapped). Its `DraftID` is discarded and
  its uploads are deleted on success.
- `GET /api/contacts*` → `[{ID,AccountID,Name,Email,Phone,Count}]`; `POST /api/contacts` takes that
  object and returns the saved one; `DELETE /api/contacts?accountId=&id=`.
- SSE uses named events (`event: inbox:updated`, then `data: <JSON>`, `null` when there is none); use
  `EventSource.addEventListener(name, ...)`.
- Static files: unknown non-`/api` paths serve `index.html`. The build goes to `internal/web/dist`
  (keep `internal/web/dist/.gitkeep`).
- Vite development proxy: keep `changeOrigin: false` and start the server with
  `--allow-host <dev host>:5173`, so that Host and Origin still match.
  A loopback bind also accepts `localhost:<port>`.

### Compose and contacts

| Method and path | Behaviour |
|---|---|
| `POST /api/uploads` (multipart) | store under `$DATA_DIR/uploads`, return `{UploadID,Filename,MIMEType,Size}`; limit `MaxAttachmentBytes` |
| `DELETE /api/uploads?id=` | remove |
| `GET /api/compose/prefill?accountId=&messageId=&mode=reply\|reply-all\|forward` | logic from `replyDraft` and `forwardDraft` |
| `POST /api/drafts` `{localId,msg}` | `SaveDraft`, returns `{localId}` |
| `POST /api/drafts/open` `{accountId,messageId}` | `OpenDraft`; attachment bytes become uploads |
| `DELETE /api/drafts?accountId=&localId=` | `DiscardDraft` |
| `POST /api/send` | `CheckAttachments`, `SendMessage`, then `DiscardDraft` if `DraftID` |
| `GET /api/contacts?accountId=` | `ListContacts` |
| `GET /api/contacts/search?accountId=&q=&limit=` | `SearchContacts` |
| `GET /api/contacts/frequent?accountId=&limit=` | `FrequentAddresses` |
| `POST, DELETE /api/contacts` | `SaveContact`, `DeleteContact` |

The web message DTO carries `Attachments: [{UploadID}]` only. It must never accept `Path` or be decoded
straight into `desktop.OutboundMsg`: `OutAttachment.Path` would let a client mail any server file.
The handler reads each upload into `Data`, so saved drafts do not depend on temp files. An unknown
upload ID (server restarted) returns 409 and the UI asks for the file again. Delete uploads older than
24 h at startup.

### Events: `GET /api/events` (SSE)

`SetEventHandler` (set before `Start`) feeds a hub; each client has a bounded channel, and a slow
client is disconnected rather than blocking the backend. Send a heartbeat every 25 s. After a
reconnect the client reloads accounts, labels and the current list, since events are not replayed.

| Event | Data | Client action |
|---|---|---|
| `inbox:updated` | null | reload list, open thread, unread counts (debounced) |
| `sync:progress` | `{account}` | show "Syncing" |
| `sync:complete` | null | clear it |
| `accounts:updated` | null | close login dialog, reload accounts |
| `account:add:retry` | string | show error, keep dialog open |
| `account:add:error` | string (empty = cancelled) | close or show error |
| `api:error` | `APIError` | error log badge |

## 5. Sign-in from a remote browser

The existing client type is "Desktop app" (`ValidateCredentials` requires `installed`), and the
redirect is `http://127.0.0.1:<random port>/callback` on the server. From another machine that redirect
cannot arrive. Use the paste flow already in `accounts.Login.Submit`; no Google Console change needed.

1. First run only: upload `credentials.json` in the web UI.
2. Click "Add account". The dialog has a link that opens `authUrl` in a new tab.
3. Choose the Google account and approve.
4. The browser lands on a "can't connect to 127.0.0.1" page. Copy the whole address bar.
5. Paste it into the dialog. The server checks `state`, exchanges the code and starts the sync.
6. Repeat for the second account.

Details:

- Add `prompt=consent select_account` to the auth URL so the second sign-in shows the account chooser.
- One sign-in at a time; it times out after 10 minutes.
- Do not use `navigator.clipboard`: it needs a secure context, and this site is plain HTTP.
- Optional alternative: start with `MAILRAT_OAUTH_PORT=8765` and
  `ssh -L 8765:127.0.0.1:8765 <server>`; the redirect then completes by itself.
- Redirecting to `100.122.132.2:9000` would need a different client type and an HTTPS public domain.
- If the Google Cloud consent screen is External and in "Testing", refresh tokens expire after 7 days.
  Publish it to "In production" (unverified is acceptable for personal use).

## 6. Security

The server holds full access to two mailboxes, so tailnet membership alone is not enough.

- **Bind** to `--addr 100.122.132.2:9000` only. Default `127.0.0.1:9000`; refuse `0.0.0.0` and `::`.
  Traffic is HTTP inside the WireGuard tunnel.
- **Access token**: 32 random bytes, created on first run in `$DATA_DIR/web-token` (0600). The server
  prints `http://100.122.132.2:9000/#token=...`. The fragment is not sent in requests; the app posts it
  to `/api/session`, then removes it from the address bar. Cookie: HttpOnly, SameSite=Strict, signed
  with the token (`nonce.expiry.HMAC`, so sessions survive a restart), 30 days (not `Secure`, because there is no TLS). Constant-time compare and a small
  delay on failure. `--reset-token` rotates it and drops sessions.
- **All `/api` routes**, including SSE and files, require the cookie (except `POST /api/session`).
- **Host check** on every request: the bind address plus any `--allow-host` (MagicDNS name). This
  blocks DNS rebinding.
- **CSRF**: `http.CrossOriginProtection` plus the required `X-Mailrat: 1` header. No CORS headers.
- **Headers**: CSP `default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline';
  img-src 'self' data:; object-src 'none'; base-uri 'none'; frame-ancestors 'none';
  form-action 'self'`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`,
  `X-DNS-Prefetch-Control: off`, `Cache-Control: no-store` on `/api` (images: private, 1 day). The
  `srcdoc` mail frame inherits this CSP, so inline styles stay allowed.
- **Incoming HTML**: DOMPurify (forbid `script`, `form`, `iframe`, `object`, `embed`, `base`, `meta`,
  `link`), then an iframe with `srcdoc` and
  `sandbox="allow-same-origin allow-popups allow-popups-to-escape-sandbox"`. Never `allow-scripts`.
  Links get `target=_blank rel="noopener noreferrer"`. The parent reads the frame's height and forwards
  key presses. DOMPurify keeps `<style>`; the client disables any CSS fetch other than a cached image.
- **Attachments**: `Content-Disposition: attachment` by default. Inline only for png, jpeg, gif, webp
  and pdf. HTML and SVG are never served inline. Sanitise filenames with `mime.FormatMediaType`.
- **Limits**: `MaxBytesReader` on every body, `ReadHeaderTimeout`, no `WriteTimeout` on SSE.
- Do not log tokens, redirect URLs, cookies or mail content. Data dir 0700.

### Remote images (`internal/imageproxy`, `internal/web/images.go`)

The browser loads no third-party resource. The server parses the stored body, drops tracking pixels
(0 to 2 px, hidden), fonts and `@import`, fetches `<img>`, `srcset`-only, `background=` and CSS
`url()` images, and rewrites them to `/api/image?k=<sha256 of address>`. That endpoint only reads the
cache (`$DATA_DIR/imagecache`, 256 MB, least recently used evicted; 10 MB per image), which only
those two paths fill, so it is not an open proxy.

| Setting | On open | Placeholder click | "Load images" button |
|---|---|---|---|
| Do not load | nothing | secure rules | loads that message with secure rules |
| Secure (default) | https only, tracker parameters never sent | secure rules | none |
| Always | secure attempts, then the original address (http allowed) | as on open | none |

An `<img>` that is not loaded keeps its own attributes and styles (so its size) and gets
`data-noimg="click|insecure|failed|blocked|blank"`; the client (`web/src/lib/placeholder.ts`) draws an
SVG with that wording as its `src`, with a tooltip. The parent page handles the click (the frame still
runs no script), never following a surrounding link, and calls `POST /api/image/load`
`{accountId,messageId,k}`: only an address found in that stored message is fetched, and Spam or Trash
messages get 403. CSS and `background=` images have no placeholder.

- Attempts: all query parameters removed, then added back cumulatively (at most 6, then all), skipping
  `utm_*`, `hsa_*`, the list in `fetch.go` and values holding a recipient address (plain, base64, hex,
  MD5, SHA-1, SHA-256). 4 s per attempt, 10 s per image, 100 images per message. A 1x1 answer counts
  as failure; if nothing better is found the image is left out.
- Requests carry only Gmail proxy's `User-Agent` (`GoogleImageProxy`) and `Accept-Encoding`: no
  cookies, `Referer` or environment proxy.
- SSRF: the resolved address is checked in `Dialer.Control` on every connection (redirects included):
  ports 80/443, public addresses only (no loopback, private, link-local, CGNAT, ULA, NAT64, 6to4 or the
  server's own). At most 5 redirects. Type by sniffing, no SVG; served with `nosniff` and a sandbox CSP.
- Spam and Trash are never fetched and show only "blocked" placeholders.
- Prefetch: after a sync, mail dated after the feature's first start is processed once, apart from sync
  (3 fetches at a time). Sent and draft mail is skipped. Older mail loads on open, which waits at most
  2.5 s; an image not ready becomes a placeholder of its declared size, so nothing moves later.
- Limits: the sender sees the server's IP; a token in the path cannot be removed; a server may answer a
  stripped address with a different picture; the compose editor cannot show remote images (they are
  still sent unchanged).

## 7. HTML rendering and compose

**Reader.** `GetThread`, then per expanded message the body endpoint. Sandboxed frame as above, auto
height, quoted history collapsed (`.gmail_quote`), plain-text mail escaped with links. Today `cid:`
images cannot resolve: `gmail.collectAttachments` keeps only parts with a filename and stores no
Content-ID. Add a `content_id` column (additive migration), record it, and include image parts that
have a Content-ID but no filename. Mail already synced needs a refetch of that message's metadata
(on demand, when its HTML contains `cid:`).

**Compose.** The TipTap editor holds only what the user writes, plus the signature. The quoted or
forwarded original is kept separately, shown read-only in a sandboxed frame with "remove quote", and
appended at save and send. A rich-text editor would otherwise strip its tables and layout (TipTap
drops content outside its schema). Reopened drafts are split at the first `div.gmail_quote`.

Features: bold, italic, underline, strike, lists, quote, link, headings, colour, undo; paste from web
and documents; drag, drop or paste images; attachment chips with upload progress; recipient chips with
autocomplete; From selector that swaps the signature; autosave every 10 s on change and on close;
send, send and archive; warn before leaving with unsaved text.

**Outgoing MIME.** `mail.writeBody` sends multipart/alternative through `SanitizeHTML`. Extend it:
`data:image/` sources become `multipart/related` parts with `cid:`, and the sanitiser keeps safe table
and size attributes so quoted mail survives. These changes also affect the native app; keep its tests
passing.

## 8. Build and run

```bash
# production
(cd web && npm ci && npm run build)          # writes internal/web/dist
CGO_ENABLED=0 go build -o mailrat-web ./cmd/mailrat-web
./mailrat-web --addr 100.122.132.2:9000      # flags: --data-dir, --allow-host, --reset-token

# development (on the server)
./mailrat-web --addr 127.0.0.1:9001 --data-dir /tmp/mailrat-dev
(cd web && npm run dev -- --host 100.122.132.2)   # proxy /api to :9001, keep the Host allowlist in mind

# tests
CGO_ENABLED=0 go test ./internal/{accounts,contacts,desktop,gmail,storage,sync,web} ./internal/mail/...
(cd web && npm run typecheck && npm test)
```

For a persistent run, a systemd user unit (`Restart=on-failure`, `After=network-online.target`; the
bind fails until tailscale is up, and the restart covers that). `CGO_ENABLED=0` also cross-compiles for
other systems. The macOS release workflow is unchanged.

UI checks use Playwright at 1470x918 only (the project's single display target).

## 9. Tasks (in order, one agent each)

1. **Server skeleton and security.** `cmd/mailrat-web`, `internal/web` middleware (token, session,
   Host, CSRF, headers, limits), embed with placeholder page, SSE hub, `App.Ready`, no-browser option,
   shutdown. Verify: tests for 401, bad Host, cross-origin POST, refused `0.0.0.0`, event delivery.
2. **Accounts and settings API.** Section 4 first table, credential upload, `select_account` prompt.
   Verify: handler tests with a temp data dir; wrong-state paste is rejected.
3. **Mail API and attachment download.** Second table except `/message/body`. Verify: handler tests on
   a seeded SQLite store; disposition tests for HTML and SVG.
4. **Compose and contacts API.** Move reply/forward logic to `internal/desktop/reply.go` (update
   `internal/ui`), uploads, drafts, send. Verify: existing format tests pass; `Path` in a request is
   ignored or rejected; upload limits.
5. **Inline images and body endpoint.** `content_id` migration, sync capture, `cid:` rewrite, dark
   adaptation. Verify: migration test on an old schema; rewrite test.
6. **Frontend shell.** `web/` scaffold, typed client, SSE, session bootstrap, layout and theme from the
   old CSS, sidebar, credential upload, sign-in dialog, account settings. Verify: build, typecheck,
   Playwright sign-in dialog up to the Google URL.
7. **Thread list.** Paging and load-older, search, filters, selection and bulk actions, star, archive,
   spam, trash with undo, label picker. Verify: component tests; Playwright on seeded data.
8. **Reader.** Conversation view, sandboxed HTML frame, attachments and viewer, mark read after 3 s,
   reply buttons. Verify: hostile-HTML fixtures run no script and submit no form.
9. **Compose.** Section 7 compose features. Verify: tests for quote split and join, autosave creates one
   draft, signature swap.
10. **Outgoing rich mail.** `multipart/related` inline images and wider sanitiser allowlist. Verify:
    MIME tests; existing send and sanitiser tests pass.
11. **Parity.** Gmail keyboard shortcuts (`internal/ui/shortcut.go` is the reference), contacts page,
    error log.
12. **Deploy and verify.** Build script, systemd unit, README section, start on
    `100.122.132.2:9000`, Playwright pass at 1470x918. The user then signs in both accounts and checks
    real mail rendering and a test send.

Tasks 2 to 5 can run in parallel after task 1 if each stays in its own files. Task 6 needs 2; 7 and 8
need 3 and 5; 9 needs 4.

## 10. Needed from the user

- `credentials.json` (Desktop app client; for example copy `~/.mailrat/credentials.json` from the Mac).
- Consent screen set to "In production", or accept re-signing in weekly.
- This server keeps its own database: the first sync downloads mail again, and local Mac data (drafts
  not yet synced, sync settings) does not carry over.

# Architecture

`mailrat-web` is one Go binary: a sync engine, a SQLite database, a JSON API and the React UI embedded in the executable.

```
Gmail / People API <-> sync engine <-> SQLite <-> internal/desktop <-> internal/web <-> browser
```

| Package | Role |
|---|---|
| `cmd/mailrat-web` | Flags, startup, the `token` and `health` commands |
| `internal/web` | HTTP API, sign-in, event stream, attachments, images, embedded frontend |
| `internal/desktop` | Backend facade over everything below (the name is historical) |
| `internal/accounts` | Google OAuth: sign-in, token refresh, revocation |
| `internal/gmail`, `internal/contacts` | Google API clients |
| `internal/sync`, `internal/mail` | Sync, drafts, sending, the queue of changes awaiting Gmail |
| `internal/storage` | SQLite schema and queries; migrations are additive only |
| `internal/imageproxy` | Server-side fetching and cache of remote mail images |
| `web/` | React frontend (Vite) |

## API

Routes are under `/api`, registered in `internal/web` (`api_*.go`, `server.go`). Bodies are JSON; errors are `{"error": "..."}`. `GET /api/events` is a server-sent event stream of backend changes. Non-GET requests must send `X-Mailrat: 1`.

## Security

The server has full access to the connected mailboxes and speaks plain HTTP, so bind it to loopback or a VPN address, or put it behind a TLS proxy (see [docker.md](docker.md)).

- **Bind:** one specific address. All-interface addresses need `--listen-any`, meant for containers.
- **Access token:** 32 random bytes in `web-token` (0600). The sign-in link carries it in the URL fragment, which is not sent in requests; the app posts it to `POST /api/session`.
- **Session:** `HttpOnly`, `SameSite=Strict` cookie signed with the token, 30 days, renewed on each start of the app. `Secure` when served over HTTPS. Replacing the token ends all sessions.
- **All `/api` routes** need the session, except `POST /api/session`.
- **Host check** on every request (bind address, `--allow-host`, public URL) against DNS rebinding.
- **CSRF:** `http.CrossOriginProtection` plus the required header. No CORS.
- **Headers:** CSP limited to the server's own origin (`img-src 'self' data:`), `nosniff`, `Referrer-Policy: no-referrer`, DNS prefetch off.
- **Mail HTML:** sanitised with DOMPurify and shown in a sandboxed `iframe` without `allow-scripts`.
- **Attachments:** downloaded by default; only common raster images and PDF are shown inline.
- **Data at rest:** not encrypted. The data directory is mode 0700.

## Remote images

The browser never contacts an image host. The server extracts image addresses from stored messages, fetches them, and serves them as `/api/image?k=<sha256>`; that route only reads the cache, so it is not an open proxy.

- Images of new incoming mail are fetched after sync unless image loading is off; others when a message is opened.
- Spam and Trash images are never fetched.
- Only ports 80 and 443 on public addresses are dialled, checked after DNS resolution on every connection, including redirects.
- Requests carry Gmail image proxy's `User-Agent`, with no cookies or `Referer`. Known tracking parameters and recipient addresses are stripped, except by the last fallback of the "Always load" setting.
- Images over 10 MB and SVG are refused. The cache holds up to 256 MB, least recently used evicted.

## Google sign-in

Uses the user's own OAuth client of type "Desktop app", whose redirect is `http://127.0.0.1:<port>/callback` on the server. From another machine the redirect fails and the user pastes the address into the dialog; `MAILRAT_OAUTH_PORT` fixes the port for SSH forwarding instead.

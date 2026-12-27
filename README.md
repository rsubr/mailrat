# mailrat

> **Alpha software.** mailrat is under active development: expect bugs, breaking changes and possible data issues. Use at your own risk, and back up any important mail before connecting an account.

A self-hosted Gmail client with a web UI. `mailrat-web` is one Go binary that syncs Gmail and Google Contacts into a local SQLite database and serves the app to your browser. Run it on a Linux machine you control and reach it over loopback or a VPN.

---

## Features

- **Multi-account** with a unified inbox; accounts and mailboxes on the left, thread list in the middle, conversation on the right
- **Local cache** - mail and contacts are read from SQLite on the server; archive, trash, spam and read-state changes made while Google is unreachable are queued and replayed. The browser itself needs the server (no offline mode)
- **Gmail API sync** - no IMAP; choose per account (all time, past year, 90 or 30 days) and per label how much mail stays synced
- **Labels, search, contacts** - create and apply labels, search the local mailbox, manage Google contacts with address suggestions in compose
- **Compose** - rich text, attachments, drafts synced to Gmail, reply/forward with correct threading, send-as aliases and signatures
- **Privacy** - remote images are fetched by the server, never by your browser

---

## Install

### Download a release (Linux x64 or arm64)

```bash
arch=amd64   # or arm64
base=https://github.com/rsubr/mailrat/releases/latest/download
curl -fLO $base/mailrat-web-linux-$arch.tar.gz
curl -fLO $base/mailrat-web-linux-$arch.tar.gz.sha256
sha256sum -c mailrat-web-linux-$arch.tar.gz.sha256
tar -xzf mailrat-web-linux-$arch.tar.gz
./mailrat-web
```

The archive holds just the static `mailrat-web` binary.

### Build from source

Needs Go 1.27.4 or newer and Node with npm (CI uses Node 26). No cgo.

```bash
git clone https://github.com/rsubr/mailrat.git
cd mailrat
./build.sh           # ./mailrat-web with the UI embedded
./build.sh release   # dist/: static Linux amd64 + arm64 archives and checksums
```

A plain `go run ./cmd/mailrat-web` does not build the frontend.

### Docker

A hardened distroless image (non-root, no capabilities, read-only) for amd64 and arm64, made to run behind Traefik with Let's Encrypt. No image is published; build it from a clone:

```bash
cp .env.example .env    # set MAILRAT_DOMAIN
docker compose up -d --build
docker compose exec mailrat /mailrat-web token    # sign-in link
```

See [docs/docker.md](docs/docker.md).

### macOS and Windows

There is no build for them. Use a browser there to reach a `mailrat-web` running on Linux.

---

## Run

On start, `mailrat-web` prints `mailrat is at http://<addr>/#token=<token>`. Open that link.

| Flag | Meaning |
|---|---|
| `--addr` | `IP:port` or `localhost:port` to listen on. Default `$MAILRAT_ADDR`, else `127.0.0.1:9000`. All-interface addresses (`0.0.0.0`, `::`) and other host names are refused |
| `--data-dir` | Data directory (default `$MAILRAT_DATA_DIR`, else `~/.mailrat`) |
| `--allow-host` | Extra host name the browser may use, such as a MagicDNS name (repeatable) |
| `--reset-token` | Create a new access token, signing out every browser |

The server has full access to your mail and speaks plain HTTP. Bind it only to loopback or a VPN address such as Tailscale, never a public one.

### Access token

The token is created on first run in `~/.mailrat/web-token` (mode 0600). Open the printed link, or paste the token or link into the sign-in screen. A browser session lasts 30 days, renewed each time the app starts. To replace the token, stop the server and start it once with `--reset-token`.

---

## Google setup

mailrat uses your own Google Cloud OAuth client.

1. In the [Google Cloud console](https://console.cloud.google.com/), create a project and enable the **Gmail API** and **People API**.
2. Configure the OAuth consent screen and add your Google address as a test user.
3. **Publish the app to "In production".** While an External app is in "Testing", Google expires its refresh tokens after 7 days. Unverified is acceptable for personal use; expect a warning screen at sign-in.
4. Create an OAuth client ID of type **Desktop app** and download the JSON.

The app requests `gmail.readonly`, `gmail.modify`, `gmail.send`, `contacts`, `userinfo.email` and `userinfo.profile`.

### Add an account

1. Choose **Add Account…** (in Settings → Accounts). If asked, choose your `credentials.json`; it is copied to the data directory.
2. Click **Open Browser** (or **Copy Link**) and approve in Google.
3. Google redirects to `http://127.0.0.1:...`. If your browser is not on the server, that page fails to load: copy its **whole address** and paste it into the dialog, then **Continue**.

The sign-in times out after 10 minutes. If you prefer SSH port forwarding to pasting, `MAILRAT_OAUTH_PORT` fixes the callback port.

### Remove an account

Settings → Accounts → **Remove** deletes the account and its local mail. It does **not** revoke mailrat's access to your Google account unless you tick **Also revoke Google access** (or revoke it at [myaccount.google.com/permissions](https://myaccount.google.com/permissions)). Revoking also signs out every other device or app using the same Google credentials for that account.

---

## Run as a systemd user service

The release archive does not include the unit file, so fetch it from the repository (or copy `scripts/web/mailrat-web.service` from a clone). It listens on `127.0.0.1:9000`; set `MAILRAT_ADDR` to use a VPN address.

```bash
install -D -m 755 mailrat-web ~/.local/bin/mailrat-web
mkdir -p ~/.config/systemd/user
curl -fL -o ~/.config/systemd/user/mailrat-web.service \
  https://raw.githubusercontent.com/rsubr/mailrat/main/scripts/web/mailrat-web.service
systemctl --user daemon-reload
systemctl --user edit mailrat-web
#   [Service]
#   Environment=MAILRAT_ADDR=<vpn-ip>:9000                      # optional
loginctl enable-linger                        # keep running after logout
systemctl --user enable --now mailrat-web
cat ~/.mailrat/web-token                      # the unit does not log the token
journalctl --user -u mailrat-web -f           # logs
```

After installing a new binary: `systemctl --user restart mailrat-web`.

---

## HTTPS and install as an app (PWA)

Chrome and Edge install only from HTTPS (or `localhost`). With Tailscale, and Serve and HTTPS certificates enabled for your tailnet, this stays tailnet-only (never use `funnel`):

```bash
sudo tailscale serve --bg http://127.0.0.1:9000     # use your --addr; serves https://<host>.<tailnet>.ts.net
systemctl --user edit mailrat-web                   # add the host name:
#   [Service]
#   ExecStart=
#   ExecStart=%h/.local/bin/mailrat-web --addr 127.0.0.1:9000 --allow-host <host>.<tailnet>.ts.net
systemctl --user restart mailrat-web
```

Open the HTTPS address, sign in with the token, then use *Install mailrat* in the address bar (Chrome, Edge) or *File → Add to Dock* (Safari). There is no offline mode or service worker.

---

## Images and privacy

`mailrat-web` fetches remote images itself, sending the User-Agent of Gmail's image proxy, and serves them from its own address. *Settings → General → Image loading*:

| Mode | Behaviour |
|---|---|
| Do not load images | Nothing is fetched until you ask (load button, or click a placeholder; secure rules) |
| Secure loading (default) | HTTPS only; known tracking parameters and your addresses are removed |
| Always load external images | May also use the original address, including tracking parameters and plain HTTP |

**Spam and Trash images are never loaded.** Hidden images and images declared 2px or smaller are dropped.

Limits:

- Senders still see the **server's IP address**, and that the image was fetched. A unique image address can still identify you or the message.
- Unless loading is off, images of new mail are fetched as it syncs.
- Removing trackers is a best-effort list, not a guarantee.
- Clicking a link in a message opens it from your browser as usual.
- Mail, contacts and Google tokens are stored unencrypted in the data directory. Protect the server.

HTML mail is shown in your light or dark theme.

---

## Using the app

**Themes** follow the system until you use the sun/moon button in the sidebar. `v` switches only the mail between light and dark. The choice is kept per browser and address.

**Keyboard shortcuts** follow Gmail; press `?` for the list. `⌘` is Cmd on macOS and Ctrl elsewhere.

| Keys | Action |
|---|---|
| `g` then `i` `s` `t` `d` `a` `l` | Go to Inbox, Starred, Sent, Drafts, All Mail, or a label |
| `j` / `k` | Next (older) / previous (newer) conversation |
| `n` / `p` | Next / previous message |
| `o` or `Enter` | Open conversation; expand or collapse message |
| `Esc` | Back to the list |
| `x` | Select conversation |
| `c` or `d` | Compose |
| `/` | Search |
| `e` or `y` | Archive / remove from view |
| `#` / `!` | Trash / report spam |
| `s` / `l` | Star / label as |
| `+` `=` / `-` | Mark important / not important |
| `r` `a` `f` (or capitals) | Reply, reply all, forward |
| `⇧I` / `⇧U` or `_` | Mark read / unread |
| `u` / `⇧N` | Check for new mail |
| `v` | Mail light/dark |
| `⌘Enter` / `⌘⇧A` | Send / attach files (compose window) |
| `⌘N` `⌘R` `⇧⌘R` `⇧⌘F` `⌘⌫` `⌘,` `⌘G` | New, reply, reply all, forward, trash, settings, check mail |

Where the browser keeps a chord for itself, use `Alt+N` (new message), `Alt+Shift+A` (attach) or `Alt+,` (settings).

Not implemented: `*` selection sequences, mute (`m`), move (`v` is the theme toggle), undo (`z`; use the Undo button).

---

## Data directory

`~/.mailrat/` by default:

| Path | Contents |
|---|---|
| `credentials.json` | Your Google OAuth client |
| `mailrat.db` (+ `-wal`, `-shm`) | SQLite: mail, contacts, drafts, settings and Google tokens |
| `web-token` | Access token |
| `imagecache/` | Cached remote images, at most 256 MB |
| `uploads/` | Attachments being composed |

Light/dark and sidebar choices are stored in the browser.

---

## Development

```bash
CGO_ENABLED=0 go test ./...
(cd web && npm ci && npm run typecheck && npm test)
```

CI (`.github/workflows/build.yml`) runs these and builds both Linux archives on PRs to `main` and on `v*` tags; a tag on `main` publishes them as a GitHub release.

[docs/architecture.md](docs/architecture.md) describes the layout, API and security design.

---

## License

MIT

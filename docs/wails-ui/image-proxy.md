# Remote images: can mailrat use Gmail's image proxy?

Research date: 2026-12-28. No code was changed. Labels used below: **[G]** Google documentation,
**[C]** community observation or reverse engineering, **[I]** my inference, **[U]** unverified.

## Answer

**No.** Gmail's image proxy is a feature of Google's own Gmail clients, not a service offered to API
clients.

| Claim | Confidence |
|---|---|
| No documented way to use or request proxy URLs from the Gmail API or any Google API | High |
| The API returns the message's original image URLs | High from the docs; not tested against a live mailbox here |
| mailrat cannot build proxy URLs itself, because the ID is signed | Medium to high (community evidence) |
| Harvesting proxy URLs from the Gmail web UI would be unsupported, fragile and against API policy | High on fragile, medium on how the terms apply |

## How Gmail does it

- "Gmail uses Google's secure proxy servers to serve images"; images that depend on internal IPs or
  sometimes cookies break. Admins can allowlist URLs that bypass it. **[G]**
  [Image URL proxy allowlist](https://knowledge.workspace.google.com/admin/gmail/advanced/set-up-an-image-url-proxy-allowlist)
- Images show automatically by default; suspicious senders or messages are the exception. Google
  scans images. Senders cannot learn your computer or location or set cookies, but "sometimes, senders
  may know whether you've opened an email that has an image". **[G]**
  [Turn images on or off in Gmail](https://support.google.com/mail/answer/145919?hl=en)
- Introduced December 2013 ([Gmail blog, "Images Now Showing"](https://gmail.googleblog.com/2013/12/images-now-showing.html);
  the post body did not render when fetched, so see
  [Word to the Wise](https://www.wordtothewise.com/2013/12/gmail-deploys-image-proxy-servers)).
- URL shape: `https://ci<n>.googleusercontent.com/proxy/<id>=s0-d-e1-ft#<original URL>` and, more
  recently, `/meips/<id>#<original URL>`. **[C]**
  [F. Valsorda, 2013](https://words.filippo.io/how-the-new-gmail-image-proxy-works-and-what-this-means-for-you/),
  [urlpurifier PR 647](https://github.com/macieklamberski/urlpurifier/pull/647)
- The `<id>` is signed and the proxy fetches what the ID encodes. The part after `#` is never sent to
  the server; it is only a readable copy of the source. **[C]** (same PR). Google does not document the
  ID, its signature or what "meips" means.
- Fetches identify as `GoogleImageProxy` / "via ggpht.com", with no browser headers. Valsorda (2013)
  saw the fetch happen on open, re-encoding of the image, and a new origin fetch on every request to
  the proxy URL. **[C]** Cache lifetime and fetch timing reported by later blogs conflict. **[U]**
  [Example](https://dev.to/laboski_814e4260d2a/how-gmails-image-proxy-works-and-why-the-sender-still-sees-your-open-4ji)
- Whether a proxy URL is bound to a session or expires: no authoritative source found. **[U]** It does
  not change the conclusion, since mailrat has no way to obtain URLs for new mail.

## What the Gmail API returns

- `format=RAW` returns the RFC 2822 message; `format=FULL` (what mailrat uses,
  `internal/gmail/client.go`) returns the same MIME tree parsed into `payload`. **[G]**
  [Format](https://developers.google.com/workspace/gmail/api/reference/rest/v1/Format),
  [users.messages](https://developers.google.com/workspace/gmail/api/reference/rest/v1/users.messages)
- Neither page mentions image proxying or URL rewriting, and there is no parameter or method for it.
  The rewrite happens when Google's own client renders the mail. **[I]**
- Exception: a message can already contain `googleusercontent.com/...#original` URLs, typically when
  someone replied to or forwarded it from Gmail web. Those are part of the stored body. **[I]**
- Cheap check to close the gap: open a newsletter's "Show original" in Gmail web and compare its
  `<img src>` with the address Gmail loads in the rendered view.

## Terms of service

- "You will only access (or attempt to access) an API by the means described in the documentation of
  that API." [Google APIs Terms, 2c](https://developers.google.com/terms)
- "Do not use undocumented APIs without express permission." and "Don't reverse engineer undocumented
  Google API Services".
  [API Services User Data Policy](https://developers.google.com/terms/api-services-user-data-policy)
- Neither names the image proxy. Treating it as covered is my reading. **[I]** The practical risk
  matters more: Google can change or restrict the URLs at any time, and mailrat's OAuth client is the
  thing at stake.

Obtaining proxy URLs would also need a logged-in Gmail web session driven by scraping, which is far
more work and more fragile than proxying ourselves.

## What mailrat does today

- Web UI blocks remote images per message until "Load N remote image(s)" is clicked
  (`web/src/lib/mailhtml.ts`, `web/src/features/reader/Reader.tsx`). The choice is not persisted.
- After opting in, the **browser** fetches each image directly from the sender's host, so the sender
  sees the browser's IP and User-Agent, and whatever cookies the browser would send to that host.
  Referrer is suppressed (`Referrer-Policy: no-referrer`, `internal/web/server.go`).
- Images with a width or height of 0 to 2 px and `display:none` / `visibility:hidden` images are
  dropped; CSS fetches (`url()`, `@import`) are disabled. Trackers hidden by a stylesheet class, or
  ordinary sized images with per-recipient URLs, still load.
- There is no server-side fetch or cache for remote images. The legacy Fyne UI fetches them itself
  with a 10 MB cap and downscaling (`internal/ui/imagerepo.go`); out of scope here.

## Recommended: proxy inside mailrat-web

`buildMailDoc` rewrites each remote `<img src>` to `/api/image?url=<encoded>`; a Go handler fetches it
and streams it back. The frame's CSP then stays `img-src 'self' data:` even after opting in, so a
missed rewrite is blocked instead of leaking.

### What it hides, and what it cannot

| Hidden from the sender | Not hidden |
|---|---|
| Browser User-Agent, language and other headers | The server's public IP |
| Cookies for the image host | That the message was opened, and when (fetch on open) |
| The browser device's IP, **if** it differs from the server's egress IP | Per-recipient tokens in the URL |
| Repeat opens served from cache | Anything when the user clicks a link |

If the server sits on the same home connection as the reading device, the IP protection is close to
nil. If it is a VPS or elsewhere, the sender learns that address, which is stable and belongs to one
user. Google's proxy gets its anonymity from being shared by a very large number of people; a
single-user proxy cannot reproduce that. **[I]**

### Fetch on open, not at sync

| | On open (recommended) | Prefetch at sync |
|---|---|---|
| Sender learns open time | Yes | No |
| Sender learns | Only for messages opened | Every synced message, including spam, confirms the address is live |
| Cost | None until read | Bandwidth and disk for all mail; slower sync |
| Offline reading | Only cached | Works |

Proton prefetches on receipt ([Proton](https://proton.me/support/email-tracker-protection)) and Apple's
Protect Mail Activity downloads in the background
([Apple](https://support.apple.com/guide/mail/use-mail-privacy-protection-mlhlae4a4fe6/mac)). Both are
shared infrastructure; prefetching pays off much less from a single IP.

### SSRF protection (the main security requirement)

Any sender can choose the URL, and this server sits on a tailnet next to private services.

- Only `http` and `https`, ports 80 and 443.
- Check the IP in `net.Dialer.Control`, after DNS resolution and before connect, so DNS rebinding and
  redirects are covered ([A. Ayer](https://www.agwa.name/blog/post/preventing_server_side_request_forgery_in_golang),
  [OWASP](https://cheatsheetseries.owasp.org/cheatsheets/Server_Side_Request_Forgery_Prevention_Cheat_Sheet.html)).
- Reject loopback, private, link-local, multicast, unspecified, **and `100.64.0.0/10`** (Tailscale;
  `netip.Addr.IsPrivate` does not cover it), plus NAT64 / 6to4 ranges and the server's own addresses.
- `Transport.Proxy = nil`: an environment proxy would make the dial check inspect the proxy instead of
  the target.
- Limit redirects (about 5); no cookie jar; send no `Referer`, no client headers, a generic
  `User-Agent`.

### Limits and response handling

- Timeout about 15 s, body cap 10 MB (same as the Fyne code), a cap on concurrent fetches.
- Allow only sniffed `image/png`, `jpeg`, `gif`, `webp`, `avif`. No SVG.
- Set `nosniff`, `Content-Security-Policy: default-src 'none'; sandbox`, and override the `/api`
  default `no-store` with `Cache-Control: private, max-age=...`.
- No server-side image decoding, so no decompression-bomb exposure on the server.

### Signed URLs

Not needed for the first version. `/api/*` already requires the `SameSite=Strict` session cookie and
responses carry `Cross-Origin-Resource-Policy: same-origin`; mail HTML cannot reference `/api/image`
directly because the sanitiser replaces every relative source except `/api/attachment`. HMAC signing
(as in [go-camo](https://github.com/cactus/go-camo)) would matter if the server rewrote the HTML or if
the endpoint were reachable without a session.

### Caching

Start with browser caching only. A disk cache under `DataDir` (key = SHA-256 of URL, size cap with
oldest-first eviction) is a later step: it survives browser changes and reduces repeat-open signals,
but stores more mail-derived content on disk.

### Tracking pixels

Keep the existing client-side removal; it avoids the request entirely. Dropping 1x1 responses in the
proxy would be pointless, since the sender has been hit by then. No filter catches every tracker: any
image with a unique URL is one. Blocking known tracker hosts needs a maintained list and is not
proposed.

## Third-party options

| Option | Sender sees | The third party sees | Notes |
|---|---|---|---|
| [wsrv.nl](https://wsrv.nl/faq) (public proxy) | wsrv's IP | Every image URL with its tokens, plus the requester's IP | IP logs kept 7 days ([policy](https://github.com/weserv/images/blob/5.x/Privacy-Policy.md)); images cached up to 31 days. Sends mail-derived data to a stranger. Not recommended |
| Self-hosted [go-camo](https://github.com/cactus/go-camo) or [imageproxy](https://github.com/willnorris/imageproxy) on a VPS | VPS IP | Host provider sees traffic | Another service to run; only gains a different egress IP |
| Edge worker (e.g. Cloudflare) running a camo port | Shared edge IPs | The provider handles all URLs | Better IP anonymity; external account and dependency; logging terms not checked **[U]** |
| Commercial VPN or relay for mailrat-web's image egress | VPN IP | VPN sees hosts | Best shared-IP effect with no mail-specific third party; setup outside mailrat |
| Proton, Apple, DuckDuckGo proxies | n/a | n/a | Tied to their own mail products; I found no public API **[U]** |

## Scope estimate

Core change, about 5 code files and 250 to 400 lines including tests:

| File | Change |
|---|---|
| `internal/web/imageproxy.go` (new) | Handler, guarded HTTP client, limits |
| `internal/web/imageproxy_test.go` (new) | Blocked address ranges, redirects, type and size limits, auth |
| `internal/web/server.go` | Register `GET /api/image` |
| `web/src/lib/mailhtml.ts` | Rewrite remote `src` (including `//host/...`); tighten frame CSP |
| `web/src/lib/lib.test.ts` | Update expectations |
| `docs/wails-ui/design.md`, `ui-spec.md` | Record the behaviour |

Leave the page-level CSP in `server.go` alone at first: the compose editor can show remote images
(signatures, quoted drafts), and tightening it would break them unless the editor also rewrote URLs
without leaking the rewrite into outgoing mail. That also means **the composer still loads remote
images directly**; check that path separately.

Optional extras:

- "Always show images" setting: about 4 or 5 more files (settings UI, app state, API, storage).
- Disk cache: 1 more file.
- Prefetch at sync: touches the sync path; not recommended.

## Decisions for you

1. Build the built-in proxy, or keep direct loading?
2. Show images by default as Gmail does, or keep click-to-load (recommended, at least while the
   server's IP identifies you)? Suspicious or spam mail should stay click-to-load either way.
3. Where does mailrat-web egress from, and is exposing that IP acceptable? If not, add a VPN or edge
   proxy.
4. Disk cache now or later?

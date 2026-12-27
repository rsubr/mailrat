# Web UI QA report (branch `wails-ui`, 2026-12-27)

Checked against `ui-spec.md` section 15 in headless Chrome at 1470x918, using a separate instance on
127.0.0.1:9107 with a temporary data dir and seeded fake mail. The live service and `~/.mailrat` were not
touched. No Google account was available: "mocked" means the Google-facing API call or event was
intercepted in the browser, so only the UI side was verified.

**Result: 91 pass, 1 fail, 2 untestable (94 items).**

## Fixed in this pass

| Problem | Fix |
|---|---|
| Server panicked (nil pointer) when a queued change was rolled back with accounts in the database but no `credentials.json` | `desktop.App.gmailClient` returns an error; test added |
| After "Load remote images", CSS `url()` / `@import` / `background=` also fetched (backgrounds, possible trackers); images inside `display:none` were fetched | `web/src/lib/mailhtml.ts` disables fetching CSS (escapes decoded) and drops hidden images; test added |
| Contacts opened with the window focused instead of the search field | `focusWindow` keeps focus that is already inside the window |

## HTML sanitising and remote content (hostile message)

- No script, event handler, form, iframe, object, SVG, MathML, meta refresh or `<base>` survived or ran.
- `javascript:`, `data:`, `vbscript:` and relative links are inert; `ping` removed; web links open in a new tab.
- Before opting in: nothing reached the remote host (checked by request routing; CSP also blocks).
- After opting in: only the two `<img>` sources loaded. 1x1 and 2x2 pixels never load. Also true in dark mail mode.
- A full-screen `position:fixed` overlay stays inside the frame.
- Attachments: HTML and SVG are download-only.

## Rich compose output

Bold, italic, underline, strike, colour, size, heading, links, lists, quote, signature and Gmail quote
blocks reach the MIME `text/html` part with the styles of spec 7.2 (plus headings, colour and size).
A readable `text/plain` part is generated; a pasted image becomes a `multipart/related` `cid:` part.

## Items

| # | Result | Notes |
|---|---|---|
| 1 | pass | 240 / 414 / 799px, 48px bars aligned |
| 2 | pass | narrowest list 200px |
| 3 | pass | survives reload |
| 4 | pass | follows OS when unset; persists |
| 5 | pass | |
| 6 | pass | |
| 7 | pass | |
| 8 | pass | including All Mail |
| 9 | pass | |
| 10 | pass | |
| 11 | pass | |
| 12 | pass | |
| 13 | pass | spin checked with a mocked sync |
| 14 | pass | |
| 15 | pass | |
| 16 | pass | a quoted "Doe, Jane" shortens to "Doe," (same rule as native) |
| 17 | pass | |
| 18 | pass | Ctrl used for the Cmd/Ctrl modifier |
| 19 | pass | |
| 20 | pass | |
| 21 | pass | |
| 22 | pass | |
| 23 | pass | |
| 24 | pass | |
| 25 | pass | |
| 26 | pass | six actions plus separator, as listed in 4.1 (the item says seven) |
| 27 | pass | |
| 28 | pass | |
| 29 | pass | failure and retry mocked |
| 30 | pass | |
| 31 | pass | mocked 500 |
| 32 | pass | triggered by a change event |
| 33 | pass | |
| 34 | pass | |
| 35 | pass | |
| 36 | pass | |
| 37 | pass | |
| 38 | pass | |
| 39 | pass | |
| 40 | pass | |
| 41 | pass | |
| 42 | pass | mocked errors |
| 43 | pass | |
| 44 | **fail** | 1x1/2x2 never load, but `cid:` and `data:` images are displayed, not shown as alt text. Intentional (design.md section 7) |
| 45 | pass | after the CSS fix |
| 46 | pass | links to this server's `/api/attachment` are also kept (download only) |
| 47 | pass | |
| 48 | pass | |
| 49 | pass | |
| 50 | pass | clipboard holds `text/html` and `text/plain` |
| 51 | pass | |
| 52 | pass | browser differences: PDF/images open in a tab; "Save all" downloads each file |
| 53 | pass | |
| 54 | pass | |
| 55 | pass | |
| 56 | pass | |
| 57 | pass | |
| 58 | pass | |
| 59 | pass | |
| 60 | pass | |
| 61 | pass | |
| 62 | pass | |
| 63 | pass | |
| 64 | pass | |
| 65 | pass | |
| 66 | pass | |
| 67 | pass | |
| 68 | pass | drop simulated with DragEvent |
| 69 | pass | folder drop simulated |
| 70 | pass | |
| 71 | untestable | reopening needs the Gmail draft lookup. With a mocked answer: fields restored, one window only |
| 72 | pass | |
| 73 | pass | send mocked; in-page "Message sent" toast instead of an OS notification |
| 74 | pass | |
| 75 | pass | `InReplyTo`, `References`, `ThreadID` checked in the send request; delivery not tested |
| 76 | pass | with a fake client file |
| 77 | pass | Google page mocked; bad state rejected |
| 78 | untestable | needs a real sign-in. With a mocked event: Settings opens and sync is requested |
| 79 | pass | refetch: confirmation only |
| 80 | pass | |
| 81 | pass | |
| 82 | pass | after the focus fix |
| 83 | pass | create/edit/delete need the People API; requests mocked |
| 84 | pass | |
| 85 | pass | events mocked |
| 86 | pass | |
| 87 | pass | |
| 88 | pass | |
| 89 | pass | |
| 90 | pass | |
| 91 | pass | every key in section 13 |
| 92 | pass | see below |
| 93 | pass | |
| 94 | pass | |

## Browser-reserved shortcuts (item 92)

Headless Chrome delivers every chord to the page; desktop browsers do not. Ctrl/Cmd+N (Alt+N),
Ctrl+Shift+A (Alt+Shift+A) and Cmd+, on macOS (Alt+,) have fallbacks. Not verified on a real macOS browser.

## Not covered

- Real Gmail: sync, send, drafts, contacts, label creation, attachment download on demand.
- Reply quote headers use the server's time zone (IST), not the browser's.

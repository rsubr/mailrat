# mailrat UI parity spec (native Fyne UI, as of c3780ef, v0.3.14 branch)

Source of truth for rebuilding the native UI in React. Citations are `file:symbol`, relative to `internal/` unless noted.
Backend calls are methods of `ui.Backend` (`ui/backend.go`), implemented by `desktop.App` (`desktop/app.go`, `desktop/contacts.go`, `desktop/signature.go`); DTOs are in `desktop/types.go`.
"Fyne default" marks behaviour that comes from the toolkit (v2.8.2), not from repo code; verify it in the running app.

Test viewport: **1470x918 only** (`docs/ux-tests/README.md`, "Display target"). Do not test other sizes.
Reference screenshots: `internal/ui/testdata/*.png` (nav_inbox_light/dark/bulk/mini, reader_thread_light/dark, reader_attachments, reader_mail_{light,dark}_app{light,dark}, reader_sel_range, g3_mail_{light,dark}_bands, compose_new, compose_collapsed_{reply,forward,expanded}, compose_reply_signature, compose_attach_{chips,many}, wysiwyg_toolbar_content, windows_{contacts,settings_accounts,settings_general}). See also `docs/ux-tests/manual-checklist.md`.
`⌘` below means Cmd on macOS, Ctrl elsewhere (`ui/shortcut.go:cmd`, `cmdLabel`).

## 1. Windows and layout

| Window | Title | Size | Notes | Source |
|---|---|---|---|---|
| Main | `mailrat` | 1280x800, then maximized | closing it quits the app | `ui/ui.go:Run`, `ui/maximize_darwin.go` |
| Compose (many) | `New Message` | 760x600 | one per saved draft; unlimited new ones | `ui/compose.go:compose` |
| Settings (one) | `Settings` | 620x460 | reopening focuses it | `ui/settings.go:openSettings` |
| Contacts (one) | `Contacts` or `Contacts – <account name>` | 960x620 | reopened for another account: old one closed | `ui/contactspage.go:openContacts` |

App menu "Mailbox": `New Message` (⌘N) calls compose; `Check for New Mail` (⌘G) calls `Sync` (`ui/ui.go:installMenu`).

### 1.1 Main window (`ui/ui.go:build`)

```
[sidebar 240px | 48px mini] [thread list  |drag divider|  reader: toolbar + conversation]
                                                              + undo bar overlaid bottom-centre
```
- Sidebar width is fixed: `sidebarWidth=240`, `sidebarMiniWidth=48`.
- List/reader is a draggable split: list share 0.34 (expanded) or 0.50 (mini) of the remaining width. Position is not persisted and resets on rebuild (theme or sidebar toggle).
- List pane minimum width 200px (`listMinWidth`, `ui/widgets.go:minWidth`).
- At 1470x918 (measured from goldens): outer window padding 4px; sidebar x=4..244; list x=248..661 (about 413px); divider about 5px; reader x=666..1466. In mini mode: sidebar x=4..52, list x=56..759.
- List top bar and reader toolbar are both 48px high including a 1px bottom separator, so the lines meet (`ui/widgets.go:topBarHeight`, `topBar`).

### 1.2 Persisted preferences (map to localStorage or settings)

| Key | Values | Meaning | Source |
|---|---|---|---|
| `sidebar.mini` | bool | icon-only sidebar | `ui/ui.go:toggleSidebar` |
| `sidebar.labelsHidden` | bool | Labels section collapsed | `ui/sidebar.go:toggleLabels` |
| `theme.mode` | "", dark, light | app theme; "" follows OS live | `ui/ui.go:toggleDark`, `watchVariant` |
| `mail.mode` | "", light, dark | mail-body theme; "" follows app theme | `ui/mailmode.go` |

Not persisted: list filter per view, expanded label groups, split position, "load remote images" choices, expanded/collapsed messages.

## 2. Visual design (`ui/theme.go:mimeTheme`)

| Token | Dark | Light |
|---|---|---|
| background | #2d2e30 | #ffffff |
| sidebar | #38393c | #f1f1f3 |
| menu / dialog overlay | #38393c | #ffffff |
| input background | #3f4144 | #f1f1f3 |
| button | #44464a | #e9e9eb |
| foreground | #e3e3e3 | #1c1c1e |
| subtle / placeholder / disabled | #bdc1c6 | #76767b |
| primary / focus / link (chrome) | #0a84ff | #0a84ff |
| selection | #435672 | #dfdfe3 |
| hover | #4a4c50 | #dfdfe3 |
| pressed | #55585c | #dfdfe3 |
| chip | #44464a | #e3e3e7 |
| separator / input border | #5f6368 | #d9d9dd |
| shadow | rgba(0,0,0,.25) | same |

- Danger button red is the Fyne default (about #f44336). Mail-body link colour differs: #5aa9ff dark, #0b57d0 light (`ui/mailmode.go:mailTheme.Color`).
- Font: Fyne bundled default (Noto Sans in goldens). Sizes: text 14, subheading 19, heading 24, captions/chips/counts 13, tooltip 12, attachment badge 11.
- Spacing: padding 4, inner padding 8, separator 1, scrollbar 8 (4 small), input/selection radius 6.
- Icons: outline 24x24 SVGs, stroke 1.6, round caps, `currentColor`. Copy the path set verbatim from `ui/icons.go:iconPaths`. Toolbar glyphs about 20px in about 36x36 borderless (low-importance) buttons (`ui/widgets.go:iconButton`).
- System mailbox icon tints (`ui/icons.go:labelIcons`): INBOX inbox #0a84ff; STARRED star #ffd60a; DRAFT draft #64d2ff; SENT send #30d158; ALL_MAIL allmail #bf5af2; IMPORTANT important #ff9f0a; SPAM spam #ff9f0a; TRASH trash #ff453a. User labels: `tag` in the label's background colour, else subtle.
- Star gold in list and reader: #ffc107 (`ui/readertoolbar.go:starGold`).
- Avatars: filled circle, white bold initials at 0.38 x diameter. Initials: first letter of up to 2 words, uppercased, `?` if empty (`ui/format.go:initials`). Colour: `h = rune + ((h<<5) - h)` over the string, abs, mod 8 of #0a84ff #30b050 #ff9f0a #bf5af2 #ff453a #64d2ff #ac8e68 #ff375f (`ui/format.go:avatarColor`; use Go int64 semantics to get identical colours). Seed: account email (sidebar), full From header (reader), contact email (contacts).
- Tooltips: after 500ms hover, bordered box (input background, radius 4) below the control, above if no room; click hides it; a tooltip never blocks keyboard shortcuts (`ui/tooltip.go`, `ui/shortcut.go:topModal`).

## 3. Sidebar (`ui/sidebar.go`)

### 3.1 Expanded (240px, `buildSidebar`)
1. Top row: left `menu` button, tooltip "Collapse sidebar" (`toggleSidebar`); right `compose` button, tooltip "New message" (`compose`).
2. Account tiles in a 2-column grid (about 114x67 each, radius 9, idle fill = background, selected = selection, hover = selection at 44%). First tile "Unified" (blue #0a84ff circle, white inbox glyph, 26px). Then one per account: initials avatar, label = DisplayName or local part of email, ellipsised. Click: `selectAccount` (sets account, Inbox, clears search and selection, reloads labels and threads). No-op if already on that account's Inbox without a search.
3. Scrollable mailbox list:
   - Section caption "Inboxes": row "Inbox".
   - Section caption "Favorites": STARRED, DRAFT, SENT, ALL_MAIL (only if the account has it), SPAM, TRASH in that order; missing ones synthesised; then any other non-user, non-hidden label (`mailboxes`, `favoriteOrder`).
   - Hidden labels: UNREAD, CATEGORY_*, all coloured star/check variants, CHAT, IMPORTANT (`hiddenLabels`).
   - "Labels" header with chevron (down = open, right = collapsed), click toggles and persists; only shown when user labels exist (`labelsHeader`).
   - User labels sorted case-insensitively by full name; "Parent/Child" shown as a tree, 16px indent per `/`, leaf name only. Rows with children have a 14px chevron column; clicking the row both toggles expansion and selects the label. A row is visible only if every `/` prefix is expanded (`userLabelRows`, `pathOpen`, `displayLeaf`). Groups start collapsed.
4. Row anatomy: 14px disclosure column, 20px icon, name (ellipsis), unread count on the right (13px subtle, hidden when 0). Selected when it is the active label and no search is active. Radius 7, pointer cursor (`navRow`).
5. Footer (separator above): `person` "Contacts" (`openContacts`), `settings` "Settings" (`openSettings`), `moon`/`sun` "Toggle app theme" (shows the mode a click switches to, `toggleDark`); centre: sync status text (subtle, ellipsised); right: error badge (only if errCount>0) and `sync` "Check for new mail" (`syncNow`).

### 3.2 Mini (48px, `buildMiniSidebar`)
`menu` "Expand sidebar", compose, Unified badge, account badges (selected = tile highlight), separator-less list of Inbox + Favorites icons only (no user labels, no counts), footer stacked: separator, Contacts, Settings, theme, error badge, sync. No tooltips on account badges or mailbox icons (only buttons have them). Account initials use DisplayName or full email.

### 3.3 Counts and account scope
- `GetLabels(labelAccountID)` and `GetLabelUnreadCounts(activeAccount)` (`ui/ui.go:reloadLabels`). Counts are unread **threads** per label; Unified sums accounts (`storage/labels.go:GetLabelUnreadCounts`).
- In Unified view the label list comes from the **first account only** (`ui/ui.go:labelAccountID`).

## 4. Thread list

### 4.1 List toolbar (`ui/listtoolbar.go:buildListBar`)
No rows ticked: `[select-all checkbox] [chevrondown "Select"] [sync "Refresh"] [more "More"] <bold 19px title, ellipsised> ... [filter "Filter conversations"]`.
Rows ticked: title and filter are hidden; bar is `[checkbox][Select][Refresh] gap [archive "Archive"][spam "Report spam" or "Not spam" in SPAM][trash "Delete"] gap [move "Move to"][tag "Labels"][more]`, horizontally scrollable if too narrow.

| Control | Action | Backend |
|---|---|---|
| Checkbox | checked only when all loaded rows ticked; toggles all/none of loaded rows | none |
| Select menu | All, None, Read, Unread, Starred, Unstarred (replaces the tick set) (`selectWhere`) | none |
| Refresh | `syncNow` | `Sync`, `DrainPendingOps` |
| Archive | `bulkArchive`, then undo bar | `ArchiveThread` each |
| Spam / Not spam | `bulkSpam` | `MarkThreadSpam` / `MarkThreadNotSpam` |
| Delete | `bulkTrash` (optimistic removal), undo bar | `TrashThread` each |
| Move to | menu: Inbox, Spam (not in SPAM), Trash (not in TRASH), separator, every user label (full name) (`moveToItems`). Inbox = add INBOX; label = add label then archive (`bulkMoveTo`) | `SetThreadLabel`, `MarkThreadSpam`, `ArchiveThread` |
| Labels | menu of user labels, checkmark when all ticked rows have it; click toggles; "No labels" disabled if none (`labelItems`) | `SetThreadLabel` |
| More | Mark as read, Mark as unread, separator, Add star, Remove star, Mark as important, Mark as not important; all disabled with nothing ticked | `GetThread` + `MarkMessageRead` (all unread messages) / `MarkMessageUnread` (last message); `SetThreadLabel` STARRED / IMPORTANT |

- Move to and Labels with rows from more than one account show info dialog title "Labels": "Select conversations from a single account to move or label them." (`oneAccount`).
- Bulk operations apply only successful rows and show the first error (`bulk`).
- Removing a label equal to the active view removes those rows.

### 4.2 Title and filter
- Title (`refreshListHeader`): label display name; with a specific account `"<Label>: <account DisplayName or email>"`; during search `"Search: <query>"`.
- Filter menu (`filterItems`, `setFilter`): All, Unread, Starred, With attachments, current one checkmarked; glyph turns accent blue while active. Remembered per account+label for the session. Uses `FilterThreads(filter, account, label, query, limit, offset)`.
- Load error: wrapped line below the toolbar "Could not load mail: <error>".

### 4.3 Rows (`ui/threadlist.go:newThreadRow`, `setRow`)
Rows are separated by 1px lines (Fyne default list). About 53px high expanded, 34px in mini mode.

Common left gutter: 18px checkbox, then a 10px unread dot (primary blue, only when unread).

Expanded sidebar (two lines):
- Line 1: sender names (ellipsis) + message count (only if >1, subtle, never truncated) ... star icon 14px (if starred), paperclip 14px (if attachments), date.
- Line 2: subject (natural width, up to full line) then `" - " + snippet` (subtle, ellipsis; hidden if under 40px remain) ... label chips right.

Mini sidebar (single wide line): sender+count in a 190px column | subject - snippet (flex) | chips, star, clip, date.

- Unread: sender, subject, date bold; row background = chip colour at about 44% alpha. Read: transparent. Ticked: selection colour. Selected (open) row: Fyne list selection highlight.
- Participants (`displayParticipants`): split header list on commas outside quotes/brackets, take display name (else address); if more than one participant use first word of each; join with ", ". Source string is `GROUP_CONCAT(DISTINCT from_addr)` (`storage/threads.go:threadSummarySQL`).
- Date (`ui/format.go:formatListDate`): today `3:04 PM`; `Yesterday`; under 7 days weekday name; same year `Jan 2`; else `1/2/06`.
- Chips: at most 2, user labels only; radius 5, 13px, padding 1x7; label background with label text colour (else #000 at 82%); no colour = chip token + foreground.
- Subject/snippet are those of the newest message; snippet is HTML-unescaped (`desktop/types.go:threadSummaryToItem`).

### 4.4 Interaction
- Click opens the thread (`openThread`); clicking the already open one does nothing.
- Checkbox click ticks without opening.
- ⌘/Ctrl-click toggles the tick and moves the anchor; Shift-click ticks anchor..row (replace), with ⌘/Ctrl+Shift adds (`modClick`, `anchorRow`).
- No row context menu, hover actions, drag-and-drop or double-click action exists.
- Ticks are cleared when account, label, search or filter changes (`resetCursor`).

### 4.5 Paging and footer (`fetchThreads`, `loadMore`, `showFooter`)
- Page size 60 (`pageSize`). Rendering any of the last 5 rows loads the next page automatically.
- If the local store runs out, `LoadOlder(account, label)` pulls older mail from Gmail, then re-fetches.
- Footer row (only when list non-empty): loading: "Loading older emails…" + indeterminate bar; all loaded: "No more emails"; failed: "Could not fetch older emails" + button `Fetch more`; otherwise `Fetch more`.
- Source: search `SearchInbox(query, 50)` (no paging); label INBOX `GetInbox`; else `GetLabelThreads`.
- A background reload of the same view refetches as many rows as already loaded (min 60), keeps the open row highlighted, refreshes the open conversation, and closes it if it was a draft that disappeared (`reloadThreads`, `syncOpenThread`). Stale responses are dropped by generation counter.

### 4.6 Empty states (`refreshEmpty`), centred subtle text 40px below the toolbar
"Searching…", "Loading…", "No <unread|starred|attachment> results for “q”", "No results for “q”", "No <unread|starred|attachment> conversations", "No drafts", "No conversations". Nothing is shown with no accounts or when there is a load error.

## 5. Reader

### 5.1 Toolbar (`ui/reader.go:toolbar`)
Left: `archive` "Archive" (`archive`, `ArchiveThread`), `trash` "Trash" (`trash`, `TrashThread`), `unread` "Mark unread" (`markUnread`, `MarkMessageUnread` on the last message; cancels the auto-read timer), gap, `spam` "Spam" (`spam`: `MarkThreadSpam`, or `MarkThreadNotSpam` in SPAM), gap, `star`/`starfill` gold "Star"/"Unstar" (`toggleStar`, `SetThreadLabel STARRED`, optimistic with rollback), `tag` "Labels" (`labelPicker`). All disabled with no conversation selected. These act on the open thread only, not on ticked rows (Labels is the exception: `labelPicker` prefers ticked rows).
Right: search field (250px minus toggle width, placeholder "Search", magnifier icon at right) and mail theme toggle `sun`/`moon` "Switch mail to light mode"/"... dark mode" (`ui/mailmode.go:mailToggle`).
No reply/forward/print/snooze buttons exist in the toolbar.

### 5.2 Empty states
- No accounts: welcome panel: "Welcome to mailrat" (24 bold), "Sign in with Google to read and send mail.", primary button "Add Account…" with person icon (`ui/auth.go:welcome`).
- Nothing selected: centred "No Conversation Selected" 18px bold subtle.

### 5.3 Header (`conversation`, `ui/flow.go:subjectFlow`)
- Subject 24px bold, wraps word by word, padding 8; label chips follow the last word and wrap with it.
- Chips for user labels and INBOX: radius 5, 13px, `name` + `×`. Name click opens that label; `×` removes it (`removeLabel`, `SetThreadLabel false`, no undo). Colours: label's own, else #e7e7e7 with #2b2b2b or white by contrast (`labelColors`).
- Indeterminate progress bar under the subject while loading.
- The conversation scrolls; it opens scrolled to top. Rebuilds (expand, images, mail theme) keep scroll position.

### 5.4 Message cards (`messageCard`, `expanded`)
- Order oldest to newest (`GetThread`). Newest and every unread message start expanded, others collapsed. Clicking a header toggles.
- Threads with more than 3 messages show first + last 2; the middle is replaced by a bar: round badge with the hidden count and a horizontal rule; click unfolds all (`hiddenBar`, `allKey`).
- Header: 40px avatar; sender display name 19px bold; date right (subtle) (`formatMessageDate`: `Today at 3:04PM`, `Yesterday at ...`, `Jan 2 at ...`, `Jan 2, 2006 at ...`). Expanded: second line `To:  name, name` (To only; Cc/Bcc are not shown) and a `reply` icon button "Reply" replying to **that** message. Collapsed: one-line snippet.
- Separator under each card. With more than 1 message, the keyboard message cursor shows a 3px primary bar on the left edge.
- Body, images button, quote, attachments are indented 52px.
- Reply bar below the last card (indent 52px, spacing 12/16): buttons `Reply`, `Reply all`, `Forward` with icons (act on the last message) (`replyBar`; `forward` first downloads all attachments via `GetAttachmentData`).
- Draft thread (label DRAFT): bar shows `Edit draft` (`editDraft`, `OpenDraft`) or, if that draft's window is open, "You're already editing this draft" + `Switch to window`.

### 5.5 Body states (`messageBody`, `bodyPlaceholder`, `fetchBodies`)
- Missing bodies are fetched with `GetMessage`, max 6 concurrent, stored ones shown at once.
- "Loading message…"; "Could not load this message: <err>" + `Retry`; "(This message has no content.)". If the body renders to nothing but there is a snippet, the snippet is shown.
- A message deleted on the server (`mail.ErrMessageGone`) is removed; if all are gone the reader clears and the list reloads.
- `GetThread` failure: error dialog, selection cleared so a second click retries.

### 5.6 Mark as read
3s after opening a thread with unread messages (`markReadWait`, `scheduleMarkRead`), `MarkMessageRead` for each unread one. Cancelled by leaving or by Mark unread. Failure: logged to the error log, row stays unread.

### 5.7 HTML rendering rules (`ui/render.go`, `ui/band.go`, `ui/table.go`, `ui/mailmode.go:mailRender`)
The native view is **not** a browser: it renders a reduced rich text. Incoming HTML is **not** sanitised before this point (`mail.SanitizeHTML` is used for outgoing, quoting and signatures only).

- HTML detection by real tags (`ui/html.go:isHTML`); otherwise plain text: whitespace preserved, blank lines split paragraphs, `http(s)` URLs become links.
- Removed entirely: script, style, head, title, template, noscript, meta, link, svg, object, iframe, embed, applet, frame(set), base, input, button, select, textarea, canvas, audio, video, source, math, dialog; and any element styled `display:none`, `visibility:hidden`, `max-height:0`, `font-size:0`.
- Kept styles: bold (b, strong, th, font-weight>=600), italic, underline, monospace (code, tt, kbd, samp, pre), h1/h2 = 24px, h3-h6 = 19px (all headings bold), text colour (`font color`, `color:`). Author font families and sizes are ignored; body is 14px.
- Links only http, https, mailto; click opens in the system browser/mail handler.
- Lists: indented `•` or `1.`; `<hr>` a rule; `br` a line break.
- Tables: grid only for data tables (2+ columns, no block content in cells); otherwise rows with inline cells join as `a │ b`, block cells stack.
- Backgrounds: solid colours on block elements only, painted as full-width bands; no background images, gradients or inline highlights.
- Colour repair: text under 3.5:1 contrast against its background gets lightness mirrored, else default foreground; links on painted bands need 4.5:1 (`readable`, `linkColor`).
- Dark mail mode: `mail/darkmode/adapt.go:Adapt` (backgrounds with OKLab L>0.62 darkened, hue kept; text contrast 4.5:1, 3:1 large). Light mode: same pass with `KeepColors`. Toggling affects only the body, folded quote, image button and attachment panel; chrome, header and list follow the app theme.
- Quotes: the **first** `blockquote`, `.gmail_quote`, `.yahoo_quoted`, `.moz-cite-prefix`, `#divRplyFwdMsg`/`#appendonsend` (to end), or plain-text `On ... wrote:` / first `>` line, is folded behind a `…` button (not if the message starts with it). Expanded: one continuous 1px #ccc bar (7px before, 8px after), not selectable. Nested inline quotes get the same bar.
- Remote images: blocked by default; each replaced by `[alt]` (alt default "image"). A low-emphasis button "Load N remote image(s)" loads them for that message, this session (`u.images`). Only `<img>` with http(s) src is ever fetched; `data:`, `cid:`, `file:` stay as `[alt]`. Images with width or height 1-2 are dropped (tracking pixels). Loaded images: max 10MB, PNG/JPEG wider than 1200px downscaled (`ui/imagerepo.go`). There is no "always load" setting.
- Mojibake is repaired and snippet entities unescaped server-side (`desktop/types.go:messageToItem`).

### 5.8 Text selection and copy (`ui/selwidget.go`, `ui/selbody.go`)
Drag selects; double-click word; triple-click paragraph; Shift-click extends; Shift+arrows/Home/End extend; selection cannot span messages (only one body holds a selection). ⌘C copies HTML + plain text (lists, quotes `>`, links, bold/italic/underline/code/headings; no colours) (`fragment`). ⌘A selects the body. Right-click menu: `Copy` (disabled without selection), `Select All`. Esc clears selection (and then also acts as app Esc).

### 5.9 Attachments (`ui/reader.go:attachmentCard`, `ui/attachments.go`, `ui/attachicons.go`)
- Panel per message (radius 10, input background, border) titled "1 Attachment" / "N Attachments"; tiles 240x58: 36px coloured badge, name (ellipsis), size (`humanSize`: `%.1f MB`, `%d KB`, `%d B`).
- Badges: PDF #d93a2f, DOC #2a5ad6, XLS #1e8e4a, PPT #e06a1b, TXT #757b85, IMG #8e44ad, ZIP #b08a1a, AUD #0e8f8f, VID #c23a7a, `</>` #3d4f6b, FILE #5f6b7a; chosen by extension then MIME (`kindByExt`, `attachmentKind`).
- Click: `GetAttachmentData`, write to a private temp dir, open in the OS default app (temp dir wiped at start and exit).
- Right-click: `Save` (native save dialog, default ~/Downloads, confirm overwrite); with 2+ files also `Save all to folder…` (names sanitised, duplicates get ` (1)`, `uniqueName`, `sanitizeFilename`).
- No inline preview, no visible download button.

## 6. Search
- Field in the reader toolbar (`ui/shortcut.go:searchEntry`). Enter runs (`runSearch`, trimmed; same query ignored). Emptying the field restores the mailbox. Esc only blurs. `/` focuses.
- Scope: **all accounts, all mail stored locally**, ignoring the selected account and label; max 50 results (with a filter active, the page limit of 60 and the filter of the originating view apply).
- Semantics (`storage/threads.go:LocalSearchThreadSummariesFiltered`): every whitespace term must match as a word prefix (FTS) somewhere in the thread (subject, body, from/to/cc/bcc) or as a substring of an attachment name; terms without letters/digits are ignored; no operators; newest first. No server-side Gmail search, history or suggestions.
- Selecting a label or account clears the search.

## 7. Compose (`ui/compose.go:compose`)

### 7.1 Layout
Top: form with right-aligned bold captions: `From` (dropdown of account emails), `To`, `Cc`, `Bcc` (all always visible, placeholders = caption), `Subject` (no placeholder). Below it the inline suggestion strip. Middle: formatting toolbar + editor. Bottom: attachment chips + total, then paperclip button "Attach files" (left), `Discard` and primary `Send` with send icon (right).
- Without accounts: error "no accounts connected — add one in Settings".
- From default: the draft's account, else the active account, else General "Send new mail from", else first (`defaultAccountID`). No alias choice.
- Initial focus: To when empty, else body.
- Tab order: To, Cc, Bcc, Subject, body, attach, Discard, Send.

### 7.2 Editor (`ui/wysiwyg*.go`)
Toolbar (text buttons, active state highlighted primary, horizontally scrollable): undo, redo (disabled when empty), `B`, `I`, `U`, `S`, `Color` (menu: Default, Black #000000, Red #d32f2f, Orange #ef6c00, Green #2e7d32, Blue #1565c0, Purple #6a1b9a, Gray #757575), size select (Small 11px, Normal, Large 18, Huge 28; placeholder "Size"), `Link`, `• List`, `1. List`, `Quote`, `Clear` (removes inline formatting, keeps links). No font family, alignment or indent.
- Link dialog: title "Link", field `URL`, placeholder "https://example.com (empty removes the link)", `Apply`/`Cancel`. Normalisation (`cleanLink`): bare host gets `https://`, bare address `mailto:`; otherwise info "Only http, https and mailto links are supported." With no selection and no link at caret the URL is inserted as text.
- Behaviour (`wysiwyg_model.go`): Enter on an empty list/quote line leaves the block; Backspace at the start of such a line makes it a plain paragraph; Tab/newline characters in pasted text become 4 spaces/paragraphs; typing after a link does not extend it; undo depth 200, consecutive typing/deleting coalesced; caret moves by grapheme cluster; ⌘/Ctrl/Alt+arrows/Backspace/Delete work by word; double-click selects word.
- Paste (`wysiwyg_paste.go`): HTML clipboard (up to 2MB) is sanitised, keeps paragraphs, lists, quotes, b/i/u/s, links; drops colours and sizes. ⌘⇧V pastes plain.
- Output HTML (`wysiwyg_html.go:toHTML`, `parasHTML`): one `<div>` per line (`<div><br></div>` empty); `ul/ol style="margin-top:0;margin-bottom:0"`, `li style="margin-left:15px"`; blockquote `margin:0 0 0 0.8ex;border-left:1px solid #ccc;padding-left:1ex`; signature wrapped in `div.gmail_signature`; quote in `div.gmail_quote` with `div.gmail_attr`; passed through `mail.SanitizeHTML` (`mail/sanitize.go` allowlist).
- Legacy drafts stored as BBCode-like markup are converted by `ui/richtext.go:markupToHTML`.

### 7.3 Recipients autocomplete (`recipientEntry`, `ui/suggest.go`)
On each keystroke, the token after the last unquoted comma goes to `SearchContacts(account, token, 8)`; results listed inline under the form as full-width buttons "Name <email>" (first highlighted). Down/Up wrap; Enter or Tab accept; Esc closes; click accepts. Inserted as `Name <email>, ` (name quoted if it contains specials). Ranking: name prefix, then email/word prefix, then substring; includes "other contacts" from recent mail (`desktop/app.go:SearchContacts`, `desktop/contacts.go:rankContacts`). No recipient chips; fields are plain text.

### 7.4 Reply / forward seeding (`ui/format.go`)
- Subject: `Re: ` / `Fwd: ` unless already present (case-insensitive).
- Reply To = Reply-To (if usable and not all mine) else From; replying to own message goes to its original To. Own addresses = all accounts plus send-as aliases (`ownAddrs`, `Aliases`).
- Reply all Cc = original To + Cc minus own, To, duplicates.
- Sets `InReplyTo` = Message-ID, `References` chain, `ThreadID`. Forward sets none of these, has empty To, carries all attachments.
- Reply quote: `On Mon, Jan 2, 2006 at 3:04 PM, <From> wrote:` + blockquote of sanitised original (plain text escaped, newlines to br).
- Forward block: `---------- Forwarded message ---------`, From, Date, Subject, To, Cc, then original (no blockquote).
- Editor content for new/reply/forward: empty line, signature, quote. Quote is **collapsed behind `…`** (tooltip "Show trimmed content"/"Hide trimmed content"; Enter also activates); hidden quote is still sent; caret/selection/copy skip it.
- Signature: `Signature(account, fromEmail)` inserted asynchronously for new/reply/forward (not reopened drafts) with one blank line before; no `-- `. Changing From swaps it, unless the user edited it. Inserting it does not count as an edit (`compose_doc.go:replaceSignature`).

### 7.5 Attachments (`ui/compose_attach.go`)
- Paperclip or ⌘⇧A opens a native multi-file picker; files can be dropped anywhere on the window (no drag highlight).
- Chips 300x38, wrapping, max 2 visible rows then scroll: icon (`image` for image/*, else `file`), name (ellipsis), size, `×` "Remove <name>". A chip is focusable (2px primary ring); Delete/Backspace removes it and focuses a neighbour (body after the last).
- Total line: "N file(s), X of 25 MB". Area hidden when empty.
- Limit 25MB (`mail.MaxMessageBytes`, encoded attachments + body, `CheckAttachments`). Rejected files listed in one error dialog, one line each `name: reason`; folders: "is a folder; attach files, not folders".

### 7.6 Drafts, send, discard
- Autosave every 10s only if changed (`draftInterval`, `SaveDraft(localID, msg)`, local first, synced by the queue); writes are serialised in order. Failed save retries next tick.
- Closing the window saves silently (no prompt). An untouched window saves nothing.
- Changing From discards the draft under the old account (`DiscardDraft`) and starts a new one.
- Reopening: `OpenDraft(account, messageID)` returns recipients, subject, body, attachments, DraftID; only one window per draft (focus existing).
- `Discard`: confirm "Discard draft?" / "This draft will be deleted." (Fyne default Yes/No) then `DiscardDraft` and close.
- `Send`: requires something in To/Cc/Bcc else error "add at least one recipient". No subject or forgotten-attachment warnings, no send delay/undo. Buttons disabled while in flight; `SendMessage`. Success: close, discard draft, OS notification title "mailrat" body "Message sent", remove Edit draft bar, then sync. Failure: error in the compose window, buttons re-enabled; if the window was already closed: main-window error "<err> (the message was kept in Drafts)".
- Esc does not close the compose window.

## 8. Dialogs, menus, popups

General (`ui/shortcut.go:modalOpen/closeModal`): while a dialog or menu is open, single-key shortcuts are off; Esc closes the topmost one.

| Dialog | Content / buttons | Source |
|---|---|---|
| Error | title "Error", message, OK (Fyne default) | `ui/ui.go:showError`, `ui/errors.go:showErrorIn` |
| Error Log (560x360) | read-only but selectable text, newest first, lines `Jan 2 15:04:05  message` or `No errors.`; `Clear` (`ClearAPIErrors`, resets badge) / `Close` | `ui/ui.go:showErrorLog`, `GetAPIErrors` |
| Keyboard shortcuts (520x560) | two-column list, monospace keys, sections Navigation/Actions, `Close` | `ui/shortcut.go:showShortcutHelp`, `shortcutHelp` |
| Go to label (360x380) | filter input "Go to label…", up to 8 buttons (Inbox, favorites, user labels), Enter picks first, `Cancel` | `goToLabel` |
| Label as (360x420) | input "Label as…", checkbox list of user labels (sorted), `Create "<name>"` button when no exact match (`CreateLabel`, auto-ticked), `Apply`/`Cancel`. Enter: if exactly one shown, tick it; apply. Labels only on some targets start unticked and untouched | `labelPicker`, `showLabelPicker` |
| Link | section 7.2 | `wysiwyg.go:EditLink` |
| Discard draft? | section 7.6 | `compose.go` |
| Labels (info) | section 4.1 | `oneAccount` |
| Remove account | "Delete <email> and all its local mail?" | `settings.go:accountsTab` |
| Refetch all mail | confirm, then info "Refetching" | `settings.go:accountsTab` |
| Delete (contacts) | "Delete <name>?" / "Delete N contact(s)?" | `contactspage.go:confirmDelete` |
| Google credentials needed (460x280) | section 10 | `auth.go:askForCredentials` |
| Sign in with Google (480x300) | section 10 | `auth.go:showLogin` |

Context menus exist only on: reader body (Copy, Select All), attachment tile (Save, Save all), and Fyne default text-entry menus (cut/copy/paste/select all).
Dropdown menus: list Select, Move to, Labels, More, Filter, compose Color.

## 9. Status, progress, notifications, undo, errors
- Undo bar (`ui/undobar.go`): bottom-centre, 24px up, bordered input-bg box radius 6, message + `Undo`; 10s (`mail.UndoWindow`); not modal; only one, a new one replaces it. Messages: "Conversation moved to Trash" / "N conversations moved to Trash"; "... archived" (only if they were in Inbox; undo re-adds INBOX via `SetThreadLabel`); "... marked as spam" (undo `MarkThreadNotSpam`). Trash undo = `UndoTrashThread` ("too late to undo" after window). After undo: reload threads and labels. No keyboard shortcut for Undo. Label moves, star, not-spam, mark read have no undo.
- Sync status: "Syncing…" or "Syncing <email>…" in the footer; sync icon spins (12 steps per second) and its tooltip is the status text. `syncNow` ignored while syncing.
- Events (`ui/ui.go:handleEvent`): `sync:progress` status; `sync:complete` clear + reload labels; `inbox:updated` reload threads; `accounts:updated` close login, reload all, **open Settings**, sync; `account:add:retry` error, dialog stays; `account:add:error` close login, error if message non-empty; `api:error` badge +1.
- Sync triggers: once at launch after accounts load; manual; every 15m/1h per setting and after wake (`desktop/app.go:syncLoop`); after send; after sync-scope change.
- Error badge: orange #ff9f0a warning icon + count; opens Error Log (keeps newest 200 backend errors plus UI load errors "could not load accounts|labels|unread counts|more threads|older mail: ...").
- Notifications: only "Message sent". No new-mail notifications, no dock/app badge, no favicon count. The only badges are sidebar unread counts and the error count.
- Loading indicators: list "Loading…" text, list footer bar, reader progress bar, "Loading message…".
- Quit (SIGTERM/window close): temp files removed, `Shutdown` flushes pending trashes.

## 10. Accounts and sign-in (`ui/auth.go`)
1. `addAccount`: if `!HasCredentials()` show "Google credentials needed" with text: "mailrat signs in through your own Google Cloud OAuth client." and steps: enable Gmail API and People API; create OAuth client ID of type “Desktop app”; add your Google address as a test user; download the client JSON and choose it here. Buttons `Choose credentials.json…` / `Cancel`.
2. File picker (*.json) then `ImportCredentials`; continues to sign-in if there are no accounts.
3. `BeginLogin` returns the URL (browser opened by backend). Dialog "Sign in with Google": "Finish signing in with Google in your browser. This window closes when you're done.", `Open Browser` (`OpenLoginBrowser`; failure text "Could not open a browser. Use Copy Link and open it yourself."), `Copy Link` (becomes "Copied"), separator, hint "Browser on another device? After approving, copy the full address from its address bar (the page may fail to load) and paste it here.", input "Paste the address from the browser after sign-in" + `Continue` / Enter (`SubmitLoginCode`), `Cancel` (`CancelLogin`).
4. Dialog attaches to Settings if open, else main window.

## 11. Settings window (`ui/settings.go`)
Tabs `Accounts`, `Labels`, `General`; selected tab survives rebuilds; Esc closes (when no dialog and nothing focused, or from the text inputs). All settings save immediately; no Save button.

**Accounts**: one card per account titled `DisplayName  ·  email` (or email): `Name` input (placeholder "Display name") + `Rename` / Enter (`RenameAccount`); `Sync mail from` select: All time, Past year, Past 90 days, Past 30 days = all/1y/90d/30d (`Get/SetAccountSettings`); right-aligned `Refetch all mail` (confirm: "This deletes all local mail for <email> and downloads it again. Local changes that have not synced will be lost." then `RefetchAccount`, info "Downloading all mail for <email> again. This can take a while; progress shows in the sidebar.") and red `Remove` (`RemoveAccount`; active account falls back to Unified). Empty: "No accounts yet. Add a Google account to get started." Footer: primary `Add Account…`, `Import credentials.json…`, "Google credentials: configured|not configured".

**Labels**: without accounts "Add an account to choose what to sync.". Intro "Choose how much mail to keep synced per label. Older mail loads on demand as you scroll.", account select, scrollable rows: label name + mode select (Everything, Last N days, Last N emails) + 80px number input (hidden for Everything; default 30; validation "enter a number of 1 or more"; saved 700ms after typing stops, immediately on mode change) (`GetSyncConfigs`, `SetSyncConfig`, which starts a sync).

**General**: `Check for new mail`: Every 15 minutes, Every hour, Manually (15m/1h/manual); `Send new mail from`: account emails (`Get/SetGlobalSettings`).

No theme, signature, notification, image or shortcut settings.

## 12. Contacts window (`ui/contactspage.go`)
- Split 0.62 list / detail. Search "Search contacts" (focused on open), `Delete (n)` (red, only with ticks), primary `Create contact` with person icon.
- Data: `ListContacts(account)`, `FrequentAddresses(account, 200)`; scope = active account at open time.
- No query: "Frequently contacted" (max 8 saved), "Contacts (N)", "Other contacts" (seen in mail, not saved). Query: flat list matching name/email/phone, or "No contacts match". Headers not selectable.
- Row: checkbox (saved only), 28px avatar, 3 equal columns name/email/phone.
- Detail: "Select a contact"; else 72px avatar + 22px name, email, phone, `Send email` (compose with To), `Edit`, `Delete`; unsaved: "Not in your contacts yet" + `Add to contacts`.
- Form "Create contact"/"Edit contact": `Save to` (new contact with 2+ accounts), Name, Email, Phone; `Cancel`, primary `Save` (Enter in Phone saves). Empty email: "enter the contact's email address". `SaveContact` (validates a bare address), `DeleteContact`.
- Esc closes the window.

## 13. Keyboard shortcuts (`ui/shortcut.go` unless noted)

Plain keys work when no text field has focus and no dialog/menu is open (also while the reader body has focus).

| Keys | Context | Action |
|---|---|---|
| g i / g s / g t / g d / g a | main | Inbox / Starred / Sent / Drafts / All Mail (second key within 3s; unknown second key is swallowed) |
| g l | main | Go to label dialog |
| Esc | main | close dialog/menu; else cancel g, blur, close conversation and reload list |
| j / k | main | open next (older) / previous (newer) conversation, scroll into view |
| o, Enter | main | open cursor conversation; if open: draft = edit, else expand/collapse cursor message |
| n / p | conversation | next / previous message, expands it (unfolding the middle) and scrolls to it |
| x | list | tick cursor row |
| c, d | main | compose |
| / | main | focus search |
| ? | main | shortcut help |
| e | main | archive ticked, else open thread |
| y | main | in Inbox archive; in Starred unstar; elsewhere nothing (open thread) |
| # | main | trash ticked, else open |
| ! | main | spam (not-spam in SPAM) ticked, else open |
| s | open thread | toggle star |
| l | main | Label as (ticked, else open) |
| + , = | open thread | mark important |
| - | open thread | mark not important (leaves view if in Important) |
| r, R | open thread | reply (last message) |
| a, A | open thread | reply all |
| f, F | open thread | forward |
| I | open thread | mark read |
| U, _ | open thread | mark unread |
| u, N | main | check for new mail |
| v | main | toggle mail light/dark |
| ⌘R / ⌘⇧R / ⌘⇧F | main | reply / reply all / forward |
| ⌘Backspace | main | trash open thread |
| ⌘, | main | Settings |
| ⌘N / ⌘G | menu | new message / check mail |
| Up, Down, Space | list focused | move list focus / select (Fyne default `widget.List`) |
| Enter | search | run search |
| Esc | search | blur |
| ⌘Enter | compose | send |
| ⌘⇧A | compose | attach files |
| ⌘B / ⌘I / ⌘U / ⌘K (also Ctrl on mac) | editor | bold / italic / underline / link |
| ⌘C / ⌘X / ⌘V / ⌘A / ⌘Z / redo (Fyne default chord) | editor | copy, cut, paste rich, select all, undo, redo |
| ⌘⇧V | editor | paste plain |
| Arrows, Home, End, PageUp/Down (+Shift, +Ctrl/Alt) | editor | navigate/select; Ctrl+Home/End document ends |
| Enter | editor `…` button | toggle quote |
| Down / Up / Enter / Tab / Esc | suggestion list | move, accept, close |
| Delete, Backspace | attachment chip | remove |
| Shift+arrows, Home, End; ⌘C; ⌘A | reader body | extend selection, copy, select all |
| Esc | settings, contacts | close window |
| Esc | Go to label, Label as, Link | close dialog |
| Enter | Go to label / Label as / rename / contact phone / paste-URL | pick first / apply / rename / save / continue |

The `?` help text must be reproduced from `shortcutHelp` (it says "⌘Enter Send", "⌘⇧a Attach files", etc.).

## 14. Porting risks and parity decisions

Risks:
1. **Mail HTML security.** A browser would execute/load what the native renderer drops. Incoming bodies are unsanitised: require a strict sanitiser plus sandboxed iframe (no scripts, no same-origin with the app) and CSP blocking all remote loads (img, CSS url(), fonts) until opted in. The app holds OAuth tokens and all mail.
2. **Rendering parity.** A real browser shows richer mail (CSS layout, images, fonts, sizes). Decide: reproduce the reduced renderer of 5.7, or render real HTML (deliberate improvement). Screenshot parity of bodies is not achievable otherwise. `darkmode.Adapt` is Go and can stay server-side.
3. **Browser-reserved shortcuts.** ⌘N, ⌘R, ⌘⇧R, ⌘,, ⌘G, ⌘⇧A, ⌘⇧V, ⌘Backspace can be taken by the browser; Ctrl+N cannot be intercepted in Chrome. Fine inside a Wails webview (menu accelerators), not in a plain browser tab.
4. **OS integration.** Open-in-default-app, Save / Save all to folder, file pickers, paths for attachments (`OutAttachment.Path`), credentials import, OAuth loopback, opening external links, notifications: need Wails bindings or a server API.
5. **Multiple windows.** Compose, Settings, Contacts are separate OS windows; one-window-per-draft, focus-existing and save-on-close must survive as in-app floating panes or real windows (`beforeunload` is unreliable for flushing drafts).
6. **Editor.** contentEditable output differs; match the paragraph model and exact outgoing HTML (7.2), signature swap, collapsed quote, undo coalescing. Use a model-based editor (e.g. ProseMirror family).
7. **Events and concurrency.** Keep generation counters, ordered draft writes and optimistic updates with rollback.

Current quirks (replicate or fix; decide explicitly):
- Unified view lists labels of the first account only; other accounts' chips may not resolve.
- Search ignores account/label scope and stops at 50.
- A nested label whose parent label does not exist can never be shown.
- Toolbar buttons ignore ticked rows while keyboard `e # ! l` use them.
- `?` help says "e or y: archive / remove from view" although `y` acts only in Inbox/Starred.
- Removing the INBOX chip archives without undo.
- Cc is not shown in the reader header.

## 15. Acceptance checklist (browser, 1470x918)

Layout and theme
1. Sidebar is 240px; list about 413px; reader fills the rest; top bars are 48px and aligned.
2. Divider drags; list never narrower than 200px.
3. `menu` toggles to 48px sidebar, list becomes single-line rows at 50% split; state survives reload.
4. Theme button switches light/dark with the colours of section 2 and persists; unset follows OS live.
5. Tooltips appear after 500ms with the listed texts and do not block shortcuts.
6. Icons and mailbox tints match section 2.

Sidebar
7. Tiles: Unified plus one per account in 2 columns; click selects that account's Inbox.
8. Favorites order: Starred, Drafts, Sent, All Mail (if present), Spam, Trash.
9. Hidden system labels never appear.
10. Unread counts show only when above 0 and update after read/archive.
11. Labels section collapses and the choice persists.
12. Nested labels indent, show leaf names, expand on click and select.
13. Footer buttons open Contacts and Settings and toggle theme; sync spins while syncing and shows status.

List
14. Row shows sender(s), count if >1, star, clip, date, subject, snippet, max 2 user chips.
15. Unread rows bold, tinted, blue dot; ticked rows use selection colour.
16. Participant shortening and all five date formats correct.
17. Title shows label, "Label: account", or "Search: q".
18. Checkbox, ⌘-click and Shift-click selection behave per 4.4 without opening threads.
19. Select menu offers All, None, Read, Unread, Starred, Unstarred and ticks accordingly.
20. Ticking swaps title/filter for bulk buttons.
21. Bulk archive removes rows and shows "N conversations archived" with working Undo.
22. Bulk delete removes rows at once; Undo within 10s restores.
23. Bulk spam works; in Spam the button is "Not spam".
24. Move to menu has Inbox, Spam, Trash, user labels; moving to a label also archives.
25. Labels menu ticks common labels and toggles them.
26. More menu: seven actions, disabled with no ticks.
27. Mixed-account move/label shows the single-account info dialog.
28. Filter menu filters (Unread, Starred, With attachments), tints the icon, is remembered per view.
29. Scrolling near the end loads 60 more; footer states match 4.5; `Fetch more` retries.
30. Each empty-state string of 4.6 appears in its condition.
31. Load failure shows "Could not load mail: ...".
32. New mail arriving keeps the open row highlighted and loaded pages.
33. After removing the open thread, the next (else previous) one opens.

Reader
34. No accounts: welcome panel; no selection: "No Conversation Selected" and toolbar disabled.
35. Toolbar Archive, Trash, Mark unread, Spam, Star, Labels each work and call the listed backend method.
36. Star flips immediately and rolls back on error.
37. Subject wraps with chips; chip name navigates; `×` removes.
38. Newest and unread messages expanded; header click toggles.
39. Threads over 3 messages show the count bar; click unfolds.
40. Expanded header shows "To:" and per-message Reply; dates match format.
41. Unread thread is marked read after 3s, not if left earlier or marked unread.
42. Loading, error with Retry, and "no content" body states appear.
43. Remote images are not requested until "Load N remote image(s)" is clicked (check network log).
44. 1x1/2x2 images never load; cid/data images show alt text.
45. Scripts, forms, iframes and hidden elements never execute or render; CSS url() loads nothing.
46. Links open externally; non-http(s)/mailto links are inert.
47. First quoted block folds behind `…` with a single grey bar.
48. `v` and the toolbar sun/moon change only the mail area and persist, keeping scroll.
49. Dark mail is readable (no dark-on-dark), banners keep tinted backgrounds.
50. Select/copy pastes formatted HTML into a rich editor; right-click Copy/Select All works.
51. Attachment panel title, tiles, badges and sizes correct.
52. Click opens/downloads an attachment; right-click offers Save and, with 2+, Save all.
53. Draft thread shows Edit draft, or "already editing" + Switch to window.

Search
54. `/` focuses; Enter searches all accounts; prefix and multi-term AND match; attachment names match.
55. Clearing the field restores the mailbox; Esc only blurs; choosing a label clears search.

Compose
56. New message: From default follows 7.1; To focused; Cc/Bcc visible; signature present.
57. Changing From swaps the signature unless edited.
58. Autocomplete shows up to 8; Down/Up/Enter/Tab/Esc/click behave; inserts `Name <email>, `.
59. Reply fills To (honouring Reply-To), `Re:`, collapsed quote; body focused.
60. Reply all Cc excludes own addresses and aliases.
61. Forward has `Fwd:`, forwarded block, original attachments.
62. `…` expands/collapses the quote; collapsed quote is still sent.
63. Every toolbar button formats and shows active state; undo/redo enable correctly.
64. Link dialog normalises URLs and rejects other schemes.
65. Lists and quotes: Enter/Backspace exit behaviour.
66. Rich paste keeps allowed formatting; ⌘⇧V pastes plain.
67. Outgoing HTML matches 7.2 structure and styles.
68. Attach by picker and drop; chips, total line, remove by click and keyboard.
69. Over 25MB or a folder is refused with a per-file message.
70. Autosave after 10s only when changed; closing keeps the draft; untouched window leaves none.
71. Reopening a draft restores all fields; same draft never opens twice.
72. Discard asks for confirmation and deletes the draft.
73. Send without recipients errors; success closes, notifies "Message sent", removes draft, syncs.
74. Send failure keeps content and re-enables buttons.
75. Sent reply threads correctly (In-Reply-To, References).

Settings and accounts
76. Credentials dialog appears when unconfigured; import then sign-in continues.
77. Sign-in dialog: Open Browser, Copy Link, paste URL, Cancel; rejected code keeps it open.
78. After sign-in Settings opens and sync starts.
79. Rename, sync period, refetch (confirm + info), remove (confirm) work; removed active account falls back to Unified.
80. Labels tab modes and number validation/debounce save correctly.
81. General tab settings persist; selected tab survives refresh; Esc closes.

Contacts
82. Sections and counts correct; search flattens; "No contacts match".
83. View, create, edit, delete, bulk delete, add from Other contacts work.
84. Send email opens compose with To filled; Esc closes.

Status and errors
85. Sync status shows account; repeated sync requests ignored while running.
86. Backend errors raise the badge; log lists newest first, text selectable, Clear resets.
87. Only one undo bar; disappears after 10s; does not block clicks elsewhere.

Keyboard
88. All `g` sequences and the 3s timeout.
89. j, k, o, Enter, n, p, x, Esc behave per section 13.
90. e, y, #, !, l act on ticked rows or the open thread as listed.
91. s, +, =, -, I, U, _, r/R, a/A, f/F, u, N, v, c, d, /, ? behave as listed.
92. Modifier shortcuts of section 13 work (or are documented as browser-blocked).
93. No single-key shortcut fires while typing or while a dialog/menu is open; Esc closes the dialog.
94. `?` dialog content equals `shortcutHelp`.

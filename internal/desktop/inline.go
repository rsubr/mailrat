package desktop

import (
	"context"
	"encoding/base64"
	"html"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/mailrat/mailrat/internal/storage"
)

// cidSrcRe matches a src="cid:..." (or background=) reference in HTML.
var cidSrcRe = regexp.MustCompile(`(?i)\b(src|background)\s*=\s*("cid:[^"]*"|'cid:[^']*'|cid:[^\s>]+)`)

// RewriteCIDs replaces each cid: source in body with url(contentID). An empty
// result leaves the reference as it is.
func RewriteCIDs(body string, resolve func(contentID string) string) string {
	return cidSrcRe.ReplaceAllStringFunc(body, func(m string) string {
		parts := cidSrcRe.FindStringSubmatch(m)
		id := html.UnescapeString(strings.Trim(parts[2], `"'`))[len("cid:"):]
		if dec, err := url.PathUnescape(id); err == nil {
			id = dec
		}
		if u := resolve(id); u != "" {
			return parts[1] + `="` + html.EscapeString(u) + `"`
		}
		return m
	})
}

// AttachmentInfo describes a stored attachment, inline images included.
func (a *App) AttachmentInfo(accountID, messageID, attachmentID string) (storage.Attachment, bool) {
	atts, err := a.store.GetAttachmentsMeta(accountID, messageID)
	if err != nil {
		return storage.Attachment{}, false
	}
	for _, at := range atts {
		if at.AttachmentID == attachmentID {
			return at, true
		}
	}
	return storage.Attachment{}, false
}

// ContentIDs maps the Content-IDs that body refers to onto attachment IDs. Mail
// synced before Content-IDs were stored is fetched again from Gmail once.
func (a *App) ContentIDs(accountID, messageID, body string) map[string]string {
	if !cidSrcRe.MatchString(body) {
		return nil
	}
	read := func() map[string]string {
		atts, err := a.store.GetAttachmentsMeta(accountID, messageID)
		if err != nil {
			return nil
		}
		ids := map[string]string{}
		for _, at := range atts {
			if at.ContentID != "" && at.AttachmentID != "" {
				ids[at.ContentID] = at.AttachmentID
			}
		}
		return ids
	}
	ids := read()
	if len(ids) == 0 && a.refetchAttachments(accountID, messageID) {
		ids = read()
	}
	return ids
}

func (a *App) refetchAttachments(accountID, messageID string) bool {
	if a.accountMgr() == nil {
		return false
	}
	client, err := a.gmailClient(accountID)
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(a.ctx, 15*time.Second)
	defer cancel()
	full, err := client.GetMessage(ctx, messageID)
	if err != nil || len(full.Attachments) == 0 {
		return false
	}
	atts := make([]storage.Attachment, len(full.Attachments))
	for i, at := range full.Attachments {
		atts[i] = storage.Attachment{Name: at.Name, MimeType: at.MimeType, Size: at.Size,
			AttachmentID: at.AttachmentID, Data: at.InlineData, ContentID: at.ContentID}
	}
	return a.store.UpsertAttachments(accountID, messageID, atts) == nil
}

// InlineCIDImages replaces cid: images in body with data: URLs, so the HTML can
// be quoted or edited outside its original message. It also returns the
// attachment IDs that are now part of the body.
func (a *App) InlineCIDImages(accountID, messageID, body string) (string, map[string]bool) {
	ids := a.ContentIDs(accountID, messageID, body)
	used := map[string]bool{}
	out := RewriteCIDs(body, func(cid string) string {
		attID := ids[cid]
		if attID == "" {
			return ""
		}
		info, ok := a.AttachmentInfo(accountID, messageID, attID)
		if !ok || !strings.HasPrefix(info.MimeType, "image/") {
			return ""
		}
		d, err := a.GetAttachmentData(accountID, messageID, attID)
		if err != nil {
			return ""
		}
		used[attID] = true
		return "data:" + info.MimeType + ";base64," + base64.StdEncoding.EncodeToString(d.Data)
	})
	return out, used
}

// DataDir returns (and creates if needed) the directory holding the database
// and credentials: $MAILRAT_DATA_DIR, else ~/.mailrat.
func DataDir() (string, error) { return dataDir() }

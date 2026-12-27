package desktop

import (
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"github.com/mailrat/mailrat/internal/imageproxy"
	"github.com/mailrat/mailrat/internal/storage"
)

// Image loading settings.
const (
	ImagesOff    = "off"
	ImagesSecure = "secure" // default
	ImagesAlways = "always"
)

// ImagesForbidden reports whether a message is in Spam or Trash (or unknown),
// where no image is ever fetched.
func (a *App) ImagesForbidden(accountID, messageID string) bool {
	ids, err := a.store.GetMessageLabelIDs(accountID, messageID)
	return err != nil || slices.Contains(ids, "SPAM") || slices.Contains(ids, "TRASH")
}

var addressRe = regexp.MustCompile(`[^\s<>,;:"'()]+@[^\s<>,;:"'()]+`)

// Recipients are the addresses that must not be passed on to image hosts.
func (a *App) Recipients(accountID, messageID string) []string {
	out := a.Aliases(accountID)
	if acc, err := a.store.GetAccount(accountID); err == nil {
		out = append(out, acc.Email)
	}
	if m, err := a.store.GetMessage(accountID, messageID); err == nil {
		out = append(out, addressRe.FindAllString(m.ToAddr+" "+m.CcAddr+" "+m.BccAddr, -1)...)
	}
	return out
}

// ImagePrefetchQueue lists new incoming mail awaiting its image prefetch.
func (a *App) ImagePrefetchQueue(limit int) ([]storage.Message, error) {
	since, err := a.store.ImagePrefetchSince(time.Now().UnixMilli())
	if err != nil {
		return nil, err
	}
	return a.store.ImagePrefetchQueue(since, limit)
}

// MarkImagesPrefetched takes a message out of that queue.
func (a *App) MarkImagesPrefetched(accountID, messageID string) error {
	return a.store.MarkImagesPrefetched(accountID, messageID)
}

// IsOutgoing reports whether a message is the user's own (sent or draft).
func (a *App) IsOutgoing(accountID, messageID string) bool {
	ids, _ := a.store.GetMessageLabelIDs(accountID, messageID)
	return slices.Contains(ids, "DRAFT") || slices.Contains(ids, "SENT") && !slices.Contains(ids, "INBOX")
}

// sweepImages deletes every cached image that no stored message refers to. The
// cache is keyed by address hash only, so what to keep is read from the mail.
func (a *App) sweepImages() error {
	dir, err := dataDir()
	if err != nil {
		return err
	}
	keep := map[string]bool{}
	if err := a.store.EachMessageBody(func(body string) {
		if doc, err := imageproxy.Parse(body); err == nil {
			for _, k := range doc.Keys() {
				keep[k] = true
			}
		}
	}); err != nil {
		return err
	}
	return imageproxy.Sweep(filepath.Join(dir, "imagecache"), keep)
}

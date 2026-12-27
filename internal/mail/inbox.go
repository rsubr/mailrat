package mail

import (
	"context"
	"errors"
	"slices"

	"github.com/mailrat/mailrat/internal/gmail"
	"github.com/mailrat/mailrat/internal/storage"
)

// ErrMessageGone means Gmail no longer has the message; the local copy was removed.
var ErrMessageGone = errors.New("message no longer exists")

// InboxService provides inbox-level operations.
type InboxService struct {
	store  *storage.Store
	client *gmail.Client // used to lazy-fetch bodies on demand
}

// NewInboxService creates an InboxService.
func NewInboxService(store *storage.Store, client *gmail.Client) *InboxService {
	return &InboxService{store: store, client: client}
}

// GetMessage returns a single message, fetching the body from Gmail if not cached.
func (s *InboxService) GetMessage(ctx context.Context, accountID, messageID string) (storage.Message, error) {
	msg, err := s.store.GetMessage(accountID, messageID)
	if err != nil {
		return storage.Message{}, err
	}

	if msg.CacheState == storage.CacheMetadataOnly && s.client != nil {
		full, err := s.client.GetMessage(ctx, messageID)
		if gmail.IsNotFound(err) {
			// Deleted on the server: drop the local row (labels and attachments cascade).
			if derr := s.store.DeleteMessage(accountID, messageID); derr != nil {
				return storage.Message{}, derr
			}
			return storage.Message{}, ErrMessageGone
		}
		if err != nil {
			return storage.Message{}, err // no body to show: let the caller report it
		}
		msg.Body = full.Body
		msg.CacheState = storage.CacheBodyCached
		msg.HasAttachments = slices.ContainsFunc(full.Attachments, func(a gmail.Attachment) bool { return a.Name != "" })
		if full.MessageID != "" {
			msg.MessageID = full.MessageID
		}
		msg.RecipientsKnown = true
		if full.To != "" {
			msg.ToAddr = full.To
		}
		if full.Cc != "" {
			msg.CcAddr = full.Cc
		}
		if full.Bcc != "" {
			msg.BccAddr = full.Bcc
		}
		msg.ReplyTo, msg.References, msg.InReplyTo, msg.HeadersKnown = full.ReplyTo, full.References, full.InReplyTo, true
		_ = s.store.UpsertMessage(msg)
		if len(full.Attachments) > 0 {
			atts := make([]storage.Attachment, len(full.Attachments))
			for i, a := range full.Attachments {
				// Bytes of large attachments are not downloaded here: that
				// would block opening the thread. They are fetched and
				// cached when the attachment is saved.
				atts[i] = storage.Attachment{
					Name:         a.Name,
					MimeType:     a.MimeType,
					Size:         a.Size,
					AttachmentID: a.AttachmentID,
					Data:         a.InlineData,
					ContentID:    a.ContentID,
				}
			}
			_ = s.store.UpsertAttachments(accountID, messageID, atts)
		}
	}

	return msg, nil
}

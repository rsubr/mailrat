package sync

import (
	"context"
	"fmt"
	"math"
	stdsync "sync"
	"time"

	"github.com/mailrat/mailrat/internal/gmail"
	"github.com/mailrat/mailrat/internal/storage"
)

// seenMessages dedupes message IDs across concurrent queries.
type seenMessages struct {
	mu  stdsync.Mutex
	ids map[string]struct{}
}

func newSeen() *seenMessages { return &seenMessages{ids: make(map[string]struct{})} }

// Skip reports whether messageID was already seen, marking it seen.
func (s *seenMessages) Skip(messageID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.ids[messageID]; exists {
		return true
	}
	s.ids[messageID] = struct{}{}
	return false
}

func (s *seenMessages) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.ids)
}

type historyStats struct {
	added        int
	labelChanges int
}

// maxParallel bounds concurrent full-message fetches.
const maxParallel = 8

// bodyBudget is how long one body-fetch pass may run before it yields; the
// rest of the backlog continues on the next sync.
const bodyBudget = 5 * time.Minute

// planParallel bounds label queries listed and fetched concurrently.
const planParallel = 4

// syncMeta converts fetched metadata to a store write. Labels of a held thread
// are kept while its local change is still undoable.
func (m *Manager) syncMeta(accountID string, meta gmail.MessageMeta) storage.SyncMeta {
	msg := storage.Message{
		ID:        meta.ID,
		ThreadID:  meta.ThreadID,
		MessageID: meta.MessageID,
		AccountID: accountID,
		Subject:   meta.Subject,
		FromAddr:  meta.From,
		ToAddr:    meta.To,
		CcAddr:    meta.Cc,
		BccAddr:   meta.Bcc,
		ReplyTo:   meta.ReplyTo, References: meta.References, InReplyTo: meta.InReplyTo, HeadersKnown: true,
		RecipientsKnown: true,
		Snippet:         meta.Snippet,
		InternalDate:    meta.InternalDate,
		IsUnread:        meta.IsUnread,
		CacheState:      storage.CacheMetadataOnly,
	}
	keepLabels := false
	if m.isHeld(accountID, meta.ThreadID) {
		if existing, _ := m.store.GetMessageLabelIDs(accountID, meta.ID); len(existing) > 0 {
			keepLabels = true // local trash still undoable; keep its labels
		}
	}
	return storage.SyncMeta{Msg: msg, LabelIDs: meta.LabelIDs, SetLabels: !keepLabels}
}

// storeMessageMetadata writes metas in one transaction (with the optional
// cursor), so a batch is stored whole or not at all.
func (m *Manager) storeMessageMetadata(accountID string, metas ...gmail.MessageMeta) error {
	return m.storeBatch(accountID, storage.SyncBatch{Metas: m.syncMetas(accountID, metas)})
}

func (m *Manager) syncMetas(accountID string, metas []gmail.MessageMeta) []storage.SyncMeta {
	out := make([]storage.SyncMeta, len(metas))
	for i, meta := range metas {
		out[i] = m.syncMeta(accountID, meta)
	}
	return out
}

func (m *Manager) storeBatch(accountID string, b storage.SyncBatch) error {
	if err := m.store.ApplySyncBatch(accountID, b); err != nil {
		return fmt.Errorf("store sync batch: %w", err)
	}
	return nil
}

// historyEdits turns label history events into store edits; messages in skip
// were just fetched fresh from Gmail, so their labels are already current.
// Held threads are looked up with one query for all events.
func (m *Manager) historyEdits(accountID string, events []gmail.HistoryEvent, skip map[string]struct{}) ([]storage.SyncLabelEdit, historyStats) {
	var stats historyStats
	var changes []*gmail.LabelChange
	var adds []bool
	var ids []string
	for _, event := range events {
		switch {
		case event.LabelsAdded != nil:
			changes, adds = append(changes, event.LabelsAdded), append(adds, true)
		case event.LabelsRemoved != nil:
			changes, adds = append(changes, event.LabelsRemoved), append(adds, false)
		default:
			continue
		}
		if c := changes[len(changes)-1]; m.held != nil {
			ids = append(ids, c.MessageID)
		}
	}
	var threads map[string]string
	if len(ids) > 0 {
		threads, _ = m.store.MessageThreadIDs(accountID, ids) // on error nothing counts as held
	}
	var edits []storage.SyncLabelEdit
	for i, c := range changes {
		if _, fresh := skip[c.MessageID]; fresh {
			continue
		}
		if t, ok := threads[c.MessageID]; ok && m.held(accountID, t) {
			continue
		}
		e := storage.SyncLabelEdit{MessageID: c.MessageID}
		if adds[i] {
			e.Add = c.LabelIDs
		} else {
			e.Remove = c.LabelIDs
		}
		edits = append(edits, e)
		stats.labelChanges++
	}
	return edits, stats
}

// fullSyncMeta is syncMeta for a message fetched with its body and attachments.
func (m *Manager) fullSyncMeta(accountID string, full gmail.Message) storage.SyncMeta {
	sm := m.syncMeta(accountID, full.MessageMeta)
	sm.Msg.Body = full.Body
	sm.Msg.CacheState = storage.CacheBodyCached
	sm.Atts = storeAttachments(full.Attachments)
	return sm
}

func storeAttachments(in []gmail.Attachment) []storage.Attachment {
	atts := make([]storage.Attachment, len(in))
	for i, a := range in {
		// Bytes of non-inline attachments are cached after sync by the
		// background attachment prefetch, so they never block sync.
		atts[i] = storage.Attachment{
			Name:         a.Name,
			MimeType:     a.MimeType,
			Size:         a.Size,
			AttachmentID: a.AttachmentID,
			Data:         a.InlineData,
			ContentID:    a.ContentID,
		}
	}
	return atts
}

// fetchBodiesIntoStore fetches every message in msgs (newest first) with
// maxParallel workers until done, bodyBudget runs out or ctx is cancelled. A
// spent budget is not an error: the backlog resumes on the next sync.
func (m *Manager) fetchBodiesIntoStore(ctx context.Context, accountID string, msgs []storage.Message) error {
	bctx, cancel := context.WithTimeout(ctx, bodyBudget)
	defer cancel()
	err := forEachParallel(bctx, len(msgs), maxParallel, func(i int) error {
		return m.fetchAndStoreBody(bctx, accountID, msgs[i])
	})
	if ctx.Err() == nil && bctx.Err() != nil {
		return nil
	}
	return err
}

// forEachParallel runs fn(0..n-1) on up to workers goroutines and returns the
// first error. Once ctx is done no further calls start.
func forEachParallel(ctx context.Context, n, workers int, fn func(i int) error) error {
	var (
		wg       stdsync.WaitGroup
		mu       stdsync.Mutex
		firstErr error
	)
	sem := make(chan struct{}, workers)
	for i := range n {
		if ctx.Err() != nil {
			break
		}
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-sem; wg.Done() }()
			if err := fn(i); err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if firstErr == nil {
		firstErr = ctx.Err()
	}
	return firstErr
}

func (m *Manager) fetchAndStoreBody(ctx context.Context, accountID string, msg storage.Message) error {
	full, err := m.client.GetMessage(ctx, msg.ID)
	if gmail.IsNotFound(err) { // deleted on the server since it was listed
		return m.store.DeleteMessage(accountID, msg.ID)
	}
	if err != nil {
		if ctx.Err() == nil {
			m.reporter.Warnf("failed to fetch body for %s: %v\n", msg.ID, err)
		}
		return nil
	}

	msg.Body = full.Body
	msg.ReplyTo, msg.References, msg.InReplyTo, msg.HeadersKnown = full.ReplyTo, full.References, full.InReplyTo, true
	msg.CacheState = storage.CacheBodyCached

	// Body and attachment rows commit together: a body marked cached must never
	// lack its attachments, since nothing would refetch it.
	return m.store.UpsertMessageBody(msg, storeAttachments(full.Attachments))
}

// allBacklog is the "no limit" value for backlog queries.
const allBacklog = math.MaxInt32

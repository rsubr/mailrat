package storage_test

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	"github.com/mailrat/mailrat/internal/storage"
)

// Several accounts syncing at once write through one Store; no write may fail
// with SQLITE_BUSY and none may be lost.
func TestConcurrentWritesFromMultipleAccounts(t *testing.T) {
	s, err := storage.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })

	const accounts, batches, perBatch = 6, 20, 25
	for a := range accounts {
		if err := s.UpsertAccount(storage.Account{ID: fmt.Sprintf("a%d", a), Email: fmt.Sprintf("a%d@x.com", a), TokenJSON: "{}"}); err != nil {
			t.Fatal(err)
		}
		if err := s.UpsertLabel(storage.Label{ID: "INBOX", AccountID: fmt.Sprintf("a%d", a), Name: "INBOX", LabelType: "system"}); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	errs := make(chan error, accounts*batches*2)
	for a := range accounts {
		acc := fmt.Sprintf("a%d", a)
		wg.Go(func() {
			for b := range batches {
				var metas []storage.SyncMeta
				for i := range perBatch {
					id := fmt.Sprintf("m-%d-%d", b, i)
					metas = append(metas, storage.SyncMeta{
						Msg:      storage.Message{ID: id, ThreadID: "t" + id, AccountID: acc, Subject: id, InternalDate: int64(b*1000 + i), CacheState: storage.CacheMetadataOnly},
						LabelIDs: []string{"INBOX"}, SetLabels: true,
					})
				}
				errs <- wrap("batch", s.ApplySyncBatch(acc, storage.SyncBatch{Metas: metas, HistoryID: fmt.Sprint(b + 1)}))
				first := metas[0].Msg
				first.Body, first.CacheState = "body", storage.CacheBodyCached
				errs <- wrap("body", s.UpsertMessageBody(first, []storage.Attachment{{Name: "f", MimeType: "text/plain", Size: 1}}))
			}
		})
	}
	// Readers run alongside the writers.
	wg.Go(func() {
		for range 100 {
			s.HasMessage("a0", "m-0-0")
		}
	})
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	for a := range accounts {
		acc := fmt.Sprintf("a%d", a)
		ids := make([]string, 0, batches*perBatch)
		for b := range batches {
			for i := range perBatch {
				ids = append(ids, fmt.Sprintf("m-%d-%d", b, i))
			}
		}
		got, err := s.ExistingMessageIDs(acc, ids)
		if err != nil || len(got) != len(ids) {
			t.Fatalf("%s: %d/%d stored, err %v", acc, len(got), len(ids), err)
		}
	}
}

func TestExistingMessageIDsAndThreadIDs(t *testing.T) {
	s := openTestStore(t)
	s.UpsertAccount(storage.Account{ID: "a1", Email: "a@x.com", TokenJSON: "{}"}) //nolint:errcheck
	for _, id := range []string{"m1", "m2"} {
		if err := s.UpsertMessage(storage.Message{ID: id, ThreadID: "t-" + id, AccountID: "a1"}); err != nil {
			t.Fatal(err)
		}
	}
	ids := []string{"m1", "m2", "nope"}
	have, err := s.ExistingMessageIDs("a1", ids)
	if err != nil || len(have) != 2 {
		t.Fatalf("%v %v", have, err)
	}
	th, err := s.MessageThreadIDs("a1", ids)
	if err != nil || th["m2"] != "t-m2" || len(th) != 2 {
		t.Fatalf("%v %v", th, err)
	}
	if other, _ := s.ExistingMessageIDs("a2", ids); len(other) != 0 {
		t.Fatalf("leaked across accounts: %v", other)
	}
}

func wrap(op string, err error) error {
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
}

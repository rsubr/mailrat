package storage

import (
	"path/filepath"
	"testing"
)

func TestContentIDMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`ALTER TABLE attachments DROP COLUMN content_id`, // the schema before Content-IDs
		`INSERT INTO accounts (id, email, token_json) VALUES ('a', 'a@x.com', '')`,
		`INSERT INTO messages (id, thread_id, account_id) VALUES ('m', 't', 'a')`,
		`INSERT INTO attachments (message_id, account_id, name, attachment_id) VALUES ('m', 'a', 'f', 'x')`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	s.Close()
	if s, err = Open(path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	atts, err := s.GetAttachmentsMeta("a", "m")
	if err != nil || len(atts) != 1 || atts[0].ContentID != "" {
		t.Fatal(atts, err)
	}
	// A nameless inline image is stored without marking the message as having files.
	if err := s.UpsertAttachments("a", "m", []Attachment{{AttachmentID: "p", ContentID: "c@x"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`UPDATE messages SET has_attachments = 0`); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if s, err = Open(path); err != nil {
		t.Fatal(err)
	}
	m, err := s.GetMessage("a", "m")
	if atts, _ := s.GetAttachmentsMeta("a", "m"); err != nil || m.HasAttachments || len(atts) != 1 || atts[0].ContentID != "c@x" {
		t.Fatal(m.HasAttachments, atts, err)
	}
}

// A fetched body must be remembered, else every open downloads it again.
func TestUpsertMessageMarksBodyCached(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "mailrat.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.UpsertAccount(Account{ID: "a", Email: "a@x.com"}); err != nil {
		t.Fatal(err)
	}
	m := Message{ID: "m", ThreadID: "t", AccountID: "a"}
	for _, state := range []CacheState{CacheMetadataOnly, CacheBodyCached, CacheMetadataOnly} {
		m.CacheState = state
		if err := s.UpsertMessage(m); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.GetMessage("a", "m")
	if err != nil {
		t.Fatal(err)
	}
	if got.CacheState != CacheBodyCached {
		t.Fatalf("cache state = %q", got.CacheState)
	}
}

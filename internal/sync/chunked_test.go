package sync

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	stdsync "sync"
	"sync/atomic"
	"testing"

	"github.com/mailrat/mailrat/internal/gmail"
	"github.com/mailrat/mailrat/internal/storage"
)

// fakeGmail serves a paged message list and per-message gets. Batch requests
// are refused so the client falls back to single gets.
type fakeGmail struct {
	failPage2 atomic.Bool
	gets      atomic.Int32
	mu        stdsync.Mutex
	fetched   map[string]int
}

func (f *fakeGmail) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.URL.Path == "/batch/gmail/v1":
		http.Error(w, `{"error":{"code":400,"message":"no batch"}}`, http.StatusBadRequest)
	case r.URL.Path == "/gmail/v1/users/me/messages":
		if r.URL.Query().Get("pageToken") == "p2" {
			if f.failPage2.Load() {
				http.Error(w, `{"error":{"code":400,"message":"boom"}}`, http.StatusBadRequest)
				return
			}
			fmt.Fprint(w, `{"messages":[{"id":"m4"},{"id":"m5"}]}`)
			return
		}
		fmt.Fprint(w, `{"messages":[{"id":"m1"},{"id":"m2"},{"id":"m3"}],"nextPageToken":"p2"}`)
	default:
		id := r.URL.Path[len("/gmail/v1/users/me/messages/"):]
		f.gets.Add(1)
		f.mu.Lock()
		f.fetched[id]++
		f.mu.Unlock()
		fmt.Fprintf(w, `{"id":%q,"threadId":"t-%s","labelIds":["INBOX"],"internalDate":"1000","payload":{"headers":[{"name":"Subject","value":"s-%s"}],"mimeType":"text/plain","body":{"data":"aGk="}}}`, id, id, id)
	}
}

func newFakeManager(t *testing.T) (*Manager, *fakeGmail, *storage.Store) {
	t.Helper()
	f := &fakeGmail{fetched: map[string]int{}}
	ts := httptest.NewServer(f)
	t.Cleanup(ts.Close)
	u, _ := url.Parse(ts.URL)
	c, err := gmail.NewClient(context.Background(), &http.Client{Transport: redirect{u}}, "a1")
	if err != nil {
		t.Fatal(err)
	}
	s := heldStore(t, nil)
	return NewManager(s, c), f, s
}

func TestFetchAndStoreCommitsPerPageAndResumes(t *testing.T) {
	m, f, s := newFakeManager(t)
	ctx := context.Background()

	f.failPage2.Store(true)
	if _, err := m.fetchAndStore(ctx, "a1", "in:inbox", 0, newSeen()); err == nil {
		t.Fatal("expected list error on page 2")
	}
	// Page 1 is committed even though the sync failed afterwards.
	for _, id := range []string{"m2", "m3"} {
		if !s.HasMessage("a1", id) {
			t.Fatalf("%s from first page not committed", id)
		}
	}
	if s.HasMessage("a1", "m4") {
		t.Fatal("m4 stored despite failed page")
	}

	f.failPage2.Store(false)
	before := f.gets.Load()
	n, err := m.fetchAndStore(ctx, "a1", "in:inbox", 0, newSeen())
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 || f.gets.Load()-before != 2 {
		t.Fatalf("resume stored %d, fetched %d; want only m4,m5", n, f.gets.Load()-before)
	}
	// m1 already existed in heldStore and is never refetched.
	if f.fetched["m1"] != 0 || f.fetched["m2"] != 1 {
		t.Fatalf("fetch counts: %v", f.fetched)
	}
}

func TestFetchNewFetchesFullOnce(t *testing.T) {
	m, f, _ := newFakeManager(t)
	got, err := m.fetchNew(context.Background(), "a1", []string{"m7", "m8"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || f.gets.Load() != 2 {
		t.Fatalf("got %d metas with %d requests", len(got), f.gets.Load())
	}
	if got[0].Msg.CacheState != storage.CacheBodyCached || got[0].Msg.Body != "hi" {
		t.Fatalf("not stored as full: %+v", got[0].Msg)
	}
}

func TestForEachParallelStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var ran atomic.Int32
	err := forEachParallel(ctx, 1000, 4, func(i int) error {
		if ran.Add(1) == 10 {
			cancel()
		}
		return nil
	})
	if err == nil || ran.Load() > 20 {
		t.Fatalf("err=%v ran=%d", err, ran.Load())
	}
}

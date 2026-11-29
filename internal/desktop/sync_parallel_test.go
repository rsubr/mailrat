package desktop

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mailrat/mailrat/internal/accounts"
	"github.com/mailrat/mailrat/internal/storage"
)

func syncTestApp(t *testing.T, n int) *App {
	t.Helper()
	a := appWithStore(t)
	a.ctx = t.Context()
	creds := filepath.Join(t.TempDir(), "c.json")
	if err := os.WriteFile(creds, []byte(`{"installed":{"client_id":"i","client_secret":"s"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := accounts.NewManager(a.store, creds)
	if err != nil {
		t.Fatal(err)
	}
	a.setAccountMgr(m)
	for i := range n {
		addAccount(t, a, fmt.Sprintf("acc%d", i))
	}
	return a
}

// All accounts must be in flight at once, a failing/panicking account must not
// stop the others, and overlapping Sync calls must not run an account twice.
func TestSyncRunsAccountsConcurrently(t *testing.T) {
	const n = 5
	a := syncTestApp(t, n)
	var events atomic.Int32
	a.SetEventHandler(func(name string, _ any) {
		if name == "sync:complete" {
			events.Add(1)
		}
	})
	var inflight, peak, done atomic.Int32
	var mu sync.Mutex
	runs := map[string]int{}
	allIn := make(chan struct{})
	var once sync.Once
	a.syncOne = func(acc storage.Account) {
		cur := inflight.Add(1)
		for {
			p := peak.Load()
			if cur <= p || peak.CompareAndSwap(p, cur) {
				break
			}
		}
		if cur == n {
			once.Do(func() { close(allIn) })
		}
		select {
		case <-allIn: // blocks until every account is running at the same time
		case <-time.After(5 * time.Second):
			t.Error("accounts did not run concurrently")
		}
		// concurrent store writes while accounts sync
		_ = a.store.UpsertLabel(storage.Label{ID: "L", AccountID: acc.ID, Name: "L"})
		mu.Lock()
		runs[acc.ID]++
		mu.Unlock()
		inflight.Add(-1)
		done.Add(1)
		if acc.ID == "acc0" {
			panic("boom")
		}
	}
	var wg sync.WaitGroup
	for range 2 { // overlapping calls
		wg.Go(func() {
			if err := a.Sync("unified"); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if got := peak.Load(); got != n {
		t.Fatalf("peak concurrency %d, want %d", got, n)
	}
	if done.Load() != 2*n {
		t.Fatalf("done %d, want %d (panic in one account cancelled others?)", done.Load(), 2*n)
	}
	for id, c := range runs {
		if c != 2 {
			t.Errorf("%s ran %d times, want 2 (one per serialised Sync)", id, c)
		}
	}
	if events.Load() != 2 {
		t.Errorf("sync:complete events %d, want 2", events.Load())
	}
	if len(a.GetAPIErrors()) != 2 {
		t.Errorf("api errors %d, want 2 recorded panics", len(a.GetAPIErrors()))
	}
}

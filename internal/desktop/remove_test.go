package desktop

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mailrat/mailrat/internal/imageproxy"
	"github.com/mailrat/mailrat/internal/storage"
)

func TestRemoveAccountDeletesItsData(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MAILRAT_DATA_DIR", dir)
	a := appWithStore(t)
	const own, shared, kept = "https://x.test/own.png", "https://x.test/shared.png", "https://x.test/kept.png"
	for id, body := range map[string]string{
		"a1": `<img src="` + own + `"><img src="` + shared + `">`,
		"a2": `<img src="//x.test/shared.png"><div style="background:url(` + kept + `)"></div>`,
	} {
		if err := a.store.UpsertAccount(storageAccount(id)); err != nil {
			t.Fatal(err)
		}
		if err := a.store.UpsertMessage(storage.Message{ID: "m" + id, ThreadID: "t", AccountID: id, Body: body}); err != nil {
			t.Fatal(err)
		}
		if err := a.store.AddPendingOp("mark_read", id, "m"+id); err != nil {
			t.Fatal(err)
		}
	}
	cache := filepath.Join(dir, "imagecache")
	if err := os.MkdirAll(cache, 0700); err != nil {
		t.Fatal(err)
	}
	paused := 0
	a.PauseImages = func() func() { paused++; return func() { paused-- } }
	var files []string
	for _, u := range []string{own, shared, kept} {
		for _, suffix := range []string{"", ".no", ".tmp", ".no.tmp"} {
			files = append(files, imageproxy.Key(u)+suffix)
			if err := os.WriteFile(filepath.Join(cache, files[len(files)-1]), nil, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := a.RemoveAccount("a1"); err != nil {
		t.Fatal(err)
	}
	for i, f := range files {
		_, err := os.Stat(filepath.Join(cache, f))
		if gone := os.IsNotExist(err); gone != (i < 4) {
			t.Errorf("file %d gone = %v", i, gone)
		}
	}
	ops, err := a.store.ListPendingOps()
	if err != nil || len(ops) != 1 || ops[0].AccountID != "a2" {
		t.Fatal(ops, err)
	}
	if err := a.store.UpdateToken("a1", "tok"); err != nil || a.HasAccount("a1") || paused != 0 {
		t.Fatal(err, paused)
	}
}

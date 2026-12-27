package web

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUploadsPurge(t *testing.T) {
	u, err := newUploads(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	gone, _ := u.add("a1", "a", "text/plain", []byte("a"))
	used, _ := u.add("", "b", "text/plain", []byte("b"))
	if _, err := u.read("a1", used.UploadID); err != nil {
		t.Fatal(err)
	}
	kept, _ := u.add("a2", "c", "text/plain", []byte("c"))
	if err := os.WriteFile(filepath.Join(u.dir, "orphan"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := u.purge("a1"); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(u.dir)
	if len(entries) != 1 || entries[0].Name() != kept.UploadID {
		t.Fatal(entries, gone, used)
	}
}

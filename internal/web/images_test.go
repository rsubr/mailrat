package web

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/mailrat/mailrat/internal/desktop"
	"github.com/mailrat/mailrat/internal/imageproxy"
	"github.com/mailrat/mailrat/internal/storage"
)

func TestImageLevel(t *testing.T) {
	for _, tc := range []struct {
		mode  string
		asked bool
		want  imageproxy.Level
	}{
		{desktop.ImagesOff, false, 0}, {desktop.ImagesOff, true, imageproxy.Secure},
		{desktop.ImagesSecure, false, imageproxy.Secure}, {desktop.ImagesSecure, true, imageproxy.Secure},
		{desktop.ImagesAlways, false, imageproxy.Original},
	} {
		if got := imageLevel(tc.mode, tc.asked); got != tc.want {
			t.Errorf("%s asked=%v: %d", tc.mode, tc.asked, got)
		}
	}
}

// The images here are on loopback, which the real fetcher refuses, so nothing
// leaves the machine; the refusals show which addresses were tried.
func TestImages(t *testing.T) {
	e := newEnv(t).login()
	st, err := storage.Open(e.dir + "/mailrat.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	for _, l := range []string{"SPAM", "TRASH"} {
		if err := st.UpsertLabel(storage.Label{ID: l, AccountID: "a1", Name: l, LabelType: "system"}); err != nil {
			t.Fatal(err)
		}
	}
	add := func(id, label string, date int64) string {
		u := "http://127.0.0.1/" + id
		m := storage.Message{ID: id, ThreadID: id, AccountID: "a1", InternalDate: date, CacheState: storage.CacheBodyCached,
			Body: `<div><img src="` + u + `" alt="L"></div>`}
		if err := st.ApplySyncBatch("a1", storage.SyncBatch{Metas: []storage.SyncMeta{{Msg: m, LabelIDs: []string{label}, SetLabels: true}}}); err != nil {
			t.Fatal(err)
		}
		return u
	}
	tried := func(u string) bool { // a refused fetch leaves a marker, so Blank/Held alone cannot tell
		return fileExists(e.dir + "/imagecache/" + imageproxy.Key(u) + ".no")
	}
	get := func(id, query string) (out messageBody) {
		e.ok("GET", "/api/message/body?accountId=a1&messageId="+id+query, "", &out)
		return out
	}
	setMode := func(mode string) {
		e.ok("PUT", "/api/settings", `{"SyncFrequency":"manual","ImageMode":"`+mode+`"}`, nil)
	}
	e.status(500, "PUT", "/api/settings", `{"ImageMode":"nope"}`)
	var gs desktop.GlobalSettingsItem
	e.ok("GET", "/api/settings", "", &gs)
	if gs.ImageMode != desktop.ImagesSecure {
		t.Fatalf("default mode %q", gs.ImageMode)
	}

	// Spam and Trash: nothing is fetched in any mode, by prefetch or on open.
	e.s.prefetch(t.Context()) // records the starting date
	now := time.Now().UnixMilli() + 1000
	spam, trash, inbox := add("spam", "SPAM", now), add("trash", "TRASH", now), add("in", "INBOX", now)
	old := add("old", "INBOX", 5)
	e.s.prefetch(t.Context())
	if tried(spam) || tried(trash) || tried(old) || !tried(inbox) {
		t.Errorf("prefetch: spam %v trash %v old %v inbox %v", tried(spam), tried(trash), tried(old), tried(inbox))
	}
	for _, mode := range []string{desktop.ImagesOff, desktop.ImagesSecure, desktop.ImagesAlways} {
		setMode(mode)
		for _, id := range []string{"spam", "trash"} {
			if out := get(id, "&load=1"); !out.Junk || out.Held != 1 || out.Action != "" || strings.Contains(out.HTML, "127.0.0.1") {
				t.Errorf("%s %s: %+v", mode, id, out)
			}
		}
	}
	if tried(spam) || tried(trash) {
		t.Error("spam or trash fetched")
	}
	// Moved out of Spam, it is fetched when opened.
	if err := st.SetMessageLabels("a1", "spam", []string{"INBOX"}); err != nil {
		t.Fatal(err)
	}

	setMode(desktop.ImagesOff)
	if out := get("old", ""); out.Action != "load" || out.Held != 1 || tried(old) || strings.Contains(out.HTML, "127.0.0.1") {
		t.Errorf("off: %+v", out)
	}
	if out := get("old", "&load=1"); out.Action != "" || !tried(old) {
		t.Errorf("off, asked: %+v", out)
	}
	setMode(desktop.ImagesSecure)
	if out := get("spam", ""); out.Action != "" || !tried(spam) || !strings.Contains(out.HTML, "data-noimg") {
		t.Errorf("secure: %+v", out)
	}
	setMode(desktop.ImagesAlways)
	if out := get("old", ""); out.Action != "" {
		t.Errorf("always: %+v", out)
	}

	// One image on click. Spam and Trash are refused, also for a message that is
	// in the inbox too, and for an image an inbox message shares.
	shared := "http://127.0.0.1/shared"
	for id, labels := range map[string][]string{"s-in": {"INBOX"}, "s-spam": {"SPAM"}, "s-trash": {"TRASH"},
		"both-spam": {"INBOX", "SPAM"}, "both-trash": {"INBOX", "TRASH"}} {
		m := storage.Message{ID: id, ThreadID: id, AccountID: "a1", InternalDate: 5, CacheState: storage.CacheBodyCached,
			Body: `<div><a href="https://x.test"><img src="` + shared + `" width="30" height="20" data-k="x"></a></div>`}
		if err := st.ApplySyncBatch("a1", storage.SyncBatch{Metas: []storage.SyncMeta{{Msg: m, LabelIDs: labels, SetLabels: true}}}); err != nil {
			t.Fatal(err)
		}
	}
	load := func(id, k string) (int, string) {
		res, b := e.req("POST", "/api/image/load", `{"accountId":"a1","messageId":"`+id+`","k":"`+k+`"}`)
		return res.StatusCode, b
	}
	key := imageproxy.Key(shared)
	for _, mode := range []string{desktop.ImagesOff, desktop.ImagesSecure, desktop.ImagesAlways} {
		setMode(mode)
		for _, id := range []string{"s-spam", "s-trash", "both-spam", "both-trash"} {
			if code, b := load(id, key); code != 403 {
				t.Errorf("%s %s: %d %s", mode, id, code, b)
			}
			if out := get(id, ""); !strings.Contains(out.HTML, `data-noimg="blocked"`) || strings.Contains(out.HTML, "data-k") {
				t.Errorf("%s %s: %+v", mode, id, out)
			}
		}
	}
	if tried(shared) {
		t.Fatal("fetched for spam or trash")
	}
	setMode(desktop.ImagesOff)
	if out := get("s-in", ""); !strings.Contains(out.HTML, `data-k="`+key+`" data-noimg="click"`) || !strings.Contains(out.HTML, `width="30" height="20"`) {
		t.Errorf("off: %+v", out)
	}
	if code, _ := load("s-in", imageproxy.Key(inbox)); code != 404 {
		t.Errorf("image of another message: %d", code)
	}
	if code, b := load("s-in", key); code != 200 || !strings.Contains(b, `"insecure"`) {
		t.Errorf("click: %d %s", code, b)
	}
	if out := get("s-in", ""); !strings.Contains(out.HTML, `data-noimg="insecure"`) {
		t.Errorf("after failure: %+v", out)
	}
	// Cached (as after a good fetch): served to the inbox message only.
	if err := os.WriteFile(e.dir+"/imagecache/"+key, []byte("\x89PNG\r\n\x1a\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if code, b := load("s-in", key); code != 200 || !strings.Contains(b, `"ok"`) {
		t.Errorf("cached: %d %s", code, b)
	}
	if code, _ := load("s-spam", key); code != 403 {
		t.Errorf("cached, spam: %d", code)
	}
	setMode(desktop.ImagesSecure)
	if out := get("s-spam", ""); strings.Contains(out.HTML, "/api/image") {
		t.Errorf("cached, spam body: %+v", out)
	}

	res, _ := e.req("GET", "/api/image?k="+imageproxy.Key(inbox), "")
	if res.StatusCode != 404 || res.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Error(res.Status)
	}
	res, _ = e.req("GET", "/", "")
	if csp := res.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "img-src 'self' data:;") {
		t.Error(csp)
	}
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

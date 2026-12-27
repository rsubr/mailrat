package web

import (
	"bufio"
	"encoding/json/v2"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mailrat/mailrat/internal/desktop"
	"github.com/mailrat/mailrat/internal/storage"
)

const testToken = "0123456789abcdef0123456789abcdef"

type env struct {
	t   *testing.T
	ts  *httptest.Server
	s   *Server
	app *desktop.App
	c   *http.Client
	dir string
}

func seed(t *testing.T, path string) {
	t.Helper()
	st, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(st.UpsertAccount(storage.Account{ID: "a1", Email: "me@x.com"}))
	must(st.UpsertLabel(storage.Label{ID: "INBOX", AccountID: "a1", Name: "INBOX", LabelType: "system"}))
	for _, id := range []string{"STARRED", "UNREAD", "TRASH"} {
		must(st.UpsertLabel(storage.Label{ID: id, AccountID: "a1", Name: id, LabelType: "system"}))
	}
	msgs := []storage.Message{
		{ID: "m1", ThreadID: "t1", Subject: "Hello", FromAddr: "Ann <ann@x.com>", ToAddr: "me@x.com, bo@x.com", MessageID: "<m1@x>",
			Body: `<div style="background:#fff;color:#000">hi<img src="cid:pic%401"></div>`},
		{ID: "m2", ThreadID: "t2", Subject: "Plain", FromAddr: "bo@x.com", ToAddr: "me@x.com", Body: "a <b@c.com> see https://x.com/?q=1&r=2."},
	}
	for i, m := range msgs {
		m.AccountID, m.CacheState, m.HeadersKnown, m.InternalDate = "a1", storage.CacheBodyCached, true, int64(1000+i)
		must(st.ApplySyncBatch("a1", storage.SyncBatch{Metas: []storage.SyncMeta{{Msg: m}}}))
		must(st.SetMessageLabels("a1", m.ID, []string{"INBOX"}))
	}
	must(st.UpsertAttachments("a1", "m1", []storage.Attachment{
		{Name: "evil.html", MimeType: "text/html", AttachmentID: "h", Data: []byte("<script>1</script>"), Size: 18},
		{Name: "v.svg", MimeType: "image/svg+xml", AttachmentID: "s", Data: []byte("<svg/>"), Size: 6},
		{MimeType: "image/png", AttachmentID: "p", ContentID: "pic@1", Data: []byte("PNG"), Size: 3},
	}))
}

func newEnv(t *testing.T) *env {
	t.Helper()
	failureDelay = 0
	dir := t.TempDir()
	t.Setenv("MAILRAT_DATA_DIR", dir)
	seed(t, filepath.Join(dir, "mailrat.db"))
	app := desktop.NewApp()
	ts := httptest.NewUnstartedServer(nil)
	s, err := New(app, Options{Addr: ts.Listener.Addr().String(), DataDir: dir, Token: testToken})
	if err != nil {
		t.Fatal(err)
	}
	app.Start(t.Context())
	if err := app.Ready(); err != nil {
		t.Fatal(err)
	}
	ts.Config.Handler = s
	ts.Start()
	jar, _ := cookiejar.New(nil)
	t.Cleanup(func() { s.Close(); ts.Close(); app.Shutdown() })
	return &env{t: t, ts: ts, s: s, app: app, c: &http.Client{Jar: jar, Timeout: 5 * time.Second}, dir: dir}
}

func (e *env) req(method, path, body string, header ...string) (*http.Response, string) {
	e.t.Helper()
	r, err := http.NewRequest(method, e.ts.URL+path, strings.NewReader(body))
	if err != nil {
		e.t.Fatal(err)
	}
	if method != "GET" {
		r.Header.Set("X-Mailrat", "1")
	}
	for i := 0; i < len(header); i += 2 {
		if header[i] == "Host" {
			r.Host = header[i+1]
		} else {
			r.Header.Set(header[i], header[i+1])
		}
	}
	res, err := e.c.Do(r)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res, string(b)
}

// ok performs a request that must succeed and decodes the answer into out.
func (e *env) ok(method, path, body string, out any) {
	e.t.Helper()
	res, b := e.req(method, path, body)
	if res.StatusCode/100 != 2 {
		e.t.Fatalf("%s %s: %d %s", method, path, res.StatusCode, b)
	}
	if out != nil {
		if err := json.Unmarshal([]byte(b), out); err != nil {
			e.t.Fatalf("%s: %v in %s", path, err, b)
		}
	}
}

func (e *env) status(want int, method, path, body string, header ...string) {
	e.t.Helper()
	if res, b := e.req(method, path, body, header...); res.StatusCode != want {
		e.t.Errorf("%s %s: %d, want %d (%s)", method, path, res.StatusCode, want, b)
	}
}

func (e *env) login() *env {
	e.t.Helper()
	e.ok("POST", "/api/session", `{"token":"`+testToken+`"}`, nil)
	return e
}

func (e *env) upload(name string, data []byte, path string) (*http.Response, string) {
	e.t.Helper()
	var b strings.Builder
	w := multipart.NewWriter(&b)
	f, _ := w.CreateFormFile("file", name)
	_, _ = f.Write(data)
	_ = w.Close()
	return e.req("POST", path, b.String(), "Content-Type", w.FormDataContentType())
}

func TestValidateAddr(t *testing.T) {
	for _, a := range []string{"0.0.0.0:9000", "[::]:9000", ":9000", "example.com:9000", "1.2.3.4"} {
		if ValidateAddr(a) == nil {
			t.Errorf("%q accepted", a)
		}
	}
	for _, a := range []string{"127.0.0.1:9000", "100.122.132.2:9000", "localhost:9000", "[::1]:9000"} {
		if err := ValidateAddr(a); err != nil {
			t.Error(err)
		}
	}
}

func TestAllowedHosts(t *testing.T) {
	h := allowedHosts("100.1.2.3:9000", []string{"Box.ts.net", "dev:5173"})
	for host, want := range map[string]bool{"100.1.2.3:9000": true, "box.ts.net:9000": true, "dev:5173": true,
		"box.ts.net": true, "other.ts.net": false, "localhost:9000": false, "evil.com:9000": false} {
		if h[host] != want {
			t.Errorf("%s = %v", host, h[host])
		}
	}
}

func TestBehindProxy(t *testing.T) {
	failureDelay = 0
	dir := t.TempDir()
	t.Setenv("MAILRAT_DATA_DIR", dir)
	s, err := New(desktop.NewApp(), Options{Addr: "0.0.0.0:9000", ListenAny: true, PublicURL: "https://mail.example.com/", DataDir: dir, Token: testToken})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, c := range []struct {
		host, origin string
		status       int
	}{
		{"mail.example.com", "https://mail.example.com", 200},
		{"mail.example.com", "https://evil.example.org", 403},
		{"evil.example.org", "https://evil.example.org", 403},
		{"127.0.0.1:9000", "http://127.0.0.1:9000", 200},
	} {
		r := httptest.NewRequest("POST", "/api/session", strings.NewReader(`{"token":"`+testToken+`"}`))
		r.Host = c.host
		r.Header.Set("Origin", c.origin)
		r.Header.Set("X-Mailrat", "1")
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != c.status {
			t.Errorf("%s from %s: %d", c.host, c.origin, w.Code)
		}
		if w.Code == 200 && !w.Result().Cookies()[0].Secure {
			t.Error("cookie is not Secure")
		}
	}
	for _, u := range []string{"mail.example.com", "ftp://mail.example.com", "https://mail.example.com/path"} {
		if _, err := ParsePublicURL(u); err == nil {
			t.Errorf("%q accepted", u)
		}
	}
}

func TestToken(t *testing.T) {
	dir := t.TempDir()
	a, err := LoadToken(dir, false)
	if err != nil || len(a) != 64 {
		t.Fatal(a, err)
	}
	if b, _ := LoadToken(dir, false); b != a {
		t.Fatal("token not kept")
	}
	if c, _ := LoadToken(dir, true); c == a {
		t.Fatal("token not reset")
	}
	if fi, _ := os.Stat(filepath.Join(dir, tokenFile)); fi.Mode().Perm() != 0600 {
		t.Fatal(fi.Mode())
	}
}

func TestSessionAndSecurity(t *testing.T) {
	e := newEnv(t)
	for _, p := range []string{"/api/session", "/api/accounts", "/api/events", "/api/attachment?accountId=a1&messageId=m1&attachmentId=p", "/api/nope"} {
		e.status(401, "GET", p, "")
	}
	e.status(401, "GET", "//api/accounts", "")
	e.status(401, "POST", "/api/session", `{"token":"wrong"}`)
	e.status(403, "POST", "/api/session", `{"token":"`+testToken+`"}`, "Origin", "http://evil.com")
	e.status(403, "POST", "/api/session", `{}`, "X-Mailrat", "")
	res, _ := e.req("POST", "/api/session", `{"token":"`+testToken+`"}`)
	c := res.Cookies()[0]
	if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.MaxAge != 30*24*3600 {
		t.Errorf("cookie = %+v", c)
	}
	if res, _ := e.req("GET", "/api/session", ""); res.StatusCode != 200 || len(res.Cookies()) != 1 || res.Cookies()[0].Secure {
		t.Errorf("session renewal over HTTP: %d %v", res.StatusCode, res.Cookies())
	}
	if res, _ := e.req("GET", "/api/session", "", "X-Forwarded-Proto", "https"); len(res.Cookies()) != 1 || !res.Cookies()[0].Secure {
		t.Errorf("cookie behind HTTPS not Secure: %v", res.Cookies())
	}
	newEnv(t).status(200, "GET", "/manifest.json", "") // installable without a session
	e.status(404, "GET", "/api/nope", "")
	e.status(403, "GET", "/api/session", "", "Host", "evil.com")
	e.status(403, "GET", "/", "", "Host", "evil.com")
	e.status(403, "POST", "/api/errors", "", "Sec-Fetch-Site", "cross-site")

	res, page := e.req("GET", "/some/page", "")
	if res.StatusCode != 200 || !strings.Contains(res.Header.Get("Content-Security-Policy"), "script-src 'self'") ||
		res.Header.Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(page, "<") {
		t.Errorf("static: %d %v", res.StatusCode, res.Header)
	}
	if res, _ := e.req("GET", "/api/accounts", ""); res.Header.Get("Cache-Control") != "no-store" || res.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("api headers: %v", res.Header)
	}

	// A forged or expired cookie is refused.
	u, _ := url.Parse(e.ts.URL)
	for _, v := range []string{c.Value + "0", "a.1." + e.s.sign("a.1"), "a.9999999999.00"} {
		e.c.Jar.SetCookies(u, []*http.Cookie{{Name: cookieName, Value: v, Path: "/"}})
		e.status(401, "GET", "/api/session", "")
	}
	e.login()
	e.ok("DELETE", "/api/session", "", nil)
	e.status(401, "GET", "/api/session", "")
}

func TestEvents(t *testing.T) {
	e := newEnv(t).login()
	res, err := e.c.Get(e.ts.URL + "/api/events")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if ct := res.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatal(ct)
	}
	r := bufio.NewReader(res.Body)
	if l, _ := r.ReadString('\n'); l != ": connected\n" {
		t.Fatal(l)
	}
	_, _ = r.ReadString('\n')
	e.ok("POST", "/api/messages/unread", `{"accountId":"a1","messageId":"m1"}`, nil)
	a, _ := r.ReadString('\n')
	b, _ := r.ReadString('\n')
	if a != "event: inbox:updated\n" || b != "data: null\n" {
		t.Fatalf("%q %q", a, b)
	}
}

func TestSlowEventClientDropped(t *testing.T) {
	h := newHub()
	ch := h.subscribe()
	for range clientBuffer + 2 {
		h.publish("x", nil)
	}
	n := 0
	for range ch { // ends only if the hub closed it
		n++
	}
	if n != clientBuffer || len(h.clients) != 0 {
		t.Fatal(n, len(h.clients))
	}
}

func TestAccountsAndSettings(t *testing.T) {
	e := newEnv(t).login()
	var accs []desktop.AccountItem
	e.ok("PATCH", "/api/accounts", `{"accountId":"a1","name":"Work"}`, nil)
	e.ok("GET", "/api/accounts", "", &accs)
	if len(accs) != 1 || accs[0].DisplayName != "Work" {
		t.Fatal(accs)
	}
	e.ok("PUT", "/api/settings", `{"SyncFrequency":"1h","DefaultAccountID":"a1"}`, nil)
	var gs desktop.GlobalSettingsItem
	e.ok("GET", "/api/settings", "", &gs)
	if gs.SyncFrequency != "1h" || gs.DefaultAccountID != "a1" {
		t.Fatal(gs)
	}
	e.ok("PUT", "/api/accounts/settings", `{"AccountID":"a1","SyncPeriod":"90d"}`, nil)
	var as desktop.AccountSettingsItem
	e.ok("GET", "/api/accounts/settings?accountId=a1", "", &as)
	if as.SyncPeriod != "90d" {
		t.Fatal(as)
	}
	e.ok("PUT", "/api/sync-configs", `{"accountId":"a1","item":{"LabelID":"INBOX","Mode":"count","Value":5}}`, nil)
	var cfg []desktop.SyncConfigItem
	e.ok("GET", "/api/sync-configs?accountId=a1", "", &cfg)
	if len(cfg) == 0 || cfg[0].LabelID != "INBOX" || cfg[0].Value != 5 {
		t.Fatal(cfg)
	}
	e.status(400, "PUT", "/api/sync-configs", `{"accountId":"a1","item":{"LabelID":"INBOX","Mode":"bogus"}}`)
	for _, p := range []string{"/api/accounts/aliases?accountId=a1", "/api/errors"} {
		if _, b := e.req("GET", p, ""); b != "[]" {
			t.Errorf("%s = %s", p, b)
		}
	}
	e.ok("DELETE", "/api/accounts?accountId=a1", "", nil)
	if _, b := e.req("GET", "/api/accounts", ""); b != "[]" {
		t.Error(b)
	}
}

func TestCredentialsAndLogin(t *testing.T) {
	e := newEnv(t).login()
	var has map[string]bool
	e.ok("GET", "/api/credentials", "", &has)
	if has["hasCredentials"] {
		t.Fatal("unexpected credentials")
	}
	e.status(400, "POST", "/api/login", "")
	e.status(400, "POST", "/api/login/code", `{"redirectUrl":"http://127.0.0.1:1/callback?code=a&state=b"}`)

	if res, _ := e.upload("c.json", []byte(`{"web":{}}`), "/api/credentials"); res.StatusCode != 400 {
		t.Error("web client accepted", res.StatusCode)
	}
	if res, _ := e.upload("c.json", make([]byte, credentialsLimit+1), "/api/credentials"); res.StatusCode != 413 {
		t.Error("oversized accepted", res.StatusCode)
	}
	good := `{"installed":{"client_id":"i","client_secret":"s","auth_uri":"https://a.test/auth","token_uri":"https://a.test/token","redirect_uris":["http://localhost"]}}`
	if res, b := e.upload("c.json", []byte(good), "/api/credentials"); res.StatusCode != 200 {
		t.Fatal(res.StatusCode, b)
	}
	var login map[string]string
	e.ok("POST", "/api/login", "", &login)
	u, err := url.Parse(login["authUrl"])
	if err != nil || u.Query().Get("prompt") != "consent select_account" || u.Query().Get("state") == "" {
		t.Fatal(login)
	}
	e.status(400, "POST", "/api/login/code", `{"redirectUrl":"http://127.0.0.1:1/callback?code=a&state=wrong"}`)
	e.status(400, "POST", "/api/login/code", `{"redirectUrl":"127.0.0.1:1/callback?code=a&state=wrong"}`)
	e.status(400, "POST", "/api/login/code", `{"redirectUrl":"4/barecode"}`)
	e.ok("DELETE", "/api/login", "", nil)
}

func TestMail(t *testing.T) {
	e := newEnv(t).login()
	var threads []desktop.ThreadItem
	e.ok("GET", "/api/threads?accountId=unified", "", &threads)
	if len(threads) != 2 || threads[0].ID != "t2" {
		t.Fatal(threads)
	}
	e.ok("GET", "/api/threads?accountId=a1&q=Hello", "", &threads)
	if len(threads) != 1 || threads[0].ID != "t1" {
		t.Fatal(threads)
	}
	e.ok("GET", "/api/threads?accountId=a1&filter=starred", "", &threads)
	if len(threads) != 0 {
		t.Fatal(threads)
	}
	e.status(400, "GET", "/api/threads?filter=x", "")

	var msgs []desktop.MessageItem
	e.ok("GET", "/api/thread?accountId=a1&threadId=t1", "", &msgs)
	if len(msgs) != 1 || len(msgs[0].Attachments) != 2 { // the nameless inline image is not listed
		t.Fatalf("%+v", msgs)
	}
	e.status(404, "GET", "/api/message?accountId=a1&messageId=none", "")

	var body messageBody
	e.ok("GET", "/api/message/body?accountId=a1&messageId=m1&theme=light", "", &body)
	if !strings.Contains(body.HTML, `src="/api/attachment?accountId=a1&amp;attachmentId=p&amp;disposition=inline&amp;messageId=m1"`) {
		t.Fatal(body)
	}
	light := body.HTML
	e.ok("GET", "/api/message/body?accountId=a1&messageId=m1&theme=dark", "", &body)
	if body.HTML == light {
		t.Error("dark body not adapted")
	}
	e.ok("GET", "/api/message/body?accountId=a1&messageId=m2", "", &body)
	if !strings.Contains(body.HTML, `a &lt;b@c.com&gt; see <a href="https://x.com/?q=1&amp;r=2">https://x.com/?q=1&amp;r=2</a>.`) {
		t.Error(body)
	}

	e.ok("POST", "/api/threads/label", `{"accountId":"a1","threadId":"t1","labelId":"STARRED","on":true}`, nil)
	e.ok("GET", "/api/threads?accountId=a1&labelId=STARRED", "", &threads)
	if len(threads) != 1 || !threads[0].IsStarred {
		t.Fatal(threads)
	}
	e.ok("POST", "/api/threads/trash", `{"accountId":"a1","threadId":"t2"}`, nil)
	e.ok("POST", "/api/threads/untrash", `{"accountId":"a1","threadId":"t2"}`, nil)
	e.status(202, "POST", "/api/sync", `{"accountId":"unified"}`)
}

func TestAttachmentDisposition(t *testing.T) {
	e := newEnv(t).login()
	for id, want := range map[string][2]string{
		"h": {"application/octet-stream", "attachment; filename=evil.html"},
		"s": {"application/octet-stream", "attachment; filename=v.svg"},
		"p": {"image/png", "inline; filename=image"},
	} {
		res, _ := e.req("GET", "/api/attachment?accountId=a1&messageId=m1&disposition=inline&attachmentId="+id, "")
		got := [2]string{res.Header.Get("Content-Type"), res.Header.Get("Content-Disposition")}
		if res.StatusCode != 200 || got != want {
			t.Errorf("%s: %d %v", id, res.StatusCode, got)
		}
	}
	res, _ := e.req("GET", "/api/attachment?accountId=a1&messageId=m1&attachmentId=p", "")
	if !strings.HasPrefix(res.Header.Get("Content-Disposition"), "attachment") {
		t.Error("download is not the default")
	}
	e.status(404, "GET", "/api/attachment?accountId=a1&messageId=m1&attachmentId=zz", "")
}

func TestPrefill(t *testing.T) {
	e := newEnv(t).login()
	var m composeMsg
	e.ok("GET", "/api/compose/prefill?accountId=a1&messageId=m1&mode=reply-all", "", &m)
	if m.To != "Ann <ann@x.com>" || m.Cc != "bo@x.com" || m.Subject != "Re: Hello" || m.InReplyTo != "<m1@x>" ||
		!strings.HasPrefix(m.Body, desktop.QuoteOpen) || !strings.Contains(m.Body, "data:image/png;base64,UE5H") {
		t.Fatalf("%+v", m)
	}
	e.ok("GET", "/api/compose/prefill?accountId=a1&messageId=m1&mode=forward", "", &m)
	if m.To != "" || m.Subject != "Fwd: Hello" || len(m.Attachments) != 2 || m.Attachments[0].UploadID == "" {
		t.Fatalf("%+v", m)
	}
	e.status(400, "GET", "/api/compose/prefill?accountId=a1&messageId=m1&mode=x", "")
}

func TestUploadsDraftsSend(t *testing.T) {
	e := newEnv(t).login()
	res, b := e.upload("../../note.txt", []byte("hello"), "/api/uploads")
	var up attachment
	if err := json.Unmarshal([]byte(b), &up); err != nil || res.StatusCode != 200 || up.Filename != "note.txt" || up.Size != 5 {
		t.Fatal(res.StatusCode, b)
	}
	if res, _ := e.upload("big", make([]byte, desktop.MaxAttachmentBytes), "/api/uploads"); res.StatusCode != 413 {
		t.Error("oversized upload", res.StatusCode)
	}

	secret := filepath.Join(e.dir, "secret")
	if err := os.WriteFile(secret, []byte("TOPSECRET"), 0600); err != nil {
		t.Fatal(err)
	}
	msg := `{"AccountID":"a1","To":"b@x.com","Subject":"s","Body":"hi","Attachments":[{"UploadID":"` + up.UploadID + `","Path":"` + secret + `"}],"Path":"x"}`
	var saved map[string]string
	e.ok("POST", "/api/drafts", `{"localId":"","msg":`+msg+`}`, &saved)
	e.ok("POST", "/api/drafts", `{"localId":"`+saved["localId"]+`","msg":`+msg+`}`, &saved)
	st, err := storage.Open(filepath.Join(e.dir, "mailrat.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	d, err := st.GetDraft("a1", saved["localId"])
	if err != nil || !strings.Contains(d.Content, "note.txt") || !strings.Contains(d.Content, "aGVsbG8=") || strings.Contains(d.Content, "VE9QU0VDUkVU") {
		t.Fatal(err, d.Content)
	}

	// A path alone, a traversal ID and a forgotten upload are all refused.
	for _, a := range []string{`{"Path":"` + secret + `"}`, `{"UploadID":"../secret"}`, `{"UploadID":"gone"}`} {
		e.status(409, "POST", "/api/send", `{"AccountID":"a1","To":"b@x.com","Attachments":[`+a+`]}`)
	}
	e.status(400, "POST", "/api/send", `{"AccountID":"a1"}`)
	e.status(400, "POST", "/api/send", `{"AccountID":"a1","To":"b@x.com"}`) // no credentials
	e.status(400, "POST", "/api/drafts/open", `{"accountId":"a1","messageId":"m1"}`)
	e.status(400, "POST", "/api/contacts", `{"AccountID":"a1","Email":"c@x.com"}`)
	e.ok("DELETE", "/api/drafts?accountId=a1&localId="+saved["localId"], "", nil)
	e.ok("DELETE", "/api/uploads?id="+up.UploadID, "", nil)
	e.status(409, "POST", "/api/drafts", `{"msg":`+msg+`}`)
	e.status(413, "POST", "/api/labels", `{"name":"`+strings.Repeat("x", jsonLimit)+`"}`)
}

func TestContacts(t *testing.T) {
	e := newEnv(t).login()
	var list []desktop.ContactItem
	e.ok("GET", "/api/contacts/frequent?accountId=a1", "", &list)
	if len(list) == 0 {
		t.Fatal("no addresses")
	}
	e.ok("GET", "/api/contacts/search?accountId=a1&q=ann", "", &list)
	if len(list) != 1 || list[0].Email != "ann@x.com" {
		t.Fatal(list)
	}
	if _, b := e.req("GET", "/api/contacts?accountId=a1", ""); b != "[]" {
		t.Fatal(b)
	}
}

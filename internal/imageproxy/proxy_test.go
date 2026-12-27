package imageproxy

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"image"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func pngOf(w, h int) []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewGray(image.Rect(0, 0, w, h)))
	return b.Bytes()
}

// web serves every host name from h, over TLS on 443 and plain on 80, and
// records the requests.
type web struct {
	mu   sync.Mutex
	seen []string
	hdr  []http.Header
}

func newWeb(t *testing.T, h http.HandlerFunc) (*Proxy, *web) {
	t.Helper()
	w := &web{}
	rec := http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		scheme := "http"
		if r.TLS != nil {
			scheme = "https"
		}
		w.mu.Lock()
		w.seen = append(w.seen, scheme+"://"+r.Host+r.URL.RequestURI())
		w.hdr = append(w.hdr, r.Header.Clone())
		w.mu.Unlock()
		h(rw, r)
	})
	secure, plain := httptest.NewTLSServer(rec), httptest.NewServer(rec)
	p, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p.fetcher = newFetcher(func(ctx context.Context, network, addr string) (net.Conn, error) {
		to := secure.Listener.Addr().String()
		if strings.HasSuffix(addr, ":80") {
			to = plain.Listener.Addr().String()
		}
		return (&net.Dialer{}).DialContext(ctx, network, to)
	}, &tls.Config{InsecureSkipVerify: true})
	t.Cleanup(func() { p.Close(); secure.Close(); plain.Close() })
	return p, w
}

func TestPublicAddr(t *testing.T) {
	for _, s := range []string{"127.0.0.1", "::1", "10.0.0.1", "172.16.0.1", "192.168.1.1", "169.254.169.254", "100.64.0.1",
		"100.122.132.2", "0.0.0.0", "224.0.0.1", "255.255.255.255", "fd00::1", "fe80::1", "::ffff:127.0.0.1", "::ffff:10.0.0.1", "64:ff9b::a00:1", "2002:a00:1::1"} {
		if publicAddr(netip.MustParseAddr(s)) {
			t.Errorf("%s allowed", s)
		}
	}
	for _, s := range []string{"93.184.215.14", "2606:4700::1111"} {
		if !publicAddr(netip.MustParseAddr(s)) {
			t.Errorf("%s refused", s)
		}
	}
	if guardDial("tcp", "93.184.215.14:8080", nil) == nil || guardDial("tcp", "93.184.215.14:443", nil) != nil {
		t.Error("port check")
	}
}

// The real dialer refuses local servers, whether named directly, through a
// host name or by a redirect (every connection passes the same check).
func TestSSRF(t *testing.T) {
	var hits int
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { hits++; _, _ = w.Write(pngOf(10, 10)) }))
	defer s.Close()
	f := newFetcher(nil, nil)
	for _, u := range []string{s.URL + "/a", "http://localhost/a", "http://[::1]/a", "http://2130706433/a", "file:///etc/passwd", "gopher://x/"} {
		if _, err := f.fetch(t.Context(), Original, u, nil); err == nil {
			t.Errorf("%s fetched", u)
		}
	}
	if hits != 0 {
		t.Error("local server reached")
	}
}

func TestRedirects(t *testing.T) {
	p, w := newWeb(t, func(rw http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/loop":
			http.Redirect(rw, r, "/loop", http.StatusFound)
		case "/hop":
			http.SetCookie(rw, &http.Cookie{Name: "a", Value: "b"})
			http.Redirect(rw, r, "http://u:pw@other.example/img", http.StatusFound)
		default:
			_, _ = rw.Write(pngOf(10, 10))
		}
	})
	if _, err := p.fetcher.fetch(t.Context(), Secure, "https://a.example/loop", nil); err == nil || len(w.seen) != maxRedirects+1 {
		t.Fatalf("loop: %v after %d requests", err, len(w.seen))
	}
	w.seen, w.hdr = nil, nil
	if _, err := p.fetcher.fetch(t.Context(), Secure, "https://a.example/hop", nil); err != nil {
		t.Fatal(err)
	}
	if w.seen[1] != "https://other.example/img" {
		t.Errorf("redirect not upgraded: %v", w.seen)
	}
	for _, h := range w.hdr {
		if h.Get("User-Agent") != UserAgent {
			t.Errorf("user agent %q", h.Get("User-Agent"))
		}
		h.Del("User-Agent")
		h.Del("Accept-Encoding")
		if len(h) != 0 {
			t.Errorf("extra headers %v", h)
		}
	}
}

func TestDiscovery(t *testing.T) {
	const me = "me@x.com"
	sum := sha256.Sum256([]byte(me))
	trackers := "utm_source=n&mc_eid=1&to=me%40x.com&d=" + base64.StdEncoding.EncodeToString([]byte(me)) + "&h=" + hex.EncodeToString(sum[:])
	p, w := newWeb(t, func(rw http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch {
		case r.URL.Path == "/plain", r.URL.Path == "/signed" && q.Get("s") == "2" && q.Get("id") == "1":
			_, _ = rw.Write(pngOf(10, 10))
		case r.URL.Path == "/pixel" && q.Get("id") != "":
			_, _ = rw.Write(pngOf(10, 10))
		case r.URL.Path == "/pixel":
			_, _ = rw.Write(pngOf(1, 1))
		case r.URL.Path == "/strict" && q.Get("utm_source") != "":
			_, _ = rw.Write(pngOf(10, 10))
		case r.URL.Path == "/svg":
			_, _ = rw.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`))
		default:
			http.NotFound(rw, r)
		}
	})
	get := func(level Level, u string) ([]string, error) {
		w.seen = nil
		_, err := p.fetcher.fetch(t.Context(), level, u, []string{me})
		return w.seen, err
	}
	for _, tc := range []struct {
		level Level
		url   string
		ok    bool
		want  []string
	}{
		{Secure, "http://i.example/plain?utm_source=n&x=1", true, []string{"https://i.example/plain"}},
		{Secure, "https://i.example/signed?" + trackers + "&id=1&s=2", true,
			[]string{"https://i.example/signed", "https://i.example/signed?id=1", "https://i.example/signed?id=1&s=2"}},
		{Secure, "//i.example/pixel?id=7", true, []string{"https://i.example/pixel", "https://i.example/pixel?id=7"}},
		{Secure, "https://i.example/strict?utm_source=n", false, []string{"https://i.example/strict"}},
		{Original, "https://i.example/strict?utm_source=n", true, []string{"https://i.example/strict", "https://i.example/strict?utm_source=n"}},
		{Secure, "https://i.example/svg", false, []string{"https://i.example/svg"}},
		{Original, "http://i.example/gone", false, []string{"https://i.example/gone", "http://i.example/gone"}},
	} {
		seen, err := get(tc.level, tc.url)
		if (err == nil) != tc.ok || !slices.Equal(seen, tc.want) {
			t.Errorf("%d %s: err %v, requests %v", tc.level, tc.url, err, seen)
		}
	}
	if _, err := get(Secure, "https://i.example/pixel"); !errors.Is(err, errBlank) {
		t.Errorf("pixel: %v", err)
	}
	if seen, _ := get(Secure, "https://i.example/gone?a&b&c&d&e&f&g&h&i&j"); len(seen) != maxAddedParams+2 {
		t.Errorf("attempts not bounded: %d", len(seen))
	}
}

func TestCache(t *testing.T) {
	p, w := newWeb(t, func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			time.Sleep(200 * time.Millisecond)
		}
		if r.URL.Path == "/no" {
			http.NotFound(rw, r)
			return
		}
		_, _ = rw.Write(pngOf(10, 10))
	})
	ok, no, slow := "https://i.example/a", "https://i.example/no", "https://i.example/slow"
	p.Load(p.Epoch(), []string{ok, ok, no}, Secure, nil, time.Second)
	p.Load(p.Epoch(), []string{ok, no}, Secure, nil, time.Second) // cached, and remembered as failed
	p.Prefetch(t.Context(), p.Epoch(), []string{ok, no}, Secure, nil)
	if len(w.seen) != 2 || p.Status(ok) != Cached || p.Status(no) != Held {
		t.Fatalf("requests %v", w.seen)
	}
	if data, ctype, found := p.Read(Key(ok)); !found || ctype != "image/png" || len(data) == 0 {
		t.Error("read")
	}
	for _, k := range []string{"", "../x", Key(no), Key(no) + ".no"} {
		if _, _, found := p.Read(k); found {
			t.Errorf("read %q", k)
		}
	}
	start := time.Now()
	p.Load(p.Epoch(), []string{slow}, Secure, nil, 20*time.Millisecond)
	if time.Since(start) > 150*time.Millisecond || p.Status(slow) != Held {
		t.Error("a slow image was waited for")
	}
	p.Load(p.Epoch(), []string{slow}, Secure, nil, time.Second) // joins the fetch under way
	if p.Status(slow) != Cached || len(w.seen) != 3 {
		t.Errorf("requests %v", w.seen)
	}
	// Over the cap the least recently used go first.
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(p.dir+"/"+Key(ok), old, old); err != nil {
		t.Fatal(err)
	}
	p.max = int64(len(pngOf(10, 10)))*2 - 1
	p.evict()
	if p.Status(ok) != Held || p.Status(slow) != Cached {
		t.Error("eviction")
	}
}

func TestRewrite(t *testing.T) {
	d, err := Parse(`<style>@import "https://t/i.css";@font-face{font-family:a;src:url(https://t/f.woff)}.a{background:u\72l(//t/bg)}.b{list-style:url('https://t/fail')}</style>
<body background="https://t/body"><img src="https://t/a" srcset="https://t/s 2x" alt="A"><img src="https://t/px" width="1"><div style="display:none"><img src="https://t/hidden"></div>
<img src="https://t/fail" width="40" height="30" alt="Logo"><img srcset="//t/set 2x"><picture><source srcset="https://t/src"></picture><img src="/api/accounts"><img src="/api/attachment?x=1">`)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"https://t/bg", "https://t/fail", "https://t/body", "https://t/a", "https://t/set"}
	if !slices.Equal(d.URLs, want) {
		t.Fatalf("urls %v", d.URLs)
	}
	out, held, err := d.Render(func(u string) Status {
		if u == "https://t/fail" {
			return Held
		}
		return Cached
	})
	if err != nil || held != 1 {
		t.Fatal(held, err)
	}
	if strings.Contains(out, "https://t/") || strings.Contains(out, "//t/") || strings.Contains(out, "@import") || strings.Contains(out, "font-face") || strings.Contains(out, "/api/accounts") {
		t.Error(out)
	}
	for _, s := range []string{Path + Key("https://t/a"), Path + Key("https://t/bg"), Path + Key("https://t/body"), `<img width="40" height="30" alt="Logo" data-k="` + Key("https://t/fail") + `" data-noimg="click"/>`, "/api/attachment?x=1"} {
		if !strings.Contains(out, s) {
			t.Errorf("missing %q in %s", s, out)
		}
	}
}

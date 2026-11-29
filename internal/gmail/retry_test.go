package gmail

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/api/googleapi"
)

// newTestClient returns a Client whose requests, to any host, go to srv.
func newTestClient(t *testing.T, srv *httptest.Server) *Client {
	t.Helper()
	u, _ := url.Parse(srv.URL)
	hc := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		r.URL.Scheme, r.URL.Host = u.Scheme, u.Host
		return http.DefaultTransport.RoundTrip(r)
	})}
	c, err := NewClient(context.Background(), hc, "a1")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestRetryable(t *testing.T) {
	forbidden := func(reason string) *googleapi.Error {
		return &googleapi.Error{Code: 403, Errors: []googleapi.ErrorItem{{Reason: reason}}}
	}
	cases := []struct {
		err  error
		want bool
	}{
		{&googleapi.Error{Code: 429}, true},
		{&googleapi.Error{Code: 503}, true},
		{forbidden("userRateLimitExceeded"), true},
		{forbidden("rateLimitExceeded"), true},
		{forbidden("insufficientPermissions"), false},
		{&googleapi.Error{Code: 404}, false},
		{errors.New("status 429 in text"), false},
	}
	for _, tc := range cases {
		if got, _ := retryable(tc.err); got != tc.want {
			t.Errorf("retryable(%v) = %v, want %v", tc.err, got, tc.want)
		}
	}
}

func TestParseRetryAfter(t *testing.T) {
	if d := parseRetryAfter("7"); d != 7*time.Second {
		t.Errorf("seconds: %v", d)
	}
	date := time.Now().Add(10 * time.Second).UTC().Format(http.TimeFormat)
	if d := parseRetryAfter(date); d < 8*time.Second || d > 10*time.Second {
		t.Errorf("date: %v", d)
	}
	if d := parseRetryAfter("junk"); d != 0 {
		t.Errorf("junk: %v", d)
	}
}

func TestWithRetryHonorsRetryAfter(t *testing.T) {
	baseBackoff = time.Millisecond
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "1")
			http.Error(w, `{"error":{"code":429,"message":"slow down"}}`, 429)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"historyId":"42"}`)
	}))
	defer srv.Close()
	start := time.Now()
	id, err := newTestClient(t, srv).GetProfile(context.Background())
	if err != nil || id != 42 {
		t.Fatalf("id=%d err=%v", id, err)
	}
	if calls.Load() != 2 || time.Since(start) < time.Second {
		t.Fatalf("calls=%d elapsed=%v: Retry-After not honored", calls.Load(), time.Since(start))
	}
}

func TestWithRetryNoRetryOnPermanent(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Error(w, `{"error":{"code":404,"message":"gone"}}`, 404)
	}))
	defer srv.Close()
	_, err := newTestClient(t, srv).GetProfile(context.Background())
	if !IsNotFound(err) || calls.Load() != 1 {
		t.Fatalf("err=%v calls=%d", err, calls.Load())
	}
}

func TestSharedPauseGate(t *testing.T) {
	var g pauseGate
	g.extend(time.Now().Add(80 * time.Millisecond))
	start := time.Now()
	if err := g.wait(context.Background()); err != nil || time.Since(start) < 70*time.Millisecond {
		t.Fatalf("gate did not block: %v %v", err, time.Since(start))
	}
}

func TestLimiterPaces(t *testing.T) {
	l := limiter{rate: 100, burst: 1}
	start := time.Now()
	for range 6 {
		if err := l.wait(context.Background(), 1); err != nil {
			t.Fatal(err)
		}
	}
	if time.Since(start) < 40*time.Millisecond {
		t.Fatalf("limiter too fast: %v", time.Since(start))
	}
}

func metaJSON(id string) string {
	return fmt.Sprintf(`{"id":%q,"threadId":"t","labelIds":["INBOX"],"payload":{"headers":[{"name":"Subject","value":"s-%s"}]}}`, id, id)
}

func batchPart(i int, status, body string) string {
	return fmt.Sprintf("--B\r\nContent-Type: application/http\r\nContent-ID: <response-item-%d>\r\n\r\nHTTP/1.1 %s\r\nContent-Type: application/json; charset=UTF-8\r\n\r\n%s\r\n", i, status, body)
}

func TestGetMessageMetasBatch(t *testing.T) {
	baseBackoff = time.Millisecond
	var batches atomic.Int32
	var secondRound []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/batch/gmail/v1" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		_, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		mr := multipart.NewReader(r.Body, params["boundary"])
		var paths []string
		for {
			p, err := mr.NextPart()
			if err != nil {
				break
			}
			b, _ := io.ReadAll(p)
			line, _, _ := strings.Cut(string(b), "\r\n")
			if !strings.Contains(line, "format=metadata") || !strings.Contains(line, "fields=") {
				t.Errorf("request line missing params: %s", line)
			}
			paths = append(paths, strings.Fields(line)[1])
		}
		w.Header().Set("Content-Type", "multipart/mixed; boundary=B")
		var out strings.Builder
		if batches.Add(1) == 1 {
			// a ok, b deleted, c rate limited, d server error
			out.WriteString(batchPart(0, "200 OK", metaJSON("a")))
			out.WriteString(batchPart(1, "404 Not Found", `{"error":{"code":404,"message":"nf"}}`))
			out.WriteString(batchPart(2, "429 Too Many Requests", `{"error":{"code":429,"message":"rl"}}`))
			out.WriteString(batchPart(3, "500 Internal Server Error", `{"error":{"code":500,"message":"x"}}`))
		} else {
			secondRound = paths
			for i, p := range paths {
				out.WriteString(batchPart(i, "200 OK", metaJSON(p[strings.LastIndex(p, "/")+1:strings.Index(p, "?")])))
			}
		}
		out.WriteString("--B--\r\n")
		io.WriteString(w, out.String())
	}))
	defer srv.Close()

	metas, err := newTestClient(t, srv).GetMessageMetas(context.Background(), []string{"a", "b", "c", "d"})
	if err != nil {
		t.Fatal(err)
	}
	if len(secondRound) != 2 || batches.Load() != 2 {
		t.Fatalf("retry round: batches=%d paths=%v", batches.Load(), secondRound)
	}
	var got []string
	for _, m := range metas {
		got = append(got, m.ID+":"+m.Subject)
	}
	if strings.Join(got, ",") != "a:s-a,c:s-c,d:s-d" {
		t.Fatalf("metas = %v", got)
	}
}

func TestGetMessageMetasFallsBackWhenBatchFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/batch") {
			http.Error(w, `{"error":{"code":400,"message":"no batch"}}`, 400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, metaJSON(r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]))
	}))
	defer srv.Close()
	metas, err := newTestClient(t, srv).GetMessageMetas(context.Background(), []string{"x", "y"})
	if err != nil || len(metas) != 2 || metas[0].ID != "x" || metas[1].ID != "y" {
		t.Fatalf("metas=%v err=%v", metas, err)
	}
}

func TestBatchIndex(t *testing.T) {
	for in, want := range map[string]int{"<response-item-3>": 3, "<item-0>": 0, "<response-12>": 12} {
		if i, ok := batchIndex(in, 50); !ok || i != want {
			t.Errorf("%s -> %d %v", in, i, ok)
		}
	}
	if _, ok := batchIndex("<response-item-99>", 50); ok {
		t.Error("out of range accepted")
	}
}

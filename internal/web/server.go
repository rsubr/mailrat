// Package web serves the browser UI: a JSON API and event stream over
// desktop.App, plus the embedded frontend build.
package web

import (
	"context"
	"database/sql"
	"embed"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"path"
	"path/filepath"
	"strings"

	"github.com/mailrat/mailrat/internal/desktop"
	"github.com/mailrat/mailrat/internal/imageproxy"
	"github.com/mailrat/mailrat/internal/mail"
)

//go:embed all:dist
var distFS embed.FS

const placeholderPage = `<!doctype html><meta charset="utf-8"><title>mailrat</title><p>The web frontend is not built. Run <code>(cd web &amp;&amp; npm ci &amp;&amp; npm run build)</code> and rebuild mailrat-web.</p>`

const contentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data:; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'"

// jsonLimit bounds ordinary request bodies; draftLimit those carrying a
// message, whose HTML may hold pasted images.
const (
	jsonLimit  = 1 << 20
	draftLimit = 36 << 20
)

// Options configures a Server.
type Options struct {
	Addr       string   // bind address, host:port
	AllowHosts []string // further Host header values to accept
	DataDir    string
	Token      string // access token, see LoadToken
	ListenAny  bool   // permit an all-interfaces Addr, for containers
	PublicURL  string // address browsers use behind a TLS proxy, such as https://mail.example.com
}

// Server is the web UI's HTTP handler.
type Server struct {
	app     *desktop.App
	token   string
	hosts   map[string]bool
	secure  bool // the public URL is https, so cookies are Secure
	hub     *hub
	uploads *uploads
	handler http.Handler

	images *imageproxy.Proxy
	wake   chan struct{}      // asks for an image prefetch pass
	stop   context.CancelFunc // ends the prefetch loop
	done   chan struct{}
}

// ValidateAddr refuses addresses that would listen on every interface.
func ValidateAddr(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("address %q: %w", addr, err)
	}
	if host == "localhost" {
		return nil
	}
	if ip := net.ParseIP(host); ip == nil || ip.IsUnspecified() {
		return fmt.Errorf("address %q: give one specific IP address, not all interfaces or a host name", addr)
	}
	return nil
}

// ParsePublicURL checks a public URL: http or https and a host, nothing else.
func ParsePublicURL(s string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSuffix(s, "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return nil, fmt.Errorf("public URL %q: give scheme and host only, such as https://mail.example.com", s)
	}
	return u, nil
}

// New builds the server and subscribes it to the app's events, so call it
// before app.Start.
func New(app *desktop.App, opts Options) (*Server, error) {
	if !opts.ListenAny {
		if err := ValidateAddr(opts.Addr); err != nil {
			return nil, err
		}
	}
	var public *url.URL
	if opts.PublicURL != "" {
		var err error
		if public, err = ParsePublicURL(opts.PublicURL); err != nil {
			return nil, err
		}
	}
	if opts.Token == "" {
		return nil, errors.New("no access token")
	}
	up, err := newUploads(opts.DataDir)
	if err != nil {
		return nil, err
	}
	s := &Server{app: app, token: opts.Token, hosts: allowedHosts(opts.Addr, opts.AllowHosts), hub: newHub(), uploads: up}
	if public != nil {
		// Only the exact host: unlike --allow-host, the listening port is not added.
		s.hosts[strings.ToLower(public.Host)] = true
		s.secure = public.Scheme == "https"
	}
	s.images, err = imageproxy.New(filepath.Join(opts.DataDir, "imagecache"))
	if err != nil {
		return nil, err
	}
	app.PauseImages = s.images.Pause
	s.wake, s.done = make(chan struct{}, 1), make(chan struct{})
	var ctx context.Context
	ctx, s.stop = context.WithCancel(context.Background())
	go func() {
		defer close(s.done)
		s.prefetchLoop(ctx)
	}()
	app.SetEventHandler(func(name string, data any) {
		if name == "sync:complete" {
			s.wakePrefetch()
		}
		s.hub.publish(name, data)
	})

	mux := http.NewServeMux()
	s.routeSession(mux)
	s.routeAccounts(mux)
	s.routeMail(mux)
	s.routeCompose(mux)
	s.routeContacts(mux)
	mux.HandleFunc("GET /api/events", s.hub.serve)
	mux.HandleFunc("GET /api/attachment", s.attachment)
	mux.HandleFunc("GET /api/image", s.image)
	handle(mux, "POST /api/image/load", s.loadImage)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "no such API call")
	})
	mux.HandleFunc("/", serveStatic)
	s.handler = s.middleware(mux)
	return s, nil
}

// ServeHTTP implements http.Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.handler.ServeHTTP(w, r) }

// Close ends the event streams so that http.Server.Shutdown can finish, and
// stops image fetching before the database closes.
func (s *Server) Close() {
	s.hub.close()
	s.stop()
	s.images.Close()
	<-s.done
}

func allowedHosts(addr string, extra []string) map[string]bool {
	host, port, _ := net.SplitHostPort(addr)
	hosts := map[string]bool{strings.ToLower(addr): true}
	ip := net.ParseIP(host)
	if host == "localhost" || ip != nil && ip.IsLoopback() {
		hosts["localhost:"+port] = true
	}
	if ip != nil && ip.IsUnspecified() { // for the health check and a port published on loopback
		hosts["localhost:"+port], hosts["127.0.0.1:"+port], hosts["[::1]:"+port] = true, true, true
	}
	for _, h := range extra {
		h = strings.ToLower(strings.TrimSpace(h))
		if h == "" {
			continue
		}
		if _, _, err := net.SplitHostPort(h); err == nil {
			hosts[h] = true
			continue
		}
		// The bare name is for a proxy on the default port (tailscale serve).
		hosts[h], hosts[net.JoinHostPort(h, port)] = true, true
	}
	return hosts
}

// middleware applies, in order: response headers, the Host check (DNS
// rebinding), CSRF protection and the session check.
func (s *Server) middleware(next http.Handler) http.Handler {
	csrf := http.NewCrossOriginProtection()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", contentSecurityPolicy)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-DNS-Prefetch-Control", "off") // links in mail must not be looked up
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		if !s.hosts[strings.ToLower(r.Host)] {
			writeError(w, http.StatusForbidden, "unknown host; start the server with --allow-host to permit it")
			return
		}
		// The mux cleans paths before routing, so the check must see the same.
		p := path.Clean("/" + r.URL.Path)
		if p == "/api" || strings.HasPrefix(p, "/api/") {
			h.Set("Cache-Control", "no-store")
			if err := csrf.Check(r); err != nil {
				writeError(w, http.StatusForbidden, "cross-origin request refused")
				return
			}
			if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get("X-Mailrat") != "1" {
				writeError(w, http.StatusForbidden, "missing X-Mailrat header")
				return
			}
			if !(r.Method == http.MethodPost && p == "/api/session") && !s.authorised(r) {
				writeError(w, http.StatusUnauthorized, "not signed in")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func serveStatic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	dist, _ := fs.Sub(distFS, "dist")
	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if st, err := fs.Stat(dist, name); err != nil || st.IsDir() || path.Base(name) == ".gitkeep" {
		name = "index.html"
	}
	if name != "index.html" {
		if strings.HasPrefix(name, "assets/") { // Vite puts a content hash in these names
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		http.ServeFileFS(w, r, dist, name)
		return
	}
	page, err := fs.ReadFile(dist, "index.html")
	if err != nil {
		page = []byte(placeholderPage)
	}
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(page)
}

// httpError is an error with the status to report it as.
type httpError struct {
	status int
	msg    string
}

func (e httpError) Error() string { return e.msg }

func badRequest(format string, args ...any) error {
	return httpError{http.StatusBadRequest, fmt.Sprintf(format, args...)}
}

// handle registers an API call. A nil result is sent as {}.
func handle(mux *http.ServeMux, pattern string, fn func(w http.ResponseWriter, r *http.Request) (any, error)) {
	mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		v, err := fn(w, r)
		if err != nil {
			status := http.StatusInternalServerError
			var he httpError
			var tooBig *http.MaxBytesError
			switch {
			case errors.As(err, &he):
				status = he.status
			case errors.As(err, &tooBig):
				status = http.StatusRequestEntityTooLarge
			case errors.Is(err, sql.ErrNoRows), errors.Is(err, mail.ErrMessageGone):
				status = http.StatusNotFound
			}
			writeError(w, status, err.Error())
			return
		}
		status := http.StatusOK
		if a, ok := v.(accepted); ok {
			status, v = http.StatusAccepted, a.v
		}
		if v == nil {
			v = struct{}{}
		}
		writeJSON(w, status, v)
	})
}

// accepted makes handle answer 202.
type accepted struct{ v any }

func writeJSON(w http.ResponseWriter, status int, v any) {
	// Mail headers can hold invalid UTF-8, which must not fail a whole list.
	b, err := json.Marshal(v, jsontext.AllowInvalidUTF8(true))
	if err != nil {
		status, b = http.StatusInternalServerError, []byte(`{"error":"encoding failed"}`)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(b)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// body decodes a JSON request body of at most limit bytes.
func body[T any](w http.ResponseWriter, r *http.Request, limit int64) (T, error) {
	var v T
	err := json.UnmarshalRead(http.MaxBytesReader(w, r.Body, limit), &v, json.MatchCaseInsensitiveNames(true))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return v, tooBig
		}
		return v, badRequest("invalid request body")
	}
	return v, nil
}

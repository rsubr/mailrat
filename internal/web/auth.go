package web

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	cookieName      = "mailrat_session"
	sessionLifetime = 30 * 24 * time.Hour
	tokenFile       = "web-token"
)

// failureDelay slows down wrong token guesses. Tests shorten it.
var failureDelay = 500 * time.Millisecond

// LoadToken returns the access token kept in dataDir, creating it on first run
// or when reset is set. A new token invalidates every session.
func LoadToken(dataDir string, reset bool) (string, error) {
	p := filepath.Join(dataDir, tokenFile)
	if !reset {
		b, err := os.ReadFile(p)
		if t := strings.TrimSpace(string(b)); err == nil && len(t) >= 32 {
			return t, os.Chmod(p, 0600)
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
	}
	token := randomHex(32)
	if err := os.WriteFile(p, []byte(token+"\n"), 0600); err != nil {
		return "", err
	}
	return token, os.Chmod(p, 0600)
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b) // never fails
	return hex.EncodeToString(b)
}

// A session cookie is "nonce.expiry.mac", signed with the access token: it
// survives a restart and dies with a token reset.
func (s *Server) sign(payload string) string {
	m := hmac.New(sha256.New, []byte(s.token))
	m.Write([]byte(payload))
	return hex.EncodeToString(m.Sum(nil))
}

func (s *Server) authorised(r *http.Request) bool {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return false
	}
	i := strings.LastIndexByte(c.Value, '.')
	if i < 0 || !hmac.Equal([]byte(c.Value[i+1:]), []byte(s.sign(c.Value[:i]))) {
		return false
	}
	_, exp, _ := strings.Cut(c.Value[:i], ".")
	unix, err := strconv.ParseInt(exp, 10, 64)
	return err == nil && time.Now().Unix() < unix
}

func (s *Server) setCookie(w http.ResponseWriter, r *http.Request, value string, maxAge int) {
	// Secure only behind HTTPS (such as tailscale serve): the plain HTTP address
	// inside the WireGuard tunnel keeps working.
	secure := s.secure || r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: value, Path: "/", MaxAge: maxAge, HttpOnly: true, Secure: secure, SameSite: http.SameSiteStrictMode})
}

func (s *Server) startSession(w http.ResponseWriter, r *http.Request) {
	payload := randomHex(16) + "." + strconv.FormatInt(time.Now().Add(sessionLifetime).Unix(), 10)
	s.setCookie(w, r, payload+"."+s.sign(payload), int(sessionLifetime/time.Second))
}

func (s *Server) routeSession(mux *http.ServeMux) {
	// The app asks on every start, which renews the session: it expires only
	// after sessionLifetime without use.
	handle(mux, "GET /api/session", func(w http.ResponseWriter, r *http.Request) (any, error) {
		s.startSession(w, r)
		return nil, nil
	})
	handle(mux, "DELETE /api/session", func(w http.ResponseWriter, r *http.Request) (any, error) {
		s.setCookie(w, r, "", -1)
		return nil, nil
	})
	handle(mux, "POST /api/session", func(w http.ResponseWriter, r *http.Request) (any, error) {
		req, err := body[struct {
			Token string `json:"token"`
		}](w, r, jsonLimit)
		if err != nil {
			return nil, err
		}
		if subtle.ConstantTimeCompare([]byte(req.Token), []byte(s.token)) != 1 {
			time.Sleep(failureDelay)
			return nil, httpError{http.StatusUnauthorized, "wrong access token"}
		}
		s.startSession(w, r)
		return nil, nil
	})
}
